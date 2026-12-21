'use strict';
{
 const panel=document.getElementById('setup-panel');
 const toggle=document.getElementById('setup-toggle');
 const close=document.getElementById('setup-close');
 const provider=document.getElementById('setup-provider');
 const thread=document.getElementById('setup-chat-thread');
 const form=document.getElementById('setup-form');
 const input=document.getElementById('setup-input');
 const starter=document.getElementById('setup-starter');
 const lanes=Object.fromEntries(['aws','azure','gcp'].map(id=>[id,{history:[],view:document.createDocumentFragment(),busy:false}]));
 let current='aws', returnFocus=null;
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
 function show(open){
  if(open&&panel.hidden)returnFocus=document.activeElement;
  panel.hidden=!open;toggle.setAttribute('aria-expanded',String(open));
  if(open){
   if(!sidePanel.hidden)showSide(false);
   empty();refresh();input.focus();
  }else if(returnFocus instanceof HTMLElement&&!returnFocus.closest('[hidden]')){
   returnFocus.focus();returnFocus=null;
  }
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
   add('summary','Official steps and commands',details);
   const steps=Array.isArray(result.Steps)?result.Steps:[];
   for(const step of steps){
    if(typeof step.Title!=='string'||typeof step.Command!=='string')continue;
    add('p',step.Title,details,'setup-step-label');
    appendCodeBlock(details,step.Command,'Shell',true);
   }
   const links=add('ul','',details,'setup-links');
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
 toggle.addEventListener('click',()=>show(panel.hidden));
 close.addEventListener('click',()=>show(false));
 panel.addEventListener('keydown',event=>{if(event.key==='Escape')show(false);});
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
  show(true);
  if(message)send(message);
 });
 document.addEventListener('drydock:close-setup',()=>{if(!panel.hidden)show(false);});
}
