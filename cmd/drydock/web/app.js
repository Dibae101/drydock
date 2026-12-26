'use strict';
const add = (tag, text, parent, className = '') => {
 const item = document.createElement(tag);
 item.className = className;
 item.textContent = text;
 parent.append(item);
 return item;
};
const targetForm = document.getElementById('target-check');
const thread = document.getElementById('setup-thread');
const promptInput = document.getElementById('target-prompt');
// Enter sends. Shift+Enter, or Enter inside an open code block, adds a line.
promptInput.addEventListener('keydown',e=>{
 if(e.key!=='Enter'||e.shiftKey||e.isComposing)return;
 if((promptInput.value.match(/```/g)||[]).length%2)return;
 e.preventDefault();promptInput.form.requestSubmit();
});
const targetNames = {local: 'This computer', server: 'Linux server', aws: 'AWS', azure: 'Azure', 'aws-account': 'AWS account'};
async function checkTarget(selected,{quiet=false,profile=null,auth=null}={}) {
 if (checkingTarget) return;
 const card=quiet?null:add('div','',thread,'bubble');
 if(card)add('strong','Drydock · '+targetNames[selected],card);
 const state=card?add('p','Checking the selected machine…',card):null;
 showWaterfall(selected,null,true);
 const milestone=window.drydockMilestones?.begin('target-check');
 let milestoneStatus='unverified';
 const btn=targetForm.querySelector('[type=submit]');
 btn.disabled=true;
 try {
  const query=new URLSearchParams({target:selected});
  if(profile&&auth){query.set('profile',profile);query.set('auth',auth);}
  const r=await fetch('/api/readiness?'+query,{headers:{'X-Drydock-Check':'readiness'},cache:'no-store'});
  if(!r.ok) throw Error('check');
  const s=await r.json();
  showWaterfall(selected,s);
  milestoneStatus=s.reachable&&s.ready?'done':'unverified';
  if(!card)return s;
  state.className=s.ready?'passed':'pending';
  state.textContent=s.reachable?(s.ready?'Capacity checks passed':'Connected; review capacity'):'Not verified';
  if(s.reachable){
   add('p',s.os+' / '+s.architecture+' · '+s.cpu+' CPUs · '+s.ramGiB.toFixed(1)+' GiB RAM · '+s.diskGiB.toFixed(1)+' GiB free disk',card);
   add('p','Choose a deployment method to see only its required tools.',card,'muted');
  }
  for(const gap of s.gaps) add('p',gap,card);
  add('small','Checked '+new Date(s.checkedAt).toLocaleTimeString()+' · read-only. No install or deployment authorized.',card,'muted');
 }catch(_){showWaterfall(selected,null);if(state)state.textContent='Could not verify readiness. No server changes were made.';}
 finally{milestone?.(milestoneStatus);btn.disabled=false;card?.scrollIntoView({block:'nearest'});}
}
const tree=document.getElementById('workspace-tree');
const fileCode=document.getElementById('workspace-source');
const fileTitle=document.getElementById('workspace-path');
const selectedServer=document.getElementById('selected-server');
const connectionState=document.getElementById('connection-state');
const panes={chat:document.getElementById('chat-pane'),file:document.getElementById('file-pane'),terminal:document.getElementById('terminal-panel')};
const openTabs=new Map();
const deploymentFiles=new Map();
let activeTab='chat', checkedTarget='', checkingTarget=false;
let chatScroll=0, chatWasAtEnd=true;
function selectWorkspaceTab(key){
 const transcript=document.getElementById('setup-thread');
 const previous=activeTab;
 if(previous==='chat'&&key!=='chat'){chatScroll=transcript.scrollTop;chatWasAtEnd=chatAtEnd(transcript);}
 activeTab=key;
 const pane=Object.hasOwn(panes,key)?key:'file';
 for(const [name,element] of Object.entries(panes)) element.hidden=name!==pane;
 for(const id of ['chat','terminal']){
  const control=document.getElementById(id+'-tab');
  if(key===id)control.setAttribute('aria-current','true');else control.removeAttribute('aria-current');
 }
 if(key==='chat'&&previous!=='chat')transcript.scrollTop=chatWasAtEnd?transcript.scrollHeight:chatScroll;
 for(const [path,entry] of openTabs) {
  if(path===key) entry.button.setAttribute('aria-current','true');
  else entry.button.removeAttribute('aria-current');
 }
 for(const control of tree.querySelectorAll('button[data-file]')){
  if(control.dataset.file===key) control.setAttribute('aria-current','true');
  else control.removeAttribute('aria-current');
 }
 if(pane==='file') showDraftEditor(key);
 document.dispatchEvent(new CustomEvent('drydock:tab',{detail:key}));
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
   if(activeTab===key){selectWorkspaceTab('chat');promptInput.focus();}
   else openTabs.get(activeTab)?.button.focus();
  });
  openTabs.set(key,{button,slot});
 }
 selectWorkspaceTab(key);
}
document.getElementById('chat-tab').addEventListener('click',()=>{selectWorkspaceTab('chat');promptInput.focus({preventScroll:true});});
function openWorkspaceTerminal(){
 // Keep navigation usable even if the optional Desktop shell cannot start.
 selectWorkspaceTab('terminal');
 document.getElementById('terminal-tab').focus({preventScroll:true});
 if(typeof activateDrydockShell==='function')activateDrydockShell();
}
document.getElementById('terminal-tab').addEventListener('click',openWorkspaceTerminal);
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
  const preview=document.createElement('details');card.append(preview);
  add('summary','View exact playbook in chat',preview);
  appendCodeBlock(preview,file.content,'Ansible YAML · versioned install draft',false);
  const open=add('button','Open exact playbook',card,'rail-action');
  open.type='button';
  open.addEventListener('click',()=>{openWorkspaceTab('original:'+path,file.name);fileCode.focus();});
 }
 appendDockerPreflight(card);
 add('small','No install, approval, or server change was triggered.',card,'muted');
 if(file)document.dispatchEvent(new CustomEvent('drydock:draft'));
 card.scrollIntoView({block:'nearest'});
}

async function loadWorkspace(){
 try{
  const response=await fetch('/api/workspace',{headers:{'X-Drydock-Workspace':'tree'},cache:'no-store'});
  if(!response.ok)throw Error('workspace');
  const files=await response.json();
  for(const file of files){
   const entry={name:file.path.split('/').at(-1),path:file.path,content:file.content,status:file.status};
   deploymentFiles.set(entry.path,entry);
  }
 }catch(_){/* Built-in review templates are optional and never appear in Explorer. */}
}
loadWorkspace();

const waterfall = document.getElementById('server-status');
const waterfallSummary = document.getElementById('waterfall-summary');
const waterfallStages = document.getElementById('waterfall-stages');
const emptyServerStatus = document.getElementById('server-status-empty');
const chooseServerStatus = document.getElementById('server-status-choose');
chooseServerStatus.addEventListener('click',()=>{
 document.dispatchEvent(new CustomEvent('drydock:panel',{detail:'cloud'}));
 document.querySelector('#ssh-setup > summary')?.focus({preventScroll:true});
});
document.getElementById('show-server-status').addEventListener('click', () => {
 document.dispatchEvent(new CustomEvent('drydock:panel',{detail:'status'}));
 if(waterfall.hidden){chooseServerStatus.focus({preventScroll:true});return;}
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
 connectionState.hidden=false;
 emptyServerStatus.hidden=true;
 waterfall.hidden=false;
 document.dispatchEvent(new CustomEvent('drydock:target',{detail:{target,report,pending}}));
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
  for(const name of ['Capacity',...(project.method==='docker'?['Docker & Compose']:[]),'Deployment']) stage(name,'Waiting','No result yet.','');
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
 if (project.method==='docker') stage('Docker & Compose',docker&&r?.composeVersion?'Installed':(r?.tools?.docker?'CLI found':r?.reachable?'Not detected':'Not verified'),
       docker?'Docker '+docker+' · Compose '+(r.composeVersion||'not reported')+' · service '+(r.dockerService||'not checked')+
       '. These are read-only observations, not a new installation.':'No Docker version was reported by this check.',docker?'passed':'pending');
 if (project.method==='docker') {
  const li=add('li','',waterfallStages,'waterfall-step');
  add('strong','Docker preflight',li);
  const message=add('p',project.dockerPreflight?.state==='installed'?'Daemon verified; no install needed.':project.dockerPreflight?.state==='simulated'?'Package simulation completed; install not started.':'No preflight has run for this target.',li,'muted');
  message.id='docker-preflight-status';
 }
 stage('Deployment','Not started','No installation or deployment has been approved or applied.','');
}
