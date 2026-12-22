'use strict';

const sideChatMenu=document.getElementById('side-chat-menu');
sideChatMenu.addEventListener('click',event=>{
 if(event.target.closest('.side-chat-options button'))sideChatMenu.open=false;
},true);
sideChatMenu.addEventListener('keydown',event=>{
 if(event.key==='Escape'&&sideChatMenu.open){
  event.preventDefault();sideChatMenu.open=false;sideChatMenu.querySelector('summary').focus();
 }
});
document.addEventListener('pointerdown',event=>{
 if(sideChatMenu.open&&!sideChatMenu.contains(event.target))sideChatMenu.open=false;
});
const sidePanel=document.getElementById('btw-panel');
const sideToggle=document.getElementById('btw-toggle');
const helpLauncher=document.getElementById('help-launcher');
let helpReturn=null;
const sideClose=document.getElementById('btw-close');
const sideThread=document.getElementById('btw-thread');
const sideForm=document.getElementById('btw-form');
const sideInput=document.getElementById('btw-input');
const lane={deployment:{busy:false},side:{history:[],busy:false}};
const projectConversation=createProjectConversation();
function activeConversation(){return projectConversation.select(project.repo,project.facts?.ImportID);}
function projectSourceContext(){
 if(!project.repo)return {};
 return archiveID.test(project.repo)?{source:'zip'}:
  safeName.test(project.repo)?{source:'github',projectName:project.repo,
   ...(project.repoFresh&&/^[A-Za-z0-9][A-Za-z0-9._/-]{0,119}$/.test(project.facts?.Branch||'')?{repoBranch:project.facts.Branch}:{})}:{};
}

let pendingCloud='', pendingTargetActions=null;
let reviewedPublicSource=null;
function currentRepoReview(){return project.repoFresh&&reviewedPublicSource?.repo===project.repo&&reviewedPublicSource.summary?{repoReview:reviewedPublicSource.summary}:{};}
function planningSourceRevision(){
 if(!project.repoFresh)return '';
 const revision=project.facts?.Revision||(reviewedPublicSource?.repo===project.repo?reviewedPublicSource.revision:'')||'';
 return /^[0-9a-f]{12,64}$/i.test(revision)?revision:'';
}
let sshChatDraft=null, pendingSSHGuidance=null, sshPromptCard=null;
// Connection fields belong only to this live chat. Discard legacy drafts
// without reading them; saved profiles are a separate explicit action.
try{sessionStorage.removeItem('drydock:ssh-chat-draft');}catch(_){}
function sshDraftScope(){return JSON.stringify([project.repo,project.facts?.ImportID||'']);}
function resetSSHChat(){
 pendingSSHGuidance?.abort();pendingSSHGuidance=null;
 if(sshPromptCard?.dataset.sshPending==='true')sshPromptCard.remove();
 else sshPromptCard?.querySelector('.ssh-draft-controls button')?.remove();
 sshPromptCard=null;
 sshChatDraft=null;window.drydockSSHChat?.clear();
}
document.addEventListener('drydock:workspace-reset',()=>{projectConversation.clear();resetSSHChat();clearPendingCloud();});
document.addEventListener('drydock:source-cleared',()=>{projectConversation.clear();clearPendingCloud();});
document.addEventListener('drydock:repo',()=>queueMicrotask(()=>{
 activeConversation();
 if(sshChatDraft&&sshChatDraft.scope!==sshDraftScope()){resetSSHChat();clearPendingCloud();}
}));

