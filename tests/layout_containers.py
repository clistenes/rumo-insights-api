"""Comparação da interface com o protótipo local, em navegadores descartáveis."""
import argparse
import json
import os
import subprocess
import tempfile
import time
from html import escape
from pathlib import Path
from urllib.request import urlopen

from apuracao_demo import TECH
from escuta_demo import Escuta
from retorno_isolado import ROOT, docker, isolated_source


def comparison(directory):
    report = json.loads((directory / "chromium.json").read_text())
    destinations = {d["label"]: d["file"] for d in report["destinations"]}
    labels = {
        "ciclo": "Ciclos e links", "inventario": "Inventário", "v8comparar": "Comparativos",
        "v8pulso": "Pesquisa pulso · previsto", "empresa": "Empresa", "acessos": "Pessoas",
        "auditoria": "Auditoria", "v7help": "Ajuda",
    }
    details = {
        "v8dashboard": "chromium-alfa-1280.png", "v7journey": "chromium-jornada-1280.png",
        "escuta": "chromium-escuta.png",
    }

    def photo(filename, title):
        if not filename:
            return "<p>Sem tela isolada correspondente. Consulte o mapa de diferenças.</p>"
        if not (directory / filename).is_file():
            raise FileNotFoundError(filename)
        image = escape(filename)
        return (f'<figure><figcaption>{escape(title)}</figcaption><a href="{image}">'
                f'<img loading="lazy" alt="{escape(title)}" src="{image}"></a></figure>')

    markup = ["""<!doctype html><html lang="pt-BR"><meta charset="utf-8">
        <meta name="viewport" content="width=device-width, initial-scale=1">
        <title>Rumo Insights · Conferência V8.1.12</title>
        <style>body{background:#f5f6f5;color:#17252a;font:16px system-ui;margin:3%}
        section{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(440px,100%),1fr));gap:1rem}
        figure{margin:0}img{width:100%}figcaption{margin:8px 0;color:#0f4c5c}h2{margin-top:2rem}</style>
        <h1>Conferência V8.1.12</h1><p>Chromium · dados fictícios. Clique nas capturas para ampliar.
        As empresas, os ciclos e as permissões das duas versões diferem.
        A comparação mostra a região visível em cada estado testado.</p>"""]
    markup.append("<h2>Entrada</h2><section>" + photo("chromium-original-login.png", "Protótipo") +
                  photo("chromium-entrada-1280.png", "Demonstração") + "</section>")
    for area in report["prototype"]:
        code, title = area["code"], area["label"]
        target = labels.get(code, title)
        markup.append(f"<h2>{escape(title)}</h2><section>" +
                      photo("chromium-original-" + code + ".png", "Protótipo") +
                      photo(details.get(code, destinations.get(target)), "Aplicação · " + target) + "</section>")
    markup.append("<h2>Perfis e páginas públicas da aplicação</h2><section>")
    for filename, label in [("admin-1280", "Administração"), ("parceira-1280", "Consultoria"),
                            ("menu", "Menu móvel"), ("coleta-390", "Coleta"),
                            ("perguntas-390", "Questionário"), ("documentos-390", "Documentos")]:
        markup.append(photo("chromium-" + filename + ".png", label))
    markup.append("</section><h2>Administração no protótipo</h2><section>")
    for number, area in enumerate(report["administration"], 1):
        markup.append(photo(f"chromium-original-admin-{number}.png", area["label"]))
    (directory / "index.html").write_text("\n".join(markup) + "</section></html>", encoding="utf-8")


def check(directory, engines, quick):
    app = ROOT.parent / "app"
    ref = ROOT / "docs/Rumo_Insights_V8_1_12_Desenvolvedor-6/dist/index.html"
    version = "1.66.1"
    image = f"mcr.microsoft.com/playwright:v{version}-noble"
    identity = f"{os.getuid()}:{os.getgid()}"
    controller = directory / "node_modules/playwright-core/package.json"
    if not controller.is_file() or json.loads(controller.read_text()).get("version") != version:
        docker("run", "--rm", "--user", identity, "-v", f"{directory}:/checks", "-w", "/checks",
               "rumo-app-dev-frontend", "npm", "install", "--no-fund", "--no-audit", "--ignore-scripts",
               "--cache=/tmp/ri-npm", "--save-exact", f"playwright-core@{version}")
    with isolated_source(frontend_origin="http://localhost:3000") as (api, psql):
        fixture = Escuta()
        fixture.cycle("Ciclo de avaliação anual")
        fixture.write(10, "Autonomia para organizar as tarefas.")
        fixture.close()
        for kind in ("survey_results", "risk_matrix"):
            fixture.expect(204, fixture.assessment+"/release", TECH, "POST", {"kind":kind,"release":True})
        survey = Escuta()
        survey.cycle("Coleta da equipe")
        network = "container:" + psql[2]
        front = docker("run", "--rm", "-d", "--network", network,
                       "-v", str(app / "src")+":/app/src:ro",
                       "-v", str(app / "tests/fixtures/access-demo.js")+":/app/src/app/page.js:ro",
                       "-e", "NEXT_PUBLIC_RUMO_DEMO=true", "-e", "NEXT_PUBLIC_API_BASE_URL=http://127.0.0.1:8080",
                       "rumo-app-dev-frontend", text=True).strip()
        try:
            for _ in range(90):
                try:
                    with urlopen(api+"/readyz", timeout=2):
                        docker("exec", front, "node", "-e",
                               "fetch('http://127.0.0.1:3000/').then(r=>process.exit(r.ok?0:1))", stderr=subprocess.DEVNULL)
                        break
                except (OSError, subprocess.CalledProcessError):
                    time.sleep(1)
            else:
                raise RuntimeError(docker("logs", "--tail", "20", front, text=True))
            result = subprocess.run(["docker","run","--rm","--init","--network",network,"--shm-size=512m",
                            "--user",identity,"-e","HOME=/tmp","-e","NODE_PATH=/checks/node_modules",
                            "-v",str(directory)+":/checks","-v",str(ref)+":/prototype.html:ro",
                            "-v",str(app / "src/app/brand")+":/brand:ro",
                            "-v",str(ROOT / "tests/layout.cjs")+":/layout.cjs:ro",
                            "-e", "RUMO_SAMPLE="+survey.token.split()[1],
                            image,"node","/layout.cjs",str(int(quick)),*engines])
            if result.returncode:
                raise RuntimeError("A verificação de layout encontrou problemas. Confira a saída dos navegadores.")
            if "chromium" in engines and not quick:
                comparison(directory)
        finally:
            docker("stop",front)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--saida", type=Path, help="guardar relatório e capturas em uma pasta local de testes")
    parser.add_argument("--rapido", action="store_true", help="verificar apenas os perfis principais")
    parser.add_argument("motores", nargs="*", default=["chromium","webkit","firefox"])
    args = parser.parse_args()
    if args.saida:
        args.saida.mkdir(parents=True, exist_ok=True)
        check(args.saida.resolve(), args.motores, args.rapido)
    else:
        with tempfile.TemporaryDirectory() as tmp:
            check(Path(tmp), args.motores, args.rapido)
