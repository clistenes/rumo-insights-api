"""Revisão concorrente e sugestão de tema para uma nota fictícia no Firefox."""
import argparse
import json
import subprocess
import uuid
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager
from datetime import date, timedelta
from time import monotonic
from urllib.request import Request, urlopen

from apuracao_demo import TECH
from capacidade_demo import PLAN
from coleta_demo import ADMIN, ALFA, RH
from escuta_demo import Escuta
from modulos_demo import DESK, RUMO
from navegador_individual import available_ports, firefox_session, gecko_server
from navegador_interface import enter_demo, ELEMENT, Keyboard, wait_for
from navegador_retorno import frontend
from retorno_isolado import docker, isolated_source


@contextmanager
def model_service(psql, model, volume=None):
    network = "container:" + psql[2]
    if model:
        args = ["--memory", "2300m", "-e", "OLLAMA_HOST=127.0.0.1:11434", "-e", "OLLAMA_NO_CLOUD=1",
                "-e", "OLLAMA_NUM_PARALLEL=1"]
        if volume:
            args.extend(["--mount", f"type=volume,source={volume},target=/root/.ollama/models"])
        args.append("ollama/ollama:0.13.5")
    else:
        # Reproduce the provider's HTTP contract on an isolated loopback interface.
        args = ["rumo-app-dev-frontend", "node", "-e", """
          require('node:http').createServer(async (req,res)=>{
            const fs=require('node:fs');
            if(req.url==='/api/tags')return res.end(JSON.stringify({models:[{name:'modelo-ficticio:latest',digest:'a'.repeat(64)}]}));
            let body=''; for await (const part of req) body+=part;
            const input=JSON.parse(body);
            const embedding=req.url==='/api/embed';
            if(input.model!=='modelo-ficticio' || (embedding
              ? !Array.isArray(input.input) || input.truncate!==false
              : req.url!='/api/generate' || !input.format || input.stream!==false)){
              res.writeHead(400);return res.end();
            }
            if(input.format?.type==='array'){
              const kinds=input.format.items.enum.includes('item')?['item','option','skip']:['dimension','criterion'];
              return res.end(JSON.stringify({response:JSON.stringify(kinds),done:true,prompt_eval_count:54,eval_count:10}));
            }
            const note=embedding ? input.input[0].split('Query: ').pop() : input.prompt;
            if(note==='Aguardar nova fonte.'){
              fs.writeFileSync('/tmp/rascunho-iniciado','');
              while(!fs.existsSync('/tmp/devolver-rascunho')) await new Promise(resolve=>setTimeout(resolve,50));
            }
            if(note==='Aguardar conferência do módulo.'){
              fs.writeFileSync('/tmp/consulta-iniciada','');
              while(!fs.existsSync('/tmp/devolver-tema')) await new Promise(resolve=>setTimeout(resolve,50));
            }
            if(note==='Nota em edição.'){
              fs.writeFileSync('/tmp/edicao-iniciada','');
              res.on('close',()=>fs.writeFileSync('/tmp/edicao-encerrada',''));
              while(!res.destroyed) await new Promise(resolve=>setTimeout(resolve,50));
              return;
            }
            if(embedding){
              const vectors=input.input.map((text,i)=>Array.from({length:14},(_,k)=>Number(i===k)));
              return res.end(JSON.stringify({embeddings:vectors,prompt_eval_count:17}));
            }
            res.end(JSON.stringify({response:JSON.stringify({theme:'Autonomia'}),done:true,prompt_eval_count:42,eval_count:7}));
          }).listen(11434,'127.0.0.1');
        """]
    container = docker("run", "--rm", "-d", "--network", network, *args, text=True).strip()
    try:
        if model:
            command = ["docker", "exec", container, "ollama"]
            wait_for(lambda: subprocess.run([*command, "list"], capture_output=True).returncode == 0,
                     "O serviço local de inferência não iniciou.")
            installed = subprocess.run([*command, "show", model], capture_output=True)
            if installed.returncode:
                print("Preparando o modelo para a execução local.", flush=True)
                pull = subprocess.run([*command, "pull", model], timeout=1200,
                                      stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, text=True)
                if pull.returncode:
                    raise RuntimeError("Falha ao preparar o modelo local. " + pull.stderr[-500:])
        yield container
    except Exception:
        if model:
            subprocess.run(["docker", "logs", "--tail", "12", container])
        raise
    finally:
        docker("stop", container)


