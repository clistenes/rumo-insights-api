"""Exercita o build estático, a autenticação e a Jornada no Firefox local com dados fictícios."""
import argparse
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
from urllib.error import HTTPError
from urllib.parse import parse_qs, urlsplit
from urllib.request import Request, urlopen
from uuid import uuid4
from zipfile import ZipFile, is_zipfile

from oidc_isolado import isolated_api
from navegador_interface import (
    ELEMENT, Keyboard, check_company_contacts, check_document_preview, check_inventory_and_plan, check_journey_evidence,
    check_portability, check_responsive_layout, check_visitor_navigation, invite_visitor, wait_for,
)

ROOT = Path(__file__).resolve().parents[1]
COLLECTION = """const c=[...document.querySelectorAll('summary')].find(el=>el.textContent==='Gerenciar coleta')?.parentElement;"""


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


def add_synthetic_responses(api, front, invitation):
    token = parse_qs(urlsplit(invitation).fragment)["convite"][0]
    headers = {"X-Rumo-Rehearsal": "1", "Authorization": "Survey " + token, "Origin": front, "Content-Type": "application/json"}
    tls = ssl._create_unverified_context()
    with urlopen(Request(api + "/survey", headers=headers), context=tls, timeout=10) as response:
        survey = json.load(response)
    items = survey["instrument"]["itens"]
    answers = {item["id"]: int(item["id"] == "1A") for item in items}
    for sector in survey["sectors"]:
        if sector["name"] not in ("Atendimento fictício", "Operações fictícias"):
            continue
        for _ in range(5):
            body = json.dumps({"key": str(uuid4()), "consent": True, "answers": answers, "sectorId": sector["id"]}).encode()
            with urlopen(Request(api + "/survey/submissions", data=body, headers=headers), context=tls, timeout=10) as response:
                if response.status != 204:
                    raise RuntimeError("Falha ao preparar a amostra fictícia para a matriz.")


def check_company_profile(front, browser):
    request,path,js,button=browser
    def wait(expression):
        wait_for(lambda:js('return '+expression),'esperava '+expression,25)
    def section(name):
        wait_for(lambda:js("const s=[...document.querySelectorAll('summary')].find(s=>s.textContent.trim()===arguments[0]);if(!s)return false;if(!s.parentElement.open)s.click();return true",name),name,25)
    def field(label):
        return wait_for(lambda:js("return [...document.querySelectorAll('label')].find(l=>l.textContent.trim()===arguments[0])?.querySelector('input,textarea')",label),label,20)
    def fill(label,value):
        element=field(label)
        request('POST',path+'/element/'+element[ELEMENT]+'/value',{'text':value})
    request('POST',path+'/window/rect',{'width':390,'height':844})
    request('POST',path+'/url',{'url':front})
    button('Entrar com minha conta')
    section('Empresa e campos')
    button('Cadastro completo')
    js("""const select=[...document.querySelectorAll('label')].find(l=>l.textContent.startsWith('Matriz de risco para novos ciclos')).querySelector('select');
        select.value='5';select.dispatchEvent(new Event('change',{bubbles:true}))""")
    fill('CNPJ','12345678000190')
    fill('CNAE principal','1234567')
    fill('Nome fantasia','Loja fictícia')
    fill('Número de trabalhadores','37')
    wait("document.body.innerText.includes('Rascunho guardado')")
    wait("[...document.querySelectorAll('input[type=number]')].some(i=>i.value==='37')")
    request('POST',path+'/refresh',{})
    section('Empresa e campos')
    wait("document.body.innerText.includes('Rascunho recuperado')")
    button('Cadastro completo')
    wait("[...document.querySelectorAll('input')].some(i=>i.value==='Loja fictícia')")
    button('Salvar cadastro')
    wait("document.body.innerText.includes('Cadastro salvo.')")
    wait("[...document.querySelectorAll('input')].some(i=>i.value==='12.345.678/0001-90')")
    wait("document.documentElement.scrollWidth<=window.innerWidth")
    section('Usuários e permissões')
    wait("document.body.innerText.includes('Seu acesso')")
    fill('Buscar pessoa por nome ou e-mail','não existe')
    wait("document.body.innerText.includes('Nenhuma pessoa encontrada.')")
    button('Limpar busca')
    wait("document.body.innerText.includes('Seu acesso')")
    section('Preparar novo ciclo')
    wait("document.querySelector('input[name=eligible]')?.value==='37'")
    wait("document.querySelector('select[name=matrixSize]')?.value==='5'")
    print('Firefox empresa e permissões OK',flush=True)


