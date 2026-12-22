'use strict';
const entries = document.querySelector('#activity-log');
let last = '';
function add(parent, type, text) { const el = document.createElement(type); el.textContent=text; parent.append(el); return el; }
async function refresh(){
 try{
  const result=await fetch('/api/activity',{cache:'no-store'});
  if(!result.ok) throw Error();
  const rows=await result.json();
  const current=JSON.stringify(rows);
  if(last===current)return;
  last=current;
  entries.replaceChildren();
  if(!rows.length)add(entries,'li','No updates posted yet.');
  for(const row of rows.slice().reverse()){
   const li=add(entries,'li','');
   add(li,'small',row.status.toUpperCase()).className=row.status;
   add(li,'span',row.message);
   add(li,'time',new Date(row.at).toLocaleTimeString());
  }
 }catch(_){last='';entries.textContent='The local log feed is unavailable.';}
}
refresh();
setInterval(()=>{if(!document.hidden)refresh()},5000);
