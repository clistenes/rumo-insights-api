"""Percursos de teclado e conferência de largura da interface no Firefox."""
import base64
import json
import re
import time
import zipfile
from datetime import datetime, timedelta, timezone
from email import message_from_bytes, policy
from urllib.error import URLError
from uuid import uuid4

ELEMENT = "element-6066-11e4-a52e-4f735466cecf"


def enter_demo(browser, token):
    _, _, js, button = browser
    wait_for(lambda: js("""const select = document.querySelector('.login select');
        if (!select || select.disabled || ![...select.options].some(option=>option.value===arguments[0])) return false;
        select.value=arguments[0];
        select.dispatchEvent(new Event('change', {bubbles:true}));
        return true;""", token), "Perfil de demonstração indisponível.")
    if js("return window.self!==window.top"):
        js("document.querySelector('.login button[type=submit]').focus()")
        keyboard = Keyboard(browser)
        keyboard.press(keyboard.ENTER)
    else:
        button("Entrar na demonstração")
    wait_for(lambda: js("""return document.querySelector('.v8-context select')?.value===arguments[0] &&
        [...document.querySelectorAll('button')].some(b=>b.textContent==='Atualizar acesso' && !b.disabled)""", token),
        "A área do perfil não abriu.")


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


class Keyboard:
    TAB, ENTER, SHIFT, UP, DOWN, ESCAPE = "\ue004", "\ue007", "\ue008", "\ue013", "\ue015", "\ue00c"

    def __init__(self, browser):
        self.request, self.path, self.js, _ = browser

    def press(self, key, reverse=False):
        keys = [self.SHIFT, key] if reverse else [key]
        events = [{"type": "keyDown", "value": k} for k in keys]
        events.extend({"type": "keyUp", "value": k} for k in reversed(keys))
        self.request("POST", self.path + "/actions", {"actions": [{"type": "key", "id": "keyboard", "actions": events}]})

    def type_text(self, text):
        events = [{"type": action, "value": char} for char in text for action in ("keyDown", "keyUp")]
        self.request("POST", self.path + "/actions", {"actions": [{"type": "key", "id": "keyboard", "actions": events}]})

    def tab_to(self, element_script, description, reverse=False):
        target = wait_for(lambda: self.js(element_script), "Controle ausente: " + description)
        for _ in range(80):
            if self.js("return document.activeElement === arguments[0]", target):
                return
            self.press(self.TAB, reverse)
        raise RuntimeError("O teclado não alcançou " + description)

    def activate(self, tag, label, reverse=False):
        selector = "return [...document.querySelectorAll(" + json.dumps(tag) + ")].find(e => e.textContent === " + json.dumps(label) + ")"
        self.tab_to(selector, label, reverse)
        self.press(self.ENTER)


def post_fixture(js, url, body):
    status = js("""return fetch(arguments[0], {method:'POST', credentials:'include',
        headers:{'Content-Type':'application/json'}, body:JSON.stringify(arguments[1])}).then(r=>r.status)""", url, body)
    if status != 204:
        raise RuntimeError(f"Falha ao preparar o cenário em {url} (HTTP {status}).")


