'use strict';
const run = document.getElementById('run');
const status = document.getElementById('status');
const summary = document.getElementById('summary');
const list = document.getElementById('stages');
const detail = document.getElementById('detail');
const names = {
 failed: ['Initial fixture check', 'FAILED', 'failed'],
 repair_proposed: ['Database host correction', 'PROPOSED', 'pending'],
 verified: ['Independent recheck', 'PASSED', 'passed']
};
const add = (tag, text, parent, className = '') => {
 const item = document.createElement(tag);
 item.className = className;
 item.textContent = text;
 parent.append(item);
 return item;
};
function inspect(stage, button) {
 for (const other of list.querySelectorAll('button')) other.setAttribute('aria-pressed', String(other === button));
 detail.replaceChildren();
 const [title, label, color] = names[stage.stage];
 add('strong', title, detail);
 add('p', label, detail, color);
 const obs = stage.latestObservation;
 add('p', obs.detail || 'The correction is proposed. It does not count as a pass until checked.', detail);
 if (obs.check) add('code', obs.check, detail);
 add('p', 'Fixture revision · ' + stage.revision.slice(0, 12), detail, 'muted');
}
function show(result) {
  list.replaceChildren();
  let first;
  for (const stage of result.stages) {
   const [title, label, color] = names[stage.stage];
   const button = add('button', '', add('li', '', list), 'stage');
   button.type = 'button';
   add('span', title, button);
   add('span', label, button, 'pill ' + color);
   button.addEventListener('click', () => inspect(stage, button));
   first ||= button;
  }
  first.click();
  openWorkspaceTab("parcel", "Parcel evidence");
  const last = result.stages.at(-1);
  status.textContent = last.stage === 'verified' && last.latestObservation.passed ? 'Verified' : 'Not verified';
  summary.textContent = 'Static result only; no live service ran';
}
const saved = document.getElementById('saved');
async function refreshHistory() {
 try {
  const response = await fetch('/api/runs', {cache:'no-store'});
  if (!response.ok) throw Error('History unavailable');
  const rows = await response.json();
  saved.replaceChildren();
  if (!rows.length) add('li','No saved runs yet.',saved,'muted');
  for (const row of rows) {
   const b = add('button', 'Parcel · ' + new Date(row.createdAt).toLocaleString(), add('li','',saved),'stage');
   b.type='button';
   b.addEventListener('click', () => show(row.result));
  }
 } catch (_) { saved.textContent = 'Saved runs are unavailable.'; }
}
refreshHistory();
run.addEventListener('click', async () => {
 run.disabled = true;
 status.textContent = 'Checking…';
 summary.textContent = 'Running the offline fixture';
 try {
  const response = await fetch('/api/runs', {method:'POST',headers:{'Content-Type':'application/json'},body:'{}'});
  if (!response.ok) throw Error('Cannot read results');
  const {result} = await response.json();
  if (result.mode !== 'offline-static-fixture' || !Array.isArray(result.stages) ||
      result.stages.length !== 3 || result.stages.some(s => !Object.hasOwn(names, s.stage))) throw Error('Unexpected results');
  show(result);
  await refreshHistory();
 } catch (_) {
  status.textContent = 'Unavailable';
  summary.textContent = 'Could not complete the local fixture check';
  list.replaceChildren();
  add('li', 'No result available. Try again when the local server is running.', list, 'muted');
  detail.textContent = 'No evidence is available for this attempt.';
 } finally {
  run.disabled = false;
 }
});
const targetForm = document.getElementById('target-check');
const thread = document.getElementById('setup-thread');
const promptInput = document.getElementById('target-prompt');
const mic = document.getElementById('voice-input');
const voiceStatus = document.getElementById('voice-status');
const targetNames = {local: 'This computer', aws: 'AWS', azure: 'Azure'};
const pickTarget = text => {
 const matches = [];
 if (/\b(?:local|this computer|mac)\b/i.test(text)) matches.push('local');
 if (/\b(?:aws|ec2)\b/i.test(text)) matches.push('aws');
 if (/\bazure\b/i.test(text)) matches.push('azure');
 return matches.length === 1 ? matches[0] : '';
};
targetForm.addEventListener('submit', async e => {
 e.preventDefault();
 const message = promptInput.value;
 const selected = pickTarget(message);
 promptInput.value='';
 if (/^\s*review docker(?: change)?\s*$/i.test(message)) {showDockerReview();return;}
 if (!selected) {
  add('p','I can check one target at a time. Type local, AWS, or Azure. Don’t paste SSH keys or tokens into chat.',add('div','',thread,'bubble'));
  return;
 }
 add('p',targetNames[selected],add('div','',thread,'bubble person'));
 const card=add('div','',thread,'bubble');
 add('strong','Drydock · '+targetNames[selected],card);
 const state=add('p','Checking the selected machine…',card);
 showWaterfall(selected,null,true);
 const btn=targetForm.querySelector('[type=submit]');
 btn.disabled=true;
 try {
  const r=await fetch('/api/readiness?target='+encodeURIComponent(selected),{headers:{'X-Drydock-Check':'readiness'},cache:'no-store'});
  if(!r.ok) throw Error('check');
  const s=await r.json();
  showWaterfall(selected,s);
  state.className=s.ready?'passed':'pending';
  state.textContent=s.reachable?(s.ready?'Initial checks passed':'Connected; review blockers'):'Not verified';
  if(s.reachable){
   add('p',s.os+' / '+s.architecture+' · '+s.cpu+' CPUs · '+s.ramGiB.toFixed(1)+' GiB RAM · '+s.diskGiB.toFixed(1)+' GiB free disk',card);
   add('p',['docker','python3','java','jenkins'].map(k=>k+': '+(s.tools[k]?'found':'not found')).join(' · '),card,'muted');
  }
  for(const gap of s.gaps) add('p',gap,card);
  add('small','Checked '+new Date(s.checkedAt).toLocaleTimeString()+' · read-only. No install or deployment authorized.',card,'muted');
 }catch(_){showWaterfall(selected,null);state.textContent='Could not verify readiness. No server changes were made.';}
 finally{btn.disabled=false;promptInput.focus();card.scrollIntoView({block:'nearest'});}
});
let activeRecognition;
const Speech = window.SpeechRecognition || window.webkitSpeechRecognition;
mic.addEventListener('click',async()=>{
 if(activeRecognition){activeRecognition.stop();return;}
 if(!Speech || !('processLocally' in Speech.prototype) || typeof Speech.available!=='function'){
  voiceStatus.textContent='On-device dictation isn’t available in this browser. You can still type.';return;
 }
 try {
  mic.disabled=true;
  if(await Speech.available({langs:['en-US'],processLocally:true})!=='available'){
   voiceStatus.textContent='On-device English dictation isn’t installed or supported here. Type your message instead.';return;
  }
  const rec=new Speech();
  rec.lang='en-US';
  rec.processLocally=true;
  rec.onresult = event => {
   promptInput.value=event.results[0][0].transcript;
   voiceStatus.textContent='Draft ready. Review it, then press Send.';
  };
  rec.onerror=()=>{voiceStatus.textContent='Local dictation was unavailable. You can type instead.';};
  rec.onend=()=>{activeRecognition=undefined;mic.textContent='Mic';};
  rec.start();
  activeRecognition=rec;
  mic.textContent='Stop';
  voiceStatus.textContent='Listening on this device…';
 }catch(_){activeRecognition=undefined;voiceStatus.textContent='Could not start on-device dictation. You can type instead.';}
 finally{mic.disabled=false;}
});
const tree=document.getElementById('workspace-tree');
const fileCode=document.getElementById('workspace-source');
const fileTitle=document.getElementById('workspace-path');
const tabs=document.getElementById('workspace-tabs');
const selectedServer=document.getElementById('selected-server');
const connectionState=document.getElementById('connection-state');
const panes={chat:document.getElementById('chat-pane'),file:document.getElementById('file-pane'),parcel:document.getElementById('parcel-pane')};
const openTabs=new Map();
const deploymentFiles=new Map();
let activeTab='chat', checkedTarget='', checkingTarget=false;
function selectWorkspaceTab(key){
 activeTab=key;
 const pane=key==='chat'?'chat':key==='parcel'?'parcel':'file';
 for(const [name,element] of Object.entries(panes)) element.hidden=name!==pane;
 if(key==='chat') document.getElementById('chat-tab').setAttribute('aria-current','true');
 else document.getElementById('chat-tab').removeAttribute('aria-current');
 for(const [path,entry] of openTabs) {
  if(path===key) entry.button.setAttribute('aria-current','true');
  else entry.button.removeAttribute('aria-current');
 }
 for(const control of tree.querySelectorAll('button[data-file]')){
  if(control.dataset.file===key) control.setAttribute('aria-current','true');
  else control.removeAttribute('aria-current');
 }
 if(pane==='file'){
  const file=deploymentFiles.get(key);
  fileTitle.textContent=file.path+(file.status?' · '+file.status:'');
  fileCode.textContent=file.content;
  fileCode.scrollTop=0;
 }
}
function openWorkspaceTab(key,label){
 if(!openTabs.has(key)){
  const slot=add('span','',document.getElementById('extra-tabs'),'tab-slot');
  const button=add('button',label,slot);
  button.type='button';
  button.title=key;
  button.addEventListener('click',()=>selectWorkspaceTab(key));
  const close=add('button','×',slot,'tab-close');
  close.type='button';
  close.setAttribute('aria-label','Close '+label);
  close.addEventListener('click',()=>{
   slot.remove();openTabs.delete(key);
   if(activeTab===key||openTabs.size===0){selectWorkspaceTab('chat');promptInput.focus();}
   else openTabs.get(activeTab)?.button.focus();
   tabs.hidden=openTabs.size===0;
  });
  openTabs.set(key,{button});
 }
 tabs.hidden=false;
 selectWorkspaceTab(key);
}
document.getElementById('chat-tab').addEventListener('click',()=>{selectWorkspaceTab('chat');promptInput.focus();});
for(const choice of document.querySelectorAll('[data-prompt]')) choice.addEventListener('click',()=>{
 if(checkingTarget)return;
 promptInput.value=choice.dataset.prompt;
 targetForm.requestSubmit();
});
function showDockerReview(){
 selectWorkspaceTab('chat');
 const card=add('article','',thread,'bubble review-card');
 const path='deploy/ansible/docker-runner.yaml', file=deploymentFiles.get(path);
 add('small','CHANGE REVIEW · DRAFT',card,'review-kicker');
 add('strong','Docker Engine and Compose',card);
 const rows=add('dl','',card);
 for(const [label,value] of [
  ['Target',checkedTarget?targetNames[checkedTarget]+' · '+connectionState.textContent:'None selected'],
  ['Plan',file ? 'Ansible playbook · review only' : 'Draft file unavailable'],
  ['Local dry run','Not run for this plan'],
  ['Approval','Unavailable until validation and dry run pass']
 ]){
  add('dt',label,rows);add('dd',value,rows);
 }
 if(file){
  const open=add('button','Open exact playbook',card,'rail-action');
  open.type='button';
  open.addEventListener('click',()=>{openWorkspaceTab(path,file.name);fileCode.focus();});
 }
 add('small','No install, approval, or server change was triggered.',card,'muted');
 card.scrollIntoView({block:'nearest'});
}
document.getElementById('review-docker').addEventListener('click',showDockerReview);
async function loadWorkspace(){
 try{
  const response=await fetch('/api/workspace',{headers:{'X-Drydock-Workspace':'tree'},cache:'no-store'});
  if(!response.ok)throw Error('workspace');
  const files=await response.json();
  const root={dirs:new Map(),files:[]};
  for(const file of files){
   const parts=file.path.split('/');
   let node=root;
   for(const part of parts.slice(0,-1)){
    if(!node.dirs.has(part))node.dirs.set(part,{dirs:new Map(),files:[]});
    node=node.dirs.get(part);
   }
   const entry={name:parts.at(-1),path:file.path,content:file.content,status:file.status};
   node.files.push(entry);
   deploymentFiles.set(entry.path,entry);
  }
  function draw(node,parent,depth){
   const listing=add('ul','',parent,'tree-list');
   for(const [name,child] of node.dirs){
    const folder=document.createElement('details');
    folder.open=depth===0;
    add('li','',listing).append(folder);
    add('summary','▱ '+name,folder);
    draw(child,folder,depth+1);
   }
   for(const file of node.files){
    const button=add('button',file.name,add('li','',listing),'tree-file');
    button.type='button';
    button.dataset.file=file.path;
    button.addEventListener('click',()=>{openWorkspaceTab(file.path,file.name);fileCode.focus();});
   }
  }
  tree.replaceChildren();draw(root,tree,0);
 }catch(_){tree.textContent='The source preview is not available.';}
}
loadWorkspace();

