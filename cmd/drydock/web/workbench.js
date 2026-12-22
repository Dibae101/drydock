'use strict';
{
 const workspace=document.getElementById('project-workspace');
 const rail=document.getElementById('workspace-sidebar');
 const divider=workspace.querySelector('[data-rail=right]');
 const buttons=[...workspace.querySelectorAll('[data-panel-toggle]')];
 const panels=new Map(buttons.map(button=>[button.dataset.panelToggle,document.getElementById(button.getAttribute('aria-controls'))]));
 const sidebarToggle=document.getElementById('sidebar-toggle');
 const sidebarTitle=document.getElementById('sidebar-title');
 const title={files:'EXPLORER',project:'PROJECT',map:'TASK MAP',tools:'INTEGRATIONS',cloud:'CLOUD PLATFORMS',status:'SERVER STATUS',settings:'SETTINGS'};
 let selected=null, remembered='project';
 function show(panel){
  if(panel!==null&&!panels.has(panel))return;
  document.dispatchEvent(new Event('drydock:view-selected'));
  if(panel!==selected)rail.scrollTop=0;
  selected=panel;
  if(panel!==null){remembered=panel;sidebarTitle.textContent=title[panel];}
  sidebarToggle.setAttribute('aria-expanded',String(panel!==null));
  rail.hidden=divider.hidden=panel===null;
  workspace.classList.toggle('sidebar-closed',panel===null);
  for(const button of buttons){
   const active=button.dataset.panelToggle===panel;
   button.setAttribute('aria-expanded',String(active));
   panels.get(button.dataset.panelToggle).hidden=!active;
  }
 }
 const fileTabs=[...document.querySelectorAll('#files-view-picker [role=tab]')];
 function showFilesView(view,{focus=false}={}){
  if(!fileTabs.some(tab=>tab.dataset.filesView===view))return;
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
  if(!panels.has(event.detail))return;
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
 document.getElementById('status-target').addEventListener('click',()=>show(project.probe?.reachable&&!project.pending?'status':'cloud'));
 const statusTarget=document.getElementById('status-target');
 const statusText=document.getElementById('status-target-text');
 const connectionText=document.getElementById('status-connection-text');
 function setConnection(){
  const verified=!!(project.target&&project.probe?.reachable&&!project.pending);
  const connection=verified?'verified':project.pending?'checking':'no-target';
  statusTarget.dataset.connection=connection;
  statusTarget.title=verified?'Show server status':'Set up a deployment target';
  statusText.textContent=verified?'Target: '+targetNames[project.target]:project.pending?'Checking connection…':'Choose a deployment target';
  connectionText.textContent=verified?'Connected · read-only':'';
  connectionText.hidden=!verified;
 }
 document.addEventListener('drydock:target',setConnection);

 setConnection();
 const picker=document.getElementById('view-picker');
 const query=document.getElementById('view-query');
 const results=document.getElementById('view-results');
 const options=buttons.map(button=>[button.getAttribute('aria-label'),()=>show(button.dataset.panelToggle)]);
 options.push(['About Drydock',()=>document.getElementById('about-toggle').click()]);
 options.push(['Chat',()=>{selectWorkspaceTab('chat');document.getElementById('target-prompt').focus();}],['Terminal',()=>setDrydockTerminal(true)]);
 function populate(){
  const filter=query.value.trim().toLowerCase();
  results.replaceChildren();
  for(const [label,action] of options.filter(([label])=>label.toLowerCase().includes(filter))){
   const item=document.createElement('li');
   const button=document.createElement('button');
   button.type='button';button.textContent=label;
   button.addEventListener('click',()=>{picker.close();action();});
   item.append(button);results.append(item);
  }
 }
 function openPicker(){
  if(picker.open||document.querySelector('dialog[open]'))return;
  query.value='';populate();picker.showModal();query.focus();
 }
 document.getElementById('quick-open').addEventListener('click',openPicker);
 document.addEventListener('keydown',event=>{
  if(event.defaultPrevented||event.isComposing||!(event.metaKey||event.ctrlKey)||event.key.toLowerCase()!=='k'||document.querySelector('dialog[open]'))return;
  event.preventDefault();openPicker();
 });
 query.addEventListener('input',populate);
 query.addEventListener('keydown',event=>{if(event.key==='Enter'){event.preventDefault();results.querySelector('button')?.click();}});
 show(null);
}

const drydockTerminalPanel=document.getElementById('terminal-panel');
const drydockTerminalToggle=document.getElementById('terminal-toggle');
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
}
document.addEventListener('drydock:repo',resetTerminalOnProjectChange);
document.addEventListener('drydock:source-cleared',resetTerminalOnProjectChange);

function setDrydockTerminal(open){
 drydockTerminalPanel.hidden=!open;
 drydockTerminalToggle.setAttribute('aria-expanded',String(open));
}
// Navigation hides the dock without clearing output or interrupting a running check.
document.addEventListener('drydock:view-selected',()=>setDrydockTerminal(false));
document.getElementById('about-toggle').addEventListener('click',()=>setDrydockTerminal(false));
drydockTerminalToggle.addEventListener('click',()=>setDrydockTerminal(drydockTerminalPanel.hidden));
document.getElementById('status-terminal').addEventListener('click',()=>setDrydockTerminal(drydockTerminalPanel.hidden));
document.getElementById('terminal-close').addEventListener('click',()=>{setDrydockTerminal(false);drydockTerminalToggle.focus();});
function beginDrydockTerminal(target, command){
 const id=++drydockTerminalSequence;
 drydockTerminalTarget.textContent=target;
 drydockTerminalOutput.replaceChildren();
 setDrydockTerminal(true);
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
 async function runCatalogChecks(ids,{signal=null}={}){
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
    let result;
    try{result=await localPost('/api/terminal/run',{target:context.target,id:item.ID,...context.profile},signal||undefined);}
    catch(error){
     if(current())writeDrydockTerminal(log,error.message||'Could not complete this check.');
     results.push({id:item.ID,status:'failed',output:''});
     break;
    }
    if(!current())throw Error('The target or project changed. No remaining checks were run.');
    if(result.Output)writeDrydockTerminal(log,result.Output);
    const status=result.Status==='completed'?'completed':'nonzero';
    writeDrydockTerminal(log,status==='completed'?'Completed · no changes made.':'Command returned a nonzero status.');
    let measured=String(result.Output||'').trim();
    if(item.ID==='disk'){
     const fields=measured.split('\n').at(-1)?.trim().split(/\s+/)||[];
     measured=fields.length>=5?'Filesystem usage: '+fields[4]+' used; '+fields[3]+' available.':'';
    }
    results.push({id:item.ID,status,output:maybeCredential.test(measured)?'':measured.replace(/[^\x20-\x7e\n]/g,'').slice(0,390)});
   }
   return {target:context.target,results};
  }finally{busy=false;sync();}
 }
 window.drydockTerminal={runCatalogChecks,verified:()=>!!terminalContext()};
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
  try{await runCatalogChecks([item.ID]);}
  catch(error){hint.textContent=error.message||'The command could not be completed.';}

 });
}
