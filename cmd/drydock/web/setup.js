'use strict';
{
 const panel=document.getElementById('setup-panel');
 const dock=panel.parentElement;
 const sshDocument=document.getElementById('ssh-guide-document');
 const documentChat=document.getElementById('ssh-document-chat');
 sshDocument.addEventListener('close',()=>{if(panel.parentElement===documentChat){dock.append(panel);if(!panel.hidden)(chatting?input:guide).focus();}});
 const toggle=document.getElementById('setup-toggle');
 const close=document.getElementById('setup-close');
 const maximize=document.getElementById('setup-maximize');
 const minimize=document.getElementById('setup-minimize');
 const resume=document.getElementById('setup-resume');
 const resumeProvider=document.getElementById('setup-resume-provider');
 const chooseServer=document.getElementById('setup-choose-server');
 const provider=document.getElementById('setup-provider');
 const thread=document.getElementById('setup-chat-thread');
 const form=document.getElementById('setup-form');
 const guide=document.getElementById('setup-guide');
 const chatMode=document.getElementById('setup-chat-mode');
 const input=document.getElementById('setup-input');
 const starter=document.getElementById('setup-starter');
 const heading=document.getElementById('setup-heading');
 const kicker=document.getElementById('setup-kicker');
 const controls=document.getElementById('setup-controls');
 const locationGuide=document.getElementById('setup-location');
 const featureIntro=document.getElementById('feature-chat-intro');
 const featureTitle=document.getElementById('feature-chat-title');
 const featureStarter=document.getElementById('feature-chat-starter');
 const sidebarHelp=document.getElementById('feature-help-active');
 const panelTopics={files:'files',project:'project',tools:'integrations',cloud:'cloud',status:'status',settings:'settings'};
 const topics={ssh:'SSH connection',files:'Files',project:'Projects',integrations:'Integrations',cloud:'Cloud accounts',status:'Server status',terminal:'Terminal commands',settings:'Workspace settings',workflow:'DevOps workflow map',deployment:'Deployment plan',repository:'Repository preview'};
 const guides={
  ssh:['Enter the server address, SSH username and port in Cloud Platforms → Server connection.', 'On the computer running Drydock, use an authorized local key or load it into your SSH agent. ssh-add -l lists keys; it does not add one.', 'Confirm the host fingerprint with your admin or provider before trusting it. Then use Test connection. Never paste your private key into chat.'],

  terminal:['Select a deployment target and verify it in main chat.', 'Open Terminal → Run command and choose a read-only check.', 'For installs or other changes, review the code and approve the exact plan instead.'],
  project:['Start in main chat by choosing a target and previewing your repository.', 'Use Project to see the next milestone, open a saved workspace, or review run evidence.'],
  integrations:['Browse the tool library or select a category.', 'Finish the deployment choices to check tools on your verified target.', 'For a missing tool, review the exact install plan and rehearsal before approval. Some tools are guide-only.'],
  cloud:['Choose a provider in Cloud Platforms.', 'For an existing VM, use SSH connection setup. For account-level discovery, use the provider’s sign-in guide.', 'Cloud sign-in and SSH are separate checks. Keep credentials out of chat.'],
  status:['Choose your target and run the read-only check.', 'Expand a status row to see its evidence and whether installation or deployment has actually run.'],
  settings:['Open Settings to change appearance or find workspace options.', 'Use Cloud Platforms for server connections and Integrations for tool setup.'],
  workflow:['Work through target, repository, infrastructure, build, delivery, and monitoring in main chat.', 'Open the workflow map to see which tools and evidence belong to each stage.'],
  deployment:['Start with a verified target and a repository preview.', 'Review the generated files and evidence in main chat. Drydock does not mark a release verified without a real service check.'],
  repository:['Paste a GitHub URL in main chat.', 'For a private repo, register its local checkout first. The preview reads project signals without running code.']
 };
 const lanes=Object.fromEntries(['aws','azure','gcp'].map(id=>[id,{history:[],view:document.createDocumentFragment(),busy:false}]));
 let current='aws', returnFocus=null, state='closed', chatting=false, guideVersion=0;
 const featureMode=()=>current.startsWith('feature:');
 function refresh(){
  const busy=lanes[current].busy;
  starter.disabled=busy;featureStarter.disabled=busy;form.querySelector('[type=submit]').disabled=busy;
 }
 function empty(){
  if(thread.childNodes.length)return;
  add('p',featureMode()?'Describe what you expected and what happened. I’ll suggest the next check for this feature.':'Ask a setup question or start with the official sign-in steps. This conversation is separate from deployment chat.',thread,'muted');
 }
 function pick(id){
  if(!Object.hasOwn(lanes,id)||current===id)return;
  lanes[current].view.append(...thread.childNodes);
  current=id;
  const isFeature=featureMode();
  if(!isFeature)provider.value=id;
  heading.textContent=isFeature?lanes[id].label:'Cloud setup';
  nameWindowActions();
  controls.hidden=isFeature;locationGuide.hidden=isFeature;featureIntro.hidden=!isFeature&&!chatting;
  featureTitle.textContent=isFeature?'Troubleshooting '+lanes[id].label:'';
  input.placeholder=isFeature?'What isn’t working?':'Ask about sign-in or permissions…';
  thread.append(lanes[current].view);
  empty();refresh();
  thread.scrollTop=thread.scrollHeight;
 }
 function show(next,{focus=true}={}){
  const open=next==='open', compact=next==='minimized';
  if(open&&state==='closed')returnFocus=document.activeElement;
  state=next;
  panel.hidden=!open;resume.hidden=!compact;
  toggle.setAttribute('aria-expanded',String(open));
  toggle.dataset.minimized=String(compact);
  if(open){
   sideChatMenu.open=false;
   if(!sidePanel.hidden)showSide(false);
   empty();refresh();(chatting?input:guide).focus();
  }else if(compact){
   resumeProvider.textContent=featureMode()?lanes[current].label:provider.selectedOptions[0]?.textContent||'';
   if(focus)resume.focus();
  }else{
   if(focus&&returnFocus instanceof HTMLElement&&!returnFocus.closest('[hidden], #side-chat-menu'))returnFocus.focus();
   else if(focus)sideChatMenu.querySelector('summary').focus();
   returnFocus=null;
  }
 }
 function setMaximized(value){
  panel.classList.toggle('setup-maximized',value);
  maximize.setAttribute('aria-pressed',String(value));
  maximize.textContent=value?'⤡':'⤢';
  nameWindowActions();
 }
 function nameWindowActions(){
  const subject=featureMode()?lanes[current].label+(chatting?' side chat':' help'):'cloud setup';
  const resize=(panel.classList.contains('setup-maximized')?'Restore ':'Maximize ')+subject;
  for(const [button,label] of [[close,'Close '+subject],[minimize,'Minimize '+subject],[maximize,resize]]){
   button.title=label;button.setAttribute('aria-label',label);
  }
 }
 function renderStep(parent,step,index){
  const block=add('li','',parent,'setup-command');
  const row=add('div','',block,'setup-command-top');
  add('span',String(index+1),row,'setup-command-number').setAttribute('aria-hidden','true');
  add('strong',step.Title.replace(/^\d+\.\s*/,''),row);
  const copy=add('button','Copy command',row,'rail-action');
  copy.type='button';
  copy.addEventListener('click',async()=>{
   try{await navigator.clipboard.writeText(step.Command);copy.textContent='Copied';}
   catch(_){copy.textContent='Select and copy';}
  });
  add('code',step.Command,add('pre','',block));
 }
 function renderOfficial(card,result){
   const details=document.createElement('details');details.className='setup-references';
   details.open=!!result.GuideOnly;
   card.append(details);
   const steps=(Array.isArray(result.Steps)?result.Steps:[]).filter(step=>typeof step?.Title==='string'&&typeof step.Command==='string');
   const heading=add('summary','',details);
   add('span','Official steps and commands',heading);
   add('small',steps.length+(steps.length===1?' step':' steps'),heading);
   const body=add('div','',details,'setup-guide-body');
   add('p','Run the commands below in this computer’s Terminal. Replace any ALL_CAPS placeholders with your own values.',body,'setup-step-label');
   const list=add('ol','',body,'setup-command-list');
   steps.forEach((step,index)=>renderStep(list,step,index));
   add('strong','Official documentation',body,'setup-source-title');
   const links=add('ul','',body,'setup-links');
   for(const source of Array.isArray(result.Sources)?result.Sources:[]){
    try{
     const url=new URL(source.URL);
     if(url.protocol!=='https:'||!['docs.aws.amazon.com','learn.microsoft.com','docs.cloud.google.com','kubernetes.io'].includes(url.hostname)||url.username||url.password)continue;
     const link=add('a',source.Label,add('li','',links));
     link.href=url.href;link.target='_blank';link.rel='noopener noreferrer';
    }catch(_){}
   }
 }
 function renderFilesGuide(){
  const intro=add('section','',guide,'file-guide-intro');
  add('span','PROJECT SOURCE AND DEPLOYMENT DRAFTS',intro,'chat-kicker');
  add('p','Import a project ZIP without a server connection. Files opens the archive as a local, read-only folder tree for this session. Deployment drafts are separate and never edit the remote filesystem.',intro);
  const status=canWriteServerDrafts()?'Ready to create a local draft':!project.probe?.reachable?'Deployment drafts: verify a target to get started':!project.repoFresh?'Deployment drafts: preview your project source first':'Deployment drafts: finish the choices in Chat';
  add('strong',status,intro,'file-guide-status');
  const section=(title)=>{const part=add('section','',guide,'file-guide-section');add('h4',title,part);return part;};
  const examples=section('What belongs here');
  const files=add('dl','',examples,'file-guide-examples');
  for(const [path,description] of [
   ['deploy/compose.yaml','Define the containers and settings you intend to deploy.'],
   ['deploy/ansible/setup.yaml','Draft a repeatable server setup.'],
   ['deploy/checks/health.sh','Write a check you can review before running it.']
  ]){
   add('code',path,add('dt','',files));
   add('dd',description,files);
  }
  const how=section('How to use it');
  const steps=add('ol','',how);
  for(const text of [
   'Start in Chat with your app, a GitHub link, or where it should run. Verify the target, preview the repo, and finish the planning choices before creating files.',
   'Open Files → New file. Use a path under deploy/. Open the draft in the editor and save when you’re done.',
   'Review the draft before any separate test or approved execution. Saving does not run the file.'
  ])add('li',text,steps);
  const scope=section('Where your drafts go');
  add('p','Saved drafts stay in this browser, scoped to the repository and target. Switching targets hides their files from each other. Deleting a draft in Files removes only that local draft, not anything on a server or GitHub.',scope);
  const next=add('button',canWriteServerDrafts()?'Return to Deployment files':'Show my next step in main chat',guide,'rail-action');next.type='button';
  next.addEventListener('click',()=>{
   show('closed',{focus:false});
   if(canWriteServerDrafts()) document.dispatchEvent(new CustomEvent('drydock:files-view',{detail:'deploy'}));
   else document.dispatchEvent(new Event('drydock:continue-deployment'));
  });
 }
 async function renderGuide(){
  const version=++guideVersion,id=current;
  guide.replaceChildren();
  add('h3',featureMode()?lanes[id].label+' guide':'Sign in to '+(provider.selectedOptions[0]?.textContent||'your cloud provider'),guide);
  if(featureMode()){
   const key=id.slice(8);
   if(key==='files'){renderFilesGuide();return;}
   const items=guides[key]||['Open the tool in Integrations and follow its official documentation link.','Check whether it’s installed on the selected target before preparing changes. Use the review and approval steps for any install.'];
   const list=add('ol','',guide);
   for(const item of items)add('li',item,list);
   if(key==='ssh'){
    showSSHKeyLoadingGuide(guide);
    appendCodeBlock(guide,'ssh-add -l','Confirm SSH agent has a key');
   }
   return;
  }
  const loading=add('p','Loading official setup steps…',guide,'muted');
  try{
   const result=await localPost('/api/cloud/setup-chat',{provider:id,messages:[{role:'user',content:'Show me the sign-in steps.'}]});
   if(version!==guideVersion||chatting||current!==id)return;
   loading.textContent=result.Reply||'Follow the provider’s sign-in steps.';
   renderOfficial(guide,result);
  }catch(_){if(version===guideVersion)loading.textContent='The setup guide couldn’t load. Use Refresh guide to try again.';}
 }
 function setMode(chat,{focus=true}={}){
  chatting=chat;
  nameWindowActions();
  guide.hidden=chat;thread.hidden=!chat;form.hidden=!chat;
  featureIntro.hidden=!featureMode()||!chat;
  starter.hidden=chat;
  kicker.textContent=chat?'TROUBLESHOOTING · SIDE CHAT':'DOCUMENTATION · HELP';
  chatMode.textContent=chat?'Back to the guide':'Ask in side chat';
  document.getElementById('setup-safety').textContent=chat?'Keep passwords, keys and codes out of chat.':'Run commands in Terminal. Never share credentials.';
  if(!chat)renderGuide();
  if(focus&&!panel.hidden)(chat?input:guide).focus();
 }
 function where(id){return id===current?thread:lanes[id].view;}
 function providerHint(message){
  const regex={aws:/\b(?:aws|ec2|sso profile)\b/i,azure:/\b(?:azure|aks|entra)\b/i,gcp:/\b(?:gcp|gke|google cloud|gcloud)\b/i};
  const hits=Object.keys(regex).filter(id=>regex[id].test(message));
  return hits.length===1?hits[0]:null;
 }
 async function send(message){
  const text=message.trim();
  if(!text)return;
  const id=current, lane=lanes[id];
  if(lane.busy)return;
  if(maybeCredential.test(text)||/\b(?:ASIA[A-Z0-9]{16}|AWS_(?:SECRET_ACCESS_KEY|SESSION_TOKEN)|AZURE_CLIENT_SECRET)\b/i.test(text)){
   showMessage(thread,'assistant','Remove keys, secrets, or tokens before sending.');
   return;
  }
  lane.busy=true;refresh();
  showMessage(where(id),'user',text);
  const isFeature=id.startsWith('feature:');
  const pending=showMessage(where(id),'assistant',isFeature?'Checking the feature guide…':'Checking the setup guide…');
  try{
   const messages=[...lane.history,{role:'user',content:text}].slice(-7);
   const result=isFeature?await localPost('/api/troubleshoot',{feature:id.slice(8),messages}):await localPost('/api/cloud/setup-chat',{provider:id,messages});
   pending.remove();
   const reply=result.Reply||'The setup guide is unavailable.';
   const card=showMessage(where(id),'assistant',reply);
   if(isFeature){
    const steps=Array.isArray(result.Steps)?result.Steps:[];
    if(steps.length){
     const list=add('ol','',card,'setup-command-list');
     steps.forEach((step,index)=>renderStep(list,step,index));
    }
    lane.history=[...messages,{role:'assistant',content:reply.slice(0,1200)}].slice(-6);
    return;
   }
   renderOfficial(card,result);
   lane.history=[...messages,{role:'assistant',content:reply.slice(0,1200)}].slice(-6);
   if(current===id&&!panel.hidden)thread.scrollTop+=card.getBoundingClientRect().top-thread.getBoundingClientRect().top-6;
  }catch(error){
   pending.remove();
   showMessage(where(id),'assistant',error.message.includes('credentials')?'Remove credentials before asking.':'The guide couldn’t load. Try again.');
  }finally{lane.busy=false;if(current===id)refresh();}
 }
 toggle.addEventListener('click',()=>{if(featureMode())pick(provider.value||'aws');setMode(false,{focus:false});show('open');});
 close.addEventListener('click',()=>{setMaximized(false);show('closed');});
 maximize.addEventListener('click',()=>setMaximized(!panel.classList.contains('setup-maximized')));
 minimize.addEventListener('click',()=>show('minimized'));
 resume.addEventListener('click',()=>show('open'));
 chooseServer.addEventListener('click',()=>{
  show('minimized',{focus:false});
  document.dispatchEvent(new CustomEvent('drydock:panel',{detail:'cloud'}));
  const choice=document.querySelector('[data-cloud-provider="'+current+'"]');
  choice?.click();
  document.getElementById('cloud-server-route').hidden=false;
  document.getElementById('cloud-server-route').focus();
 });
 panel.addEventListener('keydown',event=>{if(event.key==='Escape'){event.preventDefault();show('minimized');}});
 provider.addEventListener('change',()=>{pick(provider.value);setMode(false);});
 starter.addEventListener('click',renderGuide);
 chatMode.addEventListener('click',()=>setMode(!chatting));
 featureStarter.addEventListener('click',()=>send(current==='feature:ssh'?'How do I load my SSH key?':'What should I check first?'));
 function troubleshoot(id,label){
  if(!Object.hasOwn(topics,id)&&!/^tool:[a-zA-Z0-9][a-zA-Z0-9+-]{0,63}$/.test(id))return;
  const key='feature:'+id;
  if(!Object.hasOwn(lanes,key))lanes[key]={history:[],view:document.createDocumentFragment(),busy:false,label:topics[id]||label||'Integration'};
  const about=document.getElementById('about-workflow');
  if(about?.open)about.close();
  if(sshDocument.open&&id==='ssh')documentChat.append(panel);
  else if(sshDocument.open)sshDocument.close();
  pick(key);setMode(false,{focus:false});show('open');
 }
 sidebarHelp.addEventListener('click',()=>{
  const active=document.querySelector('[data-panel-toggle][aria-expanded=true]');
  const scope=panelTopics[active?.dataset.panelToggle];
  if(scope)troubleshoot(scope);
 });
 document.addEventListener('click',event=>{
  const button=event.target.closest('[data-help-feature]');
  if(button)troubleshoot(button.dataset.helpFeature,button.dataset.helpLabel);
 });

 form.addEventListener('submit',event=>{
  event.preventDefault();if(lanes[current].busy||!input.value.trim())return;
  const text=input.value;input.value='';send(text);
 });
 document.addEventListener('drydock:setup',event=>{
  const {provider:id,message}=event.detail||{};
  if(id&&Object.hasOwn(lanes,id))pick(id);
  else if(message&&providerHint(message))pick(providerHint(message));
  else if(featureMode())pick(provider.value||'aws');
  setMode(!!message,{focus:false});show('open');
  if(message)send(message);
 });
 document.addEventListener('drydock:close-setup',()=>{if(state!=='closed')show('closed',{focus:false});});
}
