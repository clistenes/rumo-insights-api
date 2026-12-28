"""Confere no Firefox o retorno de ciclos homônimos em duas abas de uma instalação vazia."""
import argparse
import base64
import hashlib
import json
import tempfile
import time
import zipfile
from contextlib import contextmanager
from pathlib import Path
from urllib.request import urlopen
from uuid import uuid4

from apuracao_demo import download
from coleta_demo import ADMIN, ALFA
from navegador_individual import available_ports, firefox_session, gecko_server
from navegador_interface import ELEMENT, Keyboard, wait_for
from plano_demo import Plano
from retorno_isolado import PORT, ROOT, docker, isolated_installation, isolated_source


@contextmanager
def frontend(api, port):
    front = f"http://localhost:{port}"
    container = docker("compose", "-f", ROOT.parent / "app/compose.yml", "run", "--rm", "-d", "--no-deps",
                       "-p", f"127.0.0.1:{port}:3000", "-e", "NEXT_PUBLIC_RUMO_DEMO=true",
                       "-e", "NEXT_PUBLIC_API_BASE_URL=" + api, "frontend", text=True).strip()
    try:
        def ready():
            try:
                with urlopen(front, timeout=15) as response:
                    return response.status == 200
            except OSError:
                return False
        wait_for(ready, "A interface de demonstração não iniciou.", 90)
        yield front
    finally:
        docker("stop", container)


def prepare_plan(fixture, path):
    sectors = fixture.expect(200, ALFA.replace("/cycles", "/sectors"), ADMIN)[:7]
    fixture.assertEqual(len(sectors), 7)
    measure = str(uuid4())
    fixture.expect(204, path + "/prevention/decisions", ADMIN, "POST",
                   {"id": measure, "decision": "create", "revision": 0, "title": "Acompanhamento por setor"})
    for index in range(10):
        sector = sectors[index % len(sectors)]
        row = {"id": str(uuid4()), "measure": measure, "revision": 0, "status": "planned",
               "due": "2020-01-15", "sector": sector["id"]}
        if index < 3:
            row.update(status="completed", started="2020-01-13", finished="2020-01-14")
        if index < 2:
            data = ("Comprovante de " + sector["name"]).encode()
            row["proof"] = {"name": "comprovante.txt", "data": base64.b64encode(data).decode()}
        fixture.expect(204, path + "/plan/executions", ADMIN, "POST", row)
    fixture.assertEqual(fixture.expect(200, path + "/plan", ADMIN)["summary"],
                        {"measures": 1, "executions": 10, "completed": 3, "overdue": 7, "pendingProof": 1})


def packages(browser, folder):
    port, = available_ports(1)
    with isolated_source(frontend_origin=f"http://localhost:{port}") as (api, psql):
        fixture = Plano()
        originals = {}
        for activity in ("1.1", "1.2"):
            path = fixture.cycle("Avaliação anual da empresa para operações e atendimento nas unidades locais")
            source = path.rsplit("/", 1)[1]
            data = ("Ata de " + source).encode()
            originals[source] = (activity, data)
            fixture.expect(204, path + "/journey/evidence", ADMIN, "POST", {
                "id": str(uuid4()), "activity": activity,
                "file": {"name": "ata.txt", "data": base64.b64encode(data).decode()},
            })
            if activity == "1.1":
                prepare_plan(fixture, path)
        with frontend(api, port) as front:
            export_packages(browser, front, psql, folder, originals)
        code, public_key = download(PORT + "/issuer", ADMIN)
        fixture.assertEqual((code, len(public_key)), (200, 32))
        return originals, public_key


@contextmanager
def destination(public_key):
    port, = available_ports(1)
    with isolated_installation(frontend_origin=f"http://localhost:{port}") as (api, trust, psql):
        (trust / (hashlib.sha256(public_key).hexdigest() + ".pub")).write_bytes(public_key)
        with frontend(api, port) as front:
            yield front, psql


