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
  const get=id=>document.getElementById(id);
  if(typeof modelChatUsage!=='undefined')modelChatUsage.updateView();
  const responseWait=get('model-reply-wait');
  if(responseWait){
   responseWait.value=String(chatReplyWait());
   responseWait.addEventListener('change',()=>{
    if(!chatReplyWaitChoices.includes(responseWait.value))return;
    try{localStorage.setItem(chatReplyWaitKey,responseWait.value);}
    catch(_){responseWait.value=String(chatReplyWait());}
   });
  }
  const edit=get('model-provider-edit'), fieldsBox=get('model-provider-fields'), tested=get('model-tested-profile');
  const reset=document.getElementById('model-provider-reset');
  const status=document.getElementById('model-provider-status');
  const active=document.getElementById('model-provider-active');
  const footer=document.getElementById('status-model');
  const footerText=document.getElementById('status-model-text');
  footer.hidden=false;
  let footerSequence=0;
  const names={openai:'OpenAI',anthropic:'Claude (Anthropic)',openrouter:'OpenRouter',compatible:'OpenAI-compatible endpoint'};
  let busy=false,sameTest=false;
  const storage=window.drydockSavedModel;
  const remember=storage?get('model-profile-remember'):null;
  const savedCard=storage?get('saved-model-connection'):null;
  const savedStatus=storage?get('saved-model-status'):null;
  const savedTest=storage?get('test-saved-model'):null,forget=storage?get('forget-saved-model'):null;
  const savedUse=storage?get('use-saved-model'):null,savedEdit=storage?get('edit-saved-model'):null;
  let toRemember=null,protectedAvailable=false,pendingSaved=false;
  async function refreshSavedModel(){
   if(!storage)return;
   try{
    const result=await storage.call('status');
    protectedAvailable=result?.status==='ok'&&result.available===true;
    get('model-profile-remember-row').hidden=!protectedAvailable;
    savedCard.hidden=!result?.saved;
   }catch{protectedAvailable=false;}
  }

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
   footer.title=caption+' · Open Models';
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
   return send('status').then(reply=>{if(sequence===footerSequence){paintFooter(reply);displayActive(reply);if(!busy)displayPending(reply);}return reply;})
    .catch(()=>{if(sequence===footerSequence)paintFooter(null);return null;});
  }
  let hasActive=false;
  window.drydockModelConnection={refreshStatus:refreshFooter,checkingActive:showModelChecking,openSettings:openModelSettings,openSetupIfUnselected(){
   if(hasActive)return false;openModelSettings();return true;
  }};
  function displayActive(reply){
   const label=Object.hasOwn(names,reply.activeProvider)?names[reply.activeProvider]:'';
   hasActive=Boolean(label);
   const check=get('check-model-connection'), badge=get('model-active-badge');
   check.textContent=hasActive?'Check connection':'Choose a provider';
   get('model-active-actions').hidden=!hasActive;
   get('model-provider-title').textContent=hasActive?'Switch provider':'Choose a provider';
   active.textContent=hasActive?(reply.activeModel||label):'No LLM connected';
   get('model-active-provider').textContent=hasActive?label:'Set up a provider to start Chat.';
   badge.hidden=!hasActive;
   badge.dataset.state=reply.ready?'ready':'recheck';
   badge.textContent=reply.ready?'Connected':'Check needed';
   reset.hidden=!hasActive;
  }
  function showNextAction(canUse=false){
   const savedReady=canUse&&pendingSaved;
   use.hidden=!canUse||savedReady;
   edit.hidden=!canUse||savedReady;
   test.hidden=canUse&&!savedReady;
   if(savedUse){savedUse.hidden=savedEdit.hidden=!savedReady;savedTest.hidden=forget.hidden=savedReady;}
   test.classList.toggle('workbench-primary',!canUse);
   fieldsBox.hidden=canUse;
   tested.hidden=!canUse;
  }
  function displayPending(reply){
   const label=Object.hasOwn(names,reply.pendingProvider)?names[reply.pendingProvider]:'';
   sameTest=Boolean(reply.canUse&&label&&reply.pendingModel);
   get('model-tested-name').textContent=sameTest?reply.pendingModel:'';
   get('model-tested-provider').textContent=sameTest?label:'';
   showNextAction(sameTest);
  }
  function state(reply){
   displayActive(reply);
   displayPending(reply);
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
   for(const part of [provider,base,model,key,test,use,edit,reset,savedUse,savedEdit].filter(Boolean))part.disabled=value;
  }
  provider.addEventListener('change',()=>{toRemember=null;key.value='';fields();});
  form.addEventListener('input',()=>{toRemember=null;sameTest=false;showNextAction();status.textContent='';});
  form.addEventListener('submit',async e=>{
   e.preventDefault();if(busy||!Object.hasOwn(names,provider.value))return;
   const payload={provider:provider.value,baseURL:provider.value==='compatible'?base.value.trim():'',model:model.value.trim(),token:key.value};
   const requested=protectedAvailable&&remember?.checked;
   pendingSaved=false;toRemember=null;key.value='';sameTest=false;showNextAction();
   lock(true);status.textContent='Sending a sample prompt to the selected provider…';
   try{
    const reply=await (window.drydockModelProgress?.track('Testing LLM…',()=>send('test',payload))??send('test',payload));
    state(reply);
    if(sameTest&&requested)toRemember=payload;
    status.textContent=sameTest?'Use for Chat shares your chat and relevant project context with this provider.':
     reply.state==='timeout'?'The model did not reply within 2 minutes. Retry once it is ready.':
     reply.state==='unexpected'?'The model replied but didn’t return the expected sample.':
      'The model could not answer. Check the API key, model ID, and URL.';
   }catch(err){status.textContent=err.message;}
   finally{lock(false);}
  });
  async function editSetup(fromSaved=false){
   if(busy||!sameTest)return;
   lock(true);
   toRemember=null;
   try{const reply=await send('discard');pendingSaved=false;state(reply);status.textContent='';
    if(fromSaved){savedStatus.textContent='';openModelSettings(true);}}
   catch(err){(fromSaved?savedStatus:status).textContent=err.message;}finally{lock(false);}
  }
  edit.addEventListener('click',()=>editSetup());
  async function activate(fromSaved=false){
   if(busy||!sameTest)return;
   lock(true);
   try{
    const candidate=toRemember;toRemember=null;
    const reply=await send('use');sameTest=false;pendingSaved=false;state(reply);if(fromSaved)savedStatus.textContent='';document.getElementById('model-connection-status').textContent='';status.textContent='';card.open=false;get('check-model-connection').focus({preventScroll:true});
    if(reply.ready)document.dispatchEvent(new CustomEvent('drydock:model-activated',{detail:{model:reply.activeModel||'',provider:names[reply.activeProvider]||''}}));
    if(reply.ready&&candidate?.provider===reply.activeProvider&&candidate?.model===reply.activeModel&&storage){
     let stored=false;
     try{stored=(await storage.call('save',candidate))?.status==='ok';}catch{}
     get('model-connection-status').textContent=stored?'Saved on this device.':'Connected for this session. Protected storage could not save the profile.';
     if(remember)remember.checked=false;
     await refreshSavedModel();
    }
   }catch(err){sameTest=false;pendingSaved=false;showNextAction();(fromSaved?savedStatus:status).textContent=err.message;}
   finally{lock(false);}
  }
  use.addEventListener('click',()=>activate());
  reset.addEventListener('click',async()=>{
   if(busy)return;
   lock(true);
   try{const reply=await send('reset');sameTest=false;state(reply);status.textContent='Disconnected.';document.getElementById('model-connection-status').textContent='';}
   catch(err){status.textContent=err.message;}
   finally{lock(false);}
  });
  if(storage){
   savedUse.addEventListener('click',()=>activate(true));
   savedEdit.addEventListener('click',()=>editSetup(true));
   const savedLock=value=>{lock(value);savedTest.disabled=forget.disabled=value;if(remember)remember.disabled=value;};
   savedTest.addEventListener('click',async()=>{
    if(busy)return;
    savedLock(true);toRemember=null;savedStatus.textContent='Testing the saved connection…';
    try{
     const reply=await (window.drydockModelProgress?.track('Testing saved LLM…',()=>storage.call('test'))??storage.call('test'));
     if(reply?.status!=='ok'||!reply.result)throw Error();
     pendingSaved=reply.result.canUse===true;
     state(reply.result);
     if(sameTest){
      card.open=false;
      savedStatus.textContent='Test passed. Use for Chat shares chat and relevant project context with this provider.';
     }else{pendingSaved=false;savedStatus.textContent='The saved model didn’t pass its check. Try again or set up a different provider.';}
    }catch{savedStatus.textContent='Could not test the saved profile. Check the provider or reopen Drydock.';}
    finally{savedLock(false);if(pendingSaved&&sameTest)savedUse.focus({preventScroll:true});}
   });
   forget.addEventListener('click',async()=>{
    if(busy)return;
    savedLock(true);
    try{
     const reply=await storage.call('forget');
     if(reply?.status==='ok'){await refreshSavedModel();get('model-connection-status').textContent='Saved LLM profile removed from this device.';}
     else if(reply?.status!=='cancelled')throw Error();
    }catch{savedStatus.textContent='Could not remove the saved profile.';}
    finally{savedLock(false);}
   });
   void refreshSavedModel();
  }
  const gate=document.getElementById('model-needed-dialog');
  const gateStatus=document.getElementById('model-needed-status');
  let checking=false;
  window.drydockModelGate={async allow(){
   if(checking||gate.open)return false;
   checking=true;
   try{
    const reply=await send('status');
    showFooter(reply);displayActive(reply);if(!busy)displayPending(reply);
    if(reply.ready)return true;
    gateStatus.textContent='Your draft stays in Chat.';
   }catch(_){showFooter(null);gateStatus.textContent='Connection check unavailable. Your draft is still in Chat.';}
   finally{checking=false;}
   gate.showModal();return false;
  }};
  document.getElementById('model-needed-cancel').addEventListener('click',()=>gate.close());
  function openModelSettings(configure=true){
   document.dispatchEvent(new CustomEvent('drydock:panel',{detail:'models'}));
   if(configure)card.open=true;
   const section=configure?card:get('settings-model-title');
   const rail=document.getElementById('workspace-sidebar');
   rail.scrollTop+=section.getBoundingClientRect().top-(rail.querySelector('.explorer-label')||rail).getBoundingClientRect().bottom-8;
   if(configure)(sameTest&&!pendingSaved?use:provider).focus({preventScroll:true});
   else get('check-model-connection').focus({preventScroll:true});
  }
  footer.addEventListener('click',()=>{openModelSettings(!hasActive);void refreshFooter();});
  document.getElementById('model-needed-settings').addEventListener('click',()=>{gate.close();openModelSettings();});
  displayActive({});fields();void refreshFooter({checking:true}).then(reply=>{
   if(reply)displayActive(reply);
   else active.textContent='Current provider unavailable.';
   // A model chosen at launch is checked once, without being asked.
   if(reply?.activeProvider&&!reply.ready)get('check-model-connection').click();
  });
 }
}