def check_rehearsal(browser, api, front, downloads, selector):
    request, path, js, button = browser
    button("Iniciar teste do questionário")
    first = wait_for(lambda: js(selector), "Link de teste ausente.")
    add_synthetic_responses(api, front, first)
    request("POST", path + "/refresh", {})
    wait_for(lambda: js(COLLECTION + """
        if(!c)return false;c.open=true;return c.innerText.includes('10 questionários de teste concluídos');"""),
        "As respostas descartáveis não apareceram no teste após atualizar a página.")
    wait_for(lambda: js(selector) == first, "O convite de teste não foi recuperado.")
    button("Encerrar e apurar teste")
    request("POST", path + "/alert/accept", {})
    result = """const r=document.querySelector('section[aria-label="Apuração do teste"]');"""
    wait_for(lambda: js(result + """return r?.innerText.includes('10 válidos') &&
        r.querySelector('h4').innerText.startsWith('TESTE · ') &&
        [...r.querySelectorAll('summary')].some(s=>s.textContent.includes('Matriz e inventário de riscos'));"""),
        "O teste não exibiu a apuração, o aviso TESTE e a matriz.")
    if js(selector):
        raise RuntimeError("O convite de teste permaneceu na tela após a apuração.")
    button("Baixar relatório técnico de teste · Word")
    report = wait_for(lambda: next((p for p in downloads.glob("TESTE-tecnico-*.docx") if is_zipfile(p)), None),
                      "O relatório de teste não foi baixado.")
    with ZipFile(report) as archive:
        if b"TESTE" not in archive.read("word/document.xml"):
            raise RuntimeError("Faltou identificar o relatório de teste no arquivo.")
    button("Reiniciar teste")
    request("POST", path + "/alert/accept", {})
    current = wait_for(lambda: (value if (value := js(selector)) and value != first else None),
                       "O reinício não substituiu o convite de teste.")
    wait_for(lambda: js(result + "return !r && document.body.innerText.includes('Teste aberto · 0 questionários de teste concluídos')"),
             "O reinício conservou respostas ou resultados do teste anterior.")
    return current


def check_monitor_opening(js):
    for title in ("Acesso do RH a este ciclo", "Convidar uma pessoa do RH"):
        wait_for(lambda: js(COLLECTION + """const d=[...c.querySelectorAll('summary')].find(e=>e.textContent===arguments[0]);
            if(!d)return false;d.parentElement.open=true;return true;""", title), "Acesso ausente: " + title)
    wait_for(lambda: js(COLLECTION + """const f=[...c.querySelectorAll('form')].find(f=>f.innerText.includes('Convidar para acompanhar este ciclo'));
        return f && f.querySelector('input[name=email]') && !f.querySelector('select[name=role]');"""),
        "A abertura não ofereceu o convite exclusivo de acompanhamento do RH.")
    print("Firefox · convite de acompanhamento do RH disponível na abertura.", flush=True)


@contextmanager
def gecko_server(port):
    with subprocess.Popen(["geckodriver", "--host", "127.0.0.1", "--port", str(port)],
                          stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL) as gecko:
        try:
            yield f"http://127.0.0.1:{port}"
        finally:
            gecko.terminate()


@contextmanager
def firefox_session(driver, downloads=None):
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
    options = {"args": ["-headless"], "prefs": {"dom.ipc.processCount": 2, "dom.ipc.processCount.webIsolated": 2}}
    if downloads:
        options["prefs"].update({"browser.download.folderList": 2, "browser.download.dir": str(downloads),
                                 "browser.helperApps.neverAsk.saveToDisk": "application/octet-stream,text/plain"})
    for attempt in range(3):
        try:
            session = request("POST", "/session", {"capabilities": {"alwaysMatch": {
                "browserName": "firefox", "pageLoadStrategy":"eager", "acceptInsecureCerts": True, "moz:firefoxOptions": options}}})
            break
        except RuntimeError as exc:
            if attempt == 2 or "Failed to decode response from marionette" not in str(exc):
                raise
            print("Firefox · a sessão não iniciou. Repetindo a abertura.", flush=True)
            time.sleep(2)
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
        failed = sys.exc_info()[0] is not None
        try:
            request("DELETE", path)
        except (RuntimeError, OSError):
            if not failed:
                raise