def open_panel(browser, label="Recuperar histórico da empresa"):
    request, path, js, _ = browser
    wait_for(lambda: js("""const profile = document.querySelector('option[value="rumo-demo-alfa"]')?.parentElement;
        if (!profile || ![...document.querySelectorAll('button')].some(b=>b.textContent==='Atualizar acesso' && !b.disabled)) return false;
        profile.value='rumo-demo-alfa';
        profile.dispatchEvent(new Event('change',{bubbles:true}));
        return true"""), "O perfil da empresa fictícia não apareceu.")
    summary = wait_for(lambda: js("""return [...document.querySelectorAll('summary')]
        .find(s => s.textContent === arguments[0])""", label), "Seção ausente: " + label)
    request("POST", path + "/element/" + summary[ELEMENT] + "/click", {})
    js("window.historyPanel=arguments[0].parentElement", summary)


def expire_export(keyboard, psql, *, move_focus):
    js = keyboard.js
    keyboard.tab_to("return [...historyPanel.querySelectorAll('button')].find(b=>b.textContent==='Baixar histórico em ZIP')",
                    "o download do pedido")
    # Expire the ticket only in the disposable database while the page still offers it.
    docker(*psql, "-c", """UPDATE rumo.portability_requests
          SET created_at=now()-interval '16 minutes', expires_at=now()-interval '1 second'
          WHERE id=(SELECT id FROM rumo.portability_requests ORDER BY created_at DESC LIMIT 1)""")
    if move_focus:
        js("""const read=Response.prototype.text;
            Response.prototype.text=async function(){
                const message=await read.call(this);
                if(this.url.endsWith('/archive')){
                    Response.prototype.text=read;
                    await new Promise(resolve=>window.finishExport=resolve);
                }
                return message;
            }""")
    keyboard.press(keyboard.ENTER)
    if move_focus:
        wait_for(lambda: js("return typeof window.finishExport==='function'"), "A resposta do pedido não chegou.")
        js("historyPanel.querySelector('summary').focus(); window.finishExport()")
    wait_for(lambda: js("return historyPanel.querySelector('[role=alert]')?.textContent.includes('indisponível')"),
             "O aviso sobre o pedido indisponível não apareceu.")
    target = "Exportar documentação e histórico" if move_focus else "Preparar exportação"
    if not js("return document.activeElement.textContent===arguments[0]", target):
        raise RuntimeError("Após o vencimento, o foco deveria estar em " + target)
    keyboard.activate("button", "Preparar exportação")


def export_packages(browser, front, psql, folder, originals):
    request, path, js, _ = browser
    keyboard = Keyboard(browser)
    request("POST", path + "/url", {"url": front})
    open_panel(browser, "Exportar documentação e histórico")
    selected = []
    for source, filename in zip(originals, ("parcial.zip", "completo.zip"), strict=True):
        selected.append(source)
        field = f"""historyPanel.querySelector('input[value="{source}"]')"""
        keyboard.tab_to("return " + field, "o ciclo de origem", reverse=len(selected) > 1)
        keyboard.press(" ")
        keyboard.activate("button", "Preparar exportação")
        expire_export(keyboard, psql, move_focus=len(selected) > 1)
        keyboard.activate("button", "Baixar histórico em ZIP")
        archive = folder / ("historico-" + PORT.split("/")[2] + ".zip")
        wait_for(lambda: archive.is_file() and zipfile.is_zipfile(archive), "O Firefox não salvou o ZIP da empresa.")
        with zipfile.ZipFile(archive) as package:
            cycles = json.loads(package.read("manifesto.json"))["cycles"]
            if sorted(c["id"] for c in cycles) != sorted(selected):
                raise RuntimeError("O ZIP não preservou a seleção dos ciclos.")
            for cycle in cycles:
                item, = (f for f in cycle["files"] if f["kind"] == "journey_evidence")
                if package.read(item["entry"]) != originals[cycle["id"]][1]:
                    raise RuntimeError("A ata no ZIP diverge do ciclo selecionado.")
        archive.rename(folder / filename)
    print("Firefox · dois pedidos vencidos no servidor, foco, renovação e seleção dos originais conferidos.", flush=True)


def preview(browser, front, archive):
    request, path, js, button = browser
    request("POST", path + "/url", {"url": front})
    open_panel(browser)
    field = wait_for(lambda: js("return historyPanel.querySelector('input[type=file]')"), "Campo do ZIP ausente.")
    request("POST", path + "/element/" + field[ELEMENT] + "/value", {"text": str(archive)})
    button("Conferir pacote")
    Keyboard(browser).tab_to("return [...historyPanel.querySelectorAll('button')].find(b=>b.textContent==='Confirmar recuperação')",
                             "a confirmação da recuperação")


