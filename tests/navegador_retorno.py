"""Confere no Firefox o retorno de ciclos homônimos em duas abas de uma instalação vazia."""
import argparse
import base64
import hashlib
import tempfile
import time
from contextlib import contextmanager
from pathlib import Path
from urllib.request import urlopen
from uuid import uuid4

from apuracao_demo import download
from coleta_demo import ADMIN
from navegador_individual import available_ports, firefox_session, gecko_server
from navegador_interface import ELEMENT, Keyboard, wait_for
from plano_demo import Plano
from retorno_isolado import PORT, ROOT, docker, isolated_installation, isolated_source


def packages(folder):
    with isolated_source():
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
        for name, ids in (("parcial.zip", list(originals)[:1]), ("completo.zip", list(originals))):
            ticket = fixture.expect(201, PORT, ADMIN, "POST", {"cycles": ids})
            code, archive = download(PORT + "/" + ticket["id"] + "/archive", ADMIN)
            fixture.assertEqual(code, 200)
            (folder / name).write_bytes(archive)
        code, public_key = download(PORT + "/issuer", ADMIN)
        fixture.assertEqual((code, len(public_key)), (200, 32))
        return originals, public_key


@contextmanager
def destination(public_key):
    port, = available_ports(1)
    front = f"http://localhost:{port}"
    with isolated_installation(frontend_origin=front) as (api, trust, psql):
        (trust / (hashlib.sha256(public_key).hexdigest() + ".pub")).write_bytes(public_key)
        container = docker("compose", "-f", ROOT.parent / "app/compose.yml", "run", "--rm", "-d", "--no-deps",
                           "-p", f"127.0.0.1:{port}:3000", "-e", "NEXT_PUBLIC_RUMO_DEMO=true",
                           "-e", "NEXT_PUBLIC_API_BASE_URL=" + api,
                           "frontend", text=True).strip()
        try:
            def ready():
                try:
                    with urlopen(front, timeout=15) as response:
                        return response.status == 200
                except OSError:
                    return False
            wait_for(ready, "A interface de demonstração não iniciou.", 90)
            yield front, psql
        finally:
            docker("stop", container)


def open_panel(browser):
    request, path, js, _ = browser
    wait_for(lambda: js("""const profile = document.querySelector('option[value="rumo-demo-alfa"]')?.parentElement;
        if (!profile || ![...document.querySelectorAll('button')].some(b=>b.textContent==='Atualizar acesso' && !b.disabled)) return false;
        profile.value='rumo-demo-alfa';
        profile.dispatchEvent(new Event('change',{bubbles:true}));
        return true"""), "O perfil da empresa fictícia não apareceu.")
    summary = wait_for(lambda: js("""return [...document.querySelectorAll('summary')]
        .find(s => s.textContent === 'Recuperar histórico da empresa')"""), "Seção de recuperação ausente.")
    request("POST", path + "/element/" + summary[ELEMENT] + "/click", {})
    js("window.historyPanel=arguments[0].parentElement", summary)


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
        keyboard.activate("button", "Confirmar recuperação")
    else:
        keyboard.press(keyboard.ENTER)
    wait_for(lambda: js("""return historyPanel.querySelector('select')?.options.length===3 &&
        historyPanel.textContent.includes('Ciclos recuperados: 1. Já existentes: 1.')"""),
        "A confirmação não preservou o ciclo da segunda aba.")
    if not js("""return document.activeElement===historyPanel.querySelector('[role=status]') &&
        document.activeElement.textContent==='Ciclos recuperados: 1. Já existentes: 1.'"""):
        raise RuntimeError("O foco não chegou ao resultado da confirmação.")
    keyboard.press(keyboard.TAB)
    if not js("return document.activeElement===historyPanel.querySelector('select')"):
        raise RuntimeError("Tab não levou do resultado à seleção do ciclo recuperado.")
    check_download(browser, folder, originals)
    print("Firefox · dois ciclos homônimos, troca com download pendente e bytes da ata conferidos.", flush=True)
    check_layout(browser, next(iter(originals)))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--prazo", action="store_true", help="aguardar o vencimento real da prévia parcial")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(dir=ROOT, prefix="aceite-retorno-") as tmp:
        folder = Path(tmp)
        originals, public_key = packages(folder)
        with destination(public_key) as (front, psql), gecko_server(available_ports(1)[0]) as driver:
            with firefox_session(driver, folder) as browser:
                check_tabs(browser, front, psql, folder, originals, args.prazo)


if __name__ == "__main__":
    main()
