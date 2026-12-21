'use strict';
{
 const library=document.getElementById('integration-library');
 const search=document.getElementById('integration-search');
 const pinnedOnly=document.getElementById('integration-pinned-only');
 const items=document.getElementById('integration-items');
 const status=document.getElementById('integration-target');
 const connect=document.getElementById('integration-connect');
 const reload=document.getElementById('integration-reload');
 const pinKey='drydock.integration-pins.v1';
 const isID=id=>typeof id==='string'&&/^[a-zA-Z0-9][a-zA-Z0-9+-]{0,63}$/.test(id);
 const pins=new Set();
 try{
  const saved=JSON.parse(localStorage.getItem(pinKey)||'[]');
  if(Array.isArray(saved))saved.slice(0,100).filter(isID).forEach(id=>pins.add(id));
 }catch(_){}
 let catalog=null, loading=false, failed=false, targetVersion=0, actualTarget=project.target;
 const cards=new Map();
 let targetChoice=null;
 const handBack=()=>document.dispatchEvent(new CustomEvent('drydock:continue-deployment'));
 const button=(parent,label,action)=>{
  const b=add('button',label,parent,'rail-action');
  b.type='button';b.addEventListener('click',action);return b;
 };
 const verified=()=>!!(project.target&&project.probe?.reachable&&!project.pending);
 const targetLabel=()=>targetNames[project.target]||'No target selected';
 const sameTarget=stamp=>stamp===targetVersion;
 const clean=value=>typeof value==='string'?value:'';
 function remind(tool,message){
  if(message)document.dispatchEvent(new CustomEvent('drydock:optional-tool',{detail:{label:tool.Label,message:message.slice(0,280)}}));
 }
 function showTargetChoice(tool,choice){
  const card=cards.get(tool);
  if(!card)return;
  const {guided,check,plan}=card;
  guided.replaceChildren();
  if(project.pending){add('p','Checking '+targetLabel()+'… No package action has run.',guided,'muted');return;}
  if(verified()){
   add('p',targetLabel()+' is ready. Select '+(choice.intent==='prepare'?'Prepare install':'Check installed')+' when you’re ready; nothing has been installed.',guided,'muted');
   return;
  }
  add('p',project.target?'Connection is not verified. Check again or choose another target.':'Choose a target to check its connection first.',guided,'muted');
  const choices=add('div','',guided,'integration-actions');
  for(const target of ['local','aws','azure']){
   button(choices,targetNames[target],()=>chooseToolTarget(tool,target,choice.intent));
  }
  const current=choice.intent==='prepare'?plan:check;
  if(!guided.contains(document.activeElement)&&document.activeElement===current)choices.querySelector('button')?.focus();
 }
 async function chooseToolTarget(tool,target,intent){
  if(project.pending)return;
  const choice=targetChoice={id:tool.ID,target,intent};
  if(verified()&&project.target===target){showTargetChoice(tool,choice);return;}
  const log=beginDrydockTerminal(targetNames[target],'Check connection for '+tool.Label+' · read-only');
  try{
   await checkTarget(target,{quiet:true});
   if(targetChoice!==choice)return;
   if(project.target===target&&verified()){
    const message=targetNames[target]+' connection verified. '+tool.Label+' is optional; choose the next action explicitly.';
    writeDrydockTerminal(log,message);
    const card=cards.get(tool);
    (intent==='prepare'?card?.plan:card?.check)?.focus();
   }else writeDrydockTerminal(log,'Connection not verified. No tool check or install ran.');
   showTargetChoice(tool,choice);
  }catch(_){writeDrydockTerminal(log,'Connection could not be checked. No tool action ran.');}
 }
 function guideTarget(tool,intent){
  targetChoice={id:tool.ID,target:project.target,intent};
  showTargetChoice(tool,targetChoice);
 }
 function syncTarget(){
  status.textContent=project.pending?'Checking '+targetLabel()+'…':
   verified()?'Connected: '+targetLabel():
   project.target?'Connection not verified: '+targetLabel():'Choose a tool action to pick a target, or continue deployment.';
  connect.hidden=!project.target||verified();
  connect.disabled=project.pending;
  for(const [tool,card] of cards){
   if(card.check)card.check.disabled=project.pending||card.checkBusy;
   if(card.plan)card.plan.disabled=project.pending||card.planBusy;
   if(targetChoice?.id===tool.ID)showTargetChoice(tool,targetChoice);
  }
 }
 function savePin(tool,control){
  const pin=!pins.has(tool.ID);
  if(pin)pins.add(tool.ID);else pins.delete(tool.ID);
  try{localStorage.setItem(pinKey,JSON.stringify([...pins]));}
  catch(_){
   if(pin)pins.delete(tool.ID);else pins.add(tool.ID);
   status.textContent='Could not save the pin in this browser.';return;
  }
  control.setAttribute('aria-pressed',String(pin));
  control.textContent=pin?'Pinned':'Pin';
  if(pinnedOnly.checked)render();
 }
 async function detect(tool,buttonEl,result){
  if(buttonEl.disabled)return;
  if(!verified()){guideTarget(tool,'check');return;}
  targetChoice=null;
  const card=cards.get(tool);if(!card)return;
  card.guided.replaceChildren();card.checkBusy=true;
  card.review?.remove();card.review=null;
  const target=project.target, stamp=targetVersion;
  const log=beginDrydockTerminal(targetLabel(),'Check '+tool.Label+' · read-only');
  buttonEl.disabled=true;result.textContent='Checking on '+targetLabel()+'…';
  try{
   const data=await localPost('/api/integrations/check',{target,id:tool.ID});
   const text=clean(data.Output)||clean(data.Status)||'No result returned.';
   writeDrydockTerminal(log,text);
   if(sameTarget(stamp)){
    result.textContent=text;
    if(data.Status==='missing'&&tool.Mode==='apt'&&target!=='local'){
     card.review=button(result.parentElement.querySelector('.integration-actions'),'Review Ubuntu install',()=>card.plan?.click());
     remind(tool,'Not found on '+targetNames[target]+'. Review an optional install in the Tool Library, or continue deployment.');
    }else if(data.Status==='missing'&&tool.Mode==='apt'){
     result.textContent+=' Local installation is guide-only; no package action ran.';
     remind(tool,'Not found on this computer. Use the official guide if you need it; nothing was installed.');
    }else if(data.Status==='missing'){
     remind(tool,'Not found on '+targetNames[target]+'. Follow the official guide only if this deployment needs it.');
    }else if(data.Status==='found'){
     remind(tool,'Found on '+targetNames[target]+'. Setup and authentication were not verified.');
    }else if(data.Status==='manual'){
     remind(tool,'This integration uses separate setup; see the Tool Library for guidance.');
    }
   }
  }catch(error){
   writeDrydockTerminal(log,error.message||'Could not verify tool status.');
   if(sameTarget(stamp))result.textContent=error.message||'Could not verify tool status.';
  }finally{card.checkBusy=false;if(sameTarget(stamp))buttonEl.disabled=project.pending;}
 }
 function approvePrompt(tool,plan,box,stamp){
  const fields=add('dl','',box,'integration-plan-fields');
  for(const [name,value] of [
   ['Exact target',plan.Host],['Package',plan.Package],['Plan fingerprint',plan.Digest]
  ]){
   add('dt',name,fields);add('dd',Array.isArray(value)?value.join(', '):clean(value),fields);
  }
  const detail=document.createElement('details');box.append(detail);
  add('summary','Review the exact install recipe',detail);
  appendCodeBlock(detail,plan.Recipe,'Shell · approved package recipe',false);
  const consent=add('label','',box,'approval-check');
  const checkbox=add('input','',consent);checkbox.type='checkbox';
  const sideEffects=tool.ID==='caddy';
  const extra=sideEffects?' I understand Caddy may start automatically and open a listening socket on this server.':plan.Warning?' I accept the consequences described above.':'';
  add('span','I approve installing the reviewed package on '+plan.Host+'.'+extra,consent);
  const msg=add('p','Approval is single use and bound to the reviewed target and package.',box,'muted');
  msg.setAttribute('role','status');
  const apply=button(box,'Approve and install',async()=>{
   if(!checkbox.checked||!sameTarget(stamp)||!verified()||apply.disabled)return;
   apply.disabled=checkbox.disabled=true;
   msg.textContent='Submitting approved plan…';
   const log=beginDrydockTerminal(plan.Host,tool.Label+' install · approved plan');
   let previous='', cursor=0;
   const show=job=>{
    const detail=clean(job.Detail)||clean(job.State);
    const events=Array.isArray(job.Terminal)?job.Terminal:[];
    for(;cursor<events.length;cursor++)writeDrydockTerminal(log,clean(events[cursor].Text),events[cursor].At);
    if(detail!==previous){writeDrydockTerminal(log,detail);previous=detail;}
    if(sameTarget(stamp))msg.textContent=detail;
   };
   try{
    let job=await localPost('/api/integrations/approve',{id:plan.ID,digest:plan.Digest,host:plan.Host});
    show(job);
    for(let i=0;job.State==='installing'&&i<96;i++){
     await new Promise(resolve=>setTimeout(resolve,2000));
     const response=await fetch('/api/integrations/status?id='+encodeURIComponent(plan.ID),{headers:{'X-Drydock-Conversation':'1'},cache:'no-store'});
     if(!response.ok)throw Error('Could not verify current install state. Check the target before retrying.');
     job=await response.json();show(job);
    }
    if(job.State==='installing')throw Error('Installation still running at last check. Verify before retrying.');
    if(sameTarget(stamp)&&['verified','unchanged','unverified'].includes(job.State))
     remind(tool,clean(job.Detail)||'See the Tool Library for the installation result.');
   }catch(error){
    const note=error.message||'Could not confirm execution. Check the target before retrying.';
    writeDrydockTerminal(log,note);if(sameTarget(stamp))msg.textContent=note;
   }
  });
  apply.disabled=true;
  checkbox.addEventListener('change',()=>{apply.disabled=!checkbox.checked||!sameTarget(stamp)||!verified();});
 }
 async function prepare(tool,control,box){
  if(control.disabled)return;
  if(!verified()){guideTarget(tool,'prepare');return;}
  targetChoice=null;
  const card=cards.get(tool);if(!card)return;
  card.guided.replaceChildren();
  if(project.target==='local'){
   box.replaceChildren();
   const note='Drydock prepares APT installs only for a configured Ubuntu SSH server. Use the official guide for this computer; nothing was installed.';
   add('p',note,box,'muted');
   writeDrydockTerminal(beginDrydockTerminal(targetLabel(),tool.Label+' · guide only'),note);
   remind(tool,'Local install is guide-only. Nothing was installed.');
   return;
  }
  card.planBusy=true;
  const target=project.target, stamp=targetVersion;
  box.replaceChildren();control.disabled=true;
  const msg=add('p','Checking target, exact package, and local rehearsal…',box);
  msg.setAttribute('role','status');
  const log=beginDrydockTerminal(targetLabel(),'Prepare '+tool.Label+' · no install');
  try{
   const plan=await localPost('/api/integrations/plan',{target,id:tool.ID});
   const note=clean(plan.Detail)||'Plan could not be verified.';
   writeDrydockTerminal(log,note);
   if(!sameTarget(stamp))return;
   msg.textContent=note;
   const warning=clean(plan.Warning)||(tool.ID==='caddy'&&plan.Recipe?'Installing Caddy may start its service automatically and open listening sockets. Review port exposure before approving.':'');
   if(warning){
    const callout=add('p','Service warning: '+warning,box,'integration-result');
    callout.setAttribute('role','note');writeDrydockTerminal(log,warning);
   }
   if(plan.State==='unchanged')remind(tool,note);
   else if(plan.State==='awaiting-approval')remind(tool,'An optional install plan is ready for separate review. Nothing was installed.');
   else if(plan.State==='blocked')remind(tool,note);
   if(plan.State==='awaiting-approval'&&plan.Target===target&&plan.ID&&plan.Host&&plan.Recipe&&plan.Digest)
    approvePrompt(tool,plan,box,stamp);
   else if(plan.Recipe){
    const review=document.createElement('details');box.append(review);
    add('summary','Review planned code (not approved)',review);
    if(plan.Host&&plan.Package)add('p',plan.Package+' on '+plan.Host,review);
    appendCodeBlock(review,plan.Recipe,'Shell · review only',false);
   }
  }catch(error){
   writeDrydockTerminal(log,error.message||'Could not prepare the plan.');
   if(sameTarget(stamp))msg.textContent=error.message||'Could not prepare the plan.';
  }finally{card.planBusy=false;if(sameTarget(stamp))control.disabled=project.pending;}
 }
 function render(){
  items.replaceChildren();cards.clear();
  reload.hidden=!failed;
  if(!catalog){add('p',failed?'Could not load the tool library.':'Loading tools…',items,'muted');syncTarget();return;}
  const query=search.value.trim().toLowerCase();
  const matched=catalog.filter(tool=>(!pinnedOnly.checked||pins.has(tool.ID))&&
   [tool.Label,tool.Category,tool.ID].map(clean).join(' ').toLowerCase().includes(query));
  if(!matched.length)add('p','No tools match this filter.',items,'muted');
  for(const tool of matched){
   const card=add('article','',items,'integration-library-card');
   const header=add('div','',card,'integration-library-head');
   add('strong',tool.Label,header);
   const pin=button(header,pins.has(tool.ID)?'Pinned':'Pin',()=>savePin(tool,pin));
   pin.setAttribute('aria-label','Pin '+tool.Label);
   pin.setAttribute('aria-pressed',String(pins.has(tool.ID)));
   const description={
    apt:'Approval-gated Ubuntu installer',
    docker:'Existing approval-gated Docker workflow',
    guided:'Detection and guidance only; no installer'
   }[tool.Mode]||'No installer connected';
   add('small',clean(tool.Category)+' · '+description,card);
   if(clean(tool.Summary))add('p',tool.Summary,card,'muted');
   const actions=add('div','',card,'integration-actions');
   const guided=add('div','',card);
   const result=add('p','',card,'integration-result');result.setAttribute('role','status');
   const planBox=add('div','',card,'integration-plan');
   const check=button(actions,'Check installed',()=>detect(tool,check,result));
   const plan=tool.Mode==='apt'?button(actions,'Prepare install',()=>prepare(tool,plan,planBox)):null;
   if(tool.Mode==='docker')button(actions,'Open Docker workflow',()=>{
    document.dispatchEvent(new CustomEvent('drydock:tool',{detail:'docker'}));
   });
   try{
    const guide=new URL(tool.Guide);
    if(guide.protocol==='https:'&&!guide.username&&!guide.password){
     const link=add('a','Official guide ↗',actions);
     link.href=guide.href;link.target='_blank';link.rel='noopener noreferrer';
    }
   }catch(_){}
   button(actions,'Continue deployment',handBack);
   cards.set(tool,{check,plan,guided,review:null,checkBusy:false,planBusy:false});
  }
  syncTarget();
 }
 async function load(){
  if(catalog||loading)return;
  loading=true;failed=false;render();
  try{
   const response=await fetch('/api/integrations/catalog',{headers:{'X-Drydock-Conversation':'1'},cache:'no-store'});
   if(!response.ok)throw Error();
   const data=await response.json();
   if(!Array.isArray(data))throw Error();
   catalog=data.filter(item=>item&&isID(item.ID)&&clean(item.Label));
  }catch(_){failed=true;}
  finally{loading=false;render();}
 }
 connect.addEventListener('click',()=>{if(project.target&&!project.pending)checkTarget(project.target,{quiet:true});});
 reload.addEventListener('click',load);
 library.addEventListener('toggle',()=>{if(library.open)load();});
 search.addEventListener('input',render);
 pinnedOnly.addEventListener('change',render);
 document.getElementById('integration-open-settings').addEventListener('click',()=>{
  document.dispatchEvent(new CustomEvent('drydock:panel',{detail:'tools'}));library.open=true;search.focus();
 });
 document.addEventListener('drydock:integration',event=>{
  if(!isID(event.detail))return;
  document.dispatchEvent(new CustomEvent('drydock:panel',{detail:'tools'}));
  library.open=true;
  pinnedOnly.checked=false;
  search.value=event.detail;
  load();render();search.focus();
 });
 document.addEventListener('drydock:target',()=>{
  if(project.target!==actualTarget){actualTarget=project.target;targetVersion++;if(targetChoice?.target!==actualTarget)targetChoice=null;render();}
  else syncTarget();
 });
}
