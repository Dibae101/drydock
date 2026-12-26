'use strict';
{
 const label=document.getElementById('running-build');
 fetch('/api/desktop/build',{headers:{'X-Drydock-Conversation':'1'},cache:'no-store'})
  .then(r=>r.ok?r.json():null).then(info=>{
   if(!info||!info.version)return;
   const version=info.version==='dev'?'Dev':'v'+info.version;
   label.textContent=' · '+version+(info.local&&info.version!=='dev'?' local':'')+(info.local&&info.build?' '+info.build:'');
   label.hidden=false;
  }).catch(()=>{});
}
{
 const get=id=>document.getElementById(id);
 const button=get('check-app-update'), shortcut=get('footer-check-update');
 const status=get('app-update-status'),release=get('app-update-release');
 const panel=get('footer-update-feedback'),note=get('footer-update-status'),heading=get('footer-update-heading');
 const footerTerminal=get('footer-update-terminal'),footerRelease=get('footer-update-release');
 let owner=null,checkingUpdate=false,dismissTimer=null;
 function cancelDismiss(){
  if(dismissTimer!==null)clearTimeout(dismissTimer);
  dismissTimer=null;
 }
 function hideFeedback(restore=false){
  cancelDismiss();
  panel.hidden=true;
  if(restore)owner?.focus({preventScroll:true});
  owner=null;
 }
 function report(source,message,{terminal=false,url='',temporary=false}={}){
  cancelDismiss();
  owner=source;heading.textContent=source===shortcut?'App updates':'Local build';panel.hidden=false;
  note.textContent=message;footerTerminal.hidden=!terminal;footerRelease.hidden=!url;
  if(url)footerRelease.href=url;
  if(temporary&&!terminal&&!url)dismissTimer=setTimeout(()=>{
   hideFeedback(panel.contains?.(document.activeElement)===true);
  },5000);
 }
 get('footer-update-dismiss').addEventListener('click',event=>hideFeedback(event.detail===0));
 get('help-launcher').addEventListener('click',()=>hideFeedback());
 for(const id of ['chat-tab','chat-pane'])get(id).addEventListener('click',()=>hideFeedback());
 panel.addEventListener('keydown',event=>{if(event.key==='Escape'){event.preventDefault();event.stopPropagation();hideFeedback(true);}});
 footerTerminal.addEventListener('click',()=>{hideFeedback();get('terminal-tab').click();});
 async function checkUpdate(fromFooter=false){
  if(checkingUpdate)return;
  checkingUpdate=true;button.disabled=shortcut.disabled=true;
  function message(value,url='',temporary=false){
   status.textContent=value;
   if(fromFooter&&owner===shortcut)report(shortcut,value,{url,temporary});
  }
  if(fromFooter)report(shortcut,'Checking GitHub…');
  message('Checking GitHub…');
  try{
   const response=await fetch('/api/desktop/update',{headers:{'X-Drydock-Conversation':'1'},cache:'no-store'});
   if(!response.ok)throw Error();
   const result=await response.json();
   release.href=result.url;
   release.textContent=result.available?'Open update on GitHub ↗':'GitHub releases ↗';
   const published=(result.latest||'').replace(/^desktop-/,'');
   const installed=result.current&&result.current!=='dev'?'v'+result.current:'';
   message(result.available?(published||'A newer build')+' is available.':
    !published?'No desktop release has been published yet.':
    result.comparisonKnown===false?'Couldn’t determine this build’s version.':
    'No newer release.'+(installed?' Running '+installed+'.':''),result.available?result.url:'',!result.available&&(!published||result.comparisonKnown!==false));
  }catch{message('Couldn’t check GitHub. Try again later.');}
  finally{checkingUpdate=false;button.disabled=shortcut.disabled=false;}
 }
 button.addEventListener('click',()=>checkUpdate());
 shortcut.addEventListener('click',()=>checkUpdate(true));

 const resetBridge=window.drydockWorkspaceReset;
 const resetSection=get('settings-reset');
 const resetButton=get('reset-drydock');
 const resetStatus=get('reset-drydock-status');
 let resetting=false;
 async function resetWorkspace(reason,fromFooter=false){
  if(resetting)return;
  const localStatus=get('local-build-status');
  const quick=get('footer-refresh-build');
  const terminal=get('refresh-open-terminal');
  const say=(message,needsTerminal=false)=>{
   const status=reason==='settings'?resetStatus:localStatus;
   status.textContent=message;
   if(fromFooter)report(quick,message,{terminal:needsTerminal});
  };
  if(window.drydockTerminal?.hasManualShell?.()){
   if(reason==='development')terminal.hidden=false;
   say('End the open shell in Terminal before resetting.',true);return;
  }
  if(checkingTarget||lane.deployment.busy||lane.side.busy||window.drydockTerminal?.isBusy?.()||
     get('model-provider-test')?.disabled||get('check-model-connection')?.disabled){
   say('Wait for the active check to finish before resetting.');return;
  }
  terminal.hidden=true;
  resetting=true;resetButton.disabled=true;quick.disabled=true;get('refresh-local-build').disabled=true;
  try{
   const response=await resetBridge.reset(reason);
   if(response?.status==='reset')return;
   say(({cancelled:'Reset cancelled. Nothing changed.',busy:'Finish active work or close Terminal before resetting.',missing:'No ready local build was found.',unavailable:'Reset isn’t available in this window.'})[response?.status]||'Drydock couldn’t finish resetting. Reopen the app before trying again.');
  }catch(error){
   if(/no handler registered/i.test(error?.message||''))say('Quit Drydock completely (⌘Q on Mac), then reopen it to load Reset. Nothing was cleared.');
   else say('Drydock couldn’t start the reset. Try again after reopening the app.');
  }
  finally{resetting=false;resetButton.disabled=false;quick.disabled=false;get('refresh-local-build').disabled=false;}
 }
 if(resetBridge&&resetSection&&resetButton){
  resetSection.hidden=false;
  resetButton.addEventListener('click',()=>resetWorkspace('settings'));
 }
 const local=window.drydockLocalBuild;
 if(local){
  const section=get('local-build-settings'),refresh=get('refresh-local-build'),quick=get('footer-refresh-build');
  const localStatus=get('local-build-status'),terminal=get('refresh-open-terminal');
  terminal.addEventListener('click',()=>get('terminal-tab').click());
  section.hidden=quick.hidden=false;
  let refreshing=false;
  if(resetBridge){
   localStatus.textContent='Refresh loads the local build and starts a clean test workspace after confirmation.';
   quick.title='Refresh local build and reset test workspace';
  }
  const restoreKey='drydock:local-build-refreshed';
  const validPanels=new Set(['files','project','map','tools','connectors','cloud','status','models','settings']);
  const knownDetails=['model-provider-settings','project-memory','ssh-setup','cloud-account-options','cloud-local','server-status'];
  function saveRefreshView(fromFooter){
   const selected=document.querySelector?.('[data-panel-toggle][aria-expanded="true"]')?.dataset.panelToggle;
   const files=document.querySelector?.('[data-files-view][aria-selected="true"]')?.dataset.filesView;
   const disclosures=knownDetails.filter(id=>get(id)?.open);
   sessionStorage.setItem(restoreKey,JSON.stringify({source:fromFooter?'footer':'settings',panel:validPanels.has(selected)?selected:'',files:files==='deploy'?'deploy':'source',disclosures}));
  }
  try{
   const previous=sessionStorage.getItem(restoreKey);
   if(previous){
    let view;
    if(previous==='1'||previous==='footer')view={source:previous==='1'?'settings':'footer',panel:previous==='1'?'settings':''};
    else view=JSON.parse(previous);
    sessionStorage.removeItem(restoreKey);
    if(view&&['footer','settings'].includes(view.source))window.addEventListener('DOMContentLoaded',()=>{
     const message='Local build refreshed.';
     localStatus.textContent=message;
     if(validPanels.has(view.panel)){
      document.dispatchEvent(new CustomEvent('drydock:panel',{detail:view.panel}));
      if(view.panel==='files'&&['source','deploy'].includes(view.files))document.dispatchEvent(new CustomEvent('drydock:files-view',{detail:view.files}));
     }
     if(Array.isArray(view.disclosures))for(const id of knownDetails)if(get(id))get(id).open=view.disclosures.includes(id);
     if(view.source==='footer')report(quick,message,{temporary:true});
     else refresh.focus({preventScroll:true});
     document.dispatchEvent(new Event('drydock:local-build-refreshed'));
    },{once:true});
   }
  }catch{}
  async function refreshLocal(fromFooter=false){
   if(resetBridge)return resetWorkspace('development',fromFooter);
   if(refreshing)return;
   terminal.hidden=true;
   function message(value,{needsTerminal=false,initial=false,temporary=false}={}){
    localStatus.textContent=value;
    if(fromFooter&&(initial||owner===quick))report(quick,value,{terminal:needsTerminal,temporary});
   }
   if(window.drydockTerminal?.hasManualShell?.()){
    message('Refresh paused. End the open shell in Terminal, then try again.',{needsTerminal:true,initial:true});
    terminal.hidden=false;return;
   }
   if(promptInput.value.trim()){
    message('Refresh paused. Copy your unsent Chat draft before clearing it.',{initial:true});return;
   }
   if(hasUnsavedDrafts()||checkingTarget||lane.deployment.busy||lane.side.busy||window.drydockTerminal?.isBusy?.()||
     get('model-provider-test')?.disabled||get('check-model-connection')?.disabled||get('model-provider-token')?.value){
    message('Finish active work or save your edits before refreshing.',{initial:true});return;
   }
   refreshing=true;refresh.disabled=quick.disabled=true;
   message('Checking for a newer local build…',{initial:true});
   try{
    const {status:result}=await local.refresh();
    if(result==='refreshed'){
     try{saveRefreshView(fromFooter);}catch{}
     if(typeof local.reloadWorkspace==='function'){
      const launch=await local.reloadWorkspace();
      if(launch?.status==='loaded')return;
      message('The app could not reopen. Quit and reopen Drydock.',{initial:true});return;
     }
     location.reload();return;
    }
    message(({
     unchanged:'Already running the latest local build.',
     missing:'No ready local build was found. Build Drydock, then try again.',
     busy:'The local engine is still busy. Try again in a moment.',
     unavailable:'Local build refresh is available only in the development app.',
     failed:'The new build did not start. Rebuild Drydock, then try Refresh again.'
    })[result]||'The local refresh did not complete.',{temporary:result==='unchanged'||result==='missing'});
    if(result==='unchanged')document.dispatchEvent(new Event('drydock:replay-first-steps'));
   }catch{message('The local refresh did not complete. Try again.');}
   finally{refreshing=false;refresh.disabled=quick.disabled=false;}
  }
  refresh.addEventListener('click',()=>refreshLocal());
  quick.addEventListener('click',()=>refreshLocal(true));
 }
}

