const assert=require('node:assert/strict');
const fs=require('node:fs');
const vm=require('node:vm');
const {test}=require('node:test');
const {webcrypto}=require('node:crypto');

test('Connectors rail opens a secret-free list, and unknown chat tools open docs review',async()=>{
 const nodes=new Map();
 const shell=id=>{
  if(!nodes.has(id))nodes.set(id,{
   handlers:{},dataset:{},children:[],value:'',hidden:false,textContent:'',open:false,isConnected:true,
   addEventListener(n,f){this.handlers[n]=f;},
   append(el){this.children.push(el);},replaceChildren(){this.children=[];},
   removeAttribute(){},showModal(){this.open=true;},close(){this.open=false;this.handlers.close();},
  });
  return nodes.get(id);
 };
 let el=0, requested=[];
 const context={
  document:{getElementById:shell,querySelector:shell,createElement:()=>shell('element'+el++),addEventListener:()=>{}},
  location:{origin:'http://127.0.0.1:8766'},window:{},project:{planSession:'fixture-project'},
  thread:{},showMessage:()=>shell('chat-card'),add:()=>shell('chat-button'),
  crypto:webcrypto,TextEncoder,maybeCredential:/private key/i,
  fetch:async(url,opt)=>{
   assert.equal(url,'/api/connectors');const req=JSON.parse(opt.body);requested.push(req);
   const payload=req.action==='catalog'?[{id:'custom',label:'Custom tool',kind:'custom'}]:
    req.action==='list'?[{id:'github',kind:'token',label:'GitHub',verification:'verified'}]:{kind:'token'};
   return {ok:true,json:async()=>payload};
  }
 };
 const markup=fs.readFileSync('cmd/drydock/web/index.html','utf8');
 assert.match(markup,/data-panel-toggle="connectors" aria-controls="panel-connectors"/);
 vm.runInNewContext(fs.readFileSync('cmd/drydock/web/connectors.js','utf8'),context);
 const wait=async check=>{for(let i=0;i<100&&!check();i++)await new Promise(r=>setTimeout(r,5));assert.ok(check());};
 shell('[data-panel-toggle="connectors"]').handlers.click();
 await wait(()=>shell('connector-session-list').children.length===1);
 assert.match(shell('connector-session-list').children[0].children[0].textContent,/GitHub · Sign-in checked/);
 assert.equal(requested[0].fields,undefined);
 assert.equal(context.window.drydockConnectors.offer('connect to my Linux server'),false);
 assert.equal(context.window.drydockConnectors.offer('open connectors for AWS'),false);
 assert.equal(context.window.drydockConnectors.offer('connect AcmeCloud'),true);
 shell('chat-button').handlers.click();
 await wait(()=>shell('connector-name').value==='AcmeCloud');
 assert.equal(shell('connector-picker').value,'custom');
 assert.equal(shell('connector-submit').hidden,true);
});

test('Cloud and Connectors use the shared primary action and explicit SSO disclosure',()=>{
 const html=fs.readFileSync('cmd/drydock/web/index.html','utf8');
 assert.match(html,/id="new-connector"[^>]*workbench-primary[^>]*aria-controls="connectors-dialog"/);
 assert.doesNotMatch(html,/id="connector-cloud-profiles"/);
 const panel=html.split('id="panel-connectors"')[1].split('id="panel-cloud"')[0];
 assert.match(panel,/<header class="connector-panel-header">\s*<h2>Tool connectors<\/h2>\s*<button id="new-connector"/);
 assert.match(panel,/id="connector-session-list"[\s\S]*?id="connector-examples"/);
 assert.match(panel,/connector-example-github[\s\S]*connector-example-jenkins[\s\S]*connector-example-registry/);
 assert.match(html,/Cloud &amp; servers/);
 assert.match(html,/id="aws-account-check"[^>]*workbench-primary/);
 assert.match(html,/<summary>Set up an SSO profile <svg[^>]*aria-hidden="true"/);
});