def check_suggestion(browser, fixture, psql, model, method):
    request, session, js, button = browser
    path = fixture.assessment + "/listening/fieldwork"
    text = "O grupo escolhe como organizar o próprio trabalho e em que ordem fazer as tarefas."
    for profile in (ADMIN, RH):
        fixture.expect(404, path + "/suggest", profile, "POST", {"note": text})
    fixture.expect(400, path + "/suggest", TECH, "POST", {"note": ""})
    before = fixture.expect(200, path, TECH)
    assessment = fixture.expect(200, fixture.assessment, TECH)
    theme = js("return document.querySelector('input[name=theme]')")
    note = js("return document.querySelector('textarea[name=note]')")
    for field, value in [(theme, "Tema em edição"), (note, text)]:
        request("POST", session + "/element/" + field[ELEMENT] + "/value", {"text": value})
    button("Sugerir tema com IA local")
    def suggestion_state():
        return js("""for(const line of document.querySelectorAll('[role=status]')){
        if(line.textContent.startsWith('Tema sugerido · '))return {theme:line.textContent.slice('Tema sugerido · '.length)};
        if(line.textContent.includes('não encontrou um tema adequado'))return {theme:''};
        if(line.textContent.includes('A sugestão está indisponível'))return {error:line.textContent};
        }
        const form=document.querySelector('textarea[name=note]')?.form;
        if(!form)return {error:'O formulário de escuta foi fechado durante a consulta.'};
        const status=form.closest('section').querySelector('[role=status],[role=alert]')?.textContent;
        if(status && ![...form.querySelectorAll('button')].some(b=>b.textContent==='Consultando modelo local…'))
            return {error:status};""")
    response = wait_for(suggestion_state, "O modelo não devolveu o resultado da consulta.", 195)
    if response.get("error"):
        raise RuntimeError(response["error"])
    proposed = response["theme"]
    assert js("return arguments[0].value", theme) == "Tema em edição"
    assert fixture.expect(200, path, TECH) == before
    assert fixture.expect(200, fixture.assessment, TECH) == assessment
    if proposed:
        button("Usar tema sugerido")
        assert js("return arguments[0].value", theme) == proposed
    if not model:
        assert proposed == "Autonomia"
    details, = docker(*psql, "-c", "SELECT details FROM rumo.audit_events WHERE action='listening.theme_suggested'", text=True).splitlines()
    audit = json.loads(details)
    cycle = fixture.path.rsplit("/", 1)[-1]
    contract = docker(*psql, "-c", f"SELECT contract_id,revision FROM rumo.capacity_entries WHERE cycle_id='{uuid.UUID(cycle)}'", text=True).strip()
    if not model:
        assert contract, "O ciclo fictício deveria ter uma reserva de capacidade."
    if contract:
        contract_id, revision = contract.split("|")
        assert (audit.pop("contract"), audit.pop("contractRevision")) == (contract_id, int(revision))
    assert set(audit) == {"provider", "method", "model", "modelDigest", "promptVersion", "inputTokens", "outputTokens"}
    assert audit["method"] == method
    assert (audit["provider"], audit["model"], audit["promptVersion"]) == ("ollama", model or "modelo-ficticio", 1)
    assert len(bytes.fromhex(audit["modelDigest"])) == 32
    assert audit["inputTokens"] > 0
    assert audit["outputTokens"] == 0 if method == "embed" else audit["outputTokens"] > 0
    print(f"Sugestão para a nota fictícia · {proposed}. Entrada · {audit['inputTokens']} tokens. Saída · {audit['outputTokens']} tokens.", flush=True)


