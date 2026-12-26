'use strict';
{
 const workspace=document.getElementById('project-workspace');
 const rail=document.getElementById('workspace-sidebar');
 const divider=workspace.querySelector('[data-rail=right]');
 const buttons=[...workspace.querySelectorAll('[data-panel-toggle]')];
 const panels=new Map(buttons.map(button=>[button.dataset.panelToggle,document.getElementById(button.getAttribute('aria-controls'))]));
 const sidebarToggle=document.getElementById('sidebar-toggle');
 const sidebarTitle=document.getElementById('sidebar-title');
 const title={files:'Files',project:'Projects',map:'Milestones',tools:'Tools',connectors:'Connectors',cloud:'Cloud and servers',status:'Server status',models:'Models',settings:'Settings'};
 let selected=null, remembered='project';
 function show(panel){
  if(panel!==null&&!panels.has(panel))return;
  // Status is a full page once a workflow is open, not a side panel.
  if(panel==='status'&&window.drydockStatus){show(null);window.drydockStatus.open();return;}
  if(activeTab==='terminal')selectWorkspaceTab('chat');
  if(panel!==selected)rail.scrollTop=0;
  selected=panel;
  if(panel!==null){remembered=panel;sidebarTitle.textContent=panel==='map'&&window.drydockFlow?'Workflow':title[panel];}
  sidebarToggle.setAttribute('aria-expanded',String(panel!==null));
  rail.hidden=panel===null;
  if(divider)divider.hidden=panel===null;
  workspace.classList.toggle('sidebar-closed',panel===null);
  for(const button of buttons){
   const active=button.dataset.panelToggle===panel;
   button.setAttribute('aria-expanded',String(active));
   const view=panels.get(button.dataset.panelToggle);
   if(view)view.hidden=!active;
  }
 }
 const fileTabs=[...document.querySelectorAll('#files-view-picker [role=tab]')];
 function showFilesView(view,{focus=false}={}){
  if(!fileTabs.some(tab=>tab.dataset.filesView===view))return;
  if(activeTab==='terminal')selectWorkspaceTab('chat');
  if(selected!=='files')show('files');
  for(const tab of fileTabs){
   const active=tab.dataset.filesView===view;
   tab.tabIndex=active?0:-1;
   tab.setAttribute('aria-selected',String(active));
   document.getElementById(tab.getAttribute('aria-controls')).hidden=!active;
   if(active&&focus)tab.focus({preventScroll:true});
  }
 }
 for(const [index,tab] of fileTabs.entries()){
  tab.addEventListener('click',()=>showFilesView(tab.dataset.filesView));
  tab.addEventListener('keydown',event=>{
   const next={ArrowLeft:(index+fileTabs.length-1)%fileTabs.length,ArrowRight:(index+1)%fileTabs.length,Home:0,End:fileTabs.length-1};
   if(!Object.hasOwn(next,event.key))return;
   event.preventDefault();showFilesView(fileTabs[next[event.key]].dataset.filesView,{focus:true});
  });
 }
 document.addEventListener('drydock:files-view',event=>showFilesView(event.detail,{focus:true}));
 for(const button of document.querySelectorAll('[data-open-files-view]'))
  button.addEventListener('click',()=>showFilesView(button.dataset.openFilesView,{focus:true}));
 for(const button of buttons)button.addEventListener('click',()=>show(selected===button.dataset.panelToggle?null:button.dataset.panelToggle));
 document.addEventListener('drydock:close-sidebar',()=>show(null));
 document.addEventListener('drydock:panel',event=>{
  if(event.detail!==null&&!panels.has(event.detail))return;
  show(event.detail);
  if(event.detail==='tools')buttons.find(button=>button.dataset.panelToggle==='tools').focus({preventScroll:true});
 });
 rail.addEventListener('keydown',event=>{
  if(event.key!=='Escape'||event.defaultPrevented)return;
  const button=buttons.find(button=>button.dataset.panelToggle===selected);
  show(null);
  button?.focus();
 });
 sidebarToggle.addEventListener('click',()=>show(selected===null?remembered:null));
 let sshDraftTarget='';
 const statusTarget=document.getElementById('status-target');
 statusTarget.addEventListener('click',()=>{
  if(sshDraftTarget){selectWorkspaceTab('chat');document.querySelector('#setup-thread .ssh-chat-wizard:last-child')?.scrollIntoView({block:'nearest'});return;}
  show(project.probe?.reachable&&!project.pending?'status':'cloud');
 });
 const statusText=document.getElementById('status-target-text');
 const connectionText=document.getElementById('status-connection-text');
 function setConnection(event){
  if(event?.detail?.report?.connection){
   const offline=event.detail.report.connection==='disconnected';
   statusTarget.dataset.connection=event.detail.report.connection;
   statusTarget.title=event.detail.report.gaps[0];
   statusText.textContent=targetNames[project.target];
   connectionText.hidden=false;connectionText.textContent=offline?'Disconnected':'Not verified';
   statusTarget.setAttribute('aria-label',statusText.textContent+' · '+connectionText.textContent);
   return;
  }
  if(sshDraftTarget){
   statusTarget.dataset.connection=project.pending?'checking':'no-target';
   statusTarget.title='Continue SSH setup in Chat';
   statusTarget.setAttribute('aria-label','Continue SSH setup in Chat, server not verified');
   statusText.textContent=project.pending?'Checking SSH target…':'SSH setup · not verified';
   connectionText.hidden=true;
   return;
  }
  const verified=!!(project.target&&project.probe?.reachable&&!project.pending);
  const connection=verified?'verified':project.pending?'checking':'no-target';
  statusTarget.dataset.connection=connection;
  statusTarget.title=verified?'Show server status':'Choose a deployment target';
  statusTarget.setAttribute('aria-label',verified?'Show server status for '+targetNames[project.target]:'Choose a deployment target');
  statusText.textContent=verified?'Target: '+targetNames[project.target]:project.pending?'Checking target…':'Choose target';
  connectionText.textContent=verified?'Connected · read-only':'';
  connectionText.hidden=!verified;
 }
 document.addEventListener('drydock:target',setConnection);
 document.addEventListener('drydock:ssh-draft',event=>{sshDraftTarget=event.detail;setConnection();});

 setConnection();
 const picker=document.getElementById('view-picker');
 const query=document.getElementById('view-query');
 const results=document.getElementById('view-results');
 const panelCopy={
  files:['Files','Browse project source and deployment files.'],
  project:['Project','See the source, target, and decisions so far.'],
  connectors:['Tool connectors','Add credentials for DevOps tools.'],
  map:['Milestones','See deployment progress, results, and the task plan.'],
  tools:['Integrations','Explore deployment tools and setup guides.'],
  cloud:['Cloud & servers','Choose a deployment target or check cloud sign-in.'],
  status:['Server status','Check the connection and selected server.'],
  models:['Models','Connect, test, or manage a saved LLM provider.'],
  settings:['Settings','Change preferences or refresh the local build.'],
 };
 const makeItem=(label,description,action,icon)=>({label,description,action,icon});
 const about=document.getElementById('about-toggle');
 about.addEventListener('click',()=>{if(activeTab==='terminal')selectWorkspaceTab('chat');},{capture:true});
 const options=[
  makeItem('Chat','Return to your deployment conversation.',()=>{selectWorkspaceTab('chat');document.getElementById('target-prompt').focus();},document.querySelector('#chat-tab svg')),
  makeItem('Terminal','Open the shell or view live task output.',openWorkspaceTerminal,document.querySelector('#terminal-tab svg')),
  ...buttons.map(button=>makeItem(...(panelCopy[button.dataset.panelToggle]||[button.getAttribute('aria-label')||button.dataset.panelToggle,'Open this workspace view.']),()=>show(button.dataset.panelToggle),button.querySelector('svg'))),
  makeItem('About Drydock','See how the deployment workflow fits together.',()=>about.click(),about.querySelector('svg')),
 ];
 const empty=document.getElementById('view-empty');
 let highlighted=-1;
 function highlight(index,{scroll=false}={}){
  const choices=[...results.querySelectorAll('button[role=option]')];
  highlighted=choices.length?(index+choices.length)%choices.length:-1;
  choices.forEach((button,i)=>button.setAttribute('aria-selected',String(i===highlighted)));
  const active=choices[highlighted];
  if(active){
   query.setAttribute('aria-activedescendant',active.id);
   if(scroll)active.scrollIntoView({block:'nearest'});
  }else query.removeAttribute('aria-activedescendant');
 }
 function populate(){
  const filter=query.value.trim().toLowerCase().split(/\s+/).filter(Boolean);
  results.replaceChildren();
  const matches=options.filter(({label,description})=>filter.every(word=>(label+' '+description).toLowerCase().includes(word)));
  empty.hidden=matches.length>0;
  matches.forEach(({label,description,action,icon},index)=>{
   const item=document.createElement('li');
   item.setAttribute('role','presentation');
   const button=document.createElement('button');
   button.type='button';button.id='view-choice-'+index;button.setAttribute('role','option');
   button.tabIndex=-1;
   const badge=add('span','',button,'view-choice-icon');
   badge.setAttribute('aria-hidden','true');
   if(icon)badge.append(icon.cloneNode(true));
   const copy=add('span','',button,'view-choice-copy');
   add('strong',label,copy);add('span',description,copy,'view-choice-description');
   const cue=add('span','↵',button,'view-choice-enter');cue.setAttribute('aria-hidden','true');
   button.addEventListener('pointermove',()=>highlight(index));
   button.addEventListener('click',()=>{picker.close();action();});
   item.append(button);results.append(item);
  });
  highlight(0);
 }
 function openPicker(){
  if(picker.open||document.querySelector('dialog[open]'))return;
  query.value='';populate();picker.showModal();query.setAttribute('aria-expanded','true');query.focus();
 }
 picker.addEventListener('close',()=>query.setAttribute('aria-expanded','false'));
 document.getElementById('quick-open').addEventListener('click',openPicker);
 document.addEventListener('keydown',event=>{
  if(event.defaultPrevented||event.isComposing||!(event.metaKey||event.ctrlKey)||event.key.toLowerCase()!=='k'||document.querySelector('dialog[open]'))return;
  event.preventDefault();openPicker();
 });
 query.addEventListener('input',populate);
 query.addEventListener('keydown',event=>{
  if(event.isComposing)return;
  if(event.key==='ArrowDown'||event.key==='ArrowUp'){
   event.preventDefault();highlight(highlighted+(event.key==='ArrowDown'?1:-1),{scroll:true});return;
  }
  if(event.key==='Enter'){event.preventDefault();results.querySelector('[aria-selected=true]')?.click();}
 });

 show(null);
}

