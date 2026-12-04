"""Exercita o build estático, a autenticação e a Jornada no Firefox local com dados fictícios."""
import json
import socket
import ssl
import sys
import subprocess
import tarfile
import tempfile
import time
from contextlib import ExitStack, contextmanager
from pathlib import Path
from urllib.error import HTTPError, URLError
from urllib.parse import parse_qs, urlsplit
from urllib.request import Request, urlopen
from uuid import uuid4

ROOT = Path(__file__).resolve().parents[1]
ELEMENT = "element-6066-11e4-a52e-4f735466cecf"


def available_ports(count):
    with ExitStack() as stack:
        sockets = [stack.enter_context(socket.socket()) for _ in range(count)]
        for sock in sockets:
            sock.bind(("127.0.0.1", 0))
        return [sock.getsockname()[1] for sock in sockets]


def build(directory, api):
    compose = ["docker", "compose", "-f", str(ROOT.parent / "app/compose.yml")]
    subprocess.run([*compose, "build", "frontend"], stdout=sys.stderr, check=True)
    with tempfile.TemporaryFile() as bundle:
        subprocess.run([*compose, "run", "--rm", "--no-deps",
                        "-e", "NEXT_PUBLIC_RUMO_LOGIN=true", "-e", "NEXT_PUBLIC_API_BASE_URL=" + api,
                        "frontend", "sh", "-c", "npm run build >&2 && tar -C out -cf - ."], stdout=bundle, check=True)
        bundle.seek(0)
        with tarfile.open(fileobj=bundle) as archive:
            archive.extractall(directory / "out", filter="data")
    for route in ("coleta", "documentos"):
        if not (directory / "out" / route / "index.html").is_file():
            raise RuntimeError(f"O build estático não atende /{route}/.")


def wait_for(probe, message, timeout=35):
    end = time.monotonic() + timeout
    while time.monotonic() < end:
        try:
            result = probe()
            if result:
                return result
        except URLError:
            pass
        time.sleep(.2)
    raise RuntimeError(message)


def add_synthetic_responses(api, front, invitation):
    token = parse_qs(urlsplit(invitation).fragment)["convite"][0]
    headers = {"Authorization": "Survey " + token, "Origin": front, "Content-Type": "application/json"}
    tls = ssl._create_unverified_context()
    with urlopen(Request(api + "/survey", headers=headers), context=tls, timeout=10) as response:
        items = json.load(response)["instrument"]["itens"]
    answers = {item["id"]: int(item["id"] == "1A") for item in items}
    for _ in range(6):
        body = json.dumps({"key": str(uuid4()), "consent": True, "answers": answers}).encode()
        with urlopen(Request(api + "/survey/submissions", data=body, headers=headers), context=tls, timeout=10) as response:
            if response.status != 204:
                raise RuntimeError("Falha ao preparar a amostra fictícia para a matriz.")


@contextmanager
def gecko_server(port):
    with subprocess.Popen(["geckodriver", "--host", "127.0.0.1", "--port", str(port)],
                          stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL) as gecko:
        try:
            yield f"http://127.0.0.1:{port}"
        finally:
            gecko.terminate()


@contextmanager
def firefox_session(driver):
    def request(method, path, data=None):
        body = None if data is None else json.dumps(data).encode()
        req = Request(driver + path, data=body, method=method, headers={"Content-Type": "application/json"})
        try:
            with urlopen(req, timeout=60) as response:
                return json.load(response)["value"]
        except HTTPError as exc:
            raise RuntimeError(json.load(exc)["value"]["message"]) from exc

    wait_for(lambda: request("GET", "/status"), "O Firefox não iniciou.")
    print("Firefox iniciando sessão local.",flush=True)
    session = request("POST", "/session", {"capabilities": {"alwaysMatch": {
        "browserName": "firefox", "pageLoadStrategy":"eager", "acceptInsecureCerts": True, "moz:firefoxOptions": {"args": ["-headless"]}}}})
    path = "/session/" + session["sessionId"]

    def js(script, *args):
        return request("POST", path + "/execute/sync", {"script": script, "args": args})

    def button(label):
        print("Firefox · "+label,flush=True)
        el = wait_for(lambda: js("return Array.from(document.querySelectorAll('button')).find(e=>e.offsetParent && e.textContent.trim()===arguments[0])", label),
                      "Botão ausente: " + label)
        request("POST", path + "/element/" + el[ELEMENT] + "/click", {})

    try:
        yield request, path, js, button
    finally:
        request("DELETE", path)


