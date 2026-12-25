'use strict';
{
 const library=document.getElementById('integration-library');
 const search=document.getElementById('integration-search');
 const pinnedOnly=document.getElementById('integration-pinned-only');
 const items=document.getElementById('integration-items');
 const status=document.getElementById('integration-target');
 const connect=document.getElementById('integration-connect');
 const reload=document.getElementById('integration-reload');
 const panel=document.getElementById('panel-tools');
 const connection=document.getElementById('integration-connection');
 const connectionName=document.getElementById('integration-connection-name');
 const connectionDetail=document.getElementById('integration-connection-detail');
 const connectionAction=document.getElementById('integration-connection-action');
 const filter=document.getElementById('integration-library-filter');
 const filterLabel=document.getElementById('integration-filter-label');
 const pinCount=document.getElementById('integration-pin-count');
 const total=document.getElementById('integration-library-total');
 const pager=document.getElementById('integrations-page');
 const previousPage=document.getElementById('integrations-prev');
 const nextPage=document.getElementById('integrations-next');
 const pageRange=document.getElementById('integrations-page-range');
 const pageSize=8;
 let page=0, expandedTool='';

 const tiles=[...panel.querySelectorAll('[data-integrations-group]')];
 const groups=new Map([
  ['code',['Source control','Runtime']],
  ['infra',['Infrastructure','Configuration']],
  ['build',['CI','CI/CD','Build tools']],
  ['delivery',['Containers','Delivery','Registries & artifacts']],
  ['monitor',['Monitoring']],
  ['edge',['Edge & networking','Security & quality']]
 ]);
 let group='';
 const pinKey='drydock.integration-pins.v1';
 const isID=id=>typeof id==='string'&&/^[a-zA-Z0-9][a-zA-Z0-9+-]{0,63}$/.test(id);
 const pins=new Set();
 try{
  const saved=JSON.parse(localStorage.getItem(pinKey)||'[]');
  if(Array.isArray(saved))saved.slice(0,100).filter(isID).forEach(id=>pins.add(id));
 }catch(_){}
 let catalog=null, loading=false, failed=false, targetVersion=0, actualTarget=project.target;
 const cards=new Map();
 const confirmed=()=>new Set(window.drydockWorkflow?.confirmedIntegrationIDs?.()||[]);
 const chosen=id=>confirmed().has(id);
 const pinned=id=>pins.has(id)||chosen(id);
 const handBack=()=>{
  selectWorkspaceTab('chat');
  document.dispatchEvent(new CustomEvent('drydock:continue-deployment'));
 };
 const projectPicks=document.getElementById('integration-project-picks');
 const stampNow=()=>JSON.stringify([targetVersion,project.repo,project.planSession,project.target,project.probe?.sshScope,project.probe?.sshAuth]);

 const button=(parent,label,action)=>{
  const b=add('button',label,parent,'rail-action');
  b.type='button';b.addEventListener('click',action);return b;
 };
 const verified=()=>!!(project.target&&project.probe?.reachable&&!project.pending);
 const targetLabel=()=>targetNames[project.target]||'No target selected';
 const sameTarget=stamp=>stamp===stampNow();
 const clean=value=>typeof value==='string'?value:'';
 function remind(tool,message){
  if(message)document.dispatchEvent(new CustomEvent('drydock:optional-tool',{detail:{label:tool.Label,message:message.slice(0,280)}}));
 }
 function integrationGuide(tool,intent,detail){
  guideAction(tool.Label,detail||('Verify a target, then return to Integrations and select '+(intent==='prepare'?'Prepare install. An install needs a matching rehearsal and exact-target approval.':'Check installed. The check is read-only.' )),{
   target:!detail,actionLabel:'Open '+tool.Label+' in Integrations',
   action:()=>document.dispatchEvent(new CustomEvent('drydock:integration',{detail:tool.ID}))
  });
 }
 function guideTarget(tool,intent){integrationGuide(tool,intent);}
 function syncTarget(){
  status.textContent=project.pending?'Checking '+targetLabel()+'…':
   verified()?'Connected: '+targetLabel():
   project.target?'Connection not verified: '+targetLabel():'Choose a tool action to pick a target, or continue deployment.';
  connect.hidden=!project.target||verified();
  connect.disabled=project.pending;
  const state=project.pending?'checking':verified()?'connected':project.target?'unverified':'no-target';
  connection.dataset.state=state;
  connectionName.textContent=targetLabel();
  connectionDetail.textContent={
   'checking':'Checking the connection…',
   'connected':'Ready for read-only tool checks.',
   'unverified':'Verify this connection to check installed tools.',
   'no-target':'Choose a server to check installed tools.'
  }[state];
  connectionAction.hidden=state==='checking';
  connectionAction.textContent=verified()?'Change target':project.target?'Verify':'Choose target';
  for(const [tool,card] of cards){
   if(card.check)card.check.disabled=project.pending||card.checkBusy;
   if(card.plan)card.plan.disabled=project.pending||card.planBusy;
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
  if(pinnedOnly.checked)render();else renderOverview();
 }
 async function detect(tool,buttonEl,result){
  if(buttonEl.disabled||!chosen(tool.ID))return;
  if(!verified()){guideTarget(tool,'check');return;}
  const card=cards.get(tool);if(!card)return;
  card.guided.replaceChildren();card.checkBusy=true;
  card.review?.remove();card.review=null;
  const target=project.target, stamp=stampNow();
  const log=beginDrydockTerminal(targetLabel(),'Check '+tool.Label+' · read-only');
  buttonEl.disabled=true;result.textContent='Checking on '+targetLabel()+'…';
  const operation=['pulumi','opentofu','terraform','ansible'].includes(tool.ID)?'infra-check':
   ['jenkins','github-actions','gitlab-runner','buildkite'].includes(tool.ID)?'ci-check':'';
  const milestone=operation?window.drydockMilestones?.begin(operation):null;
  let milestoneStatus='unverified';
  try{
   const data=await localPost('/api/integrations/check',{target,id:tool.ID,...(target==='local'?{}:{profile:project.probe?.sshScope||'',auth:project.probe?.sshAuth||''})});
   if(data.Status==='found'||data.Status==='missing')milestoneStatus='done';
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
  }finally{milestone?.(milestoneStatus);card.checkBusy=false;if(sameTarget(stamp))buttonEl.disabled=project.pending;}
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
  if(control.disabled||!chosen(tool.ID))return;
  if(!verified()){guideTarget(tool,'prepare');return;}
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
  const target=project.target, stamp=stampNow();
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
   if(plan.State==='blocked')button(box,'Review next step in chat',()=>integrationGuide(tool,'prepare',note+' Nothing has been installed. Once the blocker is resolved, prepare a fresh plan for the exact server.'));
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
 function addPulumiCheck(parent){
  if(!verified()||project.target==='local'||!project.probe?.sshScope)return;
  const stamp=stampNow();
  const form=add('form','',parent,'integration-pulumi-check');
  const folderLabel=add('label','Remote project folder',form);
  const folder=add('input','',folderLabel);folder.type='text';folder.placeholder='/home/ubuntu/project';folder.required=true;folder.maxLength=240;
  const stackLabel=add('label','Exact stack name',form);
  const stack=add('input','',stackLabel);stack.type='text';stack.placeholder='organization/project/stack';stack.required=true;stack.maxLength=160;
  const request=add('button','Check Pulumi stack · read-only',form,'rail-action');request.type='submit';
  const outcome=add('p','',form,'muted');outcome.setAttribute('role','status');
  form.addEventListener('submit',async e=>{
   e.preventDefault();
   if(request.disabled||!sameTarget(stamp)||!chosen('pulumi')||!verified()){outcome.textContent='The selected project or target changed. Reopen the check.';return;}
   const target=project.target,profile=project.probe.sshScope,auth=project.probe.sshAuth;
   request.disabled=true;outcome.textContent='Checking the named Pulumi stack…';
   const milestone=window.drydockMilestones?.begin('infra-check');
   let milestoneStatus='unverified';
   try{
    const result=await localPost('/api/integrations/pulumi-stack',{target,profile,auth,directory:folder.value.trim(),stack:stack.value.trim()});
    if(result.Status==='reachable')milestoneStatus='done';
    if(sameTarget(stamp)&&chosen('pulumi'))outcome.textContent=result.Output;
   }catch(error){if(sameTarget(stamp))outcome.textContent=error.message||'The stack could not be checked.';}
   finally{milestone?.(milestoneStatus);request.disabled=false;}
  });
 }
 function renderOverview(){
  const active=confirmed();
  const count=new Set([...pins,...active]).size;
  pinCount.textContent=count?'Pinned ('+count+')':'Pinned';
  projectPicks?.replaceChildren();
  if(projectPicks&&catalog)for(const tool of catalog.filter(tool=>active.has(tool.ID))){
   const row=add('div','',projectPicks,'integration-project-pick');
   add('strong',tool.Label,row);add('small','Pinned by your deployment plan',row,'muted');
   button(row,'Open tool checks',()=>openLibrary({query:tool.ID}));
  }
  total.textContent=catalog?catalog.length+' tools':'';
  filter.hidden=!group;
  for(const tile of tiles){
   const active=tile.dataset.integrationsGroup===group;
   tile.setAttribute('aria-pressed',String(active));
   if(active)filterLabel.textContent=tile.querySelector('.integration-tile-name').textContent;
  }
 }
 function render(){
  renderOverview();
  items.replaceChildren();cards.clear();
  reload.hidden=!failed;pager.hidden=true;
  if(!catalog){add('p',failed?'Could not load the tool library.':'Loading tools…',items,'muted');syncTarget();return;}
  const query=search.value.trim().toLowerCase();
  const matched=catalog.filter(tool=>(!group||groups.get(group).includes(tool.Category))&&(!pinnedOnly.checked||pinned(tool.ID))&&
   [tool.Label,tool.Category,tool.ID].map(clean).join(' ').toLowerCase().includes(query));
  if(!matched.length)add('p',pinnedOnly.checked&&!pins.size&&!confirmed().size?'No pinned tools yet. Browse the library and pin a tool to save it here.':'No tools match this filter.',items,'muted');
  page=Math.max(0,Math.min(page,Math.ceil(matched.length/pageSize)-1));
  const first=page*pageSize,end=Math.min(first+pageSize,matched.length);
  pager.hidden=!matched.length;
  previousPage.disabled=page===0;
  nextPage.disabled=end>=matched.length;
  pageRange.textContent=matched.length?(first+1)+'–'+end+' of '+matched.length:'';
  for(const tool of matched.slice(first,end)){
   const card=add('article','',items,'integration-library-card');
   const header=add('div','',card,'integration-library-head');
   const toggle=add('button','',header,'integration-tool-summary');
   toggle.type='button';toggle.setAttribute('aria-controls','integration-detail-'+tool.ID);
   const title=add('span','',toggle,'integration-tool-title');
   add('strong',tool.Label,title);add('small',tool.Category,title);
   const chevron=add('span','›',toggle,'integration-tool-chevron');chevron.setAttribute('aria-hidden','true');
   const selected=chosen(tool.ID);
   const pin=button(header,selected?'In plan':pins.has(tool.ID)?'Pinned':'Pin',()=>{if(!chosen(tool.ID))savePin(tool,pin);});
   pin.setAttribute('aria-label',selected?tool.Label+' is pinned by this plan':'Pin '+tool.Label);
   pin.setAttribute('aria-pressed',String(pinned(tool.ID)));
   if(selected){pin.disabled=true;pin.title='Confirmed in the current deployment plan';}
   const description={
    apt:'Approval-gated Ubuntu installer',
    docker:'Existing approval-gated Docker workflow',
    guided:'Detection and guidance only; no installer'
   }[tool.Mode]||'No installer connected';
   const detail=add('div','',card,'integration-tool-detail');
   detail.id='integration-detail-'+tool.ID;
   detail.hidden=expandedTool!==tool.ID;
   toggle.setAttribute('aria-expanded',String(!detail.hidden));
   toggle.addEventListener('click',()=>{
    expandedTool=detail.hidden?tool.ID:'';
    for(const [item,els] of cards){
     els.detail.hidden=expandedTool!==item.ID;
     els.toggle.setAttribute('aria-expanded',String(!els.detail.hidden));
    }
   });
   add('small',description,detail);
   if(clean(tool.Summary))add('p',tool.Summary,detail,'muted');
   const actions=add('div','',detail,'integration-actions');
   const guided=add('div','',detail);
   if(window.drydockFlow){
    button(actions,'Use in workflow',()=>window.drydockFlow.useTool(tool.ID));
    button(actions,'Skills',()=>window.drydockFlow.open('tools',{tool:tool.ID}));
    if(tool.Mode==='guided'&&tool.ID!=='jenkins')add('small','Checks availability. Installation depends on a supported adapter.',guided);
    cards.set(tool,{detail,toggle,check:null,plan:null,guided,review:null});
    continue;
   }
   if(!selected)add('p','Browsing only. Confirm this tool in Chat to unlock its project checks.',guided,'muted');
   if(selected)button(actions,'Troubleshoot '+tool.Label.replace(' & Compose',''),()=>{
    selectWorkspaceTab('chat');
    const task=showMessage(thread,'assistant',tool.Label+' is selected in this deployment plan.');
    add('p',verified()?'Target: '+targetLabel()+'. You can run the read-only installation check.':'Verify your deployment target before running checks.',task);
    if(verified())button(task,'Check installed on '+targetLabel(),()=>{if(chosen(tool.ID))check?.click();});
    if(tool.ID==='pulumi'){
     add('p','Pulumi stack checks need the remote project folder and exact stack name. No state export or secret values are shown.',task,'muted');
     addPulumiCheck(task);
    }
    button(task,'Return to deployment plan',handBack);
   });
   const result=add('p','',detail,'integration-result');result.setAttribute('role','status');
   const planBox=add('div','',detail,'integration-plan');
   const check=selected?button(actions,'Check installed',()=>detect(tool,check,result)):null;
   const plan=selected&&tool.Mode==='apt'?button(actions,'Prepare install',()=>prepare(tool,plan,planBox)):null;
   if(selected&&tool.Mode==='docker')button(actions,'Open Docker workflow',()=>{
    document.dispatchEvent(new CustomEvent('drydock:tool',{detail:'docker'}));
   });
   try{
    const guide=new URL(tool.Guide);
    if(guide.protocol==='https:'&&!guide.username&&!guide.password){
     const link=add('a','Official guide ↗',actions);
     link.href=guide.href;link.target='_blank';link.rel='noopener noreferrer';
    }
   }catch(_){}
   if(selected&&tool.Mode==='guided')button(actions,'Get setup guidance in chat',()=>integrationGuide(tool,'guide','Drydock can check for this tool, but has no installer for it. Use the official guide for the selected platform, then return to Integrations → Check installed. You can also choose a supported alternative and continue the deployment plan.'));
   if(selected)button(actions,'Return to deployment plan',handBack);
   cards.set(tool,{detail,toggle,check,plan,guided,review:null,checkBusy:false,planBusy:false});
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
 const registerForm=document.getElementById('integration-add-form');
 registerForm?.addEventListener('submit',async event=>{
  event.preventDefault();
  const control=registerForm.querySelector('[type=submit]'), result=document.getElementById('integration-add-result');
  if(control.disabled)return;
  const entry=Object.fromEntries([...new FormData(registerForm)].map(([k,v])=>[k,String(v).trim()]));
  control.disabled=true;result.textContent='Saving tool…';
  try{
   const saved=await localPost('/api/integrations/workspace-tool',entry);
   registerForm.reset();
   catalog=null;page=0;group='';pinnedOnly.checked=false;search.value=saved.ID;
   await load();
   result.textContent='Registered '+saved.Label+'. No tool was installed.';
  }catch(err){result.textContent=err.message||'Could not register this tool.';}
  finally{control.disabled=false;}
 });

 library.addEventListener('toggle',()=>{if(library.open)load();});
 const resetResults=()=>{page=0;expandedTool='';render();};
 search.addEventListener('input',resetResults);
 pinnedOnly.addEventListener('change',resetResults);
 function turnPage(delta){
  page+=delta;expandedTool='';render();
  if((delta<0?previousPage:nextPage).disabled)(delta<0?nextPage:previousPage).focus({preventScroll:true});
 }
 previousPage.addEventListener('click',()=>turnPage(-1));
 nextPage.addEventListener('click',()=>turnPage(1));
 function openLibrary({category='',onlyPins=false,query=''}={}){
  page=0;expandedTool=query;
  group=category;pinnedOnly.checked=onlyPins;search.value=query;library.open=true;
  load();render();
  const rail=document.getElementById('workspace-sidebar');
  const heading=rail.querySelector('.explorer-label');
  // Only move the sidebar, never the outer application/viewport.
  rail.scrollTop+=library.getBoundingClientRect().top-(heading||rail).getBoundingClientRect().bottom-6;
  search.focus({preventScroll:true});
 }
 document.getElementById('integration-browse').addEventListener('click',()=>openLibrary());
 document.getElementById('integration-show-pins').addEventListener('click',()=>openLibrary({onlyPins:true}));
 for(const tile of tiles)tile.addEventListener('click',()=>openLibrary({category:tile.dataset.integrationsGroup}));
 document.getElementById('integration-clear-filter').addEventListener('click',()=>{group='';resetResults();search.focus({preventScroll:true});});
 connectionAction.addEventListener('click',()=>{
  if(project.target&&!verified()){checkTarget(project.target,{quiet:true});return;}
  document.dispatchEvent(new CustomEvent('drydock:panel',{detail:'cloud'}));
 });
 document.addEventListener('drydock:open-tool-library',()=>{
  document.dispatchEvent(new CustomEvent('drydock:panel',{detail:'tools'}));openLibrary();
 });
 new MutationObserver(()=>{if(!panel.hidden&&!failed)load();}).observe(panel,{attributes:true,attributeFilter:['hidden']});
 renderOverview();syncTarget();
 for(const event of ['drydock:workflow-changed','drydock:plan-memory-changed','drydock:source-cleared'])document.addEventListener(event,render);
 document.addEventListener('drydock:integration',event=>{
  if(!isID(event.detail))return;
  document.dispatchEvent(new CustomEvent('drydock:panel',{detail:'tools'}));
  openLibrary({query:event.detail});
 });
 document.addEventListener('drydock:target',()=>{
  if(project.target!==actualTarget){actualTarget=project.target;targetVersion++;render();}
  else syncTarget();
 });
}
