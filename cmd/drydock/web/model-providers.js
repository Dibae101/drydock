'use strict';
{
 const card=document.getElementById('model-provider-settings');
 if(location.origin==='http://127.0.0.1:8766'){
  card.hidden=false;
  const form=document.getElementById('model-provider-form');
  const provider=document.getElementById('model-provider');
  const base=document.getElementById('model-provider-base');
  const model=document.getElementById('model-provider-id');
  const key=document.getElementById('model-provider-token');
  const test=document.getElementById('model-provider-test');
  const use=document.getElementById('model-provider-apply');
  const reset=document.getElementById('model-provider-reset');
  const status=document.getElementById('model-provider-status');
  const active=document.getElementById('model-provider-active');
  const footer=document.getElementById('status-model');
  const footerText=document.getElementById('status-model-text');
  footer.hidden=false;
  let footerSequence=0;
  const names={openai:'OpenAI',anthropic:'Claude (Anthropic)',openrouter:'OpenRouter',compatible:'OpenAI-compatible endpoint'};
  let busy=false,sameTest=false;
  async function send(action,payload={}){
   const result=await fetch('/api/model/connection',{method:'POST',cache:'no-store',mode:'same-origin',redirect:'error',headers:{'Content-Type':'application/json','X-Drydock-Conversation':'1'},body:JSON.stringify({action,...payload})});
   if(!result.ok)throw Error(result.status===400?'Check the API base URL, model ID, and credentials.':result.status===409?'The tested connection expired. Test it again.':'The model connection request did not finish.');
   return result.json();
  }
  function paintFooter(reply){
   const connected=reply?.ready===true;
   const provider=Object.hasOwn(names,reply?.activeProvider)?names[reply.activeProvider]:null;
   const name=reply?.activeModel||provider||'';
   const caption=connected?'LLM connected'+(name?' · '+name:''):'Connect LLM';
   footer.dataset.ready=String(connected);
   footerText.textContent=caption;
   footer.title=caption+' · Open Model Connection';
   footer.setAttribute('aria-label',caption+(connected&&provider&&name!==provider?' ('+provider+')':''));
  }
  function showFooter(reply){++footerSequence;paintFooter(reply);}
  function showModelChecking(){
   ++footerSequence;
   footer.dataset.ready='checking';
   footerText.textContent='Checking LLM…';
   footer.setAttribute('aria-label','Checking LLM connection');
  }
  function refreshFooter({checking=false}={}){
   if(checking)showModelChecking();
   const sequence=++footerSequence;
   return send('status').then(reply=>{if(sequence===footerSequence)paintFooter(reply);return reply;})
    .catch(()=>{if(sequence===footerSequence)paintFooter(null);return null;});
  }
  let hasActive=false;
  window.drydockModelConnection={refreshStatus:refreshFooter,checkingActive:showModelChecking,openSetupIfUnselected(){
   if(hasActive)return false;openModelSettings();return true;
  }};
  function displayActive(reply){
   const check=document.getElementById('check-model-connection');
   const label=Object.hasOwn(names,reply.activeProvider)?names[reply.activeProvider]:'';
   hasActive=Boolean(label);
   check.textContent=hasActive?'Check LLM connection':'Choose a provider';
   check.classList.toggle('workbench-primary',!hasActive);
   active.textContent=hasActive?'Chat model: '+label+(reply.activeModel?' · '+reply.activeModel:''):'No LLM connected.';
   reset.hidden=!hasActive;
  }
  function showNextAction(canUse=false){
   use.hidden=!canUse;
   test.classList.toggle('workbench-primary',!canUse);
  }
  function state(reply){
   displayActive(reply);
   showNextAction(sameTest&&reply.canUse);
   showFooter(reply);
  }
  function fields(){
   const custom=provider.value==='compatible';
   base.parentElement.hidden=!custom;
   base.required=custom;
   key.required=!custom;
   sameTest=false;showNextAction();
  }
  function lock(value){
   busy=value;
   for(const part of [provider,base,model,key,test,use,reset])part.disabled=value;
  }
  provider.addEventListener('change',()=>{key.value='';fields();});
  form.addEventListener('input',()=>{sameTest=false;showNextAction();status.textContent='';});
  form.addEventListener('submit',async e=>{
   e.preventDefault();if(busy||!Object.hasOwn(names,provider.value))return;
   const payload={provider:provider.value,baseURL:provider.value==='compatible'?base.value.trim():'',model:model.value.trim(),token:key.value};
   key.value='';sameTest=false;showNextAction();
   lock(true);status.textContent='Sending a sample prompt to the selected provider…';
   try{
    const reply=await (window.drydockModelProgress?.track('Testing LLM…',()=>send('test',payload))??send('test',payload));
    sameTest=reply.state==='connected';
    state(reply);
    status.textContent=sameTest?'Provider test passed. Select Use for Chat to switch.':
     reply.state==='timeout'?'The model did not reply within 60 seconds. Retry once it is ready.':
     reply.state==='unexpected'?'The model replied but didn’t return the expected sample.':
      'The model could not answer. Check the API key, model ID, and URL.';
   }catch(err){status.textContent=err.message;}
   finally{lock(false);}
  });
  use.addEventListener('click',async()=>{
   if(busy||!sameTest)return;
   lock(true);
   try{
    const reply=await send('use');sameTest=false;state(reply);document.getElementById('model-connection-status').textContent='';status.textContent='Chat now uses this model for the current Desktop session.';
   }catch(err){sameTest=false;showNextAction();status.textContent=err.message;}
   finally{lock(false);}
  });
  reset.addEventListener('click',async()=>{
   if(busy)return;
   lock(true);
   try{const reply=await send('reset');sameTest=false;state(reply);status.textContent='Disconnected.';document.getElementById('model-connection-status').textContent='';}
   catch(err){status.textContent=err.message;}
   finally{lock(false);}
  });
  const gate=document.getElementById('model-needed-dialog');
  const gateStatus=document.getElementById('model-needed-status');
  let checking=false;
  window.drydockModelGate={async allow(){
   if(checking||gate.open)return false;
   checking=true;
   try{
    const reply=await send('status');
    showFooter(reply);
    if(reply.ready)return true;
    gateStatus.textContent='Your draft stays in Chat.';
   }catch(_){showFooter(null);gateStatus.textContent='Connection check unavailable. Your draft is still in Chat.';}
   finally{checking=false;}
   gate.showModal();return false;
  }};
  document.getElementById('model-needed-cancel').addEventListener('click',()=>gate.close());
  function openModelSettings(){
   document.dispatchEvent(new CustomEvent('drydock:panel',{detail:'settings'}));
   card.open=true;
   const section=card;
   const rail=document.getElementById('workspace-sidebar');
   rail.scrollTop+=section.getBoundingClientRect().top-(rail.querySelector('.explorer-label')||rail).getBoundingClientRect().bottom-8;
   provider.focus({preventScroll:true});
  }
  footer.addEventListener('click',openModelSettings);
  document.getElementById('model-needed-settings').addEventListener('click',()=>{gate.close();openModelSettings();});
  displayActive({});fields();void refreshFooter({checking:true}).then(reply=>{
   if(reply)displayActive(reply);
   else active.textContent='Current provider unavailable.';
  });
 }
}
