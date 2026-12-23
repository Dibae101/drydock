const assert=require('node:assert/strict');
const fs=require('node:fs');
const vm=require('node:vm');
const {webcrypto}=require('node:crypto');
const {test}=require('node:test');

test('credential card masks and clears fields, and posts only to the local staging endpoint',async()=>{
 const nodes=new Map();
 const listeners={};
 const node=id=>{
  if(!nodes.has(id))nodes.set(id,{
   open:false,hidden:false,value:'',disabled:false,textContent:'',
   handlers:{},
   addEventListener(name,run){this.handlers[name]=run;},
   showModal(){this.open=true;},
   close(){this.open=false;this.handlers.close();},
   reset(){node('database-credential-user').value='';node('database-credential-password').value='';}
  });
  return nodes.get(id);
 };
 const calls=[];
 const document={getElementById:node,addEventListener:(event,fn)=>{listeners[event]=fn;}};
 const window={};
 const location={origin:'http://127.0.0.1:8765'};
 let staged=false;
 const fetch=async(url,options)=>{
  assert.equal(url,'/api/database-credentials');
  assert.equal(options.mode,'same-origin');
  assert.equal(options.redirect,'error');
  assert.equal(node('database-credential-password').value,'');
  const body=JSON.parse(options.body);
  assert.match(body.scope,/^[a-f0-9]{64}$/);
  calls.push(body);
  if(body.action==='save')staged=true;
  if(body.action==='clear')staged=false;
  return {ok:true,json:async()=>({staged})};
 };
 const html=fs.readFileSync('cmd/drydock/web/index.html','utf8');
 assert.match(html,/<input id="database-credential-password" type="password"/);
 vm.runInNewContext(fs.readFileSync('cmd/drydock/web/database-credentials.js','utf8'),{document,window,location,fetch,crypto:webcrypto,TextEncoder});
 let plan='first-plan';
 const dialog=node('database-credential-dialog');
 window.openDatabaseCredentialCard(plan,()=>plan,'demo');
 assert.equal(dialog.open,false);
 location.origin='http://127.0.0.1:8766';
 window.openDatabaseCredentialCard(plan,()=>plan,'demo');
 assert.equal(dialog.open,true);
 const waitFor=async count=>{
  for(let i=0;i<100&&calls.length<count;i++)await new Promise(resolve=>setTimeout(resolve,5));
  assert.equal(calls.length,count);
 };
 await waitFor(1);
 node('database-credential-user').value='dummy-db-user';
 node('database-credential-password').value='dummy-password';
 node('database-credential-form').handlers.submit({preventDefault(){}});
 await waitFor(2);
 assert.equal(calls[1].password,'dummy-password');
 assert.equal(calls[0].scope,calls[1].scope);
 assert.doesNotMatch(node('database-credential-status').textContent,/dummy-/);
 plan='second-plan';
 listeners['drydock:workflow-changed']();
 assert.equal(dialog.open,false);
 assert.equal(node('database-credential-user').value,'');
});
