'use strict';
{
 const open=document.getElementById('workbench-activity-open');
 const dialog=document.getElementById('workbench-activity-dialog');
 const refresh=document.getElementById('workbench-activity-refresh');
 const state=document.getElementById('workbench-activity-status');
 const list=document.getElementById('workbench-activity-entries');
 const labels={done:'Done',working:'In progress',queued:'Queued',blocked:'Blocked'};
 let request=null;
 async function load(){
  request?.abort();
  const pending=new AbortController();request=pending;
  refresh.disabled=true;state.textContent='Loading activity…';
  try{
   const response=await fetch('/api/activity',{method:'GET',cache:'no-store',mode:'same-origin',headers:{'X-Drydock-Conversation':'1'},signal:pending.signal});
   if(!response.ok)throw Error();
   const entries=await response.json();
   if(!Array.isArray(entries))throw Error();
   if(request!==pending||!dialog.open)return;
   list.replaceChildren();
   const valid=entries.filter(row=>row&&Object.hasOwn(labels,row.status)&&typeof row.message==='string'&&row.message.length<=500&&typeof row.at==='string'&&Number.isFinite(Date.parse(row.at))).slice(-80).reverse();
   for(const row of valid){
    const li=document.createElement('li');
    const when=document.createElement('time');when.dateTime=row.at;
    when.textContent=new Date(row.at).toLocaleString();
    const label=document.createElement('span');label.className='workbench-activity-badge';label.dataset.status=row.status;label.textContent=labels[row.status];
    const text=document.createElement('p');text.textContent=row.message;
    li.append(label,when,text);list.append(li);
   }
   state.textContent=valid.length?valid.length+(valid.length===1?' recorded update':' recorded updates'):'No activity summaries are recorded in this workspace yet.';
  }catch(_){
   if(request===pending&&dialog.open){list.replaceChildren();state.textContent='Couldn’t load the activity log. Try Refresh.';}
  }finally{if(request===pending){request=null;refresh.disabled=false;}}
 }
 open.addEventListener('click',()=>{if(!dialog.open){dialog.showModal();void load();}});
 refresh.addEventListener('click',()=>void load());
 document.getElementById('workbench-activity-close').addEventListener('click',()=>dialog.close());
 dialog.addEventListener('close',()=>{request?.abort();request=null;list.replaceChildren();open.focus({preventScroll:true});});
}
