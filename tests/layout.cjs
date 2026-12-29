// Run with layout_containers.py. Both origins are local to the temporary Docker installation.
const fs = require('node:fs');
const {isDeepStrictEqual} = require('node:util');
const engines = require('playwright-core');
const [quick, ...names] = process.argv.slice(2);
const token = process.env.RUMO_SAMPLE;
const base = 'http://localhost:3000';
const widths = quick === '1' ? [1280,320] : [1280,1001,1000,768,390,320];
const source = fs.readFileSync('/prototype.html','utf8')
  .replace(/<link [^>]+>/g,'').replace(/<script src="[^"]+"><\/script>/g,'')
  .replace('<style>', `<style>
    @font-face{font-family:Manrope;src:url(/manrope.ttf);font-weight:200 800}
    @font-face{font-family:"Bricolage Grotesque";src:url(/bricolagegrotesque.ttf);font-weight:200 800}`);
const out = '/checks/';
const failures = [];
const note = (...args) => console.log(...args);

async function check(engine) {
  const browser = await engines[engine].launch({headless:true});
  const page = await browser.newPage({viewport:{width:1280,height:880},locale:'pt-BR'});
  page.setDefaultTimeout(90000);
  const report = {engine,widths,prototype:[],profiles:{},views:[],errors:[]};
  const log = issue => {report.errors.push(issue); failures.push(issue); note(engine, JSON.stringify(issue).slice(0,500));};
  let view = 'protótipo';
  page.on('pageerror', err=>log([view,err.message.slice(0,160)]));
  page.on('response', response=>{
    if(response.status()>=500)log([view,'HTTP',response.status(),new URL(response.url()).pathname]);
  });
  page.on('console', msg=>{
    if(msg.type()!=='error')return;
    const text=msg.text();
    if (text.includes('same key')) log([view,'chave duplicada',text.slice(-100)]);
    else if (text.includes('Network process crashed')) log([view,'processo de rede do navegador interrompido']);
    else note(engine,'console',text.slice(0,250));
  });
  page.on('dialog',d=>d.dismiss());
  await page.route('**/*',route=>{
    const url = new URL(route.request().url());
    if (url.hostname !== 'localhost') return route.abort();
    if (url.pathname === '/reference') return route.fulfill({contentType:'text/html; charset=utf-8',body:source});
    if (['/bricolagegrotesque.ttf','/manrope.ttf'].includes(url.pathname)) return route.fulfill({path:'/brand'+url.pathname});
    return route.continue();
  });
  async function capture(name) {
    await page.evaluate(()=>document.fonts.ready);
    await page.screenshot({path:out+engine+'-'+name+'.png', animations:'disabled',timeout:15000});
  }
  async function size(width) {
    await page.setViewportSize({width,height:880});
    await page.evaluate(()=>new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(()=>r()))));
  }
  async function inspect(name, screenWidths = widths, photos = false) {
    view = name;
    for (const width of screenWidths) {
      await size(width);
      const info = await page.evaluate(()=>{
        const root=document.documentElement;
        const side=document.querySelector('.side');
        const menu=document.querySelector('.v8-nav-toggle');
        // Firefox may retain the last layout boxes of closed disclosures.
        const controls=[...document.querySelectorAll('input,select,textarea,button,summary')]
          .filter(el=>el.checkVisibility({visibilityProperty:true}));
        const outside = controls.filter(el=>{
          const box=el.getBoundingClientRect();
          if(box.left>=-1 && box.right<=root.clientWidth+1)return false;
          for(let p=el.parentElement;p && p!==document.body;p=p.parentElement){
            if(['auto','scroll'].includes(getComputedStyle(p).overflowX) && p.scrollWidth>p.clientWidth)return false;
          }
          return true;
        }).map(e=>e.tagName+' '+(e.name||e.textContent.trim()).slice(0,45));
        return {overflow:root.scrollWidth-root.clientWidth,controls:controls.length,outside,
          sidebar:side?.getBoundingClientRect().width, toggle:menu && getComputedStyle(menu).display!=='none'};
      });
      report.views.push({name,width,...info});
      if (info.overflow>1 || info.outside.length || info.sidebar && (width>1000 && info.sidebar!==246 || info.toggle!==(width<=1000))) {
        log([name,width,info]);
        if (info.overflow>1) {
          const elements=await page.evaluate(()=>[...document.querySelectorAll('body *')]
            .filter(e=>e.checkVisibility() && e.getBoundingClientRect().right>document.documentElement.clientWidth+1)
            .slice(0,5).map(e=>[e.tagName,e.className,e.getBoundingClientRect().width]));
          note(engine,'elementos fora da largura',elements);
        }
      }
      if (photos && [1280,390].includes(width)) {
        if (name==='jornada') await page.locator('.j-layout').first().evaluate(node=>node.scrollIntoView({block:'start'}));
        await capture(name+'-'+width);
      }
    }
    await size(1280);
  }
  function design() {
    return page.evaluate(()=>{
      const css=(selector,props)=>props.map(key=>{
        const value=getComputedStyle(document.querySelector(selector))[key];
        return key==='fontFamily' ? value.replaceAll('"','') : value;
      });
      return {
        body:css('body',['backgroundColor','color','fontSize','fontFamily']),
        sidebar:css('.side',['backgroundColor','color','width']),
        logo:css('.side img',['width']),
        main:css('main',['paddingTop','paddingLeft','paddingRight']),
        nav:css('.side summary',['fontSize','color']),
        heading:css('main h1',['fontFamily','fontSize']),
        theme:['--accent','--primary','--surface','--line','--side','--bg'].map(k=>{
          const sample=document.createElement('span');
          sample.style.color='var('+k+')';
          document.body.append(sample);
          const value=getComputedStyle(sample).color;
          sample.remove();
          return value;
        }),
      };
    });
  }
  try {
    await page.goto(base+'/reference');
    await page.waitForSelector('#lu',{state:'attached'});
    const loginSize=()=>page.evaluate(()=>{
      const card=document.querySelector('.login .card');
      return [card.offsetWidth,getComputedStyle(card).padding,getComputedStyle(card).borderRadius,
        document.querySelector('.login .logo img').offsetWidth,getComputedStyle(document.querySelector('.login')).backgroundImage];
    });
    const refLogin=await loginSize();
    await capture('original-login');
    await page.evaluate(()=>{
      const sel = document.querySelector('#lu');
      sel.selectedIndex=1;
      sel.dispatchEvent(new Event('change'));
      document.querySelector('#lf').requestSubmit();
    });
    await page.waitForSelector('.side .nav');
    const reference=await design();
    report.reference=reference;
    const pages=await page.locator('.nav button[data-p]').evaluateAll(bs=>bs.map(b=>[b.dataset.p,b.textContent.trim()]));
    if(pages.length!==22)throw Error('O perfil de referência da empresa deve apresentar 22 áreas.');
    for (const [code,label] of pages) {
      await page.evaluate(code=>document.querySelector('.nav [data-p="'+code+'"]').click(),code);
      const details=await page.evaluate(()=>({heading:document.querySelector('main h1,main h2')?.textContent,
        cards:document.querySelectorAll('main .card').length,controls:document.querySelectorAll('main button').length}));
      report.prototype.push({code,label,...details});
      if(engine==='chromium' && quick!=='1' || ['v8dashboard','v7journey','plano','resultados'].includes(code))
        await capture('original-'+code);
    }
    note(engine,'protótipo',pages.map(p=>p[0]).join(' '));
    if (quick!=='1' && engine==='chromium') {
      await page.goto(base+'/reference#rumo');
      await page.waitForSelector('#lt');
      const team=await page.locator('#lt option').count();
      report.team=[];
      report.administration=[];
      for(let i=0;i<team;i++) {
        await page.selectOption('#lt',{index:i});
        await page.evaluate(()=>document.querySelector('#lf').requestSubmit());
        const entry=await page.evaluate(()=>({
          companies:document.querySelectorAll('main [data-co]').length,
          commercial:[...document.querySelectorAll('main button')].some(b=>b.textContent.startsWith('Administração comercial'))
        }));
        if (entry.commercial && !report.administration.length) {
          await capture('original-carteira');
          await page.getByRole('button',{name:/^Administração comercial/}).click();
          const sections=await page.locator('main [data-v7tab], main > button').allTextContents();
          for (const [index,label] of sections.entries()) {
            await page.getByRole('button',{name:label,exact:true}).first().click();
            report.administration.push({label,heading:await page.locator('main h1, main h2, main h3').first().textContent({timeout:5000}).catch(()=>null)});
            await capture('original-admin-'+(index+1));
            await page.locator('.nav [data-p=home]').evaluate(b=>b.click());
            await page.getByRole('button',{name:/^Administração comercial/}).click();
          }
          await page.locator('.nav [data-p=home]').evaluate(b=>b.click());
        }
        if (entry.companies) {
          await page.locator('main [data-co]').first().evaluate(b=>b.click());
          entry.modules=await page.locator('.nav button[data-p]').evaluateAll(bs=>bs.map(b=>b.dataset.p));
          for (const key of entry.modules.filter(k=>k!=='home' && !pages.some(([code])=>code===k))) {
            await page.locator('.nav [data-p="'+key+'"]').evaluate(b=>b.click());
            await capture('original-equipe-'+key);
          }
        }
        report.team.push(entry);
        await page.locator('#logout').evaluate(b=>b.click());
      }
      note(engine,'equipe',team,'áreas administrativas',report.administration.length);
    }
    view='entrada';
    await page.unrouteAll({behavior:'wait'});
    await page.goto(base);
    const login=page.locator('.login select');
    await login.waitFor();
    await page.waitForSelector('.login select:enabled');
    if(!isDeepStrictEqual(refLogin,await loginSize()))log(['entrada',refLogin,await loginSize()]);
    await inspect('entrada', widths, true);
    const profiles=await login.locator('option').evaluateAll(options=>options.map(o=>o.value));
    if (profiles.length!==15) log(['perfis',profiles.length]);
    await login.selectOption('rumo-demo-signer-alfa');
    await inspect('entrada-assinatura',[320]);
    await page.keyboard.press('Tab');
    await login.focus();
    if (!await login.evaluate(el=>el===document.activeElement && getComputedStyle(el).outlineStyle!=='none'))
      log(['entrada-assinatura','foco do seletor']);
    await login.selectOption('rumo-demo-alfa');
    await page.getByRole('button',{name:'Entrar na demonstração'}).click();
    await page.waitForSelector('.workspace [data-area="v8dashboard"] select');
    await page.waitForSelector('main [data-area="instrumento"] summary');
    await page.waitForSelector('main [data-area="metodo"] summary');
    report.design=await design();
    if(!isDeepStrictEqual(reference,report.design))log(['identidade',reference,report.design]);
    for(const profile of ['rumo-demo-alfa',...profiles.filter(k=>k!=='rumo-demo-alfa')]) {
      const id=profile.slice(10);
      if(quick==='1' && !['alfa','review-alfa','admin','parceira'].includes(id)) continue;
      view=id;
      const selector=page.locator('.v8-context select');
      if(await selector.inputValue()!==profile) await selector.selectOption(profile);
      await page.waitForFunction(()=>document.querySelector('.nav button') &&
        [...document.querySelectorAll('main button')].some(b=>b.textContent==='Atualizar acesso' && !b.disabled)
        && !document.querySelector('main').innerText.includes('Consultando módulos'));
      if(['alfa','review-alfa'].includes(id))
        await page.waitForSelector('article [data-area="v7journey"] [data-journey-toggle]',{state:'attached'});
      await page.waitForTimeout(280);
      const areas=await page.locator('.nav button').allTextContents();
      report.profiles[id]=areas;
      note(engine,id,areas.length);
      await inspect(id,widths,['alfa','admin','parceira','review-alfa'].includes(id));
      if (areas.length) {
        await size(390);
        const toggle=page.locator('.v8-nav-toggle');
        await toggle.click();
        const menu=page.locator('.nav');
        await menu.waitFor({state:'visible'});
        if(id==='alfa')await capture('menu');
        await page.keyboard.press('Escape');
        if(await menu.isVisible())log([id,'menu não fechou']);
        await toggle.click();
        await menu.locator('button:visible').first().click();
        if(await menu.isVisible())log([id,'menu continua aberto']);
        const back = page.getByRole('button',{name:'Voltar à visão geral',exact:true});
        if(await back.isVisible()) await back.click();
        await size(1280);
      }
      if (id==='alfa' || id==='review-alfa' || id==='admin' || id==='gestor-parceira' || id==='method') {
        const panels=page.locator('.workspace > details, .workspace > div[data-area] > details, article > div[data-area] > details, .workspace details[data-area=instrumento], .workspace details[data-area=metodo]');
        const count=await panels.count();
        for(let i=0;i<count;i++) {
          const panel=panels.nth(i);
          const title=await panel.locator(':scope > summary').first().textContent();
          await panel.evaluate(e=>{e.open=true;});
          await page.waitForTimeout(130);
          if (id==='alfa' && title==='Instrumento') {
            await panel.getByText('40',{exact:true}).waitFor();
            if(await panel.locator('.reference-grid article').count()!==7)log(['escalas do instrumento']);
          }
          await inspect(id+'-'+title,quick==='1'?[320]:[1280,390,320]);
          await panel.evaluate(e=>{e.open=false;});
        }
      }
      if (id==='alfa') {
        if (quick!=='1') {
          for (const [index,label] of areas.entries()) {
            // Opening a cycle adds navigation entries for its contents.
            const link=page.locator('.nav button:not(.subitem)').and(page.getByText(label,{exact:true})).first();
            await link.evaluate(button=>{button.closest('details').open=true;});
            const chooseCycle=await link.getAttribute('aria-expanded')!==null;
            await link.click();
            if (chooseCycle) await link.locator('..').locator('button.subitem').first().click();
            await page.waitForFunction(text=>document.querySelector('.nav button[aria-current="location"]')?.textContent===text,
              label,{timeout:8000}).catch(()=>log(['atalho',label]));
            if (label==='Plano de ação') {
              await page.waitForSelector('article [data-area="plano"] > details[open] .metrics');
              const group=page.locator('article [data-area="plano"]:has(> details[open])').first();
              if(await group.locator('.metrics:visible').count()!==1)log(['plano','contagens duplicadas']);
            }
            if (label==='Jornada de gestão') await page.waitForSelector('article [data-area="v7journey"] .j-nav');
            if(engine==='chromium') {
              await capture('destino-'+(index+1));
              (report.destinations ??= []).push({label, file:'chromium-destino-'+(index+1)+'.png'});
            }
            await inspect('menu-'+label,[1280,390]);
            const back=page.getByRole('button',{name:'Voltar à visão geral',exact:true});
            if(await back.isVisible())await back.click();
          }
        }
        const journey=page.locator('article [data-area="v7journey"] button').first();
        await journey.click();
        const steps=page.locator('.j-nav button');
        await steps.nth(1).waitFor();
        await steps.nth(1).click();
        if(await steps.nth(1).getAttribute('aria-current')!=='step')log(['etapa da Jornada']);
        await inspect('jornada',widths,true);
        const results=page.locator('main [data-area="resultados"] > details').first();
        await results.evaluate(el=>{el.open=true;});
        const cycle=results.locator('select').first();
        const target = await cycle.locator('option').filter({hasText:'Ciclo de avaliação anual'}).first().getAttribute('value');
        await cycle.selectOption(target);
        await results.getByRole('button',{name:'Resultados do questionário',exact:true}).click();
        const listening=results.locator('details[data-area=escuta]');
        await listening.locator(':scope > summary').click();
        await listening.evaluate(node=>node.scrollIntoView({block:'start'}));
        await capture('escuta');
        await inspect('escuta',widths);
        await results.getByRole('button',{name:'Matriz de risco',exact:true}).click();
        await results.locator('caption').filter({hasText:'Matriz'}).first().waitFor();
        await inspect('matriz',widths);
      }
      await page.evaluate(()=>window.scrollTo(0,0));
    }
    await page.locator('.side-foot button').click();
    await login.waitFor();
    if(await page.locator('.workspace').count())log(['saída','conteúdo anterior visível']);
    await page.goto(base+'/coleta/');
    await inspect('sem-convite');
    await page.goto(base+'/coleta/#'+token);
    await page.waitForSelector('main form button');
    await inspect('coleta',widths,true);
    await page.locator('main form button').click();
    await page.waitForSelector('fieldset input[type=radio]');
    for (let start=1;start<=40;start+=5) {
      await page.getByRole('heading',{name:'Perguntas '+start+' a '+(start+4)+' de 40',exact:true}).waitFor();
      const items=page.locator('fieldset fieldset:has(input[type=radio])');
      if(await items.count()!==5) throw Error('Quantidade de perguntas inesperada.');
      await inspect(start===1?'perguntas':'perguntas-'+start,widths,start===1);
      await items.evaluateAll(groups=>groups.forEach(group=>group.querySelectorAll('input[type=radio]')[1].click()));
      await page.getByRole('button',{name:'Continuar',exact:true}).click();
    }
    await page.waitForSelector('form textarea');
    await inspect('perguntas-abertas',widths);
    await page.goto(base+'/documentos/');
    await inspect('documentos',widths,true);
    note(engine,'finalizado',report.views.length,'verificações',report.errors.length,'problemas');
  } catch (error) {
    note(engine,'Interrupção',view,await page.locator('body').innerText({timeout:5000}).then(t=>t.slice(0,250)).catch(()=>'-'));
    await capture('interrupcao').catch(()=>{});
    throw error;
  } finally {
    fs.writeFileSync(out+engine+'.json',JSON.stringify(report,null,2));
    await browser.close();
  }
}

(async()=>{
  for(const name of names) {
    try {await check(name);}
    catch(error){console.error(name,error);failures.push(error);}
  }
  if(failures.length) process.exitCode=1;
})();
