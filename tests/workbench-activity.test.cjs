const assert=require('node:assert/strict');
const fs=require('node:fs');
const vm=require('node:vm');
const {test}=require('node:test');
test('Settings opens the in-app log and reloads the curated local feed without navigating',async()=>{
 const nodes=new Map();
 let count=0;
 const el=id=>{
  if(!nodes.has(id))nodes.set(id,{handlers:{},children:[],textContent:'',dataset:{},open:false,
   addEventListener(k,f){this.handlers[k]=f;},append(...kids){this.children.push(...kids);},
   replaceChildren(){this.children=[];},showModal(){this.open=true;},close(){this.open=false;this.handlers.close();},focus(){}});
  return nodes.get(id);
 };
 const waitFor=async check=>{for(let i=0;i<100&&!check();i++)await new Promise(r=>setTimeout(r,3));assert.ok(check());};
 let requests=0;
 vm.runInNewContext(fs.readFileSync('cmd/drydock/web/workbench-activity.js','utf8'),{
  document:{getElementById:el,createElement:()=>el('row'+count++)},AbortController,
  async fetch(url,opts){
   assert.equal(url,'/api/activity');assert.equal(opts.method,'GET');
   assert.equal(opts.headers['X-Drydock-Conversation'],'1');requests++;
   return {ok:true,json:async()=>requests===1?[]:[{status:'done',at:'2026-12-23T00:00:00Z',message:'Fixture passed'}]};
  }
 });
 el('workbench-activity-open').handlers.click();
 assert.equal(el('workbench-activity-dialog').open,true);
 await waitFor(()=>el('workbench-activity-status').textContent.includes('No activity'));
 el('workbench-activity-refresh').handlers.click();
 await waitFor(()=>el('workbench-activity-entries').children.length===1);
 assert.equal(el('workbench-activity-entries').children[0].children[2].textContent,'Fixture passed');
 el('workbench-activity-close').handlers.click();
 assert.equal(el('workbench-activity-dialog').open,false);
});
