'use strict';
(() => {
 const $=id=>document.getElementById(id);
 const key='drydock.activeFlow',mode='drydock.workspaceMode';
 const row=(parent,cls='')=>add('div','',parent,'fw-row '+cls);
 function button(parent,label,fn,cls=''){
  const b=add('button',label,parent,'fw-btn '+cls);
  b.type='button';
  b.addEventListener('click',async()=>{
   if(b.disabled)return;
   b.disabled=true;
   try{await fn(b);}catch(err){notice(err.message||'The operation did not finish.')}finally{b.disabled=false;}
  });
  return b;
 }
 const switchMode=next=>{localStorage.setItem(mode,next);location.reload();};
 if(localStorage.getItem(mode)==='classic'){
  $('panel-project').prepend(button($('panel-project'),'Open workflow workspace',()=>switchMode('workflow'),'primary'));
  return;
 }
 document.body.classList.add('fw-mode');
 const panel=id=>document.dispatchEvent(new CustomEvent('drydock:panel',{detail:id}));
 const uid=()=>crypto.randomUUID().replaceAll('-','').slice(0,24);
 const api=(Action,fields={},signal)=>localPost('/api/workflow',{Action,...fields},signal);
 const main=add('div','',thread,'fw-chat');
 const rail=add('div','',$('panel-map'),'fw-rail');
 const files=add('div','',$('panel-files'),'fw-files');
 const projects=add('div','',$('panel-project'),'fw-projects');
 const picker=document.querySelector('[data-panel-toggle="map"]');
 picker.title='Workflow';
 picker.setAttribute('aria-label','Workflow');
 picker.querySelector('span').textContent='Workflow';
 $('panel-map').setAttribute('aria-label','Workflow');
 const composer=row(targetForm.querySelector('.composer-actions'),'fw-compose');
 composer.parentNode.prepend(composer);
 const message=add('div','',$('chat-pane'),'fw-notice');
 message.hidden=true;message.setAttribute('role','status');
 const menu=row($('workspace-tabs'),'fw-menu');
 const projectMenu=button(menu,'Projects',()=>panel('project'));
 button(menu,'Workflow',()=>panel('map'));
 const modal=add('dialog','',$('project-workspace'),'fw-modal');
 modal.setAttribute('aria-labelledby','fw-modal-title');
 let state=null,creating=null,controller=null,selected='',items=[],pending='',targetIntent=false;

 const text=(parent,v,cls='')=>add('p',v,parent,'fw-copy '+cls);
 const small=(parent,v)=>add('small',v,parent,'fw-sub');
 const title=(parent,v)=>add('h3',v,parent,'fw-title');
 const date=v=>new Date(v).toLocaleTimeString([],{hour:'2-digit',minute:'2-digit',second:'2-digit'});
 function notice(v=''){

  message.hidden=!v;
  message.replaceChildren();
  if(v){add('span',v,message);button(message,'×',()=>notice()).setAttribute('aria-label','Dismiss');}
 }
 function dialog(name){
  modal.replaceChildren();
  const head=row(modal,'between');
  add('h2',name,head).id='fw-modal-title';
  button(head,'×',()=>modal.close()).setAttribute('aria-label','Close dialog');
  if(!modal.open)modal.showModal();
  return add('div','',modal,'fw-body');
 }
 function group(parent,label,open=false){
  const g=add('details','',parent,'fw-group');g.open=open;
  add('summary',label,g);return g;
 }
 function logo(parent,tool){
  if(tool==='jenkins'){
   const icon=add('img','',parent,'fw-logo');icon.src='/jenkins.svg';icon.alt='Jenkins';
  }
 }
 function actionState(next,first=false){
  if(next.ID!==selected||(!first&&state?.Seq>=next.Seq))return;
  const prev=state;state=next;
  render(first||prev?.Version!==state.Version);
  if(state.Config.Warehouse&&(first||prev?.Active!==state.Active||prev?.Status!==state.Status)){
   rail.querySelector('li:is([data-state=running],[data-state=review],[data-state=unknown],[data-state=restored],[data-state=blocked])')?.scrollIntoView({block:'nearest'});
  }
  if(first)thread.scrollTop=thread.scrollHeight;
  renderTarget();
  if(prev?.Active&&!state.Active&&state.Review)panel('map');
 }
 async function poll(id,signal){
  while(!signal.aborted&&selected===id){
   try{
    const next=await api('state',{ID:id,After:state?.Seq||0},signal);
    if(!signal.aborted&&!next.unchanged)actionState(next);
   }catch(e){
    if(signal.aborted)return;
    if(e.status===404){notice('This project is no longer available.');return;}
    await new Promise(resolve=>setTimeout(resolve,2500));
   }
  }
 }
 async function refreshList(){
  items=await api('list');
  renderProjects();
 }
 async function openProject(next){
  if(typeof next==='string')next=await api('state',{ID:next});
  controller?.abort();controller=new AbortController();
  selected=next.ID;localStorage.setItem(key,selected);
  notice();targetIntent=false;
  selectWorkspaceTab('chat');actionState(next,true);panel('map');
  void poll(selected,controller.signal);
  await refreshList();
 }
 async function ensure(){
  if(state)return;
  if(!creating)creating=api('create').then(openProject).finally(()=>{creating=null;});
  await creating;
 }
 async function act(name,params={},expected=state){
  if(!expected||expected.ID!==selected)throw Error('Choose a project first.');
  const next=await api(name,{ID:expected.ID,Version:expected.Version,...params});
  actionState(next);
  return next;
 }
 function startNew(){
  const body=dialog('New project');
  const form=add('form','',body,'fw-form');
  const name=field(form,'Project name (optional)','');
  name.placeholder='Use the repository name';name.maxLength=120;
  text(form,'Code, references, conversation and deployment files stay together on this computer.');
  const save=add('button','Create project',form,'fw-btn primary');save.type='submit';
  form.addEventListener('submit',async e=>{
   e.preventDefault();save.disabled=true;
   try{await openProject(await api('create',{Name:name.value}));modal.close();}catch(err){text(form,err.message,'error');save.disabled=false;}
  });
  name.focus();
 }
 function newChat(){selectWorkspaceTab('chat');promptInput.focus();}
 const labOpen=()=>state?.Lab&&!state.Lab.Closed;
 function eligible(){return (state?.Target||state?.Config.Goal==='analyze')&&(state.Snapshot||state.Config.Goal==='setup')&&!state.Active&&!state.Review&&!['paused','stopped','unknown','restored','complete','cleaned'].includes(state.Status);}
 async function warehouse(){
  await ensure();
  const base=state,body=dialog('Private warehouse lab');
  text(body,'Try a .NET 10 warehouse API with PostgreSQL on a disposable Ubuntu x86-64 server. Drydock uses a fixed sample, Jenkins, Kubernetes, Terraform, Prometheus and Grafana.');
  text(body,'Review setup, rehearsal and release separately. Release includes a deliberate HTTP 503 rollback drill and automatic cleanup. The sample data is temporary.');
  const share=base.Snapshot?null:checkbox(body,'Share filtered sample source with my connected model',false);
  button(body,'Prepare lab workflow',async()=>{
   const next=await act('warehouse',{Kind:share?.checked?'shared':''},base);
   if(selected!==base.ID)return;
   modal.close();panel('map');newChat();await refreshList();
   if(next.SourceShare)await send('Read the warehouse source and explain this private lab, the database binding, and the next approval in three sentences.');
   if(selected===base.ID)await proceed();
  },'primary');
 }
 async function proceed(){
  if(eligible())await act('review');
 }
 async function target(report){
  await ensure();
  const base=state;
  const next=await act('target',{Target:report.target,Profile:report.sshScope||'',Auth:report.sshAuth||''},base);
  if(selected!==base.ID)return;
  panel('map');
  if(next.Version!==base.Version&&next.SourceShare&&next.Capabilities?.length&&!next.Config.Tasks?.length&&canDraftTools(next)){
   await draftTools();
   return;
  }
  await proceed();
 }
 function canDraftTools(project){
  return project?.Snapshot&&!project.Config.Warehouse&&project.Config.Goal!=='analyze'&&project.Target&&!project.Active&&!project.Review&&['planning','blocked'].includes(project.Status);
 }
 async function draftTools(){
  newChat();
  await send('Draft a tool workflow for the current goal using the project evidence and connected operations. Keep the current scope. Identify missing connections. Do not execute anything.');
 }
 async function connectLocal(){
  if(modal.open)modal.close();
  await target({target:'local'});
 }
 async function ssh(){
  await ensure();targetIntent=true;
  if(modal.open)modal.close();
  document.dispatchEvent(new CustomEvent('drydock:open-ssh-setup',{detail:'server'}));
 }
 document.addEventListener('drydock:target',({detail})=>{
  if(!detail.pending&&detail.report?.reachable&&detail.report.sshScope&&targetIntent){
   targetIntent=false;target(detail.report).catch(e=>notice(e.message));
  }
 });
 function renderTarget(){
  const t=state?.Target,b=$('status-target');
  b.dataset.connection=t?'verified':'no-target';
  b.title=t?'Show workflow target':'Choose target';b.setAttribute('aria-label',b.title);
  $('status-target-text').textContent=t?targetNames[t.target]:'Choose target';
  $('status-connection-text').hidden=!t;
  $('status-connection-text').textContent=t?'Checked '+date(t.checkedAt):'';
 }
 function targetStatus(){
  const t=state?.Target;
  if(!t)return chooseTarget();
  const body=dialog('Workflow target');
  text(body,targetNames[t.target]+' · '+t.os+' · '+t.architecture);
  text(body,t.cpu+' CPUs · '+t.ramGiB.toFixed(1)+' GiB RAM · '+t.diskGiB.toFixed(1)+' GiB disk free');
  small(body,'Checked '+new Date(t.checkedAt).toLocaleString());
  for(const gap of t.gaps||[])text(body,gap);
  const controls=row(body);
  if(!labOpen())button(controls,'Change target',chooseTarget);
  button(controls,'Verify again',async()=>{await target(t);targetStatus();},'primary');
 }
 for(const id of ['status-target','show-server-status'])$(id).addEventListener('click',e=>{e.stopImmediatePropagation();targetStatus();},true);
 document.addEventListener('drydock:target',renderTarget);
 function chooseTarget(){
  const body=dialog('Deployment target');
  text(body,state?.Config.Warehouse?'Use a disposable Ubuntu x86-64 machine with sudo. The lab uses private ports 16443 and 18080.':'Drydock checks the machine before preparing changes. Use a registered runner or connect tool operations for this target.');
  const actions=row(body);
  if(!state?.Config.Warehouse)button(actions,'This computer',connectLocal);
  button(actions,'Linux server via SSH',ssh,'primary');
 }
 async function addRepo(url,revision=''){
  await ensure();
  pending='Downloading the pinned GitHub ZIP and indexing project files…';render();
  try{await act('github',{Repo:url,Revision:revision});await refreshList();panel('map');}
  finally{pending='';render();}
 }
 async function send(msg){
  notice();await ensure();
  if(!state.Config.Warehouse&&/^(?:try|use|start|run) (?:the )?warehouse lab[.!]?$/i.test(msg.trim()))return warehouse();
  const id=selected;
  const link=msg.match(/https:\/\/github\.com\/[^\s<>"']+/i)?.[0]?.replace(/[.,;)\]]+$/,'');
  const source=link?.match(/^(https:\/\/github\.com\/[\w.-]+\/[\w.-]+)(?:\/commit\/([a-f0-9]{40}))?\/?$/i);
  const url=source?.[1],revision=source?.[2]?.toLowerCase()||'';
  const importing=!state.Snapshot||/^refresh\b/i.test(msg)||(!msg.includes('?')&&/^(deploy|build|rehearse|https:\/\/github.com\/)/i.test(msg));
  if(link&&importing){
   if(!url)throw Error('Choose a repository root or a full GitHub commit URL. Branch and file links cannot pin a workflow.');
   if(state.Snapshot&&url.replace(/\.git$/i,'').toLowerCase()!=='https://github.com/'+state.Repo.toLowerCase())throw Error('Use New project for another repository. Your current project is unchanged.');
   if(!state.Snapshot||/^refresh\b/i.test(msg)||revision&&revision!==state.Revision)await addRepo(url,revision);
   if(selected!==id)return;
  }
  if(/^(pause|resume|stop)( the)?( workflow)?[.!]?$/i.test(msg)){
   const command=msg.split(/[ .!]/)[0].toLowerCase();await act(command);
   if(command==='resume'&&id===selected)await proceed();
   return;
  }
  const turn=uid();
  const next=await act('chat',{Message:msg,Turn:turn});
  if(id!==selected)return;
  const t=next.Turns?.find(v=>v.ID===turn);
  if(t?.Metrics)modelChatUsage.record(t.Metrics);
  if(t?.Draft)return;
  if(!msg.includes('?')&&(url&&importing||/^(please )?(deploy|build|rehearse|install|set up|setup|use|enable|configure|add)\b/i.test(msg))&&next.Version===state.Version)await proceed();
 }
 targetForm.addEventListener('submit',e=>{
  const msg=promptInput.value.trim();
  if(/^\/(btw|setup)\b/i.test(msg))return;
  e.preventDefault();e.stopImmediatePropagation();
  if(!msg)return;
  promptInput.value='';
  send(msg).catch(err=>{notice(err.message);if(!promptInput.value)promptInput.value=msg;});
 },true);
 async function upload(kind,file,share){
  await ensure();
  const id=selected;
  pending=kind==='source'?'Indexing '+file.name+'…':'Reading '+file.name+'…';render();
  try{
   const query=new URLSearchParams({id,kind,name:file.name,share:share?'1':'0',version:String(state.Version)});
   const res=await fetch('/api/workflow/upload?'+query,{method:'POST',headers:{'X-Drydock-Conversation':'1'},body:file});
   if(!res.ok)throw Error((await res.text()).trim());
   const next=await res.json();
   if(id!==selected)return;
   actionState(next);await refreshList();panel('map');
   if(share)await send(kind==='source'?'Read the imported source, identify the application and suggest the next deployment step.':'Read the attached reference and explain how it affects the current workflow.');
   if(!state.Turns?.at(-1)?.Draft)await proceed();
  }finally{pending='';render();}
 }
 function attach(kind,dropped){
  if(labOpen()){notice('Finish cleanup before changing lab inputs. You can still ask questions in Chat.');return;}
  const source=kind==='source',body=dialog(source?'Import project ZIP':'Attach a reference');
  const input=add('input','',body);input.type='file';input.accept=source?'.zip':'.pdf,.txt,.md,.json,.yml,.yaml';
  if(dropped){input.hidden=true;text(body,dropped.name);}
  text(body,source?'Choose a ZIP up to 16 MiB. Drydock saves a local copy and indexes the extracted files.':'Choose a searchable PDF, text, Markdown, JSON or YAML file. Keep credentials out of documents.');
  const share=checkbox(body,'Allow the connected model to read filtered text from this '+(source?'project':'document'),false);
  const status=text(body,'','error');
  button(body,source?'Import ZIP':'Attach file',async()=>{
   const file=dropped||input.files[0];if(!file){status.textContent='Choose a file first.';return;}
   modal.close();await upload(kind,file,share.checked);
  },'primary');
 }
 thread.addEventListener('dragover',e=>{if(e.dataTransfer.types.includes('Files'))e.preventDefault();});
 thread.addEventListener('drop',e=>{
  const f=e.dataTransfer?.files[0];if(!f)return;e.preventDefault();e.stopImmediatePropagation();attach(/\.zip$/i.test(f.name)?'source':'reference',f);
 },true);
 function github(){
  const body=dialog('Add a public GitHub repository');
  const form=add('form','',body,'fw-form');
  const input=field(form,'Repository URL','');input.placeholder='https://github.com/owner/repository';input.type='url';input.required=true;
  const intent=field(form,'Goal (optional)','');intent.placeholder='Deploy privately with Jenkins';
  text(form,'Drydock saves a pinned ZIP locally. Filtered public code is shared with your connected model for analysis.');
  const submit=add('button','Add & analyze',form,'fw-btn primary');submit.type='submit';
  form.addEventListener('submit',e=>{
   e.preventDefault();
   const url=input.value.trim();
   if(!/^https:\/\/github\.com\/[\w.-]+\/[\w.-]+(?:\/commit\/[a-f0-9]{40})?\/?$/i.test(url)){text(form,'Use a public repository root or full commit URL.','error');return;}
   modal.close();
   send((intent.value.trim()||'Read this repository and recommend a deployment plan.')+' '+url).catch(err=>notice(err.message));
  });
  input.focus();
 }
 function field(parent,label,value,options){
  const box=add('label',label,parent,'fw-field');
  const el=add(options?'select':'input','',box);
  if(options)for(const [v,label] of options)el.add(new Option(label,v));
  el.value=value||'';el.autocomplete='off';return el;
 }
 function checkbox(parent,label,value){
  const box=add('label','',parent,'fw-check');const el=add('input','',box);
  el.type='checkbox';el.checked=!!value;add('span',label,box);return el;
 }
 function suggestField(parent,label,value,choices){
  const input=field(parent,label,value);
  const list=add('datalist','',input.parentNode);
  list.id='fw-'+uid();input.setAttribute('list',list.id);
  for(const item of new Set(choices.filter(Boolean)))list.append(new Option(item,item));
  return input;
 }
 function taskEditor(form,base,c){
  const panel=group(form,'Tool workflow · '+(c.Tasks?.length||0)+' tasks',!!c.Tasks?.length);
  small(panel,'An ordered tool workflow replaces the standard runner steps. Each action needs a registered MCP preview and a separate approval.');
  const available=base.Capabilities||[];
  const list=add('div','',panel,'fw-task-list');
  const rows=[];
  function count(){
   panel.querySelector('summary').textContent='Tool workflow · '+rows.length+(rows.length===1?' task':' tasks');
  }
  const append=(task={Stage:'setup'})=>{
   if(rows.length>=20)return;
   const item=add('div','',list,'fw-task');
   const stage=field(item,'Stage',task.Stage,['setup','build','rehearse','deploy','verify'].map(s=>[s,s]));
   const tool=suggestField(item,'Tool',task.Tool,available.map(a=>a.Tool));
   const action=suggestField(item,'Action',task.Action,available.map(a=>a.Action));
   const get=()=>({Stage:stage.value,Tool:tool.value.trim(),Action:action.value.trim()});
   const result=small(item,'');
   function refresh(){
    const t=get();
    const linked=available.some(a=>a.Tool===t.Tool&&a.Stage===t.Stage&&a.Action===t.Action);
    result.textContent=linked?'Registered on this target':base.Target?'Needs MCP registration':'Choose a target to check availability';
    result.classList.toggle('fw-unavailable',!linked);
   }
   item.addEventListener('input',refresh);refresh();
   rows.push(get);count();
   button(item,'Remove',()=>{item.remove();rows.splice(rows.indexOf(get),1);count();},'plain');
  };
  for(const task of c.Tasks||[])append(task);
  button(panel,'Add task',()=>append());
  return ()=>rows.map(get=>get());
 }
 async function settings(draft){
  await ensure();
  const base=state,c=draft||base.Config;
  if(base.Config.Warehouse){
   const body=dialog('Warehouse lab settings');
   text(body,'Fixed private recipe · .NET 10 · port 8127 · /ready · Jenkins · Terraform · Kubernetes');
   text(body,'Terraform creates the database credentials on the target. No password entry is needed.');
   if(labOpen())text(body,'Finish cleanup before changing this project. The current run is '+base.Lab.ID+'.');
   else button(body,'Return to standard workflow',async()=>{
    await act('settings',{Config:{Goal:'analyze',Environment:'staging',Build:'dotnet',Component:'Warehouse.Api',Port:8127,Health:'/ready',Bindings:{}}},base);
    modal.close();
   });
   return;
  }
  const body=dialog(draft?'Review suggested changes':'Workflow settings');
  if(draft)for(const k of Object.keys(c))if(k!=='Tasks'&&JSON.stringify(c[k])!==JSON.stringify(base.Config[k]))text(body,k+' · '+(base.Config[k]||'Unset')+' → '+(c[k]||'Unset'));
  text(body,'Save one revision for this project. Changes invalidate outstanding approvals. Review the generated files before running.');
  const form=add('form','',body,'fw-form');
  const objective=field(form,'Project goal',c.Objective);objective.placeholder='Keep the API private on staging';
  const grid=add('div','',form,'fw-grid');
  const goal=field(grid,'Scope',c.Goal,[['deploy','Build, rehearse and deploy'],['analyze','Analysis only'],['setup','Tool setup only'],['build','Stop after the build'],['rehearse','Stop after rehearsal']]);
  const env=field(grid,'Environment',c.Environment);
  const language=field(grid,'Language',c.Language),framework=field(grid,'Framework',c.Framework);
  const root=suggestField(grid,'Application root',c.Component,base.Components||[]);root.placeholder='Detect automatically';
  const build=suggestField(grid,'Build recipe',c.Build,['dotnet','maven','node','go','python','docker','static']);build.placeholder='Automatic or custom identifier';
  const ci=field(grid,'Continuous integration',c.CI,[['','Automatic'],['registered','Registered / local static'],['jenkins','Jenkins']]);
  const job=field(grid,'Registered builder name',c.Job);
  const port=field(grid,'Application port',c.Port);port.type='number';port.min=1;port.max=65535;
  const health=field(grid,'Health path',c.Health);health.placeholder='/';
  const opts=row(form);
  const docker=checkbox(opts,'Docker',c.Docker),monitor=checkbox(opts,'Prometheus',c.Monitor),logs=checkbox(opts,'Loki logs',c.Logs);
  const tools=(c.Tools||[]).map(id=>[id,checkbox(opts,id,true)]);
  small(form,'Port, path and CI recipe describe the desired service. Registered controllers retain their own reviewed runtime settings.');
  const tasks=taskEditor(form,base,c);
  const bindings=[];
  if(base.Required?.length){
   title(form,'Environment bindings');
   small(form,'Possible inputs detected in source. Use aliases only. Secret values must stay in the credential store.');
   const grid=add('div','',form,'fw-grid');
   for(const k of base.Required)bindings.push([k,field(grid,k,c.Bindings?.[k])]);
  }
  const error=text(form,'','error');error.setAttribute('role','alert');
  const save=add('button','Save workflow revision',form,'fw-btn primary');save.type='submit';
  form.addEventListener('submit',async e=>{
   e.preventDefault();save.disabled=true;
   const config={Objective:objective.value.trim(),Goal:goal.value,Environment:env.value.trim(),Language:language.value.trim(),Framework:framework.value.trim(),Tasks:tasks(),Build:build.value.trim(),Component:root.value.trim(),CI:ci.value,Job:job.value.trim(),
    Port:Number(port.value),Health:health.value.trim(),Monitor:monitor.checked,Docker:docker.checked,Logs:logs.checked,
    Tools:tools.filter(([,box])=>box.checked).map(([id])=>id),Bindings:Object.fromEntries(bindings.filter(([,el])=>el.value.trim()).map(([k,el])=>[k,el.value.trim()]))};
   try{await act('settings',{Config:config},base);modal.close();panel('map');await proceed();}
   catch(err){error.textContent=err.message;notice(err.message);}finally{save.disabled=false;}
  });
 }
 async function useTool(id){
  await ensure();
  if(state.Config.Warehouse)return settings();
  if(state.Config.Tasks?.length){
   newChat();
   return send('Propose how to include '+id+' in the current tool workflow. Keep the current scope. Draft only.');
  }
  const c={...state.Config};
  if((!state.Snapshot||c.Goal==='analyze')&&id!=='prometheus'&&id!=='loki')c.Goal='setup';
  if(id==='prometheus'||id==='loki')c.Goal='deploy';
  if(id==='jenkins')c.CI=id;
  else if(id==='docker')c.Docker=true;
  else if(id==='prometheus')c.Monitor=true;
  else if(id==='loki')c.Logs=true;
  else c.Tools=[...new Set([...(c.Tools||[]),id])];
  await act('settings',{Config:c});panel('map');selectWorkspaceTab('chat');
  if(!state.Target)chooseTarget();else await proceed();
 }
 window.drydockFlow={useTool:id=>useTool(id).catch(err=>notice(err.message))};

 async function viewFile(name,label){
  const snapshot=state,result=await api('file',{ID:snapshot.ID,File:name});
  if(selected!==snapshot.ID)return;
  const body=dialog(label||name);
  if(name.startsWith('deploy/')){
   if(state.Review)button(body,'Back to review',showReview);
   small(body,'Revision '+snapshot.Version+' · '+snapshot.Digest.slice(0,12));
   button(body,'Edit through settings',()=>settings());
   button(body,'Review changes',inspectChanges);
  }
  add('pre',result.Text,body,'fw-source');
 }
 function showReview(){
  const base=state,review=base.Review;
  if(!review)return;
  if(new Date(review.Expires)<=new Date()){
   if(base.Config.Warehouse&&review.Kind==='plan')act('dismiss',{Review:review.ID},base).then(()=>notice('The plan review expired. Choose Retry planning.')).catch(err=>notice(err.message));
   else act(review.Kind==='destroy'?'lab-cleanup':'review',{},base).catch(err=>notice(err.message));
   return;
  }
  const body=dialog(review.Title);
  text(body,review.Detail);
  small(body,'Revision '+base.Version+' · '+review.Digest.slice(0,12)+' · expires '+date(review.Expires));
  const list=base.Config.Warehouse?group(body,'Review '+base.Deploy.length+' deployment files'):body;
  for(const f of base.Deploy)button(list,f.Path,()=>viewFile(f.Path),'file-link');
  const controls=row(body);
  button(controls,'Dismiss',async()=>{await act('dismiss',{Review:review.ID},base);modal.close();});
  button(controls,'Approve '+({release:'release',build:'build',host:'setup','lab-setup':'lab setup',rehearsal:'rehearsal',destroy:'cleanup',plan:'new plan'}[review.Kind]||'step'),async()=>{
   modal.close();await act('approve',{Review:review.ID},base);newChat();
  },'primary');
 }
 async function inspectChanges(){
  const base=state;
  const report=await api('inspect',{ID:base.ID,Version:base.Version});
  if(selected!==base.ID)return;
  const body=dialog('Review deployment files');
  if(!report.Changes?.length){text(body,'All generated files match revision '+base.Version+'.');return;}
  text(body,'These files changed outside Drydock. Rebuilding preserves a local copy of each changed file under .internal/recovered and invalidates the current review.');
  for(const change of report.Changes){
   add('strong',change.Path,body);
   small(body,change.Before.slice(0,12)+' → '+change.After.slice(0,12));
   if(change.After!=='missing')button(body,'Read current file',()=>viewFile(change.Path));
  }
  if(report.Config){
   for(const k of Object.keys(report.Config)){
    const value=report.Config[k],old=base.Config[k];
    if(JSON.stringify(value)!==JSON.stringify(old))text(body,k+' · '+JSON.stringify(old)+' → '+JSON.stringify(value));
   }
  }
  const reconcile=async Kind=>{
   await act('reconcile',{Hash:report.Hash,Kind},base);
   modal.close();notice();panel('map');
  };
  const controls=row(body);
  button(controls,'Restore saved configuration',()=>reconcile('restore'));
  if(report.Config)button(controls,'Adopt edited settings',()=>reconcile('adopt'),'primary');
 }
 function renderFiles(){
  files.replaceChildren();
  title(files,'Project files');
  const controls=row(files);
  button(controls,'Attach reference',()=>attach('reference'));
  if(!state?.Snapshot){button(controls,'Import ZIP',()=>attach('source'));button(controls,'GitHub',github);}
  if(!state)return;
  if(state.Deploy?.length)button(controls,'Review changes',inspectChanges);
  const {Folder,SourceShare,References,Files,Deploy}=state;
  const pathBox=group(files,'Local project folder');
  text(pathBox,Folder);
  button(pathBox,'Copy path',()=>navigator.clipboard.writeText(Folder));
  button(pathBox,'Verify files',async()=>{await act('refresh');notice('Verified the saved project files.');});
  if(state.Repo)button(pathBox,'Refresh from GitHub',()=>send('Refresh https://github.com/'+state.Repo));
  const refs=group(files,'References · '+(References?.length||0),!!References?.length);
  for(const ref of References||[]){
   const box=add('div','',refs,'fw-ref');
   button(box,ref.Name,()=>viewFile('references/'+ref.ID,ref.Name),'file-link');
   small(box,ref.Pages+' page(s) · '+ref.Status+' · '+(ref.Share?'Shared with model':'Local only'));
   button(box,'Remove',()=>{
    const base=state,body=dialog('Remove '+ref.Name+'?');
    text(body,'This also clears the project conversation that may contain text from the reference.');
    button(body,'Remove reference',async()=>{await act('remove-reference',{File:ref.ID},base);modal.close();},'danger');
   },'plain');
  }
  const deploy=group(files,'Deployment · '+(Deploy?.length||0),true);
  for(const f of Deploy||[])button(deploy,f.Path.replace('deploy/environments/'+state.Config.Environment+'/',''),()=>viewFile(f.Path),'file-link');
  if(!Files)return;
  const source=group(files,'Source · '+Files.length,true);
  small(source,SourceShare?'Filtered text available for model analysis.':'Local code only. Workflow metadata can be shared.');
  const search=field(source,'Filter files','');search.type='search';
  const list=add('div','',source);
  function paint(){
   list.replaceChildren();
   const filtered=Files.filter(f=>f.Path.toLowerCase().includes(search.value.toLowerCase()));
   for(const f of filtered.slice(0,150)){
    const link=button(list,f.Path,()=>viewFile('source/'+f.Path),'file-link');
    link.title=f.Excluded?'Excluded from model analysis':f.Hash;
    if(f.Excluded)link.classList.add('excluded');
   }
   if(filtered.length>150)small(list,'Showing the first 150 matches. Refine your search.');
  }
  search.addEventListener('input',paint);paint();
 }
 function renderProjects(){
  projects.replaceChildren();
  const head=row(projects,'between');title(head,'Projects');
  button(head,'New project',startNew,'primary');
  for(const item of items){
   const b=button(projects,item.Name,()=>openProject(item.ID),'fw-project');
   if(item.ID===selected)b.setAttribute('aria-current','true');
   small(b,item.Status+' · '+new Date(item.Updated).toLocaleDateString());
  }
  if(state){
   const mem=group(projects,'Project memory',true);
   if(state.Config.Objective)text(mem,state.Config.Objective);
   for(const d of (state.Decisions||[]).filter(d=>d.Key!=='Objective').slice(-12).reverse()){
    const line=row(mem,'between');
    add('strong',d.Key+' · '+d.Value,line);small(line,d.Origin);
   }
   if(!state.Decisions?.length)small(mem,'Saved choices appear here.');
   button(projects,'Clear conversation',()=>{
    const body=dialog('Clear project conversation?');
    text(body,'Deployment settings, decisions, files and run evidence will remain.');
    button(body,'Clear messages',async()=>{await act('clear-chat');modal.close();},'danger');
   });
  }
  button(projects,'Open classic workspace',()=>switchMode('classic'),'plain');
 }
 function nextButton(parent){
  if(!state){button(parent,'Add repository',github,'primary');return;}
  if(state.Active){small(parent,(state.Status==='stopped'?'Stopping after ':'Working on ')+(state.Steps.find(s=>s.ID===state.Active)?.Title||state.Active)+'…');return;}
  if(state.Lab?.Closed){small(parent,state.Status==='complete'?'Lab verified and removed':'Lab removed');return;}
  if(labOpen()&&!state.Review&&!state.Lab.RehearsalPlan&&state.Steps.some(s=>s.ID==='plan'&&['unknown','blocked'].includes(s.State))){
   button(parent,'Retry planning',async()=>{await act('lab-replan');showReview();},'primary');return;
  }
  if(['paused','stopped'].includes(state.Status)){
   button(parent,'Resume workflow',async()=>{await act('resume');await proceed();},'primary');return;
  }
  if(!state.Snapshot&&state.Config.Goal!=='setup'){button(parent,'Add source',github,'primary');return;}
  if(!state.Target&&state.Config.Goal!=='analyze'){button(parent,'Choose server',chooseTarget,'primary');return;}
  if(state.Review){
   const task=state.Review.Kind.startsWith('tool-')?state.Config.Tasks?.[Number(state.Review.Kind.slice(5))-1]:null;
   button(parent,'Review '+(task?.Action||{'lab-setup':'lab setup',destroy:'cleanup'}[state.Review.Kind]||state.Review.Kind),showReview,'primary');return;
  }
  if(state.Status==='complete'){small(parent,'Workflow complete');return;}
  if(['restored','unknown'].includes(state.Status)){small(parent,labOpen()?'Review cleanup for '+state.Lab.ID:'Inspect the target before saving a fresh revision.');return;}
  button(parent,state.Status==='blocked'?'Recheck step':'Review workflow',()=>act('review'),'primary');
 }
 function renderRail(){
  rail.replaceChildren();
  const head=row(rail,'between');
  title(head,state?.Name||'Deployment');
  button(head,'Settings',()=>settings());
  const steps=state?.Steps||[
   {Title:'Infrastructure',Detail:'Check the selected target'},
   {Title:'Project source',Detail:'Read code and requirements'},
   {Title:'Continuous integration',Detail:'Prepare the build'},
   {Title:'Rehearsal',Detail:'Test in isolation'},
   {Title:'Continuous delivery',Detail:'Deploy, verify and recover'}
  ];
  const done=steps.filter(s=>s.State==='verified').length;
  small(rail,done+' of '+steps.length+' verified'+(state?.Version?'  ·  Revision '+state.Version:''));
  const progress=add('progress','',rail);progress.max=steps.length;progress.value=done;progress.setAttribute('aria-label','Verified workflow tasks');
  const list=add('ol','',rail,'fw-timeline');
  for(const [i,step] of steps.entries()){
   const li=add('li','',list);
   li.dataset.state=step.State||'planned';
   add('span',step.State==='verified'?'✓':String(i+1).padStart(2,'0'),li,'fw-dot');
   const content=add('div','',li);
   const line=row(content);logo(line,step.Tool);add('strong',step.Title,line);
   if(step.State&&!['verified','planned'].includes(step.State))small(line,step.State);
   const task=step.ID?.startsWith('tool-')?state.Config.Tasks?.[Number(step.ID.slice(5))-1]:null;
   const linked=task&&state.Capabilities?.some(a=>a.Tool===task.Tool&&a.Stage===task.Stage&&a.Action===task.Action);
   const detail=task&&step.State==='planned'?task.Action+' · '+(linked?'Registered':state.Target?'Needs MCP registration':'Awaiting target'):step.Detail;
   const info=small(content,detail.replace(/sha256:([a-f0-9]{12})[a-f0-9]{52}/g,'sha256:$1…'));
   info.title=step.Detail;
   if(step.ID==='infra'&&state?.Target&&!labOpen())button(content,'Change target',chooseTarget,'plain');
   if(step.ID==='github'&&state?.Snapshot)button(content,'Browse files',()=>panel('files'),'plain');
   if(!state?.Config.Warehouse&&step.ID==='release'&&step.State==='blocked')button(content,'Repeat rehearsal',async()=>{await act('retry-rehearsal');await proceed();},'plain');
   if(!state?.Config.Warehouse&&(step.ID==='host'||step.ID==='build'&&step.Tool))button(content,'Choose tools',()=>panel('tools'),'plain');
  }
  const actions=row(rail,'fw-controls');
  nextButton(actions);
  if(canDraftTools(state))button(actions,'Draft with tools',draftTools);
  if(labOpen()&&!state.Active&&state.Review?.Kind!=='destroy')button(actions,'Clean up lab',()=>act('lab-cleanup'),'danger');
  if(state&&!state.Lab?.Closed&&!['stopped','paused','complete'].includes(state.Status))button(actions,'Pause',()=>act('pause'));
  if(state&&!state.Lab?.Closed&&state.Status!=='stopped'&&(state.Preview||state.Active||state.Status==='paused'))button(actions,state.Active&&labOpen()?'Stop after step':'Stop',()=>act('stop'),'danger');
  if(state?.Deploy?.length){
   const plan=group(rail,'Deployment files · '+state.Deploy.length);
   for(const f of state.Deploy)button(plan,f.Path.split('/').at(-1),()=>viewFile(f.Path),'file-link');
  }
 }
 function welcome(){
  const box=add('section','',main,'fw-welcome');
  const mark=add('img','',box);mark.src='/drydock.svg';mark.alt='';
  add('h1','What are we shipping?',box);
  text(box,'Paste a GitHub link in Chat or start with files on this computer.');
  const actions=add('div','',box,'fw-starters');
  for(const [name,desc,fn] of [
   ['GitHub repository','Analyze a public project',github],
   ['Project ZIP','Import local source',()=>attach('source')],
   ['Select a server','Local computer or Linux SSH',chooseTarget],
   ['Set up Jenkins','Check the host and prepare setup',()=>useTool('jenkins')]
  ]){
   const b=button(actions,name,fn,'fw-starter');
   if(name.includes('Jenkins'))logo(b,'jenkins');small(b,desc);
  }
  const links=row(box);
  button(links,'Try warehouse lab',warehouse);
  button(links,'Projects',()=>panel('project'),'plain');
  button(links,'Connect model',()=>panel('models'),'plain');
  button(links,'Explore tools',()=>panel('tools'),'plain');
  small(box,'Public repository text is filtered before model analysis. Keep secrets out of Chat.');
 }
 function sourceSummary(){
  const box=add('section','',main,'fw-summary');
  const head=row(box,'between');
  add('strong',state.Name,head);
  if(state.Snapshot){
   small(head,state.Revision.slice(0,12)+' · '+state.Files.length+' files');
   const items=[state.Config.Language,state.Config.Framework,state.Config.Component&&'Root '+state.Config.Component,state.Config.Build&&'Recipe '+state.Config.Build,state.Config.Port&&'Port '+state.Config.Port,state.Config.CI==='jenkins'&&'Jenkins',(state.Required?.length||0)+' possible inputs'];
   text(box,items.filter(Boolean).join('   ·   '));
   if(state.Findings?.length)small(box,state.Findings.slice(0,5).join(' · '));
  }
  if(state.Target)small(box,targetNames[state.Target.target]+' · '+state.Target.os+' · '+state.Target.cpu+' CPU · '+state.Target.ramGiB?.toFixed(1)+' GiB RAM');
  const actions=row(box);
  if(state.WarehouseAvailable&&!state.Config.Warehouse)button(actions,'Use warehouse lab',warehouse);
  if(state.Config.Warehouse)small(box,state.Lab?.Closed?'Disposable environment removed':'Private lab · Terraform supplies credentials · automatic cleanup after the drill');
  if(!state.Target&&state.Config.Goal!=='analyze')button(actions,'Choose server',chooseTarget,'primary');
  if(!state.Snapshot)button(actions,'Add source',github);
  button(actions,'Files',()=>panel('files'));
  button(actions,'Customize',()=>settings());
  if(state.Preview&&/^http:\/\/127\.0\.0\.1:\d+\/drydock-static-preview\/[a-f0-9]{32}\/$/.test(state.Preview)){
   const a=add('a','Open preview ↗',actions,'fw-btn primary');
   a.href=state.Preview;a.target='_blank';a.rel='noopener noreferrer';
  }
 }
 function turnCard(t){
  const card=add('div','',main,'fw-turn');
  if(!t.Automatic)showMessage(card,'user',t.User,{follow:false});
  const reply=showMessage(card,'assistant',t.Reply||(t.Status==='thinking'?'Reading project evidence…':'Response interrupted.'),{follow:false});
  if(t.Status==='thinking')reply.classList.add('fw-thinking');
  const actions=row(card);
  if(t.Metrics||t.Sources?.length){
   const detail=group(card,(t.Sources?.length||0)+' sources · '+(t.InputBytes/1024).toFixed(1)+' KiB context'+(t.Metrics?' · '+(t.Metrics.elapsedMs/1000).toFixed(1)+'s':''));
   small(detail,t.ContextMode+' · '+t.Included+' of '+t.Eligible+' text sections'+(t.Revision?' · '+t.Revision.slice(0,12):''));
   const counts=t.Metrics?.tokens;
   if(counts)small(detail,'Input '+(counts.input??'—')+' · Output '+(counts.output??'—')+' tokens');
   for(const s of t.Sources||[])small(detail,s);
  }
  if(t.Revision!==state.Revision){small(card,'Earlier source revision · '+(t.Revision.slice(0,12)||'before import'));return;}
  if(t.Status==='unavailable'||t.Status==='interrupted'){
   button(actions,'Models',()=>panel('models'));button(actions,'Retry',()=>send(t.User));
  }
  if(t===state.Turns.at(-1)&&t.Draft&&state.Version===t.Version)button(actions,'Review suggested changes',()=>settings(t.Draft),'primary');
  if(t===state.Turns.at(-1)&&t.Status==='answered'&&t.Version===state.Version){
   for(const s of t.Suggestions?.length?t.Suggestions:['What should I do next?','Explain the current plan'])button(actions,s,()=>{promptInput.value=s;newChat();},'plain');
  }
 }
 function operation(card){
  const section=add('section','',main,'fw-run');section.dataset.key=card.key;
  const head=row(section);
  const step=state.Steps.find(s=>s.ID===card.step);
  logo(head,card.tool);
  add('strong',step?.Title||card.step,head);
  small(head,'Attempt '+card.attempt+' · '+date(card.at));
  const last=card.lines.at(-1);
  text(section,last.Text);
  const command=card.lines.findLast(entry=>entry.Kind==='command');
  if(command&&last!==command)small(section,'› '+command.Text);
  if(card.lines.length>1){
   const log=group(section,'Activity · '+card.lines.length+' updates');
   const out=add('div','',log,'fw-output');
   for(const entry of card.lines){
    const line=add('div','',out);add('time',date(entry.At),line);
    add('span',(entry.Kind==='command'?'› ':'')+entry.Text,line);
   }
  }
  if(state.Run===card.run&&state.Active===card.step&&step?.Attempt===card.attempt)section.classList.add('fw-thinking');
 }
 function renderChat(){
  const follow=thread.scrollHeight-thread.scrollTop-thread.clientHeight<90;
  const opened=new Map([...main.querySelectorAll('.fw-run details[open]')].map(x=>{
   const out=x.lastElementChild;
   return [x.parentElement.dataset.key,out.scrollHeight-out.scrollTop-out.clientHeight<32?Infinity:out.scrollTop];
  }));
  const old=thread.scrollTop;
  main.replaceChildren();
  if(!state||!state.Version&&!state.Turns?.length)welcome();
  else{
   sourceSummary();
   const cards=(state.Turns||[]).map(t=>({at:t.At,turn:t}));
   let active=null;
   for(const e of state.Events||[]){
    if(e.Kind==='step'){
     active={at:e.At,key:e.Seq+'',run:e.Run,step:e.Step,attempt:e.Attempt,tool:e.Tool,lines:[e]};
     const last=cards.at(-1);
     if(last?.lines&&last.run===e.Run&&last.step===e.Step&&last.attempt===e.Attempt){last.lines.push(e);active=last;}
     else cards.push(active);
    }else if(active&&active.run===e.Run&&active.step===e.Step&&active.attempt===e.Attempt){active.lines.push(e);}
    else if(e.Kind!=='plan'||e===state.Events.at(-1))cards.push({at:e.At,note:e.Text});
   }
   cards.sort((a,b)=>a.at.localeCompare(b.at));
   for(const card of cards){
    if(card.turn)turnCard(card.turn);else if(card.lines)operation(card);else small(main,card.note);
   }
   if(state.Preview){
    const links=row(main);
    const a=main.querySelector('.fw-summary a');
    if(a)links.append(a.cloneNode(true));
    button(links,'Stop preview',()=>act('stop'));
   }
   if(state.Review){
    const box=add('div','',main,'fw-summary');
    add('strong',state.Review.Title,box);text(box,state.Review.Detail);
    const controls=row(box);nextButton(controls);button(controls,'View files',()=>panel('files'));
   }
  }
  if(pending)text(main,pending,'fw-thinking');
  for(const d of main.querySelectorAll('.fw-run details')){
   const key=d.parentElement.dataset.key;
   if(opened.has(key)){d.open=true;d.lastElementChild.scrollTop=Math.min(opened.get(key),d.lastElementChild.scrollHeight);}
  }
  thread.scrollTop=follow?thread.scrollHeight:old;
 }
 function render(full=false){
  projectMenu.textContent=state?.Name||'Projects';
  renderRail();renderChat();
  if(state){const item=items.find(p=>p.ID===state.ID);if(item&&item.Status!==state.Status){item.Status=state.Status;renderProjects();}}
  if(full){renderProjects();renderFiles();}
 }
 button(composer,'＋ Attach',()=>attach('reference'));
 button(composer,'Settings',()=>settings());
 async function start(){
  render(true);renderTarget();
  await refreshList();
  const saved=localStorage.getItem(key);
  if(saved&&items.some(p=>p.ID===saved))await openProject(saved);
  else if(window.innerWidth>850)panel('map');
 }
 start().catch(err=>notice(err.message));
})();