def select_cycle(js, source):
    wait_for(lambda: js("""const field=historyPanel.querySelector('select');
        const opt=field && [...field.options].find(o=>o.textContent.includes(arguments[0]));
        if(!opt) return false;
        field.value=opt.value;
        field.dispatchEvent(new Event('change',{bubbles:true}));
        return true""", source[:8]), "O código de origem não apareceu na lista.")
    wait_for(lambda: js("""return historyPanel.textContent.includes(arguments[0]) &&
        !!historyPanel.querySelector('h5')""", source), "O ciclo selecionado não abriu.")


def check_download(browser, folder, originals):
    _, _, js, button = browser
    first, second = originals
    select_cycle(js, first)
    js("""const receive=Response.prototype.blob;
        Response.prototype.blob=async function(){
            const data=await receive.call(this);
            Response.prototype.blob=receive;
            await new Promise(resolve=>window.finishOriginal=resolve);
            return data;
        }""")
    button("Baixar ata.txt · versão 1 · Jornada " + originals[first][0])
    wait_for(lambda: js("return typeof window.finishOriginal==='function'"), "O primeiro download não começou.")
    select_cycle(js, second)
    js("window.finishOriginal()")
    activity, data = originals[second]
    if not js("return historyPanel.textContent.includes(arguments[0])", hashlib.sha256(data).hexdigest()):
        raise RuntimeError("O hash da ata selecionada diverge do original.")
    button("Baixar ata.txt · versão 1 · Jornada " + activity)
    file = folder / "ata.txt"
    wait_for(lambda: file.is_file() and file.read_bytes() == data, "A ata baixada diverge do ciclo selecionado.")
    if list(folder.glob("*.txt")) != [file]:
        raise RuntimeError("A troca de ciclo não cancelou o download anterior.")


def check_plan(browser, folder, source):
    _, _, js, button = browser
    select_cycle(js, source)
    if not js("""return [...historyPanel.querySelectorAll('p')].some(p=>p.textContent.includes(
        'Medidas · 1 · Execuções · 10 · Concluídas · 3 · Atrasadas · 7 · Evidência pendente · 1'))"""):
        raise RuntimeError("As contagens do histórico divergem do Plano da origem.")
    with zipfile.ZipFile(folder / "completo.zip") as package:
        cycle, = (c for c in json.loads(package.read("manifesto.json"))["cycles"] if c["id"] == source)
        executions = {row["execution"]: row for row in cycle["snapshot"]["executions"]}
        proofs = [item for item in cycle["files"] if item["kind"] == "execution_evidence"]
        if len(proofs) != 2 or len({row["sector"] for row in executions.values()}) != 7:
            raise RuntimeError("O pacote não trouxe as duas evidências e os sete setores esperados.")
        for proof in proofs:
            scope = executions[proof["id"]]["scope"]
            expected = ("Comprovante de " + scope).encode()
            if package.read(proof["entry"]) != expected:
                raise RuntimeError("O conteúdo do comprovante no ZIP diverge do setor da execução.")
            button("Baixar comprovante.txt · versão 1 · Execução · " + scope)
            saved = folder / "comprovante.txt"
            wait_for(lambda: saved.is_file() and saved.read_bytes() == expected,
                     "O comprovante baixado não corresponde ao setor escolhido.")
            saved.rename(folder / (proof["id"] + ".txt"))
    print("Firefox · dez execuções em sete setores, cinco contagens e dois comprovantes recuperados.", flush=True)