const drydockTerminalPanel=document.getElementById('terminal-panel');
const manualShellButton=document.getElementById('terminal-manual-open');
const sshShellButton=document.getElementById('terminal-ssh-open');
const manualShellNote=document.getElementById('terminal-manual-note');
const manualShellStop=document.getElementById('terminal-manual-stop');
const manualShellSpace=document.getElementById('terminal-manual-space');
const shellBridge=window.drydockManualShell;
let inlineShell=null,inlineObserver=null;
let manualShellActive=false,manualShellVisible=false,manualKind=null,manualProfile=null;
let openDefaultShell=()=>{
 manualShellNote.textContent='Interactive shells need Drydock Desktop for Mac. Task output and approved checks are still available here.';
 manualShellNote.hidden=false;
};
function shellTheme(){return document.documentElement.dataset.theme==='dark'?'dark':'light';}
// Only the bounds of the private native terminal enter the conversation.
// Shell input and output remain in the isolated Desktop WebContentsView.
function manualShellBounds(){
 if(!manualShellVisible||document.hidden||document.querySelector('dialog[open],#setup-panel:not([hidden]),#btw-panel:not([hidden])'))return null;
 if(['chat','console'].includes(activeTab)&&inlineShell?.isConnected){
  const box=inlineShell.getBoundingClientRect(),pane=(activeTab==='console'?panes.console:thread).getBoundingClientRect();
  const left=Math.max(box.left,pane.left),right=Math.min(box.right,pane.right);
  const top=Math.max(box.top,pane.top),bottom=Math.min(box.bottom,pane.bottom);
  if(right-left<160||bottom-top<110)return null;
  if(![[left+2,top+2],[right-2,top+2],[left+2,bottom-2],[right-2,bottom-2]].every(([x,y])=>inlineShell.contains(document.elementFromPoint(x,y))))return null;
  return {x:left,y:top,width:right-left,height:bottom-top};
 }
 if(drydockTerminalPanel.hidden)return null;
 const {x,y,width,height}=manualShellSpace.getBoundingClientRect();
 return width>100&&height>100?{x,y,width,height}:null;
}
function detachWorkflowShell(){
 inlineObserver?.disconnect();inlineObserver=null;inlineShell=null;
 syncManualShell();
}
async function openWorkflowShell(mount,target){
 if(!shellBridge||!mount.isConnected||!['chat','console'].includes(activeTab))throw Error('Open Terminal in Drydock Desktop for Mac.');
 const remote=target&&target.target!=='local';
 const profile=remote?{target:target.target,auth:target.sshAuth,profile:target.sshScope}:null;
 if(manualShellActive&&JSON.stringify(profile)!==JSON.stringify(manualProfile))throw Error('End the current private shell before connecting a different profile.');
 detachWorkflowShell();
 inlineShell=mount;manualKind=remote?'ssh':'local';
 mount.hidden=false;
 mount.scrollIntoView({block:'nearest'});
 showManualShell(true);
 await new Promise(resolve=>requestAnimationFrame(resolve));
 try{
  const bounds=manualShellBounds();
  if(!bounds||inlineShell!==mount)throw Error('Make room for the terminal by closing the sidebar and try again.');
  const result=await shellBridge.open(bounds,shellTheme(),profile);
  if(result?.status!=='opened'){
   if(result?.status==='verify')throw Error('The SSH profile changed. Verify the server again.');
   if(result?.status==='cancelled'){mount.hidden=true;detachWorkflowShell();showManualShell(false);return;}
   throw Error('The private shell could not open. Check the active terminal session.');
  }
  manualProfile=profile;manualShellActive=true;showManualShell(true);
  if(inlineShell===mount){
   inlineObserver=new ResizeObserver(syncManualShell);inlineObserver.observe(mount);inlineObserver.observe(thread);
  }
 }catch(e){
  if(inlineShell===mount){mount.hidden=true;detachWorkflowShell();showManualShell(false);}
  throw e;
 }
}
function syncManualShell(){
 if(manualShellActive)shellBridge.layout(manualShellBounds(),shellTheme());
}
function showManualShell(visible){
 manualShellVisible=visible;
 if(!manualShellSpace)return;
 manualShellSpace.hidden=!visible;
 drydockTerminalPanel.classList.toggle('terminal-manual-active',visible);
 manualShellButton.textContent=visible&&manualKind==='local'?'Task output':'Local shell';
 sshShellButton.textContent=visible&&manualKind==='ssh'?'Task output':'SSH shell';
 manualShellStop.hidden=!manualShellActive;
 syncManualShell();
}
if(manualShellButton&&shellBridge){
 manualShellButton.hidden=false;sshShellButton.hidden=false;
 const observer=new ResizeObserver(syncManualShell);
 observer.observe(manualShellSpace);
 thread.addEventListener('scroll',()=>{if(inlineShell)syncManualShell();},{passive:true});
 new MutationObserver(()=>{if(inlineShell)syncManualShell();}).observe(thread,{subtree:true,childList:true});
 const changes=new MutationObserver(syncManualShell);
 changes.observe(document.documentElement,{subtree:true,attributes:true,attributeFilter:['hidden','open','data-theme']});
 window.addEventListener('resize',syncManualShell);
 document.addEventListener('visibilitychange',syncManualShell);
 function note(message=''){
  manualShellNote.textContent=message;
  manualShellNote.hidden=!message;
 }
 function openSSHSetup(){
  note('Check or create a saved SSH profile, then choose SSH shell again.');
  document.dispatchEvent(new CustomEvent('drydock:open-ssh-setup',{detail:project.target||'server'}));
 }
 async function openShell(kind){
  detachWorkflowShell();note();
  if(manualShellVisible&&manualKind===kind){showManualShell(false);return;}
  if(manualShellActive&&manualKind!==kind){note('End the current shell before switching between Local and SSH.');return;}
  let profile=null;
  if(kind==='ssh'){
   const {target,probe,pending}=project;
   if(!['server','aws','azure'].includes(target)||pending||!probe?.reachable||!probe.sshScope||!probe.sshAuth){
    openSSHSetup();return;
   }
   profile={target,profile:probe.sshScope,auth:probe.sshAuth};
  }
  manualShellButton.disabled=sshShellButton.disabled=true;
  manualKind=kind;showManualShell(true);
  try{
   let bounds=manualShellBounds();
   if(!bounds){
    await new Promise(resolve=>requestAnimationFrame(resolve));
    bounds=manualShellBounds();
   }
   const result=bounds&&await shellBridge.open(bounds,shellTheme(),profile);
   if(drydockTerminalPanel.hidden&&result?.status!=='opened'){showManualShell(false);return;}
   if(result?.status!=='opened'){
    showManualShell(false);
    if(result?.status==='verify')openSSHSetup();
    else if(result?.status==='end-first')note('End the open shell before connecting a different profile.');
    else if(result?.status!=='cancelled')note('The '+(kind==='ssh'?'SSH':'local')+' shell could not open.');
    return;
   }
   manualShellActive=true;manualProfile=profile;
   showManualShell(true);
  }catch{showManualShell(false);note('The shell could not open.');}
  finally{manualShellButton.disabled=sshShellButton.disabled=false;}
 }
 openDefaultShell=()=>{
  if(activeTab!=='terminal'||manualShellButton.disabled)return;
  if(manualShellActive){note();showManualShell(true);return;}
  void openShell('local');
 };
 document.addEventListener('drydock:ssh-profile-forgotten',async({detail})=>{
  if(manualShellActive&&manualKind==='ssh'&&manualProfile?.target===detail.target&&manualProfile.profile===detail.profile.Scope){
   await shellBridge.close();manualShellActive=false;manualKind=manualProfile=null;showManualShell(false);note('SSH shell closed because its saved profile was removed.');
  }
 });
 manualShellButton.addEventListener('click',()=>openShell('local'));
 sshShellButton.addEventListener('click',()=>openShell('ssh'));
 manualShellStop.addEventListener('click',async()=>{
  if(inlineShell)inlineShell.hidden=true;
  detachWorkflowShell();await shellBridge.close();manualShellActive=false;manualKind=manualProfile=null;note();showManualShell(false);
 });
}
const drydockTerminalOutput=document.getElementById('terminal-output');
const drydockTerminalTarget=document.getElementById('terminal-target');
let drydockTerminalSequence=0;
let terminalProject=JSON.stringify([project.repo,project.facts?.ImportID||'']);
function resetTerminalOnProjectChange(){
 const next=JSON.stringify([project.repo,project.facts?.ImportID||'']);
 if(terminalProject===next)return;
 terminalProject=next;
 ++drydockTerminalSequence;
 drydockTerminalTarget.textContent='No command run';
 drydockTerminalOutput.replaceChildren();
 const welcome=add('section','',drydockTerminalOutput,'terminal-welcome');
 add('strong','Start a shell',welcome);
 add('p','Choose Local shell or connect to a verified server with SSH shell. Approved deployment output is shown here separately.',welcome);
}
document.addEventListener('drydock:repo',resetTerminalOnProjectChange);
document.addEventListener('drydock:source-cleared',resetTerminalOnProjectChange);