def check_journey_evidence(browser, downloads):
    request, path, js, button = browser
    keyboard = Keyboard(browser)
    activity = "return [...document.querySelectorAll('select')].find(s=>s.querySelector('option[value=\"1.4\"]'))"
    upload = downloads / "originais" / "ata-ficticia.txt"
    upload.parent.mkdir()
    upload.write_bytes(("Ata fictícia da Jornada " + str(uuid4())).encode())
    file_input = js("return document.querySelector('input[type=file][name=file]')")
    request("POST", path + "/element/" + file_input[ELEMENT] + "/value", {"text": str(upload)})
    button("Anexar evidência")
    wait_for(lambda: js("return document.body.innerText.includes('Baixar ata-ficticia.txt')"), "O anexo não apareceu na atividade.")
    keyboard.tab_to(activity, "o seletor de atividades", reverse=True)
    keyboard.press(keyboard.UP)
    wait_for(lambda: js("return document.activeElement.value === '1.3'"), "O seletor não abriu a atividade anterior.")
    keyboard.tab_to("return document.querySelector('select[name=existing]')", "o vínculo com um original existente")
    keyboard.press(keyboard.DOWN)
    keyboard.activate("button", "Vincular evidência existente")
    wait_for(lambda: js("return document.body.innerText.includes('Baixar ata-ficticia.txt')"), "O vínculo não apareceu na segunda atividade.")
    button("Editar andamento ou retomar rascunho")
    note = wait_for(lambda: js("return document.querySelector('form[data-journey-dirty] textarea')"), "A edição da atividade não abriu.")
    request("POST", path + "/element/" + note[ELEMENT] + "/value", {"text": "Anotação ainda em edição"})
    keyboard.activate("summary", "Evidências e atas do ciclo")
    keyboard.activate("button", "Abrir atividade · Levantar perigos evidentes")
    keyboard.activate("dialog[open] button", "Continuar editando")
    if not js("return arguments[0].value === 'Anotação ainda em edição' && document.activeElement.textContent === 'Abrir atividade · Levantar perigos evidentes'", note):
        raise RuntimeError("Cancelar a troca de atividade não preservou a anotação e o foco no atalho.")
    keyboard.press(keyboard.ENTER)
    keyboard.activate("dialog[open] button", "Descartar alterações")
    wait_for(lambda: js("return document.activeElement.tagName === 'SELECT' && document.activeElement.value === '1.4'"),
             "Abrir a atividade pelo vínculo da ata não levou o foco ao seletor de destino.")
    keyboard.activate("button", "Baixar " + upload.name)
    result = downloads / upload.name
    wait_for(lambda: result.is_file() and result.read_bytes() == upload.read_bytes(), "O arquivo da atividade de destino difere do original.")
    print("Firefox · ata em duas atividades, cancelamento com edição preservada, retorno pelo teclado e bytes do original conferidos.", flush=True)


def check_inventory_and_plan(keyboard, project, cycle, downloads):
    js = keyboard.js
    measure, execution = str(uuid4()), str(uuid4())
    title = "Conferir passagem de turno"
    name = "evidencia-do-turno.txt"
    original = ("Registro fictício do ciclo " + cycle).encode()

    plan = js("return fetch(arguments[0],{credentials:'include'}).then(r=>r.json())", project)
    sectors = [sector["id"] for sector in plan["sectors"]]
    owner = next(person["id"] for person in plan["candidates"] if person["name"] == "Administração de teste")
    if len(sectors) != 7:
        raise RuntimeError("O ciclo do Plano precisa dos sete setores fictícios.")
    post_fixture(js, project + "/prevention/decisions", {"id": measure, "title": title, "decision": "create"})
    for index in range(10):
        row = {"id": str(uuid4()), "measure": measure, "status": "planned", "accounts": [owner],
               "sector": sectors[index % len(sectors)], "due": "2026-12-04"}
        if index == 0:
            row.update(id=execution, status="completed", started="2026-12-03", finished="2026-12-04",
                       proof={"name": name, "data": base64.b64encode(original).decode()})
        post_fixture(js, project + "/executions", row)

    filter_control = "return [...document.querySelectorAll('label')].find(l => l.textContent.startsWith('Filtrar recorte'))?.querySelector('select')"
    scope_names = """return [...document.querySelectorAll('summary')].filter(s =>
        s.textContent.endsWith('respostas válidas')).map(s => s.textContent.split(' · ')[0]).sort()"""
    all_scopes = ["Atendimento fictício", "Empresa toda", "Operações fictícias"]
    keyboard.tab_to(filter_control, "o filtro de recortes")
    if js(scope_names) != all_scopes:
        raise RuntimeError("O inventário não exibiu os três recortes divulgáveis.")
    selected_sector = js("return document.activeElement.options[1].text")
    if selected_sector not in ("Atendimento fictício", "Operações fictícias"):
        raise RuntimeError("O filtro não oferece um setor divulgável.")
    keyboard.press(keyboard.DOWN)
    wait_for(lambda: js(scope_names) == [selected_sector], "O inventário não aplicou o filtro setorial.")
    keyboard.press(keyboard.TAB)
    if js("return document.activeElement.textContent") != "Limpar filtros":
        raise RuntimeError("O comando Limpar filtros não sucede o seletor no teclado.")
    keyboard.press(keyboard.ENTER)
    wait_for(lambda: js(scope_names) == all_scopes, "Limpar filtros não restaurou os recortes.")
    keyboard.activate("summary", "Medidas e execuções do plano", reverse=True)
    keyboard.activate("summary", title + " · 10 execuções em 7 setores")
    proof_button = "return [...document.querySelectorAll('button')].find(b => b.textContent === 'Baixar " + name + "')"
    keyboard.tab_to(proof_button, "a evidência da medida")
    keyboard.press(keyboard.TAB)
    keyboard.press(keyboard.TAB, reverse=True)
    if not js("return document.activeElement.textContent === arguments[0]", "Baixar " + name):
        raise RuntimeError("O foco não voltou à evidência da execução.")
    keyboard.press(keyboard.ENTER)
    downloaded = downloads / name
    wait_for(lambda: downloaded.is_file() and downloaded.read_bytes() == original,
             "O arquivo baixado pelo teclado difere da evidência do ciclo.")
    print("Firefox · filtros do inventário, medida e download da evidência do ciclo conferidos pelo teclado.", flush=True)