def check_edit_during_suggestion(browser, psql, service):
    request, session, js, button = browser
    note = js("return document.querySelector('textarea[name=note]')")
    element = session + "/element/" + note[ELEMENT]
    request("POST", element + "/clear", {})
    request("POST", element + "/value", {"text": "Nota em edição."})
    count = "SELECT count(*) FROM rumo.audit_events WHERE action='listening.theme_suggested'"
    before = docker(*psql, "-c", count)
    button("Sugerir tema com IA local")

    def marker(name):
        return subprocess.run(["docker", "exec", service, "test", "-f", "/tmp/" + name]).returncode == 0

    wait_for(lambda: marker("edicao-iniciada"), "O modelo não recebeu a consulta em edição.")
    request("POST", element + "/value", {"text": " Contexto revisto."})
    wait_for(lambda: marker("edicao-encerrada"), "A consulta antiga continuou após a edição.")
    assert js("return arguments[0].value", note) == "Nota em edição. Contexto revisto."
    assert js("""return [...document.querySelectorAll('button')].some(b=>b.textContent==='Sugerir tema com IA local' && !b.disabled)
        && !document.body.innerText.includes('Usar tema sugerido')""")
    assert docker(*psql, "-c", count) == before
    print("Firefox · editar a nota cancelou a consulta anterior e preservou o novo texto.", flush=True)


def compare_local_model(api, fixture, full_sample):
    cases = [
        ("Podemos escolher a sequência das atividades e os meios para fazê-las.", "Autonomia"),
        ("O ruído contínuo das máquinas dificulta ouvir quem fala ao lado.", "Ambiente físico e ergonomia"),
        ("A alteração do procedimento chegou depois da implantação e os setores receberam orientações diferentes.", "Comunicação e mudanças"),
        ("Sair muito tarde prejudica o convívio em casa, inclusive nos fins de semana.", "Jornada e vida pessoal"),
        ("A quantidade de entregas supera o tempo disponível em quase todos os plantões.", "Demandas e ritmo de trabalho"),
        ("Este registro apenas informa a cor da capa do caderno.", ""),
    ]
    if full_sample:
        cases.extend([
            ("O pessoal relata que os critérios de promoção mudam conforme a pessoa avaliada, mesmo em funções iguais.", "Justiça no trabalho"),
            ("As duas áreas atribuem uma à outra a conferência final do pedido e ele fica parado.", "Papéis e responsabilidades"),
            ("Acompanhar famílias em sofrimento ao longo do plantão tem deixado o grupo emocionalmente exausto.", "Exigências emocionais"),
            ("Quem trabalha no mesmo nível se organiza em duplas para ajudar quando surgem imprevistos.", "Relações entre colegas"),
            ("A altura da bancada obriga a manter os ombros elevados durante o expediente.", "Ambiente físico e ergonomia"),
            ("O sumário indica que a lista de anexos fica na página oito.", ""),
            ("O esforço adicional da equipe raramente recebe agradecimento ou valorização.", "Reconhecimento e remuneração"),
            ("A supervisora se disponibiliza para orientar o grupo nos impasses da rotina.", "Liderança e apoio"),
            ("Quase nunca precisamos levar serviço para casa e sobra tempo para ficar com a família.", "Jornada e vida pessoal"),
            ("Quando um procedimento é substituído, recebemos a explicação com antecedência suficiente.", "Comunicação e mudanças"),
            ("A equipe da madrugada trabalha sozinha em postos distantes, com pouco contato durante o expediente.", "Trabalho remoto ou isolado"),
            ("Cada pessoa tem liberdade para escolher os métodos que funcionam melhor na sua atividade.", "Autonomia"),
            ("Todos recebem os mesmos critérios de avaliação e têm oportunidade de questioná-los.", "Justiça no trabalho"),
            ("A supervisão explica o que fazer quando aparece uma situação nova e difícil.", "Liderança e apoio"),
            ("O pessoal relata xingamentos e intimidações repetidas durante as reuniões.", "Respeito e segurança nas relações"),
            ("O arquivo contém duas folhas em branco no final.", ""),
        ])
    route = api + "/v1" + fixture.assessment + "/listening/fieldwork/suggest"
    matched = 0
    for index, (note, expected) in enumerate(cases, 1):
        start = monotonic()
        req = Request(route, data=json.dumps({"note": note}).encode(),
                      headers={"Authorization": TECH, "Content-Type": "application/json"})
        with urlopen(req, timeout=195) as response:
            theme = json.load(response)["theme"]
        matched += theme == expected
        print(f"Exemplo {index} · esperado {expected or 'sem tema'} · sugerido {theme or 'sem tema'} · {monotonic()-start:.1f} s", flush=True)
    print(f"Conferência exploratória · {matched} de {len(cases)} sugestões coincidiram com o tema esperado.", flush=True)


