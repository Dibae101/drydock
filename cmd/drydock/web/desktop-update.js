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