def check_document_invitations(keyboard, documents):
    js = keyboard.js
    address = f"prazo-{uuid4()}@example.test"
    expires = datetime.now(timezone.utc) + timedelta(seconds=22)
    post_fixture(js, documents + "/invitations", {"id": str(uuid4()), "email": address,
                                                  "revision": 1, "expires": expires.isoformat()})
    keyboard.activate("summary", "Convites individuais")
    keyboard.tab_to("return [...document.querySelectorAll('label')].find(l => l.textContent === 'E-mail do visitante')?.querySelector('input')",
                    "o e-mail do visitante")
    keyboard.type_text("rascunho@example.test")
    keyboard.tab_to("return document.querySelector('button[data-invite]')", "a revogação do convite documental")
    time.sleep(max(0, (expires - datetime.now(timezone.utc)).total_seconds() - 2))
    if not js("return document.activeElement.textContent === 'Revogar convite'"):
        raise RuntimeError("A revogação perdeu o foco antes do vencimento.")
    wait_for(lambda: js("""const row = document.activeElement.closest('article');
        return document.activeElement.matches('p') && document.activeElement.textContent.startsWith('Vencido') &&
            row?.textContent.includes(arguments[0]) && !row.querySelector('button') &&
            row.closest('details').querySelector('input[type=email]').value === 'rascunho@example.test';""", address),
        "O vencimento não preservou o rascunho e o foco na situação do convite.", timeout=5)
    keyboard.activate("summary", "Convites individuais", reverse=True)
    print("Firefox · vencimento do convite no painel, foco e e-mail em edição conferidos.", flush=True)