{
 const check=document.getElementById('check-model-connection');
 const status=document.getElementById('model-connection-status');
 check.addEventListener('click',async()=>{
  if(check.disabled||window.drydockModelConnection?.openSetupIfUnselected?.())return;
  check.disabled=true;status.classList.remove('passed');
  window.drydockModelConnection?.checkingActive?.();
  status.textContent='Running the connection test…';
  try{
   const send=async()=>{
    const r=await fetch('/api/model/check',{method:'POST',headers:{'Content-Type':'application/json','X-Drydock-Conversation':'1'},body:'{}'});
    return {status:r.status,result:r.ok?await r.json():null};
   };
   const {status:code,result}=await (window.drydockModelProgress?.track('Checking LLM…',send)??send());
   if(code===429){status.textContent='A model check is already running. Try again shortly.';return;}
   if(!result)throw Error();
   status.classList.toggle('passed',result.state==='connected');
   const providers={'built-in':'Local gateway',openai:'OpenAI',anthropic:'Claude',openrouter:'OpenRouter',compatible:'Custom provider'};
   const tested=Object.hasOwn(providers,result.testedProvider)?providers[result.testedProvider]:'Chat model';
   const label=tested+(result.testedModel?' · '+result.testedModel:'');
   status.textContent=result.state==='connected'?label+' replied in '+(result.elapsedMs/1000).toFixed(1)+' s.'+
    (result.testedProvider==='built-in'?' Provider settings were not tested.':''):
    result.state==='not-configured'?'No LLM connected. Choose a provider and test it first.':
    result.state==='timeout'?'The model did not reply within 2 minutes. Retry once it is ready.':
    result.state==='unexpected'?'The model replied, but it did not return the expected check response. Try once more.':
    result.reason||'No reply. Check the selected model, API credentials, or local gateway.';
  }catch{status.textContent='Could not run the check. Try again from the local workspace.';}
  finally{check.disabled=false;void window.drydockModelConnection?.refreshStatus?.();}
 });
}
