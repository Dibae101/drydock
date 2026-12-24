'use strict';
function deploymentReadinessContext(project, workflow, revision){
 const decisions=workflow?.memory?.decisions||{};
 if(!['server','aws','azure'].includes(project?.target)||!project.repoFresh||!project.repo||
    !project.probe?.reachable||!project.probe?.sshScope||project.pending||!revision)return null;
 const jenkinsHere=decisions.build==='jenkins'&&decisions['jenkins-host']==='same-server';
 return {target:project.target,docker:decisions.delivery==='docker',jenkins:decisions.build==='jenkins',jenkinsHere,
  key:JSON.stringify([project.repo,project.planSession,revision,project.target,project.probe.sshScope,project.probe.sshAuth,decisions])};
}
function deploymentReadinessSummary(context,docker,rows){
 const needs=[];
 if(context.docker&&docker?.state!=='installed')needs.push('Docker Engine and Compose are not verified on the deployment server.');
 if(context.jenkins&&!context.jenkinsHere)needs.push('Jenkins must be verified where it will actually run.');
 if(context.jenkinsHere){
  const service=rows.find(x=>x.id==='jenkins-service');
  const tools=rows.find(x=>x.id==='runtimes');
  if(service?.status!=='completed'||service.output.trim()!=='Jenkins system service: active')
   needs.push('The Jenkins system service on this server is not verified.');
  if(tools?.status!=='completed'||!tools.output.split('\n').some(line=>line.trim()==='git: found'))
   needs.push('Git was not verified in the server login environment. Verify it on the Jenkins agent too.');
 }
 return needs;
}
if(typeof module!=='undefined'&&module.exports)module.exports={deploymentReadinessContext,deploymentReadinessSummary};
if(typeof document!=='undefined'){
 let scriptOutput=null,pendingScriptRun=null,modelProposal=null,genericToolReceipt=null,receipt=null,installPlan=null,stagePlan=null,staged=null,packagePlan=null,packageReceipt=null,releaseReview=null,releaseReceipt=null,busy=false;
 const scope=()=>deploymentReadinessContext(project,window.drydockWorkflow?.chatContext(),planningSourceRevision());
 const cardFor=(message,text,echo=true)=>{
  if(echo&&message)showMessage(thread,'user',message);
  const card=showMessage(thread,'assistant',text);
  return {card,status:card.querySelector('.message-text')};
 };
 const current=key=>scope()?.key===key;
 const pause=ms=>new Promise(resolve=>setTimeout(resolve,ms));
 const elapsed=start=>Math.round((Date.now()-start)/1000)+' s';
 function clearInstall(){if(!busy)installPlan=null;}
 async function check(message='',echo=true,notifyModel=true){
  const ctx=scope();
  if(!ctx){cardFor(message,'Connect the deployment server and refresh the source preview before checking prerequisites.',echo);return true;}
  if(busy||lane.deployment.busy)return true;
  const {card,status}=cardFor(message,'Checking the selected server. Nothing will be installed.',echo);
  busy=true;receipt=null;
  try{
   let rows=[],docker=null;
   if(ctx.docker){
    status.textContent='Checking Docker Engine and Compose on the selected server…';
    docker=await localPost('/api/docker/preflight',{target:ctx.target});
   }
   if(!current(ctx.key))return true;
   if(ctx.jenkinsHere){
    status.textContent='Checking the Jenkins service and server tools…';
    const report=await window.drydockTerminal.runCatalogChecks(['jenkins-service','runtimes'],{onProgress:window.drydockTerminal.liveReceipt?.(card)});
    rows=report.results;
   }
   if(!current(ctx.key))return true;
   const needs=deploymentReadinessSummary(ctx,docker,rows);
   receipt={key:ctx.key,docker,rows,needs,at:Date.now()};
   status.textContent=needs.length?'Checks finished. The plan is not ready to run.':'The selected host checks passed. A build and release have not run.';
   for(const need of needs)add('p',need,card,'message-text');
   if(ctx.docker&&docker?.state!=='installed')add('p','Next: say “Prepare Docker setup” to review the exact supported install on this server.',card,'muted');
   else if(ctx.jenkins&&!needs.length)add('p','Next: verify the Jenkins agent and its build tools, then prepare the reviewed files. This check did not run Jenkins jobs.',card,'muted');
   else if(!needs.length)add('p','Next: prepare or review the deployment drafts. Drafts are not proof that a release is supported.',card,'muted');
   followChatEnd(thread);
   if(notifyModel&&rows.length&&window.drydockWorkflow?.chatContext()?.phase==='prepare'&&!lane.deployment.busy){
    await talk('deployment','Summarize these read-only checks and explain the one next setup step. A command that ran is not a ready tool. No install, build or deployment happened.',thread,
     {terminalEvidence:rows.map(({id,status,output})=>({id,status,output})),echo:false});
   }
  }catch(error){status.textContent='Could not verify prerequisites. No install was requested. '+(error.message||'');}
  finally{busy=false;}
  return true;
 }
 async function prepare(message){
  const ctx=scope();
  if(busy||lane.deployment.busy)return true;
  const {card,status}=cardFor(message,'Preparing the Docker setup review. Nothing will be installed yet.');
  if(!ctx||!ctx.docker){
   status.textContent='Verify the deployment server, refresh source, and select Docker before preparing this setup.';return true;
  }
  busy=true;installPlan=null;
  const start=Date.now(),log=beginDrydockTerminal(targetNames[ctx.target],'Docker setup review · read-only');
  writeDrydockTerminal(log,'Checking Ubuntu and rehearsing the exact package versions.');
  try{
   const p=await localPost('/api/docker/plan',{target:ctx.target});
   if(!current(ctx.key))return true;
   status.textContent=p.Detail;
   writeDrydockTerminal(log,p.Detail);
   if(p.State!=='awaiting-approval')return true;
   if(!p.ID||!p.Digest||!p.Host||!Array.isArray(p.Packages)||!p.Packages.length)throw Error('No valid setup review was returned.');
   installPlan={key:ctx.key,id:p.ID,digest:p.Digest,host:p.Host,at:Date.now()};
   add('p','Server: '+p.Host+'. Packages: '+p.Packages.join(' · ')+'.',card,'message-text');
   const details=add('details','',card,'chat-option-disclosure');
   add('summary','Exact install recipe',details);
   appendCodeBlock(details,p.Recipe,'Docker setup recipe',false);
   add('p','If this is the setup you want, reply “Approve Docker setup”. That does not approve a deployment.',card,'message-text');
   add('p','Review prepared in '+elapsed(start)+'.',card,'muted');
   followChatEnd(thread);
  }catch(error){status.textContent='Could not prepare the install review. No installation was requested. '+(error.message||'');}
  finally{busy=false;}
  return true;
 }
 async function install(message){
  if(busy||lane.deployment.busy)return true;
  const p=installPlan;
  const {card,status}=cardFor(message,'Applying only the reviewed Docker setup…');
  if(!p||!current(p.key)||Date.now()-p.at>10*60*1000){
   clearInstall();
   status.textContent='The Docker review is missing, changed, or expired. Say “Prepare Docker setup” first. Nothing ran.';return true;
  }
  busy=true;installPlan=null;receipt=null;
  const start=Date.now(),log=beginDrydockTerminal(p.host,'Docker setup · approved');
  let cursor=0,verified=false;
  const go=add('button','View Terminal',card,'rail-action');
  go.type='button';go.addEventListener('click',()=>setDrydockTerminal(true));
  try{
   let job=await localPost('/api/docker/approve',{id:p.id,digest:p.digest,host:p.host});
   for(let i=0;;i++){
    for(const entry of (job.Terminal||[]).slice(cursor))writeDrydockTerminal(log,entry.Text,entry.At);
    cursor=(job.Terminal||[]).length;
    status.textContent=job.Detail+' · '+elapsed(start);
    if(job.State!=='installing'){
     verified=['verified','unchanged'].includes(job.State);break;
    }
    if(i>=96){status.textContent='Docker setup was still running at the last check. Check Terminal before retrying.';break;}
    await pause(2000);
    const r=await fetch('/api/docker/install-status?id='+encodeURIComponent(p.id),{headers:{'X-Drydock-Conversation':'1'},cache:'no-store'});
    if(!r.ok)throw Error('Could not verify the latest setup result.');
    job=await r.json();
   }
  }catch(error){status.textContent=(error.message||'The final status is unknown.')+' Check Terminal before retrying.';}
  finally{busy=false;}
  if(verified&&current(p.key))await check('',false);
  return true;
 }
 async function reviewPackage(message,id){
  if(busy||lane.deployment.busy)return true;
  const {card,status}=cardFor(message,'Checking the selected server for '+id+'…');
  const ctx=scope();packagePlan=null;
  let blocked=false;
  if(!ctx){status.textContent='Verify the SSH target and refresh source before preparing tool setup.';return true;}
  busy=true;
  try{
   const p=await localPost('/api/integrations/plan',{Target:ctx.target,ID:id,Profile:project.probe.sshScope,Auth:project.probe.sshAuth});
   if(!current(ctx.key))return true;
   status.textContent=p.Detail;
   if(p.State!=='awaiting-approval'){blocked=true;return true;}
   if(!p.ID||!p.Digest||!p.Host||!p.Package||!p.Recipe)throw Error('No valid package review was returned.');
   packagePlan={key:ctx.key,id,digest:p.Digest,host:p.Host,planID:p.ID,at:Date.now()};
   add('p',p.Package+' on '+p.Host+'. This does not approve a release.',card,'message-text');
   if(p.Warning)add('p',p.Warning,card,'message-text');
   const detail=add('details','',card,'chat-option-disclosure');
   add('summary','Exact installation recipe',detail);
   appendCodeBlock(detail,p.Recipe,'Package installation recipe',false);
   add('p','Reply “Approve tool setup '+id+'” to install this exact package on this server.',card,'message-text');
  }catch(error){status.textContent=error.message||'Could not prepare an installation. Nothing ran.';blocked=true;}
  finally{
   busy=false;
   if(blocked&&current(ctx.key)){
    packageReceipt={key:ctx.key,id,detail:String(status.textContent).slice(0,240)};
    await explainRunnerReceipt('tool-setup','preview-blocked');
   }
  }
  return true;
 }
 async function runPackage(message,id){
  if(busy||lane.deployment.busy)return true;
  const p=packagePlan;
  const {card,status}=cardFor(message,'Starting the approved package setup…');
  if(!p||p.id!==id||!current(p.key)||Date.now()-p.at>10*60*1000){
   status.textContent='No matching install review. Review the exact tool and target first. Nothing ran.';return true;
  }
  packagePlan=null;packageReceipt=null;busy=true;
  const log=beginDrydockTerminal(p.host,id+' · approved package setup'),start=Date.now();
  let cursor=0,outcome='unverified';
  const view=add('button','View Terminal',card,'rail-action');
  view.type='button';view.addEventListener('click',()=>setDrydockTerminal(true));
  try{
   let job=await localPost('/api/integrations/approve',{ID:p.planID,Digest:p.digest,Host:p.host});
   for(let i=0;;i++){
    const entries=job.Terminal||[];
    for(const e of entries.slice(cursor))writeDrydockTerminal(log,e.Text,e.At);
    cursor=entries.length;
    status.textContent=job.Detail+' · '+elapsed(start);
    if(job.State!=='installing'){
     if(['verified','unchanged'].includes(job.State))outcome=job.State;
     break;
    }
    if(i>=96)throw Error('Package setup was still running at the last check.');
    await pause(2000);
    const resp=await fetch('/api/integrations/status?id='+encodeURIComponent(p.planID),{headers:{'X-Drydock-Conversation':'1'},cache:'no-store'});
    if(!resp.ok)throw Error('The final package status could not be verified.');
    job=await resp.json();
   }
  }catch(error){status.textContent=(error.message||'The final status is unknown.')+' Check Terminal before retrying.';}
  finally{busy=false;}
  if(current(p.key)){
   packageReceipt={key:p.key,id,detail:String(status.textContent).slice(0,240)};
   await explainRunnerReceipt('tool-setup',outcome);
  }
  return true;
 }
 function releaseIntent(message){
  const normalized=message.trim().replace(/[.!?]$/,'').toLowerCase();
  return new Map([
   ['prepare build',['build','review']],['approve build',['build','run']],
   ['prepare rehearsal',['rehearsal','review']],['approve rehearsal',['rehearsal','run']],
   ['prepare private release',['release','review']],['approve private release',['release','run']]
  ]).get(normalized);
 }
 async function explainRunnerReceipt(kind,outcome,fields={}){
  if(typeof talk!=='function'||lane.deployment.busy||!project.repo)return;
  try{
   await talk('deployment','Explain the recorded runner result and the next step.',thread,{runnerEvidence:{kind,outcome,...fields},echo:false});
  }catch(_){/* Keep the verified receipt visible even if model guidance fails. */}
 }
 async function registeredRelease(message,kind,action){
  if(busy||lane.deployment.busy)return true;
  const {card,status}=cardFor(message,action==='review'?'Checking the registered '+kind+'…':'Running the approved '+kind+'…');
  const ctx=scope();
  if(!ctx){status.textContent='Verify the deployment target and refresh source first. Nothing ran.';return true;}
  const binding={target:ctx.target,profile:project.probe.sshScope,auth:project.probe.sshAuth,repo:project.repo,revision:planningSourceRevision()};
  const endpoint=kind==='build'?'/api/agent/build/':kind==='rehearsal'?'/api/agent/rehearsal/':'/api/agent/service-release/';
  const prior=releaseReview;
  releaseReview=null;
  busy=true;
  let milestone;
  try{
   if(action==='review'){
    const review=await localPost(endpoint+'preview',binding);
    if(!current(ctx.key))return true;
    const p=review.Plan;
    if(!review.Ticket||(kind==='release'?(!p?.Destination||!p?.Candidate||!p?.Previous||!p?.Image):(kind==='build'?(!review.Host||!review.Runner):(!review.Destination||!review.Image))))
     throw Error('The runner did not return a complete review.');
    const destination=p?.Destination||review.Destination||review.Host, image=p?.Image||review.Image;
    const expires=Date.parse(review.Expires);
    if(!Number.isFinite(expires)||expires<=Date.now())throw Error('The runner returned an expired or invalid approval.');
    releaseReview={key:ctx.key,kind,ticket:review.Ticket,expires};
    status.textContent=kind==='build'?'Build the reviewed commit using '+review.Runner+' for '+destination+'?':kind==='rehearsal'?'Rehearse the registered image on '+destination+'?':'Release '+p.Service+' privately on '+destination+'?';
    add('p',binding.repo+' at '+binding.revision+(image?' · Image '+image:''),card,'message-text');
    if(kind==='build')add('p','The registered runner builds the exact public commit. Local drafts are not sent. This will not deploy.',card,'message-text');
    if(kind==='release')add('p','Current: '+p.Previous+' · Candidate: '+p.Candidate+'. If the cutover fails, the controller attempts a verified rollback.',card,'message-text');
    add('p',kind==='build'?'Reply “Approve build” to start this build.':kind==='rehearsal'?'Reply “Approve rehearsal”. The isolated test does not deploy.':'Reply “Approve private release” to apply the exact reviewed release.',card,'message-text');
    return true;
   }
   if(!prior||prior.kind!==kind||prior.key!==ctx.key||Date.now()>=prior.expires){
    status.textContent='No matching fresh approval review. Ask for a new review first. Nothing ran.';return true;
   }
   releaseReceipt=null;
   milestone=window.drydockMilestones?.begin(kind==='build'?'registered-build':kind,binding.revision);
   add('p',binding.repo+' at '+binding.revision,card,'muted');
   const start=Date.now();
   status.textContent=kind==='build'?'Waiting for the approved build runner…':kind==='rehearsal'?'Running the isolated rehearsal…':'Applying the exact approved private release…';
   const timer=setInterval(()=>{status.textContent='Waiting for the '+kind+' result · '+elapsed(start);},1000);
   let result,output;
   try{
    const payload={...binding,ticket:prior.ticket},path=endpoint+(kind==='release'?'apply':'run');
    if(kind==='build'&&typeof streamTerminalCheck==='function'){
     result=await streamTerminalCheck(payload,undefined,line=>{
      if(!output){output=add('pre','',card,'terminal-live-output');output.setAttribute('aria-label','Live build output');}
      output.textContent+=line+'\n';
      followChatEnd(thread);
     },path);
    }else result=await localPost(path,payload);
   }
   finally{clearInterval(timer);}

   let detail,outcome;
   if(kind==='build'){
    const verified=result.Status==='build-reported'&&/^sha256:[0-9a-f]{64}$/.test(result.Image);
    outcome=verified?'image-reported':'unverified';
    detail=verified?'Build passed: runner reported image '+result.Image+'. Rehearsal and deployment have not run.'
     :'Build result unverified. Check the runner before retrying.';
   }else if(kind==='rehearsal'){
    const passed=result.Status==='passed'&&result.CleanupVerified;
    outcome=passed?'passed-clean':result.CleanupVerified?'failed-clean':'cleanup-unverified';
    detail=passed?'Rehearsal passed and cleanup was verified. No deployment ran.':'Rehearsal did not pass. '+(result.CleanupVerified?'Cleanup verified.':'Cleanup not verified.');
   }else{
    outcome=['deployed-verified','previous-verified'].includes(result.Status)?result.Status:'unverified';
    detail=outcome==='deployed-verified'?'Private release deployed and verified.':outcome==='previous-verified'?'The candidate did not pass. The previous release was restored and verified.':'Release outcome unverified. Check the server before retrying.';
   }
   status.textContent=detail+' · '+elapsed(start);
   const mark=outcome==='image-reported'||outcome==='passed-clean'||outcome==='deployed-verified'?'done':
    outcome==='previous-verified'?'rolled-back':outcome==='failed-clean'?'failed':'unverified';
   milestone?.(current(ctx.key)?mark:'');milestone=null;
   if(current(ctx.key)){
    if(outcome==='deployed-verified')window.drydockMilestones?.begin('health-check',binding.revision)('done');
    releaseReceipt={key:ctx.key,detail};
    await explainRunnerReceipt(kind,outcome);
   }
  }catch(error){
   status.textContent=(error.message||'The runner did not return a verified result.')+(action==='review'?' No release was run.':' Verify the runner status before retrying.');
   milestone?.(current(ctx.key)?'unverified':'');
   if(action==='run'&&current(ctx.key))await explainRunnerReceipt(kind,'unverified');
  }finally{busy=false;}
  return true;
 }
 function stagingFiles(){
  const entries=[...visibleServerDrafts().values()];
  if(!entries.length||entries.length>8||entries.some(file=>unsavedServerDrafts.has(file.path)))return null;
  return entries.sort((a,b)=>a.path.localeCompare(b.path)).map(file=>({Path:file.path,Content:file.content}));
 }
 async function reviewStage(message,sourceOnly=false){
  if(busy||lane.deployment.busy)return true;
  const {card,status}=cardFor(message,'Preparing staging review. No server files will change yet.');
  const ctx=scope(),files=sourceOnly?[]:stagingFiles();
  if(!ctx||!files){
   status.textContent=sourceOnly?'Verify the SSH target and refresh the public source review first.':'Verify the target, refresh source review, and save one to eight deployment files before staging.';return true;
  }
  const fileKey=JSON.stringify(files);
  busy=true;stagePlan=null;
  try{
   const plan=await localPost('/api/deployment-stage/plan',{Target:ctx.target,Profile:project.probe.sshScope,Auth:project.probe.sshAuth,
    Repo:project.repo,Revision:planningSourceRevision(),Files:files,SourceOnly:sourceOnly});
   if(!current(ctx.key)||(!sourceOnly&&fileKey!==JSON.stringify(stagingFiles())))return true;
   if(!plan.Ticket||!plan.Host||!plan.Revision)throw Error('No valid staging review was returned.');
   stagePlan={key:ctx.key,ticket:plan.Ticket,host:plan.Host,fileKey,sourceOnly,at:Date.now()};
   status.textContent='Stage '+plan.Repo+' at '+plan.Revision.slice(0,12)+' on '+plan.Host+'?';
   add('p',sourceOnly?'This creates a new checkout of the reviewed commit. It does not copy local drafts, run code, or deploy.':'This creates an isolated checkout, writes the reviewed deployment files, and verifies their checksums. It does not build an image or start a service.',card,'message-text');
   add('p',sourceOnly?'Reply “Approve source checkout” to clone the code.':'Reply “Approve staging” to run that task.',card,'message-text');
  }catch(error){status.textContent=error.message||'Unable to review staging. Nothing was written.';}
  finally{busy=false;}
  return true;
 }
 async function runStage(message,sourceOnly=false){
  if(busy||lane.deployment.busy)return true;
  const p=stagePlan;stagePlan=null;
  const {card,status}=cardFor(message,'Staging the approved deployment checkout…');
  if(!p||p.sourceOnly!==sourceOnly||!current(p.key)||(!sourceOnly&&p.fileKey!==JSON.stringify(stagingFiles()))||Date.now()-p.at>5*60*1000){
   status.textContent='The staging review expired or the files, source, or server changed. Prepare a fresh staging review. Nothing ran.';return true;
  }
  busy=true;
  const start=Date.now(), log=beginDrydockTerminal(p.host,'Deployment files · approved staging');
  const onProgress=window.drydockTerminal.liveReceipt?.(card);
  const event=(state,line)=>onProgress?.({log,id:'deployment-stage',command:sourceOnly?'Check out the reviewed commit':'Stage reviewed commit and deployment files',status:state,line});
  event('running');
  try{
   let checkout='';
   const result=await streamTerminalCheck({Ticket:p.ticket},undefined,line=>{
    if(sourceOnly&&line.startsWith('Verified source checkout: '))checkout=line.slice('Verified source checkout: '.length);
    writeDrydockTerminal(log,line);event('output',line);status.textContent='Staging on the approved server · '+elapsed(start);
   },'/api/deployment-stage/run');
   const passed=result.Status==='completed';
   event(passed?'completed':'failed');
   status.textContent=passed?(sourceOnly?'Source checkout verified. No local drafts were copied and nothing was deployed.':'Checkout and deployment file checksums verified. Nothing was built or deployed.'):'Staging did not finish. Review Terminal before retrying.';
   if(passed&&current(p.key)){
    staged={key:p.key,fileKey:p.fileKey,sourceOnly};
    if(checkout)add('code',checkout,card);
    add('p','Next: ask Chat what the selected build tool still needs. Nothing has been approved for release.',card,'message-text');
   }
  }catch(error){event('failed');status.textContent=error.message||'Staging status unknown. Check Terminal before retrying.';}
  finally{busy=false;}
  return true;
 }
 function beforeDraft(kind){
  const flow=window.drydockWorkflow?.chatContext(),decisions=flow?.memory?.decisions;
  const needsDocker=['dockerfile','compose','jenkins'].includes(kind)&&decisions?.delivery==='docker';
  const needsJenkins=kind==='jenkins'&&decisions?.build==='jenkins';
  if(!['server','aws','azure'].includes(project.target)||(!needsDocker&&!needsJenkins))return true;
  const ctx=scope();
  if(!ctx||!receipt||receipt.key!==ctx.key||Date.now()-receipt.at>=15*60*1000){
   cardFor('','No fresh prerequisite result is available. Ask the model for the next readiness check before drafting.',false);return false;
  }
  const needs=deploymentReadinessSummary({...ctx,docker:needsDocker,jenkins:needsJenkins,jenkinsHere:needsJenkins&&ctx.jenkinsHere},receipt.docker,receipt.rows);
  if(!needs.length)return true;
  const {card}=cardFor('', 'The saved drafts are untouched. Resolve the server prerequisites for this file.',false);
  for(const need of needs)add('p',need,card,'message-text');
  return false;
 }
 async function runModelToolCheck(message,id){
  const c=scope();
  if(!c||busy||lane.deployment.busy)return true;
  const {status}=cardFor(message,'Checking whether '+id+' is on PATH on the selected server. Nothing will be installed.');
  busy=true;
  try{
   const answer=await localPost('/api/integrations/check',{Target:c.target,Profile:project.probe.sshScope,Auth:project.probe.sshAuth,ID:id});
   if(!current(c.key))return true;
   if(!['found','missing','manual'].includes(answer.Status)||typeof answer.Output!=='string')throw Error('No verified availability result.');
   const message=String(answer.Output).slice(0,270);
   status.textContent=message;
   genericToolReceipt={key:c.key,message,at:Date.now()};
  }catch(error){status.textContent=error.message||'Tool availability could not be verified.';}
  finally{busy=false;}
  return true;
 }
 function offerRunnerProposal(card,id){
  const ctx=scope();
  if(!ctx||typeof id!=='string'||!['build','rehearsal','private-release','source-checkout'].includes(id)&&!/^tool-check:[a-zA-Z0-9][a-zA-Z0-9+-]{0,63}$/.test(id))return;
  modelProposal={key:ctx.key,id,expires:Date.now()+3*60*1000};
  add('p',id.startsWith('tool-check:')?'Reply “Run proposed check” to check '+id.slice(11)+' on the selected server. It will not install anything.':'Reply “Review proposed action” to see exactly what would run. Nothing has run yet.',card,'muted');
 }
 // Typed input and model choices share preview routing. Only typed user
 // input can reach the separate approval handlers.
 const handlePreview=message=>{
  if(/^(?:please )?(?:stage source only|clone (?:the )?(?:repo|source) to (?:the )?server)[.!]?$/i.test(message))return reviewStage(message,true);
  const requested=releaseIntent(message);
  if(requested?.[1]==='review')return registeredRelease(message,...requested);
  const generic=/^(?:please )?(?:prepare|review) tool setup ([a-z][a-z0-9+-]{0,63})[.!]?$/i.exec(message);
  if(generic)return reviewPackage(message,generic[1].toLowerCase());
  return false;
 };
 function offerScriptRun(preview,draft){
  if(!/\.sh$/i.test(draft?.Path||'')||!/^#!(?:\/bin\/(?:ba)?sh|\/usr\/bin\/env bash)\n/.test(draft.Content||''))return;
  const ctx=scope(),revision=planningSourceRevision();
  if(!ctx||!project.probe?.sshAuth)return;
  const binding={Target:ctx.target,Profile:project.probe.sshScope,Auth:project.probe.sshAuth,Repo:project.repo,Revision:revision};
  preview.open=true;
  const button=add('button','Run reviewed script on the selected server',preview,'rail-action workbench-primary');
  button.type='button';
  const status=add('p','Runs the exact script above on the selected SSH server. No deployment file is saved.',preview,'muted');
  const run=async()=>{
   if(button.disabled||busy||lane.deployment.busy||!current(ctx.key))return;
   pendingScriptRun=null;button.disabled=true;busy=true;
   let outcome='unverified',started=false,exitCode;
   try{
    status.textContent='Preparing the exact server-bound script…';
    const review=await localPost('/api/chat-script/review',{...binding,Script:draft.Content});
    if(!current(ctx.key)||!review?.Ticket||!review?.Digest)throw Error('Review expired or target changed.');
    const log=beginDrydockTerminal(review.Host,'Approved Chat script');
    const output=add('pre','',preview,'message-text');
    scriptOutput={key:ctx.key,node:output,status,preview};
    status.textContent='Running on '+review.Host+'…';
    started=true;
    const result=await streamTerminalCheck({...binding,Ticket:review.Ticket,Digest:review.Digest},undefined,line=>{
     if(!current(ctx.key))return;
     writeDrydockTerminal(log,line,null);
     output.textContent+=(output.textContent?'\n':'')+line;
    },'/api/chat-script/run');
    outcome=result.Status==='completed'?'exit-zero':result.Status==='nonzero'?'exit-nonzero':'unverified';
    exitCode=Number.isInteger(result.ExitCode)?result.ExitCode:undefined;
    if(outcome!=='unverified'&&exitCode===undefined)outcome='unverified';
    const suffix=exitCode===undefined?'':' (exit '+exitCode+')';
    status.textContent=outcome==='exit-zero'?'Script exited successfully'+suffix+'. Verify the intended change separately.':
     outcome==='exit-nonzero'?'Script exited with an error'+suffix+'. Some steps may already have run.':'Completion could not be verified. Check the server before retrying.';
   }catch(error){status.textContent=started?'Completion could not be verified. Check the server before retrying.':(error.message||'Review failed.')+' Nothing ran.';}
   finally{busy=false;}
   if(started&&current(ctx.key))await explainRunnerReceipt('chat-script',outcome,{subject:String(draft.Purpose||'').replace(/[\r\n]/g,' ').slice(0,160),...(outcome!=='unverified'?{exitCode}:{})});
  };
  pendingScriptRun={current:()=>current(ctx.key)&&preview.open&&!!preview.closest('article')&&preview.closest('article')===thread.lastElementChild,run};
  button.addEventListener('click',run);
 }
  function revealScriptOutput(choice){
  if(!isScriptOutputChoice(choice)||!scriptOutput||!current(scriptOutput.key)||!scriptOutput.node.isConnected)return false;
  const {node,status,preview}=scriptOutput;
  preview.open=true;
  if(!node.textContent)node.textContent='No console output was returned for this run.';
  node.tabIndex=-1;
  node.focus({preventScroll:true});
  node.scrollIntoView({block:'nearest'});
  return true;
 }
 const handleChat=message=>{
  if(/^(?:please )?run (?:this|the reviewed) script[.!]?$/i.test(message)){
   if(pendingScriptRun?.current()){const run=pendingScriptRun.run;return run().then(()=>true);}
   cardFor(message,'No current reviewed script is open on this target. Nothing ran.');return true;
  }
  const preview=handlePreview(message);
  if(preview)return preview;
  if(/^run proposed check[.!]?$/i.test(message)){
   const p=modelProposal;
   if(!p||!p.id.startsWith('tool-check:')||!current(p.key)||Date.now()>=p.expires){
    cardFor(message,'There is no current model-proposed tool check.');return true;
   }
   modelProposal=null;return runModelToolCheck(message,p.id.slice(11));
  }
  if(/^review proposed action[.!]?$/i.test(message)){
   const p=modelProposal;modelProposal=null;
   if(!p||p.id.startsWith('tool-check:')||!current(p.key)||Date.now()>=p.expires){
    cardFor(message,'There is no current model proposal to review. Ask the model what to do next.');return true;
   }
   if(p.id==='source-checkout')return reviewStage(message,true);
   return registeredRelease(message,p.id==='private-release'?'release':p.id,'review');
  }
  if(/^approve source checkout[.!]?$/i.test(message))return runStage(message,true);
  const requested=releaseIntent(message);
  if(requested?.[1]==='run')return registeredRelease(message,...requested);
  const approved=/^approve tool setup ([a-z][a-z0-9+-]{0,63})[.!]?$/i.exec(message);
  if(approved)return runPackage(message,approved[1].toLowerCase());
  // The model-led project path still supports the generic operation gates.
  // Legacy natural-language product shortcuts must not choose its next task.
  if(typeof modelPlanEnabled==='function'&&modelPlanEnabled())return false;

  if(/^(?:please )?(?:prepare|create|draft) (?:the )?docker(?: and compose)? (?:files|drafts)[.!]?$/i.test(message))
   return window.drydockWorkflow?.prepareDockerDrafts?.(message)||false;
  if(/^(?:please )?(?:check (?:deployment )?readiness|check (?:server |deployment )?prerequisites|run (?:the )?(?:deployment )?preflight)[.!]?$/i.test(message))return check(message);
  if(/^(?:please )?(?:stage (?:the )?(?:docker|deployment) files|prepare (?:the )?(?:docker )?staging)[.!]?$/i.test(message))return reviewStage(message);
  if(/^(?:yes[, ]+)?approve (?:docker )?staging[.!]?$/i.test(message))return runStage(message);
  if(/^(?:please )?(?:prepare|review) (?:the )?docker (?:setup|install(?:ation)?)[.!]?$/i.test(message))return prepare(message);
  if(/^(?:yes[, ]+)?(?:approve|install) (?:the )?docker (?:setup|install(?:ation)?)[.!]?$/i.test(message))return install(message);
  return false;
 };
 function contextNote(){
  const c=scope();
  if(!c)return '';
  const latest=receipt?.key===c.key&&Date.now()-receipt.at<15*60*1000?receipt:null;
  const stage=staged?.key===c.key&&(staged.sourceOnly||staged.fileKey===JSON.stringify(stagingFiles()));
  return [
   latest?(latest.needs.length?'Read-only server findings: '+latest.needs.join(' '):'Selected server checks completed without a reported blocker. No build or deployment ran.'):'',
   genericToolReceipt?.key===c.key&&Date.now()-genericToolReceipt.at<15*60*1000?'Read-only tool check: '+genericToolReceipt.message:'',
   releaseReceipt?.key===c.key?releaseReceipt.detail:'',
   packageReceipt?.key===c.key?'Tool setup for '+packageReceipt.id+': '+packageReceipt.detail+' This did not start a release.':'',
   stage?(staged.sourceOnly?'The pinned public revision was checked out on the verified server. No local drafts were copied and no deployment ran.':'The pinned public revision and reviewed deployment files were staged and their checksums verified. The application was not built, started or released.'):''
  ].filter(Boolean).join(' ');
 }
 window.drydockDeploymentHandoff={handleChat,handlePreview,beforeDraft,check,contextNote,offerRunnerProposal,offerScriptRun,revealScriptOutput};
}