def check_document_preview(keyboard, documents):
    js = keyboard.js
    selected, other = str(uuid4()), str(uuid4())
    post_fixture(js, documents + "/pathway", {"revision": 0, "pathway": "pgr"})
    for document, title in [(selected, "Avaliação para apresentação"), (other, "Avaliação de uso interno")]:
        post_fixture(js, documents + "/aep", {"id": document, "title": title, "pathwayRevision": 1,
                                               "file": {"name": "avaliacao.txt", "data": "QXRh"}})
    post_fixture(js, documents + "/selection", {"revision": 0, "items": [{"id": selected, "download": False}]})
    keyboard.activate("summary", "Documentos do ciclo")
    keyboard.activate("summary", "Documentos compartilhados — acesso externo")
    wait_for(lambda: js("""const title='Avaliação para apresentação';
        const list=[...document.querySelectorAll('article h5')].find(h=>h.textContent.startsWith(title))?.closest('article');
        const choice=[...document.querySelectorAll('label')].find(l=>l.textContent.startsWith(title) && l.querySelector('select'));
        const status=list?.querySelector('.document-status')?.textContent;
        return status==='Situação · Original registrado' && choice?.querySelector('.document-status')?.textContent===status &&
            [...choice.querySelectorAll('span')].some(s=>s.textContent.startsWith('Arquivos · ') && s.textContent.includes('avaliacao.txt'));
        """), "A situação do documento divergiu entre a lista e o seletor ou o arquivo não foi identificado à parte.")
    check_document_invitations(keyboard, documents)
    keyboard.activate("button", "Apresentar seleção salva", reverse=True)
    wait_for(lambda: js("""const d = document.querySelector('dialog[open]');
        return d?.querySelector('button') === document.activeElement &&
            d.querySelectorAll('article').length === 1 && d.innerText.includes('Avaliação para apresentação') &&
            !d.innerText.includes('Avaliação de uso interno');"""), "Prévia ou foco inicial divergente.")
    for key in (keyboard.ESCAPE, keyboard.ENTER):
        keyboard.press(key)
        wait_for(lambda: js("""return !document.querySelector('dialog[open]') &&
            document.activeElement.textContent === 'Apresentar seleção salva'"""), "Fechar a prévia não devolveu o foco à apresentação.")
        keyboard.press(keyboard.ENTER)
        wait_for(lambda: js("return document.querySelector('dialog[open] button') === document.activeElement"),
                 "O comando de fechar a prévia não recebeu foco.")
    if not js("return [...document.querySelectorAll('button')].find(b => b.textContent === 'Exportar originais em ZIP')?.disabled"):
        raise RuntimeError("A seleção somente para leitura habilitou a exportação.")
    keyboard.press(keyboard.ESCAPE)
    wait_for(lambda: js("return document.activeElement.textContent === 'Apresentar seleção salva'"),
             "A apresentação não devolveu o foco antes da troca de revisão.")
    added = str(uuid4())
    post_fixture(js, documents + "/aep", {"id": added, "title": "Avaliação posterior", "pathwayRevision": 1,
                                          "file": {"name": "avaliacao.txt", "data": "QUVQ"}})
    post_fixture(js, documents + "/selection", {"revision": 1, "items": [{"id": added, "download": True}]})
    keyboard.press(keyboard.ENTER)
    wait_for(lambda: js("""const section = document.activeElement.closest('details');
        return !document.querySelector('dialog[open]') &&
            document.activeElement.textContent === 'Documentos compartilhados — acesso externo' &&
            section.querySelector('[role=status]').textContent.includes('A seleção mudou') &&
            [...section.querySelectorAll('label')].some(l => l.textContent.includes('Avaliação posterior') &&
                l.querySelector('select')?.value === 'download');"""),
        "A apresentação abriu uma revisão diferente da exibida no formulário.")
    keyboard.activate("button", "Salvar seleção")
    wait_for(lambda: js("""const section = document.activeElement.closest('details');
        return document.activeElement.textContent === 'Documentos compartilhados — acesso externo' &&
            section.innerText.includes('revisão 3') &&
            section.querySelector('input[type=email]')?.value === 'rascunho@example.test';"""),
        "Salvar a revisão perdeu o foco da seção ou o e-mail em edição.")
    saved = js("return fetch(arguments[0],{credentials:'include'}).then(r=>r.json())", documents + "/selection")
    if [(doc["id"], doc["download"]) for doc in saved["documents"]] != [(added, True)]:
        raise RuntimeError("Salvar a seleção perdeu a versão incluída em outra sessão ou alterou sua permissão.")
    keyboard.activate("button", "Apresentar seleção salva")
    wait_for(lambda: js("""const d = document.querySelector('dialog[open]');
        return d?.querySelectorAll('article').length === 1 && d.innerText.includes('Avaliação posterior') &&
            !d.innerText.includes('Avaliação para apresentação');"""),
        "A segunda abertura não apresentou a revisão conferida.")
    post_fixture(js, documents + "/selection", {"revision": 3, "items": []})
    wait_for(lambda: js("""return !document.querySelector('dialog[open]') &&
        !document.querySelector('dialog article') &&
        document.activeElement.textContent === 'Documentos compartilhados — acesso externo'"""),
             "A atualização da seleção não fechou a prévia com foco na seção documental.")
    print("Firefox · prévia documental, retorno pelo teclado e retirada da seleção conferidos.", flush=True)
    plan = str(uuid4())
    post_fixture(js, documents + "/inventory", {"id": str(uuid4()), "pathwayRevision": 1})
    post_fixture(js, documents + "/plan", {"id": plan, "pathwayRevision": 1})
    post_fixture(js, documents + "/selection", {"revision": 4, "items": [{"id": plan, "download": True}]})