def check_module_withdrawal(browser, fixture, psql, service):
    _, _, js, button = browser
    notebook = fixture.assessment + "/listening/fieldwork"
    button("Conferir notas de TURNOS")
    wait_for(lambda: js("return document.body.innerText.includes('2 registros de campo sobre TURNOS.')"),
             "O caderno não abriu nas fontes para a conferência da retirada.")
    menu = fixture.expect(200, DESK, RUMO)
    saved = menu["revision"]
    initial = docker(*psql, "-c", "SELECT count(*) FROM rumo.audit_events WHERE action='listening.theme_suggested'")
    with ThreadPoolExecutor(max_workers=1) as executor:
        result = executor.submit(fixture.expect, 404, notebook + "/suggest", TECH, "POST",
                                 {"note": "Aguardar conferência do módulo."})
        try:
            wait_for(lambda: subprocess.run(["docker", "exec", service, "test", "-f", "/tmp/consulta-iniciada"]).returncode == 0,
                     "A consulta não chegou ao serviço de teste.", 6)
            fixture.expect(204, DESK, RUMO, "POST", {"operation": "draft", "revision": saved,
                           "rules": {**menu["rules"], "escuta": {"hidden": True}}})
            fixture.expect(204, DESK, RUMO, "POST", {"operation": "publish", "revision": saved+1})
        finally:
            docker("exec", service, "touch", "/tmp/devolver-tema")
        result.result()
    fixture.expect(404, notebook, TECH)
    assert docker(*psql, "-c", "SELECT count(*) FROM rumo.audit_events WHERE action='listening.theme_suggested'") == initial
    js("window.dispatchEvent(new Event('focus'))")
    wait_for(lambda: js("""const content=document.body.textContent;
        return !['Voltar à revisão de TURNOS','Contexto adicional.','Contexto fictício da revisão.',
                 'Texto conferido na segunda sessão.'].some(text=>content.includes(text)) &&
            !document.querySelector('textarea[name=synthesis],textarea[name=note]')"""),
        "O caderno ou a síntese continuou na tela após a retirada do módulo.")
    fixture.expect(204, DESK, RUMO, "POST", {"operation": "restore", "revision": saved+2, "restore": saved})
    fixture.expect(200, notebook, TECH)
    print("Módulo retirado durante a consulta · a API recusou a sugestão e a aba aberta removeu notas, tema e síntese.", flush=True)


def check_width(js, width):
    overflow = js("""const inputs=['textarea[name=note]','textarea[name=synthesis]'];
        const controls=inputs.flatMap(selector=>[...document.querySelector(selector).form.elements]);
        return controls.filter(el=>el.offsetParent && (el.getBoundingClientRect().left < -1 ||
            el.getBoundingClientRect().right > window.innerWidth+1)).map(el=>el.name || el.textContent.trim());""")
    actual = js("return window.innerWidth")
    assert actual == width, f"Área de conteúdo esperada: {width} px. Obtida: {actual} px."
    assert not overflow, f"Controles fora da largura de {width} pixels: {overflow}"