const waterfall = document.getElementById('server-status');
const waterfallSummary = document.getElementById('waterfall-summary');
const waterfallStages = document.getElementById('waterfall-stages');
document.getElementById('show-server-status').addEventListener('click', () => {
 waterfall.open=true;
 waterfall.scrollIntoView({block:'nearest'});
 waterfallSummary.focus({preventScroll:true});
});
function showWaterfall(target, report, pending = false) {
 const title=targetNames[target];
 checkedTarget=target;
 checkingTarget=pending;
 selectedServer.textContent=title;
 connectionState.textContent=pending?'Checking…':report?.reachable?'Connected · read-only':'Not verified';
 connectionState.className=report?.reachable?'passed':'pending';
 waterfallSummary.textContent='Server status · '+title;
 waterfallStages.replaceChildren();
 const stage=(name,state,detail,cls)=>{
  const item=add('li','',waterfallStages,'waterfall-step');
  const box=document.createElement('details');
  item.append(box);
  const head=add('summary','',box);
  add('span',name,head);
  add('span',state,head,'pill '+cls);
  add('p',detail,box,'muted');
 };
 if(pending){
  stage('Connection','Checking','Running the read-only readiness probe.','pending');
  for(const name of ['Capacity','Docker & Compose','Deployment']) stage(name,'Waiting','No result yet.','');
  return;
 }
 const r=report;
 stage('Connection',r?.reachable?'Verified':'Not verified',
       r?.reachable?'Read-only connection checked at '+new Date(r.checkedAt).toLocaleTimeString()+'.':
       (r?.gaps?.join(' ') || 'The connection did not return a result.'),r?.reachable?'passed':'pending');
 stage('Capacity',r?.reachable?(r.ready?'Initial checks passed':'Review needed'):'Not checked',
       r?.reachable?r.cpu+' CPUs · '+r.ramGiB.toFixed(1)+' GiB RAM · '+r.diskGiB.toFixed(1)+' GiB free disk.'+
       (r.gaps.length?' '+r.gaps.join(' '):''):'Connect to the target first.',r?.ready?'passed':'pending');
 const docker=r?.dockerVersion;
 stage('Docker & Compose',docker?'Installed':(r?.tools?.docker?'CLI found':'Not verified'),
       docker?'Docker '+docker+' · Compose '+(r.composeVersion||'not reported')+' · service '+(r.dockerService||'not checked')+
       '. These are read-only observations, not a new installation.':'No Docker version was reported by this check.',docker?'passed':'pending');
 stage('Deployment','Not started','No plan has been approved or applied.','');
}