def check_layout(browser, source):
    request, path, js, _ = browser
    request("POST", path + "/window/rect", {"width": 1280, "height": 900})
    # A frame allows narrower layouts than the minimum Firefox window size.
    frame = js("""const frame=document.createElement('iframe');
        frame.style='width:320px;height:844px';
        frame.src=location.href;
        document.body.append(frame);
        return frame""")
    request("POST", path + "/frame", {"id": frame})
    open_panel(browser)
    select_cycle(js, source)
    js("historyPanel.querySelector('li details').open=true")
    for width in (320, 360, 390, 500, 1200):
        request("POST", path + "/frame", {"id": None})
        js("arguments[0].style.width=arguments[1]+'px'", frame, width)
        request("POST", path + "/frame", {"id": frame})
        if not js("""const root=document.documentElement;
            const bounds=historyPanel.getBoundingClientRect();
            const items=historyPanel.querySelectorAll('input, select, button, code');
            return window.innerWidth===arguments[0] && root.scrollWidth<=root.clientWidth+1 &&
                historyPanel.querySelectorAll('option').length===3 &&
                [...items].every(el=>el.getBoundingClientRect().left>=bounds.left-1 &&
                    el.getBoundingClientRect().right<=bounds.right+1)""", width):
            raise RuntimeError(f"O histórico recuperado com os dados da ata não coube em {width} px.")
    request("POST", path + "/frame", {"id": None})
    print("Firefox · seletor, dados do original e campo do ZIP conferidos de 320 a 1.200 px.", flush=True)


