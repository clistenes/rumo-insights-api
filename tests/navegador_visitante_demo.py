"""Retirada de uma liberação com a pasta do visitante aberta no Firefox."""
import os
import re
from pathlib import Path
from tempfile import TemporaryDirectory
from uuid import uuid4

from apuracao_demo import Apuracao, TECH
from coleta_demo import ADMIN
from convite_documental_demo import Convite
from navegador_individual import ROOT, available_ports, firefox_session, gecko_server
from navegador_interface import ELEMENT, Keyboard, wait_for


def check_folder(browser, downloads, pending):
    cycle = Apuracao()
    cycle.cycle("Pasta com AEP e inventário")
    for _ in range(5):
        cycle.submit()
    cycle.close()
    docs = cycle.path + "/documents"
    release = cycle.assessment + "/release"
    cycle.expect(204, release, TECH, "POST", {"kind": "risk_matrix", "release": True})
    cycle.expect(204, docs + "/pathway", ADMIN, "POST", {"pathway": "pgr", "revision": 0})
    aep, inventory = str(uuid4()), str(uuid4())
    cycle.expect(204, docs + "/aep", ADMIN, "POST", {"id": aep, "pathwayRevision": 1,
                 "title": "Avaliação independente", "file": {"name": "avaliacao.txt", "data": "QUVQ"}})
    cycle.expect(204, docs + "/inventory", TECH, "POST", {"id": inventory, "pathwayRevision": 1})
    cycle.expect(204, docs + "/selection", ADMIN, "POST", {"revision": 0,
                 "items": [{"id": doc, "download": True} for doc in (aep, inventory)]})
    guest = Convite()
    guest.email = f"consulta-{uuid4()}@example.test"
    guest.invites = docs + "/invitations"
    invitation, _ = guest.invite()
    front = os.environ.get("RUMO_FRONTEND_ORIGIN", "http://localhost:3000").rstrip("/")
    request, path, js, button = browser
    keyboard = Keyboard(browser)
    request("POST", path + "/url", {"url": front + "/documentos/#" + invitation})
    button("Receber código por e-mail")
    code = re.search(r"único é ([A-Z2-7]{13})", guest.message("Codigo de acesso aos documentos"))
    field = wait_for(lambda: js("return document.querySelector('main input')"), "Campo do código ausente.")
    request("POST", path + "/element/" + field[ELEMENT] + "/value", {"text": code[1]})
    keyboard.press(Keyboard.ENTER)
    keyboard.tab_to("""return [...document.querySelectorAll('main section button')]
        .find(b => b.textContent.endsWith('.docx'))""", "o original em Word")
    if pending:
        # Hold the actual response until the visitor has received the updated listing.
        js("""const receive = Response.prototype.blob;
            Response.prototype.blob = async function() {
                const data = await receive.call(this);
                if (this.url.endsWith('/docx')) {
                    await new Promise(resolve => window.finishWord = resolve);
                }
                return data;
            };""")
        keyboard.press(Keyboard.ENTER)
        wait_for(lambda: js("return typeof window.finishWord === 'function'"), "A transferência do Word não começou.")
    cycle.expect(204, release, TECH, "POST", {"kind": "risk_matrix", "release": False})
    if pending:
        js("window.dispatchEvent(new Event('focus'))")
    else:
        keyboard.press(Keyboard.ENTER)
    wait_for(lambda: js("""return document.querySelectorAll('main article').length === 1 &&
        document.querySelector('main article h4').textContent.includes('Avaliação independente') &&
        document.activeElement.matches('main [role=status]') && document.activeElement.textContent.includes('indisponível')"""),
        "A pasta não preservou a AEP com o foco no aviso de retirada do inventário.")
    if pending:
        js("window.finishWord()")
    keyboard.activate("button", "Baixar avaliacao.txt")
    original = downloads / "avaliacao.txt"
    wait_for(lambda: original.is_file() and original.read_bytes() == b"AEP", "A AEP não chegou ao navegador.")
    if list(downloads.glob("*.docx")):
        raise RuntimeError("O navegador recebeu o inventário após a retirada da liberação.")
    cycle.expect(204, guest.invites + "/" + invitation + "/revoke", ADMIN, "POST")
    button("Baixar avaliacao.txt")
    wait_for(lambda: js("""return !document.querySelector('main article') &&
        document.activeElement.matches('main [role=status]')"""), "O convite revogado manteve a consulta.")
    moment = "durante a transferência" if pending else "antes do download"
    print(f"Firefox · retirada {moment}, download da AEP e revogação do convite conferidos.")


def main():
    for pending in (False, True):
        with TemporaryDirectory(dir=ROOT, prefix="aceite-visitante-") as folder:
            with gecko_server(available_ports(1)[0]) as driver, firefox_session(driver, Path(folder)) as browser:
                check_folder(browser, Path(folder), pending)


if __name__ == "__main__":
    main()