def check_closed_export(keyboard):
    js = keyboard.js
    # Keep a completed response pending across the panel's unmount.
    js("""const receive = Response.prototype.blob;
        Response.prototype.blob = async function() {
            const data = await receive.call(this);
            if (this.url.endsWith('/archive')) {
                Response.prototype.blob = receive;
                await new Promise(resolve => window.finishArchive = resolve);
            }
            return data;
        };""")
    keyboard.activate("button", "Baixar histórico em ZIP")
    wait_for(lambda: js("return typeof window.finishArchive === 'function'"), "A transferência do ZIP não começou.")
    keyboard.activate("summary", "Exportar documentação e histórico", reverse=True)
    wait_for(lambda: js("return ![...document.querySelectorAll('button')].some(b => b.textContent === 'Baixar histórico em ZIP')"),
             "O fechamento manteve o pedido de exportação.")
    if js("""const click = HTMLAnchorElement.prototype.click;
        let saved = false;
        HTMLAnchorElement.prototype.click = function() { saved = true; };
        window.finishArchive();
        delete window.finishArchive;
        return new Promise(resolve => setTimeout(() => {
            HTMLAnchorElement.prototype.click = click;
            resolve(saved);
        }, 0))"""):
        raise RuntimeError("O navegador tentou salvar o ZIP após o fechamento da exportação.")
    keyboard.press(keyboard.ENTER)


def check_portability(browser, cycle, company, downloads, check_expiry):
    request, path, js, _ = browser
    keyboard = Keyboard(browser)
    summary = wait_for(lambda: js("return [...document.querySelectorAll('summary')].find(s => s.textContent === 'Situação contratual da empresa')"),
                       "A consulta contratual da empresa não apareceu.")
    request("POST", path + "/element/" + summary[ELEMENT] + "/click", {})
    keyboard.activate("summary", "Exportar documentação e histórico")
    cycle_input = "document.querySelector('input[type=checkbox][value=\"" + cycle + "\"]')"
    keyboard.tab_to("return " + cycle_input,
                    "o ciclo para exportação")
    keyboard.press(" ")
    if not js("return " + cycle_input + ".closest('label').textContent.includes(arguments[0])", cycle[:8]):
        raise RuntimeError("O formulário de exportação não mostrou o código do ciclo.")
    keyboard.activate("button", "Preparar exportação")
    check_closed_export(keyboard)
    keyboard.tab_to("return " + cycle_input, "o ciclo após reabrir a exportação")
    keyboard.press(" ")
    keyboard.activate("button", "Preparar exportação")
    keyboard.activate("button", "Baixar histórico em ZIP")
    archive = downloads / f"historico-{company}.zip"
    wait_for(lambda: archive.is_file() and zipfile.is_zipfile(archive), "O ZIP da empresa não chegou ao navegador.")
    with zipfile.ZipFile(archive) as package:
        item, = json.loads(package.read("manifesto.json"))["cycles"]
        if item["id"] != cycle or item["snapshot"]["participation"]["completed"] != 12:
            raise RuntimeError("O ciclo ou a participação do ZIP diverge do painel.")
        minutes, = [f for f in item["files"] if f["name"] == "ata-ficticia.txt"]
        if package.read(minutes["entry"]) != (downloads / "originais" / minutes["name"]).read_bytes():
            raise RuntimeError("A ata incluída no ZIP diverge do original da Jornada.")
    keyboard.activate("summary", "Recuperar histórico da empresa")
    upload = wait_for(lambda: js("return document.querySelector('input[type=file][accept*=zip]')"),
                      "Campo para carregar o ZIP ausente.")
    request("POST", path + "/element/" + upload[ELEMENT] + "/value", {"text": str(archive)})
    keyboard.activate("button", "Conferir pacote")
    wait_for(lambda: js("""const preview = [...document.querySelectorAll('section')].find(s => s.querySelector(':scope > h4')?.textContent === 'Prévia da recuperação');
        return preview?.querySelector('li')?.textContent.includes('Ciclo do navegador') && preview.textContent.includes(arguments[0]) &&
            preview.textContent.includes('Já existe') && preview.querySelector('button').disabled;""", cycle[:8]),
             "A prévia não reconheceu o ciclo existente.")
    print("Firefox · ZIP da empresa, ata da Jornada e prévia do ciclo já existente conferidos.", flush=True)
    if check_expiry:
        keyboard.tab_to("return [...document.querySelectorAll('button')].find(b => b.textContent === 'Baixar histórico em ZIP')",
                        "o download que vai vencer", reverse=True)
        print("Firefox · aguardando a validade real do pedido e da prévia.", flush=True)
        time.sleep(14 * 60)
        if not js("return document.activeElement.textContent === 'Baixar histórico em ZIP' && [...document.querySelectorAll('h4')].some(h => h.textContent === 'Prévia da recuperação')"):
            raise RuntimeError("Pedido ou prévia saíram da página antes do vencimento.")
        wait_for(lambda: js("""return document.activeElement.textContent === 'Preparar exportação'
            && ![...document.querySelectorAll('button')].some(b => b.textContent === 'Baixar histórico em ZIP')
            && ![...document.querySelectorAll('h4')].some(h => h.textContent === 'Prévia da recuperação')"""),
                 "Pedido e prévia não venceram em tela com o foco no preparo de uma nova exportação.", timeout=90)
        if not js("return " + cycle_input + "?.checked && document.querySelector('input[type=file][accept*=zip]').files[0]?.name === arguments[0]", archive.name):
            raise RuntimeError("O vencimento perdeu a seleção do ciclo ou do ZIP.")
        keyboard.press(keyboard.ENTER)
        wait_for(lambda: js("return [...document.querySelectorAll('button')].some(b => b.textContent === 'Baixar histórico em ZIP')"),
                 "Não foi possível preparar a exportação novamente.")
        keyboard.activate("button", "Conferir pacote")
        wait_for(lambda: js("return [...document.querySelectorAll('h4')].some(h => h.textContent === 'Prévia da recuperação')"),
                 "Não foi possível conferir novamente o mesmo ZIP.")