function activateDrydockShell(){
 requestAnimationFrame(()=>{if(activeTab==='terminal')openDefaultShell();});
}
function setDrydockTerminal(open){
 selectWorkspaceTab(open?'terminal':'chat');
 document.getElementById(open?'terminal-tab':'chat-tab').focus({preventScroll:true});
}
document.getElementById('terminal-close').addEventListener('click',()=>setDrydockTerminal(false));

function terminalReceipt(card,report){
 if(!report?.results?.length)return;
 const row=add('div','',card,'terminal-receipt');
 for(const result of report.results){
  const line=add('span','',row,'terminal-receipt-item');
  add('code',result.command,line);
  add('span',result.status==='completed'?'Ran':'Did not complete',line,result.status==='completed'?'passed':'muted');
 }
 const view=add('button','View output',row,'rail-action');view.type='button';
 view.addEventListener('click',()=>{
  if(report.log!==drydockTerminalSequence){
   view.disabled=true;view.textContent='Output replaced by a newer check';return;
  }
  showManualShell(false);setDrydockTerminal(true);
 });
}
// A run receipt tracks the real Terminal execution; it is not model text.
function terminalLiveReceipt(card){
 const lines=new Map();
 const previews=new Map();
 let receipt,view,log;
 function open(run){
  log=run;
  receipt=add('div','',card,'terminal-receipt');
  receipt.setAttribute('role','status');
  view=add('button','View Terminal',receipt,'rail-action');view.type='button';
  view.addEventListener('click',()=>{
   if(log!==drydockTerminalSequence){
    view.disabled=true;view.textContent='Output replaced by a newer check';return;
   }
   showManualShell(false);setDrydockTerminal(true);
  });
 }
 return event=>{
  const follow=chatAtEnd(thread);
  if(!receipt)open(event.log);
  if(event.status==='running'){
   const line=add('span','',receipt,'terminal-receipt-item');
   receipt.insertBefore(line,view);
   add('code',event.command,line);
   lines.set(event.id,add('span','Running…',line,'muted'));
  }else if(event.status==='output'){
   let preview=previews.get(event.id);
   if(!preview){
    preview=add('pre','',receipt,'terminal-live-output');
    preview.setAttribute('aria-live','off');
    receipt.insertBefore(preview,view);
    previews.set(event.id,preview);
   }
   preview.textContent=(preview.textContent+event.line+'\n').split('\n').slice(-7).join('\n').slice(-700);
  }else{
   const state=lines.get(event.id);
   if(!state)return;
   state.textContent=event.status==='completed'?'Ran':event.status==='cancelled'?'Stopped':'Did not complete';
   state.className=event.status==='completed'?'passed':'muted';
  }
  followChatEnd(thread,follow);
 };
}
async function streamTerminalCheck(payload,signal,onLine,path='/api/terminal/run'){
 const type='application/x-ndjson';
 const response=await fetch(path,{signal,method:'POST',headers:{
  'Content-Type':'application/json','X-Drydock-Conversation':'1','Accept':type
 },body:JSON.stringify(payload)});
 if(!response.ok)throw Error((await response.text()).trim());
 if(!response.headers.get('Content-Type')?.startsWith(type))return response.json();
 if(!response.body)throw Error('Terminal returned no output stream.');
 const reader=response.body.getReader(),decoder=new TextDecoder();
 let pending='',received=0;
 try{
  for(;;){
   const {value,done}=await reader.read();
   if(done)break;
   received+=value.byteLength;
   if(received>192000)throw Error('Terminal output exceeded its limit.');
   pending+=decoder.decode(value,{stream:true});
   let end;
   while((end=pending.indexOf('\n'))!==-1){
    const row=JSON.parse(pending.slice(0,end));
    pending=pending.slice(end+1);
    if(typeof row.line==='string')onLine(row.line);
    else if(row.error)throw Error(row.error);
    else if(row.result)return row.result;
   }
  }
  throw Error('Terminal stopped before reporting a result.');
 }finally{await reader.cancel().catch(()=>{});}
}

