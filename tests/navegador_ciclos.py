"""Exercita os seletores com ciclos homônimos em um banco temporário."""
from datetime import datetime, timedelta, timezone

from coleta_demo import ADMIN, ALFA, http
from navegador_individual import available_ports, firefox_session, gecko_server
from navegador_interface import enter_demo, wait_for
from navegador_retorno import frontend
from navegador_sistema import check_cycles, check_export
from retorno_isolado import isolated_source


def run():
    port, driver_port = available_ports(2)
    deadline = datetime.now(timezone.utc)+timedelta(days=5)
    body = {"name": "Ciclo de avaliação", "eligible": 5, "purpose": "Conferência de histórico",
            "matrixSize": 4, "deadline": deadline.isoformat()}
    with isolated_source(frontend_origin=f"http://localhost:{port}") as (api, _):
        for _ in range(42):
            status, _ = http(ALFA, ADMIN, "POST", body)
            if status != 201:
                raise RuntimeError("A instalação não criou os ciclos de teste")
        with frontend(api, port) as front, gecko_server(driver_port) as driver, firefox_session(driver) as browser:
            request, path, js, button = browser
            request("POST", path+"/url", {"url": front+"/"})
            enter_demo(browser, "rumo-demo-alfa")
            wait_for(lambda: js("return !!document.querySelector('article[data-cycle]')"), "Lista de ciclos")
            if not js("""const options=[...document.querySelectorAll('[data-area=v8dashboard] .cycle-picker > label select option')];
                    return options.length===40 && new Set(options.map(o=>o.textContent)).size===40 &&
                    document.querySelectorAll('article[data-cycle]').length===1"""):
                raise RuntimeError("Ciclos homônimos não identificados ou paginação ausente")
            check_cycles(js)
            js("""document.querySelector('.workspace > [data-area=fiscal] > details').open=true""")
            check_export(js)
            js("""const form=document.querySelector('[data-area=ciclo] input[name=purpose]').form;
                form.closest('details').open=true;
                for (const [name,value] of Object.entries(arguments[0])) form.elements[name].value=value;""",
               {"name": "Nova avaliação", "purpose": "Teste do seletor", "eligible": 5,
                "deadline": deadline.strftime("%Y-%m-%dT%H:%M")})
            button("Criar ciclo")
            original = wait_for(lambda: js("""const a=document.querySelector('article[data-cycle]');
                return a?.querySelector('h4').textContent.includes('Nova avaliação') && a.dataset.cycle"""),
                                "O novo ciclo não foi selecionado")
            button("Iniciar teste")
            request("POST", path+"/alert/accept", {})
            wait_for(lambda: js("""const a=document.querySelector('article[data-cycle]');
                return a && a.dataset.cycle!==arguments[0] && !!a.querySelector('a[href*="/coleta"]')""", original),
                     "O convite não ficou visível no teste isolado")
            button("Voltar ao ciclo oficial")
            wait_for(lambda: js("""return document.querySelector('article[data-cycle]')?.dataset.cycle===arguments[0] &&
                !document.querySelector('article[data-cycle] a[href*="/coleta"]')""", original), "Retorno ao ciclo oficial")
            print("Criação, convite de teste e retorno ao ciclo oficial conferidos.", flush=True)


if __name__ == "__main__":
    run()