def check_tabs(browser, front, psql, folder, originals, check_expiry):
    request, path, js, _ = browser
    keyboard = Keyboard(browser)
    first = request("GET", path + "/window")
    preview(browser, front, folder / "completo.zip")
    if not js("""return arguments[0].every(code => [...historyPanel.querySelectorAll('li')]
        .some(item=>item.textContent.includes(code) && item.textContent.includes('Disponível para recuperar')))""",
              [source[:8] for source in originals]):
        raise RuntimeError("A prévia não distinguiu os dois ciclos de mesmo nome.")
    # The disposable destination has just one preview. Expire it only on the server.
    docker(*psql, "-c", "UPDATE rumo.portability_previews SET expires_at=now()-interval '1 second'")
    keyboard.press(keyboard.ENTER)
    wait_for(lambda: js("""return document.activeElement.textContent==='Conferir pacote' &&
        historyPanel.textContent.includes('A prévia está indisponível') &&
        historyPanel.querySelector('input[type=file]').files[0]?.name==='completo.zip'"""),
        "O vencimento no servidor não devolveu o foco ao botão de conferência com o mesmo ZIP.")
    keyboard.press(keyboard.ENTER)
    keyboard.tab_to("return [...historyPanel.querySelectorAll('button')].find(b=>b.textContent==='Confirmar recuperação')",
                    "a confirmação após a renovação da prévia")
    second = request("POST", path + "/window/new", {"type": "tab"})["handle"]
    request("POST", path + "/window", {"handle": second})
    preview(browser, front, folder / "parcial.zip")
    js("""const send=window.fetch;
        window.fetch=function(url,options){
            if(String(url).includes('/portability/restore/')){
                window.fetch=send;
                return Promise.reject(new TypeError('Network unavailable'));
            }
            return send.call(this,url,options);
        }""")
    keyboard.press(keyboard.ENTER)
    wait_for(lambda: js("""return document.activeElement.textContent==='Repetir confirmação' &&
        historyPanel.querySelector('input[type=file]').files[0]?.name==='parcial.zip'"""),
        "A interrupção antes do envio não preservou o ZIP e o foco para a repetição.")
    if docker(*psql, "-c", "SELECT count(*) FROM rumo.restored_cycles", text=True).strip() != "0":
        raise RuntimeError("O histórico mudou antes do envio da confirmação.")
    js("""const receive=Response.prototype.json;
        Response.prototype.json=async function(){
            const data=await receive.call(this);
            if(this.url.includes('/portability/restore/')){
                Response.prototype.json=receive;
                await new Promise(resolve=>window.finishRestore=resolve);
            }
            return data;
        }""")
    keyboard.press(keyboard.ENTER)
    wait_for(lambda: js("return typeof window.finishRestore==='function'"), "A confirmação não chegou à segunda aba.")
    js("historyPanel.querySelector('summary').focus(); window.finishRestore()")
    wait_for(lambda: js("return historyPanel.querySelector('select')?.options.length===2"), "O primeiro ciclo não foi recuperado.")
    if not js("return document.activeElement===historyPanel.querySelector('summary')"):
        raise RuntimeError("A confirmação desviou o foco que a pessoa tinha movido durante o envio.")
    request("POST", path + "/window", {"handle": first})
    wait_for(lambda: js("""return historyPanel.querySelector('select')?.options.length===2 &&
        historyPanel.textContent.includes('Ciclos disponíveis para recuperar: 1') &&
        document.activeElement.textContent==='Confirmar recuperação' && !document.activeElement.disabled"""),
        "A primeira aba não mostrou a recuperação parcial mantendo o foco.")
    print("Firefox · prévia atualizada após a recuperação parcial em outra aba.", flush=True)
    if check_expiry:
        print("Firefox · aguardando a validade de 15 minutos da prévia parcial.", flush=True)
        time.sleep(14 * 60)
        if not js("return document.activeElement.textContent==='Confirmar recuperação'"):
            raise RuntimeError("A prévia mudou antes do vencimento.")
        wait_for(lambda: js("""return document.activeElement.textContent==='Conferir pacote' &&
            historyPanel.querySelector('input[type=file]').files[0]?.name==='completo.zip' &&
            historyPanel.textContent.includes('O prazo da prévia terminou')"""),
            "A prévia venceu sem preservar o ZIP e o foco.", 90)
        keyboard.press(keyboard.ENTER)
    # Return a gateway error to the page after the real transaction commits.
    js("""const send=window.fetch.bind(window);
        window.fetch=async (...args)=>{
            const response=await send(...args);
            if(response.ok && response.url.includes('/portability/restore/')){
                window.fetch=send;
                window.lostReceipt=true;
                return new Response('Gateway indisponível',{status:502});
            }
            return response;
        }""")
    keyboard.activate("button", "Confirmar recuperação")
    wait_for(lambda: js("return document.activeElement.textContent==='Repetir confirmação'"),
             "A confirmação sem resposta não devolveu o foco à repetição.")
    if not js("return window.lostReceipt"):
        raise RuntimeError("O Firefox não recebeu a resposta de confirmação da API antes da interrupção.")
    request("POST", path + "/window", {"handle": second})
    request("POST", path + "/window", {"handle": first})
    wait_for(lambda: js("""return historyPanel.querySelector('select')?.options.length===3 &&
        [...historyPanel.querySelectorAll('button')].some(b=>b.textContent==='Repetir confirmação' && !b.disabled)"""),
             "O histórico atualizado não permitiu recuperar a resposta da mesma prévia.")
    keyboard.activate("button", "Repetir confirmação")
    wait_for(lambda: js("""return historyPanel.querySelector('select')?.options.length===3 &&
        historyPanel.textContent.includes('Ciclos recuperados: 1. Já existentes: 1.')"""),
        "A confirmação não preservou o ciclo da segunda aba.")
    if not js("""return document.activeElement===historyPanel.querySelector('[role=status]') &&
        document.activeElement.textContent==='Ciclos recuperados: 1. Já existentes: 1.'"""):
        raise RuntimeError("O foco não chegou ao resultado da confirmação.")
    keyboard.press(keyboard.TAB)
    if not js("return document.activeElement===historyPanel.querySelector('select')"):
        raise RuntimeError("Tab não levou do resultado à seleção do ciclo recuperado.")
    events = docker(*psql, "-c", "SELECT count(*) FROM rumo.audit_events WHERE action='portability.return_completed'", text=True)
    if events.strip() != "2":
        raise RuntimeError("A repetição alterou a quantidade de confirmações gravadas.")
    print("Firefox · reenvio antes da gravação e resposta 502 após a gravação conferidos, com dois eventos de conclusão.", flush=True)
    check_download(browser, folder, originals)
    print("Firefox · dois ciclos homônimos, troca com download pendente e bytes da ata conferidos.", flush=True)
    check_plan(browser, folder, next(iter(originals)))
    check_layout(browser, next(iter(originals)))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--prazo", action="store_true", help="aguardar o vencimento real da prévia parcial")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(dir=ROOT, prefix="aceite-retorno-") as tmp:
        folder = Path(tmp)
        with gecko_server(available_ports(1)[0]) as driver:
            with firefox_session(driver, folder) as browser:
                originals, public_key = packages(browser, folder)
            with destination(public_key) as (front, psql), firefox_session(driver, folder) as browser:
                check_tabs(browser, front, psql, folder, originals, args.prazo)


if __name__ == "__main__":
    main()