def complete_questionnaire(js, button):
    begin=wait_for(lambda:js("return document.querySelector('main form button')?.textContent"),"Termo e início ausentes.")
    button(begin)
    for page in range(8):
        wait_for(lambda:js("return document.querySelectorAll('fieldset legend + label input[type=radio]').length===5"),"Página de itens ausente.")
        js("for(const f of document.querySelectorAll('fieldset fieldset')){const radios=f.querySelectorAll('input[type=radio]');if(radios.length)radios[1].click();}")
        js("document.querySelector('form button[type=submit],form button:not([type])').click()")
    wait_for(lambda:js("return document.querySelector('main h2')?.textContent.includes('abertas')"),"Perguntas abertas ausentes.")
    js("document.querySelector('form button[type=submit],form button:not([type])').click()")
    wait_for(lambda:js("return document.querySelector('h1')?.textContent==='Questionário enviado'"),"O envio anônimo falhou.")
    return begin


def answer_in_another_browser(front, api, invitation):
    port, = available_ports(1)
    with gecko_server(port) as driver, firefox_session(driver) as (request, path, js, button):
        request("POST",path+"/window/rect",{"width":1280,"height":900})
        request("POST",path+"/url",{"url":front})
        status = js("return fetch(arguments[0]+'/auth/session',{credentials:'include'}).then(r=>r.status)", api)
        if status != 401:
            raise RuntimeError("O segundo navegador recebeu uma sessão autenticada.")
        request("POST",path+"/url",{"url":invitation})
        complete_questionnaire(js, button)


