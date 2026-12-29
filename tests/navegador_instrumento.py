"""Extrai trechos de originais fictícios e confere a revisão humana no Firefox."""
import json
import uuid

from apuracao_demo import TECH
from coleta_demo import ADMIN
from governanca_metodo_demo import EDITOR, Governanca, file
from navegador_escuta import model_service
from navegador_individual import available_ports, firefox_session, gecko_server
from navegador_interface import enter_demo, wait_for
from navegador_retorno import frontend
from retorno_isolado import docker, isolated_source


def run(browser, front, fixture, ident):
    request, session, js, button = browser
    request("POST", session + "/url", {"url": front})

    def choose(value):
        return js("""const option=[...document.querySelectorAll('option')].find(o=>o.value===arguments[0]);
            if(!option || !option.parentElement.offsetParent)return false;
            const select=option.parentElement;
            select.value=option.value;
            select.dispatchEvent(new Event('change',{bubbles:true}));
            return true;""", value)

    enter_demo(browser, "rumo-demo-method")
    wait_for(lambda: js("""const summary=[...document.querySelectorAll('summary')].find(s=>s.offsetParent &&
        s.textContent==='Governança e importação de instrumentos');
        if(!summary)return false;summary.click();return true;"""), "Governança ausente.")
    wait_for(lambda: choose(ident), "Proposta ausente.")
    for source in ("questionário", "manual"):
        button("Analisar " + source + " com IA local · linha 1")
        button("Acrescentar trecho do " + source)
    assert js("return document.body.innerText.includes('Itens e opções · 1') && document.body.innerText.includes('Dimensões e fórmulas · 1')")

    def current():
        return next(p for p in fixture.expect(200, "/methods", EDITOR)["proposals"] if p["id"] == ident)

    assert current()["revision"] == 1
    button("Salvar critérios em rascunho")
    wait_for(lambda: current()["revision"] == 2, "O rascunho não foi salvo.")
    saved = current()
    assert saved["state"] == "draft"
    item, = saved["definition"]["items"]
    assert item["text"] == "Você conhece as prioridades da equipe?" and item["reference"] == "Questionário, linha 1"
    assert item["options"] == [{"label":"Nunca","score":0},{"label":"Sempre","score":1}]
    dim, = saved["definition"]["dimensions"]
    assert "linha 2" in dim["reference"] and "soma dos itens" in dim["reference"] and dim["operation"] == ""
    assert choose("rumo-demo-admin")
    wait_for(lambda: js("""const summary=[...document.querySelectorAll('summary')].find(s=>s.offsetParent &&
        s.textContent==='Uso e simulação de custos da IA local');
        if(!summary)return false;summary.click();return true;"""), "Painel de uso da IA ausente.")
    button("Consultar uso da IA")
    wait_for(lambda: js("return document.body.innerText.includes('2 análises concluídas')"),
             "O painel não conferiu o uso do modelo.")
    assert js("return document.body.innerText.includes('108 tokens de entrada · 20 de saída')")
    for name, value in [("in0","10000"),("out0","1000"),("limit","1"),("revenue","10")]:
        js("""const input=document.querySelector('input[name="'+arguments[0]+'"]');
              input.value=arguments[1];input.dispatchEvent(new Event('input',{bubbles:true}));""", name, value)
    button("Simular custo")
    wait_for(lambda: js("""return document.body.innerText.includes('11% da receita informada') &&
        document.body.innerText.includes('110% do limite informado')"""), "Custo ou proporção divergente.")
    print("Firefox · custo estimado e alerta do limite conferidos.", flush=True)
    print("Firefox · texto, opções, valores originais e referência do critério conferidos no rascunho.", flush=True)


def main():
    port, driver_port = available_ports(2)
    with isolated_source(frontend_origin=f"http://localhost:{port}", method_model="modelo-ficticio") as (api, psql):
        ident = str(uuid.uuid4())
        f = Governanca()
        f.expect(204, "/methods", EDITOR, "POST", {
            "id":ident, "name":"Exercício de importação",
            "questionnaire":file("formulario.txt","Você conhece as prioridades da equipe?\nNunca = 0\nSempre = 1".encode()),
            "manual":file("manual.txt","Dimensão de organização\nCalcule a soma dos itens da dimensão.".encode()),
        })
        path = "/methods/" + ident
        body = {"kind":"manual","revision":1,"start":1}
        for profile in (TECH, ADMIN):
            f.expect(404, path+"/suggest", profile, "POST", body)
        f.expect(400, path+"/suggest", EDITOR, "POST", {**body,"start":0})
        with model_service(psql, None), frontend(api, port) as front, gecko_server(driver_port) as driver, firefox_session(driver) as browser:
            run(browser, front, f, ident)
            f.expect(409, path+"/suggest", EDITOR, "POST", body)
            f.expect(409, path, TECH, "POST", {"operation":"review","revision":2})
        rows = docker(*psql, "-c", "SELECT details FROM rumo.audit_events WHERE action='method.source_analyzed'", text=True).splitlines()
        assert len(rows) == 2
        for row in rows:
            assert set(json.loads(row)) == {"model","modelDigest","provider","inputTokens","outputTokens","promptVersion","kind","revision"}
        f.expect(503, path+"/suggest", EDITOR, "POST", {**body,"revision":2})
        print("Acesso, revisão desatualizada, auditoria e serviço desligado conferidos.", flush=True)


if __name__ == "__main__":
    main()
