'use strict';
const titleProject=document.getElementById('project-title'), stagesProject=document.getElementById('project-stages');
const listTools=document.getElementById('tool-list');
const deleteProject=document.getElementById('delete-project');
const deleteDialog=document.getElementById('project-delete-dialog');
const deleteCancel=document.getElementById('cancel-project-delete');
const deleteConfirm=document.getElementById('confirm-project-delete');
const deleteError=document.getElementById('project-delete-error');
let deleteSnapshot=null, deleteDraftSnapshot=null, inactiveForget=null, deleteTrigger=null;
deleteProject.addEventListener('click',()=>{
 if(deleteProject.hidden||deleteDialog.open)return;
 inactiveForget=null;
 deleteTrigger=document.activeElement;
 document.getElementById('project-delete-scope').textContent='Remove this workspace plan and its saved deployment drafts from Drydock. The GitHub repository, source copies, and server are not changed.';
 try{deleteSnapshot=localStorage.getItem(stateKey);deleteDraftSnapshot=draftDeleteSnapshot();}
 catch(_){return;}
 document.getElementById('project-delete-title').textContent=project.repo?'Delete '+project.repo+'?':'Delete this project?';
 deleteError.hidden=true;deleteConfirm.disabled=false;
 deleteDialog.showModal();deleteCancel.focus();
});
deleteCancel.addEventListener('click',()=>deleteDialog.close());
deleteDialog.addEventListener('close',()=>{
 const trigger=deleteTrigger;deleteTrigger=null;
 if(trigger?.isConnected&&!trigger.hidden)trigger.focus();
 else document.getElementById('new-project').focus();
});
deleteConfirm.addEventListener('click',()=>{
 if(!deleteDialog.open||deleteConfirm.disabled)return;
 deleteConfirm.disabled=true;
 try{
  if(inactiveForget){
   const selected=inactiveForget;inactiveForget=null;
   const current=readRecentProjects().find(entry=>workspaceID(entry)===workspaceID(selected));
   if(!current||current.planSession!==selected.planSession)throw Error('The saved project changed. Reopen Projects before trying again.');
   writeRecentProjects(readRecentProjects().filter(entry=>workspaceID(entry)!==workspaceID(selected)));
   forgetPlanSession(selected.planSession);
   setProjectFavorite(workspaceID(selected),false);
   deleteDialog.close();renderRecentProjects();return;
  }
  if(localStorage.getItem(stateKey)!==deleteSnapshot){
   deleteError.textContent='The saved project changed while this card was open. Close this card and verify the project before retrying.';
   deleteError.hidden=false;return;
  }
  const remaining=readRecentProjects().filter(entry=>workspaceID(entry)!==workspaceID(project));
  removeDraftScope(deleteDraftSnapshot);
  forgetPlanSession(project.planSession);
  if(!project.planSession&&deleteDraftSnapshot?.key){
   const key='drydock.pipeline.v1:'+deleteDraftSnapshot.key;
   localStorage.removeItem(key);localStorage.removeItem(key+':sequence');
  }
  writeRecentProjects(remaining);
  setProjectFavorite(workspaceID(project),false);
  localStorage.removeItem(stateKey);
 }catch(error){
  deleteError.textContent=error.message||'Drydock couldn’t clear the saved project.';
  deleteError.hidden=false;return;
 }
 // Reopen the blank workspace, discarding this tab's pending chat and project state.
 document.dispatchEvent(new Event('drydock:workspace-reset'));
 window.location.replace(window.location.pathname+window.location.search);
});
const stateKey='drydock.project.v1';
const recentKey='drydock.projects.v1';
const savedArchiveKey='drydock.saved-archive.v1';
const recentArchivesKey='drydock.recent-archives.v1';
const favoritesKey='drydock.project-favorites.v1';
const validArchiveSlot=id=>typeof id==='string'&&/^project-[0-9]{1,16}$/.test(id);
const recentList=document.getElementById('recent-projects');
const switchNote=document.getElementById('project-switch-note');
const savedProjectsStarter=document.getElementById('starter-saved-projects');
savedProjectsStarter.addEventListener('click',()=>{
 document.dispatchEvent(new CustomEvent('drydock:panel',{detail:'project'}));
 document.querySelector('[data-panel-toggle=project]').focus({preventScroll:true});
});
const safeName=/^[A-Za-z0-9][A-Za-z0-9_.-]{0,99}\/[A-Za-z0-9][A-Za-z0-9_.-]{0,99}$/;
const archiveID=/^zip:[a-f0-9]{64}$/;
function projectSourceLabel(){return project.facts?.ArchiveName||project.repo;}
const planSessionPattern=/^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/;
const project={target:'',repo:'',probe:null,pending:false,repoFresh:false,draft:false,method:'',facts:null,dockerPreflight:null,planSession:crypto.randomUUID()};
function forgetPlanSession(session){
 if(!planSessionPattern.test(session||''))return;
 for(let i=localStorage.length-1;i>=0;i--){
  const key=localStorage.key(i);
  if(key?.startsWith('drydock.pipeline.v1:'+session+':')||key?.startsWith('drydock.milestones.v1:'+session+':'))localStorage.removeItem(key);
 }
}
function workspaceSelection(value){
 if(!value||typeof value!=='object')return null;
 const target=Object.hasOwn(targetNames,value.target)?value.target:'';
 const repo=typeof value.repo==='string'&&safeName.test(value.repo)?value.repo:'';
 return target||repo?{target,repo,planSession:planSessionPattern.test(value.planSession||'')?value.planSession:''}:null;
}
function workspaceID(value){return JSON.stringify([value.target,value.repo.toLowerCase()]);}
function readRecentProjects(){
 try{
  const items=JSON.parse(localStorage.getItem(recentKey)||'[]');
  return Array.isArray(items)?items.slice(0,24).map(workspaceSelection).filter(entry=>entry?.repo):[];
 }catch(_){return [];}
}
function writeRecentProjects(entries){
 try{localStorage.setItem(recentKey,JSON.stringify(entries.slice(0,24)));}catch(_){}
}
function readRecentArchives(){
 try{
  const items=JSON.parse(localStorage.getItem(recentArchivesKey)||'[]');
  return Array.isArray(items)?items.slice(0,32).filter(item=>validArchiveSlot(item?.id)&&typeof item?.name==='string'&&item.name.length&&item.name.length<=120):[];
 }catch(_){return [];}
}
function rememberArchive(id,name){
 if(!validArchiveSlot(id))return;
 try{localStorage.setItem(recentArchivesKey,JSON.stringify([{id,name},...readRecentArchives().filter(item=>item.id!==id)].slice(0,32)));}catch(_){}
}
function forgetSavedArchive(id){
 setProjectFavorite('archive:'+id,false);
 try{localStorage.setItem(recentArchivesKey,JSON.stringify(readRecentArchives().filter(item=>item.id!==id)));}catch(_){}
}
function localStorageReadable(key){try{return Array.isArray(JSON.parse(localStorage.getItem(key)||'null'));}catch(_){return false;}}
function loadProject(){
 try{
  const active=workspaceSelection(JSON.parse(localStorage.getItem(stateKey)||'null'));
  if(active)Object.assign(project,active);
 }catch(_){}
}
function saveProject(){
 if(archiveID.test(project.repo))return; // ZIP sources are local to this session.
 const active=workspaceSelection(project);
 if(!active)return;
 try{localStorage.setItem(stateKey,JSON.stringify(active));}catch(_){}
 if(!active.repo)return; // Checking a target is not a project or a deployment.
 const entries=readRecentProjects();
 if(workspaceID(entries[0]??{repo:'',target:''})!==workspaceID(active)||entries[0]?.planSession!==active.planSession)
  writeRecentProjects([active,...entries.filter(entry=>workspaceID(entry)!==workspaceID(active))]);
}
function switchWorkspace(entry){
 if(hasUnsavedDrafts()){
  switchNote.textContent='Save your open draft edits before switching workspaces.';
  switchNote.hidden=false;return;
 }
 try{
  localStorage.removeItem(savedArchiveKey);
  if(entry)localStorage.setItem(stateKey,JSON.stringify(entry));
  else localStorage.removeItem(stateKey);
 }catch(_){switchNote.textContent='Could not switch workspaces.';switchNote.hidden=false;return;}
 document.dispatchEvent(new Event('drydock:workspace-reset'));
 window.location.replace(window.location.pathname+window.location.search);
}
document.getElementById('project-start-chat').addEventListener('click',()=>{
 selectWorkspaceTab('chat');promptInput.focus();
});
document.getElementById('new-project').addEventListener('click',()=>switchWorkspace(null));
function projectFavorites(){
 try{
  const rows=JSON.parse(localStorage.getItem(favoritesKey)||'[]');
  return new Set(Array.isArray(rows)?rows.filter(x=>typeof x==='string'&&x.length<=260).slice(0,56):[]);
 }catch(_){return new Set();}
}
function setProjectFavorite(id,selected){
 const favorites=projectFavorites();
 if(selected)favorites.add(id);else favorites.delete(id);
 try{localStorage.setItem(favoritesKey,JSON.stringify([...favorites].slice(-56)));}catch(_){return false;}
 return true;
}
function projectRowIcon(parent,kind){
 const svg=document.createElementNS('http://www.w3.org/2000/svg','svg');
 svg.setAttribute('viewBox','0 0 24 24');svg.setAttribute('aria-hidden','true');
 const path=document.createElementNS('http://www.w3.org/2000/svg','path');
 path.setAttribute('d',kind==='favorite'?'m12 3 2.7 5.5 6.1.9-4.4 4.3 1 6.1-5.4-2.9-5.4 2.9 1-6.1-4.4-4.3 6.1-.9z':'M4 7h16m-10-3h4m4 3-1 13H7L6 7m4 4v5m4-5v5');
 svg.append(path);parent.append(svg);
}
function addProjectFavorite(parent,id,label,favorites){
 const pressed=favorites.has(id);
 parent.dataset.favorite=pressed?'yes':'no';
 const button=add('button','',parent,'project-row-action project-saved-favorite');
 button.type='button';button.dataset.favoriteKey=id;
 button.setAttribute('aria-label','Favorite '+label);
 button.setAttribute('aria-pressed',String(pressed));
 button.title=pressed?'Remove from favorites':'Add to favorites';
 projectRowIcon(button,'favorite');
 button.addEventListener('click',()=>{
  if(!setProjectFavorite(id,!pressed)){switchNote.textContent='Could not save the favorite.';switchNote.hidden=false;return;}
  renderRecentProjects();
  [...recentList.querySelectorAll('.project-saved-favorite')].find(x=>x.dataset.favoriteKey===id)?.focus();
 });
}
function renderRecentProjects(){
 recentList.replaceChildren();
 const entries=readRecentProjects(), archives=readRecentArchives(), favorites=projectFavorites();
 savedProjectsStarter.hidden=!entries.length&&!archives.length;
 if(!entries.length&&!archives.length){
  const empty=add('li','',recentList,'project-saved-empty');
  add('strong','No saved projects yet',empty);
  add('span','Import a ZIP or share a GitHub link to save a project here.',empty);
  return;
 }
 for(const archive of archives){
  const row=add('li','',recentList,'project-saved-row project-saved-archive');
  const button=add('button','',row,'project-choice');
  button.type='button';
  if(project.facts?.ImportID===archive.id)button.setAttribute('aria-current','true');
  add('strong',archive.name,button);
  add('small','Local ZIP project',button);
  addProjectFavorite(row,'archive:'+archive.id,archive.name,favorites);
  button.addEventListener('click',()=>{
   if(hasUnsavedDrafts()){
    switchNote.textContent='Save your open draft edits before switching projects.';switchNote.hidden=false;return;
   }
   document.dispatchEvent(new CustomEvent('drydock:restore-archive',{detail:archive.id}));
  });
 }
 for(const entry of entries){
  const li=add('li','',recentList,'project-saved-row');
  const button=add('button','',li,'project-choice');
  button.type='button';
  const selected=workspaceID(entry)===workspaceID(project);
  if(selected)button.setAttribute('aria-current','true');
  add('strong',entry.repo,button);
  add('small',targetNames[entry.target]||'No target selected',button);
  button.addEventListener('click',()=>{if(!selected)switchWorkspace(entry);});
  addProjectFavorite(li,workspaceID(entry),entry.repo,favorites);
  const forget=add('button','',li,'project-row-action project-saved-remove');
  forget.title=selected?'Delete project…':'Forget saved project…';
  projectRowIcon(forget,'trash');
  forget.type='button';forget.setAttribute('aria-label',(selected?'Delete ':'Forget ')+entry.repo);
  forget.addEventListener('click',()=>{
   if(selected){deleteProject.click();return;}
   if(deleteDialog.open)return;
   inactiveForget=entry;deleteTrigger=forget;
   document.getElementById('project-delete-title').textContent='Forget '+entry.repo+'?';
   document.getElementById('project-delete-scope').textContent='Remove this saved project entry and its plan. Local source copies, drafts, and the server are not changed.';
   deleteError.hidden=true;deleteConfirm.disabled=false;deleteDialog.showModal();deleteCancel.focus();
  });
 }
 const rows=[...recentList.children];
 rows.sort((a,b)=>Number(b.dataset.favorite==='yes')-Number(a.dataset.favorite==='yes'));
 if(rows.some((row,i)=>row!==recentList.children[i]))recentList.append(...rows);
}
document.getElementById('project-clear-memory').addEventListener('click',()=>{
 if(!project.repo||!window.confirm('Start a blank plan for '+project.repo+'? Source files, drafts, and the server are not changed.'))return;
 project.planSession=crypto.randomUUID();
 saveProject();renderProject();
 document.dispatchEvent(new Event('drydock:plan-memory-changed'));
});
function renderProject(){
 renderRecentProjects();
 titleProject.textContent=projectSourceLabel()||'Deployment plan';
 const named=!!project.repo;
 document.getElementById('project-active').hidden=!named;
 document.getElementById('project-empty').hidden=named;
 deleteProject.hidden=!named||archiveID.test(project.repo);
 if(window.drydockWorkflow)window.drydockWorkflow.render();
}
const toolsCatalog={
 docker:['Docker & Compose','◫','Container runtime for this deployment.'],
 python3:['Python','Py','Python runtime.'],node:['Node.js','JS','JavaScript and TypeScript runtime.'],
 go:['Go','Go','Go compiler and toolchain.'],Rscript:['R','R','R runtime for scripts and packages.'],
 cc:['C compiler','C','C compiler toolchain.'],'c++':['C++ compiler','C+','C++ compiler toolchain.'],
 make:['Make','M','Builds the repository’s Makefile.'],cmake:['CMake','CM','Build configuration for C and C++.'],
 java:['Java','J','Java runtime.'],cargo:['Rust / Cargo','Rs','Rust build tooling.'],dotnet:['.NET','N','Microsoft .NET toolchain.'],
 ruby:['Ruby','Rb','Ruby runtime.'],php:['PHP CLI','PHP','PHP runtime.']
};
function toolObservation(id){
 const r=project.probe;
 if(project.pending)return 'Checking…';
 if(!r?.reachable)return 'Target not verified';
 if(id==='docker'){
  if(r.dockerVersion&&r.composeVersion)return 'Installed · Docker '+r.dockerVersion+' · Compose '+r.composeVersion+(r.dockerService?' · service '+r.dockerService:' · daemon not checked');
  if(r.tools?.docker)return 'Docker CLI found · Compose not verified';
 }
 return r.tools?.[id]?'Found on server':'Not detected on server';
}
function relevantTools(){
 if(project.method==='docker')return ['docker'];
 if(project.method==='native')return (project.facts?.NativeTools||[]).filter(id=>Object.hasOwn(toolsCatalog,id)&&id!=='docker');
 return [];
}
function showTool(id){
 if(window.drydockWorkflow?.block('tools'))return;
 const tool=toolsCatalog[id];if(!tool)return;
 selectWorkspaceTab('chat');
 const status=toolObservation(id), verified=project.probe?.reachable&&!project.pending;
 if(id==='docker'&&verified&&!project.probe.tools?.docker){showDockerReview();return;}
 const card=showMessage(thread,'assistant','Target tools · '+tool[0]);
 add('p',status,card);
 if(id==='docker'&&verified&&project.probe.dockerVersion&&project.probe.composeVersion)
  add('small','Docker and Compose are already installed. No install was requested.',card,'muted');
 else if(!verified) add('small','Check the selected server before preparing an install.',card,'muted');
 else add('small','No validated installer for this tool is connected. Nothing was downloaded or installed.',card,'muted');
 if(id==='docker')appendDockerPreflight(card);
 else {const review=add('button','Review '+tool[0]+' integration',card,'rail-action');review.type='button';review.addEventListener('click',()=>document.dispatchEvent(new CustomEvent('drydock:integration',{detail:id})));}
 if(project.target){
  const b=add('button','Recheck target tools',card,'rail-action');
  b.type='button';b.addEventListener('click',()=>checkTarget(project.target));
 }else suggestTargets(card,'');
 card.scrollIntoView({block:'nearest'});
}
function dockerReviewLabel(){return ['aws','azure'].includes(project.target)?'Prepare Docker install review':'View Docker setup limits';}
function renderTools(){
 listTools.replaceChildren();
 const relevant=relevantTools();
 if(!relevant.length){
  add('p',project.method==='native'?'No native runtime confirmed. Review the repository’s build instructions.':'Choose a deployment method to see its tools.',listTools,'muted');
  return;
 }
 for(const id of relevant){
  const tool=toolsCatalog[id],item=add('article','',listTools,'catalog-card');
  const icon=add('span',tool[1],item,'catalog-icon');icon.setAttribute('aria-hidden','true');
  const body=add('div','',item,'catalog-body');
  add('strong',tool[0],body);
  add('small',toolObservation(id),body,'catalog-status');
  const absent=project.probe?.reachable&&!project.probe.tools?.[id]&&!project.pending;
  const btn=add('button',absent&&id==='docker'?dockerReviewLabel():'View tool status',body,'rail-action');
  btn.type='button';
  btn.setAttribute('aria-label',absent&&id==='docker'?dockerReviewLabel():'View '+tool[0]+' status');
  btn.addEventListener('click',()=>showTool(id));
 }
}
function appendDockerPreflight(card){
 const target=project.target;
 if(!['aws','azure'].includes(target)){
  add('small',target==='server'?'This Linux server supports read-only Terminal checks. Drydock package preflight is not enabled for provider-neutral profiles.':'The package preflight is for an existing Ubuntu x86-64 SSH target, not macOS.',card,'muted');
  return;
 }
 const button=add('button','Run read-only Docker preflight',card,'rail-action');
 button.type='button';
 const script=document.createElement('details');card.append(script);
 add('summary','View exact preflight script',script);
 script.addEventListener('toggle',async()=>{
  if(!script.open||script.dataset.loaded)return;
  script.dataset.loaded='true';
  try{
   const r=await fetch('/api/docker/preflight-script',{headers:{'X-Drydock-Conversation':'1'}});
   if(!r.ok)throw Error();
   appendCodeBlock(script,(await r.json()).script,'Shell · read-only preflight',false);
  }catch(_){add('p','The preflight script preview is unavailable.',script,'muted');}
 });
 const result=add('p','No packages are downloaded or installed by this check.',card,'muted');
 result.setAttribute('role','status');
 const prepare=add('button','Prepare Docker install',card,'rail-action');
 prepare.type='button';
 prepare.addEventListener('click',()=>prepareDockerPlan(target,card,prepare));
 button.addEventListener('click',async()=>{
  if(project.target!==target){result.textContent='Target changed. Open a fresh review for the new target.';return;}
  button.disabled=true;
  const terminal=beginDrydockTerminal(targetNames[target]||target,'Docker preflight · read-only');
  writeDrydockTerminal(terminal,'Checking the target daemon and package state.');
  result.textContent='Checking the Docker daemon and, if needed, simulating package changes…';
  try{
   const response=await localPost('/api/docker/preflight',{target});
   project.dockerPreflight=project.target===target?response:project.dockerPreflight;
   const outcomes={
    installed:'Docker Engine and Compose are already installed. The daemon answered. Nothing to install.',
    simulated:'Ubuntu package simulation succeeded: '+response.packageChanges+' pending package changes. This was read-only, not a local rehearsal; approval stays off.',
    unsupported:'This target is not Ubuntu x86-64. No package simulation or installation ran.',
    'cannot-simulate':'Ubuntu could not resolve the packages from its current package lists. Nothing was downloaded or installed.'
   };
   const outcome=outcomes[response.state]||'No verified preflight result.';
   writeDrydockTerminal(terminal,outcome);
   if(project.target!==target){result.textContent='Result belongs to the previous target.';return;}
   result.textContent=outcome;
   renderProject();
   const note = document.getElementById('docker-preflight-status');
   if(note)note.textContent=result.textContent;
  }catch(error){result.textContent=error.message||'Could not verify Docker preflight.';writeDrydockTerminal(terminal,'Preflight could not be verified. No install was requested.');}
  finally{button.disabled=false;}
 });
}
async function prepareDockerPlan(target,card,prepare){
 if(project.target!==target)return;
 prepare.disabled=true;
 const planTerminal=beginDrydockTerminal(targetNames[target]||target,'Docker install plan · read-only');
 writeDrydockTerminal(planTerminal,'Checking the target and the local Ubuntu rehearsal requirement.');
 const output=add('div','',card,'review-card');
 const state=add('p','Resolving package versions and checking the local Ubuntu rehearsal…',output);
 state.setAttribute('role','status');
 try{
  const plan=await localPost('/api/docker/plan',{target});
  state.textContent=plan.Detail;
  writeDrydockTerminal(planTerminal,plan.Detail);
  const waterfallNote=document.getElementById('docker-preflight-status');
  if(waterfallNote&&project.target===target)waterfallNote.textContent=plan.Detail;
  if(plan.Packages?.length){
   add('p','Exact target: '+plan.Host,output);
   for(const pkg of plan.Packages)add('p',pkg,output);
   const detail=document.createElement('details');output.append(detail);
   add('summary','View exact installation script',detail);
   appendCodeBlock(detail,plan.Recipe,'Shell · exact install script',false);
   add('small','Plan fingerprint: '+plan.Digest,output,'muted');
  }
  if(plan.State!=='awaiting-approval')return;
  const check=add('label','',output,'approval-check');
  const agree=add('input','',check);agree.type='checkbox';
  add('span','I approve installing these versions on '+plan.Host+'.',check);
  const apply=add('button','Approve and install on '+plan.Host,output,'rail-action');
  apply.type='button';apply.disabled=true;
  agree.addEventListener('change',()=>{apply.disabled=!agree.checked;});
  apply.addEventListener('click',async()=>{
   if(!agree.checked||project.target!==target){state.textContent='Target changed. Prepare a new install plan.';return;}
   apply.disabled=true;agree.disabled=true;
   const terminal=beginDrydockTerminal(plan.Host,'Docker install · approved plan');
   let cursor=0;
   try{
    let job=await localPost('/api/docker/approve',{id:plan.ID,digest:plan.Digest,host:plan.Host});
    const render=()=>{
     state.textContent=job.Detail;
     const events=Array.isArray(job.Terminal)?job.Terminal:[];
     for(;cursor<events.length;cursor++)writeDrydockTerminal(terminal,events[cursor].Text,events[cursor].At);
     const note=document.getElementById('docker-preflight-status');
     if(note&&project.target===target)note.textContent=job.Detail;
    };
    render();
    for(let i=0;job.State==='installing'&&i<96;i++){
     await new Promise(resolve=>setTimeout(resolve,2000));
     const res=await fetch('/api/docker/install-status?id='+encodeURIComponent(plan.ID),{headers:{'X-Drydock-Conversation':'1'},cache:'no-store'});
     if(!res.ok)throw Error('Could not refresh installation status. Check the server before retrying.');
     job=await res.json();render();
    }
    if(job.State==='installing')state.textContent='Installation was still running at the last check. Verify the server before retrying.';
    if((job.State==='verified'||job.State==='unchanged')&&project.target===target)await checkTarget(target);
   }catch(error){state.textContent=error.message;writeDrydockTerminal(terminal,'Could not verify the latest state. Check the target before retrying.');}
  });
 }catch(error){state.textContent=error.message;writeDrydockTerminal(planTerminal,'Plan preparation could not be verified. Installation was not requested.');}
 finally{prepare.disabled=false;}
}
function chooseMethod(method){
 if(window.drydockWorkflow&&!window.drydockWorkflow.chooseDelivery(method))return;
 if(project.method!==method)project.draft=false;
 project.method=method;renderTools();renderProject();
 if(project.target)showWaterfall(project.target,project.probe,project.pending);
 const tools=relevantTools();
 const card=showMessage(thread,'assistant',method==='docker'?'Deploy with Docker':'Deploy natively');
 if(method==='docker'&&project.facts&&!project.facts.DockerConfig)add('p','No Docker build file found in the scanned paths. A container plan may need a new Dockerfile.',card);
 for(const id of tools){
  add('p',toolsCatalog[id][0]+' · '+toolObservation(id),card);
  const absent=project.probe?.reachable&&!project.probe.tools?.[id]&&!project.pending;
  const b=add('button',absent&&id==='docker'?dockerReviewLabel():'View '+toolsCatalog[id][0]+' status',card,'rail-action');
  b.type='button';b.addEventListener('click',()=>showTool(id));
 }
 if(!tools.length)add('p','I couldn’t confirm a runtime from the scanned files. Share the build instructions or identify the app folder before installing anything.',card);
 const next=add('button','Continue deployment plan',card,'rail-action');next.type='button';
 next.addEventListener('click',()=>document.dispatchEvent(new CustomEvent('drydock:continue-deployment')));
 card.scrollIntoView({block:'nearest'});
}
function offerMethods(card){
 const options=add('div','',card,'suggested-targets');
 for(const [id,label] of [['docker','Use Docker'],['native','Run natively']]){
  const b=add('button',label,options,'rail-action');b.type='button';b.addEventListener('click',()=>chooseMethod(id));
 }
}
for(const btn of document.querySelectorAll('[data-starter]'))btn.addEventListener('click',()=>{promptInput.value=btn.dataset.starter;promptInput.focus();});
document.addEventListener('drydock:target',({detail})=>{
 if(project.target!==detail.target){project.draft=false;project.dockerPreflight=null;}
 if(!detail.pending&&detail.report?.reachable)project.probe=detail.report;
 else if(project.target!==detail.target||!detail.pending)project.probe=null;
 Object.assign(project,{target:detail.target,pending:detail.pending});
 saveProject();selectDraftScope(project.target,project.repo,project.probe?.reachable&&!project.pending);renderProject();renderTools();
});
document.addEventListener('drydock:repo',({detail})=>{
 if(!safeName.test(detail.Repo)&&!archiveID.test(detail.Repo))return;
 if(archiveID.test(detail.Repo)&&detail.ArchiveName)rememberArchive(detail.ImportID,detail.ArchiveName);
 if(project.repo!==detail.Repo){project.draft=false;project.method='';}
 project.repo=detail.Repo;project.repoFresh=true;project.facts=detail;
 saveProject();selectDraftScope(project.target,project.repo,project.probe?.reachable&&!project.pending);renderProject();renderTools();
});
document.addEventListener('drydock:archive-removed',({detail})=>{
 if(project.repo!==detail||!archiveID.test(detail))return;
 Object.assign(project,{repo:'',repoFresh:false,facts:null,draft:false,method:'',dockerPreflight:null});
 clearPendingCloud();
 selectDraftScope(project.target,'',project.probe?.reachable&&!project.pending);
 renderProject();renderTools();
 document.dispatchEvent(new Event('drydock:source-cleared'));
});
document.addEventListener('drydock:draft',()=>{project.draft=true;renderProject();});
document.addEventListener('drydock:workspace-ready',renderProject);
document.addEventListener('drydock:tool',({detail})=>{if(detail==='docker')chooseMethod('docker');else if(relevantTools().includes(detail))showTool(detail);else showMessage(thread,'assistant','That tool is not required by the selected deployment method.');});
loadProject();
// A saved workspace remembers a preferred target, not a live connection.
if(localStorageReadable(recentKey))writeRecentProjects(readRecentProjects());
renderProject();renderTools();selectDraftScope(project.target,project.repo,project.probe?.reachable&&!project.pending);loadDraftProfiles();
if(location.hash==='#home')history.replaceState(null,'',location.pathname+location.search);