def browse(front, api, browser):
    request, path, js, button = browser
    def fill(label, value):
        el = wait_for(lambda: js("return Array.from(document.querySelectorAll('label')).find(l=>l.textContent.trim()===arguments[0])?.querySelector('textarea')", label),
                      "Campo de texto ausente: " + label)
        request("POST", path + "/element/" + el[ELEMENT] + "/value", {"text": value})

    try:
        request("POST", path + "/window/rect", {"width": 390, "height": 844})
        request("POST", path + "/timeouts", {"pageLoad":15000,"script":8000})
        request("POST", path + "/url", {"url": front})
        button("Entrar com minha conta")
        button("Consultar Jornada")
        button("Iniciar Jornada deste ciclo")
        wait_for(lambda: js("const s=Array.from(document.querySelectorAll('select')).find(x=>x.querySelector('option[value=\"1.4\"]')); if(!s)return false; s.value='1.4';s.dispatchEvent(new Event('change',{bubbles:true}));return true;"),
                 "A atividade do levantamento não apareceu.")
        button("Abrir levantamento preliminar")
        button("Registrar observação")
        for label, value in [("Local e atividade", "Organização da fila de teste"), ("Situação observada", "Interrupções durante a passagem de turno"),
                             ("Fonte", "Visita ao setor fictício"), ("Providência imediata", "Reorganizar a passagem de turno")]:
            fill(label, value)
        button("Salvar levantamento")
        wait_for(lambda: js("return Array.from(document.querySelectorAll('article h5')).some(e=>e.textContent==='Organização da fila de teste')"),
                 "A observação salva não apareceu.")
        button("Voltar à atividade da Jornada")
        if not js("return document.activeElement.id.startsWith('journey-preliminary-')"):
            raise RuntimeError("O foco não retornou à atividade.")
        button("Editar andamento ou retomar rascunho")
        fill("Observações e justificativa", "Levantamento conferido na visita de teste")
        button("Guardar rascunho e fechar")
        button("Editar andamento ou retomar rascunho")
        wait_for(lambda: js("return document.querySelector('textarea[maxlength=\"2000\"]') && [...document.querySelectorAll('textarea')].some(el=>el.value==='Levantamento conferido na visita de teste')"),
                 "O rascunho privado não foi recuperado.")
        button("Salvar andamento")
        wait_for(lambda: js("return Array.from(document.querySelectorAll('summary')).some(e=>e.textContent==='Histórico da atividade (1)')"),
                 "O histórico não recebeu a revisão.")
        # Use the public invitation in another tab as a worker on a shared device.
        js("const d=[...document.querySelectorAll('summary')].find(e=>e.textContent==='Gerenciar coleta');d.parentElement.open=true")
        button("Iniciar teste do questionário")
        selector="return document.querySelector('input[readonly][value*=convite]')?.value"
        test_link=wait_for(lambda:js(selector),"Link de teste ausente.")
        button("Abrir coleta oficial")
        official=wait_for(lambda:(value if (value:=js(selector)) and value!=test_link else None),"Link oficial ausente.")
        desk=request("GET",path+"/window")
        visitor=request("POST",path+"/window/new",{"type":"tab"})["handle"]
        request("POST",path+"/window",{"handle":visitor})
        request("POST",path+"/url",{"url":test_link})
        wait_for(lambda:js("return document.body.innerText.includes('Convite indisponível')"),"O link de teste continuou ativo.")
        request("POST",path+"/url",{"url":official})
        begin = complete_questionnaire(js, button)
        button("Iniciar para outra pessoa")
        button(begin)
        if js("return !!document.querySelector('input:checked') || [...document.querySelectorAll('textarea')].some(e=>e.value)"):
            raise RuntimeError("O aparelho compartilhado conservou respostas anteriores.")
        request("DELETE",path+"/window")
        request("POST",path+"/window",{"handle":desk})
        answer_in_another_browser(front, api, official)
        add_synthetic_responses(api, front, official)
        button("Encerrar coleta")
        request("POST",path+"/alert/accept",{})
        wait_for(lambda: js("return document.body.innerText.includes('Coleta · Encerrada')"), "A coleta não encerrou.")
        js("const s=[...document.querySelectorAll('summary')].find(e=>e.textContent==='Resultados e matriz de riscos');s.click()")
        product="const s=[...document.querySelectorAll('select')].find(e=>e.querySelector('option[value=matrix]'));"
        wait_for(lambda: js(product+"if(!s)return false;s.value='matrix';s.dispatchEvent(new Event('change',{bubbles:true}));return true;"), "Produto da apuração ausente.")
        wait_for(lambda: js("return document.body.innerText.includes('Empresa toda · 8 concluídos')"), "A participação dos dois navegadores não foi conciliada.")
        button("Liberar · Matriz e inventário")
        wait_for(lambda: js("return document.body.innerText.includes('Retirar liberação · Matriz e inventário')"), "A liberação não foi registrada.")
        request("POST",path+"/refresh",{})
        button("Abrir matriz de risco liberada")
        wait_for(lambda: js(product+"return s?.value==='matrix' && document.activeElement.textContent==='Resultados e matriz de riscos' && [...document.querySelectorAll('caption')].some(e=>e.textContent.startsWith('Matriz 4'))"), "O atalho não abriu a matriz 4 × 4 do ciclo com foco na seção.")
        if not js("const cycles=[...document.querySelectorAll('label')].filter(x=>/^(Ciclo do painel|Ciclo avaliado)/.test(x.textContent)).map(x=>x.querySelector('select').value);return cycles.length===2 && cycles[0]===cycles[1]"):
            raise RuntimeError("O atalho abriu a matriz de outro ciclo.")
        width = js("return window.innerWidth")
        button("Sair deste dispositivo")
        wait_for(lambda: js("return !document.querySelector('section[aria-label=\"Painel da empresa\"]') && document.body.innerText.includes('Entrar com minha conta')"),
                 "A empresa permaneceu visível após a saída.")
        request("POST", path + "/url", {"url": api + "/test-jornada"})
        button("Entrar com minha conta")
        wait_for(lambda: js("return [...document.querySelectorAll('select')].some(el=>el.value==='1.4') && [...document.querySelectorAll('button')].some(el=>el.textContent==='Abrir levantamento preliminar')"),
                 "O aviso não abriu a atividade indicada após o login.")
        company = js("return fetch(arguments[0]+'/auth/session',{credentials:'include'}).then(r=>r.json()).then(p=>p.grants.find(g=>g.role==='client_admin').organization)", api)
        cycle = js("return [...document.querySelectorAll('label')].find(e=>e.textContent.startsWith('Ciclo do painel')).querySelector('select').value")
        for organization, selected, task, warning, action in [
            (company, cycle, "retirada", "A atividade indicada está indisponível", "Escolher outra atividade"),
            (company, str(uuid4()), "1.4", "O ciclo indicado está indisponível", "Escolher outro ciclo"),
            (str(uuid4()), cycle, "1.4", "A empresa indicada está indisponível", "Escolher outra empresa"),
        ]:
            js("window.location.hash=arguments[0]", f"empresa/{organization}/jornada/{selected}/{task}")
            wait_for(lambda: js("return document.body.innerText.includes(arguments[0])", warning), "Aviso de destino indisponível ausente.")
            if js("return [...document.querySelectorAll('button')].some(e=>e.offsetParent && e.textContent==='Editar andamento ou retomar rascunho')"):
                raise RuntimeError("Um destino indisponível abriu a edição de outra atividade.")
            button(action)
        button("Sair deste dispositivo")
        print(f"Firefox, viewport de {width}px: Jornada, rascunho, coleta oficial em dois perfis do Firefox, reinício para outra pessoa, matriz liberada e link de designação após novo login conferidos.")
    except RuntimeError:
        print("Estado da tela de teste:", js("return document.body.innerText.slice(-5000)"), file=sys.stderr)
        raise


