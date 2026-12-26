'use strict';

const workflowIcons={
 service:'M3 12h4l3-7 4 14 3-7h4',
 secrets:'M6 11h12v9H6zM8 11V8a4 4 0 0 1 8 0v3',
 search:'M17 10a7 7 0 1 1-14 0 7 7 0 0 1 14 0Zm-2 5 6 6',
 collapse:'M8 3h13v13M3 8h13v13H3zM6 14.5h7',
 trash:'M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13M10 10v7m4-7v7',
 plus:'M5 12h14m-7-7v14',
 review:'M5 4h14v16H5zM8 9h8m-8 5h5',
 projects:'M3 6h7l2 2h9v12H3zM3 10h18',
 terminal:'M4 6l6 6-6 6m9 0h7',
 logs:'M4 5h16M4 12h16M4 19h10',
 progress:'M4 6l2 2 4-4m3 2h7M4 13l2 2 4-4m3 2h7M4 20h16',
 cloud:'M6 18a4 4 0 0 1-1-8 7 7 0 0 1 13-1 4.5 4.5 0 0 1 0 9Z',
 ssh:'M3 3h18v7H3zM3 14h18v7H3zM7 6.5h1M7 17.5h1',
 files:'M3 5h7l2 3h9v12H3z',
 github:'M7 7v10m0-10a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5Zm0 15a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5Zm0-5c0-6 10-2 10-9m0 0a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5Z',
 tools:'M3 4h7v7H3zM14 4h7v7h-7zM3 15h7v6H3zM14 15h7v6h-7z',
 settings:'M3 7h3m5 0h10M3 17h10m5 0h3M6 7a2.5 2.5 0 1 0 5 0 2.5 2.5 0 1 0-5 0M13 17a2.5 2.5 0 1 0 5 0 2.5 2.5 0 1 0-5 0',
 dark:'M20 14A9 9 0 0 1 10 3a9 9 0 1 0 10 11Z',
 light:'M7 12a5 5 0 1 0 10 0 5 5 0 1 0-10 0M12 2v2m0 16v2M2 12h2m16 0h2M5 5l1 1m12 12 1 1M5 19l1-1M18 6l1-1',
 attach:'M19 12l-8 8a6 6 0 0 1-8-8l10-10a4 4 0 0 1 6 6l-9 9a2 2 0 0 1-3-3l8-8',
 connections:'M8 14l8-8M7 8l-3 3a6 6 0 0 0 9 8l2-2M17 16l3-3a6 6 0 0 0-9-8L9 7',
 errors:'M12 3 2 21h20L12 3Zm0 6v5m0 3v.2'
};
function workflowIcon(parent,name){
 const ns='http://www.w3.org/2000/svg',svg=document.createElementNS(ns,'svg'),path=document.createElementNS(ns,'path');
 svg.setAttribute('viewBox','0 0 24 24');svg.setAttribute('aria-hidden','true');
 svg.classList.add('fw-icon');
 path.setAttribute('d',workflowIcons[name]||workflowIcons.progress);
 svg.append(path);parent.prepend(svg);
 return svg;
}

