'use strict';
{
 const badge=document.getElementById('status-model-progress');
 const text=document.getElementById('status-model-progress-text');
 const pending=new Map();
 function paint(){
  const label=[...pending.values()].at(-1)||'';
  badge.hidden=!label;
  badge.title=label;
  text.textContent=label;
 }
 window.drydockModelProgress={
  async track(label,work){
   const job=Symbol();
   pending.set(job,label);paint();
   try{return await work();}
   finally{pending.delete(job);paint();}
  }
 };
}
