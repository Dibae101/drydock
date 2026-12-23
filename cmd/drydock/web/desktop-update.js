'use strict';
{
 const button=document.getElementById('check-app-update');
 const status=document.getElementById('app-update-status');
 const release=document.getElementById('app-update-release');
 button.addEventListener('click',async()=>{
  button.disabled=true;status.textContent='Checking GitHub…';
  try{
   const response=await fetch('/api/desktop/update',{headers:{'X-Drydock-Conversation':'1'},cache:'no-store'});
   if(!response.ok)throw Error();
   const result=await response.json();
   release.href=result.url;
   release.textContent=result.available?'Open update on GitHub ↗':'GitHub releases ↗';
   status.textContent=result.available?'A newer desktop build is available. Open the release to review and install it.':result.latest?'No newer desktop release was found. Installed: '+result.current+'.':'No desktop release has been published yet.';
  }catch{status.textContent='Couldn’t check GitHub right now. Try again later.';}
  finally{button.disabled=false;}
 });
}

{
 const local=window.drydockLocalBuild;
 if(local){
  const section=document.getElementById('local-build-settings');
  const refresh=document.getElementById('refresh-local-build');
  const status=document.getElementById('local-build-status');
  section.hidden=false;
  try{
   if(sessionStorage.getItem('drydock:local-build-refreshed')==='1'){
    sessionStorage.removeItem('drydock:local-build-refreshed');
    window.addEventListener('DOMContentLoaded',()=>{
     document.dispatchEvent(new CustomEvent('drydock:panel',{detail:'settings'}));
     status.textContent='Local build refreshed. No GitHub check was made.';
     refresh.focus({preventScroll:true});
    },{once:true});
   }
  }catch{}
  refresh.addEventListener('click',async()=>{
   if(window.drydockTerminal?.hasManualShell?.()){status.textContent='End your local shell before refreshing.';return;}
   if(hasUnsavedDrafts()||promptInput.value.trim()||checkingTarget||lane.deployment.busy||lane.side.busy||window.drydockTerminal?.isBusy?.()){
    status.textContent='Finish active work or save your edits before refreshing.';
    return;
   }
   refresh.disabled=true;
   status.textContent='Checking for a newer local build…';
   try{
    const {status:result}=await local.refresh();
    if(result==='refreshed'){
     try{sessionStorage.setItem('drydock:local-build-refreshed','1');}catch{}
     location.reload();return;
    }
    status.textContent=({
     unchanged:'Already running the latest local build.',
     missing:'No ready local build was found. Build Drydock, then try again.',
     busy:'The local engine is still busy. Try again in a moment.',
     unavailable:'Local build refresh is available only in the development app.',
     failed:'The new build did not start. Rebuild Drydock, then try Refresh again.'
    })[result]||'The local refresh did not complete.';
   }catch{status.textContent='The local refresh did not complete. Try again.';}
   finally{refresh.disabled=false;}
  });
 }
}

{
 const check=document.getElementById('check-model-connection');
 const status=document.getElementById('model-connection-status');
 check.addEventListener('click',async()=>{
  if(check.disabled)return;
  check.disabled=true;status.classList.remove('passed');
  status.textContent='Waiting for the selected model…';
  try{
   const r=await fetch('/api/model/check',{method:'POST',headers:{'Content-Type':'application/json','X-Drydock-Conversation':'1'},body:'{}'});
   if(r.status===429){status.textContent='A model check is already running. Try again shortly.';return;}
   if(!r.ok)throw Error();
   const result=await r.json();
   status.classList.toggle('passed',result.state==='connected');
   status.textContent=result.state==='connected'?'Connected · model replied in '+(result.elapsedMs/1000).toFixed(1)+' s.':
    result.state==='not-configured'?'No model configured. Choose a provider or configure the built-in local gateway in the app menu.':
    result.state==='unexpected'?'The model replied, but it did not return the expected check response. Try once more.':
    'No reply. Check the selected model, API credentials, or local gateway.';
  }catch{status.textContent='Could not run the check. Try again from the local workspace.';}
  finally{check.disabled=false;}
 });
}
