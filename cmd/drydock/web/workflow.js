'use strict';
(() => {
 const $=id=>document.getElementById(id);
 const key='drydock.activeFlow',mode='drydock.workspaceMode';
 const row=(parent,cls='')=>add('div','',parent,'fw-row '+cls);
 function button(parent,label,fn,cls=''){
  const b=add('button',label,parent,'fw-btn '+cls);
  b.type='button';
  b.addEventListener('click',async()=>{
   if(b.disabled||b.getAttribute('aria-disabled')==='true')return;
   b.disabled=true;
   try{await fn(b);}catch(err){notice(err.message||'The operation did not finish.')}finally{b.disabled=false;}
  });
  return b;
 }
 const switchMode=next=>{localStorage.setItem(mode,next);location.reload();};
 if(localStorage.getItem(mode)==='classic'){
  watchClassicTarget();
  $('panel-project').prepend(button($('panel-project'),'Open workflow workspace',()=>switchMode('workflow'),'primary'));
  return;
 }
 document.body.classList.add('fw-mode');
 const panel=id=>document.dispatchEvent(new CustomEvent('drydock:panel',{detail:id}));
 const uid=()=>crypto.randomUUID().replaceAll('-','').slice(0,24);
 const api=(Action,fields={},signal)=>localPost('/api/workflow',{Action,...fields},signal);
 const main=add('div','',thread,'fw-chat');
 const defaultRail=add('div','',$('panel-map'),'fw-rail');
 const serverPanel=add('div','',$('panel-status'),'fw-server-panel');
 let statusWorkspace=null;
 const defaultFiles=add('div','',$('panel-files'),'fw-files');
 const defaultProjects=add('div','',$('panel-project'),'fw-projects');
 const picker=document.querySelector('[data-panel-toggle="map"]');
 picker.title='Workflow';
 picker.setAttribute('aria-label','Workflow');
 picker.querySelector('span').textContent='Workflow';
 $('panel-map').setAttribute('aria-label','Workflow');
 const composer=row(targetForm.querySelector('.composer-actions'),'fw-compose');
 composer.parentNode.prepend(composer);
 const approvalBar=row(targetForm,'fw-approval-bar');
 targetForm.prepend(approvalBar);
 const approvalLabel=add('span','',approvalBar);
 approvalLabel.setAttribute('role','status');
 const approvalButton=button(approvalBar,'Review changes',()=>{const card=main.querySelector('.ft-turn');if(card)card.scrollIntoView({block:'center'});else return showReview();},'primary');
 let turnCardShown=null;
 // The card itself is the prompt. The bar only stands in while it is off screen.
 const turnWatch=new IntersectionObserver(entries=>{turnCardShown=entries.at(-1).isIntersecting?entries.at(-1).target:null;updateApproval();},{root:thread,threshold:.25});
 let expiryTimer;
 function updateApproval(){
  clearTimeout(expiryTimer);
  const prompt=workflowApprovalPrompt(state);
  approvalBar.hidden=!prompt||!!turnCardShown;
  if(!prompt)return;
  approvalLabel.textContent=prompt.label;
  approvalButton.textContent=prompt.action;
  const delay=Date.parse(state.Review.Expires)-Date.now();
  if(delay>0)expiryTimer=setTimeout(updateApproval,delay+20);
 }
 const message=add('div','',main,'fw-notice');
 message.hidden=true;message.setAttribute('role','status');
 const menu=row($('bar-project'),'fw-menu');
 const projectMenu=button(menu,'Projects',()=>panel('project'));
 const modal=add('dialog','',$('project-workspace'),'fw-modal');
 modal.setAttribute('aria-labelledby','fw-modal-title');
 let railSelection={};
 let state=null,creating=null,controller=null,selected='',items=[],pending='',targetIntent=false;

 const text=(parent,v,cls='')=>add('p',v,parent,'fw-copy '+cls);
 const small=(parent,v)=>add('small',v,parent,'fw-sub');
 const title=(parent,v)=>add('h3',v,parent,'fw-title');
 const date=v=>new Date(v).toLocaleTimeString([],{hour:'2-digit',minute:'2-digit',second:'2-digit'});
 let noticeTimer;
 function notice(v=''){
  clearTimeout(noticeTimer);
  message.hidden=!v;
  message.replaceChildren();
  if(v){
   const success=v.startsWith('Verified ');
   if(success){add('span',v,message);noticeTimer=setTimeout(()=>notice(),7000);}
   else views.trouble(message,v);
   button(message,'×',()=>notice()).setAttribute('aria-label','Dismiss');
   if(modal.open)modal.append(message);else{main.append(message);followWorkflowChat();}
  }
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
  health.select(state.ID,state.Target);
  toolWorkspace.update();
  statusWorkspace.update();
  if(first||prev?.Target?.checkedAt!==state.Target?.checkedAt)syncStandalone(project.probe);
  if(prev?.ID===next.ID&&prev?.Active&&!next.Active&&['failed','unknown','blocked'].includes(next.Status))void health.check({invalidate:true});
  render(first||prev?.Version!==state.Version);
  if(state.Config.Warehouse&&(first||prev?.Active!==state.Active||prev?.Status!==state.Status)){
   defaultRail.querySelector('li:is([data-state=running],[data-state=review],[data-state=unknown],[data-state=restored],[data-state=blocked])')?.scrollIntoView({block:'nearest'});
  }
  if(first&&!views.active)followWorkflowChat();
  if(prev?.Active&&!state.Active&&state.Review&&!views.active&&window.innerWidth>850)panel('map');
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
  views.reset();railSelection={};controller?.abort();controller=new AbortController();
  selected=next.ID;localStorage.setItem(key,selected);
  notice();targetIntent=false;
  selectWorkspaceTab('chat');actionState(next,true);if(window.innerWidth>850)panel('map');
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
  if(['review','approve'].includes(name)&&expected.Config.Goal!=='analyze'&&expected.Review?.Kind!=='destroy'){
   await health.requireConnection(name==='approve');
   if(selected!==expected.ID)throw Error('The project changed. Check the selected workflow.');
  }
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
 // A long form opens at its title instead of its last line.
 function longTurn(){
  const ask=main.querySelector('.ft-turn');
  return ask&&ask.offsetHeight>thread.clientHeight-90?ask:null;
 }
 function followWorkflowChat(){
  if(main.querySelector('.fw-welcome')){thread.scrollTop=0;return;}
  const ask=longTurn();
  if(ask){thread.scrollTop+=ask.getBoundingClientRect().top-thread.getBoundingClientRect().top-14;return;}
  thread.scrollTop=chatRegionEnd(thread,main);
  // The end of the text can come before the end of the card. Show all of it.
  const card=main.querySelector('.ft-turn');
  if(card)thread.scrollTop+=Math.max(0,card.getBoundingClientRect().bottom-thread.getBoundingClientRect().bottom+16);
 }
 function newChat(){
  selectWorkspaceTab('chat');
  promptInput.focus({preventScroll:true});
  followWorkflowChat();
 }
 const labOpen=()=>state?.Lab&&!state.Lab.Closed;
 function eligible(){return (state?.Target||state?.Config.Goal==='analyze')&&(state.Snapshot||state.Config.Goal==='setup')&&!state.Active&&!state.Review&&!['paused','stopped','unknown','failed','restored','complete','cleaned'].includes(state.Status);}
 async function warehouse(){
  await ensure();
  const base=state,body=dialog('Private warehouse lab');
  workflowInfo(body,'lab',views.stage());
  text(body,'Try a .NET 10 warehouse API with PostgreSQL on a disposable Ubuntu x86-64 server. Drydock uses a fixed sample, Jenkins, Kubernetes, Terraform, Prometheus and Grafana.');
  text(body,'Review setup, rehearsal and release separately. Release includes a deliberate HTTP 503 rollback drill and automatic cleanup. The sample data is temporary.');
  const share=base.Snapshot?null:checkbox(body,'Share filtered sample source with my connected model',false);
  button(body,'Prepare lab workflow',async()=>{
   const next=await act('warehouse',{Kind:share?.checked?'shared':''},base);
   if(selected!==base.ID)return;
   modal.close();panel('map');newChat();await refreshList();
   if(next.SourceShare)await send('','warehouse');
   if(selected===base.ID)await proceed();
  },'primary');
 }
 async function proceed(){
  if(eligible())await act('review');
 }
 async function target(report){
  const opened=views.intent,fromMap=views.context.View==='progress';
  await ensure();
  const base=state;
  let next;
  try{next=await act('target',{Target:report.target,Profile:report.sshScope||'',Auth:report.sshAuth||''},base);}
  catch(err){if(selected===base.ID)void health.check({invalidate:true});throw err;}
  if(selected!==base.ID)return;
  if(opened===views.intent&&['ssh','connections'].includes(views.context.View))views.close();
  if(fromMap&&!views.active)views.open('progress');
  else if(!fromMap&&window.innerWidth>850)panel('map');
  if(next.Version!==base.Version&&next.SourceShare&&next.Capabilities?.some(op=>op.Stage!=='setup'||next.Config.Goal==='setup')&&!next.Config.Tasks?.length&&canDraftTools(next)){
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
  await send('','tools');
 }
 async function connectLocal(){
  if(modal.open)modal.close();
  targetIntent=false;
  await target({target:'local'});
 }
 async function ssh(provider){
  await ensure();
  targetIntent={project:selected,provider:['aws','azure'].includes(provider)?provider:'server',intent:views.intent};
  if(modal.open)modal.close();
  document.dispatchEvent(new CustomEvent('drydock:open-ssh-setup',{detail:targetIntent.provider}));
 }
 // Capture the project at the start of an explicit SSH test. Heartbeats
 // and standalone profile checks must never select a deployment target.
 function beginSSH(provider){
  const request=targetIntent;
  if(!request||request.project!==selected||request.provider!==provider||request.intent!==views.intent)return null;
  return async report=>{
   if(request!==targetIntent||request.project!==selected||request.intent!==views.intent)return;
   if(!report?.reachable||!report.sshScope||report.target!==provider)throw Error('Check the selected SSH profile again.');
   try{
    await target(report);
    if(request===targetIntent&&selected===request.project){
     targetIntent=false;
     newChat();
    }
   }catch(err){
    if(selected===request.project)notice(err.message);
    throw err;
   }
  };
 }
 async function useSSH(report){
  await ensure();
  targetIntent={project:selected,provider:report.target,intent:views.intent};
  return beginSSH(report.target)(report);
 }
 const health=watchTargetHealth({
  probe:(binding,signal)=>api('connection',binding,signal),
  change(value,binding){
   renderTarget();
   views.connectionChanged();
   const p=project.probe;
   if(binding&&['disconnected','unverified'].includes(value.status)&&!project.pending&&p?.sshScope===binding.Profile&&p.sshAuth===binding.Auth&&project.target===binding.Target)
    showWaterfall(binding.Target,{reachable:false,connection:value.status,gaps:[value.detail]});
   document.dispatchEvent(new CustomEvent('drydock:health',{detail:{...value,binding}}));
  }
 });
 refreshTargetOnWake(health);
 // The cloud sidebar can test an SSH profile before the user selects it for
 // the workflow. Let its monitor hand off to the project when they match.
 const syncStandalone=watchClassicTarget(t=>state?.Target?.target===t.target&&state.Target.sshScope===t.sshScope&&state.Target.sshAuth===t.sshAuth);

 function recheck(){return health.check({invalidate:true});}
 function healthText(){
  const {status}=health.value;
  return ({connected:'Connected',disconnected:'Disconnected',checking:'Checking SSH…',unverified:'Not verified'})[status]||'';
 }
 function connectionLine(parent,compact=false){
  if(!state?.Target||['local','aws-account'].includes(state.Target.target))return;
  const box=add('div','',parent,'fw-health'+(compact?' compact':''));
  const line=row(box);
  add('span','',line,'fw-health-label');
  small(line,'');
  const b=button(line,compact?'Details':'Check now',compact?targetStatus:recheck,'plain');
  b.classList.add('fw-health-action');
  if(!compact)small(box,'').classList.add('fw-health-detail');
  paintHealth(box);
 }
 function paintHealth(box){
  const h=health.value;
  box.dataset.health=h.status;
  box.querySelector('.fw-health-label').textContent=healthText();
  box.querySelector('.fw-sub').textContent=h.checkedAt?date(h.checkedAt):'';
  const detail=box.querySelector('.fw-health-detail');
  if(detail){detail.textContent=h.detail;detail.hidden=!h.detail;}
 }
 function renderTarget(){
  const t=state?.Target,b=$('status-target'),h=health.value;
  const account=t?.target==='aws-account',local=t?.target==='local'||account,ok=local||h.status==='connected';
  b.dataset.connection=!t?'no-target':ok?'verified':h.status;
  const label=account?t.region:local?'Local':healthText();
  for(const control of document.querySelectorAll('.fw-remote-action')){
   const blocked=['disconnected','unverified'].includes(h.status);
   control.setAttribute('aria-disabled',String(blocked));
   control.title=blocked?'Use Check now to verify SSH before running this action.':'';
  }
  b.title=t?targetNames[t.target]+' · '+label+(h.detail?' — '+h.detail:''):'Choose target';
  b.setAttribute('aria-label',b.title);
  $('status-target-text').textContent=t?targetNames[t.target]:'Choose target';
  $('status-connection-text').hidden=!t;
  if($('status-connection-text').textContent!==label)$('status-connection-text').textContent=label;
  for(const box of document.querySelectorAll('.fw-health'))paintHealth(box);
  for(const step of document.querySelectorAll('.fw-map [data-step="infra"]')){
   if(!t||local)continue;
   step.dataset.health=h.status;
   const status=step.querySelector('.fw-map-status');
   status.textContent=healthText();
   step.querySelector('.fw-map-pick').setAttribute('aria-label','Infrastructure · '+targetNames[t.target]+' · '+healthText()+'. Show details');
  }
  if(serverPanel.dataset.key===[state?.ID,state?.Seq].join(':'))return;
  serverPanel.dataset.key=[state?.ID,state?.Seq].join(':');
  serverPanel.replaceChildren();
  if(t)targetDetails(serverPanel);
  else{small(serverPanel,'Select a machine to check its connection.');button(serverPanel,'Choose server',chooseTarget,'primary');}
 }
 function targetDetails(body){
  const t=state.Target;
  title(body,targetNames[t.target]);
  connectionLine(body);
  if(t.target==='aws-account'){
   text(body,'Account '+t.account+' · '+t.region+' · '+t.role);
   small(body,'Signed in with the profile '+t.awsProfile+'. Checked '+new Date(t.checkedAt).toLocaleString()+'.');
   for(const gap of t.gaps||[])small(body,gap);
   if(!state.Active)button(row(body),'Change target',chooseTarget);
   return;
  }
  const report=add('div','',body,'fw-capacity');
  small(report,'Capacity checked '+new Date(t.checkedAt).toLocaleString());
  text(report,[t.os,t.architecture].filter(Boolean).join(' · '));
  small(report,t.cpu+' CPUs · '+t.ramGiB.toFixed(1)+' GiB RAM · '+t.diskGiB.toFixed(1)+' GiB disk free');
  for(const gap of t.gaps||[])small(report,gap);
  const controls=row(body);
  if(!labOpen()&&!state.Active)button(controls,'Change target',chooseTarget);
  if(!state.Active)button(controls,'Check capacity',async()=>{
   const base=state;
   try{
    await act('target',{Target:t.target,Profile:t.sshScope||'',Auth:t.sshAuth||''},base);
    if(modal.open&&selected===base.ID)targetStatus();
   }catch(err){if(selected===base.ID)void recheck();throw err;}
  });
 }
 function targetStatus(){
  if(!state?.Target)return chooseTarget();
  targetDetails(dialog('Workflow target'));
  void health.check();
 }
 for(const id of ['status-target','show-server-status'])$(id).addEventListener('click',e=>{e.stopImmediatePropagation();if(state?.Target)statusWorkspace.open();else chooseTarget();},true);
 document.addEventListener('drydock:target',({detail})=>{
  renderTarget();
  if(!detail.pending&&detail.target===state?.Target?.target&&!detail.report?.connection)void recheck();
 });
 document.addEventListener('drydock:ssh-draft',renderTarget);
 document.addEventListener('drydock:ssh-profile-forgotten',()=>void recheck());
 document.addEventListener('drydock:check-failed',()=>void recheck());
 function chooseTarget(){
  const body=dialog(state?.Target?'Change where it runs':'Where should it run?');
  text(body,state?.Config.Warehouse?'Use a spare Ubuntu x86-64 server with administrator access.':'Any Linux server you can reach over SSH works. Drydock installs Docker there if it is missing, after you approve it.');
  servers.choices(body,()=>{if(modal.open)modal.close();});
 }
 async function addSource(source,revision=''){
  await ensure();
  pending='Fetching the code and reading its build files…';render();
  try{await act('source',{Repo:source,Revision:revision});await refreshList();if(window.innerWidth>850)panel('map');}
  finally{pending='';render();}
 }
 async function send(msg,guidance=''){
  notice();
  if(maybeCredential.test(msg))throw Error('Keep credentials out of chat. Use a local secret alias or a private sign-in form.');
  if(typedCommand(msg)){
   if(views.active)views.close();
   await ensure();await scripts.propose(msg);newChat();return;
  }
  const dashboard=msg.trim().match(/^(open|view|show|guide me through) ([a-z0-9][a-z0-9_.+-]{0,63}) (?:dashboard|browser)$/i);
  if(dashboard){
   const matches=verifiedDashboards(state).filter(v=>v.tool===dashboard[2].toLowerCase());
   if(matches.length===1)return toolWorkspace.open('custom',dashboard[1].toLowerCase()==='guide me through',false,matches[0].port);
  }
  const sourceRequest=workflowSourceRequest(msg);
  if(sourceRequest&&!state?.Snapshot){
   await ensure();
   if(sourceRequest==='zip')return attach('source');
   if(sourceRequest==='github')return github();
   return chooseSource();
  }
  const machine=sshDetails(msg);
  if(machine){await ensure();return servers.connect(machine);}
  const intent=workflowIntent(msg);
  if(intent?.view==='browser')return toolWorkspace.open(intent.tool,intent.guided);
  if(intent?.view==='warehouse'){
   if(state?.Config.Warehouse)return views.open('next',{query:msg});
   if(views.active)views.close();
   return warehouse();
  }
  if(intent)return views.open(intent.view,{...intent,query:msg});
  const context=views.context;
  if(views.active)views.close();
  await ensure();
  const viewIntent=views.intent;
  const id=selected;
  const source=workflowSourceLink(msg);
  const importing=!state.Snapshot||/^refresh\b/i.test(msg)||(!msg.includes('?')&&/^(deploy|build|rehearse|https:\/\/)/i.test(msg));
  if(source&&importing){
   const same=state.Snapshot&&(source===state.Folder||workflowSameRepo(source,state.Remote));
   if(state.Snapshot&&!same)throw Error('This project already uses another source. Choose New project first. Your current project is unchanged.');
   if(!state.Snapshot||/^refresh\b/i.test(msg)||/\/commit\/[a-f0-9]{40}/i.test(source))await addSource(source);
   if(selected!==id)return;
   if(msg.trim()===source){
    newChat();
    if($('status-model').dataset.ready==='true'&&state.SourceShare)await send('','source');
    if(selected===id&&!state.Turns?.at(-1)?.Draft)await proceed();
    return;
   }
  }
  if(/^(pause|resume|stop)( the)?( workflow)?[.!]?$/i.test(msg)){
   const command=msg.split(/[ .!]/)[0].toLowerCase();await act(command);
   if(command==='resume'&&id===selected)await proceed();
   return;
  }
  const turn=uid();
  // An explicit send resumes following. Subsequent polling respects readers
  // who scroll up while the model is working.
  followWorkflowChat();
  const next=await act('chat',{Message:msg,Kind:guidance,Turn:turn,...context});
  if(id!==selected)return;
  const t=next.Turns?.find(v=>v.ID===turn);
  if(t?.Metrics)modelChatUsage.record(t.Metrics);
  if(t?.Draft||t?.Script||state.Scripts?.at(-1)?.State==='proposed')return;
  if(t?.View&&views.intent===viewIntent){
   if(t.View==='browser')return toolWorkspace.open(t.ViewTool,false,true);
   views.open(t.View,{tool:t.ViewTool});return;
  }
  if(!msg.includes('?')&&(source&&importing||/^(please )?(deploy|build|rehearse)\b/i.test(msg)||state.Config.Goal==='setup'&&/^(please )?(install|set up|setup|use|enable|configure|add)\b/i.test(msg))&&next.Version===state.Version)await proceed();
 }
 targetForm.addEventListener('submit',e=>{
  const msg=promptInput.value.trim();
  if(/^\/(btw|setup)\b/i.test(msg))return;
  e.preventDefault();e.stopImmediatePropagation();
  if(!msg)return;
  promptInput.value='';
  send(msg).catch(err=>{notice(err.message);if(!promptInput.value&&!maybeCredential.test(msg))promptInput.value=msg;});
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
   if(share)await send('',kind);
   if(id===selected&&!state.Turns?.at(-1)?.Draft){
    newChat();await proceed();
   }
  }finally{pending='';render();}
 }
 function attach(kind,dropped){
  if(labOpen()){notice('Finish cleanup before changing lab inputs. You can still ask questions in Chat.');return;}
  const source=kind==='source',body=dialog(source?'Import project ZIP':'Attach a reference');
  workflowInfo(body,source?'source':'files',views.stage());
  const input=add('input','',body);input.type='file';input.accept=source?'.zip':'.pdf,.txt,.md,.json,.yml,.yaml';
  if(dropped){input.hidden=true;text(body,dropped.name);}
  text(body,source?'Choose a ZIP up to 64 MB. Drydock keeps a local copy and reads its build files.':'Choose a searchable PDF, text, Markdown, JSON or YAML file. Keep credentials out of documents.');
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
 function sourceOptions(body){
  text(body,'Paste a Git link in chat, or choose where the code is. Drydock keeps a fixed copy and works from that.');
  const actions=row(body);
  button(actions,'Git repository',github,'primary');
  button(actions,'ZIP file',()=>attach('source'));
  button(actions,'Folder on this computer',()=>chooseSource('folder'));
 }
 function chooseSource(kind){
  if(kind!=='folder')return sourceOptions(dialog('Choose project source'));
  const body=dialog('Use a folder on this computer');
  const form=add('form','',body,'fw-form');
  const input=field(form,'Full path','');input.placeholder='/Users/you/Developer/my-app';input.required=true;
  text(form,'Drydock copies the folder once and leaves the original alone. It skips .git, node_modules and virtual environments. Refresh the source after you change the code.');
  const submit=add('button','Use this folder',form,'fw-btn primary');submit.type='submit';
  form.addEventListener('submit',e=>{e.preventDefault();const path=input.value.trim();modal.close();addSource(path).then(()=>proceed()).catch(err=>notice(err.message));});
  input.focus();
 }
 function github(){
  const body=dialog('Add a Git repository');
  const form=add('form','',body,'fw-form');
  const input=field(form,'Repository link','');input.placeholder='https://github.com/owner/repository';input.required=true;
  const branch=field(form,'Branch, tag or commit (optional)','');branch.placeholder='Default branch';
  text(form,'GitHub, GitLab, Bitbucket and your own Git servers work, public or private. For private repositories Drydock uses the Git sign-in on this computer.');
  const controls=row(form);
  const submit=add('button','Add repository',controls,'fw-btn primary');submit.type='submit';
  button(controls,'Private repository access',()=>turn.gitAccess(),'plain');
  form.addEventListener('submit',e=>{
   e.preventDefault();
   const url=input.value.trim(),ref=branch.value.trim();
   modal.close();
   addSource(url,ref).then(async()=>{if($('status-model').dataset.ready==='true'&&state.SourceShare)await send('','source');await proceed();}).catch(err=>notice(err.message));
  });
  input.focus();
 }
 function field(parent,label,value,options){
  const box=add('label',label,parent,'fw-field');
  const el=add(options?'select':'input','',box);
  if(options)for(const [v,label] of options)el.add(new Option(label,v));
  el.value=value??'';el.autocomplete='off';return el;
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
  small(panel,'These tasks replace the standard steps. Connect each tool and review its changes before it runs.');
  workflowInfo(panel,'tools',views.stage());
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
    const jenkins=linked&&t.Tool==='jenkins'&&t.Stage==='build';
    result.textContent=linked?(workflowDriver(base,t)?(base.AnsibleAvailable?'Ansible skill':'Install Ansible locally'):'Registered MCP action'):base.Target?'Needs an execution skill or MCP action':'Choose a target to check availability';
    if(jenkins){
     const p=base.JenkinsBuild;
     result.textContent=p?p.Job+' · Jenkins '+p.Version+' · '+p.MinTests+' tests minimum'+(p.TestsOnly?' · Tests only':' · Artifact required'):'Configure BuildProof on this Jenkins connector';
    }
    result.classList.toggle('fw-unavailable',!linked||jenkins&&!base.JenkinsBuild);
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
  const body=dialog(draft?'Review suggested changes':'Project settings');
  if(draft)for(const c of suggestedChanges(base.Config,draft))if(c.key!=='Dockerfile'&&c.key!=='Template')text(body,c.label+' · '+settingText(c.before)+' → '+settingText(c.after));
  small(body,'Drydock works most of this out from your code. Change only what is wrong. Saving starts a new attempt.');
  const form=add('form','',body,'fw-form');
  const section=(name,open)=>{const g=group(form,name,open);return add('div','',g,'fw-grid');};
  const app=section('Application',true);
  const goal=field(app,'How far to go',c.Goal,[['deploy','Build, rehearse and release'],['rehearse','Stop after the rehearsal'],['build','Stop after the build'],['setup','Only install tools'],['analyze','Only read the code']]);
  const root=suggestField(app,'Application folder',c.Component,base.Components||[]);root.placeholder='Project root';
  const kind=field(app,'Application type',c.Kind||'',[['','Automatic'+(base.Recipe?' · '+base.Recipe.Kind:'')],['service','Web app or API'],['static','Static website'],['worker','Background worker'],['job','Job that runs once'],['artifact','Desktop app, CLI or library']]);
  const build=suggestField(app,'Build recipe',c.Build,['node','python','go','maven','gradle','dotnet','ruby','php','rust','elixir','static','docker']);build.placeholder='Automatic';
  const port=field(app,'Port the app listens on',c.Port||'');port.placeholder=base.Recipe?.Port?'Automatic · '+base.Recipe.Port:'Automatic';port.type='number';port.min=1;port.max=65535;
  const healthPath=field(app,'Health page',c.Health);healthPath.placeholder=base.Recipe?.Health||'/';
  const where=section('Where it is served',!!(c.Domain||c.Expose));
  const env=field(where,'Environment',c.Environment);
  const expose=field(where,'Who can open it',c.Expose||'',base.Config.Driver==='cloudformation'?[['','Only my AWS account'],['public','Anyone with the link']]:[['','Only through this server or Drydock'],['public','Anyone, on the server’s address']]);
  const hostPort=field(where,'Server port',c.HostPort||'');hostPort.placeholder='Automatic';hostPort.type='number';hostPort.min=1024;hostPort.max=65535;
  const domain=field(where,'Domain with HTTPS',c.Domain);domain.placeholder='app.example.com';if(base.Config.Driver==='cloudformation')hostPort.parentElement.hidden=domain.parentElement.hidden=true;
  const data=section('Databases and data',!!(c.Services?.length||c.Volumes?.length));if(base.Config.Driver==='cloudformation')data.parentElement.hidden=true;
  const services=['postgres','mysql','redis','mongodb'].map(id=>[id,checkbox(data,({postgres:'PostgreSQL',mysql:'MySQL',redis:'Redis',mongodb:'MongoDB'})[id],c.Services?.includes(id))]);
  const migrate=field(data,'Migration command',(c.Migrate||[]).join(' '));migrate.placeholder=(base.Recipe?.Migrate||[]).join(' ')||'None';
  const volumes=field(data,'Folders to keep between releases',(c.Volumes||[]).join(', '));volumes.placeholder=(base.Recipe?.Volumes||[]).join(', ')||'/data';
  const watchBox=section('Monitoring',c.Monitor||c.Logs);
  const monitor=checkbox(watchBox,base.Config.Driver==='cloudformation'?'Add a CloudWatch alarm for errors':'Check health every minute after a release',c.Monitor),logs=checkbox(watchBox,'Confirm that logs are readable',c.Logs);
  const plain=group(form,'Plain settings (not secret)',!!Object.keys(c.Env||{}).length);
  const envText=add('textarea','',plain,'ft-area');envText.rows=4;envText.spellcheck=false;envText.placeholder='LOG_LEVEL=info';envText.setAttribute('aria-label','Plain settings, one NAME=value per line');
  envText.value=Object.entries(c.Env||{}).map(([k,v])=>k+'='+v).join('\n');
  const secretRow=row(plain);button(secretRow,'Open secret values',()=>turn.secretsDialog());
  const cloud=state.Config.Driver==='cloudformation';
  let template=null;
  if(cloud){
   const g=group(form,'CloudFormation template',!!draft?.Template);
   small(g,base.Recipe?.Cloud?.Path?'The repository has its own template, '+base.Recipe.Cloud.Path+'. Leave this empty to use it.':'Leave this empty to use the generated one. It is shown in Files.');
   template=add('textarea','',g,'ft-area');template.rows=12;template.spellcheck=false;template.maxLength=49152;template.value=c.Template||'';template.setAttribute('aria-label','CloudFormation template');
  }
  const docker=group(form,'Dockerfile',!!draft?.Dockerfile);docker.hidden=cloud;
  small(docker,base.Recipe?.Origin==='repository'?'The repository has its own Dockerfile. Leave this empty to use it.':'Leave this empty to use the generated one. It is shown in Files.');
  const dockerfile=add('textarea','',docker,'ft-area');dockerfile.rows=10;dockerfile.spellcheck=false;dockerfile.maxLength=16384;dockerfile.value=c.Dockerfile||'';dockerfile.setAttribute('aria-label','Dockerfile');
  if(base.Recipe?.Dockerfile)button(row(docker),'Start from the generated one',()=>{dockerfile.value=base.Recipe.Dockerfile;});
  const output=field(docker,'Build output folder',c.Output);output.placeholder='dist';
  const advanced=group(form,'Connected tools',!!(c.CI||c.Tasks?.length||c.Tools?.length));
  const grid=add('div','',advanced,'fw-grid');
  const objective=field(grid,'Project goal',c.Objective);
  const ci=field(grid,'Build with',c.CI,[['','Drydock'],['jenkins','Jenkins'],['registered','A registered build server']]);
  const job=field(grid,'Build job name',c.Job);
  const language=field(grid,'Language',c.Language),framework=field(grid,'Framework',c.Framework);
  const opts=row(advanced);
  const dockerTool=checkbox(opts,'Install Docker',c.Docker);
  const tools=(c.Tools||[]).map(id=>[id,checkbox(opts,id,true)]);
  const tasks=taskEditor(advanced,base,c);
  const error=text(form,'','error');error.setAttribute('role','alert');
  const save=add('button','Save and continue',form,'fw-btn primary');save.type='submit';
  form.addEventListener('submit',async e=>{
   e.preventDefault();save.disabled=true;
   const pairs={};
   for(const line of envText.value.split('\n').map(x=>x.trim()).filter(Boolean)){const i=line.indexOf('=');if(i<1){error.textContent='Write plain settings as NAME=value.';save.disabled=false;return;}pairs[line.slice(0,i).trim()]=line.slice(i+1);}
   const words=migrate.value.trim();
   const config={...c,Objective:objective.value.trim(),Goal:goal.value,Environment:env.value.trim(),Language:language.value.trim(),Framework:framework.value.trim(),Tasks:tasks(),Build:build.value.trim(),Component:root.value.trim(),CI:ci.value,Job:job.value.trim(),
    Port:Number(port.value),Health:healthPath.value.trim(),Monitor:monitor.checked,Docker:dockerTool.checked,Logs:logs.checked,
    Kind:kind.value,Expose:expose.value,HostPort:Number(hostPort.value),Domain:domain.value.trim().toLowerCase(),Services:services.filter(([,box])=>box.checked).map(([id])=>id),
    Migrate:words?words.match(/"[^"]*"|'[^']*'|\S+/g).map(x=>x.replace(/^(["'])(.*)\1$/,'$2')):[],Volumes:volumes.value.split(',').map(x=>x.trim()).filter(Boolean),Env:pairs,Template:template?(template.value.trim()?template.value:''):c.Template,Dockerfile:dockerfile.value.trim()?dockerfile.value:'',Output:output.value.trim(),
    Tools:tools.filter(([,box])=>box.checked).map(([id])=>id),Bindings:c.Bindings||{}};
   try{await act('settings',{Config:config},base);modal.close();if(window.innerWidth>850)panel('map');followWorkflowChat();await proceed();}
   catch(err){error.textContent=err.message;}finally{save.disabled=false;}
  });
 }
 async function refreshOperations(){
  const base=state;
  if(!base)return;
  const next=await api('state',{ID:base.ID});
  if(base!==state||next.ID!==selected)return;
  if(next.Seq!==base.Seq)return actionState(next);
  for(const key of ['Capabilities','ExecutionSkills','AnsibleOperations','AnsibleAvailable','JenkinsBuild'])state[key]=next[key];
 }
 async function useTool(id,operation,install=false){
  await ensure();
  if(state.Config.Warehouse)return settings();
  const draft=!install&&workflowToolDraft(state,id,operation);
  if(draft)return settings(draft);
  if(state.Config.Tasks?.length||!install&&state.Capabilities?.some(op=>op.Tool===id)){
   newChat();
   return send('Propose how to include '+id+' in the current tool workflow using connected operations. Keep the current scope. Draft only.');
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
 function showProof(proof){
  const body=dialog('Jenkins build evidence');
  const line=row(body);
  logo(line,'jenkins');
  add('strong',proof.State==='verified'?'Build verified':proof.State==='failed'?'Build failed verification':'Evidence incomplete',line);
  small(body,'Verification skill '+proof.Skill+' · '+new Date(proof.At).toLocaleString());
  const labels={Version:'Controller version',Job:'Job',Result:'Job result',Number:'Build number',Checkout:'Source revision',Passed:'Passing tests',Failed:'Test failures',Artifact:'Artifact digest'};
  const list=add('div','',body,'fw-proof-list');
  for(const c of [...proof.Checks].sort((a,b)=>Number(a.Status==='passed')-Number(b.Status==='passed'))){
   const box=add('div','',list,'fw-proof');
   box.dataset.state=c.Status;
   add('strong',labels[c.ID]||c.ID,box);
   small(box,c.Status==='passed'?'✓ Match':c.Status==='failed'?'Mismatch':'Missing');
   if(c.Status!=='passed')small(box,'Expected '+c.Expected);
   text(box,c.Actual?(c.Status==='passed'?'':'Observed ')+c.Actual:'No observation');
  }
  const evidence=group(body,'Run details');
  text(evidence,'Attempt '+proof.Attempt+'\nPlan '+proof.Plan+'\nSource '+proof.Revision);
  small(evidence,'runs/'+proof.Run+'/skills/'+proof.Step+'-'+proof.Attempt+'.json');
  button(body,'View Jenkins skills',jenkinsSkills);
 }
 async function jenkinsSkills(){
  const body=dialog('Jenkins skills');
  const loading=small(body,'Reading reviewed guidance…');
  let info;
  try{info=await api('jenkins-skills');}catch(err){loading.textContent=err.message;return;}
  if(!body.isConnected||!modal.open)return;
  loading.remove();
  const m=info.Manifest;
  small(body,'Version '+m.Version+' · Reviewed '+m.Reviewed+' · '+m.Compatibility);
  if(info.Warning)text(body,info.Warning,'error');
  if(state?.BuildProof)button(body,'Show proof for this run',()=>showProof(state.BuildProof));
  for(const [name,s] of [['Plan the job',info.Planning],['Verify the build',info.Verification],['Official references',info.References]]){
   const section=group(body,name,name==='Plan the job');
   const content=s.replace(/^---[\s\S]*?\n---\n/,'').trim();
   for(const para of content.split(/\n\n+/)){
    if(para.startsWith('#')){title(section,para.replace(/^#+ /,''));continue;}
    const p=text(section,'');
    let offset=0;
    for(const hit of para.matchAll(/\[([^\]]+)\]\((https:\/\/(?:www\.jenkins\.io|plugins\.jenkins\.io)\/[^)]+)\)/g)){
     p.append(para.slice(offset,hit.index));
     const a=add('a',hit[1],p);a.href=hit[2];a.target='_blank';a.rel='noreferrer noopener';
     offset=hit.index+hit[0].length;
    }
    p.append(para.slice(offset));
   }
  }
  button(body,'Ask about this project',()=>{
   modal.close();promptInput.value='Is this project ready for a Jenkins build? Explain the remaining checks without starting anything.';newChat();
  });
 }
 const views=createWorkflowCards({$,main,refreshOperations,connectionLine,health,recheck,row,button,title,text,small,group,field,date,api,panel,notice,send,get:()=>state,chooseTarget,ssh,connectLocal,settings,renderFiles,renderProjects,renderRail,jenkinsSkills,useTool,renderChat,logo,nextButton});
 const turnContext={row,button,title,text,small,group,field,act,api,notice,get:()=>state,actionState,proceed,settings,send,showReview,chooseSource,chooseTarget,github,attach,dialog,modal,viewFile,newChat,views,health,openApp:null};
 Object.assign(turnContext,{useTarget:target,connectLocal});
 const servers=createWorkflowServers(turnContext);
 turnContext.servers=servers;
 const scripts=createWorkflowScripts({...turnContext,renderChat:()=>renderChat()});
 turnContext.scripts=scripts;
 const turn=createWorkflowTurn(turnContext);
 const service=createWorkflowService(turnContext);
 views.extend({service:body=>service.view(body),secrets:()=>{views.close();turn.secretsDialog();}});
 const toolWorkspace=createToolWorkspace({get:()=>state,button,row,text,small,dialog,modal,views,health,renderChat,newChat});
 if(window.drydockToolView)turnContext.openApp=()=>toolWorkspace.open('app');
 statusWorkspace=createStatusWorkspace({...turnContext,service,serverPanel,panel});
 window.drydockStatus=statusWorkspace;turnContext.openStatus=statusWorkspace.open;
 window.drydockFlow={beginSSH,useSSH,usesSSH:(provider,profile)=>state?.Target?.target===provider&&state.Target.sshScope===profile.Scope&&state.Target.sshAuth===profile.Auth,useTool:id=>useTool(id).catch(err=>notice(err.message)),jenkinsSkills,open:views.open};
 $('open-azure-check').hidden=false;
 $('open-azure-check').addEventListener('click',()=>views.open('azure'));

 async function viewFile(name,label){
  const snapshot=state,result=await api('file',{ID:snapshot.ID,File:name});
  if(selected!==snapshot.ID)return;
  const path=label||name;
  const body=dialog(path.split('/').at(-1));
  body.classList.add('fw-preview-body');
  small(body,path);
  const actions=row(body,'fw-file-actions');
  button(actions,'Copy path',async b=>{await navigator.clipboard.writeText(path);b.textContent='Copied';});
  if(name.startsWith('deploy/')){
   if(state.Review)button(actions,'Back to review',showReview);
   small(body,'Revision '+snapshot.Version+' · '+snapshot.Digest.slice(0,12));
   button(actions,'Edit through settings',()=>settings());
   button(actions,'Review changes',inspectChanges);
  }
  const code=add('pre','',body,'fw-source');code.tabIndex=0;
  code.setAttribute('aria-label','File preview');
  const count=result.Text.split('\n').length;
  if(count<=10000)add('span',Array.from({length:count},(_,i)=>i+1).join('\n'),code,'fw-gutter').setAttribute('aria-hidden','true');
  add('code',result.Text,code);
 }
 function showReview(){
  const base=state,review=base.Review;
  if(!review)return;
  if(new Date(review.Expires)<=new Date()){
   if(base.Config.Warehouse&&review.Kind==='plan')act('dismiss',{Review:review.ID},base).then(()=>notice('The plan review expired. Choose Retry planning.')).catch(err=>notice(err.message));
   else return act(review.Kind==='destroy'?'lab-cleanup':'review',{},base).catch(err=>notice(err.message));
   return;
  }
  const body=dialog(review.Title);
  workflowInfo(body,workflowReviewGuide(state),views.stage());
  text(body,review.Detail);
  small(body,'Revision '+base.Version+' · '+review.Digest.slice(0,12)+' · expires '+date(review.Expires));
  const list=base.Config.Warehouse?group(body,'Review '+base.Deploy.length+' deployment files'):body;
  deployTree(list,base);
  const controls=row(body);
  button(controls,'Dismiss',async()=>{await act('dismiss',{Review:review.ID},base);modal.close();});
  button(controls,'Approve '+({release:'release',build:'build',host:'setup','lab-setup':'lab setup',rehearsal:'rehearsal',destroy:'cleanup',plan:'new plan'}[review.Kind]||'step'),async()=>{
   const opened=views.intent;
   modal.close();await act('approve',{Review:review.ID},base);
   if(selected!==base.ID||opened!==views.intent)return;
   views.finishDecision();
   newChat();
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
 function deployTree(parent,base){
  const entries=workflowFiles({Deploy:base.Deploy});
  mountWorkflowTree(parent,entries,{button,viewFile,expanded:['deploy','deploy/environments','deploy/environments/'+base.Config.Environment]});
 }
 function renderFiles(container){
  const files=container||defaultFiles;
  files.replaceChildren();
  const head=row(files,'fw-explorer-head');
  if(state){
   const name=add('span',state.Name,head,'fw-project-name');
   name.title=state.Name;
   small(head,(state.Files?.length||0)+' source files');
  }else title(head,'Project files');
  const controls=row(files,'fw-file-actions');
  workflowIcon(button(controls,'Attach',()=>attach('reference')),'attach');
  if(!state?.Snapshot){button(controls,'Import ZIP',()=>attach('source'));button(controls,'GitHub',github);}
  if(!state)return;
  if(state.Deploy?.length)workflowIcon(button(controls,'Review changes',inspectChanges),'review');
  const {Folder,SourceShare,References,Files}=state;
  const remove=ref=>{
   const base=state,body=dialog('Remove '+ref.Name+'?');
   text(body,'This also clears the project conversation that may contain text from the reference.');
   button(body,'Remove reference',async()=>{await act('remove-reference',{File:ref.ID},base);modal.close();},'danger');
  };
  const expanded=[Files?.length?'source':'deploy'];
  if(References?.length)expanded.push('references');
  mountWorkflowTree(files,workflowFiles(state),{button,viewFile,remove,expanded,search:true});
  if(Files?.length)small(files,SourceShare?'Filtered source is available to the model.':'Source stays local. The model can see workflow details.');
  const pathBox=group(files,'Local project folder');
  text(pathBox,Folder);
  const actions=row(pathBox,'fw-file-actions');
  button(actions,'Copy path',async b=>{await navigator.clipboard.writeText(Folder);b.textContent='Copied';});
  button(actions,'Verify files',async()=>{await act('refresh');notice('Verified the saved project files.');});
  if(state.Folder)button(actions,'Copy the folder again',()=>addSource(state.Folder).then(()=>proceed()));
  if(state.Remote)button(actions,'Get latest commit',()=>addSource(state.Remote).then(()=>proceed()));
 }
 function renderProjects(container){
  const projects=container||defaultProjects;
  projects.replaceChildren();
  const head=row(projects,'between fw-project-heading');
  small(head,'Recent projects');
  workflowIcon(button(head,'New project',startNew,'primary'),'plus');
  const list=add('div','',projects,'fw-project-list');
  if(!items.length)small(list,'Create a project to save your work here.');
  for(const item of items){
   const b=button(list,'',()=>openProject(item.ID),'fw-project');
   workflowIcon(b,'projects');
   add('span',item.Name,b,'fw-project-name');b.title=item.Name;
   if(item.ID===selected)b.setAttribute('aria-current','true');
   small(b,item.Status+' · '+new Date(item.Updated).toLocaleDateString(undefined,{month:'short',day:'numeric',year:'numeric'}));
  }
  if(state){
   const mem=group(projects,'Project memory',true);
   mem.classList.add('fw-memory');
   if(state.Config.Objective)text(mem,state.Config.Objective);
   for(const d of (state.Decisions||[]).filter(d=>d.Key!=='Objective').slice(-12).reverse()){
    const line=add('div','',mem,'fw-decision');
    add('span',d.Key,line);
    add('span',d.Value==='true'?'Yes':d.Value==='false'?'No':d.Value==='.'?'Project root':d.Value,line);
    small(line,d.Origin);
   }
   if(!state.Decisions?.length)small(mem,'Saved choices appear here.');
   workflowIcon(button(projects,'Clear conversation',()=>{
    const body=dialog('Clear project conversation?');
    text(body,'Deployment settings, decisions, files and run evidence will remain.');
    button(body,'Clear messages',async()=>{views.reset();await act('clear-chat');modal.close();},'danger');
   },'fw-clear'),'trash');
  }
  button(projects,'Open classic workspace',()=>switchMode('classic'),'plain');
 }
 function nextButton(parent){
  if(!state){button(parent,'Add your code',chooseSource,'primary');return;}
  if(state.Active){small(parent,(state.Status==='stopped'?'Stopping after ':'Working on ')+(state.Steps.find(s=>s.ID===state.Active)?.Title||'the app')+'…');return;}
  if(state.Lab?.Closed){small(parent,state.Status==='complete'?'Lab verified and removed':'Lab removed');return;}
  if(labOpen()&&!state.Review&&!state.Lab.RehearsalPlan&&state.Steps.some(s=>s.ID==='plan'&&['unknown','blocked'].includes(s.State))){
   button(parent,'Retry planning',async()=>{await act('lab-replan');showReview();},'primary');return;
  }
  if(state.Ask){
   const label={script:'Review the script',source:'Add your code',target:'Choose where to run',resume:'Resume',approve:'Review and approve',expired:'Refresh the review',suggestion:'See the suggestion',component:'Choose the app',recipe:'See what is missing',settings:'Enter settings',start:'Continue'}[state.Ask.Kind]||'See what happened';
   button(parent,label,()=>{
    if(state.Ask.Kind==='start')return act('review');
    if(state.Ask.Kind==='target')return chooseTarget();
    if(views.active)views.close();
    selectWorkspaceTab('chat');if(window.innerWidth<=850)panel(null);
    const card=main.querySelector('.ft-turn');
    card?.scrollIntoView({block:'center'});card?.querySelector('input,button.primary,button')?.focus({preventScroll:true});
   },'primary');
   return;
  }
  if(state.Config.Warehouse){
   if(state.Review){button(parent,'Review '+(({'lab-setup':'lab setup',destroy:'cleanup'})[state.Review.Kind]||state.Review.Kind),showReview,'primary');return;}
   if(['paused','stopped'].includes(state.Status)){button(parent,'Resume workflow',async()=>{await act('resume');await proceed();},'primary');return;}
   if(!state.Target){button(parent,'Choose server',chooseTarget,'primary');return;}
   if(['restored','unknown','failed'].includes(state.Status)){small(parent,'Review cleanup for '+state.Lab?.ID);return;}
   if(state.Status!=='complete')button(parent,state.Status==='blocked'?'Recheck step':'Review workflow',()=>act('review'),'primary');
   else small(parent,'Workflow complete');
   return;
  }
  if(state.Status==='complete')small(parent,state.Release?'Released to '+state.Release.Environment:'Done');
 }
 function roadmapActions(content,node,tool){
  const {step,kind,current}=node;
  if(state?.BuildProof?.Step===step.ID)button(content,'Show proof',()=>showProof(state.BuildProof),'plain');
  if(tool?.key==='jenkins'&&!state?.Config.Warehouse)button(content,'Jenkins skills',jenkinsSkills,'plain');
  if(kind==='infra'&&state?.Target&&!labOpen()&&!state.Active)button(content,'Change target',chooseTarget,'plain');
  if(kind==='github'&&state?.Snapshot)button(content,'Browse files',()=>views.open('files'),'plain');
  if(kind==='github'&&current&&!state?.Snapshot)button(content,'Import ZIP',()=>attach('source'),'plain');
  if(!state?.Config.Warehouse&&step.ID==='release'&&step.State==='blocked')button(content,'Repeat rehearsal',async()=>{await act('retry-rehearsal');await proceed();},'plain');
  if(current&&!state?.Config.Warehouse&&['host','build'].includes(kind)&&!state?.Active&&!state?.Review&&!['paused','stopped','failed','unknown','restored'].includes(state?.Status))button(content,'Choose tools',()=>views.open('tools'),'plain');
  if(node.access&&!state?.Active&&node.task)button(content,'Connections',()=>views.open('connectors'),'plain');
  if(!node.done&&['failed','unknown','restored','blocked'].includes(node.status))button(content,'Troubleshoot',()=>views.open('errors'),'plain');
 }
 function renderRail(container,selection=railSelection){
  const rail=container||defaultRail;
  const scroll=rail.querySelector('.fw-map-scroll')?.scrollTop||0;
  const planOpen=rail.querySelector('.fw-plan-files')?.open;
  rail.replaceChildren();
  const head=row(rail,'between fw-map-header');
  const heading=title(head,state?.Name||'Deployment');heading.title=heading.textContent;
  const options=row(head);
  if(!container)button(options,'In chat',()=>views.open('progress'),'plain').setAttribute('aria-label','Open roadmap in chat');
  button(options,'Settings',()=>settings());
  const meter=row(rail,'fw-map-meter');
  const content=container||add('div','',rail,'fw-map-scroll');
  if(!container&&state&&!state.Snapshot&&scripts.list(content,state)){
   meter.remove();connectionLine(rail,true);
   const actions=row(rail,'fw-controls');
   if(state.Ask?.Kind==='script')nextButton(actions);
   button(actions,'Deploy an app',github);
   return;
  }
  const steps=drawWorkflowRoadmap(content,state,{selection,inline:!!container,action:roadmapActions,row,small,button});
  const done=steps.filter(n=>n.step.State==='verified').length;
  const progress=add('progress','',meter);progress.max=steps.length;progress.value=done;progress.setAttribute('aria-label','Verified workflow tasks');
  small(meter,done+' of '+steps.length+' verified'+(container&&state?.Version?' · Revision '+state.Version:''));
  if(state?.Deploy?.length){
   const plan=group(content,'Deployment files · '+state.Deploy.length,!!planOpen);
   plan.classList.add('fw-plan-files');deployTree(plan,state);
  }
  if(!container)content.scrollTop=scroll;
  connectionLine(rail,true);
  const actions=row(rail,'fw-controls');
  if(steps.find(n=>n.current)?.kind==='infra'&&!state?.Target&&!['paused','stopped'].includes(state?.Status)){
   button(actions,'Choose server',chooseTarget,'primary');
  }else nextButton(actions);
  if(canDraftTools(state)&&!state.Config.Driver&&!workflowPendingDraft(state))button(actions,'Draft with tools',draftTools);
  if(labOpen()&&!state.Active&&state.Review?.Kind!=='destroy')button(actions,'Clean up lab',()=>act('lab-cleanup'),'danger');
  if(state&&!state.Lab?.Closed&&!['stopped','paused','complete','failed','unknown','restored'].includes(state.Status))button(actions,'Pause',()=>act('pause'));
  if(state&&!state.Lab?.Closed&&state.Status!=='stopped'&&(state.Preview||state.Active||state.Status==='paused'))button(actions,state.Active&&labOpen()?'Stop after step':'Stop',()=>act('stop'),'danger');
 }
 function welcome(){
  const box=add('section','',main,'fw-welcome');
  add('h1','What needs doing?',box);
  text(box,'Say it in your own words. I write the scripts, playbooks and config, show them to you, and run them on your server when you approve. Paste a link to your code and I build, test and release it too.');
  const ideas=add('div','',box,'fw-ideas');
  for(const idea of ['Look over my server and tell me what needs attention','Set up nginx with HTTPS in front of my app','Run Grafana and Prometheus with Docker Compose','Write an Ansible playbook that hardens SSH'])button(ideas,idea,()=>{promptInput.value=idea;newChat();},'fw-idea');
  const actions=add('div','',box,'fw-starters');
  for(const [name,desc,fn,icon] of [
   ['Git repository','GitHub, GitLab or any Git server, public or private',github,'github'],
   ['Folder or ZIP','Code on this computer',()=>{
    const body=dialog('Code on this computer');const c=add('div','',body,'fw-choice-list');
    small(button(c,'Folder',()=>chooseSource('folder'),'fw-choice'),'Copy a project folder as it is now.');
    small(button(c,'ZIP file',()=>{modal.close();attach('source');},'fw-choice'),'Import an archive up to 64 MB.');
   },'files'],
   ['Connect a server','Any Linux machine over SSH',chooseTarget,'ssh'],
   ['Connect a model','Get explanations and fixes in chat',()=>panel('models'),'tools']
  ]){
   const b=button(actions,name,fn,'fw-starter');
   workflowIcon(b,icon);small(b,desc);
  }
  const links=row(box);
  button(links,'Cloud accounts',()=>views.open('cloud'),'plain');
  button(links,'Tools and skills',()=>views.open('tools'),'plain');
  button(links,'Try the sample lab',warehouse,'plain');
  small(box,'Nothing changes on a server until you approve it.');
 }
 function sourceSummary(){
  if(!state.Snapshot&&!state.Target&&!state.Config.Warehouse)return;
  const box=add('section','',main,'fw-summary ft-summary');
  const head=row(box,'between');
  add('strong',state.Name,head);
  if(state.Snapshot)small(head,(state.Repo?'commit ':'copy ')+state.Revision.slice(0,7)+' · '+state.Files.length+' files');
  const kinds={function:'Lambda function',stack:'CloudFormation stack',service:'Web app or API',static:'Static website',worker:'Background worker',job:'One-time job',artifact:'Desktop app, CLI or library'};
  const r=state.Recipe,facts=[];
  if(r)facts.push(kinds[r.Kind]);
  if(state.Config.Framework||state.Config.Language||state.Config.Build)facts.push(state.Config.Framework||state.Config.Language||({node:'Node.js',python:'Python',go:'Go',maven:'Java',gradle:'Java',dotnet:'.NET',ruby:'Ruby',php:'PHP',rust:'Rust',static:'HTML',docker:'Docker'})[state.Config.Build]||state.Config.Build);
  if(state.Config.Component&&state.Config.Component!=='.')facts.push('in '+state.Config.Component);
  if(r?.Port&&!r.Cloud)facts.push('port '+r.Port);
  if(state.Config.Services?.length)facts.push('with '+state.Config.Services.join(', '));
  if(state.Target)facts.push('on '+(({local:'this computer',server:'your Linux server',aws:'your AWS server',azure:'your Azure server','aws-account':'your AWS account'})[state.Target.target]||'the server'));
  if(facts.length)text(box,facts.join(' · '));
  service.environments(box);
  if(state.Config.Warehouse)small(box,state.Lab?.Closed?'Disposable environment removed':'Private lab · Terraform supplies credentials · automatic cleanup after the drill');
  const actions=row(box);
  if(state.WarehouseAvailable&&!state.Config.Warehouse)button(actions,'Use warehouse lab',warehouse);
  if(state.Snapshot)button(actions,'Files',()=>views.open('files'),'plain');
  button(actions,'Settings',()=>settings(),'plain');
  if(state.Config.Driver)button(actions,'Secret values'+(state.SecretNames?.length?' · '+state.SecretNames.length:''),()=>turn.secretsDialog(),'plain');
  if(state.Autopilot)button(actions,'Builds run without asking · Change',()=>act('autopilot',{Kind:''}),'plain');
  for(const {tool,port} of verifiedDashboards(state))button(actions,'View '+tool+' · '+port,()=>toolWorkspace.open('custom',false,false,port),'plain');
  if(state.Preview&&/^http:\/\/127\.0\.0\.1:\d+\/drydock-static-preview\/[a-f0-9]{32}\/$/.test(state.Preview)){
   const a=add('a','Open preview ↗',actions,'fw-btn primary');
   a.href=state.Preview;a.target='_blank';a.rel='noopener noreferrer';
  }
 }
 function turnCard(t){
  const card=add('div','',main,'fw-turn');
  if(!t.Automatic&&!t.Guidance)showMessage(card,'user',t.User,{follow:false});
  const reply=showMessage(card,'assistant',t.Reply||(t.Status==='thinking'?'Reading your project…':'The reply was interrupted.'),{follow:false});
  if(t.Status==='thinking')reply.classList.add('fw-thinking');
  if(t===state.Turns.at(-1)&&!state.Active)scripts.snippets(card,t.Reply);
  const actions=row(card,'fw-reply-actions');
  if(t.Metrics||t.Sources?.length){
   const detail=group(card,(t.Sources?.length?'Read '+t.Sources.length+(t.Sources.length===1?' file':' files'):'Details')+(t.Metrics?' · '+(t.Metrics.elapsedMs/1000).toFixed(1)+'s':''));
   actions.before(detail);
   small(detail,t.ContextMode+' · '+t.Included+' of '+t.Eligible+' text sections'+(t.Revision?' · '+t.Revision.slice(0,12):''));
   const counts=t.Metrics?.tokens;
   if(counts)small(detail,'Input '+(counts.input??'—')+' · Output '+(counts.output??'—')+' tokens');
   for(const s of t.Sources||[])small(detail,s);
   if(t.Skill)button(detail,t.Skill,jenkinsSkills,'plain');
   for(const tool of t.Skills||[])button(detail,tool+' skill',()=>views.open('tools',{tool}),'plain');
  }
  if(t.Revision!==state.Revision){small(card,'Earlier source revision · '+(t.Revision.slice(0,12)||'before import'));return;}
  if(t.Status==='unavailable'||t.Status==='interrupted'){
   button(actions,'Models',()=>panel('models'));button(actions,'Retry',()=>t.Guidance?send('',t.Guidance):send(t.User));
  }
  if(t===state.Turns.at(-1)&&t.Status==='answered'&&!t.Draft&&t.Version===state.Version){
   for(const s of t.Suggestions||[]){
    const choice=button(actions,s,()=>{
     const intent=workflowIntent(s);
     if(intent&&!intent.check&&!intent.probe&&['next','progress','logs','review','errors','files','help'].includes(intent.view))return send(s);
     promptInput.value=s;newChat();
    },'fw-suggestion');
    small(choice,workflowSuggestionHelp(s));
   }
  }
 }
 // One line per step. The commands and their output stay one click away, and
 // the running step shows its latest output without being asked.
 function operation(card){
  const step=state.Steps.find(s=>s.ID===card.step);
  const live=state.Run===card.run&&step?.Attempt===card.attempt;
  // A step that only waits for approval is already on the card below.
  if(live&&step.State==='review'&&!card.lines.some(e=>e.Kind==='command'))return;
  const section=add('section','',main,'fw-run ft-run');section.dataset.key=card.key;
  const running=live&&state.Active===card.step;
  const last=card.lines.findLast(e=>e.Kind==='step')||card.lines.at(-1);
  const result=running?'running':live?step.State:last.State||'';
  section.dataset.state=result||'';
  const head=row(section,'ft-run-head');
  const dot=add('span','',head,'ft-dot');dot.setAttribute('aria-hidden','true');
  add('strong',last.Title||step?.Title||({plan:'Preview changes',host:'Server setup',build:'Build',rehearsal:'Rehearsal',release:'Release',service:'App',monitor:'Monitoring',logs:'Logs'})[card.step]||card.step,head);
  const note=[card.repeat>1?card.repeat+' attempts':'',date(card.at)].filter(Boolean).join(' · ');
  small(head,note);
  // The card below already explains the current problem.
  if(running||!live||state.Ask?.Text!==last.Text)text(section,running?(card.lines.findLast(e=>e.Kind==='command')?.Text.split('\n')[0]||last.Text):last.Text);
  if(state.Run===card.run&&state.BuildProof?.Step===card.step&&live)button(section,'Show proof',()=>showProof(state.BuildProof),'plain');
  const detail=card.lines.filter(e=>['command','output','running','result'].includes(e.Kind));
  if(running){
   const box=add('pre','',section,'ft-terminal');
   for(const e of detail.slice(-6))add('span',(e.Kind==='command'?'$ ':'')+e.Text+'\n',box).dataset.kind=e.Kind;
   requestAnimationFrame(()=>{box.scrollTop=box.scrollHeight;});
  }else if(detail.length){
   const commands=detail.filter(e=>e.Kind==='command').length;
   const log=group(section,commands?commands+(commands===1?' command':' commands')+' and output':'Details');
   const box=add('pre','',log,'ft-terminal');
   for(const e of detail)add('span',(e.Kind==='command'?'$ ':'')+e.Text+'\n',box).dataset.kind=e.Kind;
   if(live&&['build','rehearsal','release'].includes(card.step)&&state.Config.Driver&&(card.step!=='rehearsal'||state.Config.Driver==='container'))button(log,'Open the full log',()=>viewFile('log/'+card.step,card.step+'.log'),'plain');
  }
 }
 let seenTurn='',followUntil=0;
 // Saved servers and file lists arrive after the card. Keep all of it in view.
 const turnGrowth=new ResizeObserver(()=>{if(performance.now()<followUntil)followWorkflowChat();});
 function renderChat(){
  const follow=Math.abs(thread.scrollTop-chatRegionEnd(thread,main))<90;
  const hints=new Set([...main.querySelectorAll('.fw-run .fw-info[open]')].map(x=>x.closest('.fw-run').dataset.key));
  const opened=new Map([...main.querySelectorAll('.fw-run>.fw-group[open]')].map(x=>{
   const out=x.lastElementChild;
   return [x.parentElement.dataset.key,out.scrollHeight-out.scrollTop-out.clientHeight<32?Infinity:out.scrollTop];
  }));
  const old=thread.scrollTop;
  main.replaceChildren();
  if(!state||!state.Version&&!state.Turns?.length){if(!views.active)welcome();}
  else{
   sourceSummary();
   const cards=[...(state.Turns||[]).map(t=>({at:t.At,turn:t})),...(state.Scripts||[]).map(s=>({at:s.Started||s.At,script:s})),...views.history()];
   let active=null;
   for(const e of state.Events||[]){
    if(e.Kind==='step'||e.Step==='service'){
     const attempt=e.Step==='service'?0:e.Attempt;
     const last=cards.findLast(c=>c.lines);
     if(last&&last.run===e.Run&&last.step===e.Step&&last.attempt===attempt){last.lines.push(e);active=last;}
     else cards.push(active={at:e.At,key:e.Seq+'',run:e.Run,step:e.Step,attempt,tool:e.Tool,lines:[e]});
    }else if(active&&active.run===e.Run&&active.step===e.Step&&active.attempt===e.Attempt){active.lines.push(e);}
    else if(e.Kind==='notice'||e.Kind==='source'||e.Kind==='control')cards.push({at:e.At,note:e.Text});
   }
   cards.sort((a,b)=>a.at.localeCompare(b.at));
   const shown=[];
   for(const card of cards){
    // Asking for the same check again is one story, not five cards.
    const before=shown.at(-1),text=c=>c.lines.findLast(e=>e.Kind==='step')?.Text;
    if(card.lines&&before?.lines&&before.step===card.step&&card.step!=='service'&&text(before)===text(card)){card.repeat=(before.repeat||1)+1;shown[shown.length-1]=card;}
    else shown.push(card);
   }
   for(const card of shown){
    if(card.turn)turnCard(card.turn);else if(card.script)scripts.result(main,card.script);else if(card.lines)operation(card);else if(card.check)main.append(card.check);else small(main,card.note).classList.add('ft-event');
   }
   if(state.Preview){
    const links=row(main);
    const a=main.querySelector('.fw-summary a');
    if(a)links.append(a.cloneNode(true));
    button(links,'Stop preview',()=>act('stop'));
   }
   if(state.Config.Warehouse&&state.Review){
    const box=add('div','',main,'fw-summary');
    const head=row(box);add('strong',state.Review.Title,head);workflowInfo(head,workflowReviewGuide(state),views.stage());text(box,state.Review.Detail);
    const controls=row(box);nextButton(controls);button(controls,'View files',()=>views.open('files'));
   }
   service.strip(main);
   turn.privacy(main);
   turnWatch.disconnect();
   const card=pending?null:turn.render(main);
   turnGrowth.disconnect();
   if(card){turnWatch.observe(card);turnGrowth.observe(card);}else turnCardShown=null;
  }
  if(pending)text(main,pending,'fw-thinking');
  views.refresh();
  renderTarget();
  if(!message.hidden&&!modal.open)main.append(message);
  for(const hint of main.querySelectorAll('.fw-run .fw-info'))if(hints.has(hint.closest('.fw-run').dataset.key))hint.open=true;
  for(const d of main.querySelectorAll('.fw-run>.fw-group')){
   const key=d.parentElement.dataset.key;
   if(opened.has(key)){d.open=true;d.lastElementChild.scrollTop=Math.min(opened.get(key),d.lastElementChild.scrollHeight);}
  }
  // The page must not jump while someone fills a form in.
  const ask=main.querySelector('.ft-turn'),key=ask?ask.dataset.kind+ask.getAttribute('aria-label'):'';
  if(follow&&!(longTurn()&&key===seenTurn)){followUntil=performance.now()+1500;followWorkflowChat();}
  else thread.scrollTop=old;
  seenTurn=key;
 }
 function render(full=false){
  projectMenu.textContent=projectName(state)||'Projects';projectMenu.title=state?.Name?state.Name+' · Show projects':'Show projects';
  updateApproval();renderRail();renderChat();
  if(state){const item=items.find(p=>p.ID===state.ID);if(item&&item.Status!==state.Status){item.Status=state.Status;renderProjects();}}
  if(full){renderProjects();renderFiles();}
 }
 workflowIcon(button(composer,'Attach',()=>{
  if(state?.Snapshot)return attach('reference');
  const body=dialog('Add to this project');
  const choices=row(body,'fw-choice-list');
  for(const [kind,name,help] of [['source','Project ZIP','Analyze and deploy the code in this archive.'],['reference','Reference file','Use a document to guide the plan.']]){
   const option=button(choices,name,()=>{modal.close();attach(kind);},'fw-choice');
   small(option,help);
  }
 }),'attach');
 for(const [view,label] of [['progress','Roadmap'],['logs','Logs'],['terminal','Terminal'],['connections','Connections'],['settings','Settings']]){
  const btn=button(composer,label,()=>views.open(view),'fw-shortcut fw-shortcut-'+view);btn.title=label;btn.setAttribute('aria-label',label);
  workflowIcon(btn,view);
 }
 const toggle=button(document.querySelector('.workbench-top-actions'),'',()=>views.theme(document.documentElement.dataset.theme==='dark'?'light':'dark'),'fw-theme');
 toggle.setAttribute('aria-label','Switch light or dark theme');toggle.title='Switch theme';
 workflowIcon(toggle,'light');workflowIcon(toggle,'dark');toggle.parentElement.prepend(toggle);
 promptInput.placeholder='Ask for anything, paste a link, or type $ and a command';
 async function start(){
  render(true);
  void api('skills').then(data=>{if(data.Warning)notice(data.Warning);}).catch(()=>notice('The skill library could not load. Open Tools & skills to retry.'));
  await refreshList();
  const saved=localStorage.getItem(key);
  if(saved&&items.some(p=>p.ID===saved))await openProject(saved);
  else panel(null);
 }
 start().catch(err=>notice(err.message));
})();
