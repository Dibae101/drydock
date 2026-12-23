'use strict';
{
 const dialog=document.getElementById('database-credential-dialog');
 const form=document.getElementById('database-credential-form');
 const user=document.getElementById('database-credential-user');
 const password=document.getElementById('database-credential-password');
 const save=document.getElementById('database-credential-save');
 const clear=document.getElementById('database-credential-clear');
 const status=document.getElementById('database-credential-status');
 let active=null;
 let busy=false;
 const page=crypto.randomUUID();
 const valid=view=>active===view&&dialog.open&&view.current()===view.scope;
 async function request(action,view,values={}){
  const bytes=new TextEncoder().encode(JSON.stringify([page,view.scope]));
  const digest=await crypto.subtle.digest('SHA-256',bytes);
  const scope=Array.from(new Uint8Array(digest),byte=>byte.toString(16).padStart(2,'0')).join('');
  if(!valid(view))return null;
  const result=await fetch('/api/database-credentials',{
   method:'POST',mode:'same-origin',redirect:'error',cache:'no-store',
   headers:{'Content-Type':'application/json','X-Drydock-Credential-Card':'1'},
   body:JSON.stringify({action,scope,...values})
  });
  if(!result.ok)throw Error();
  return result.json();
 }
 async function submit(action,values={}){
  const view=active;
  if(!view||!valid(view)||busy)return;
  busy=true;save.disabled=true;clear.disabled=true;
  try{
   const reply=await request(action,view,values);
   if(!reply||!valid(view))return;
   clear.hidden=!reply.staged;
   status.textContent=reply.staged?'Credentials staged in this Desktop session. Nothing was deployed.':
    action==='clear'?'Staged credentials cleared.':'No credentials staged for this plan.';
  }catch(_){
   if(valid(view))status.textContent='Credential staging is unavailable. Open this plan in Drydock Desktop and try again.';
  }finally{
   busy=false;save.disabled=false;clear.disabled=false;
  }
 }
 form.addEventListener('submit',event=>{
  event.preventDefault();
  const values={username:user.value,password:password.value};
  form.reset();
  void submit('save',values);
 });
 clear.addEventListener('click',()=>{form.reset();void submit('clear');});
 document.getElementById('database-credential-close').addEventListener('click',()=>dialog.close());
 dialog.addEventListener('close',()=>{form.reset();active=null;});
 for(const name of ['drydock:workflow-changed','drydock:target','drydock:source-cleared','drydock:workspace-reset','drydock:plan-memory-changed']){
  document.addEventListener(name,()=>{if(active&&!valid(active)){form.reset();dialog.close();}});
 }
 window.openDatabaseCredentialCard=(scope,current,label)=>{
  if(busy||dialog.open||location.origin!=='http://127.0.0.1:8766'||!scope||current()!==scope)return;
  form.reset();clear.hidden=true;
  document.getElementById('database-credential-scope').textContent=label;
  status.textContent='Checking this plan…';
  active={scope,current};dialog.showModal();
  void submit('status');
 };
}