def check_company_contacts(keyboard):
    js = keyboard.js
    keyboard.activate("summary", "Contatos da empresa")
    keyboard.tab_to("return [...document.querySelectorAll('label')].find(l => l.textContent === 'Nome do contato')?.querySelector('input')",
                    "o nome do contato")
    keyboard.type_text("Contato do aceite")
    keyboard.activate("button", "Cadastrar contato")
    wait_for(lambda: js("return [...document.querySelectorAll('li')].some(li => li.textContent === 'Contato do aceite · Sem conta')"),
             "O cadastro por teclado não apareceu entre os contatos da empresa.")
    print("Firefox · cadastro do contato da empresa pelo teclado conferido.", flush=True)
    keyboard.activate("summary", "Convidar pessoas para a empresa")
    keyboard.tab_to("return [...document.querySelectorAll('label')].find(l => l.textContent.trim() === 'Nome da pessoa')?.querySelector('input')",
                    "o nome da pessoa convidada")
    keyboard.type_text("Pessoa convidada")
    keyboard.press(keyboard.TAB)
    keyboard.type_text("pessoa@example.test")
    keyboard.press(keyboard.TAB)
    keyboard.press("\ue010")  # End selects the last role in the native select.
    if not js("return document.activeElement.value === 'plan_member'"):
        raise RuntimeError("O teclado não selecionou a equipe do plano.")
    keyboard.activate("button", "Criar convite individual")
    keyboard.activate("summary", "Pessoa convidada · Aguardando aceite")
    keyboard.tab_to("""const person = [...document.querySelectorAll('summary')].find(s => s.textContent === 'Pessoa convidada · Aguardando aceite');
        return person?.parentElement.querySelector('button');""", "a revogação do convite da equipe do plano")
    keyboard.press(keyboard.ENTER)
    wait_for(lambda: js("""const s = [...document.querySelectorAll('summary')].find(e => e.textContent === 'Pessoa convidada · Revogado');
        return s && !s.parentElement.querySelector('input[readonly]');"""), "O convite revogado conservou o link de aceite.")
    print("Firefox · convite da equipe do plano criado e revogado pelo teclado.", flush=True)


def received_message(mailbox, address, subject):
    def read():
        for line in mailbox.read_text().splitlines(keepends=True):
            if not line.endswith("\n"):
                continue
            message = message_from_bytes(json.loads(line).encode("utf-8"), policy=policy.default)
            if message["To"] == address and message["Subject"] == subject:
                return message.get_content()
    return wait_for(read, "Mensagem ausente na caixa de teste: " + subject)


