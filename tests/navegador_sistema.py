"""Percorre menus dos perfis de demonstração no Firefox instalado, sem enviar formulários de negócio."""
import argparse
import time

from navegador_individual import available_ports, firefox_session, gecko_server
from navegador_interface import enter_demo, wait_for

BASE = "http://localhost:3000"
ITEMS = "return [...document.querySelectorAll('.nav button:not(.subitem)')].map(b=>b.textContent.trim())"
CHECK = """
const root = document.documentElement, issues = [];
if (root.scrollWidth>root.clientWidth+1) issues.push('largura '+root.scrollWidth+' em '+root.clientWidth);
const ids=[...document.querySelectorAll('main [id]')].map(e=>e.id);
if (new Set(ids).size!==ids.length) issues.push('IDs duplicados');
for (const el of document.querySelectorAll('main [role="alert"],main [role="status"]')) {
  if (!el.getClientRects().length) continue;
  const text=el.innerText.trim();
  if (text && (el.role==='alert' || /erro interno|não foi possível|^404|failed to fetch|networkerror/i.test(text)))
    issues.push(text.slice(0,100));
}
return [...issues, ...(window.auditErrors || []).splice(0)];
"""



def check_cycles(js):
    """Use a segunda página, busque um código e abra um link para outro ciclo."""
    dashboard = '.workspace > [data-area=v8dashboard] .cycle-picker'
    if not js("return !!document.querySelector(arguments[0]+' .cycle-pages button')", dashboard):
        return
    first = js("""const p=document.querySelector(arguments[0]), s=p.querySelector('label > select');
        p.querySelector('.cycle-pages button:last-child').click();return s.value""", dashboard)
    target = wait_for(lambda: js("""const p=document.querySelector(arguments[0]),s=p.querySelector('label > select');
        if (!p.querySelector('.cycle-pages button:first-of-type:enabled'))return false;
        if(s.value!==arguments[1] || s.options.length>41)throw new Error('A página alterou a seleção');
        return s.options[1].value""", dashboard, first), "Segunda página do painel")
    for query in ("nenhum-ciclo-com-este-nome-xyz", target):
        js("""const input=document.querySelector(arguments[0]+' input');
            Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set.call(input,arguments[1]);
            input.dispatchEvent(new Event('input',{bubbles:true}));""", dashboard, query)
        wait_for(lambda: js("""const s=document.querySelector(arguments[0]+' label > select');
            return s.value===arguments[1] && (arguments[2] ? s.options.length===2 && s.options[1].value===arguments[2] : s.disabled)""",
                            dashboard, first, target if query == target else ""), "Busca e preservação do ciclo")
    js("""const s=document.querySelector(arguments[0]+' label > select');
        s.value=arguments[1];s.dispatchEvent(new Event('change',{bubbles:true}))""", dashboard, target)
    wait_for(lambda: js("return document.querySelector('article[data-cycle]')?.dataset.cycle===arguments[0]",target),
             "Detalhe do ciclo escolhido")
    js("document.querySelector('article[data-cycle] [data-area=resultados] > button').click()")
    wait_for(lambda: js("""return document.querySelector('.workspace > [data-area=resultados] .cycle-picker > label select')?.value===arguments[0]""", target),
             "Atalho de resultados do ciclo selecionado")
    js("location.hash='#jornada/'+arguments[0]", first)
    wait_for(lambda: js("""return document.querySelector('article[data-cycle]')?.dataset.cycle===arguments[0] &&
            !!document.querySelector('article[data-cycle] [aria-label="Jornada do ciclo"]')""",first),
             "Acesso à Jornada pelo link")
    js("""history.replaceState(null,'',location.pathname);
        document.querySelector(arguments[0]+' .cycle-filter button')?.click();""",dashboard)
    print("Busca, paginação, resultados e link da Jornada conferidos.", flush=True)


def check_export(js):
    wait_for(lambda: js("return !!document.querySelector('.workspace > [data-area=fiscal] fieldset')"),
             "Carregamento dos ciclos para exportação")
    if not js("return !!document.querySelector('.workspace > [data-area=fiscal] .cycle-pages button')"):
        return
    js("""const p=document.querySelector('.workspace > [data-area=fiscal] .cycle-picker');
        p.querySelector('input[type=checkbox]').click();p.querySelector('.cycle-pages button:last-child').click()""")
    wait_for(lambda: js("""const b=document.querySelector('.workspace > [data-area=fiscal] .cycle-pages button:enabled');
        if(b?.textContent!=='Anteriores')return false;b.click();return true"""), "Volta à lista de exportação")
    wait_for(lambda: js("""const el=document.querySelector('.workspace > [data-area=fiscal] .cycle-picker input[type=checkbox]');
        if(!el.checked)return false;el.click();return true"""), "Marcação perdida na exportação")
    print("Marcação da exportação mantida entre páginas.", flush=True)


def check_clients(js):
    picker = '.cycle-picker[aria-label="Cliente da parceira"]'
    client = js("""const s=document.querySelector(arguments[0]+' select');
        if (!s || s.options.length<2) return null;
        s.selectedIndex=1;s.dispatchEvent(new Event('change',{bubbles:true}));return s.value""", picker)
    if client:
        wait_for(lambda: js("""const clients=document.querySelectorAll('details[data-client]');
                if(clients.length!==1 || clients[0].dataset.client!==arguments[0])return false;
                clients[0].open=true;return clients[0].querySelectorAll('select[name=mode]').length>0""",client),
                 "Atribuições de outra empresa ou controles ausentes")
        print("Cliente selecionada e controles da parceira conferidos.", flush=True)


