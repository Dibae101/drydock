'use strict';
{
 const note=document.getElementById('first-steps-note');
 const chat=document.getElementById('chat-pane');
 if(location.origin==='http://127.0.0.1:8766'&&note){
  let remaining=0, started=null, timer=null, launched=false;
  const clear=()=>{
   if(timer!==null)clearTimeout(timer);
   timer=null;
  };
  function dismiss(){
   remaining=0;started=null;clear();note.hidden=true;
  }
  function sync(){
   if(remaining<=0)return;
   if(document.hidden||chat?.hidden){
    if(started!==null)remaining=Math.max(0,remaining-(performance.now()-started));
    started=null;clear();note.hidden=true;
    return;
   }
   note.hidden=false;
   if(timer===null){
    started=performance.now();
    timer=setTimeout(dismiss,remaining);
   }
  }
  function show(){
   clear();started=null;remaining=4000;sync();
  }
  function launch(){if(!launched){launched=true;show();}}
  document.addEventListener('drydock:local-build-refreshed',launch);
  document.addEventListener('drydock:replay-first-steps',show);
  document.addEventListener('visibilitychange',sync);
  if(chat&&typeof MutationObserver==='function')new MutationObserver(sync).observe(chat,{attributes:true,attributeFilter:['hidden']});
  document.getElementById('first-steps-close')?.addEventListener('click',dismiss);
  for(const [source,target] of [['first-steps-model','status-model'],['first-steps-target','status-target']]){
   document.getElementById(source)?.addEventListener('click',()=>document.getElementById(target)?.click());
  }
  document.addEventListener('keydown',event=>{if(event.key==='Escape'&&!event.defaultPrevented)dismiss();});
  if(document.readyState==='loading')document.addEventListener('DOMContentLoaded',launch,{once:true});
  else launch();
 }
}