function createWorkflowCards(ctx){
 const {$,main,connectionLine,health,recheck,row,button,title,text,small,group,field,date,api,panel,notice,send,get,chooseTarget,ssh,connectLocal,settings,renderFiles,renderProjects,renderRail,jenkinsSkills,useTool,renderChat}=ctx;
 const names={next:'Next step',progress:'Workflow roadmap',logs:'Run history',terminal:'Terminal',settings:'Settings',connections:'Connections',cloud:'Cloud & servers',aws:'Amazon Web Services',azure:'Microsoft Azure',ssh:'Linux server',tools:'Tools & skills',models:'Language model',projects:'Projects',files:'Project files',errors:'Troubleshooting',review:'Pending review',connectors:'Connected tools',help:'What can I ask?',service:'Your app',secrets:'Secret values'};
 let current=null,checks=[],controllers=new Set(),accounts={},intent=0;
 const bindings=t=>t.target==='local'?{target:t.target}:{target:t.target,auth:t.sshAuth,profile:t.sshScope};
 const targetLabel=t=>t?.target==='aws-account'?'AWS account '+t.account+' · '+t.region:t?(targetNames[t.target]||t.target)+' · '+t.os+' · '+t.architecture:'No target selected';
 const activeStep=state=>state?.Steps?.find(s=>s.ID===state.Active)||state?.Steps?.find(s=>!['verified','skipped'].includes(s.State));
 function stage(){return activeStep(get())?.Title||get()?.Status||'Getting started';}
 function go(box,view,label=names[view],cls=''){return button(box,label,()=>open(view),cls);}
 function link(box,label,url){
  if(!url?.startsWith('https://'))return;
  const a=add('a',label+' ↗',box,'fw-doc');a.href=url;a.target='_blank';a.rel='noopener noreferrer';
 }
 function fact(box,k,v,ok){
  const line=row(box,'fw-fact');small(line,k);const value=add('strong',v,line);
  if(ok)value.className='fw-good';
  return line;
 }
 async function read(url){
  const r=await fetch(url,{headers:{'X-Drydock-Conversation':'1'},cache:'no-store'});
  if(!r.ok)throw Error('Could not load the local catalog. Check that Drydock is running and try again.');
  return r.json();
 }
 function trouble(box,detail){
  const [label,help,view]=workflowIssue(detail);
  const alert=add('div','',box,'fw-problem');
  add('strong',label,alert);text(alert,detail);small(alert,help);
  const actions=row(alert);go(actions,view);
  if(get())button(actions,'Explain this step',()=>send('Explain what the current workflow evidence says about the last problem and how to safely resolve it. Do not run anything.'));
 }
 function reset(){
  if(current?.request.view==='terminal')detachWorkflowShell();
  current=null;intent++;checks=[];accounts={};
  for(const abort of controllers)abort.abort();
  controllers.clear();
 }
 function close(){
  if(current?.request.view==='terminal')detachWorkflowShell();
  current=null;intent++;renderChat();
 }
 function theme(value){
  showTheme(value);
  try{localStorage.setItem('drydock.appearance',value);}catch(_){}
 }
 function retain(receipt){
  receipt.dataset.at=new Date().toISOString();
  checks.unshift(receipt);
  if(checks.length>20)checks.pop()?.remove();
 }
 function summary(label,result){
  const receipt=document.createElement('section');receipt.className='fw-inspection';
  const line=row(receipt,'between');add('strong',label,line);small(line,date(new Date()));
  text(receipt,result);
  retain(receipt);
 }
 function history(){
  if(['logs','terminal'].includes(current?.request.view))return [];
  return checks.map(check=>({at:check.dataset.at,check}));
 }
 function showHistory(body){
  const events=get()?.Events||[];
  if(!events.length&&!checks.length)text(body,'No operations yet. Run a read-only check or start a workflow to see commands and results here.');
  if(events.length){
   small(body,'Workflow activity · newest first');
   const out=add('div','',body,'fw-output');
   for(const e of events.slice().reverse()){
    const line=add('div','',out);add('time',date(e.At),line);
    add('span',(e.Step?e.Step+'  ·  ':'')+(e.Kind==='command'?'$ ':'')+e.Text,line);
   }
  }
  if(checks.length){
   small(body,'Read-only checks · this session');
   for(const receipt of checks)body.append(receipt);
  }
  const actions=row(body);go(actions,'terminal','Run a check');go(actions,'progress');
 }
 async function runCheck(item,t,host){
  const abort=new AbortController();
  controllers.add(abort);
  const receipt=document.createElement('section');receipt.className='fw-terminal-run';
  const head=row(receipt,'between');add('code','$ '+item.Command,head);
  const status=small(head,'Running…');status.setAttribute('role','status');
  small(receipt,targetLabel(t)+' · '+date(new Date()));
  const out=add('pre','',receipt);out.setAttribute('role','log');out.tabIndex=0;
  retain(receipt);
  host.prepend(receipt);
  receipt.scrollIntoView({block:'nearest'});
  const log=beginDrydockTerminal(targetLabel(t),item.Command);
  function write(line){
   if(abort.signal.aborted||!line)return;
   const clean=maybeCredential.test(line)?'[Sensitive output hidden]':line;
   const follow=out.scrollHeight-out.scrollTop-out.clientHeight<20;
   out.append(document.createTextNode(clean+'\n'));
   if(follow)out.scrollTop=out.scrollHeight;
   writeDrydockTerminal(log,clean);
  }
  try{
   const result=await streamTerminalCheck({...bindings(t),id:item.ID},abort.signal,write);
   if(!out.textContent)write(result.Output);
   if(result.Status!=='completed')throw Error('The check returned '+result.Status+'. Check the target and command output.');
   status.textContent='Completed';status.classList.add('fw-good');
  }catch(e){
   if(!abort.signal.aborted){
    status.textContent='Check failed';
    if(t.target!=='local')await recheck();
    if(!abort.signal.aborted)trouble(receipt,health.value.detail||e.message);
   }
  }finally{
   controllers.delete(abort);
   if(receipt.isConnected&&receipt.getBoundingClientRect().top<thread.getBoundingClientRect().bottom+60)receipt.scrollIntoView({block:'nearest'});
  }
 }
 function shellControls(body,t){
  if(typeof shellBridge==='undefined'||!shellBridge)return;
  const actions=row(body);
  const mount=add('div','',body,'fw-shell-space');mount.hidden=true;
  const note=small(body,'Private shell · Only you can type here. Input and output stay out of the conversation and model requests.');
  const start=button(actions,t&&t.target!=='local'?'Open private SSH shell':'Open private local shell',async()=>{
   if(t)await health.requireConnection();
   try{await openWorkflowShell(mount,t);}catch(e){if(t)void recheck();throw e;}
   stop.hidden=!manualShellActive;
   if(manualShellActive)note.textContent='Private session · Hiding this card leaves the shell open. End it here when finished.';
  });
  const stop=button(actions,'End shell',()=>{manualShellStop.click();mount.hidden=true;stop.hidden=true;note.textContent='Private shell closed.';},'danger');
  stop.hidden=!manualShellActive;
  workflowIcon(start,'terminal');
 }
 async function terminal(body,check){
  const t=get()?.Target;
  if(!t){
   text(body,'Choose where to run '+(check?'this check':'read-only commands')+'. A local check runs on the Drydock computer.');
   const actions=row(body);
   if(!get()?.Config.Warehouse)button(actions,'This computer',async()=>{
    await connectLocal();
    if(get()?.Target?.target==='local')open('terminal',{check});
   },'primary');
   button(actions,'Connect Linux server',ssh);
   shellControls(body,null);
   return;
  }
  if(t.target==='aws-account'){
   text(body,'This project runs in AWS account '+t.account+', so there is no server to open a terminal on. Use Your app for its health and logs.');
   go(row(body),'service','Open Your app','primary');shellControls(body,null);
   return;
  }
  fact(body,'Read-only checks',targetLabel(t));
  connectionLine(body);
  const loading=small(body,'Loading commands…');
  const commands=await read('/api/terminal/commands');
  if(!body.isConnected)return;
  loading.remove();
  const actions=row(body,'fw-command');
  const picker=field(actions,'Command',check||'system',commands.map(c=>[c.ID,c.Label]));
  const command=add('code','',body,'fw-preview');
  const selected=()=>commands.find(c=>c.ID===picker.value);
  picker.onchange=()=>{command.textContent='$ '+(selected()?.Command||'');};picker.onchange();
  const host=add('div','',body,'fw-checks');
  for(const receipt of checks)host.append(receipt);
  const run=button(actions,'Run check',async()=>{
   const now=get()?.Target;
   if(!now||JSON.stringify(bindings(now))!==JSON.stringify(bindings(t)))throw Error('The SSH profile or target changed. Open Terminal to refresh.');
   await health.requireConnection();
   if(!host.isConnected)return;
   await runCheck(selected(),t,host);
  },'primary');
  const footer=row(body);go(footer,'logs');button(footer,'Change target',chooseTarget);
  shellControls(body,t);
  if(t.target!=='local'){
   run.classList.add('fw-remote-action');
   if(['disconnected','unverified'].includes(health.value.status)){
    run.setAttribute('aria-disabled','true');
    run.title='Use Check now to verify SSH before running this action.';
   }
  }
  if(check&&selected()?.ID===check)run.click();
 }
 function model(body){
  const ready=$('status-model').dataset.ready==='true';
  fact(body,'Model',ready?$('status-model-text').textContent:'No verified model connection',ready);
 }
 function inventory(body){
  const ops=get()?.Capabilities||[];
  if(!ops.length)text(body,'No registered operations for this project and target. Built-in checks are available independently.');
  for(const op of ops)fact(body,op.Tool,(workflowDriver(get(),op)?'Ansible':'MCP')+' · '+op.Stage+' · '+op.Action);
 }
 function connections(body){
  const t=get()?.Target;
  model(body);
  fact(body,'Workflow target',targetLabel(t));
  connectionLine(body);
  if(t)small(body,'Capacity checked '+new Date(t.checkedAt).toLocaleString()+' · '+t.cpu+' CPUs · '+t.ramGiB.toFixed(1)+' GiB RAM · '+t.diskGiB.toFixed(1)+' GiB disk free');
  for(const id of ['aws','azure'])fact(body,names[id],accounts[id]?.message||'No check in this session',accounts[id]?.ok);
  inventory(body);
  const actions=row(body);go(actions,'cloud');go(actions,'models');go(actions,'connectors');button(actions,'Choose target',chooseTarget);
 }
 async function cloudAccount(id,body){
  const aws=id==='aws',base='/api/cloud/'+id;
  text(body,aws?'Use IAM Identity Center with a named SSO profile and the least access needed. Sign in privately on this computer.':'Use Microsoft Entra with a short-lived Azure CLI session. Choose an enabled public-cloud subscription and verify the tenant.');
  add('pre',aws?'aws configure sso\naws sso login --profile <profile>':'az login',body,'fw-preview');
  small(body,'Run these in a private terminal. Keep sign-in codes, tokens and keys out of chat.');
  const actions=row(body);
  link(actions,aws?'AWS SSO guide':'Azure sign-in guide',aws?'https://docs.aws.amazon.com/cli/latest/userguide/cli-configure-sso.html':'https://learn.microsoft.com/en-us/cli/azure/authenticate-azure-cli-interactively');
  button(actions,'Refresh',()=>open(id));go(actions,'connections');
  const server=button(body,aws?'Connect an AWS server':'Connect an Azure server',()=>ssh(id),'fw-choice');
  small(server,'Use SSH to check an existing Linux machine. This selects a deployment target.');
  const status=small(body,'Reading local '+(aws?'SSO profiles':'subscriptions')+'…');
  status.setAttribute('role','status');
  const data=await read(base+(aws?'/profiles':'/subscriptions'));
  if(!body.isConnected)return;
  const items=(aws?data.Profiles:data.Subscriptions)||[];
  status.textContent=data.Detail||(items.length?'Select a profile and confirm the region.':'No SSO profiles found. Check your AWS CLI configuration and refresh.');
  if(!items.length)return;
  const form=row(body,'fw-command');
  const select=field(form,aws?'Profile':'Subscription',0,items.map((a,i)=>[i,aws?a.Name:(a.Name||'Subscription')+' · '+a.ID]));
  const region=aws?field(form,'Region',items[0].Region||''):null;
  const result=add('div','',body,'fw-card-content');
  const update=()=>{
   const item=items[Number(select.value)];
   result.replaceChildren();
   if(aws)region.value=item.Region||'';
   else fact(result,'Tenant',item.TenantID);
  };
  select.onchange=update;update();
  button(form,'Verify access',async()=>{
   const item=items[Number(select.value)],snapshot=accounts;
   select.disabled=true;if(region)region.disabled=true;
   result.replaceChildren();status.textContent='Verifying read access…';
   try{
    const reply=await localPost(base+'/check',aws?{profile:item.Name,region:region.value.trim()}:{ID:item.ID,TenantID:item.TenantID});
    const ok=reply.Status==='verified';
    const label=aws?(ok?reply.Account+' · '+reply.Role:item.Name):item.Name||item.ID;
    snapshot[id]={message:label+' · '+(ok?'verified':reply.Status)+' at '+date(new Date()),ok};
    status.textContent=reply.Detail||(ok?'Identity verified.':'Renew your CLI session and check the selected account.');
    fact(result,aws?'Identity':'Subscription',label+' · '+reply.Status,ok);
    if(aws)fact(result,'VPC read · '+(reply.Region||region.value),({allowed:'Verified',denied:'Access denied',failed:'Check failed'})[reply.VPCRead]||'Not checked',reply.VPCRead==='allowed');
    else fact(result,'Tenant',item.TenantID);
   }catch(e){
    snapshot[id]={message:'Verification failed',ok:false};
    status.textContent=e.message+' Check the CLI, sign in again and refresh.';
   }finally{select.disabled=false;if(region)region.disabled=false;}
  },'primary');
 }
 async function tools(body,filter='',probe=''){
  const loading=small(body,'Loading the skill library…');
  const data=await api('skills');
  await ctx.refreshOperations();
  if(!body.isConnected)return;
  loading.remove();
  if(data.Warning)text(body,data.Warning,'error');
  const discovered=[...(get()?.ExecutionSkills||[]),...(get()?.Capabilities||[])];
  for(const {Tool:id} of discovered){
   if(!data.Entries.some(e=>e.ID===id))data.Entries.push({ID:id,Label:id,Category:'Execution skill',Private:true,Prepare:'Review the registered actions for this target',Evidence:'Confirm the health check for each approved operation'});
  }
  const aliases={python:'python3',golang:'go','node.js':'node',opentelemetry:'otel',k8s:'kubectl',kubernetes:'kubectl','postgresql':'postgres','rust':'cargo','.net':'dotnet','c#':'dotnet','asp.net':'aspnet','next.js':'nextjs'};
  const input=field(body,'Find a skill',Object.hasOwn(aliases,filter)?aliases[filter]:filter);input.type='search';input.placeholder='Search tools, frameworks and languages';
  const list=add('div','',body,'fw-skill-list');
  const result=add('div','',body,'fw-card-content');
  function inspect(item){
   const work=get();
   if(current?.body===body)current.selectedTool=item.ID;
   result.replaceChildren();
   const head=row(result);title(head,item.Label);small(head,item.Private?'Local integration':item.Category+' · v'+item.Version);
   text(result,item.Prepare+'.');small(result,'Evidence to collect · '+item.Evidence+'.');
   const ops=work?.Capabilities?.filter(x=>x.Tool===item.ID)||[];
   const pack=work?.ExecutionSkills?.find(x=>x.Tool===item.ID);
   if(pack?.Problem){
    small(result,pack.Problem);
    if(pack.NeedsGrant){
     const Profile=work.Target.target==='local'?'local':work.Target.sshScope;
     const details=group(result,'Local trust entry');
     small(details,'This grants the skill permission to run local code after approval. Review execution.json first. Append this entry to the private grants array.');
     add('pre',JSON.stringify({Project:work.ID,Profile,Tool:item.ID,SHA256:pack.SHA256},null,2),details,'fw-preview');
    }
    if(!work.Target)button(result,'Choose target',chooseTarget);
    else button(result,'Refresh access',()=>open('tools',{tool:item.ID}));
   }
   for(const op of ops){
    const native=workflowDriver(work,op);
    const line=row(result);
    small(line,[native?'Ansible':'MCP',op.Stage,op.Action,native?.Source?'Uses project source':'',native?.Recovery?'Includes rollback':''].filter(Boolean).join(' · '));
    if(native&&!work.AnsibleAvailable)small(line,'Install ansible-playbook on this computer to run this skill.');
    if(ops.length>1&&op.Stage==='setup'&&workflowToolDraft(work,item.ID,op))button(line,'Review '+op.Action,()=>{close();return useTool(item.ID,op);});
   }
   const actions=row(result);link(actions,'Documentation',item.Guide);
   let projectCheck,targetCheck;
   if(item.ID==='jenkins')button(actions,'Plan & verify',jenkinsSkills);
   else if(!item.Private&&work)projectCheck=button(actions,'Check project',async()=>{
    const r=await api('skill-check',{ID:work.ID,Version:work.Version,Name:item.ID});
    if(!actions.isConnected||get()?.Version!==work.Version)return;
    proof.replaceChildren();
    fact(proof,'Source',r.Pinned?'Pinned':'Not pinned');
    fact(proof,'Project signals',r.Signals.join(', ')||'No matching file names');
    fact(proof,'Registered stages',r.Stages.join(', ')||'None');
    summary(item.Label+' preflight',r.Signals.length+' matching file names shown · '+(r.Pinned?'Pinned revision':'No pinned revision')+' · '+r.Stages.length+' registered stages');
    small(proof,'Preflight only · '+r.Next+'.');proof.scrollIntoView({block:'nearest'});
   });
   if(item.Check&&work?.Target)targetCheck=button(actions,'Check on target',async()=>{
    if(get()?.ID!==work.ID||get()?.Version!==work.Version)throw Error('The project changed. Refresh the tool and try again.');
    await health.requireConnection();
    if(!actions.isConnected)return;
    const r=await api('tool-check',{ID:work.ID,Version:work.Version,Name:item.ID}).catch(err=>{if(get()?.ID===work.ID)void recheck();throw err;});
    if(get()?.ID!==work.ID||get()?.Version!==work.Version)return;
    summary(item.Label+' · '+targetLabel(work.Target),r.Output);
    if(actions.isConnected){proof.replaceChildren();text(proof,r.Output).scrollIntoView({block:'nearest'});}
   });
   if(['aws','azure','ssh'].includes(item.ID))go(actions,item.ID,'Connect');
   if(item.Setup&&ops.length&&!work.Config.Tasks?.length)button(actions,'Plan installation',()=>{close();return useTool(item.ID,null,true);});
   if(item.Setup||ops.length)button(actions,workflowToolDraft(work,item.ID)?'Review workflow':'Use in workflow',()=>{close();return useTool(item.ID);},'primary');
   else button(actions,'Draft with model',()=>send('Draft a plan for '+item.ID+' within the current scope. Use only available operations. Do not run anything.'),'primary');
   const proof=add('div','',result,'fw-card-content');
   if(probe&&item.ID.toLowerCase()===input.value.toLowerCase()){
    const action=probe==='target'?targetCheck:projectCheck;
    if(action)action.click();
    else if(probe==='target'&&item.Check&&!work?.Target)button(proof,'Choose target to check '+item.Label,chooseTarget);
    else small(proof,probe==='project'&&!work?'Add a project before checking source files.':'This check requires a registered operation or a built-in verifier.');
   }
   probe='';
   result.scrollIntoView({block:'nearest'});
  }
  function paint(){
   if(current?.body===body)current.selectedTool='';
   list.replaceChildren();result.replaceChildren();
   const q=input.value.trim().toLowerCase();
   const options=data.Entries.filter(i=>!q||[i.ID,i.Label,i.Category].join(' ').toLowerCase().includes(q));
   for(const item of options){
    const btn=button(list,item.Label,()=>{
     for(const sibling of list.children)sibling.removeAttribute('aria-pressed');
     btn.setAttribute('aria-pressed','true');inspect(item);
    });
    if(item.ID==='jenkins')ctx.logo(btn,'jenkins');
   }
   if(!options.length){
    text(list,'No matching skill. Check workspace integrations or ask the model for a plan.');
    if(/^[a-z0-9.+#-]{1,48}$/.test(q))button(result,'Ask about '+q,()=>send('How could '+q+' fit this project? Check registered actions and explain what would be needed. Do not execute anything.'));
   }
   const exact=options.findIndex(i=>i.ID.toLowerCase()===q);
   if(exact>=0||options.length===1)list.children[Math.max(0,exact)].click();
  }
  input.oninput=()=>{probe='';paint();};paint();
  button(body,'Manage integrations',()=>panel('tools'),'plain');
 }
 // Views that live in their own files.
 const extra={};
 async function paint(body,request){
  const {view,check,tool}=request,state=get();
  if(extra[view])return extra[view](body,request);
  switch(view){
   case 'next':{
    const [heading,explanation,view]=workflowNext(state,health.value.status);
    title(body,heading);text(body,explanation);
    const actions=row(body);
    if(view==='connections'&&state?.Target)go(actions,'connections','Check connection');
    else if(state?.Active||state?.Lab?.Closed||state?.Status==='complete')go(actions,view);
    else{
     ctx.nextButton(actions);
     if(view==='errors')go(actions,'errors','Troubleshoot');
     if(view==='files'&&state)go(actions,'files','Project files');
    }
    break;
   }
   case 'progress':renderRail(body,request.selection??={});break;
   case 'logs':showHistory(body);break;
   case 'terminal':return terminal(body,check);
   case 'tools':return tools(body,tool,request.probe);
   case 'projects':renderProjects(body);break;
   case 'files':renderFiles(body);break;
   case 'connections':connections(body);break;
   case 'connectors':inventory(body);button(body,'Manage connectors',()=>panel('connectors'));break;
   case 'models':model(body);text(body,'The model reads shared project evidence and proposes workflow changes. Add or test credentials in the private provider form.');button(body,'Configure provider',()=>panel('models'),'primary');break;
   case 'settings':{
    model(body);fact(body,'Target',targetLabel(state?.Target));connectionLine(body,true);
    fact(body,'Scope',state?.Config.Goal||'No project yet');
    if(state)fact(body,'Source sharing',state.SourceShare?'Filtered text enabled':'Private');
    const actions=row(body);
    for(const id of ['light','dark']){
     const control=button(actions,id==='light'?'Light':'Dark',()=>theme(id));control.dataset.drydockTheme=id;
     control.setAttribute('aria-pressed',String(document.documentElement.dataset.theme===id));workflowIcon(control,id);
    }
    button(actions,'Workflow settings',()=>settings());go(actions,'models');go(actions,'connections');
    break;
   }
   case 'ssh':{
    fact(body,'Current target',targetLabel(state?.Target));
    connectionLine(body);
    text(body,'Use a dedicated Linux account and an SSH agent or a local key file. Keep the private key on this computer.');
    small(body,'Compare the host fingerprint with your provider console or administrator before trusting it. If it changes, stop and verify why. Grant sudo only for the approved setup.');
    const actions=row(body);button(actions,'Connect with SSH',ssh,'primary');link(actions,'OpenSSH guide','https://man.openbsd.org/ssh_config');go(actions,'connections');break;
   }
   case 'cloud':{
    text(body,'Verify cloud access or connect to an existing machine. Account checks are read-only.');
    for(const [id,detail] of [['aws','IAM Identity Center · profile and region'],['azure','Microsoft Entra · tenant and subscription'],['ssh','Existing host · SSH key and fingerprint']]){
     const tile=go(body,id,names[id],'fw-provider');
     const mark=add('span','',tile,'fw-provider-logo');tile.prepend(mark);
     roadmapLogo(mark,roadmapTool(id==='ssh'?'server':id));small(tile,accounts[id]?.message||detail);
    }
    go(row(body),'connections','Show all connections');break;
   }
   case 'aws':case 'azure':return cloudAccount(view,body);
   case 'review':
    if(state?.Review){title(body,state.Review.Title);text(body,state.Review.Detail);ctx.nextButton(body);}
    else{text(body,'No decision is waiting for approval.');go(body,'progress');}break;
   case 'errors':{
    connectionLine(body);
    const failed=state?.Steps?.filter(s=>['blocked','failed','unknown','restored'].includes(s.State))||[];
    for(const s of failed){title(body,s.Title);trouble(body,s.Detail);}
    if(!failed.length){text(body,'No failed or blocked workflow steps are recorded.');go(body,'logs');}
    break;
   }
   case 'help':{
    text(body,'Paste a link to your code, say what you want, or ask a question. I’ll tell you when I need something from you.');
    const actions=row(body);
    actions.classList.add('fw-choice-list');
    for(const [q,desc] of [["What's next?",'Find your next action.'],['Is my app healthy?','Check the released app.'],['Show app logs','Read its latest output.'],['Open secret values','Add or change private settings.'],['Show roadmap','See each step and what unlocks it.'],['Open logs','Review commands and results.'],['Open terminal','Run a check or start a private shell.'],['What is connected?','See your model, server and accounts.'],['Show cloud','Check AWS, Azure or an existing server.'],['Show skills','Find a tool and check if it’s available.'],['Open settings','Change the theme or project defaults.'],['Show files','Inspect the code and deployment files.']]){
     small(button(actions,q,()=>send(q),'fw-choice'),desc);
    }
    break;
   }
  }
 }
 function refresh(){
  if(!current)return;
  const {container,request,body,version}=current;
  main.append(container);
  const state=get();
  const next=[state?.ID,state?.Version,state?.Seq,request.view==='next'?health.value.status:''].join(':');
  if(version===next)return;
  if(version!==undefined&&current.revision===state?.Version&&!['next','logs','progress','connections','errors','review','settings','connectors'].includes(request.view))return;
  current.version=next;current.revision=state?.Version;
  if(version!==undefined&&request.view==='terminal')detachWorkflowShell();
  const old=body.querySelector('.fw-output')?.scrollTop;
  body.replaceChildren();
  paint(body,request).catch(e=>{if(body.isConnected)trouble(body,e.message);});
  request.check=undefined;request.probe=undefined;
  if(old)body.querySelector('.fw-output')?.scrollTo(0,old);
 }
 function open(view,options={}){
  const request={...options,view};
  if(view==='dark'||view==='light'){theme(view);return open('settings',{query:options.query});}
  if(view==='local')return connectLocal();
  if(!Object.hasOwn(names,view))return;
  if(['connections','ssh','errors','service'].includes(view))void health.check();
  notice();
  if(current?.request.view==='terminal')detachWorkflowShell();
  intent++;
  selectWorkspaceTab('chat');
  if(window.innerWidth<=850||view==='progress')panel(null);
  const container=document.createElement('div');container.className='fw-chat-result';
  if(request.query)showMessage(container,'user',request.query,{follow:false});
  const card=add('section','',container,'fw-inspector');
  card.dataset.view=view;
  const head=row(card,'fw-card-head');
  const label=title(head,names[view]);workflowIcon(label,view==='aws'||view==='azure'?'cloud':view);
  const guide=({next:'progress',azure:'cloud',aws:'cloud',ssh:'target',connectors:'tools'})[view]||view;
  workflowInfo(head,view==='review'?workflowReviewGuide(get()):guide,stage());
  button(head,'×',close,'plain').setAttribute('aria-label','Close '+names[view]);
  const body=add('div','',card,'fw-card-content');
  current={container,request,body};
  renderChat();
  function reveal(){
   if(current?.container!==container)return;
   const top=card.getBoundingClientRect().top-thread.getBoundingClientRect().top;
   thread.scrollTop=Math.min(chatRegionEnd(thread,main),Math.max(0,thread.scrollTop+top-16));
  }
  reveal();
  requestAnimationFrame(reveal);
  // Keep the heading visible if the window resizes while the card is opening.
  const viewport=new ResizeObserver(reveal);
  viewport.observe(thread);
  // A card that asks the server fills in later. Follow it until it settles.
  if(view==='service')viewport.observe(card);
  setTimeout(()=>viewport.disconnect(),view==='service'?9000:500);
  thread.addEventListener('wheel',()=>viewport.disconnect(),{once:true,passive:true});
 }
 function finishDecision(){
  if(['next','review'].includes(current?.request.view))close();
 }
 function connectionChanged(){
  if(current?.request.view==='next')refresh();
 }
 return {extend(more){Object.assign(extra,more);},open,close,reset,refresh,read,summary,finishDecision,connectionChanged,trouble,stage,theme,history,get context(){return current?{View:current.request.view==='next'?'progress':current.request.view,ViewTool:current.selectedTool||''}:{};},get active(){return !!current;},get intent(){return intent;}};
}