function sshConversation(message,details=null,{echo=true,provider='',modelReply=''}={}){
 const intent=deploymentTargetIntent(message,pendingCloud);
 if(intent?.action==='cloud')return false;
 const hint=targetHint(message);
 const target=provider||(Object.hasOwn(serverNames,hint)?hint:'')||pendingCloud||
   (sshChatDraft?.scope===sshDraftScope()?sshChatDraft.target:'')||(details?'server':'');
 if(!details){
  if(!sshChatDraft||sshChatDraft.scope!==sshDraftScope()||!target||sshChatDraft.target!==target||
     !/^(?:(?:please|can you|could you) )?(?:how (?:do|can) i (?:ssh|connect|(?:create|save) (?:an? |the )?(?:ssh )?profile)|(?:show|give) (?:me )?(?:the )?(?:(?:ssh|connection) )?(?:commands|steps)|(?:set up|configure) ssh)\b/i.test(message))return false;
 }
 sshChatDraft=mergeSSHDraft(sshChatDraft,details,sshDraftScope(),target);

 if(echo)showMessage(thread,'user',message);
 void presentSSHChat({message,modelReply});
 return true;
}
function highlightDeploymentReply(node,draft){
 if(!node)return;
 const name=projectSourceLabel();
 const short=project.repo&&safeName.test(project.repo)?project.repo.split('/')[1]:'';
 const parts=chatEmphasisParts(node.textContent,[draft?.host,draft?.user,name,short,'SSH username','Linux server']);
 node.replaceChildren(...parts.map(part=>{
  if(!part.strong)return document.createTextNode(part.text);
  const strong=document.createElement('strong');
  strong.textContent=part.text;return strong;
 }));
}
function labelModelReply(card){
 const label=card.querySelector('.message-label');
 if(label)label.textContent=card.closest('#btw-thread')?'Drydock · Side chat':'Drydock';
 card.dataset.origin='model';
}
function sshContextFor(draft,target,present=false){
 return {host:!!draft?.host,user:!!draft?.user,target:target||'',present,
  ...(draft?.host?{hostValue:draft.host}:{}),...(draft?.user?{userValue:draft.user}:{}),
  ...(draft?.port?{port:draft.port}:{})};
}
async function presentSSHChat({message='',existing=null,modelReply=''}={}){
 const d=sshChatDraft;
 if(!d||d.scope!==sshDraftScope())return;
 if(!d.target)d.target='server';
 pendingCloud=d.target;
 pendingTargetActions?.remove();
 window.drydockSSHChat?.clear();
 const superseded=sshPromptCard;
 const card=existing||showMessage(thread,'assistant','Drydock is reading your SSH details…');
 if(superseded&&superseded!==card){
  if(superseded.dataset.sshPending==='true')superseded.remove();
  else superseded.querySelector('.ssh-draft-controls button')?.remove();
 }
 sshPromptCard=card;
 const body=card.querySelector('.message-text');
 card.querySelector('.ssh-draft-controls')?.remove();
 card.querySelector('.deployment-next-question')?.remove();
 pendingSSHGuidance?.abort();
 const controller=new AbortController();
 pendingSSHGuidance=controller;
 body.textContent='Drydock is reading your SSH details…';
 card.dataset.sshPending='true';
 const current=()=>!controller.signal.aborted&&card.isConnected&&sshChatDraft===d&&sshDraftScope()===d.scope&&pendingCloud===d.target&&sshPromptCard===card;
 const dismissStale=()=>{if(sshPromptCard!==card)card.remove();};
 const chatEpoch=activeConversation();
 let reply=modelReply;
 const fits=answer=>answer&&!maybeCredential.test(answer)&&sshDraftReplyFits(answer,d);
 if(!fits(reply)){
  try{
   const request=message||'Help me continue SSH setup with the confirmed fields.';
   const response=await localPost('/api/conversation',{
    mode:'deployment',...projectSourceContext(),phase:'connect-'+d.target,
    sshContext:sshContextFor(d,d.target,true),
    messages:projectConversation.messages(request)
   },controller.signal);
   if(!current()){dismissStale();return;}
   const proposed=message?groundedSSHHint(response.ssh,message)?.details:null;
   if(proposed)for(const key of ['host','user','port'])if(!d[key]&&proposed[key])d[key]=proposed[key];
   reply=response.reply;
  }catch(_){reply='';}
  finally{if(pendingSSHGuidance===controller)pendingSSHGuidance=null;}
 }else if(pendingSSHGuidance===controller)pendingSSHGuidance=null;
 if(!current()){dismissStale();return;}
 delete card.dataset.sshPending;
 window.drydockSSHChat?.prefill(d.target,d);
 const ready=!!(d.host&&d.user);
 const controls=add('div','',card,'ssh-draft-controls');
 if(fits(reply)){
  labelModelReply(card);renderDecisionReply(body,reply);
  if(message)projectConversation.remember(chatEpoch,message,reply);
 }else{
  card.dataset.origin='notice';
  const [summary,question]=sshDraftNextStep(d);
  body.textContent=summary;
  if(question)add('strong',question,add('p','',controls,'message-text deployment-next-question'));
  if(!ready){
   const retry=add('button','Retry model guidance',controls,'rail-action');
   retry.type='button';
   retry.addEventListener('click',()=>{if(current())void presentSSHChat({message,existing:card});});
  }
 }
 highlightDeploymentReply(body,d);
 if(ready)window.drydockSSHChat?.show(card,d.target,d,current);
 else if(d.host&&fits(reply)){add('small','SSH draft · '+d.host+' · username needed',controls,'muted');}
 else if(draftProfiles?.[d.target]&&!d.user&&!d.host&&!d.port){
  const saved=add('button','Check saved '+serverNames[d.target]+' connection',controls,'rail-action');saved.type='button';
  saved.addEventListener('click',()=>{if(current()&&!d.host&&!d.user&&!d.port&&!checkingTarget&&!lane.deployment.busy)chooseTarget(d.target);});
 }
 card.scrollIntoView({block:'nearest'});
}
function showWorkspaceFromChat(view,message='',{receipt=true}={}){
 if(message)showMessage(thread,'user',message);
 if(view==='status'&&receipt){
  const verified=!!(project.probe?.reachable&&!project.pending);
  const card=showMessage(thread,'assistant',verified?
   targetNames[project.target]+' is connected. '+[project.probe.os,project.probe.architecture].filter(Boolean).join(' · ')+
   (project.probe.ready?' · Capacity check passed.':' · Capacity needs review.'):
   'No verified target yet. Connect a server or choose this computer to see its status.');
  if(!verified)suggestTargets(card);
 }
 if(view==='terminal')setDrydockTerminal(true);
 else if(view==='project-files'||view==='deployment-files')document.dispatchEvent(new CustomEvent('drydock:files-view',{detail:view==='project-files'?'source':'deploy'}));
 else document.dispatchEvent(new CustomEvent('drydock:panel',{detail:view}));
}

const maybeCredential=/-----BEGIN [A-Z ]*PRIVATE KEY-----|\b(?:gh[pousr]_[a-z0-9]+|github_pat_[a-z0-9_]+|AKIA[A-Z0-9]{16}|sk-[a-z0-9_-]{12,}|muse-token-[a-z0-9_-]+)\b|(?:api[_ -]?key|token|password)\s*[:=]\s*\S+/i;

const sideGuide=document.getElementById('btw-guide');
const sideMode=document.getElementById('btw-chat-mode');
const sideNext=document.getElementById('btw-next');
let sideChatActive=false;
function setSideMode(chat){
 sideChatActive=chat;
 sideGuide.hidden=chat;sideThread.hidden=!chat;sideForm.hidden=!chat;sideNext.hidden=chat;
 sideMode.textContent=chat?'Back to the guide':'Ask in side chat';
 document.getElementById('btw-heading').textContent=chat?'Help side chat':'Help guide';
 (chat?sideInput:sideGuide).focus();
}
function showSide(open,{chat=false}={}){
 if(open&&sidePanel.hidden)helpReturn=document.activeElement;
 sidePanel.hidden=!open;
 sideToggle.setAttribute('aria-expanded',String(open));
 helpLauncher.setAttribute('aria-expanded',String(open));
 helpLauncher.setAttribute('aria-label',open?'Close Help':'Open Help guide');
 if(open){
  sideChatMenu.open=false;document.dispatchEvent(new Event('drydock:close-setup'));setSideMode(chat);
 }else{
  if(helpReturn instanceof HTMLElement&&!helpReturn.closest('[hidden],#side-chat-menu'))helpReturn.focus();
  else helpLauncher.focus();
  helpReturn=null;
 }
}
sideMode.addEventListener('click',()=>setSideMode(!sideChatActive));
sideToggle.addEventListener('click',()=>showSide(sidePanel.hidden,{chat:true}));
helpLauncher.addEventListener('click',()=>showSide(sidePanel.hidden));
sideNext.addEventListener('click',()=>{
 showSide(false);document.dispatchEvent(new Event('drydock:continue-deployment'));
});
sideClose.addEventListener('click',()=>showSide(false));
sidePanel.addEventListener('keydown',e=>{if(e.key==='Escape')showSide(false);});

