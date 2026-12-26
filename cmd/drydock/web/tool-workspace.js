'use strict';

const browserTools={
 app:['Application','Project port'],jenkins:['Jenkins','8080'],grafana:['Grafana','3000'],
 prometheus:['Prometheus','9090'],custom:['Other tool','Choose port'],docker:['Docker','Terminal']
};
function verifiedDashboards(project){
 const views=new Map();
 if(project?.Config?.Warehouse||project?.Steps?.some(s=>['unknown','failed','restored'].includes(s.State)))return [];
 for(const step of project?.Steps||[]){
  const port=project.ExecutionPins?.[step.ID]?.DashboardPort;
  if(step.State==='verified'&&Number.isInteger(port)&&port>=1024&&port<=65535)views.set(port,{tool:step.Tool,port});
 }
 return [...views.values()];
}
function toolActivity(project,tool){
 if(!project)return [];
 const all=(project.Events||[]).filter(e=>e.Run===project.Run&&['command','running','step'].includes(e.Kind));
 if(tool==='app'||tool==='custom')return all;
 const phases=project.Config?.Warehouse?({jenkins:['build'],docker:['images','cluster','lab-setup'],grafana:['verify'],prometheus:['verify']})[tool]||[]:[];
 const steps=new Set([...phases,...(project.Steps||[]).filter(s=>s.Tool===tool).map(s=>s.ID)]);
 return all.filter(e=>e.Tool===tool||steps.has(e.Step)||e.Text.toLowerCase().includes(tool));
}
function createToolWorkspace(ctx){
 const {get,button,row,text,small,dialog,modal,views,health,renderChat,newChat}=ctx;
 const bridge=window.drydockToolView;
 let sessionEvents=[],eventKey='';
 function note(message,context=''){
  if(eventKey!==identity()){sessionEvents=[];eventKey=identity();}
  sessionEvents.unshift({tool:selected,At:new Date(),Kind:'view',Step:'Tool view',Text:message,context});
  sessionEvents.length=Math.min(40,sessionEvents.length);
  renderActivity();
 }
 let seq=0,lastKey='',selected='app',live=false,interactive=false,guided=false,timer,port=0,commandAbort,ownedShell=false;
 let dashboard='';
 const viewName=()=>dashboard||browserTools[selected][0];
 const pane=add('section','',document.getElementById('overview'),'tv-pane');pane.id='tool-workspace';pane.hidden=true;
 panes.console=pane;
 const tab=button(document.getElementById('workspace-tabs'),'Tool view',()=>open());
 document.getElementById('chat-tab').after(tab);tab.id='tool-tab';workflowIcon(tab,'terminal');
 const toolbar=row(pane,'tv-toolbar');
 const choices=row(toolbar,'tv-choices');
 const tabs={};
 for(const [id,[name]] of Object.entries(browserTools)){
  const b=tabs[id]=button(choices,name,()=>open(id),'tv-choice');
  b.dataset.tool=id;b.title=name;b.setAttribute('aria-label',name);
  const mark=add('span','',b,'tv-mark');b.prepend(mark);
  roadmapLogo(mark,roadmapTool(id==='app'?'server':id));
 }
 const closeButton=button(toolbar,'×',()=>selectWorkspaceTab('chat'),'plain tv-close');
 closeButton.setAttribute('aria-label','Close tool view');
 const controls=row(pane,'tv-controls');
 const surface=add('section','',pane,'tv-surface');
 const main=add('div','',surface,'tv-page');
 const rail=add('aside','',surface,'tv-rail');
 const heading=add('strong','',rail);
 const events=add('div','',rail,'tv-events');
 const footer=row(rail);
 button(footer,'Ask in chat',()=>{
  const last=eventKey===identity()&&sessionEvents.find(e=>e.tool===selected&&e.context);
  selectWorkspaceTab('chat');
  promptInput.value=(last?last.context+' ':'')+'Explain the latest '+viewName()+' activity and what to check next.';
  newChat();
 });
 button(footer,'Full log',()=>{selectWorkspaceTab('chat');views.open('logs');});
 const identity=()=>[get()?.ID,get()?.Run,get()?.Target?.checkedAt].join(':');
 function record(label,detail){
  views.summary(label,detail);
  renderChat();
 }
 function renderActivity(){
  const data=toolActivity(get(),dashboard||selected);
  if(eventKey===identity())data.push(...sessionEvents.filter(e=>e.tool===selected).reverse());
  heading.textContent=(get()?.Active?'Run in progress':'Activity')+' · '+data.length;
  const latest=data.sort((a,b)=>new Date(b.At)-new Date(a.At)).slice(0,24);
  events.replaceChildren();
  for(const item of latest){
   const line=add('div','',events,'tv-event');
   small(line,new Date(item.At).toLocaleTimeString()+' · '+(item.Step||item.Kind));
   add(item.Kind==='command'?'code':'span',(item.Kind==='command'?'$ ':'')+item.Text,line);
  }
  if(!latest.length)small(events,'Actions for this tool appear here as they happen.');
 }
 function update(){
  if(activeTab!=='console')return;
  if(lastKey!==identity()){selectWorkspaceTab('chat');return;}
  renderActivity();
 }
 function disconnect(){
  seq++;clearTimeout(timer);commandAbort?.abort();commandAbort=null;
  live=interactive=false;
  if(bridge)void bridge.call('close');
  if(ownedShell){ownedShell=false;manualShellStop.click();detachWorkflowShell();}
 }
 function panel(title,info){
  main.replaceChildren();
  const box=add('div','',main,'tv-placeholder');
  const mark=add('span','',box,'tv-brand');roadmapLogo(mark,roadmapTool(selected==='app'?'server':selected));
  add('h3',title,box);text(box,info);
  return box;
 }
 function offline(message){
  disconnect();
  if(activeTab!=='console')return;
  showControls();
  note('Connection failed','The selected tool did not open.');
  const box=panel('View unavailable',message);
  if(bridge&&selected!=='docker')button(box,'Try again',()=>connect(false),'primary');
  button(box,'Check connections',()=>{selectWorkspaceTab('chat');views.open('connections');});
 }
 function layout(){
  if(!interactive||!bridge)return;
  const b=main.getBoundingClientRect();
  const hidden=document.hidden||activeTab!=='console'||document.querySelector('dialog[open],#setup-panel:not([hidden]),#btw-panel:not([hidden])')||
   ![[b.left+4,b.top+4],[b.right-4,b.bottom-4],[b.left+4,b.bottom-4],[b.right-4,b.top+4]].every(([x,y])=>main.contains(document.elementFromPoint(x,y)));
  void bridge.call('layout',hidden?null:{x:b.x+2,y:b.y+2,width:b.width-4,height:b.height-4});
 }
 function warn(shell){
  const revision=seq;
  const body=dialog(shell?'Open an interactive shell?':'Enable interactive access?');
  text(body,shell?'Commands run directly on this machine and can change services or delete data.':'You can sign in and change this service. Edits take effect immediately and can affect other users.');
  if(!shell)small(body,'Activity shows page changes and control types. Text, field values and addresses are never recorded.');
  text(body,'These actions bypass deployment review and rollback. Use the approved workflow for infrastructure changes.');
  small(body,'Input stays out of chat. Close the tool tab to end this session.');
  const actions=row(body);
  button(actions,'Stay read-only',()=>modal.close());
  button(actions,shell?'Open shell':'Enable interaction',async()=>{
   modal.close();
   if(revision!==seq||activeTab!=='console')return;
   if(shell)await privateShell();else await connect(true);
  },'danger');
 }
 function showControls(){
  controls.replaceChildren();
  const state=get(),target=state?.Target;
  const name=viewName();
  const badge=add('strong',interactive?'Interactive':'Read-only',controls,'tv-mode');
  badge.dataset.edit=String(interactive);
  const destination=target?.target==='local'?'This computer':target?(selected==='docker'?'SSH · '+target.os:'SSH · loopback'):'Choose a server';
  small(controls,destination+(port?' · :'+port:''));
  if(selected==='docker')return;
  if(interactive)button(controls,'Return to read-only',()=>connect(false),'primary');
  else if(live){
   const pointer=button(controls,guided?'End guide':'Guide me',()=>{guided=!guided;note(guided?'Guided pointer on':'Guided pointer off');showControls();});
   pointer.setAttribute('aria-pressed',String(guided));
   button(controls,'Refresh',()=>connect(false));
   if(!state.Preview)button(controls,'Interact',()=>warn(false));
  }
  main.setAttribute('aria-label',name+(interactive?' interactive browser':' read-only preview'));
 }
 async function snapshot(version,canvas){
  const result=await bridge.call('snapshot',{guided});
  if(seq!==version)return;
  if(result.image){
   const bitmap=await createImageBitmap(new Blob([result.image],{type:'image/jpeg'}));
   if(seq!==version){bitmap.close();return;}
   canvas.width=bitmap.width;canvas.height=bitmap.height;
   const c=canvas.getContext('2d');c.drawImage(bitmap,0,0);bitmap.close();
   if(guided){
    const labels=['Navigation','Main workspace','Available control'];
    const points=result.points.map((point,i)=>point&&{point,label:labels[i]}).filter(Boolean);
    if(points.length){
     const {point:[u,v],label}=points[Math.floor(Date.now()/4000)%points.length];
     const x=u*canvas.width/1000,y=v*canvas.height/1000;
     c.save();c.translate(x,y);c.fillStyle='#1259d6';c.strokeStyle='white';c.lineWidth=3;
     const cursor=new Path2D('M0 0L6 33L14 24L24 38L31 33L21 20L34 18Z');
     c.fill(cursor);c.stroke(cursor);c.restore();
     const left=Math.min(canvas.width-230,x+26),top=Math.min(canvas.height-42,y+31);
     c.fillStyle='#1259d6';c.beginPath();c.roundRect(left,top,214,38,9);c.fill();
     c.font='bold 18px system-ui';c.fillStyle='white';c.fillText(label,left+12,top+25);
    }
    canvas.nextElementSibling.textContent=points.length?'Guided view · The pointer highlights the page. It never clicks or types.':'No visible controls to highlight. Review the activity alongside this page.';
   }
   canvas.nextElementSibling.hidden=!guided;
  }
  timer=setTimeout(()=>snapshot(version,canvas).catch(()=>{if(version===seq)offline('The live preview stopped. Reopen it to refresh.');}),guided?1250:3000);
 }
 async function connect(edit){
  disconnect();const version=seq,state=get();
  if(!state?.Target||!bridge)return offline('Open a connected project in Drydock Desktop to view a service.');
  showControls();
  panel('Connecting to '+viewName(),'Checking the selected project and private listener…');
  try{
   await health.requireConnection(true);
   if(seq!==version)return;
   const r=await bridge.call('open',{project:state.ID,run:state.Run,tool:selected,port,interactive:edit});
   if(version!==seq)return;
   if(r.error||!r.port)return offline(r.error||'The service did not respond. Check the selected port.');
   port=Number(r.port);interactive=edit;live=true;
   showControls();main.replaceChildren();
   note((edit?'Interactive session opened':'Opened read-only preview')+' · HTTP '+r.status,'The tool page opened with HTTP '+Number(r.status)+'.');
   record(viewName()+' · '+(edit?'Interactive':'Read-only'),'HTTP '+r.status+' on port '+port+'. Page contents and input stay private.');
   if(edit){layout();return;}
   const canvas=add('canvas','',main,'tv-frame');
   canvas.setAttribute('aria-label','Live page preview, refreshed every few seconds');
   small(main,'').hidden=true;
   await snapshot(version,canvas);
  }catch(e){if(version===seq)offline(e.message);}
 }
 async function privateShell(){
  const version=seq,t=get()?.Target;
  try{
   await health.requireConnection(true);
   if(version!==seq)return;
   main.replaceChildren();const mount=add('div','',main,'tv-shell');
   await openWorkflowShell(mount,t);
   if(seq!==version){if(manualShellActive)manualShellStop.click();return;}
   if(!manualShellActive){await open('docker');return;}
   interactive=true;ownedShell=true;showControls();
   button(controls,'End shell',()=>open('docker'),'danger');
  }catch(e){if(version===seq)offline(e.message);}
 }
 async function docker(){
  const version=seq,t=get().Target;
  if(get().Config.Warehouse){
   const box=panel('Private Docker engine',get().Lab?.Closed?'The test engine was removed. Select Full log for the verified Docker steps.':'This lab has an isolated Docker socket. Follow its commands in Activity. Host checks below refer to the SSH account’s Docker installation.');
   if(get().Lab?.Closed)return;
   box.classList.add('tv-lab-note');
  }
  const out=add('pre','',main,'tv-terminal');out.setAttribute('role','log');out.tabIndex=0;
  out.textContent='Choose a read-only Docker check. Your private shell stays separate from this output.\n';
  const commands=await views.read('/api/terminal/commands');
  if(version!==seq)return;
  for(const [id,label] of [['docker-containers','Containers'],['docker-images','Images'],['docker-version','Version'],['docker-service','Service']]){
   const item=commands.find(c=>c.ID===id);if(!item)continue;
   button(controls,label,async()=>{
    if(commandAbort)return;
    const abort=commandAbort=new AbortController();
    const lines=[];
    const write=line=>{
     if(abort.signal.aborted||!line)return;
     const value=maybeCredential.test(line)?'[Sensitive output hidden]':line;
     lines.push(value);out.textContent=(out.textContent+value+'\n').slice(-48000);out.scrollTop=out.scrollHeight;
    };
    out.textContent+='\n$ '+item.Command+'\n';
    try{
     await health.requireConnection(true);
     if(version!==seq)return;
     const remote=t.target!=='local';
     const result=await streamTerminalCheck({target:t.target,id,...remote?{profile:t.sshScope,auth:t.sshAuth}:{}},abort.signal,write);
     if(version!==seq)return;
     if(!lines.length)write(result.Output);
     const brief=lines.join(' ').trim().slice(0,172);
     const status=result.Status==='completed'?'Completed':'Check failed';
     const context=brief.includes('Docker CLI is not installed')?'The Docker CLI was unavailable on the selected target.':brief.includes('Docker engine unavailable')?'The Docker engine was inaccessible to this account.':'Docker '+label.toLowerCase()+' check '+status.toLowerCase()+'.';
     note(item.Command+' · '+status,context);
     record('$ '+item.Command,status+' · '+(brief||'No rows returned.'));
     write(status);
    }catch(e){if(version===seq){write('Check failed · '+e.message);note(item.Command+' · Check failed');record('$ '+item.Command,'Check failed. Check the connection and Docker permissions.');}}
    finally{if(commandAbort===abort)commandAbort=null;}
   });
  }
  if(typeof shellBridge!=='undefined'&&shellBridge)button(controls,'Private shell',()=>warn(true));
  else small(controls,'Interactive shell requires Mac Desktop.');
 }
 async function open(tool,guide=false,previewOnly=false,requestedPort=0){
  disconnect();
  const state=get();
  selected=tool&&Object.hasOwn(browserTools,tool)?tool:state?.Preview?'app':state?.Config.CI==='jenkins'?'jenkins':state?.Config.Docker?'docker':'app';
  guided=guide;port=0;
  const known=verifiedDashboards(state);
  dashboard=selected==='custom'?known.find(v=>v.port===requestedPort)?.tool||'':'';
  const label=dashboard||browserTools.custom[0];
  tabs.custom.lastChild.textContent=label;tabs.custom.title=label;tabs.custom.setAttribute('aria-label',label);
  if(views.active)views.close();
  lastKey=identity();selectWorkspaceTab('console');
  for(const [id,b] of Object.entries(tabs))b.setAttribute('aria-pressed',String(id===selected));
  showControls();renderActivity();main.replaceChildren();
  if(!state?.Target){
   const box=panel('Connect a project','Choose the machine where your tools run. Services stay on their existing ports.');
   button(box,'Choose target',()=>{selectWorkspaceTab('chat');views.open('connections');},'primary');return;
  }
  if(selected==='docker'){try{await docker();}catch(e){offline(e.message);}return;}
  if(!bridge){panel('Use Drydock Desktop','The secure browser runs in the desktop app. Recorded tool activity is available here.');return;}
  if(selected==='custom'){
   if(dashboard){port=requestedPort;return connect(false);}
   const box=panel('Open another HTTP service','Enter the loopback port of a trusted dashboard on this target. The viewer lasts up to 15 minutes.');
   for(const entry of known)button(box,'View '+entry.tool+' · '+entry.port,()=>open('custom',false,false,entry.port));
   const input=add('input','',box);input.type='number';input.min='1024';input.max='65535';input.required=true;input.placeholder='Port';input.setAttribute('aria-label','HTTP service port');
   button(box,'Open read-only',()=>{if(input.reportValidity()){port=Number(input.value);return connect(false);}},'primary');return;
  }
  if(state.Config.Warehouse&&(selected!=='jenkins'||!state.Lab||state.Lab.Closed||state.Active!=='build')){
   panel('Recorded activity',state.Lab?.Closed?'The private lab was removed. The timeline shows what ran.':'Jenkins is available during the lab build. The other services are internal to Kubernetes.');return;
  }
  if(selected==='app'&&!state.Config.Port&&!state.Release?.HostPort&&!state.Preview){
   const box=panel('No application port yet','Choose a dashboard above or enter a trusted service port.');
   button(box,'Choose port',()=>open('custom'));return;
  }
  if(!tool||previewOnly){
   const box=panel(viewName(),'Open this project’s private HTTP service in read-only mode. No credentials are shared with chat.');
   button(box,'Open read-only',()=>connect(false),'primary');return;
  }
  await connect(false);
 }
 bridge?.onEnded(message=>{if(activeTab==='console'&&selected!=='docker')offline(message);});
 bridge?.onActivity(kind=>{
  if(!interactive||activeTab!=='console')return;
  const label=({link:'Followed a link',button:'Selected a button',form:'Submitted a form',page:'Navigated to another page',field:'Selected an input field'})[kind];
  if(label)note(label);
 });
 document.addEventListener('drydock:tab',({detail})=>{
  if(detail==='console')tab.setAttribute('aria-current','true');
  else {tab.removeAttribute('aria-current');if(lastKey){disconnect();lastKey='';main.replaceChildren();events.replaceChildren();}}
 });
 window.addEventListener('resize',layout);
 document.addEventListener('visibilitychange',layout);
 new ResizeObserver(layout).observe(main);
 new MutationObserver(layout).observe(document.body,{attributes:true,subtree:true,attributeFilter:['hidden','open']});
 return {open,update};
}
if(typeof module!=='undefined')module.exports={toolActivity,verifiedDashboards};
