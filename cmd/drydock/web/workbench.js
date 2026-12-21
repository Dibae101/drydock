'use strict';
{
 const workspace=document.getElementById('project-workspace');
 const rail=document.getElementById('workspace-sidebar');
 const divider=workspace.querySelector('[data-rail=right]');
 const buttons=[...workspace.querySelectorAll('[data-panel-toggle]')];
 const panels=new Map(buttons.map(button=>[button.dataset.panelToggle,document.getElementById(button.getAttribute('aria-controls'))]));
 const sidebarToggle=document.getElementById('sidebar-toggle');
 const sidebarTitle=document.getElementById('sidebar-title');
 const title={files:'EXPLORER',project:'PROJECT',tools:'INTEGRATIONS',status:'SERVER STATUS',settings:'SETTINGS'};
 let selected='files', remembered='files';
 function show(panel){
  if(panel!==null&&!panels.has(panel))return;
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
 for(const button of buttons)button.addEventListener('click',()=>show(selected===button.dataset.panelToggle?null:button.dataset.panelToggle));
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
 document.getElementById('status-target').addEventListener('click',()=>show('status'));
 const server=document.getElementById('selected-server');
 const statusText=document.getElementById('status-target-text');
 new MutationObserver(()=>{statusText.textContent=server.textContent;}).observe(server,{childList:true,subtree:true,characterData:true});
 statusText.textContent=server.textContent;
 const picker=document.getElementById('view-picker');
 const query=document.getElementById('view-query');
 const results=document.getElementById('view-results');
 const options=buttons.map(button=>[button.getAttribute('aria-label'),()=>show(button.dataset.panelToggle)]);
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
 document.getElementById('quick-open').addEventListener('click',()=>{query.value='';populate();picker.showModal();query.focus();});
 query.addEventListener('input',populate);
 query.addEventListener('keydown',event=>{if(event.key==='Enter'){event.preventDefault();results.querySelector('button')?.click();}});
 show('files');
}

const drydockTerminalPanel=document.getElementById('terminal-panel');
const drydockTerminalToggle=document.getElementById('terminal-toggle');
const drydockTerminalOutput=document.getElementById('terminal-output');
const drydockTerminalTarget=document.getElementById('terminal-target');
let drydockTerminalSequence=0;
function setDrydockTerminal(open){
 drydockTerminalPanel.hidden=!open;
 drydockTerminalToggle.setAttribute('aria-expanded',String(open));
}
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
