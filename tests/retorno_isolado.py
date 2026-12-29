"""Aceite de saída e retorno em uma instalação vazia com outra chave de emissão."""
import argparse
import hashlib
import io
import json
import subprocess
import tempfile
import time
import uuid
import zipfile
from concurrent.futures import ThreadPoolExecutor
from contextlib import ExitStack, contextmanager
from datetime import datetime
from functools import partial
from pathlib import Path
from threading import Barrier
from unittest.mock import patch
from urllib.error import HTTPError, URLError
from urllib.request import Request, urlopen

import apuracao_demo
import coleta_demo
import relatorios_demo
from apuracao_demo import TECH, download
from coleta_demo import ADMIN, BETA
from plano_demo import Plano
from portabilidade_demo import PORT

ROOT=Path(__file__).resolve().parents[1]
BD=ROOT.parent/"bd"

def docker(*args,**kwargs):
    return subprocess.check_output(["docker",*map(str,args)],**kwargs)

@contextmanager
def isolated_installation(*, frontend_origin="", seed_count=1, api_root=ROOT, db_root=BD, backup=None, fieldwork_model="", fieldwork_method="generate", method_model=""):
    """Inicia um banco temporário e uma API de demonstração acessível só pela máquina local."""
    with tempfile.TemporaryDirectory() as trust, ExitStack() as cleanup:
        db=docker("run","--rm","-d","--tmpfs","/var/lib/postgresql","-p","127.0.0.1::8080",
            "-e","POSTGRES_USER=rumo_dev","-e","POSTGRES_DB=rumo","-e","POSTGRES_HOST_AUTH_METHOD=trust",
            "-v",str(db_root/"migrations")+":/migrations:ro","-v",str(db_root/"migrate.sh")+":/migrate.sh:ro",
            "postgres:19.0-trixie","-c","listen_addresses=127.0.0.1",text=True).strip()
        cleanup.callback(docker,"stop",db)
        for _ in range(120):
            if subprocess.run(["docker","exec",db,"pg_isready","-q","-h","127.0.0.1","-U","rumo_dev"]).returncode==0:
                break
            time.sleep(.25)
        if backup is not None:
            docker("exec", "-i", db, "pg_restore", "--single-transaction", "--exit-on-error",
                   "--no-owner", "--no-acl", "-U", "rumo_dev", "-d", "rumo", stdin=backup)
        docker("exec",db,"sh","/migrate.sh")
        psql=["exec","-i",db,"psql","-XqAt","-v","ON_ERROR_STOP=1","-U","rumo_dev","-d","rumo"]
        for stage in range(1, seed_count + 1):
            docker(*psql,input=b"SET rumo.isolated_test='on';\n"+(db_root/f"tests/fixtures/stage{stage}_demo.sql").read_bytes())
        api=docker("run","--rm","-d","--network","container:"+db,"--tmpfs","/keys",
            "-e","RUMO_PORTABILITY_KEY_DIR=/keys","-e","RUMO_PORTABILITY_TRUST_DIR=/trust",
            "-e","FRONTEND_ORIGIN="+frontend_origin,
            "-e","RUMO_ESCUTA_MODELO_LOCAL="+fieldwork_model,
            "-e","RUMO_ESCUTA_METODO_LOCAL="+fieldwork_method,
            "-e","RUMO_INSTRUMENTO_MODELO_LOCAL="+method_model,
            "-e","PGHOST=127.0.0.1","-e","PGUSER=rumo_dev","-e","PGDATABASE=rumo","-e","PGSSLMODE=disable",
            "-v",trust+":/trust:ro","-v",str(api_root/"cmd")+":/app/cmd:ro",
            "-v",str(api_root/"go.mod")+":/app/go.mod:ro","-v",str(api_root/"go.sum")+":/app/go.sum:ro",
            "-v","rumo-api-dev_go-build-cache:/root/.cache/go-build","rumo-api-dev-api",
            "go","run","-tags","rumo_demo","./cmd/api",text=True).strip()
        cleanup.callback(docker,"stop",api)
        addr="http://"+docker("port",db,"8080/tcp",text=True).strip()
        for _ in range(180):
            try:
                with urlopen(addr+"/readyz",timeout=1):break
            except (URLError,OSError):time.sleep(.5)
        else:raise RuntimeError("A API de retorno não ficou disponível.")
        yield addr, Path(trust), psql