function appendCodeBlock(parent,source,label='Code',collapse=true){
 const box=add(collapse?'details':'figure','',parent,'chat-code');
 if(collapse){
  const summary=add('summary','',box,'chat-code-summary');
  add('span',label,summary);
  add('small',source.trimEnd().split('\n').length+' lines',summary,'muted');
 }
 const toolbar=add('div',collapse?'':label,box,'chat-code-toolbar');
 const copy=add('button','Copy code',toolbar,'rail-action');
 copy.type='button';
 copy.addEventListener('click',async()=>{
  try{await navigator.clipboard.writeText(source);copy.textContent='Copied';}
  catch(_){copy.textContent='Select code to copy';}
 });
 const pre=add('pre','',box);pre.tabIndex=0;
 pre.setAttribute('aria-label',label+' preview');
 add('code',source,pre);
 return box;
}
function showMessage(where,role,content,{follow=true}={}){
 const item=add('article','',where,'bubble conversation-item'+(role==='user'?' person':' assistant-message'));
 if(role==='assistant')add('small',where===sideThread?'Drydock · Side chat':'Drydock',item,'message-label');
 const fence=/```([\w.+-]*)\s*\n([\s\S]*?)```/g;
 const blocks=role==='assistant'?[...content.matchAll(fence)]:[];
 if(!blocks.length)add('p',content,item,'message-text');
 else{
  let offset=0;
  for(const block of blocks){
   const before=content.slice(offset,block.index).trim();
   if(before)add('p',before,item,'message-text');
   appendCodeBlock(item,block[2].trimEnd(),block[1]||'Code');
   offset=block.index+block[0].length;
  }
  if(content.slice(offset).trim())add('p',content.slice(offset).trim(),item,'message-text');
 }
 followChatEnd(where,follow);
 return item;
}
async function localPost(endpoint,body,signal){
 const r=await fetch(endpoint,{signal,method:'POST',headers:{'Content-Type':'application/json','X-Drydock-Conversation':'1'},body:JSON.stringify(body)});
 if(!r.ok){const error=Error((await r.text()).trim());error.status=r.status;throw error;}
 return r.json();
}
// Format the model's one closing question as a separate, accessible line.
function renderDecisionReply(node,reply){
 const parts=splitDeploymentReply(reply);
 node.textContent=parts.body;
 if(parts.question){
  const next=document.createElement('p');next.className='message-text deployment-next-question';
  add('strong',parts.question,next);node.after(next);
 }
 return parts;
}
function workflowConversationFields(workflow,phase=workflow?.phase){
 if(!phase)return {};
 const mapNote=window.drydockTaskMap?.contextNote();
 const memory=workflow?.memory&&mapNote?{...workflow.memory,note:[workflow.memory.note,mapNote].filter(Boolean).join('\n').slice(0,1950)}:workflow?.memory;
 const openQuestion=!workflow?.task?(projectConversation.question(workflow?.scope)||(workflow?.focus?window.drydockWorkflow?.lastPlanningQuestion?.():'')):'';
 return {phase,...(memory?{memory}:{}),...(workflow?.task?{task:workflow.task}:{}),
  ...(workflow?.focus?{focus:workflow.focus}:{}),...(openQuestion?{openQuestion}:{})};
}
let pendingDeploymentGuidance=null;
async function deploymentGuidance(card,kind,request){
 const node=card.querySelector('.message-text');
 const retry=add('button','Retry guidance',card,'rail-action');
 retry.type='button';retry.hidden=true;
 const snapshot=()=>JSON.stringify([activeConversation(),project.target,window.drydockWorkflow?.chatContext()]);
 const scope=snapshot();
 async function run(){
  retry.hidden=true;
  if(scope!==snapshot()){
   node.textContent='That planning question is out of date. Continue from the current plan.';
   return;
  }
  card.querySelector('.deployment-next-question')?.remove();
  pendingDeploymentGuidance?.abort();
  const controller=new AbortController();
  pendingDeploymentGuidance=controller;
  node.textContent='Drydock is thinking…';
  let follow=false;
  try{
   const chatEpoch=activeConversation();
   const workflow=window.drydockWorkflow?.chatContext();
   const result=await localPost('/api/conversation',{
    mode:'deployment',guide:kind,...currentRepoReview(),target:project.probe?.reachable?project.target:'',
    ...projectSourceContext(),
    ...workflowConversationFields(workflow),
    messages:projectConversation.messages(request)
   },controller.signal);
   if(!card.isConnected)return;
   follow=chatAtEnd(thread);
   if(controller.signal.aborted||scope!==snapshot()){
    node.textContent=controller.signal.aborted?'':'That planning question is out of date. Continue from the current plan.';
    return;
   }
   const reply=splitDeploymentReply(result.reply);
   if(['sequence','choose'].includes(kind)&&(!reply.question||reply.body.split(/\s+/).length>45||/[?]/.test(reply.body)||/^\s*[-*#]\s/m.test(reply.body)))throw Error('Invalid guided turn');
   renderDecisionReply(node,result.reply);
   labelModelReply(card.closest('article')||card);
   if(reply.question){
    projectConversation.ask(chatEpoch,workflow?.scope,reply.question);
    window.drydockWorkflow?.rememberPlanningQuestion?.(workflow?.scope,reply.question,reply.body);
    document.dispatchEvent(new Event('drydock:plan-memory-changed'));
   }
  }catch(_){
   if(!card.isConnected)return;
   if(controller.signal.aborted){node.textContent='';return;}
   follow=chatAtEnd(thread);
   node.textContent='The model couldn’t provide guidance just now. Retry, or ask Drydock a question when it’s available.';
   retry.hidden=false;
  }finally{if(pendingDeploymentGuidance===controller)pendingDeploymentGuidance=null;followChatEnd(thread,follow);}
 }
 retry.addEventListener('click',run);
 await run();
}
async function talk(mode,message,where,{view='',terminalEvidence=null,echo=true}={}){
 const desc=lane[mode];
 if(desc.busy)return;
 if(mode==='deployment')pendingDeploymentGuidance?.abort();
 const chatEpoch=mode==='deployment'?activeConversation():null;
 const currentProject=()=>mode==='side'||chatEpoch===activeConversation();
 const actionScope=()=>JSON.stringify([activeConversation(),project.target,project.probe?.reachable,pendingCloud,window.drydockWorkflow?.chatContext()?.scope]);
 const requestedActionScope=mode==='deployment'?actionScope():null;
 desc.busy=true;
 const button=(mode==='side'?sideForm:targetForm).querySelector('[type=submit]');
 button.disabled=true;
 if(echo)showMessage(where,'user',message);
 const wait=showMessage(where,'assistant','Drydock is thinking…');
 let follow=false;
 try{
  const workflow=mode==='deployment'?window.drydockWorkflow?.chatContext():null;
  const messages=mode==='deployment'?projectConversation.messages(message):
   [...desc.history,{role:'user',content:message}].slice(-7);
  const chosenCloud=mode==='deployment'&&workflow?.phase==='target'?pendingCloud:'';
  const phase=chosenCloud?'connect-'+chosenCloud:workflow?.phase;
  const draft=mode==='deployment'&&sshChatDraft?.scope===sshDraftScope()?sshChatDraft:null;
  const sshContext=mode==='deployment'&&!view&&!terminalEvidence&&(draft||chosenCloud||workflow?.phase==='target')?sshContextFor(draft,draft?.target||chosenCloud):null;
  const result=await localPost('/api/conversation',{
   mode,...(terminalEvidence?{terminalEvidence}:{}),...(mode==='deployment'?currentRepoReview():{}),
   ...(mode==='deployment'&&!view&&!terminalEvidence&&workflow?.focus&&wantsPlanningOptions(message)?{guide:'options'}:{}),
   ...(view?{view,connection:project.probe?.reachable&&!project.pending?'verified':'unverified'}:{}),
   ...(mode==='deployment'&&!view&&workflow?.showDraftAction?{canPreviewDraft:true}:{}),
   ...(sshContext?{sshContext}:{}),...(mode==='deployment'?projectSourceContext():{}),target:mode==='deployment'&&project.probe?.reachable?checkedTarget:'',...workflowConversationFields(workflow,phase),messages
  });
  follow=chatAtEnd(where);
  wait.remove();
  if(!currentProject()||(mode==='deployment'&&actionScope()!==requestedActionScope))return;
  const interpreted=sshContext?groundedSSHHint(result.ssh,message):null;
  if(interpreted&&(interpreted.target||Object.keys(interpreted.details).length)&&
    sshConversation(message,interpreted.details,{echo:false,provider:interpreted.target,modelReply:result.reply}))return;
  const card=showMessage(where,'assistant',mode==='deployment'&&!result.reply.includes('\`\`\`')?'':result.reply,{follow:false});labelModelReply(card);
  if(mode==='deployment'){
   let delivered=result.reply;
   if(!result.reply.includes('\`\`\`')){
    const hasProposal=window.drydockWorkflow?.offerPlanningAnswer?.(card,result.planChoice,message);
    delivered=hasProposal?(splitDeploymentReply(result.reply).body||'Confirm the choice to save it to this plan.'):result.reply;
    renderDecisionReply(card.querySelector('.message-text'),delivered);
   }
   highlightDeploymentReply(card.querySelector('.message-text'),draft);
   projectConversation.remember(chatEpoch,message,delivered);
   const asked=splitDeploymentReply(delivered).question;
   // Remember only the model's question for this decision's scope.
   if(asked&&workflow?.focus&&!view&&!result.planChoice){
    projectConversation.ask(chatEpoch,workflow.scope,asked);
    window.drydockWorkflow?.rememberPlanningQuestion?.(workflow.scope,asked,splitDeploymentReply(delivered).body);
    document.dispatchEvent(new Event('drydock:plan-memory-changed'));
   }
  }
  else desc.history=[...messages,{role:'assistant',content:result.reply.slice(0,600)}].slice(-6);
  if(mode==='deployment'&&view){
   // The user's explicit view request can open the existing UI; model text is
   // not authorization to execute commands or edit files.
   showWorkspaceFromChat(view,'',{receipt:false});
   return;
  }
  if(mode==='deployment'){
   const labels={project:'Projects',tools:'Tools',cloud:'Cloud Platforms',status:'Server status',terminal:'Terminal','project-files':'Project files','deployment-files':'Deployment files',map:'Task map',settings:'Settings',ssh:'Set up SSH here'};
   if(result.action==='draft-preview'&&workflow?.showDraftAction){
    const button=add('button','Preview next deployment draft',card,'rail-action');button.type='button';
    button.addEventListener('click',()=>{if(actionScope()===requestedActionScope)window.drydockWorkflow?.prepareNextDraft();});
   }
   if(Object.hasOwn(labels,result.action)&&!(result.action==='ssh'&&project.probe?.reachable&&!project.pending)){
    const click=add('button',result.action==='ssh'?labels.ssh:'Open '+labels[result.action],card,'rail-action');click.type='button';
    click.addEventListener('click',()=>{
     if(actionScope()!==requestedActionScope)return;
     if(result.action!=='ssh'){showWorkspaceFromChat(result.action);return;}
     if(sshChatDraft?.scope===sshDraftScope())presentSSHChat();
     else if(chosenCloud===pendingCloud&&chosenCloud){sshChatDraft={scope:sshDraftScope(),target:chosenCloud};presentSSHChat();}
     else offerServerTypes();
    });
   }
   if(/\/btw\b/i.test(result.reply)){
    const b=add('button','Open /btw',card,'rail-action');b.type='button';b.addEventListener('click',()=>showSide(true,{chat:true}));
   }else if(chosenCloud&&result.action!=='ssh'){
    cloudConnectionActions(card,chosenCloud);
   }else if(!project.probe?.reachable&&/\b(?:which|where|options|target|server)\b/i.test(message)){
    suggestTargets(card,targetHint(message));
   }

  }
 }catch(error){
  follow=chatAtEnd(where);
  wait.remove();
  if(!currentProject()||(mode==='deployment'&&actionScope()!==requestedActionScope))return;
  const card=showMessage(where,'assistant',error.message.includes('credentials')?'Please remove credentials from the message before sending.':error.message.includes('timeout')?'The model didn’t finish in time. Try again when it’s ready.':'Drydock didn’t reply. Try again in a moment.',{follow:false});
  if(view){showWorkspaceFromChat(view,'',{receipt:false});return;}
  if(mode==='deployment'&&!project.probe?.reachable){
   if(pendingCloud)cloudConnectionActions(card,pendingCloud);
   else suggestTargets(card,targetHint(message));
  }
 }finally{if(currentProject())followChatEnd(where,follow);
  desc.busy=false;button.disabled=false;}
}

async function validateFromChat(message,ids,{echo=true,finish=null}={}){
 if(lane.deployment.busy)return;
 if(echo)showMessage(thread,'user',message);
 const flow=window.drydockWorkflow, next=flow?.chatContext();
 if(!window.drydockTerminal?.verified()||next?.phase!=='prepare'||next.focus){
  showMessage(thread,'assistant','Finish choosing the stack and verify the target before running plan checks. Nothing ran.');
  return;
 }
 const samePlan=()=>activeConversation()===epoch&&project.probe===probe&&
  flow.chatContext()?.scope===next.scope&&JSON.stringify(flow.chatContext()?.memory?.decisions)===decisions;
 const epoch=activeConversation(), probe=project.probe, decisions=JSON.stringify(next.memory?.decisions);
 const card=showMessage(thread,'assistant','Running the selected read-only checks. Live output is in Terminal.');
 const status=card.querySelector('.message-text');
 const submit=targetForm.querySelector('[type=submit]');
 lane.deployment.busy=true;submit.disabled=true;
 let report;
 try{report=await window.drydockTerminal.runCatalogChecks(ids);}
 catch(error){status.textContent=error.message||'The readiness checks could not run.';}
 finally{lane.deployment.busy=false;submit.disabled=false;}
 if(!report||!samePlan())return;
 const success=report.results.length===ids.length&&report.results.every(item=>item.status==='completed');
 status.textContent=success?'Read-only checks finished. No files or settings changed.':'Some checks did not complete. See Terminal; no files or settings changed.';
 const request=success?
  'Summarize the actual terminal evidence briefly. We have finished this validation task. Explain the next planned task and ask whether to start it. Nothing beyond the checks has run.':
  'Summarize the failed check evidence and ask one question about what needs attention before continuing.';
 await talk('deployment',request,thread,{terminalEvidence:report.results,echo:false});
 if(success&&samePlan()&&finish)finish(card);
}

function targetHint(message){
 const targets=[
  ['local',/\b(?:locally|local|mac|my (?:computer|machine|laptop)|this computer|on premises)\b/i],
  ['aws',/\b(?:aws|ec2|amazon(?: web services)?)\b/i],
  ['azure',/\b(?:azure|microsoft cloud)\b/i]
 ].filter(([,match])=>match.test(message));
 return targets.length===1?targets[0][0]:'';
}
const serverNames={server:'Linux server',aws:'AWS EC2',azure:'Azure VM'};
function offerCloudConnection(id,{echo=true,intro=''}={}){
 const message=id==='server'?'Connect an existing Linux server':'Connect to '+serverNames[id];
 if(echo)showMessage(thread,'user',message);
 if(sshChatDraft?.scope!==sshDraftScope()||sshChatDraft.target!==id)sshChatDraft={scope:sshDraftScope(),target:id};
 void presentSSHChat({message:(intro?intro+' ':'')+message});
}
function cloudConnectionActions(card,id){
 pendingTargetActions?.remove();
 const actions=add('div','',card,'suggested-targets');
 pendingTargetActions=actions;
 const setup=add('button','Set up SSH for '+serverNames[id],actions,'rail-action');setup.type='button';
 setup.addEventListener('click',()=>{
  if(sshChatDraft?.scope===sshDraftScope()&&(!sshChatDraft.target||sshChatDraft.target===id))sshChatDraft.target=id;
  else sshChatDraft={scope:sshDraftScope(),target:id};
  presentSSHChat();
 });
 const configuring=()=>!!(sshChatDraft?.scope===sshDraftScope()&&
  (sshChatDraft.host||sshChatDraft.user||sshChatDraft.port));
 if(draftProfiles?.[id]&&!configuring()){
  const saved=add('button','Check saved '+serverNames[id]+' connection',actions,'rail-action');saved.type='button';
  saved.addEventListener('click',()=>{if(!configuring()&&!checkingTarget&&!lane.deployment.busy)chooseTarget(id);});
 }
 const other=add('button','Choose another target',actions,'rail-action');other.type='button';
 other.addEventListener('click',()=>{
  if(!checkingTarget&&!lane.deployment.busy){offerOtherTargets();promptInput.focus({preventScroll:true});}
 });
}
function clearPendingCloud(){
 if(sshChatDraft)resetSSHChat();
 pendingCloud='';
 pendingTargetActions?.remove();
 pendingTargetActions=null;
}
function offerOtherTargets(){
 resetSSHChat();
 clearPendingCloud();
 suggestTargets(showMessage(thread,'assistant','Where would you like the app to run?'));
}
async function handleTypedTarget(intent,original=''){
 if(intent.action==='choose'){offerOtherTargets();return;}
 if(intent.action==='server'){offerServerTypes();return;}
 if(intent.action==='cloud'){offerCloudAccounts(intent.target);return;}
 if(intent.action!=='check'&&Object.hasOwn(serverNames,intent.target)&&sshChatDraft?.scope===sshDraftScope()&&!sshChatDraft.target){
  sshChatDraft.target=intent.target;presentSSHChat();return;
 }
 const id=intent.target;
 if(intent.action==='check'&&sshChatDraft?.scope===sshDraftScope()&&sshChatDraft.target===id){
  presentSSHChat();return;
 }
 if(sshChatDraft?.target&&sshChatDraft.target!==id){resetSSHChat();}
 if(id==='local'||(intent.action==='check'&&draftProfiles?.[id])){
  const epoch=activeConversation();
  await chooseTarget(id,{echo:false});
  if(original&&epoch===activeConversation()&&project.target===id&&project.probe?.reachable&&!project.pending)
   projectConversation.remember(epoch,original,'The selected destination passed a read-only check. No install or deployment ran; any requested constraints are planning context, not verified changes.');
  return;
 }
 if(project.target===id&&project.probe?.reachable&&!project.pending&&intent.action!=='check'){
  const card=showMessage(thread,'assistant',targetNames[id]+' is already connected. Continue with this server, or set up SSH for a different one.');
  pendingCloud=id;
  const next=add('button','Continue with '+targetNames[id],card,'rail-action');next.type='button';
  next.addEventListener('click',continueAfterTarget);
  cloudConnectionActions(card,id);
  return;
 }
 offerCloudConnection(id,{echo:false});
}
function setupChoice(group,label,detail,select){
 const b=add('button','',group,'rail-action chat-setup-choice');
 b.type='button';
 add('strong',label,b);
 if(detail)add('small',detail,b);
 b.addEventListener('click',async()=>{
  if(checkingTarget||lane.deployment.busy)return;
  group.remove();
  await select();
 });
 return b;
}
function offerServerTypes(card=null,onSelect=null){
 const id='server';
 if(onSelect){onSelect(id);return;}
 if(sshChatDraft?.scope!==sshDraftScope()||sshChatDraft.target!==id){
  sshChatDraft={scope:sshDraftScope(),target:id};
 }
 void presentSSHChat({existing:card,message:'I have an existing Linux server to deploy to. Help me connect in this chat.'});
}
function offerCloudAccounts(provider='',card=null){
 clearPendingCloud();
 const names={aws:'AWS account',azure:'Azure / AKS',gcp:'Google Cloud / GKE'};
 const descriptions={aws:'Check identity and regional read access',azure:'Setup guide only',gcp:'Setup guide only'};
 function open(id){
  document.dispatchEvent(new CustomEvent('drydock:panel',{detail:'cloud'}));
  document.querySelector('[data-cloud-provider="'+id+'"]').click();
 }
 const own=Object.hasOwn(names,provider);
 card??=showMessage(thread,'assistant',own?
  names[provider]+' is a cloud setup path, separate from an SSH connection to a server. '+(provider==='aws'?'You can check your signed-in account. This does not verify a deployment target.':'Drydock has setup guidance, not a live account connection for this provider.') :
  'Which cloud account or managed service are you setting up? This is separate from connecting to an existing server.');
 const group=add('div','',card,'suggested-targets setup-choice-group');
 for(const id of (own?[provider]:Object.keys(names)))setupChoice(group,names[id],descriptions[id],()=>open(id));
 setupChoice(group,'Connect an existing Linux server','Use SSH instead',()=>offerServerTypes());
 card.scrollIntoView({block:'nearest'});
}
function optionalChatSuggestions(card){
 const disclosure=add('details','',card,'chat-option-disclosure');
 add('summary','Suggestions (optional)',disclosure);
 return add('div','',disclosure,'suggested-targets');
}
function suggestTargets(card,likely='',onSelect=null){
 const group=optionalChatSuggestions(card);
 group.classList.add('setup-choice-group');
 const options={
  local:['Use this computer','Build or run here',()=>onSelect?onSelect('local'):chooseTarget('local')],
  server:['Connect an existing Linux server','Connect over SSH to a machine you already have',()=>offerServerTypes(null,onSelect)],
  cloud:['Cloud account or managed service','Set up access or view provider guidance',()=>offerCloudAccounts()]
 };
 const order=likely==='aws'||likely==='azure'?['server','local','cloud']:['local','server','cloud'];
 for(const id of order)setupChoice(group,...options[id]);
}
function guideAction(label,detail,{target=false,actionLabel='',action=null}={}){
 selectWorkspaceTab('chat');
 if(!sidePanel.hidden)showSide(false);
 document.dispatchEvent(new Event('drydock:close-setup'));
 const verified=()=>!!(project.target&&project.probe?.reachable&&!project.pending);
 const card=showMessage(thread,'assistant',label+' · '+detail);
 const button=(label,onClick)=>{
  const item=add('button',label,add('div','',card,'suggested-targets'),'rail-action');
  item.type='button';item.addEventListener('click',onClick);return item;
 };
 function ready(){
  if(action&&actionLabel)button(actionLabel,action);
 }
 if(target&&!verified()){
  const status=add('p','Choose where to work. A successful connection check unlocks this action; it does not run it.',card,'muted');
  function offer(){
   suggestTargets(card,'',async id=>{
    if(id!=='local'){offerCloudConnection(id);return;}
    status.textContent='Checking '+targetNames[id]+'…';
    await checkTarget(id,{quiet:true});
    if(verified()&&project.target===id){
     status.textContent=targetNames[id]+' is connected. You can return to '+label+'.';
     ready();
    }else{
     status.textContent=targetNames[id]+' is not verified. Configure the connection or try another target.';
     offer();
    }
    status.scrollIntoView({block:'nearest'});
   });
  }
  offer();
  button('Open Cloud Platforms',()=>document.dispatchEvent(new CustomEvent('drydock:panel',{detail:'cloud'})));
 }else ready();
 card.setAttribute('tabindex','-1');card.focus({preventScroll:true});
 card.scrollIntoView({block:'nearest'});
 return card;
}
function openSSHSetup(target){
 document.dispatchEvent(new CustomEvent('drydock:open-ssh-setup',{detail:target}));
}
async function chooseTarget(id,{echo=true}={}){
 if(id==='local')clearPendingCloud();
 else pendingCloud=id;
 if(echo)showMessage(thread,'user',id==='local'?'Use this computer as the deployment target':'Check '+targetNames[id]);
 if(id!=='local'||project.target!==id||!project.probe?.reachable||project.pending)await checkTarget(id);
 if(!project.probe?.reachable){
  const guide=showMessage(thread,'assistant',id==='local'?
   'I couldn’t verify this computer. You can retry or choose a server instead.':
   'I couldn’t verify that saved connection. Update the SSH details for this server, or choose a different deployment target.');
  if(id!=='local')cloudConnectionActions(guide,id);
  else suggestTargets(guide);
  return;
 }
 await continueAfterTarget();
}
async function continueAfterTarget(){
 if(project.probe?.reachable&&!project.pending){
  clearPendingCloud();
  document.dispatchEvent(new Event('drydock:review-connected-target'));
 }else document.dispatchEvent(new Event('drydock:continue-deployment'));
}
async function reviewGitHubSource(url,repoCard,r){
 if(r.LocalCheckout)return false;
 const status=add('p','',repoCard,'message-text');status.setAttribute('role','status');
 const update=add('strong','Drydock is reading the source files…',status);
 const retry=add('button','Retry model source review',repoCard,'rail-action');retry.type='button';retry.hidden=true;
 function showTargetButton(parent){
  const next=add('button',project.probe?.reachable&&!project.pending?'Plan deployment':'Choose a deployment target',parent,'rail-action');next.type='button';
  next.addEventListener('click',()=>{if(project.repo===r.Repo)document.dispatchEvent(new Event('drydock:continue-deployment'));});
 }
 async function run(){
  try{
   const target=project.probe?.reachable&&!project.pending?project.target:'';
   const report=await localPost('/api/repo-review',{url,target});
   if(!repoCard.isConnected||project.repo!==r.Repo)return false;
   const groups=[['Stack',report.Summary?.stack],['Recommended deployment',report.Summary?.deployment],['What to confirm',report.Summary?.confirm]];
   if(groups.some(([,items])=>!Array.isArray(items)||!items.length))throw Error('Unexpected model review');
   const saved=window.drydockWorkflow?.chatContext()?.memory?.decisions||{};
   const database=saved.database;
   if((database==='sqlite'||database==='postgres')&&/\b(?:database|sqlite|postgres(?:ql)?)\b/i.test(groups[2][1][0]))
    groups[2]=['Recorded choice',['Database: '+(database==='sqlite'?'SQLite':'PostgreSQL')]];
   if(saved['django-host']&&/\b(?:allowed.hosts|domain|host name)\b/i.test(groups[2][1][0]))
    groups[2]=['Recorded choice',['Django allowed host: '+(saved['django-host']==='server-ip'?'verified server IP':saved['django-host'].slice(7))]];
   if(groups[2][0]==='What to confirm'&&target==='local'&&/\b(?:public(?:ly)?|public access|external access|internet[- ]facing)\b/i.test(groups[2][1][0]))
    groups[2]=['Target scope',['Private local rehearsal. No public access or release is authorized.']];
   status.remove();retry.remove();
   const snippet=groups.flatMap(([label,items])=>[label,...items]).join(' · ').slice(0,650);
   reviewedPublicSource={repo:r.Repo,summary:maybeCredential.test(snippet)?'':snippet,revision:report.Revision};
   window.drydockWorkflow?.render();
   document.dispatchEvent(new Event('drydock:plan-memory-changed'));
   const reportCard=showMessage(thread,'assistant','');labelModelReply(reportCard);
   reportCard.querySelector('.message-text').remove();
   add('h2','Source review by Drydock',reportCard,'repo-prompt-heading');
   for(const [label,items] of groups){
    const section=add('section','',reportCard,'repo-review-section');
    add('h3',label,section);
    const points=add('ul','',section,'repo-signals');
    for(const item of items.slice(0,label==='Stack'?2:1)){
     const point=add('li',label==='What to confirm'?'':item,points);
     if(label==='What to confirm')add('strong',item,point);
    }
   }
   const evidence=add('details','',reportCard,'chat-option-disclosure');
   add('summary','Files read · '+report.Revision.slice(0,12),evidence);
   const files=add('ul','',evidence,'repo-signals');
   for(const f of report.Files)add('li',f,files);
   add('p','Selected excerpts only. No repository code ran.',evidence,'muted');
   showTargetButton(reportCard);
   reportCard.scrollIntoView({block:'nearest'});
   return true;
  }catch(_){
   if(project.repo!==r.Repo||!repoCard.isConnected)return false;
   update.textContent='Model source review unavailable. The listing above is metadata only.';
   retry.hidden=false;return false;
  }
 }
 retry.addEventListener('click',async()=>{
  if(lane.deployment.busy||project.repo!==r.Repo)return;
  lane.deployment.busy=true;retry.hidden=true;update.textContent='Drydock is reading the source files…';
  try{await run();}finally{lane.deployment.busy=false;}
 });
 return run();
}
async function scanRepo(url,{cloud=''}={}){
 if(hasUnsavedDrafts()){showMessage(thread,'assistant','Save your open deployment drafts before switching project source.');return;}
 const original=project.repo;
 const button=targetForm.querySelector('[type=submit]');
 button.disabled=true;lane.deployment.busy=true;
 const card=showMessage(thread,'assistant','Checking the repository file listing…');
 try{
  const r=await localPost('/api/repo-preview',{url});
  if(project.repo!==original||hasUnsavedDrafts()){
   card.querySelector('.message-text').textContent='The workspace changed while I was checking GitHub. Your current source is unchanged.';
   return;
  }
  reviewedPublicSource=null;
  document.dispatchEvent(new CustomEvent('drydock:repo',{detail:r}));
  card.querySelector('.message-text').textContent='Repository preview · '+r.Repo;
  if(r.Description)add('p',r.Description,card);
  if(r.Language||r.Branch)add('small',[r.Language?'GitHub language summary: '+r.Language:'',r.Branch?(r.LocalCheckout?'Local branch: ':'Default branch: ')+r.Branch:''].filter(Boolean).join(' · '),card,'muted');
  if(r.LocalCheckout)add('small','Commit '+r.Revision.slice(0,12)+(r.AppDir?' · '+r.AppDir:''),card,'muted');
  const help=add('button','Troubleshoot repository preview',card,'rail-action');help.type='button';help.dataset.helpFeature='repository';
  const signals=add('ul','',card,'repo-signals');
  for(const match of r.Signals)add('li',match,signals);
  if(!r.Signals.length)add('li','No stack markers found in the scanned paths.',signals);
  add('small',r.LocalCheckout?'Committed filenames from this computer only. No code or credentials were sent to the model.':r.Partial?'Repository listing may be incomplete. No code ran.':'Public metadata and build filenames only. No repository code ran.',card,'muted');
  const reviewed=await reviewGitHubSource(url,card,r);
  if(project.repo!==r.Repo)return;
  if(cloud&&(!project.probe?.reachable||project.target!==cloud))
   offerCloudConnection(cloud,{echo:false,intro:'The repository preview is ready.'});
  // A listing or review does not authorize moving into planning.
  else if(!reviewed&&project.repo===r.Repo){
   const next=add('button','Continue when ready',card,'rail-action');next.type='button';
   next.addEventListener('click',()=>{if(project.repo===r.Repo)document.dispatchEvent(new Event('drydock:continue-deployment'));});
  }
 }catch(error){
  const canRetry=error.status===502||error.status===503||error instanceof TypeError;
  card.querySelector('.message-text').textContent=error instanceof TypeError?'Drydock could not reach the preview service. Retry the preview.':error.message;
  if(canRetry&&project.repo===original&&card.isConnected){
   const retry=add('button','Retry repository preview',card,'rail-action');retry.type='button';
   retry.addEventListener('click',()=>{
    if(lane.deployment.busy||checkingTarget||project.repo!==original)return;
    card.remove();void scanRepo(url,{cloud});
   });
  }
 }
 finally{lane.deployment.busy=false;button.disabled=false;card.scrollIntoView({block:'nearest'});}
}
targetForm.addEventListener('submit',async e=>{
 e.preventDefault();
 const msg=promptInput.value.trim();
 if(!msg||checkingTarget||lane.deployment.busy)return;
 promptInput.value='';
 if(maybeCredential.test(msg)){showMessage(thread,'assistant','Please don’t paste keys, tokens or passwords into chat.');return;}
 const setup=msg.match(/^\/setup(?:\s+([\s\S]+))?$/i);
 if(setup){
  document.dispatchEvent(new CustomEvent('drydock:setup',{detail:{message:setup[1]||''}}));
  return;
 }
 const side=msg.match(/^\/btw(?:\s+([\s\S]+))?$/i);
 if(side){
  showSide(true,{chat:true});
  if(side[1]&&!lane.side.busy)await talk('side',side[1],sideThread);
  else if(side[1])sideInput.value=side[1];
  return;
 }
 if(/^(?:linux server[:,]? )?(?:please )?(?:check|verify|recheck) (?:the |my |this )?saved (?:linux |ssh |server )?(?:connection )?profile(?: please)?[.!?]?$/i.test(msg)){
  showMessage(thread,'user',msg);
  const target=/^linux server\b/i.test(msg)?'server':['aws','azure','server'].includes(project.target)?project.target:'server';
  document.dispatchEvent(new CustomEvent('drydock:open-ssh-setup',{detail:target}));
  return;
 }
 if(/^(?:please )?(?:show(?: me)?|view|open|list) (?:my |the |an )?(?:existing |saved )(?:ssh |connection |server )?profiles?[.!?]?$/i.test(msg)){
  showWorkspaceFromChat('cloud',msg,{receipt:false});
  const setup=document.getElementById('ssh-setup');setup.open=true;setup.querySelector('summary')?.focus();
  return;
 }
 if(document.getElementById('workflow-mode').value==='auto'&&
    /^(?:please )?(?:start(?: working)?|begin|run) (?:the |this )?(?:auto(?: mode| task run| workflow)?|plan|first task|planned work)[.!]?$/i.test(msg)){
  void window.drydockWorkflow?.runAutoWorkflow(msg);return;
 }
 const requestedChecks=terminalChatIntent(msg);
 if(requestedChecks){await validateFromChat(msg,requestedChecks);return;}
 if(draftChatRequest(msg)&&window.drydockWorkflow?.prepareNextDraft(msg))return;
 if(/^(?:please )?(?:(?:can|could) you )?(?:check|verify|recheck) (?:the |my |this )?(?:saved |ssh |server )?connection(?: please)?[.!?]?$/i.test(msg)&&project.target&&draftProfiles?.[project.target]&&!sshChatDraft){
  const id=project.target;
  showMessage(thread,'user',msg);
  const card=showMessage(thread,'assistant','Check the saved connection for this target. This only runs the read-only check.');
  const check=add('button','Check saved connection',card,'rail-action');check.type='button';
  check.addEventListener('click',()=>{if(project.target===id&&!sshChatDraft&&!checkingTarget&&!lane.deployment.busy)void chooseTarget(id,{echo:false});});
  return;
 }
 if(window.drydockWorkflow?.acceptPlanningAnswer(msg))return;
 if(window.drydockTaskMap?.handleChat(msg))return;
 const view=chatWorkspaceIntent(msg);
 if(view){await talk('deployment',msg,thread,{view});return;}
 const currentDraft=sshChatDraft?.scope===sshDraftScope()?sshChatDraft:null;
 const targetIntake=window.drydockWorkflow?.chatContext()?.phase==='target'&&!project.probe?.reachable;
 const waitingForLogin=!currentDraft?.user&&(!!currentDraft||targetIntake);
 const sshDetails=sshSetupTurn(msg,project.probe?.reachable&&!project.pending,!!currentDraft)?sshChatDetails(msg,!!(pendingCloud||currentDraft),waitingForLogin):null;
 const confirmation=sshChatDraft?.scope===sshDraftScope()?sshChatProvider(msg):'';
 const confirming=confirmation&&sshChatDraft.target==='server'&&!sshDetails?'server':confirmation;
 if(confirming&&sshConversation(msg,sshDetails||{},{provider:confirming}))return;
 if((sshDetails||sshChatDraft)&&sshConversation(msg,sshDetails))return;
 const taskNote=msg.match(/^save to (?:the )?(?:plan|task)\s*:\s*(.+)$/is);
 if(taskNote){
  const flow=window.drydockWorkflow;
  if(!flow?.saveTaskAnswer(flow.captureTaskAnswer(),taskNote[1],{echo:true}))
   showMessage(thread,'assistant','There’s no active task to save this to, or the note needs to be shorter. Nothing was saved.');
  return;
 }
 if(window.drydockWorkflow?.handlePlanBatch(msg)||window.drydockWorkflow?.composeDeployment(msg))return;
 if(/^(?:(?:use|with|deploy with|install|review) )?docker(?: change)?$/i.test(msg)){chooseMethod('docker');return;}
 if(/^(?:native|natively|run natively|without docker)$/i.test(msg)){chooseMethod('native');return;}
 if(window.drydockWorkflow?.acceptTypedChoice(msg))return;
 if(/\b(?:aws|ec2)\b.*\b(?:security|secure|firewall|iam)\b|\b(?:security|secure|firewall|iam)\b.*\b(?:aws|ec2)\b/i.test(msg)){
  showMessage(thread,'user',msg);document.dispatchEvent(new CustomEvent('drydock:aws-security'));return;
 }
 if(/^(?:(?:okay|ok|yes)[, ]+)?(?:please )?(?:continue(?: deployment(?: plan)?)?|next(?: step)?|go on|plan deployment|start deployment plan)[.!?]?$/i.test(msg)){
  showMessage(thread,'user',msg);
  document.dispatchEvent(new CustomEvent('drydock:continue-deployment'));return;
 }
 const optional=msg.match(/^(?:review|install|check)\s+(caddy|jenkins|java|pulumi|gitlab runner|github cli)\s*$/i);
 if(optional){
  if(window.drydockWorkflow?.block('tools'))return;
  const name=optional[1].toLowerCase(), id=({'gitlab runner':'gitlab-runner','github cli':'gh'})[name]||name;
  document.dispatchEvent(new CustomEvent('drydock:integration',{detail:id}));
  document.dispatchEvent(new CustomEvent('drydock:optional-tool',{detail:{label:optional[1],message:'Tool Library is open for an optional check or install review. No install was requested.'}}));
  return;
 }
 const repos=[...msg.matchAll(/https:\/\/github\.com\/[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+\/?(?=$|[\s),;])/gi)];
 if(repos.length>1){showMessage(thread,'assistant','Which repository should we preview first? Send one GitHub URL.');return;}
 if(repos.length===1){
  const repo=repos[0][0];
  showMessage(thread,'user',msg);
  const intent=deploymentTargetIntent(msg.replace(repo,'').trim(),pendingCloud);
  const cloud=Object.hasOwn(serverNames,intent?.target)&&intent?.action!=='cloud'?intent.target:pendingCloud;
  await scanRepo(repo,{cloud});
  return;
 }
 const intent=deploymentTargetIntent(msg,pendingCloud);
 if(intent){showMessage(thread,'user',msg);await handleTypedTarget(intent,msg);return;}
 await talk('deployment',msg,thread);
});
sideForm.addEventListener('submit',async e=>{
 e.preventDefault();
 const msg=sideInput.value.trim();
 if(!msg||lane.side.busy)return;
 sideInput.value='';
 if(maybeCredential.test(msg)){showMessage(sideThread,'assistant','Please remove keys, tokens or passwords first.');return;}
 await talk('side',msg,sideThread);
 if(!sidePanel.hidden)sideInput.focus();
});