def navigate(browser, width):
    request, path, js, _ = browser
    request("POST", path+"/url", {"url": BASE+"/"})
    if width:
        frame = js("""const f=document.createElement('iframe');f.style.border='0';f.width=arguments[0];f.height=844;
            f.src=location.href;document.body.append(f);f.scrollIntoView();return f""", width)
        request("POST", path+"/frame", {"id": frame})
    profiles = wait_for(lambda: js("""return [...document.querySelectorAll('.login select:enabled option')]
        .map(o=>o.value).join(',')"""), "Perfis indisponíveis").split(',')
    js("""window.auditErrors=[];
        window.addEventListener('error',e=>window.auditErrors.push(e.message));
        window.addEventListener('unhandledrejection',e=>window.auditErrors.push(String(e.reason)));""")
    print(js("return [navigator.userAgent,innerWidth]"), flush=True)
    failures = []
    total = 0

    def check(label):
        for issue in js(CHECK):
            failures.append((label, issue))
            print("Revisar", label, issue, flush=True)

    check("entrada")
    for i, profile in enumerate(profiles):
        name = profile.removeprefix("rumo-demo-")
        if i == 0:
            enter_demo(browser, profile)
        else:
            js("""const s=document.querySelector('.v8-context select');s.value=arguments[0];
                s.dispatchEvent(new Event('change',{bubbles:true}));""", profile)
        wait_for(lambda: js("""return document.querySelector('.v8-context select')?.value===arguments[0] &&
            [...document.querySelectorAll('main button')].some(b=>b.textContent==='Atualizar acesso'&&!b.disabled)
            && document.querySelector('.nav button') && !document.querySelector('main').innerText.includes('Consultando módulos')""", profile),
            "Carregamento de "+name)
        if name in ("alfa", "beta", "review-alfa", "signer-alfa"):
            wait_for(lambda: js("return !!document.querySelector('article[data-cycle]') || document.body.innerText.includes('Nenhum ciclo disponível.')"),
                     "Ciclos de "+name)
        time.sleep(.8)
        check(name)
        if name == "alfa":
            check_cycles(js)
        labels = js(ITEMS)
        print(name, len(labels), "destinos", js("return document.documentElement.scrollHeight"), "px", flush=True)
        visited = set()
        for label in labels:
            if label in visited:
                failures.append((name, "atalho repetido", label))
                continue
            visited.add(label)
            print("  ", label, flush=True)
            opened = js("""const b=[...document.querySelectorAll('.nav button:not(.subitem)')]
                .find(b=>b.textContent.trim()===arguments[0]);if(!b)return false;
                const toggle=document.querySelector('.v8-nav-toggle');
                if(toggle.offsetWidth && toggle.getAttribute('aria-expanded')==='false') toggle.click();
                b.closest('details').open=true;b.click();return b.hasAttribute('aria-expanded')?'choose':'direct';""", label)
            if not opened:
                failures.append((name, label, "sumiu"))
                continue
            if opened == "choose":
                wait_for(lambda: js("""const choices=[...document.querySelectorAll('.nav .subitem')];
                    if(!choices.length)return false;choices[0].click();return true"""), "Submenu "+label)
            time.sleep(.32)
            current = js("return document.querySelector('.nav [aria-current=location]')?.textContent.trim()")
            if current != label:
                failures.append((name, label, "ativo", current))
            if label == "Gestão da carteira parceira":
                check_clients(js)
            if label == "Pareceres sobre atualizações da Jornada":
                wait_for(lambda: js("""const desk=document.querySelector('[data-current-panel]');
                    return !!desk?.querySelector('h4') || desk?.innerText.includes('Nenhum ciclo')"""),
                         "Pareceres não carregados")
            if label == "Exportar documentação e histórico" and name == "alfa":
                check_export(js)
            if label == "Evidências e atas":
                wait_for(lambda: js("return !!document.querySelector('details[data-journey-files][open]')"),
                         "Evidências da Jornada de "+name)
            check(name+" · "+label)
            total += 1
            js("document.querySelector('.topbar button')?.click()")
            if label == "Jornada de gestão":
                for extra in js(ITEMS):
                    if extra not in labels:
                        labels.append(extra)
    js("document.querySelector('.side-foot button').click()")
    wait_for(lambda: js("return !!document.querySelector('.login select') && !document.querySelector('.workspace')"), "Saída")
    for route in ("coleta", "documentos"):
        if width:
            js("location.assign(arguments[0])", "/"+route+"/")
            wait_for(lambda: js("return location.pathname===arguments[0]", "/"+route+"/"), "Carregamento de "+route)
        else:
            request("POST", path+"/url", {"url": BASE+"/"+route+"/"})
        wait_for(lambda: js("return document.body.innerText.trim()"), "Rota "+route)
        time.sleep(.4)
        check(route)
    print(len(profiles), "perfis,", total, "destinos,", len(failures), "falhas", flush=True)
    if failures:
        raise AssertionError(failures)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--largura", type=int, help="largura do quadro para conferir a navegação móvel")
    args = parser.parse_args()
    with gecko_server(available_ports(1)[0]) as driver, firefox_session(driver) as browser:
        browser[0]("POST", browser[1]+"/window/rect", {"width": 1340, "height": 920})
        navigate(browser, args.largura)