def start_questionnaire(js, button, sector):
    begin=wait_for(lambda:js("return document.querySelector('main form button')?.textContent"),"Termo e início ausentes.")
    if not js("""
        const select = document.querySelector('main form select');
        if (!select || select.value) return false;
        const option = [...select.options].find(o => o.text === arguments[0]);
        if (!option) return false;
        select.value = option.value;
        select.dispatchEvent(new Event('change', {bubbles: true}));
        return true;
    """, sector):
        raise RuntimeError("O seletor de setor não iniciou vazio com os setores da coleta.")
    button(begin)
    wait_for(lambda:js("return document.querySelectorAll('fieldset fieldset:has(input[type=radio])').length===5"),
             "Os itens da primeira página não apareceram.")


def answer_required_questions(js):
    for start in range(1, 41, 5):
        title = f"Perguntas {start} a {start + 4} de 40"
        wait_for(lambda: js("return document.activeElement.matches('h2') && document.activeElement.textContent === arguments[0]", title),
                 f"O foco não chegou à página {title}.")
        if js("return !!document.querySelector('input:checked')"):
            raise RuntimeError("Uma página nova abriu com respostas já marcadas.")
        js("""
            for (const group of document.querySelectorAll('fieldset fieldset')) {
                group.querySelectorAll('input[type=radio]')[1]?.click();
            }
            document.querySelector('main form').requestSubmit();
        """)
    wait_for(lambda: js("return document.activeElement.matches('h2') && document.activeElement.textContent.includes('abertas')"),
             "O foco não chegou às perguntas abertas.")
    if not js("const fields = [...document.querySelectorAll('textarea')]; return fields.length >= 2 && fields.every(f => f.value === '')"):
        raise RuntimeError("As perguntas abertas não começaram em branco.")


def complete_questionnaire(browser, sector, expect_retry=False):
    _, _, js, button = browser
    keyboard = Keyboard(browser)
    start_questionnaire(js, button, sector)
    answer_required_questions(js)
    if expect_retry:
        keyboard.tab_to("return document.querySelector('textarea')", "primeira resposta aberta")
        keyboard.type_text("Sugestão fictícia para o turno")
    keyboard.activate("button", "Enviar questionário")
    if expect_retry:
        wait_for(lambda: js("return document.activeElement.matches('button:enabled') && document.activeElement.textContent === 'Tentar enviar novamente'"),
                 "O foco não chegou à retentativa após a perda da confirmação.")
        if not js("""
            const field = document.querySelector('textarea');
            return field.matches(':disabled') && field.value === 'Sugestão fictícia para o turno'
                && document.querySelector('form button[type=button]').disabled;
        """):
            raise RuntimeError("A retentativa não preservou a resposta aberta e os controles de edição.")
        keyboard.press(keyboard.ENTER)
    wait_for(lambda: js("return document.activeElement.matches('h1') && document.activeElement.textContent === 'Questionário enviado'"),
             "O título de confirmação não recebeu o foco após o envio.")


def answer_in_another_browser(front, api, invitation):
    port, = available_ports(1)
    with gecko_server(port) as driver, firefox_session(driver) as browser:
        request, path, js, _ = browser
        request("POST",path+"/window/rect",{"width":1280,"height":900})
        request("POST",path+"/url",{"url":front})
        status = js("return fetch(arguments[0]+'/auth/session',{credentials:'include'}).then(r=>r.status)", api)
        if status != 401:
            raise RuntimeError("O segundo navegador recebeu uma sessão autenticada.")
        request("POST",path+"/url",{"url":invitation})
        complete_questionnaire(browser, "Operações fictícias")