def run(browser, front, fixture, width, check_draft):
    request, session, js, button = browser
    path = fixture.assessment + "/listening"
    document = {"source": "Análise documental", "theme": "turnos", "note": "Contexto adicional.", "participants": []}

    def open_details(label):
        control = wait_for(lambda: js("""return [...document.querySelectorAll('summary')]
            .find(s=>s.offsetParent && s.textContent===arguments[0])""", label), "Seção ausente: " + label)
        request("POST", session + "/element/" + control[ELEMENT] + "/click", {})

    request("POST", session + "/url", {"url": front})
    frame = js("""const frame=document.createElement('iframe');frame.style.width=arguments[0]+'px';
        frame.style.height='850px';frame.style.border='0';frame.src=location.href;document.body.append(frame);
        frame.scrollIntoView({block:'start'});return frame;""", width)
    request("POST", session + "/frame", {"id": frame})
    enter_demo(browser, "rumo-demo-review-alfa")
    open_details("Resultados")
    cycle = fixture.path.rsplit("/", 1)[-1]
    wait_for(lambda: js("""const option=document.querySelector('option[value="'+arguments[0]+'"]');
        if(!option)return false; option.parentElement.value=option.value;
        option.parentElement.dispatchEvent(new Event('change',{bubbles:true}));return true""", cycle), "Ciclo ausente.")
    open_details("Escuta qualitativa")
    open_details("Caderno de campo da equipe técnica")
    wait_for(lambda: js("return document.body.textContent.includes('Contexto fictício da revisão.')"),
             "O caderno não mostrou a fonte inicial.")
    open_details("Revisar síntese")
    editor = wait_for(lambda: js("return document.querySelector('textarea[name=synthesis]')"), "Revisão ausente.")
    draft = "Proposta coletiva sobre a troca de turnos."
    request("POST", session + "/element/" + editor[ELEMENT] + "/value", {"text": draft})
    if check_draft:
        button("Preparar rascunho com IA local")
        wait_for(lambda: js("return document.body.innerText.includes('Rascunho para conferência')"),
                 "A prévia do rascunho não apareceu.")
        assert js("return arguments[0].value===arguments[1]", editor, draft)
        assert fixture.expect(200, path, ADMIN) == []
        button("Inserir no fim da síntese")
        draft = js("return arguments[0].value", editor)
        assert draft.startswith("Proposta coletiva sobre a troca de turnos.") and "Autonomia" in draft
        assert "Contexto fictício da revisão." not in draft
        assert fixture.expect(200, path, TECH)[0]["revision"] == 0
    fixture.expect(204, path + "/fieldwork", TECH, "POST", {**document, "id": str(uuid.uuid4())})
    def stale():
        return js("""return [...document.querySelectorAll('button')].some(b=>b.textContent==='Salvar revisão' && b.disabled) &&
            document.body.innerText.includes('mudaram durante a edição')""")
    wait_for(stale, "O formulário não sinalizou a nova fonte.")
    assert js("return document.activeElement===arguments[0] && arguments[0].value===arguments[1]", editor, draft)
    check_width(js, width)
    wait_for(lambda: js("return document.body.textContent.includes('Contexto adicional.')"),
             "O caderno aberto não recebeu a nova fonte para conferência.")
    note = js("return document.querySelector('textarea[name=note]')")
    note_element = session + "/element/" + note[ELEMENT]
    note_draft = "Contexto coletivo ainda em edição no caderno."
    request("POST", note_element + "/value", {"text": note_draft})
    js("arguments[0].focus()", editor)
    keyboard = Keyboard(browser)
    keyboard.activate("button", "Conferir notas de TURNOS", reverse=True)
    wait_for(lambda: js("""return document.activeElement.textContent==='Caderno de campo da equipe técnica' &&
        document.body.innerText.includes('2 registros de campo sobre TURNOS.')"""),
        "O atalho da revisão não abriu o caderno no tema selecionado.")
    assert not js("return document.body.innerText.includes('Análise documental · Transporte')")
    keyboard.activate("summary", "Análise documental · turnos")
    assert js("return document.body.innerText.includes('Contexto adicional.')")
    keyboard.activate("button", "Voltar à revisão de TURNOS", reverse=True)
    assert js("return document.activeElement.textContent==='Conferir notas de TURNOS' && arguments[0].value===arguments[1]", editor, draft)
    assert js("return arguments[0].value===arguments[1] && arguments[0].offsetParent!==null", note, note_draft)
    request("POST", note_element + "/clear", {})
    button("Conferi a versão atual e quero manter meu rascunho")
    button("Salvar revisão")
    wait_for(lambda: js("return document.body.innerText.includes('Revisão salva.')"), "A revisão não foi salva.")
    row, = fixture.expect(200, path, TECH)
    assert (row["revision"], row["synthesis"]) == (1, draft)
    assert fixture.expect(200, path, ADMIN) == []

    request("POST", session + "/element/" + editor[ELEMENT] + "/value", {"text": " Continuação local."})
    wait_for(lambda: js("""return [...document.querySelectorAll('button')].some(b=>
        b.textContent==='Liberar síntese para a cliente' && b.disabled)"""),
        "A liberação ficou disponível com uma edição ainda sem salvar.")
    other = "Texto conferido na segunda sessão."
    fixture.expect(204, path, TECH, "POST", {"basis": "fieldwork", "theme": row["theme"], "revision": row["revision"],
                                            "fieldVersion": row["fieldVersion"], "action": "review", "synthesis": other})
    wait_for(stale, "O formulário não sinalizou a revisão da outra sessão.")
    assert js("return arguments[0].value===arguments[1]", editor, draft + " Continuação local.")
    button("Descartar rascunho e usar a versão atual")
    assert js("return arguments[0].value===arguments[1]", editor, other)
    button("Liberar síntese para a cliente")
    wait_for(lambda: js("return document.body.innerText.includes('Síntese liberada para a cliente.')"), "Liberação ausente.")
    released, = fixture.expect(200, path, ADMIN)
    assert (released["revision"], released["synthesis"]) == (2, other)
    print("Firefox · nova fonte e revisão em outra sessão preservaram o texto em edição. A cliente recebeu a revisão escolhida.")