function beginDrydockTerminal(target, command){
 const id=++drydockTerminalSequence;
 drydockTerminalTarget.textContent=target;
 drydockTerminalOutput.replaceChildren();
 writeDrydockTerminal(id,command,null,true);
 return id;
}
function writeDrydockTerminal(id,text,at,command=false){
 if(id!==drydockTerminalSequence||typeof text!=='string'||!text)return;
 const follow=drydockTerminalOutput.scrollHeight-drydockTerminalOutput.scrollTop-drydockTerminalOutput.clientHeight<20;
 const line=document.createElement('p');
 if(command)line.className='terminal-command';
 else{
  const time=document.createElement('time');
  const date=new Date(at||Date.now());
  time.textContent=Number.isNaN(date.valueOf())?'':date.toLocaleTimeString()+'  ';
  line.append(time);
 }
 line.append(document.createTextNode(text));
 drydockTerminalOutput.append(line);
 if(follow)drydockTerminalOutput.scrollTop=drydockTerminalOutput.scrollHeight;
}

{
 const menu=document.getElementById('terminal-run-menu');
 const controls=document.getElementById('terminal-controls');
 const server=document.getElementById('terminal-server');
 const connect=document.getElementById('terminal-connect');
 const guide=document.getElementById('terminal-connect-guide');
 guide.addEventListener('click',()=>guideAction('Terminal','Choose a target and verify its connection. Then open Terminal → Run command and select a supported read-only check. For changes, use a reviewed plan and approve the exact target.',{
  target:true,actionLabel:'Open Terminal commands',action:()=>{setDrydockTerminal(true);if(controls.hidden)menu.click();else command.focus();}
 }));
 const form=document.getElementById('terminal-command-form');
 const command=document.getElementById('terminal-command');
 const execute=document.getElementById('terminal-run');
 const hint=document.getElementById('terminal-command-hint');
 const available=new Map();
 let busy=false, loading=false, catalogRequest=null;
 const locked=()=>window.drydockWorkflow?.wouldBlock('terminal');
 const verified=()=>!locked()&&server.value&&server.value===project.target&&project.probe?.reachable&&!project.pending&&
  (server.value==='local'||(project.probe.sshScope&&project.probe.sshAuth));
 function refreshGate(){
  if(locked()){
   controls.hidden=true;
   menu.setAttribute('aria-expanded','false');
  }
  sync();
 }
 function sync(){
  const connected=verified();
  form.hidden=!connected;guide.hidden=!!connected;
  connect.disabled=!server.value||project.pending||busy;
  execute.disabled=!connected||busy||!available.has(command.value);
  const choice=available.get(command.value);
  hint.textContent=!server.value?'Choose this computer or a Linux server.':
   project.pending?'Checking the connection…':
   connected?(choice?choice.Command+' · read-only':loading?'Loading commands…':'No commands loaded.'):
   'Check the selected target before running a command.';
 }
 async function loadCommands(){
  if(available.size)return;
  if(catalogRequest)return catalogRequest;
  loading=true;sync();
  catalogRequest=(async()=>{
   try{
    const r=await fetch('/api/terminal/commands',{headers:{'X-Drydock-Conversation':'1'},cache:'no-store'});
    if(!r.ok)throw Error();
    for(const item of await r.json()){
     if(typeof item.ID!=='string'||typeof item.Label!=='string')continue;
     available.set(item.ID,item);
     const option=document.createElement('option');option.value=item.ID;option.textContent=item.Label;command.append(option);
    }
   }catch(_){available.clear();command.replaceChildren();}
   finally{loading=false;sync();}
  })();
  try{await catalogRequest;}finally{catalogRequest=null;}
 }
 function terminalContext(){
  const target=project.target, probe=project.probe;
  if(!target||!probe?.reachable||project.pending||
   (target!=='local'&&(!probe.sshScope||!probe.sshAuth)))return null;
  return {target,probe,scope:terminalProject,profile:target==='local'?{}:{profile:probe.sshScope,auth:probe.sshAuth}};
 }
 async function runCatalogChecks(ids,{signal=null,onProgress=null}={}){
  const context=terminalContext();
  if(!context)throw Error('Verify the selected target before running checks.');
  if(busy)throw Error('Terminal is busy with another check.');
  busy=true;sync();
  let log=null;
  const results=[];
  const current=()=>!signal?.aborted&&terminalProject===context.scope&&project.target===context.target&&project.probe===context.probe&&!project.pending&&
   (log===null||log===drydockTerminalSequence);
  try{
   await loadCommands();
   const items=[...new Set(ids)].map(id=>available.get(id));
   if(!items.length||items.length>4||items.some(item=>!item))throw Error('Select supported read-only checks from the command catalog.');
   if(!current())throw Error('The target or project changed. No remaining checks were run.');
   log=beginDrydockTerminal(targetNames[context.target],'Read-only checks · '+items.map(i=>i.Label).join(', '));
   for(const item of items){
    if(!current())throw Error('The target or project changed. No remaining checks were run.');
    writeDrydockTerminal(log,item.Command,null,true);
    const notify=(status,line)=>onProgress?.({log,id:item.ID,command:item.Command,status,line});
    notify('running');
    let result,streamed=false;
    try{result=await streamTerminalCheck({target:context.target,id:item.ID,...context.profile},signal||undefined,line=>{
     if(!current()||!line)return;
     streamed=true;
     writeDrydockTerminal(log,line);
     notify('output',line);
    });}
    catch(error){
     if(current()){
      writeDrydockTerminal(log,error.message||'Could not complete this check.');
      document.dispatchEvent(new Event('drydock:check-failed'));
     }
     notify(signal?.aborted?'cancelled':'failed');
     results.push({id:item.ID,status:'failed',output:'',command:item.Command});
     break;
    }
    if(!current()){notify('cancelled');throw Error('The target or project changed. No remaining checks were run.');}
    if(!streamed&&result.Output){
     writeDrydockTerminal(log,result.Output);
     notify('output',result.Output);
    }else if(streamed&&result.Output?.endsWith('[Output truncated]')){
     writeDrydockTerminal(log,'[Output truncated]');
     notify('output','[Output truncated]');
    }
    const status=result.Status==='completed'?'completed':'nonzero';
    notify(status);
    writeDrydockTerminal(log,status==='completed'?'Completed · no changes made.':'Command returned a nonzero status.');
    let measured=String(result.Output||'').trim();
    if(item.ID==='disk'){
     const fields=measured.split('\n').at(-1)?.trim().split(/\s+/)||[];
     measured=fields.length>=5?'Filesystem usage: '+fields[4]+' used; '+fields[3]+' available.':'';
    }
    results.push({id:item.ID,status,command:item.Command,output:maybeCredential.test(measured)?'':measured.replace(/[^\x20-\x7e\n]/g,'').slice(0,390)});
   }
   return {target:context.target,log,results};
  }finally{busy=false;sync();}
 }
 window.drydockTerminal={runCatalogChecks,addReceipt:terminalReceipt,liveReceipt:terminalLiveReceipt,hasManualShell:()=>manualShellActive,isBusy:()=>busy,verified:()=>!!terminalContext()};
 menu.addEventListener('click',()=>{
  if(locked())return;
  controls.hidden=!controls.hidden;
  menu.setAttribute('aria-expanded',String(!controls.hidden));
  if(controls.hidden)return;
  server.value=project.target;sync();loadCommands();
  (verified()?command:server).focus();
 });
 server.addEventListener('change',sync);
 command.addEventListener('change',sync);
 connect.addEventListener('click',async()=>{
  if(locked()||!server.value||busy||project.pending)return;
  const target=server.value;
  const id=beginDrydockTerminal(targetNames[target],'Checking connection · read-only');
  busy=true;sync();
  try{
   await checkTarget(target);
   const report=project.target===target?project.probe:null;
   writeDrydockTerminal(id,report?.reachable?
    'Connected · '+report.os+' / '+report.architecture+' · '+report.cpu+' CPUs':
    'Connection was not verified. Open Server Status for details.');
  }finally{busy=false;sync();if(verified())command.focus();}
 });
 document.addEventListener('drydock:target',event=>{
  if(controls.hidden||!busy)server.value=event.detail.target;
  sync();
 });
 document.addEventListener('drydock:repo',refreshGate);
 document.addEventListener('drydock:workflow-changed',refreshGate);
 form.addEventListener('submit',async event=>{
  event.preventDefault();
  const item=available.get(command.value);
  if(!item||!verified()||busy)return;
  const card=showMessage(thread,'assistant','Running a read-only check in Terminal…');
  const status=card.querySelector('.message-text');
  const onProgress=terminalLiveReceipt(card);
  try{
   const report=await runCatalogChecks([item.ID],{onProgress});
   status.textContent=report.results.every(result=>result.status==='completed')?
    'Terminal check finished. Nothing changed.':'The Terminal check did not complete.';
  }catch(error){
   status.textContent=error.message||'The command could not be completed.';
   hint.textContent=status.textContent;
  }

 });
}
