'use strict';
{
 const note=document.getElementById('first-steps-note');
 const chat=document.getElementById('chat-pane');
 if(location.origin==='http://127.0.0.1:8766'&&note){
  const seenKey='drydock.first-steps-shown.v1';
  let shown=false,pending=false,timer=0;
  function dismiss(){
   if(note.hidden)return;
   note.hidden=true;clearTimeout(timer);
  }
  function reveal(){
   if(!pending||shown||document.hidden||chat?.hidden)return;
   pending=false;
   shown=true;
   try{localStorage.setItem(seenKey,'1');}catch{}
   note.hidden=false;
   timer=setTimeout(dismiss,4000);
  }
  function show(afterRefresh=false){
   if(shown)return;
   try{if(!afterRefresh&&localStorage.getItem(seenKey)==='1')return;}catch{}
   pending=true;
   reveal();
  }
  document.addEventListener('drydock:local-build-refreshed',()=>show(true));
  document.addEventListener('visibilitychange',reveal);
  if(chat&&typeof MutationObserver==='function')new MutationObserver(reveal).observe(chat,{attributes:true,attributeFilter:['hidden']});
  document.addEventListener('pointerdown',dismiss,{passive:true,capture:true});
  document.addEventListener('keydown',event=>{if(event.key==='Escape')dismiss();});
  if(document.readyState==='loading')document.addEventListener('DOMContentLoaded',()=>show(),{once:true});
  else show();
 }
}