def browse(front, api, browser, downloads, mailbox, check_expiry=False):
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
        check_journey_evidence(browser, downloads)
        # Use the public invitation in another tab as a worker on a shared device.
        js("const d=[...document.querySelectorAll('summary')].find(e=>e.textContent==='Gerenciar coleta');d.parentElement.open=true")
        selector="""return document.querySelector('input[readonly][value*="/coleta/#convite="]')?.value"""
        test_link=check_rehearsal(browser, api, front, downloads, selector)
        button("Abrir coleta oficial")
        request("POST",path+"/alert/accept",{})
        official=wait_for(lambda:(value if (value:=js(selector)) and value!=test_link else None),"Link oficial ausente.")
        request("POST",path+"/refresh",{})
        wait_for(lambda:js("const d=[...document.querySelectorAll('summary')].find(e=>e.textContent==='Gerenciar coleta');if(!d)return false;d.parentElement.open=true;return true"), "Gerenciar coleta ausente")
        wait_for(lambda:js(selector)==official,"O link oficial não foi recuperado nesta aba.")
        print("Firefox · recuperação do mesmo convite após atualizar a página.",flush=True)
        check_monitor_opening(js)
        desk=request("GET",path+"/window")
        visitor=request("POST",path+"/window/new",{"type":"tab"})["handle"]
        request("POST",path+"/window",{"handle":visitor})
        request("POST",path+"/url",{"url":test_link})
        wait_for(lambda:js("return document.body.innerText.includes('Convite indisponível')"),"O link de teste continuou ativo.")
        request("POST",path+"/url",{"url":official})
        complete_questionnaire(browser, "Atendimento fictício", expect_retry=True)
        Keyboard(browser).activate("button", "Iniciar para outra pessoa")
        wait_for(lambda: js("return document.activeElement.matches('h1') && document.activeElement.textContent === 'Questionário sobre o trabalho'"),
                 "A próxima pessoa não recebeu o foco no início da coleta.")
        start_questionnaire(js, button, "Operações fictícias")
        answer_required_questions(js)
        request("POST",path+"/window",{"handle":desk})
        answer_in_another_browser(front, api, official)
        add_synthetic_responses(api, front, official)
        button("Encerrar coleta")
        request("POST",path+"/alert/accept",{})
        wait_for(lambda: js("return document.body.innerText.includes('Coleta · Encerrada')"), "A coleta não encerrou.")
        request("POST", path + "/window", {"handle": visitor})
        Keyboard(browser).activate("button", "Enviar questionário")
        wait_for(lambda: js("return document.activeElement.matches('[role=status]') && document.activeElement.textContent.includes('Convite indisponível')"),
                 "O aviso de encerramento não recebeu o foco na aba que ainda estava preenchendo a coleta.")
        if js("return !!document.querySelector('main form, main textarea')"):
            raise RuntimeError("O formulário continuou na tela após o encerramento.")
        request("DELETE", path + "/window")
        request("POST", path + "/window", {"handle": desk})
        wait_for(lambda:js("return document.querySelector('.collective-alert')?.innerText==='Empresa toda · relato sob apuração'"),"Faltou o aviso coletivo no Painel.")
        js("const s=[...document.querySelectorAll('summary')].find(e=>e.textContent==='Resultados e matriz de riscos');s.click()")
        product="const s=[...document.querySelectorAll('select')].find(e=>e.querySelector('option[value=matrix]'));"
        wait_for(lambda: js(product+"if(!s)return false;s.value='matrix';s.dispatchEvent(new Event('change',{bubbles:true}));return true;"), "Produto da apuração ausente.")
        wait_for(lambda: js("return document.body.innerText.includes('Empresa toda · 12 concluídos')"), "A participação dos dois navegadores não foi conciliada.")
        button("Liberar · Matriz e inventário")
        wait_for(lambda: js("return document.body.innerText.includes('Retirar liberação · Matriz e inventário')"), "A liberação não foi registrada.")
        request("POST",path+"/refresh",{})
        button("Abrir matriz de risco liberada")
        wait_for(lambda: js(product+"return s?.value==='matrix' && document.activeElement.textContent==='Resultados e matriz de riscos' && [...document.querySelectorAll('caption')].some(e=>e.textContent.startsWith('Matriz 4'))"), "O atalho não abriu a matriz 4 × 4 do ciclo com foco na seção.")
        if not js("const cycles=[...document.querySelectorAll('label')].filter(x=>/^(Ciclo do painel|Ciclo avaliado)/.test(x.textContent)).map(x=>x.querySelector('select').value);return cycles.length===2 && cycles[0]===cycles[1]"):
            raise RuntimeError("O atalho abriu a matriz de outro ciclo.")
        keyboard = Keyboard(browser)
        cycle = js("return [...document.querySelectorAll('label')].find(l => l.textContent.startsWith('Ciclo do painel')).querySelector('select').value")
        company = js("return fetch(arguments[0]+'/auth/session',{credentials:'include'}).then(r=>r.json()).then(p=>p.grants.find(g=>g.role==='client_admin').organization)", api)
        organization = f"{api}/auth/organizations/{company}"
        check_inventory_and_plan(keyboard, organization + "/plans/" + cycle, cycle, downloads)
        documents = organization + "/dashboard/" + cycle + "/documents"
        check_document_preview(keyboard, documents)
        invitation, address = invite_visitor(keyboard, documents, mailbox, front)
        check_company_contacts(keyboard)
        check_portability(browser, cycle, company, downloads, check_expiry)
        width = js("return window.innerWidth")
        check_responsive_layout(front, browser)
        for label, expected in (("Resultados do questionário", "results"), ("Matriz de risco", "matrix")):
            wait_for(lambda: js("""
                const item = [...document.querySelectorAll('nav button')].find(b=>b.textContent.trim()===arguments[0]);
                if (!item) return false;
                item.click();
                return true;
            """, label), "Destino ausente no menu da empresa · " + label)
            wait_for(lambda: js(product + "return s?.value===arguments[0] && !!s.closest('[data-current-panel]')", expected),
                     "O menu não selecionou o produto no ciclo · " + label)
        button("Voltar à visão geral")
        button("Sair deste dispositivo")
        wait_for(lambda: js("return !document.querySelector('section[aria-label=\"Painel da empresa\"]') && document.body.innerText.includes('Entrar com minha conta')"),
                 "A empresa permaneceu visível após a saída.")
        request("POST", path + "/url", {"url": api + "/test-jornada"})
        button("Entrar com minha conta")
        wait_for(lambda: js("return [...document.querySelectorAll('select')].some(el=>el.value==='1.4') && [...document.querySelectorAll('button')].some(el=>el.textContent==='Abrir levantamento preliminar')"),
                 "O aviso não abriu a atividade indicada após o login.")
        if not js("return [...document.querySelectorAll('label')].find(e=>e.textContent.startsWith('Ciclo do painel')).querySelector('select').value === arguments[0]", cycle):
            raise RuntimeError("O aviso de designação abriu outro ciclo após o novo login.")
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
        check_visitor_navigation(front, browser, invitation, address, mailbox)
        print(f"Firefox, viewport de {width}px: Jornada, rascunho, coleta oficial em dois perfis do Firefox, reinício para outra pessoa, matriz liberada e link de designação após novo login conferidos.")
    except RuntimeError:
        try:
            print("Estado da tela de teste:", js("return document.body.innerText.slice(-5000)"), file=sys.stderr)
        except (RuntimeError, OSError):
            # Preserve the original error when the browser has disconnected.
            print("O navegador não respondeu à consulta de diagnóstico.", file=sys.stderr)
        raise


