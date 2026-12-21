'use strict';
{
 const panel=document.getElementById('setup-panel');
 const dock=panel.parentElement;
 const sshDocument=document.getElementById('ssh-guide-document');
 const documentChat=document.getElementById('ssh-document-chat');
 sshDocument.addEventListener('close',()=>{if(panel.parentElement===documentChat){dock.append(panel);if(!panel.hidden)input.focus();}});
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
 const topics={ssh:'SSH connection',files:'Server files',project:'Projects',integrations:'Integrations',cloud:'Cloud accounts',status:'Server status',terminal:'Terminal commands',settings:'Workspace settings',workflow:'DevOps workflow map',deployment:'Deployment plan',repository:'Repository preview'};
 const lanes=Object.fromEntries(['aws','azure','gcp'].map(id=>[id,{history:[],view:document.createDocumentFragment(),busy:false}]));
 let current='aws', returnFocus=null, state='closed';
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
  kicker.textContent=isFeature?'TROUBLESHOOTING · SIDE CHAT':'/SETUP · SIDE CHAT';
  controls.hidden=isFeature;locationGuide.hidden=isFeature;featureIntro.hidden=!isFeature;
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
   empty();refresh();input.focus();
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
  maximize.title=value?'Restore setup size':'Maximize setup';
  maximize.setAttribute('aria-label',value?'Restore cloud setup chat size':'Maximize cloud setup chat');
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
   lane.history=[...messages,{role:'assistant',content:reply.slice(0,1200)}].slice(-6);
   if(current===id&&!panel.hidden)thread.scrollTop+=card.getBoundingClientRect().top-thread.getBoundingClientRect().top-6;
  }catch(error){
   pending.remove();
   showMessage(where(id),'assistant',error.message.includes('credentials')?'Remove credentials before asking.':'The guide couldn’t load. Try again.');
  }finally{lane.busy=false;if(current===id)refresh();}
 }
 toggle.addEventListener('click',()=>{if(featureMode()){pick(provider.value||'aws');show('open');}else show(state==='open'?'minimized':'open');});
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
 provider.addEventListener('change',()=>pick(provider.value));
 starter.addEventListener('click',()=>send('Show me the sign-in steps.'));
 featureStarter.addEventListener('click',()=>send(current==='feature:ssh'?'How do I load my SSH key?':'What should I check first?'));
 function troubleshoot(id,label,question){
  if(!Object.hasOwn(topics,id)&&!/^tool:[a-zA-Z0-9][a-zA-Z0-9+-]{0,63}$/.test(id))return;
  const key='feature:'+id;
  if(!Object.hasOwn(lanes,key))lanes[key]={history:[],view:document.createDocumentFragment(),busy:false,label:topics[id]||label||'Integration'};
  const about=document.getElementById('about-workflow');
  if(about?.open)about.close();
  if(sshDocument.open&&id==='ssh')documentChat.append(panel);
  else if(sshDocument.open)sshDocument.close();
  pick(key);show('open');
  if(question&&!lanes[key].busy)send(question);
 }
 document.addEventListener('drydock:feature-locked',({detail})=>{
  const id=detail.feature==='tools'?'integrations':detail.feature;
  troubleshoot(id);
  thread.querySelector('.workflow-unlock-note')?.remove();
  const card=showMessage(thread,'assistant','Locked for now · '+detail.reason);
  card.classList.add('workflow-unlock-note');
  const resume=add('button',detail.resumeLabel,card,'rail-action');
  resume.type='button';resume.addEventListener('click',()=>{
   show('closed',{focus:false});
   document.dispatchEvent(new Event('drydock:continue-deployment'));
  });
 });
 sidebarHelp.addEventListener('click',()=>{
  const active=document.querySelector('[data-panel-toggle][aria-expanded=true]');
  const scope=panelTopics[active?.dataset.panelToggle];
  if(scope)troubleshoot(scope);
 });
 document.addEventListener('click',event=>{
  const button=event.target.closest('[data-help-feature]');
  if(button)troubleshoot(button.dataset.helpFeature,button.dataset.helpLabel,button.dataset.helpQuestion);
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
  show('open');
  if(message)send(message);
 });
 document.addEventListener('drydock:close-setup',()=>{if(state!=='closed')show('closed',{focus:false});});
}
