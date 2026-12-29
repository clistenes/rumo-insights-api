const {transformSync}=require('next/dist/build/swc')
const fs=require('node:fs')
const sources={}
for (const name of ['journey-activity-form','journey-stages','plan-opinions','plan-project','preventive-measures','individual-request','journey-panel','individual-workspace','individual-access','individual-assessments','individual-plans','journey-shortcut','program-details','comparison-reports','comparison-panel','cycle-evidence']){
  const code=fs.readFileSync('/app/src/app/'+name+(name.endsWith('.mjs')?'':'.js'),'utf8')
  sources['./'+name]=transformSync(code,{jsc:{parser:{syntax:'ecmascript',jsx:true},transform:{react:{runtime:'automatic'}},target:'es2022'},module:{type:'commonjs'}}).code
}
for(const key of ['react','react/jsx-runtime','react-dom','react-dom/client','scheduler']){
  const [pkg,sub]=key.split('/')
  const id=pkg+(sub?'-'+sub:'')
  sources[key]=fs.readFileSync('/app/node_modules/'+pkg+'/cjs/'+id+'.production.js','utf8')
}
async function test(){
  const dest=document.getElementById('results')
  try{
    const React=require('react'),{createRoot}=require('react-dom/client')
    const {default:ActivityForm}=require('./journey-activity-form')
    const JourneyStages=require('./journey-stages').default
    const PlanProject=require('./plan-project').default
    const PlanOpinions=require('./plan-opinions').default
    const h=React.createElement
    const sleep=(t=10)=>new Promise(done=>setTimeout(done,t))
    const text=(s,q='button')=>[...document.querySelectorAll(q)].find(el=>el.textContent.trim()===s)
    const find=(q)=>document.querySelector(q)
    const until=async (probe,desc)=>{for(let i=0;i<40;i++){if(probe())return;await sleep()}throw Error('Tempo excedido em '+desc+' '+document.getElementById('root').innerText)}
    const edit=async (node,v)=>{Object.getOwnPropertyDescriptor(node.constructor.prototype,'value').set.call(node,v);node.dispatchEvent(new Event(node.tagName==='SELECT'?'change':'input',{bubbles:true}));await sleep()}
    const data={react:React.version,chromium:navigator.userAgent,cases:[]}
    const check=(ok,name)=>{if(!ok)throw Error('Falhou '+name);data.cases.push(name)}
    const jobs=[]
    let fail=false
    function Journey(){
      const [id,setID]=React.useState('1'),selector=React.useRef(null)
      const tasks=[{id:'1',name:'A',stage:'Planejar'},{id:'2',name:'B',stage:'Avaliar'}]
      return h(JourneyStages,{tasks,current:id,change:setID,selector},
        h('h2',{key:'header'},id),h(ActivityForm,{key:id,task:tasks.find(t=>t.id===id),current:{status:'pending'},
        privateDraft:async cmd=>{if(cmd)jobs.push(cmd.action);return {revision:0}},
        save:async fields=>{if(fail)throw Error('Falha simulada');jobs.push(fields.note)},reload:()=>{}}))
    }
    const root=createRoot(document.getElementById('root'))
    root.render(h(Journey))
    const toNext=async ()=>{document.querySelectorAll('nav button')[1].click();await until(()=>find('dialog[open]'),'aviso')}
    const enter=async ()=>{await until(()=>text('Editar andamento ou retomar rascunho'),'editar');text('Editar andamento ou retomar rascunho').click();await until(()=>find('textarea'),'texto');await edit(find('textarea'),'Registro de A')}
    await enter();await toNext()
    text('Continuar editando','dialog button').click();await sleep()
    check(find('textarea').value==='Registro de A' && find('h2').textContent==='1' && !jobs.length,'continuar preserva o texto')
    fail=true;await toNext();text('Salvar e sair','dialog button').click();await sleep()
    check(find('textarea').value==='Registro de A' && find('h2').textContent==='1' && !jobs.length,'erro de gravação mantém atividade')
    fail=false;await toNext();text('Salvar e sair','dialog button').click();await sleep()
    check(find('h2').textContent==='2' && jobs[0]==='Registro de A','salvar antes de sair')
    document.querySelectorAll('nav button')[0].click();await sleep();await enter();await toNext()
    text('Descartar alterações','dialog button').click();await sleep()
    check(find('h2').textContent==='2' && jobs[1]==='discard','descarte confirmado')
    const rec={revision:1,measure:'m',id:'e',scope:'Setor A',status:'planned',due:'2027-03-01',planned:'',accounts:[],names:[],history:[]}
    const access=async (route,opt)=>{if(opt?.body){jobs.push(opt.body);return}return {mode:'restricted',admin:true,revision:0,rows:[rec],mandatory:[],candidates:[],members:[],sectors:[],measures:[{id:'m',title:'Teste'}]}}
    root.render(h(PlanProject,{access,editable:true}))
    await until(()=>text('Atualizar execução','summary'),'execuções')
    text('Atualizar execução','summary').parentElement.parentElement.parentElement.open=true
    text('Atualizar execução','summary').click();await sleep()
    const form=text('Atualizar execução','summary').parentElement.querySelector('form')
    await edit(form.querySelector('select'),'suspended')
    await edit(form.elements.due,'2027-05-01')
    check(form.elements.reason.required && !form.elements.started.required && !form.checkValidity(),'reprogramação exige motivo e permite suspensão sem início')
    await edit(form.elements.reason,'Revisão de cronograma')
    form.requestSubmit();await sleep()
    check(jobs.at(-1).status==='suspended' && jobs.at(-1).reason==='Revisão de cronograma','envio de situação e motivo')
    const src={revision:1,stage:'recommend',title:'Escala',hazards:[],rationale:'Proposta',at:'2026-12-01'}
    window.fetch=async(url,o)=>{if(o.body){jobs.push(JSON.parse(o.body));return new Response(null,{status:204})}return new Response(JSON.stringify([{id:'1',kind:'partner',history:[src]}]),{status:200})}
    root.render(h(PlanOpinions,{base:'https://mock.invalid/',path:'/opinions',editable:true,preliminary:[{id:'h1',location:'Registro'}]}))
    await until(()=>text('Revisar recomendação','summary'),'parecer')
    find('#root details').open=true;text('Revisar recomendação','summary').click();await sleep()
    const op=find('form')
    await edit(op.elements.title,'Escala nova')
    await edit(op.elements.rationale,'Após revisão')
    op.elements.hazards.click();await sleep();op.requestSubmit();await sleep()
    check(jobs.at(-1).stage==='submit'&&jobs.at(-1).hazards[0]==='h1','revisão da recomendação e vínculo do perigo')
    const CycleEvidence=require('./cycle-evidence').default
    const Reports=require('./comparison-reports').default
    window.fetch=async(url,o)=>{
      const path=new URL(url).pathname
      const reply=path.endsWith('/journey/evidence')?[{id:'A',name:'ata.txt',activities:['1'],author:'Equipe',uploadedAt:'2026-01-02'}]:
        path.endsWith('/journey')?{activities:[{id:'1',name:'Mobilizar'}]}:
        {rows:[{title:'Turno',scope:'Setor A',revision:2,measure:'m',id:'e',proof:'foto.png',author:'Maria'}]}
      return new Response(JSON.stringify(reply),{status:200})
    }
    root.render(h(CycleEvidence,{base:'https://mock.invalid/',path:'/dashboard/B',plan:true,journey:true,openSource:(o,item)=>jobs.push(o+item.id)}))
    await until(()=>text('Evidências e atas do ciclo','summary'),'documentos')
    text('Evidências e atas do ciclo','summary').click()
    await until(()=>find('#root').innerText.includes('ata.txt')&&find('#root').innerText.includes('foto.png'),'arquivos do ciclo')
    await edit(find('input[type=search]'),'maria')
    check(find('#root').innerText.includes('foto.png')&&!find('#root').innerText.includes('ata.txt'),'filtrar por autor')
    text('Limpar filtros').click();await sleep()
    await edit(find('input[type=search]'),'mobilizár')
    text('Abrir atividade · Mobilizar').click();await sleep()
    check(jobs.at(-1)==='journey1','filtro por atividade e abertura da origem')
    let history=[]
    const request=async (base,profile,path,o)=>{
      if(o.body){
        jobs.push(o.body)
        history=[{id:o.body.id,version:1,revision:o.body.revision,author:'Revisor',at:'2026-12-01',edit:o.body.edit}]
        return
      }
      return history
    }
    const view={basis:'dados',canPublish:true,history:[{revision:4,rationale:'Compatível'}],
      metrics:[{scope:'',group:'Indicadores',name:'Medida',scopeName:'Empresa',from:10,to:20,change:10}]}
    root.render(h(Reports,{base:'https://mock.invalid/',path:'/A/B',request,view}))
    await until(()=>text('Relatórios comparativos','summary'),'relatórios')
    text('Relatórios comparativos','summary').click()
    await until(()=>find('form textarea'),'análise')
    await edit(find('form select'),'detailed')
    await edit(find('form textarea'),'Análise sintética')
    find('form').requestSubmit()
    await until(()=>text('Baixar PPTX'),'emissão')
    check(jobs.at(-1).edit.model==='detailed'&&jobs.at(-1).edit.selection[0]===0&&jobs.at(-1).revision===4&&jobs.at(-1).basis==='dados'&&!!text('Baixar DOCX')&&!!text('Baixar PDF'),'comparativo controlado e três formatos')
    const Shortcut=require('./journey-shortcut').default
    const Program=require('./program-details').default
    root.render(h('section',{'data-area':'v8dashboard'},
      h(Shortcut,{task:{name:'Execução',area:'plano'}}),
      h('details',{'data-area':'plano'},h('summary',null,'Plano'))))
    await until(()=>text('Abrir Plano de ação'),'atalho')
    text('Abrir Plano de ação').click()
    await until(()=>text('Voltar à atividade da Jornada · Execução'),'voltar')
    text('Voltar à atividade da Jornada · Execução').click()
    await sleep()
    check(find('details').open && document.activeElement===text('Abrir Plano de ação'),'atalho da Jornada volta com foco na atividade')
    const doc={organization:'Exemplo',cycle:'A',activities:[
      {name:'Em execução',status:'underway',stage:'Preparar',responsible:'Maria',due:'29/12/2026'},
      {name:'Realizada',status:'completed',stage:'Preparar',responsible:'Joana',finished:'26/12/2026'}]}
    root.render(h(Program,{doc}))
    await until(()=>find('table'),'resumo')
    check(document.querySelectorAll('table').length===2 &&
      [...document.querySelectorAll('thead')].every(el=>el.textContent==='AtividadeResponsávelPrazo') &&
      find('tbody').textContent.includes('Maria') && find('#root').textContent.includes('26/12/2026'),
      'tabelas de próximos passos e atividades resolvidas')
    dest.textContent=JSON.stringify(data)
  }catch(err){dest.textContent=JSON.stringify({failure:String(err),trace:err.stack})}
}
const code=Object.entries(sources).map(([k,v])=>JSON.stringify(k)+':function(module,exports,require){'+v+'\n}').join(',\n')
const script='const process={env:{NODE_ENV:"production"}},modules={'+code+'},cache={};function require(id){if(!modules[id])throw Error(id);if(!cache[id]){const m=cache[id]={exports:{}};modules[id](m,m.exports,require)}return cache[id].exports};('+test.toString()+')()'
console.log('<!doctype html><meta charset="utf-8"><div id="root"></div><pre id="results">{}</pre><script>'+script.replaceAll('</script','<\\/script')+'</script>')