def check_visitor_navigation(front, browser, invitation, address, mailbox):
    request, path, js, button = browser
    page = front + "/documentos/"
    entry = "return document.querySelector('main button')?.textContent === 'Receber código por e-mail'"
    missing = """return !document.querySelector('main button') &&
        document.querySelector('main [role=status]')?.textContent === 'Abra o link individual recebido por e-mail.'"""
    request("POST", path + "/url", {"url": page})
    wait_for(lambda: js(missing), "A página não orientou como abrir o convite.")
    request("POST", path + "/url", {"url": invitation})
    wait_for(lambda: js(entry), "O link individual não abriu a entrada do convite na mesma aba.")
    button("Receber código por e-mail")
    message = received_message(mailbox, address, "Codigo de acesso aos documentos")
    code = re.search(r"uso único é ([A-Z2-7]{13})\.", message)
    if not code:
        raise RuntimeError("A mensagem ao visitante não contém o código de uso único.")
    field = wait_for(lambda: js("return document.querySelector('input[autocomplete=one-time-code]')"), "Campo do código ausente.")
    wait_for(lambda: js("""return document.activeElement === document.querySelector('main input')
        && document.querySelector('main button').disabled && document.querySelector('main time')?.dateTime"""),
        "A página não indicou o prazo do código, a espera do reenvio e o foco no campo.")
    code_end = js("return Date.parse(document.querySelector('main time').dateTime)")
    request("POST", path + "/element/" + field[ELEMENT] + "/value", {"text": code[1]})
    Keyboard(browser).press(Keyboard.ENTER)
    wait_for(lambda: js("""const articles = document.querySelectorAll('main article');
        return articles.length === 1 && articles[0].querySelector('h4')?.textContent.includes('Plano') &&
            !document.querySelector('main section button');"""), "A pasta não exibiu apenas o Plano selecionado para leitura.")
    if not js("return document.activeElement.matches('main p') && Date.parse(document.activeElement.querySelector('time')?.dateTime) > arguments[0]", code_end):
        raise RuntimeError("O prazo da consulta não recebeu o foco após a verificação.")
    button("Sair da consulta")
    wait_for(lambda: js("""return document.activeElement.matches('main [role=status]')
        && document.activeElement.textContent === 'Você saiu da consulta.' && !document.querySelector('main article')"""),
        "A saída da pasta não levou o foco ao aviso.")
    request("POST", path + "/back", {})
    wait_for(lambda: js(missing), "Voltar manteve o convite na página sem destinatário.")
    request("POST", path + "/forward", {})
    wait_for(lambda: js(entry), "Avançar não recuperou a entrada do convite.")
    print("Firefox · convite individual e código por SMTP de teste, Plano somente para leitura, Voltar e Avançar conferidos.", flush=True)


def invite_visitor(keyboard, documents, mailbox, front):
    js = keyboard.js
    address = f"visita-{uuid4()}@example.test"
    keyboard.activate("summary", "Documentos do ciclo", reverse=True)
    wait_for(lambda: js("return !document.querySelector('dialog[aria-label=\"Apresentação de documentos\"]')"),
             "A seção documental continuou aberta.")
    keyboard.press(keyboard.ENTER)
    keyboard.activate("summary", "Documentos compartilhados — acesso externo")
    keyboard.activate("summary", "Convites individuais")
    keyboard.tab_to("return [...document.querySelectorAll('label')].find(l => l.textContent === 'E-mail do visitante')?.querySelector('input')",
                    "o endereço do convite")
    keyboard.type_text(address)
    expires = js("""const input = document.activeElement.form.elements.expires;
        const end = new Date(Date.now() + 3600000);
        input.value = new Date(end.getTime() - end.getTimezoneOffset() * 60000).toISOString().slice(0,16);
        return input.value;""")
    selection = js("return fetch(arguments[0],{credentials:'include'}).then(r=>r.json())", documents + "/selection")
    plan, = selection["documents"]
    post_fixture(js, documents + "/selection", {"revision": selection["revision"],
                                                "items": [{"id": plan["id"], "download": False}]})
    keyboard.activate("button", "Enviar convite")
    wait_for(lambda: js("""const section = document.activeElement.closest('details');
        return document.activeElement.textContent === 'Documentos compartilhados — acesso externo' &&
            section.querySelector('input[type=email]').value === arguments[0] &&
            section.querySelector('[name=expires]').value === arguments[1] &&
            [...section.querySelectorAll('button')].find(b=>b.textContent==='Exportar originais em ZIP')?.disabled;""", address, expires),
        "A troca de permissões perdeu os dados do convite ou manteve o download disponível.")
    lookup = """return fetch(arguments[0]+'/invitations',{credentials:'include'}).then(r=>r.json())
        .then(rows=>rows.filter(row=>row.email===arguments[1]))"""
    if js(lookup, documents, address):
        raise RuntimeError("O convite foi registrado antes de conferir a nova seleção.")
    keyboard.activate("button", "Enviar convite")
    message = received_message(mailbox, address, "Convite para documentos")
    invitation, = js(lookup, documents, address)
    if invitation["revision"] != selection["revision"] + 1:
        raise RuntimeError("Convite vinculado à seleção anterior.")
    for line in message.splitlines():
        if line.strip() == front + "/documentos/#convite=" + invitation["id"]:
            return line.strip(), address
    raise RuntimeError("O e-mail não continha o endereço do convite deste ciclo.")


