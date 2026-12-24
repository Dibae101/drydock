'use strict';
{
 const checkIDs={'check-os':'system','check-capacity':'disk','check-runtimes':'runtimes'};
 const toolAliases={'gitlab-runner':'gitlab-ci'};
 const nonToolChoices=new Set(['existing','manual','native']);
 let agentBusy=false;
 function button(parent,title,run,{step=false}={}){
  const b=add('button',title,parent,'rail-action');b.type='button';
  if(step)trackChatStep(b);
  b.addEventListener('click',event=>{if(!b.disabled)run(event);});return b;
 }
 function legalToolChoices(){
  const facts=window.drydockWorkflow?.chatContext()?.memory?.decisions||{};
  return [...new Set(['infrastructure','build','delivery','monitoring'].map(id=>facts[id]).filter(id=>typeof id==='string'&&/^[a-z][a-z0-9-]{0,39}$/.test(id)&&!nonToolChoices.has(id)).map(id=>Object.hasOwn(toolAliases,id)?toolAliases[id]:id))];
 }
 function addStaticCheck(runner,context,same){
   const sourceNote=add('p','',runner,'muted');
   sourceNote.setAttribute('role','status');
   button(runner,'Check static build inputs',async event=>{
    if(!same())return;
    const action=event.currentTarget;
    action.disabled=true;
    sourceNote.textContent='Checking the pinned public archive without running its source…';
    try{
     const {repo,revision}=context;
     const result=await localPost('/api/agent/static-build/inspect',{repo,revision});
     if(!same())return;
     sourceNote.textContent=result.Files.length+' static files fit this builder · Source bundle '+result.Digest.slice(0,12)+' · No image was built or deployed.';
     const details=add('details','',runner,'chat-option-disclosure');
     add('summary','Static build inputs',details);
     for(const path of result.Files)add('p',path,details,'muted');
    }catch(error){if(same())sourceNote.textContent=error.message||'Could not verify the static build inputs.';}
    finally{action.disabled=false;}
   });
 }
 function showPlan(card, result, same, context, memoryKey){
  const p=result.Plan; if(!p||!Array.isArray(p.Steps)||!Array.isArray(p.Drafts))throw Error('Invalid agent plan.');
  card.querySelector('.message-text').textContent=p.Summary;
  const meta=add('p','Review only · No command or deployment has run.',card,'muted');
  meta.setAttribute('role','status');
  const runner=add('div','',card,'chat-action-row');
  const runnerStatus=add('p','Rehearsal runner not checked. This plan cannot be applied.',runner,'muted');
  runnerStatus.setAttribute('role','status');
  button(runner,'Check rehearsal runner',async event=>{
   if(!same())return;
   const action=event.currentTarget;
   action.disabled=true;
   runnerStatus.textContent='Checking the dedicated runner without starting anything…';
   try{
    const {target,profile,auth}=context;
    const result=await localPost('/api/agent/runner',{target,profile,auth});
    if(same())runnerStatus.textContent=result.Status==='ready'?'Dedicated rootless runner verified · Nothing ran or deployed.':'Runner could not be verified.';
   }catch(err){if(same())runnerStatus.textContent=err.message||'Runner could not be verified.';}
   finally{action.disabled=false;}
  });
  function showReleaseCheck(parent,binding){
   button(parent,'Check private release readiness',async ev=>{
    if(!same())return;
    const action=ev.currentTarget;
    action.disabled=true;
    const note=add('p','Checking the exact rehearsal and service registration…',parent,'muted');
    note.setAttribute('role','status');
    try{
     const result=await localPost('/api/agent/service-release/preview',binding);
     if(!same())return;
     const p=result.Plan;
     note.textContent='Private release for '+p.Service+' on '+p.Destination+'. Candidate failure will trigger verified rollback if possible.';
     add('p','Previous: '+p.Previous,parent,'muted');
     add('p','Candidate: '+p.Candidate,parent,'muted');
     add('p','Image: '+p.Image,parent,'muted');
     button(parent,'Approve exact private release',async approve=>{
      if(!same()){note.textContent='Project or target changed. Review the release again.';return;}
      approve.currentTarget.disabled=true;
      approve.currentTarget.dataset.completedStep='true';
      note.textContent='Applying the approved private release…';
      const milestone=window.drydockMilestones?.begin('release');
      let milestoneStatus='unverified';
      try{
       const reply=await localPost('/api/agent/service-release/apply',{...binding,ticket:result.Ticket});
       if(!same())return;
       milestoneStatus=reply.Status==='deployed-verified'?'done':reply.Status==='previous-verified'?'rolled-back':'unverified';
       note.textContent=reply.Status==='deployed-verified'?'Private release verified.':
        reply.Status==='previous-verified'?'Release did not pass. Previous version restored and verified.':
        'Release outcome unverified. Check the server before trying again.';
      }catch(err){if(same())note.textContent=err.message||'Could not verify the release.';}
      finally{milestone?.(milestoneStatus);}
     },{step:true});
     action.dataset.completedStep='true';
    }catch(err){if(same()){note.textContent=err.message||'Release readiness could not be verified.';action.disabled=!!action.dataset.completedStep;}}
   },{step:true});
  }
  button(runner,'Prepare isolated rehearsal',async event=>{
   if(!same())return;
   const action=event.currentTarget;
   action.disabled=true;
   const {target,profile,auth,repo,revision}=context;
   const binding={target,profile,auth,repo,revision};
   try{
    const result=await localPost('/api/agent/rehearsal/preview',binding);
    if(!same())return;
    const review=add('div','',card,'agent-check-feedback');
    add('strong','One-shot test only · No deployment',review);
    add('p',repo+' · '+revision.slice(0,12)+' · '+(result.Destination||target),review,'muted');
    add('code',result.Image,review);
    add('p','Runs the registered image without network or host mounts, then verifies cleanup.',review,'muted');
    const outcome=add('p','Waiting for your approval. This approval expires in three minutes.',review,'muted');
    outcome.setAttribute('role','status');
    button(review,'Approve and run isolated rehearsal',async ev=>{
     if(!same()){outcome.textContent='Project or target changed. Prepare a new rehearsal.';return;}
     ev.currentTarget.disabled=true;
     ev.currentTarget.dataset.completedStep='true';
     outcome.textContent='Rehearsal running on the dedicated runner…';
     const milestone=window.drydockMilestones?.begin('rehearsal');
     let milestoneStatus='unverified';
     try{
      const receipt=await localPost('/api/agent/rehearsal/run',{...binding,ticket:result.Ticket});
      if(!same())return;
      milestoneStatus=receipt.Status==='passed'&&receipt.CleanupVerified?'done':'failed';
      outcome.textContent=receipt.Status==='passed'&&receipt.CleanupVerified
       ?'Rehearsal passed · Cleanup verified. No release was deployed.'
       :'Rehearsal did not pass. '+(receipt.TimedOut?'Time limit reached. ':'')+
          (receipt.CleanupVerified?'Cleanup verified.':'Cleanup was not verified.');
      if(receipt.Status==='passed'&&receipt.CleanupVerified)showReleaseCheck(review,binding);
      else if(!action.dataset.completedStep)action.disabled=false;
     }catch(e){if(same())outcome.textContent=e.message||'Rehearsal could not be confirmed.';}
     finally{milestone?.(milestoneStatus);}
    },{step:true});
   }catch(err){
    if(same())runnerStatus.textContent=err.message||'Rehearsal could not be prepared.';
    action.disabled=!!action.dataset.completedStep;
   }
  },{step:true});
  if(p.Steps.some(step=>step.Evidence?.includes('source:index.html')))addStaticCheck(runner,context,same);
  const steps=add('ol','',card,'agent-plan-steps');
  const state=new Map();
  const observations=new Map((context.priorChecks||[]).map(value=>[value.action,value]));
  const {priorChecks,...binding}=context;
  let currentFeedback=null;
  let feedbackSequence=0;
  async function showFeedback(row,retry=true){
   const sequence=++feedbackSequence;
   currentFeedback?.remove();
   const feedback=add('div','',row,'agent-check-feedback');
   currentFeedback=feedback;
   feedback.setAttribute('role','status');
   add('p','Drydock is interpreting this result…',feedback,'muted');
   try{
    const result=await localPost('/api/agent/feedback',{...binding,planSummary:p.Summary,observations:[...observations.values()]});
    if(!same()||sequence!==feedbackSequence){feedback.remove();return;}
    feedback.replaceChildren();
    add('p',result.Summary,feedback);
    add('strong',result.Question,feedback);
   }catch(err){
    if(!same()||sequence!==feedbackSequence){feedback.remove();return;}
    feedback.textContent=err.message||'Muse could not interpret the results.';
    if(retry)button(feedback,'Retry interpretation',()=>{feedback.remove();void showFeedback(row,false);});
   }
  }
  for(const item of p.Steps){
   const row=add('li','',steps);
   add('strong',item.Title,row);
   add('p',item.Reason,row,'muted');
   if(item.After?.length)add('small','After: '+item.After.join(', '),row,'muted');
   const refs=add('details','',row,'chat-option-disclosure');
   add('summary','Evidence',refs);
   for(const v of item.Evidence)add('p',v,refs,'muted');
   const status=add('small',item.Action==='needs-adapter'?'Not executable here':item.Action==='review-draft'?'Review only':'Not run',row,'muted');
   state.set(item.ID,{status,item,done:false});
   if(Object.hasOwn(checkIDs,item.Action)||item.Action==='check-tool'&&/^[A-Za-z0-9][A-Za-z0-9+-]{0,39}$/.test(item.Tool)){
    const toolCheck=item.Action==='check-tool';
    const observationKey=toolCheck?'check-tool:'+item.Tool:item.Action;
    button(row,'Run read-only check',async ev=>{
     if(!same()){status.textContent='Project or target changed. Draft a new plan.';return;}
     if(item.After.some(id=>!state.get(id)?.done)){status.textContent='Complete the required steps first.';return;}
     const action=ev.currentTarget; action.disabled=true;status.textContent='Running…';
     meta.textContent='Read-only check in progress · No deployment has run.';
     const receipt=window.drydockTerminal?.liveReceipt(row);
     try{
      let observed;
      if(toolCheck){
       const log=beginDrydockTerminal(targetNames[context.target]||context.target,'Tool check · '+item.Tool);
       const event=(status,line)=>{if(same())receipt?.({log,id:observationKey,command:'Check '+item.Tool+' on the verified target',status,line});};
       event('running');
       try{
        const result=await localPost('/api/integrations/check',{target:context.target,profile:context.profile,auth:context.auth,id:item.Tool});
        if(!same())return;
        observed={status:result.Status==='found'?'completed':result.Status==='missing'?'nonzero':'failed',output:result.Output||''};
        writeDrydockTerminal(log,observed.output);
        event('output',observed.output);event(observed.status);
       }catch(error){event('failed');throw error;}
      }else{
       const run=await window.drydockTerminal.runCatalogChecks([checkIDs[item.Action]],{onProgress:event=>{if(same())receipt?.(event);}});
       if(!same())return;
       observed=run.results?.[0];
      }
      const passed=observed?.status==='completed';
      state.get(item.ID).done=passed;
      status.textContent=toolCheck?(passed?'Found on PATH · not a readiness check':observed.output||'Not verified'):(passed?'Ran · no changes':'Did not complete');
      meta.textContent='Review only · See the check receipts below. No deployment has run.';
      observations.delete(observationKey);
      observations.set(observationKey,{action:observationKey,status:observed?.status||'failed',output:observed?.output||''});
      try{localStorage.setItem(memoryKey,JSON.stringify([...observations.values()].map(({action,status})=>({action,status}))));}catch(_){}
      await showFeedback(row);
     }catch(error){if(same()){status.textContent=error.message||'Check unavailable.';meta.textContent='Review only · No deployment has run.';}}
     finally{action.disabled=false;}
    });
   }
  }
  if(p.Questions?.length){
   add('h3','Next decision',card,'repo-prompt-heading');
   add('p',p.Questions[0],card);
   if(p.Questions.length>1){
    const more=add('details','',card,'chat-option-disclosure');
    add('summary','Other decisions to review ('+(p.Questions.length-1)+')',more);
    const questions=add('ul','',more);
    for(const q of p.Questions.slice(1))add('li',q,questions);
   }
  }
  if(result.DocumentationFallback)add('p','Muse did not finish choosing docs, so the workspace used official docs for your selected tools.',card,'muted');
  if(result.Docs?.length||result.Missing?.length){
   const sources=add('details','',card,'chat-option-disclosure');add('summary','Official documentation',sources);
   for(const doc of result.Docs||[]){
    const a=add('a',doc.ID,sources);a.href=doc.URL;a.target='_blank';a.rel='noopener noreferrer';
   }
   for(const missing of result.Missing||[])add('p','Unavailable: '+missing,sources,'muted');
  }
  if(p.Drafts.length){
   const bundle=add('details','',card,'chat-option-disclosure');
   add('summary','Review generated files ('+p.Drafts.length+')',bundle);
   for(const draft of p.Drafts){
    const panel=add('details','',bundle,'chat-option-disclosure');
    add('summary',draft.Path,panel);
    add('p',draft.Purpose,panel,'muted');
    const pre=add('pre','',panel,'chat-code');
    add('code',draft.Content,pre);
   }
   const actions=add('div','',bundle,'chat-action-row');
   const hint=add('p','Saving only creates drafts in this workspace. No files are written to the server.',bundle,'muted');
   button(actions,'Save all as local drafts',event=>{
    if(!same()){hint.textContent='Project or target changed. Draft a new plan.';return;}
    try{writeAgentDraftBundle(p.Drafts);hint.textContent='Saved locally. No server files were changed.';event.currentTarget.disabled=true;}
    catch(err){hint.textContent=err.message||'Drafts could not be saved.';}
   });
  }
 }
 async function runAgentPlan(goal='Draft a deployment plan for this repository and the verified Linux server.',echo=''){
  if(agentBusy||lane.deployment.busy||checkingTarget)return true;
  if(echo)showMessage(thread,'user',echo);
  const repo=project.repo,revision=planningSourceRevision(),target=project.target,probe=project.probe,epoch=activeConversation();
  if(!safeName.test(repo)||!/^[a-f0-9]{40}$/.test(revision)||!['aws','azure','server'].includes(target)||!probe?.reachable||project.pending||!probe.sshScope||!probe.sshAuth){
   showMessage(thread,'assistant','Review the public GitHub source and verify the Linux connection before drafting with the agent.');return true;
  }
  if(maybeCredential.test(goal)||goal.length>650){
   showMessage(thread,'assistant','Enter a short deployment goal without credentials.');return true;
  }
  const snapshot=()=>JSON.stringify(legalToolChoices());
  const tools=snapshot(),session=project.planSession;
  const memoryKey='drydock.pipeline.v1:'+session+':agent:'+JSON.stringify([repo,revision,target,probe.sshScope,probe.sshAuth]);
  let priorChecks=[];
  try{
   const prior=JSON.parse(localStorage.getItem(memoryKey)||'[]');
   if(Array.isArray(prior))priorChecks=prior.filter(item=>(Object.hasOwn(checkIDs,item?.action)||/^check-tool:[A-Za-z0-9][A-Za-z0-9+-]{0,39}$/.test(item?.action))&&['completed','nonzero','failed'].includes(item.status)).slice(-4);
  }catch(_){}
  const same=()=>session===project.planSession&&repo===project.repo&&revision===planningSourceRevision()&&target===project.target&&probe===project.probe&&!project.pending&&epoch===activeConversation()&&snapshot()===tools;
  agentBusy=true;lane.deployment.busy=true;
  const card=showMessage(thread,'assistant','Reading the reviewed source and consulting official docs…');
  card.dataset.chatWaiting='true';
  try{
   const context={repo,revision,target,profile:probe.sshScope,auth:probe.sshAuth,goal,tools:JSON.parse(tools),priorChecks};
   const result=await localPost('/api/agent/plan',context);
   if(!same())return true;
   showPlan(card,result,same,context,memoryKey);
  }catch(err){if(same())card.querySelector('.message-text').textContent=err.message||'The agent plan could not be drafted.';}
  finally{delete card.dataset.chatWaiting;agentBusy=false;lane.deployment.busy=false;}
  return true;
 }
 window.drydockAgentPlanner={run:runAgentPlan,addStaticCheck};
}
