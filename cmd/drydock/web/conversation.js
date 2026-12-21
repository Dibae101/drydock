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
const lane={deployment:{history:[],busy:false},side:{history:[],busy:false}};
let pendingRepo='', hasRepo=false;
const maybeCredential=/-----BEGIN [A-Z ]*PRIVATE KEY-----|\b(?:gh[pousr]_[a-z0-9]+|github_pat_[a-z0-9_]+|AKIA[A-Z0-9]{16}|sk-[a-z0-9_-]{12,}|muse-token-[a-z0-9_-]+)\b|(?:api[_ -]?key|token|password)\s*[:=]\s*\S+/i;

const sideGuide=document.getElementById('btw-guide');
const sideMode=document.getElementById('btw-chat-mode');
let sideChatActive=false;
function setSideMode(chat){
 sideChatActive=chat;
 sideGuide.hidden=chat;sideThread.hidden=!chat;sideForm.hidden=!chat;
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
document.getElementById('btw-next').addEventListener('click',()=>{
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
function showMessage(where,role,content){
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
 item.scrollIntoView({block:'nearest'});
 return item;
}
async function localPost(endpoint,body){
 const r=await fetch(endpoint,{method:'POST',headers:{'Content-Type':'application/json','X-Drydock-Conversation':'1'},body:JSON.stringify(body)});
 if(!r.ok)throw Error((await r.text()).trim());
 return r.json();
}
async function talk(mode,message,where){
 const desc=lane[mode];
 if(desc.busy)return;
 const workflowScope=mode==='deployment'?window.drydockWorkflow?.memoryScope():null;
 if(mode==='deployment'&&desc.scope!==workflowScope){
  desc.scope=workflowScope;desc.history=[];
 }
 desc.busy=true;
 const button=(mode==='side'?sideForm:targetForm).querySelector('[type=submit]');
 button.disabled=true;
 showMessage(where,'user',message);
 const wait=showMessage(where,'assistant','Drydock is thinking…');
 try{
  const messages=[...desc.history,{role:'user',content:message}].slice(-7);
  const workflow=mode==='deployment'?window.drydockWorkflow?.chatContext():null;
  const result=await localPost('/api/conversation',{
   mode,target:mode==='deployment'?checkedTarget:'',...(workflow?{phase:workflow.phase,...(workflow.memory?{memory:workflow.memory}:{})}:{}),messages
  });
  wait.remove();
  if(mode==='deployment'&&window.drydockWorkflow?.memoryScope()!==workflowScope)return;
  const card=showMessage(where,'assistant',result.reply);
  desc.history=[...messages,{role:'assistant',content:result.reply.slice(0,600)}].slice(-6);
  if(mode==='deployment'){
   if(/\/btw\b/i.test(result.reply)){
    const b=add('button','Open /btw',card,'rail-action');b.type='button';b.addEventListener('click',()=>showSide(true,{chat:true}));
   }else if(!checkedTarget){
    const likely=targetHint(message);
    if(likely||/\b(?:run|deploy|host|target|server|cloud|where)\b/i.test(message+' '+result.reply))suggestTargets(card,likely);
   }
   const current=window.drydockWorkflow?.chatContext();
   if(current?.label){
    const resume=add('button','Back to '+current.label,card,'rail-action');
    resume.type='button';
    resume.addEventListener('click',()=>document.dispatchEvent(new Event('drydock:continue-deployment')));
   }
  }
 }catch(error){
  wait.remove();
  const card=showMessage(where,'assistant',error.message.includes('credentials')?'Please remove credentials from the message before sending.':error.message.includes('timeout')?'The model didn’t finish in time. Try again when it’s ready.':'Drydock didn’t reply. Try again in a moment.');
  if(mode==='deployment'&&!checkedTarget)suggestTargets(card,targetHint(message));
 }finally{desc.busy=false;button.disabled=false;}
}

function targetHint(message){
 const targets=[
  ['local',/\b(?:locally|local|mac|my (?:computer|machine|laptop)|this computer|on premises)\b/i],
  ['aws',/\b(?:aws|ec2|amazon(?: web services)?)\b/i],
  ['azure',/\b(?:azure|microsoft cloud)\b/i]
 ].filter(([,match])=>match.test(message));
 return targets.length===1?targets[0][0]:'';
}
function offerCloudConnection(id){
 showMessage(thread,'user','Connect an '+targetNames[id]+' server');
 const card=showMessage(thread,'assistant','Let’s connect your '+targetNames[id]+' server. Set up SSH for a new server, or explicitly check a saved connection.');
 const actions=add('div','',card,'suggested-targets');
 const setup=add('button','Set up '+targetNames[id]+' SSH',actions,'rail-action');setup.type='button';
 setup.addEventListener('click',()=>openSSHSetup(id));
 if(draftProfiles?.[id]){
  const saved=add('button','Check saved '+targetNames[id]+' connection',actions,'rail-action');saved.type='button';
  saved.addEventListener('click',()=>{if(!checkingTarget&&!lane.deployment.busy)chooseTarget(id);});
 }
 const other=add('button','Choose another target',actions,'rail-action');other.type='button';
 other.addEventListener('click',()=>{
  if(!checkingTarget&&!lane.deployment.busy)
   suggestTargets(showMessage(thread,'assistant','Where would you like the app to run?'));
 });
 card.scrollIntoView({block:'nearest'});
}
function suggestTargets(card,likely='',onSelect=null){
 const actions=add('div','',card,'suggested-targets');
 const all=['local','aws','azure'];
 const ordered=all.includes(likely)?[likely,...all.filter(id=>id!==likely)]:all;
 for(const id of ordered){
  const b=add('button',id==='local'?'Use this computer':targetNames[id],actions,'rail-action');
  b.type='button';
  b.addEventListener('click',async()=>{
   if(checkingTarget||lane.deployment.busy)return;
   actions.remove();
   if(onSelect)await onSelect(id);
   else if(id==='local')await chooseTarget(id);
   else offerCloudConnection(id);
  });
 }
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
async function chooseTarget(id){
 showMessage(thread,'user',id==='local'?'Use this computer as the deployment target':'Check '+targetNames[id]);
 if(id!=='local'||project.target!==id||!project.probe?.reachable||project.pending)await checkTarget(id);
 if(!project.probe?.reachable){
  const guide=showMessage(thread,'assistant',id==='local'?
   'I couldn’t verify this computer. You can retry or choose a server instead.':
   'I couldn’t verify that saved connection. Update the SSH details for this server, or choose a different deployment target.');
  if(id!=='local'){
   const setup=add('button','Set up SSH for '+targetNames[id],guide,'rail-action');setup.type='button';
   setup.addEventListener('click',()=>openSSHSetup(id));
  }
  suggestTargets(guide,'');
  return;
 }
 await continueAfterTarget();
}
async function continueAfterTarget(){
 if(project.probe?.reachable&&!project.pending&&pendingRepo&&!lane.deployment.busy){
  const repo=pendingRepo;pendingRepo='';await scanRepo(repo);
 }else document.dispatchEvent(new Event('drydock:continue-deployment'));
}
async function scanRepo(url){
 if(!project.probe?.reachable||project.pending){pendingRepo=url;document.dispatchEvent(new Event('drydock:continue-deployment'));return;}
 const button=targetForm.querySelector('[type=submit]');
 button.disabled=true;lane.deployment.busy=true;
 const card=showMessage(thread,'assistant','Checking the repository file listing…');
 try{
  const r=await localPost('/api/repo-preview',{url});
  hasRepo=true;
  document.dispatchEvent(new CustomEvent('drydock:repo',{detail:r}));
  card.querySelector('.message-text').textContent='Repository preview · '+r.Repo;
  if(r.Description)add('p',r.Description,card);
  if(r.Language||r.Branch)add('small',[r.Language?'Primary language: '+r.Language:'',r.Branch?(r.LocalCheckout?'Local branch: ':'Default branch: ')+r.Branch:''].filter(Boolean).join(' · '),card,'muted');
  if(r.LocalCheckout)add('small','Commit '+r.Revision.slice(0,12)+(r.AppDir?' · '+r.AppDir:''),card,'muted');
  const help=add('button','Troubleshoot repository preview',card,'rail-action');help.type='button';help.dataset.helpFeature='repository';
  const signals=add('ul','',card,'repo-signals');
  for(const match of r.Signals)add('li',match,signals);
  if(!r.Signals.length)add('li','No stack markers found in the scanned paths.',signals);
  add('small',r.LocalCheckout?'Committed filenames from this computer only. No code or credentials were sent to the model.':r.Partial?'Repository listing may be incomplete. No code ran.':'Public metadata and build filenames only. No repository code ran.',card,'muted');
  document.dispatchEvent(new Event('drydock:continue-deployment'));
 }catch(error){card.querySelector('.message-text').textContent=error.message;}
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
 if(/^(?:(?:use|with|deploy with|install|review) )?docker(?: change)?$/i.test(msg)){chooseMethod('docker');return;}
 if(/^(?:native|natively|run natively|without docker)$/i.test(msg)){chooseMethod('native');return;}
 if(/\b(?:aws|ec2)\b.*\b(?:security|secure|firewall|iam)\b|\b(?:security|secure|firewall|iam)\b.*\b(?:aws|ec2)\b/i.test(msg)){
  showMessage(thread,'user',msg);document.dispatchEvent(new CustomEvent('drydock:aws-security'));return;
 }
 if(/^(?:continue deployment(?: plan)?|plan deployment|start deployment plan)$/i.test(msg)){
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
  if(project.probe?.reachable&&!project.pending)await scanRepo(repo);
  else{
   pendingRepo=repo;
   suggestTargets(showMessage(thread,'assistant','I’ve got the repository URL. Where would you like the app to run?'),targetHint(msg));
  }
  return;
 }
 const explicit=msg.match(/^(?:(check|use) )?(aws|azure|local|this computer)$/i);
 if(explicit){
  const id=explicit[2].toLowerCase();
  if(id==='local'||id==='this computer'||explicit[1]?.toLowerCase()==='check')await chooseTarget(id==='this computer'?'local':id);
  else offerCloudConnection(id);
  return;
 }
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
