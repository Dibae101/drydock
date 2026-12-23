'use strict';
{
 const stages=[
  {title:'Connect target',hint:'Cloud or local',group:'Target',
   summary:'Pick This computer, AWS, or Azure, then check that Drydock can reach that specific target.',
   support:'Local checks and configured SSH targets can be checked. An unconfigured cloud target is not connected.',
   evidence:'The selected target and a successful, recent connection and capacity check.',
   tags:['Cloud targets','Edge & networking'],targets:true},
  {title:'Source & stack',hint:'Repository and runtime',group:'Source',
   summary:'Identify the public repository, its build files, target runtime, and any existing automation.',
   support:'Public GitHub metadata and recognized project files suggest a stack. Runtime checks are read-only; project code is not run during inspection.',
   evidence:'Repository, revision to deploy, and detected runtime or build configuration.',
   tags:['Source control','Runtime','Build tools']},
  {title:'IaC & configuration',hint:'Prepare the environment',group:'Infrastructure',
   summary:'Use infrastructure-as-code for cloud resources and configuration tools for the host.',
   support:'Detect or review supported tools. Supported Ubuntu packages can offer a pinned, gated recipe; guided tools do not have an automatic runner.',
   evidence:'A reviewed infrastructure plan, selected host, and successful dry run before any apply.',
   tags:['Infrastructure','Configuration']},
  {title:'CI & build',hint:'Produce a tested artifact',group:'Continuous integration',
   summary:'Build, test, and validate the specific revision in CI before preparing a release.',
   support:'The catalog can detect tools or guide setup. Connecting a tool does not run a repository pipeline or verify its output.',
   evidence:'A successful build and test run for the intended revision, plus its artifact ID or digest.',
   tags:['CI','CI/CD','Build tools','Security & quality','Registries & artifacts']},
  {title:'CD & delivery',hint:'Release to the chosen target',group:'Continuous delivery',
   summary:'Choose how to release the artifact, through containers, orchestration, or a deployment tool.',
   support:'Use the catalog to plan. Tool installation and target checks are distinct from applying a deployment; deployment changes require their own review.',
   evidence:'The intended artifact was released to the specified environment, with an auditable result and a rollback path.',
   tags:['Delivery','Containers','Registries & artifacts','Edge & networking']},
  {title:'Verify URL',hint:'Check the deployed service',group:'Validation',
   summary:'Confirm that a real service responds at the intended URL and, where applicable, delivers the expected revision.',
   support:'A connected target or successful install is not verification. Only a real endpoint check can provide URL evidence; this map never marks a URL verified.',
   evidence:'The exact URL, probe time, response status, and expected health result.',
   tags:['Edge & networking'],monitor:true},
  {title:'Monitoring & operations',hint:'Observe during and after release',group:'Operations',
   summary:'Review service health, metrics, logs, and traces. Start observation during validation and keep it available after release.',
   support:'Monitoring entries describe detection or setup guidance. A catalog entry does not create dashboards, agents, or alerts.',
   evidence:'Live signals for the deployed service, with the environment and observation time identified.',
   tags:['Monitoring','Operations'],monitor:true}
 ];
 const dialog=document.getElementById('about-workflow');
 const trigger=document.getElementById('about-toggle');
 const close=document.getElementById('about-close');
 const list=document.getElementById('about-stage-list');
 const info=document.getElementById('about-tools');
 const controls=[];
 const niceMode={
  apt:'Ubuntu package · approval required',
  docker:'Docker workflow · approval required',
  guided:'Detection and guidance · no installer'
 };
 let selected=0,visible=-1, catalog=null,loading=false,failed=false;
 function node(tag,text,parent,cls){
  const element=document.createElement(tag);
  if(text)element.textContent=text;
  if(cls)element.className=cls;
  parent.append(element);return element;
 }
 function drawTools(stage){
  info.replaceChildren();
  if(stage.targets){
   node('h4','Target choices',info);
   const targets=node('ul','',info,'about-tool-hierarchy');
   for(const [name,meaning] of [
    ['This computer','Run checks on the computer hosting Drydock.'],
    ['AWS','Use a configured SSH connection to an AWS host.'],
    ['Azure','Use a configured SSH connection to an Azure host.']
   ]){
    const row=node('li','',targets);node('strong',name,row);node('p',meaning,row,'muted');
   }
  }
  if(!stage.tags.length)return;
  node('h4','Tool choices',info);
  if(!catalog){node('p',failed?'Tool catalog is currently unavailable. Open the tool library to retry.':'Loading the tool catalog…',info,'muted');return;}
  const applicable=catalog.filter(tool=>stage.tags.includes(tool?.Category)&&typeof tool?.Label==='string');
  if(!applicable.length){node('p','No tools are listed for this stage.',info,'muted');return;}
  const hierarchy=node('ul','',info,'about-tool-hierarchy');
  for(const category of stage.tags){
   const entries=applicable.filter(tool=>tool.Category===category);
   if(!entries.length)continue;
   const categoryRow=node('li','',hierarchy);
   node('strong',category,categoryRow,'about-tool-category');
   const tools=node('ul','',categoryRow);
   for(const tool of entries){
    const row=node('li','',tools);
    node('strong',tool.Label,row);
    node('small',niceMode[tool.Mode]||'Guidance only',row,'about-tool-mode');
    if(typeof tool.Summary==='string'&&tool.Summary)node('p',tool.Summary,row,'muted');
    if(typeof tool.ID==='string'&&/^[a-zA-Z0-9][a-zA-Z0-9+-]{0,63}$/.test(tool.ID)){
     const review=node('button','Review in Tool Library',row,'about-tool-review');
     review.type='button';review.setAttribute('aria-label','Review '+tool.Label+' in Tool Library');
     review.addEventListener('click',()=>{
      dialog.close();
      document.dispatchEvent(new CustomEvent('drydock:integration',{detail:tool.ID}));
     });
    }
   }
  }
 }
 function show(index,commit=false){
  if(commit)selected=index;
  const same=visible===index;
  visible=index;
  const stage=stages[index];
  controls.forEach((button,i)=>{
   button.setAttribute('aria-pressed',String(i===selected));
   button.classList.toggle('is-preview',i===index);
  });
  if(same)return;
  document.getElementById('about-stage-detail').scrollTop=0;
  document.getElementById('about-stage-type').textContent=stage.group;
  document.getElementById('about-stage-title').textContent=stage.title;
  document.getElementById('about-stage-summary').textContent=stage.summary;
  document.getElementById('about-stage-support').textContent=stage.support;
  document.getElementById('about-stage-evidence').textContent=stage.evidence;
  document.getElementById('about-monitoring').hidden=!stage.monitor;
  drawTools(stage);
 }
 stages.forEach((stage,index)=>{
  const li=node('li','',list);
  const button=node('button','',li,'about-stage');
  button.type='button';button.setAttribute('aria-controls','about-stage-detail');
  const number=node('span',String(index+1).padStart(2,'0'),button,'about-stage-index');number.setAttribute('aria-hidden','true');
  const label=node('span','',button,'about-stage-label');
  node('strong',stage.title,label);node('small',stage.hint,label);
  button.addEventListener('pointerenter',event=>{if(event.pointerType!=='touch')show(index);});
  button.addEventListener('pointerleave',event=>{if(event.pointerType!=='touch')show(selected);});
  button.addEventListener('focus',()=>show(index,true));
  button.addEventListener('click',()=>show(index,true));
  button.addEventListener('keydown',event=>{
   const next=event.key==='ArrowDown'?index+1:event.key==='ArrowUp'?index-1:event.key==='Home'?0:event.key==='End'?controls.length-1:-1;
   if(next<0||next>=controls.length)return;
   event.preventDefault();controls[next].focus();
  });
  controls.push(button);
 });
 async function loadCatalog(){
  if(catalog||loading)return;
  loading=true;failed=false;drawTools(stages[visible]);
  try{
   const response=await fetch('/api/integrations/catalog',{headers:{'X-Drydock-Conversation':'1'},cache:'no-store'});
   if(!response.ok)throw Error();
   const data=await response.json();
   if(!Array.isArray(data))throw Error();
   catalog=data;
  }catch(_){failed=true;}
  finally{loading=false;drawTools(stages[visible]);}
 }
 trigger.addEventListener('click',()=>{
  if(dialog.open)return;
  show(selected);dialog.showModal();controls[selected].focus();loadCatalog();
 });
 close.addEventListener('click',()=>dialog.close());
 dialog.addEventListener('close',()=>{
  if(document.activeElement===document.body||dialog.contains(document.activeElement))trigger.focus();
 });
 document.getElementById('about-open-tools').addEventListener('click',()=>{
  dialog.close();document.dispatchEvent(new Event('drydock:open-tool-library'));
 });
 show(0,true);
}