def main():
    api_port, front_port, driver_port = available_ports(3)
    api, front = [f"https://127.0.0.1:{p}" for p in (api_port, front_port)]
    with tempfile.TemporaryDirectory() as tmp:
        directory = Path(tmp)
        build(directory, api)
        cmd = ["docker", "compose", "run", "--rm", "--no-deps", "-p", f"127.0.0.1:{api_port}:{api_port}",
               "-p", f"127.0.0.1:{front_port}:{front_port}", "-e", f"RUMO_BROWSER_API_PORT={api_port}",
               "-e", f"RUMO_BROWSER_FRONT_PORT={front_port}", "-e", "RUMO_BROWSER_DIR=/browser-check",
               "-v", str(directory) + ":/browser-check:ro", "api", "go", "test", "-count=1", "-tags", "rumo_oidc_test",
               "-run", "^TestBrowserInstallation$", "-v", "./cmd/api"]
        # The probe reaches the ephemeral HTTPS listener only through loopback.
        def ready():
            if backend.poll() is not None:
                raise RuntimeError("A instalação de teste encerrou antes da navegação.")
            with urlopen(api + "/healthz", context=ssl._create_unverified_context(), timeout=2) as res:
                return res.status == 200

        with subprocess.Popen(cmd, cwd=ROOT) as backend:
            try:
                wait_for(ready, "A API de teste não iniciou.", 90)
                with gecko_server(driver_port) as driver, firefox_session(driver) as browser:
                    browse(front, api, browser)
            finally:
                (directory / "finished").touch()
                if backend.wait(timeout=30) and not sys.exc_info()[0]:
                    raise RuntimeError("A instalação de teste não encerrou corretamente.")


if __name__ == "__main__":
    main()
