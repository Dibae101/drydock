'use strict';
{
 const panel=document.getElementById('setup-panel');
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
 const lanes=Object.fromEntries(['aws','azure','gcp'].map(id=>[id,{history:[],view:document.createDocumentFragment(),busy:false}]));
 let current='aws', returnFocus=null, state='closed';
 function refresh(){
  const busy=lanes[current].busy;
  starter.disabled=busy;form.querySelector('[type=submit]').disabled=busy;
 }
 function empty(){
  if(thread.childNodes.length)return;
  add('p','Ask a setup question or start with the official sign-in steps. This conversation is separate from deployment chat.',thread,'muted');
 }
 function pick(id){
  if(!Object.hasOwn(lanes,id)||current===id)return;
  lanes[current].view.append(...thread.childNodes);
  current=id;provider.value=id;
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
   if (thread.scrollTop===0) thread.scrollTop=thread.scrollHeight;
  }else if(compact){
   resumeProvider.textContent=provider.selectedOptions[0]?.textContent||'';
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
  const pending=showMessage(where(id),'assistant','Checking the setup guide…');
  try{
   const messages=[...lane.history,{role:'user',content:text}].slice(-7);
   const result=await localPost('/api/cloud/setup-chat',{provider:id,messages});
   pending.remove();
   const reply=result.Reply||'The setup guide is unavailable.';
   const card=showMessage(where(id),'assistant',reply);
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
   if(current===id)thread.scrollTop=thread.scrollHeight;
  }catch(error){
   pending.remove();
   showMessage(where(id),'assistant',error.message.includes('credentials')?'Remove credentials before asking.':'The cloud setup guide couldn’t load. Try again.');
  }finally{lane.busy=false;if(current===id)refresh();}
 }
 toggle.addEventListener('click',()=>show(state==='open'?'minimized':'open'));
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
 form.addEventListener('submit',event=>{
  event.preventDefault();if(lanes[current].busy||!input.value.trim())return;
  const text=input.value;input.value='';send(text);
 });
 document.addEventListener('drydock:setup',event=>{
  const {provider:id,message}=event.detail||{};
  if(id&&Object.hasOwn(lanes,id))pick(id);
  else if(message&&providerHint(message))pick(providerHint(message));
  show('open');
  if(message)send(message);
 });
 document.addEventListener('drydock:close-setup',()=>{if(state!=='closed')show('closed',{focus:false});});
}
