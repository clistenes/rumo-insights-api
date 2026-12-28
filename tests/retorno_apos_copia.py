"""Confere pela API os originais recuperados da Alfa após restaurar seu PostgreSQL fictício."""
import argparse
import hashlib
import subprocess
import sys
import tempfile
from functools import partial

from coleta_demo import BETA
from retorno_isolado import BD, PORT, docker, isolated_installation, restoration_request

sys.path.insert(0, str(BD / "tests"))
from restauracao_documental import HISTORY_REQUIRED, snapshot, verify_data


def check_copy(container):
    source = ["docker", "exec", "-i", "--", container]
    with tempfile.TemporaryFile() as backup:
        with snapshot(source) as key:
            expected = verify_data(source, key)
            if not all(expected[name][0] for name in HISTORY_REQUIRED):
                raise ValueError("O destino precisa ter pelo menos um ciclo e um original recuperado.")
            subprocess.run([*source, "pg_dump", "-Fc", "--snapshot=" + key, "--no-owner", "--no-acl",
                            "-U", "rumo_dev", "rumo"], check=True, stdout=backup)
        backup.seek(0)
        with isolated_installation(backup=backup, seed_count=0) as (addr, _, psql):
            actual = verify_data(["docker", "exec", "-i", psql[2]])
            for name, value in expected.items():
                if actual[name] != value:
                    raise AssertionError("O grupo divergiu após a restauração: " + name)
            get = partial(restoration_request, addr)
            cycles = get(200, "/history")
            company = PORT.split("/")[2]
            beta = PORT.replace("000002/", "000003/")
            archived = docker(*psql, "-c", f"""SELECT h.id FROM rumo.restored_cycles h
                WHERE h.organization_id='{company}' AND NOT EXISTS (SELECT FROM rumo.cycles live
                WHERE live.organization_id=h.organization_id AND live.id=h.source_cycle_id)""", text=True).splitlines()
            if not archived or sorted(archived) != sorted(c["id"] for c in cycles):
                raise AssertionError("A lista de históricos da Alfa divergiu dos ciclos recuperados sem ciclo ativo correspondente.")
            count = 0
            for cycle in cycles:
                route = "/history/" + cycle["id"]
                view = get(200, route)
                assert view["cycle"]["id"] == cycle["source"]
                assert set(view["originals"]) == {item["entry"] for item in view["cycle"]["files"]}
                get(404, route, auth=BETA, org=beta)
                for item in view["cycle"]["files"]:
                    path = route + "/" + view["originals"][item["entry"]]
                    content = get(200, path, binary=True)
                    if len(content) != item["size"] or hashlib.sha256(content).hexdigest() != item["sha256"]:
                        raise AssertionError("O original baixado divergiu do manifesto do ciclo: " + item["entry"])
                    get(404, path, auth=BETA, org=beta)
                    count += 1
            if not count:
                raise AssertionError("A empresa Alfa precisa de ao menos um original recuperado.")
            print(f"Cópia conferida em {len(actual)} grupos. Pela API: {len(cycles)} ciclos, {count} originais idênticos "
                  f"ao manifesto e {len(cycles)+count} leituras recusadas à outra empresa.", flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--container-origem", required=True, help="PostgreSQL descartável de destino da demonstração")
    check_copy(parser.parse_args().container_origem)
