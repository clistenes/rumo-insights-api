const {transformSync}=require('next/dist/build/swc')
const fs=require('node:fs')
const sources={}
for (const name of ['individual-assessments','report-panel','feedback-panel','cycle-picker','cycle-options.mjs','individual-request']){
  const code=fs.readFileSync('/app/src/app/'+name+(name.endsWith('.mjs')?'':'.js'),'utf8')
  sources['./'+name]=transformSync(code,{jsc:{parser:{syntax:'ecmascript',jsx:true},transform:{react:{runtime:'automatic'}},target:'es2022'},module:{type:'commonjs'}}).code
}
for(const key of ['react','react/jsx-runtime','react-dom','react-dom/client','scheduler']){
  const [pkg,sub]=key.split('/')
  const id=pkg+(sub?'-'+sub:'')
  sources[key]=fs.readFileSync('/app/node_modules/'+pkg+'/cjs/'+id+'.production.js','utf8')
}
// Only the unrelated neighboring panels and fallback demonstration client are stubbed.
sources['./assessment-panel']='exports.Assessment=()=>null'
sources['./journey-editions']='exports.EditionReviews=()=>null'
sources['./plan-opinions']='module.exports=()=>null'
sources['./reevaluation-panel']='module.exports=()=>null'
sources['./demo-request']='exports.request=()=>{throw Error("demo")}'
async function test(){
  const dest=document.getElementById('results')
  try{
    const React=require('react'),{createRoot}=require('react-dom/client')
    const {AssessmentCycles}=require('./individual-assessments')
    let mode=1,calls=[]
    window.fetch=async (url,o={})=>{
      const path=new URL(url).pathname
      const cycle=path.includes('/cycles/A/')?'A':'B'
      const rev=mode===0?0:(cycle==='A'?1:mode)
      const body=o.body?JSON.parse(o.body):null
      calls.push({path,body})
      let result
      if(path.endsWith('/assessments')) result=['A','B'].map(id=>({id,name:'Ciclo '+id,status:'closed',mode:'official',reports:true,canWrite:true}))
      else if(path.endsWith('/reports')){
        result={reports:rev?[{kind:'executive_report',version:1,revision:rev,state:'draft',narrative:{analysis:'Original '+cycle},preview:{organization:'Empresa',cycle,sections:[]},author:'Revisor '+cycle,at:'2026-01-01'}]:[]}
      }else if(path.endsWith('/feedback/originals'))result={documents:[]}
      else if(path.endsWith('/feedback')&&!body)result=[{id:'item-'+cycle,title:'Medida '+cycle}]
      else if(path.endsWith('/feedback')&&body)result={digest:'digest-'+cycle,preview:{organization:'Empresa',cycle,sections:[{title:'Próximos passos',lines:['PREVIA-'+cycle+' '+body.edit.opening]}]}}
      else if(path.endsWith('/reports/executive_report'))return new Response(null,{status:204})
      else throw Error('Rota inesperada '+path)
      return new Response(JSON.stringify(result),{status:200,headers:{'Content-type':'application/json'}})
    }
    const sleep=()=>new Promise(done=>setTimeout(done,10))
    const txt=(s,tag='summary')=>[...document.querySelectorAll(tag)].find(e=>e.textContent.trim()===s)
    const field=name=>document.querySelector('textarea[name="'+name+'"]')
    const opening=()=>[...document.querySelectorAll('label')].find(l=>l.textContent.startsWith('Apresentação'))?.querySelector('textarea')
    const until=async (probe,desc)=>{for(let i=0;i<40;i++){if(probe())return;await sleep()}throw Error('Tempo excedido em '+desc+' '+document.getElementById('root').innerText)}
    const edit=(node,v)=>{Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,'value').set.call(node,v);node.dispatchEvent(new Event('input',{bubbles:true}))}
    const data={react:React.version,chromium:navigator.userAgent,cases:[]}
    let allowSwitch=false
    window.confirm=()=>allowSwitch
    for(mode of [1,0,2]){
      calls=[]
      const root=createRoot(document.getElementById('root'))
      root.render(React.createElement(AssessmentCycles,{base:'https://mock.invalid/',org:'empresa',reviewer:true,client:true}))
      await until(()=>txt('Redação e revisão de relatórios'),'lista')
      txt('Redação e revisão de relatórios').click()
      txt('Devolutiva aos trabalhadores').click()
      await until(()=>txt('Editar redação')&&txt('Medida A','label'),'editores de A')
      txt('Editar redação').click()
      edit(field('analysis'),'RELATORIO-EXCLUSIVO-A')
      edit(opening(),'DEVOLUTIVA-EXCLUSIVA-A')
      await sleep()
      txt('Conferir prévia','button').click()
      await until(()=>document.body.textContent.includes('PREVIA-A DEVOLUTIVA-EXCLUSIVA-A'),'prévia de A')
      const select=document.querySelector('.cycle-picker select')
      allowSwitch=false
      select.value='B';select.dispatchEvent(new Event('change',{bubbles:true}))
      await sleep()
      if(select.value!=='A'||field('analysis')?.value!=='RELATORIO-EXCLUSIVO-A')throw Error('Cancelamento perdeu a edição')
      allowSwitch=true
      select.value='B';select.dispatchEvent(new Event('change',{bubbles:true}))
      await until(()=>txt('Medida B','label')&&calls.some(c=>c.path.endsWith('/cycles/B/reports')),'respostas de B')
      await sleep();await sleep()
      const output={revisoes:mode===0?'0/0':('1/'+mode),ciclo:select.value,medidaB:!!txt('Medida B','label'),autorB:document.querySelector('#root').textContent.includes('Revisor B'),relatorioAtual:field('analysis')?.value,devolutivaAtual:opening()?.value,previaAnterior:document.querySelector('#root').textContent.includes('PREVIA-A DEVOLUTIVA-EXCLUSIVA-A')}
      await sleep()
      if(!txt('Editar redação').parentElement.open)txt('Editar redação').click()
      txt('Salvar rascunho','button').click()
      txt('Conferir prévia','button').click()
      await until(()=>calls.filter(c=>c.path.includes('/cycles/B/')&&c.body).length>=2,'envio de B')
      output.requisicoesInterceptadas=calls.filter(c=>c.path.includes('/cycles/B/')&&c.body).map(({path,body})=>({path,rev:body.revision,acao:body.operation||'prévia',texto:body.narrative?.analysis||body.edit?.opening}))
      data.cases.push(output)
      root.unmount();await sleep()
    }
    dest.textContent=JSON.stringify(data)
  }catch(err){dest.textContent=JSON.stringify({failure:String(err),trace:err.stack})}
}
const code=Object.entries(sources).map(([k,v])=>JSON.stringify(k)+':function(module,exports,require){'+v+'\n}').join(',\n')
const script='const process={env:{NODE_ENV:"production"}},modules={'+code+'},cache={};function require(id){if(!modules[id])throw Error(id);if(!cache[id]){const m=cache[id]={exports:{}};modules[id](m,m.exports,require)}return cache[id].exports};('+test.toString()+')()'
console.log('<!doctype html><meta charset="utf-8"><div id="root"></div><pre id="results">{}</pre><script>'+script.replaceAll('</script','<\\/script')+'</script>')