@contextmanager
def isolated_source(*, frontend_origin="", api_root=ROOT, db_root=BD, fieldwork_model="", fieldwork_method="generate", method_model=""):
    """Direciona os aceites e downloads à origem temporária durante o teste."""
    with isolated_installation(seed_count=6, frontend_origin=frontend_origin,
                               api_root=api_root, db_root=db_root, fieldwork_model=fieldwork_model, fieldwork_method=fieldwork_method, method_model=method_model) as (addr, _, psql):
        base = addr + "/v1"
        with patch.object(coleta_demo, "API", base), patch.object(apuracao_demo, "API", base):
            yield addr, psql


def restoration_request(addr, status, path, body=None, auth=ADMIN, binary=False, org=PORT):
    req = Request(addr + "/v1" + org + path, data=body,
                  headers={"Authorization": auth, "Content-Type": "application/zip"})
    try:
        with urlopen(req, timeout=45) as response:
            code, data = response.status, response.read()
    except HTTPError as error:
        with error:
            code, data = error.code, error.read()
    if code != status:
        raise AssertionError(f"{path}: esperado HTTP {status}, recebido {code}: {data[:250]!r}")
    return data if binary or code != 200 else json.loads(data)


def run_acceptance(check_backup=False):
    f=relatorios_demo.Relatorios()
    live=f.cycle(3)
    doc=f.issue(live,"technical_report",True)
    _,pdf=download(live.path+"/documents/"+doc+"/pdf",ADMIN)
    live_view=f.expect(200,live.assessment,ADMIN)
    ticket=f.expect(201,PORT,ADMIN,"POST",{"cycles":[live.path.rsplit("/",1)[1]]})
    archive=PORT+"/"+ticket["id"]+"/archive"
    code,package=download(archive,ADMIN)
    f.assertEqual(code,200)
    code,pub=download(PORT+"/issuer",ADMIN)
    f.assertEqual((code,len(pub)),(200,32))
    with zipfile.ZipFile(io.BytesIO(package)) as z:
        manifest=json.loads(z.read("manifesto.json"))
        cycle,=manifest["cycles"]
        f.assertEqual(cycle["assessment"],live_view)
        f.assertNotIn(b"closed_answers",z.read("manifesto.json"))
        corrupted=io.BytesIO()
        with zipfile.ZipFile(corrupted,"w") as altered:
            for name in z.namelist():
                data=z.read(name)
                if name==cycle["files"][0]["entry"]:
                    data=bytes([data[0]^1])+data[1:]
                altered.writestr(name,data)
    f.expect(204,live.assessment+"/release",TECH,"POST",{"kind":"risk_matrix","release":False})
    code,limited_package=download(archive,ADMIN)
    f.assertEqual(code,200)
    with zipfile.ZipFile(io.BytesIO(limited_package)) as z:
        current,=json.loads(z.read("manifesto.json"))["cycles"]
        f.assertFalse(current["files"])
        f.assertFalse(any("risks" in scope for scope in current["assessment"]["scopes"]))
    with isolated_installation() as (addr, trust, psql):
        call = partial(restoration_request, addr)
        call(409,"/preview",package)
        keyid=hashlib.sha256(pub).hexdigest()
        (trust/(keyid+".pub")).write_bytes(pub)
        call(409,"/preview",corrupted.getvalue())
        beta_port=PORT.replace("000002/","000003/")
        call(409,"/preview",package,auth=BETA,org=beta_port)
        preview=call(200,"/preview",package)
        f.assertEqual((preview["added"],preview["skipped"]),(1,0))
        f.assertEqual((preview["cycles"][0]["source"],preview["cycles"][0]["year"]),(cycle["id"],cycle["year"]))
        f.assertEqual(call(200,"/history"),[])
        expired = str(uuid.UUID(preview["id"]))
        db_expires = docker(*psql, "-c", f"SELECT expires_at FROM rumo.portability_previews WHERE id='{expired}'", text=True).strip()
        f.assertEqual(datetime.fromisoformat(preview["expires"]), datetime.fromisoformat(db_expires))
        docker(*psql, "-c", f"UPDATE rumo.portability_previews SET expires_at=now()-interval '1 second' WHERE id='{expired}'")
        call(404,"/restore/"+expired,package)
        f.assertEqual(call(200,"/history"),[])
        preview=call(200,"/preview",package)
        commit="/restore/"+preview["id"]
        limited_preview=call(200,"/preview",limited_package)
        f.assertEqual((limited_preview["added"],limited_preview["skipped"]),(1,0))
        # A storage failure after cycle insertion must roll back the whole return.
        docker(*psql,input=b"ALTER TABLE rumo.restored_originals ADD CONSTRAINT falha_controlada CHECK (false) NOT VALID;")
        call(500,commit,package)
        f.assertEqual(call(200,"/history"),[])
        docker(*psql,"-c","ALTER TABLE rumo.restored_originals DROP CONSTRAINT falha_controlada")

        def simultaneous(first,second,body):
            ready=Barrier(2,timeout=10)
            def confirm(route):
                ready.wait()
                result=call(200,route,body)
                return result["added"],result["skipped"]
            with ThreadPoolExecutor(max_workers=2) as pool:
                return list(pool.map(confirm,[first,second]))

        other="/restore/"+call(200,"/preview",package)["id"]
        counts=simultaneous(commit,other,package)
        f.assertCountEqual(counts,[(1,0),(0,1)])
        for route,expected in zip((commit,other),counts):
            repeat=call(200,route,package)
            f.assertEqual((repeat["added"],repeat["skipped"]),expected)
        call(409,commit,limited_package)
        # Another package for this cycle was previewed while the destination was empty.
        duplicate=call(200,"/restore/"+limited_preview["id"],limited_package)
        f.assertEqual((duplicate["added"],duplicate["skipped"]),(0,1))
        again=call(200,"/preview",package)
        f.assertEqual((again["added"],again["skipped"]),(0,1))
        f.assertEqual(call(200,"/restore/"+again["id"],package)["skipped"],1)
        restored,=call(200,"/history")
        route="/history/"+restored["id"]
        view=call(200,route)
        f.assertEqual(view["cycle"]["assessment"],live_view)
        f.assertEqual(view["cycle"]["id"],cycle["id"])
        original=next(file for file in cycle["files"] if file["media"]=="application/pdf")
        href=route+"/"+view["originals"][original["entry"]]
        f.assertEqual(call(200,href,binary=True),pdf)
        call(404,href,auth=BETA,org=beta_port)
        # Replaying the same preview must return the first result, including under contention.
        same_name=Plano().cycle(cycle["name"]).rsplit("/",1)[1]
        ticket=f.expect(201,PORT,ADMIN,"POST",{"cycles":[same_name,cycle["id"]]})
        code,mixed=download(PORT+"/"+ticket["id"]+"/archive",ADMIN)
        f.assertEqual(code,200)
        mixed_preview=call(200,"/preview",mixed)
        f.assertEqual({c["source"]:c["exists"] for c in mixed_preview["cycles"]},{same_name:False,cycle["id"]:True})
        route="/restore/"+mixed_preview["id"]
        f.assertEqual(simultaneous(route,route,mixed),[(1,1),(1,1)])
        f.assertCountEqual([c["source"] for c in call(200,"/history")],[same_name,cycle["id"]])
        events=docker(*psql,"-c","SELECT count(*) FROM rumo.audit_events WHERE action='portability.return_completed'",text=True)
        f.assertEqual(events.strip(),"5")
        f.assertEqual(docker(*psql,"-c","SELECT count(*) FROM rumo_survey.submissions",text=True).strip(),"0")
        print("Retorno isolado conferido. Assinatura, adulteração, empresa, rollback, confirmações simultâneas, duplicatas, apuração e PDF originais validados.")
        if check_backup:
            import sys
            for script, options in [(BD/"tests/restauracao_documental.py", ["--historicos-recuperados"]),
                                    (ROOT/"tests/retorno_apos_copia.py", [])]:
                subprocess.run([sys.executable, "-B", script, "--container-origem", psql[2], *options], check=True)

if __name__=="__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--conferir-copia",action="store_true",
                        help="restaurar o destino antes do descarte e conferir os originais recuperados")
    parser.add_argument("--origem-isolada",action="store_true",
                        help="criar também a origem em um banco temporário com os seis seeds de demonstração")
    args=parser.parse_args()
    if args.origem_isolada:
        with isolated_source():
            run_acceptance(args.conferir_copia)
    else:
        run_acceptance(args.conferir_copia)