def check_responsive_layout(front, browser):
    request, path, js, button = browser
    request("POST", path + "/window/rect", {"width": 1280, "height": 900})
    request("POST", path + "/url", {"url": front + "/aceite-viewport.html"})
    keyboard = Keyboard(browser)
    for width in (390, 1200):
        frame = js("const f=document.querySelector('iframe'); f.style.width=arguments[0]+'px'; return f", width)
        request("POST", path + "/frame", {"id": frame})
        if js("return window.innerWidth") != width:
            raise RuntimeError(f"A área de conteúdo não atingiu {width} px.")
        if width == 390:
            button("Abrir matriz de risco liberada")
            wait_for(lambda: js("return [...document.querySelectorAll('caption')].some(c=>c.textContent.startsWith('Matriz 4'))"),
                     "A matriz não apareceu na janela estreita.")
            keyboard.activate("summary", "Medidas e execuções do plano", reverse=True)
            keyboard.activate("summary", "Conferir passagem de turno · 10 execuções em 7 setores")
        overflow = js("""const root = document.documentElement;
            if (root.scrollWidth <= root.clientWidth + 1) return null;
            const controls = [...document.querySelectorAll('main *')].filter(e => e.getBoundingClientRect().right > root.clientWidth + 1)
                .slice(0, 6).map(e => e.tagName + ' ' + e.textContent.trim().slice(0,70));
            return {width: root.scrollWidth, available: root.clientWidth, controls};""")
        if overflow:
            raise RuntimeError(f"Rolagem horizontal na página de {width} px: {overflow}")
        if width == 390:
            keyboard.activate("summary", "Documentos do ciclo")
            keyboard.activate("summary", "Documentos compartilhados — acesso externo")
            keyboard.activate("button", "Apresentar seleção salva")
            keyboard.activate("dialog[open] summary", "Ver execuções desta versão")
        view = js("""const d = document.querySelector('dialog[open]');
            const h = [...d.querySelectorAll('h5')].find(e=>e.textContent === 'Conferir passagem de turno');
            return {items: d.querySelectorAll('article').length, fits: d.scrollWidth <= d.clientWidth + 1,
                rows: [...h.parentElement.querySelectorAll('div')].map(r=>r.innerText)};""")
        rows = view["rows"]
        if (view["items"] != 1 or not view["fits"] or len(rows) != 10 or
                len({row.split(" · ")[0] for row in rows}) != 7 or
                not all("Responsáveis · Administração de teste" in row and "Prazo · 04/12/2026" in row for row in rows) or
                sum("Concluída" in row and "Evidência · Registrada" in row for row in rows) != 1 or
                sum("Planejada" in row and "Evidência · Pendente" in row for row in rows) != 9):
            raise RuntimeError(f"Prévia do Plano divergente em {width} px: {view}")
        print(f"Firefox · matriz e dez execuções abertas em área de conteúdo de {width} px.", flush=True)
        request("POST", path + "/frame/parent", {})
    request("POST", path + "/url", {"url": front})