def check_draft_scopes(f, psql, service):
    f.cycle("Limites da síntese")
    f.write(5, "Autonomia presente na equipe.", "Autonomia para escolher as tarefas.")
    f.close()
    path = f.assessment + "/listening"
    row = {"basis": "survey", "theme": "Autonomia", "revision": 0}
    for profile in (ADMIN, RH):
        f.expect(404, path+"/draft", profile, "POST", row)
    f.expect(404, path+"/draft", TECH, "POST", {**row, "theme": "Tema inexistente"})
    f.expect(409, path+"/draft", TECH, "POST", {**row, "revision": 1})
    draft = f.expect(200, path+"/draft", TECH, "POST", row)["synthesis"]
    assert "Autonomia" in draft and "escolher as tarefas" not in draft
    assert f.expect(200, path, ADMIN) == []
    assert all(r["revision"] == 0 for r in f.expect(200, path, TECH))
    note = {"theme":"Equipe", "source":"Grupo de discussão", "note":"Aguardar nova fonte.",
            "participants":[str(uuid.uuid4()) for _ in range(5)], "id":str(uuid.uuid4())}
    f.expect(204, path+"/fieldwork", TECH, "POST", note)
    field = {"basis":"fieldwork", "theme":"Equipe", "fieldVersion":1, "revision":0}
    count = "SELECT count(*) FROM rumo.audit_events WHERE action='listening.draft_requested'"
    initial = docker(*psql, "-c", count)
    with ThreadPoolExecutor(max_workers=1) as executor:
        result = executor.submit(f.expect, 409, path+"/draft", TECH, "POST", field)
        try:
            wait_for(lambda: subprocess.run(["docker","exec",service,"test","-f","/tmp/rascunho-iniciado"]).returncode == 0,
                     "A análise não iniciou.", 6)
            f.expect(204, path+"/fieldwork", TECH, "POST", {**note, "id":str(uuid.uuid4()), "participants":[],
                                                          "source":"Análise documental", "note":"Nova ata."})
        finally:
            docker("exec",service,"touch","/tmp/devolver-rascunho")
        result.result()
    assert docker(*psql,"-c",count) == initial
    today = date.today()
    usage = f"/commercial/model-usage?start={today-timedelta(days=1)}&end={today+timedelta(days=1)}"
    for profile in (TECH, ADMIN, RH):
        f.expect(404, usage, profile)
    entries = f.expect(200, usage, RUMO)
    assert {entry["action"] for entry in entries} == {"listening.theme_suggested", "listening.draft_requested"}
    assert all(entry["contract"] == "Escuta fictícia" for entry in entries)
    assert sum(entry["operations"] for entry in entries) == 3
    assert "Autonomia" not in json.dumps(entries)
    print("Rascunhos · perfis, revisão, repetição por pessoa e nova fonte conferidos.", flush=True)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--modelo-local", help="baixar e executar este modelo no Ollama descartável em vez do serviço de teste")
    parser.add_argument("--volume-modelos", help="volume Docker com os pesos locais para uso entre ensaios")
    parser.add_argument("--amostra-completa", action="store_true", help="comparar 22 notas fictícias com os temas esperados")
    parser.add_argument("--metodo", choices=["generate", "embed"], default="generate", help="método do modelo local")
    parser.add_argument("--largura", type=int, default=390, help="largura do quadro do Firefox em pixels")
    options = parser.parse_args()
    model = options.modelo_local
    port, driver_port = available_ports(2)
    with isolated_source(frontend_origin=f"http://localhost:{port}", fieldwork_model=model or "modelo-ficticio",
                         fieldwork_method=options.metodo) as (api, psql):
        f = Escuta()
        if not model:
            today = date.today()
            company = ALFA.split("/")[2]
            for assignment in f.expect(200, "/portfolio", RUMO):
                if assignment["clientId"] == company:
                    f.expect(204, "/portfolio/" + assignment["id"] + "/revoke", RUMO, "POST")
            f.expect(204, ALFA.removesuffix("/cycles") + "/capacity", RUMO, "POST", {
                "id": str(uuid.uuid4()), "plan": PLAN, "basis": "per_opening", "revision": 0, "limit": 100, "registered": 0,
                "starts": str(today-timedelta(days=1)), "ends": str(today+timedelta(days=1)), "reference": "Escuta fictícia",
                "overage": "prepurchase", "reason": "Conferir o contrato de origem no registro de uso.",
            })
        f.cycle("Revisão concorrente da escuta")
        f.write(5)
        f.close()
        f.expect(204, f.assessment + "/listening/fieldwork", TECH, "POST", {
            "id": str(uuid.uuid4()), "source": "Grupo de discussão", "theme": "TURNOS",
            "note": "Contexto fictício da revisão.", "participants": [str(uuid.uuid4()) for _ in range(5)],
        })
        f.expect(204, f.assessment + "/listening/fieldwork", TECH, "POST", {
            "id": str(uuid.uuid4()), "source": "Análise documental", "theme": "Transporte",
            "note": "Documento fictício de outro tema.", "participants": [],
        })
        with model_service(psql, model, options.volume_modelos) as service:
            with frontend(api, port) as front, gecko_server(driver_port) as driver, firefox_session(driver) as browser:
                run(browser, front, f, options.largura, not model)
                check_suggestion(browser, f, psql, model, options.metodo)
                check_width(browser[2], options.largura)
                if not model:
                    check_edit_during_suggestion(browser, psql, service)
                    check_module_withdrawal(browser, f, psql, service)
            if not model:
                check_draft_scopes(Escuta(), psql, service)
            if model:
                compare_local_model(api, f, options.amostra_completa)
        f.expect(503, f.assessment + "/listening/fieldwork/suggest", TECH, "POST", {"note": "Nota fictícia."})
        f.expect(204, f.assessment + "/listening/fieldwork", TECH, "POST", {
            "id": str(uuid.uuid4()), "source": "Análise documental", "theme": "Tema manual",
            "note": "Registro com o modelo indisponível.", "participants": [],
        })
        print("Modelo desligado · o caderno aceitou o registro manual.", flush=True)


if __name__ == "__main__":
    main()
