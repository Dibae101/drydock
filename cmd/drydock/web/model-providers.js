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
  const names={openai:'OpenAI',anthropic:'Claude (Anthropic)',openrouter:'OpenRouter',compatible:'OpenAI-compatible endpoint','built-in':'Built-in local gateway'};
  let busy=false,sameTest=false;
  async function send(action,payload={}){
   const result=await fetch('/api/model/connection',{method:'POST',cache:'no-store',mode:'same-origin',redirect:'error',headers:{'Content-Type':'application/json','X-Drydock-Conversation':'1'},body:JSON.stringify({action,...payload})});
   if(!result.ok)throw Error(result.status===400?'Check the API base URL, model ID, and credentials.':result.status===409?'The tested connection expired. Test it again.':'The model connection request did not finish.');
   return result.json();
  }
  function state(reply){
   const label=Object.hasOwn(names,reply.activeProvider)?names[reply.activeProvider]:'Not selected';
   active.textContent='Chat model: '+label+(reply.activeModel?' · '+reply.activeModel:'');
   reset.hidden=reply.activeProvider==='built-in';
   use.hidden=!sameTest||!reply.canUse;
  }
  function fields(){
   const custom=provider.value==='compatible';
   base.parentElement.hidden=!custom;
   base.required=custom;
   key.required=!custom;
   sameTest=false;use.hidden=true;
  }
  function lock(value){
   busy=value;
   for(const part of [provider,base,model,key,test,use,reset])part.disabled=value;
  }
  provider.addEventListener('change',()=>{key.value='';fields();});
  form.addEventListener('input',()=>{sameTest=false;use.hidden=true;});
  form.addEventListener('submit',async e=>{
   e.preventDefault();if(busy)return;
   const payload={provider:provider.value,baseURL:provider.value==='compatible'?base.value.trim():'',model:model.value.trim(),token:key.value};
   key.value='';sameTest=false;use.hidden=true;
   lock(true);status.textContent='Sending a sample prompt to the selected provider…';
   try{
    const reply=await send('test',payload);
    sameTest=reply.state==='connected';
    state(reply);
    status.textContent=sameTest?'Test passed. Chat has not switched.':
     reply.state==='unexpected'?'The model replied but didn’t return the expected sample.':
      'The model could not answer. Check the API key, model ID, and URL.';
   }catch(err){status.textContent=err.message;}
   finally{lock(false);}
  });
  use.addEventListener('click',async()=>{
   if(busy||!sameTest)return;
   lock(true);
   try{
    const reply=await send('use');sameTest=false;state(reply);status.textContent='Chat now uses this model for the current Desktop session.';
   }catch(err){sameTest=false;use.hidden=true;status.textContent=err.message;}
   finally{lock(false);}
  });
  reset.addEventListener('click',async()=>{
   if(busy)return;
   lock(true);
   try{const reply=await send('reset');sameTest=false;state(reply);status.textContent='Switched back to the built-in local gateway.';}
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
    if(reply.ready)return true;
    gateStatus.textContent='Choose and test a model before sending your first message.';
   }catch(_){gateStatus.textContent='Drydock could not confirm an active model. Check Model connection and try again.';}
   finally{checking=false;}
   gate.showModal();return false;
  }};
  document.getElementById('model-needed-cancel').addEventListener('click',()=>gate.close());
  document.getElementById('model-needed-settings').addEventListener('click',()=>{
   gate.close();
   document.dispatchEvent(new CustomEvent('drydock:panel',{detail:'settings'}));
   const section=document.getElementById('settings-model-title');
   const rail=document.getElementById('workspace-sidebar');
   rail.scrollTop+=section.getBoundingClientRect().top-(rail.querySelector('.explorer-label')||rail).getBoundingClientRect().bottom-8;
   document.getElementById('check-model-connection').focus({preventScroll:true});
  });
  fields();send('status').then(state).catch(()=>{active.textContent='Current provider unavailable.';});
 }
}
