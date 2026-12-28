"""T26 com um ZIP emitido pela API de 03/12/2026 e recuperado na versão atual."""
import base64
from functools import partial
import hashlib
import io
import json
from pathlib import Path
import runpy
import subprocess
import tarfile
import tempfile
from unittest.mock import patch
from uuid import uuid4
from zipfile import ZipFile

from apuracao_demo import download
import coleta_demo
from coleta_demo import ADMIN
from plano_demo import Plano
from retorno_isolado import BD, PORT, ROOT, docker, isolated_installation, isolated_source, restoration_request


def export_revision(repo, revision, paths, target):
    archive = subprocess.check_output(["git", "-C", str(repo), "archive", revision, "--", *paths])
    with tarfile.open(fileobj=io.BytesIO(archive)) as files:
        files.extractall(target, filter="data")


def schema_version(psql):
    return int(docker(*psql, "-c", "SELECT max(version) FROM rumo_meta.schema_migrations", text=True))


def historical_package(folder, backup):
    api, db = folder / "api", folder / "bd"
    export_revision(ROOT, "abad3ba859912686f58b71ba191d0a3737266f3a",
                    ["cmd", "go.mod", "go.sum", "tests/relatorios_demo.py"], api)
    export_revision(BD, "8253f1e94b830a53a766dfe2cde44a29db0ee871", ["migrations", "migrate.sh", "seeds"], db)
    with isolated_source(api_root=api, db_root=db) as (_, psql):
        fixture = runpy.run_path(str(api / "tests/relatorios_demo.py"))["Relatorios"]()
        live = fixture.cycle(3)
        report = fixture.issue(live, "technical_report", True)
        first = live.path.rsplit("/", 1)[1]
        name = next(c["name"] for c in fixture.expect(200, PORT, ADMIN) if c["id"] == first)
        second_path = Plano().cycle(name)
        originals = {}
        for fmt in ("docx", "pdf"):
            code, data = download(live.path + "/documents/" + report + "/" + fmt, ADMIN)
            fixture.assertEqual(code, 200)
            originals[first, report, fmt] = data
        for path in (live.path, second_path):
            source = path.rsplit("/", 1)[1]
            minutes = str(uuid4())
            data = ("Ata da instalação anterior · " + source).encode()
            fixture.expect(204, path + "/journey/evidence", ADMIN, "POST", {
                "id": minutes, "activity": "1.1",
                "file": {"name": "ata.txt", "data": base64.b64encode(data).decode()},
            })
            originals[source, minutes, "txt"] = data
        ticket = fixture.expect(201, PORT, ADMIN, "POST", {"cycles": [first, second_path.rsplit("/", 1)[1]]})
        code, archive = download(PORT + "/" + ticket["id"] + "/archive", ADMIN)
        fixture.assertEqual(code, 200)
        code, key = download(PORT + "/issuer", ADMIN)
        fixture.assertEqual((code, len(key)), (200, 32))
        postgres = psql[:psql.index("psql")]
        subprocess.run(["docker", *postgres, "pg_dump", "-Fc", "--no-owner", "--no-acl", "-U", "rumo_dev", "rumo"],
                       stdout=backup, check=True)
        return archive, key, originals, schema_version(psql)


def check_archive(fixture, archive, originals):
    with ZipFile(io.BytesIO(archive)) as package:
        manifest = json.loads(package.read("manifesto.json"))
        cycles = {c["id"]: c for c in manifest["cycles"]}
        fixture.assertEqual((manifest["schema"], len(cycles), len({c["name"] for c in cycles.values()})), (1, 2, 1))
        expected = {}
        for source, cycle in cycles.items():
            for item in cycle["files"]:
                ref = source, item["id"], Path(item["name"]).suffix.lstrip(".")
                data = package.read(item["entry"])
                fixture.assertEqual(data, originals[ref])
                fixture.assertEqual(hashlib.sha256(data).hexdigest(), item["sha256"])
                expected[source, item["entry"]] = data
        fixture.assertEqual(len(expected), len(originals))
        return cycles, expected


def check_empty_destination(fixture, archive, key, cycles, expected, previous):
    with isolated_installation() as (addr, trust, psql):
        current = schema_version(psql)
        fixture.assertGreater(current, previous)
        call = partial(restoration_request, addr)
        call(409, "/preview", archive)
        (trust / (hashlib.sha256(key).hexdigest() + ".pub")).write_bytes(key)
        preview = call(200, "/preview", archive)
        fixture.assertEqual((preview["added"], preview["skipped"]), (2, 0))
        for _ in range(2):
            result = call(200, "/restore/" + preview["id"], archive)
            fixture.assertEqual((result["added"], result["skipped"]), (2, 0))
        history = call(200, "/history")
        fixture.assertCountEqual([row["source"] for row in history], cycles)
        for row in history:
            route = "/history/" + row["id"]
            detail = call(200, route)
            source = row["source"]
            fixture.assertEqual(detail["cycle"], cycles[source])
            fixture.assertCountEqual(detail["originals"], [f["entry"] for f in cycles[source]["files"]])
            for entry, original in detail["originals"].items():
                fixture.assertEqual(call(200, route + "/" + original, binary=True), expected[source, entry])
        events = docker(*psql, "-c", "SELECT count(*) FROM rumo.audit_events WHERE action='portability.return_completed'", text=True)
        fixture.assertEqual(events.strip(), "1")
        print(f"Destino vazio na migração {current} · dois ciclos e quatro originais da migração {previous} recuperados.", flush=True)


def check_upgraded_source(fixture, backup, archive, key, cycles, originals, previous):
    backup.seek(0)
    with isolated_installation(seed_count=0, backup=backup) as (addr, trust, psql):
        current = schema_version(psql)
        fixture.assertGreater(current, previous)
        call = partial(restoration_request, addr)
        (trust / (hashlib.sha256(key).hexdigest() + ".pub")).write_bytes(key)
        preview = call(200, "/preview", archive)
        fixture.assertEqual((preview["added"], preview["skipped"]), (0, 2))
        result = call(200, "/restore/" + preview["id"], archive)
        fixture.assertEqual((result["added"], result["skipped"]), (0, 2))
        fixture.assertEqual(call(200, "/history"), [])
        with patch.object(coleta_demo, "API", addr + "/v1"):
            ticket = fixture.expect(201, PORT, ADMIN, "POST", {"cycles": list(cycles)})
        updated, _ = check_archive(fixture, call(200, "/" + ticket["id"] + "/archive", binary=True), originals)
        fixture.assertCountEqual(updated, cycles)
        for source, old in cycles.items():
            for field in ("name", "year"):
                fixture.assertEqual(updated[source][field], old[field])
            for field in ("instrumentId", "instrumentVersion", "matrixSize", "method", "journeyEdition", "participation", "plan"):
                fixture.assertEqual(updated[source]["snapshot"][field], old["snapshot"][field], field)
        print(f"Cópia da origem atualizada da migração {previous} para {current} · dois ciclos existentes e quatro originais preservados.")


def main():
    fixture = Plano()
    with tempfile.TemporaryDirectory() as tmp, tempfile.TemporaryFile() as backup:
        archive, key, originals, previous = historical_package(Path(tmp), backup)
        cycles, expected = check_archive(fixture, archive, originals)
        check_empty_destination(fixture, archive, key, cycles, expected, previous)
        check_upgraded_source(fixture, backup, archive, key, cycles, originals, previous)


if __name__ == "__main__":
    main()