def check_idle_session(front, browser):
    workspace = """return !!document.querySelector('section[aria-label="Painel da empresa"]')"""
    signed_out = """return !document.querySelector('section[aria-label="Painel da empresa"]') &&
        [...document.querySelectorAll('button')].some(b=>b.textContent==='Entrar com minha conta')"""

    def login(profile):
        request, path, js, button = profile
        request("POST", path + "/url", {"url": front})
        button("Entrar com minha conta")
        button("Consultar Jornada")
        wait_for(lambda: js("return document.body.innerText.includes('Iniciar Jornada deste ciclo')"),
                 "A conta do ensaio de inatividade não entrou na Jornada.")

    def at(start, minutes):
        while (remaining := start + minutes * 60 - time.monotonic()) > 0:
            time.sleep(min(60, remaining))

    login(browser)
    started = time.monotonic()
    js = browser[2]
    print("Firefox · Jornada aberta. Iniciado o ensaio de inatividade de 30 minutos.", flush=True)
    at(started, 20)
    port, = available_ports(1)
    with gecko_server(port) as driver, firefox_session(driver) as second:
        login(second)
        at(started, 29)
        if not js(workspace) or not second[2](workspace):
            raise RuntimeError("Uma sessão desapareceu antes do limite de inatividade.")
        at(started, 30)
        wait_for(lambda: js(signed_out),
                 "A atualização automática manteve a Jornada visível após a expiração.", timeout=95)
        if not second[2](workspace):
            raise RuntimeError("A expiração da primeira sessão retirou o painel da segunda.")
        elapsed = (time.monotonic() - started) / 60
        print(f"Firefox · painel da sessão ociosa retirado, segunda sessão preservada. Ensaio de {elapsed:.1f} minutos.", flush=True)

        login(browser)
        second[3]("Sair deste dispositivo")
        wait_for(lambda: second[2](signed_out), "A saída local não retirou o painel da segunda sessão.")
        browser[0]("POST", browser[1] + "/refresh", {})
        wait_for(lambda: js(workspace), "A primeira sessão perdeu acesso após a saída na segunda.")
        login(second)
        browser[3]("Sair de todos os dispositivos")
        wait_for(lambda: js(signed_out), "A saída global manteve a empresa visível no primeiro perfil.")
        wait_for(lambda: second[2](signed_out), "A sessão remota continuou exibindo a empresa após a saída global.", timeout=95)
        second[0]("POST", second[1] + "/refresh", {})
        wait_for(lambda: second[2](signed_out), "O painel da empresa reapareceu ao recarregar a sessão encerrada.")
        print("Firefox · saída local manteve o outro perfil ativo e saída global retirou o painel dos dois perfis.", flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    long_test = parser.add_mutually_exclusive_group()
    long_test.add_argument("--cadastro", action="store_true", help="testar cadastro, rascunho, permissões e preferências para ciclos")
    long_test.add_argument("--inatividade", action="store_true", help="verificar a expiração real de 30 minutos em dois perfis locais")
    long_test.add_argument("--prazo-portabilidade", action="store_true", help="aguardar os 15 minutos do pedido de exportação e da prévia")
    args = parser.parse_args()
    api_port, front_port, driver_port = available_ports(3)
    api, front = [f"https://127.0.0.1:{p}" for p in (api_port, front_port)]
    with tempfile.TemporaryDirectory() as tmp, isolated_api(api_port, front_port) as isolated:
        directory = Path(tmp)
        build(directory, api)
        mailbox = directory / "inbox.jsonl"
        mailbox.touch(mode=0o600)
        (directory / "out" / "aceite-viewport.html").write_text(
            '<!doctype html><html lang="pt-BR"><title>Conferência de largura</title>'
            '<body style="margin:0"><iframe title="Aplicação" src="/" style="height:844px;border:0"></iframe></body></html>')
        cmd = [*isolated, "-e", f"RUMO_BROWSER_API_PORT={api_port}",
               "-e", f"RUMO_BROWSER_FRONT_PORT={front_port}", "-e", "RUMO_BROWSER_DIR=/browser-check",
               "-e", f"RUMO_BROWSER_IDLE_TEST={int(args.inatividade)}",
               "-e", f"RUMO_BROWSER_PORTABILITY_TEST={int(args.prazo_portabilidade)}", "-v", str(directory) + ":/browser-check:ro",
               "-e", f"RUMO_BROWSER_DROP_RECEIPT={int(not args.inatividade)}",
               "-e", "RUMO_BROWSER_MAILBOX=/browser-inbox", "-v", str(mailbox) + ":/browser-inbox",
               "rumo-api-dev-api", "go", "test", "-count=1", "-timeout", "36m" if args.inatividade or args.prazo_portabilidade else "11m", "-tags", "rumo_oidc_test",
               "-run", "^TestBrowserInstallation$", "-v", "./cmd/api"]
        # The probe reaches the ephemeral HTTPS listener only through loopback.
        def ready():
            if backend.poll() is not None:
                raise RuntimeError("A instalação de teste encerrou antes da navegação.")
            with urlopen(api + "/healthz", context=ssl._create_unverified_context(), timeout=2) as res:
                return res.status == 200

        with subprocess.Popen(cmd, cwd=ROOT) as backend:
            try:
                wait_for(ready, "A API de teste não iniciou.", 240)
                with tempfile.TemporaryDirectory(dir=ROOT, prefix="aceite-download-") as downloads:
                    with gecko_server(driver_port) as driver, firefox_session(driver, downloads) as browser:
                        if args.cadastro:
                            check_company_profile(front, browser)
                        elif args.inatividade:
                            check_idle_session(front, browser)
                        else:
                            browse(front, api, browser, Path(downloads), mailbox, args.prazo_portabilidade)
            finally:
                (directory / "finished").touch()
                if backend.wait(timeout=30) and not sys.exc_info()[0]:
                    raise RuntimeError("A instalação de teste não encerrou corretamente.")


if __name__ == "__main__":
    main()
