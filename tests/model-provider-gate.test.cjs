const assert=require('node:assert/strict');
const fs=require('node:fs');
const vm=require('node:vm');
const {test}=require('node:test');
test('first Chat send is held unless the shared model connection is ready',async()=>{
 const map=new Map();
 const node=id=>{
  if(!map.has(id))map.set(id,{
   listener:{},textContent:'',open:false,hidden:false,value:'openai',parentElement:{},
   addEventListener(event,f){this.listener[event]=f;},showModal(){this.open=true;},close(){this.open=false;},focus(){}
  });
  return map.get(id);
 };
 let ready=false;
 const window={};
 vm.runInNewContext(fs.readFileSync('cmd/drydock/web/model-providers.js','utf8'),{
  document:{getElementById:node},location:{origin:'http://127.0.0.1:8766'},window,
  fetch:async(url,options)=>{
   assert.equal(url,'/api/model/connection');
   assert.equal(JSON.parse(options.body).action,'status');
   return {ok:true,json:async()=>({ready,activeProvider:'built-in',canUse:false})};
  }
 });
 assert.equal(await window.drydockModelGate.allow(),false);
 assert.equal(node('model-needed-dialog').open,true);
 assert.match(node('model-needed-status').textContent,/Choose and test a model/);
 node('model-needed-cancel').listener.click();
 ready=true;
 assert.equal(await window.drydockModelGate.allow(),true);
 assert.equal(node('model-needed-dialog').open,false);
 const conversation=fs.readFileSync('cmd/drydock/web/conversation.js','utf8');
 const submit=conversation.slice(conversation.indexOf("targetForm.addEventListener('submit'"));
 assert.ok(submit.indexOf('drydockModelGate.allow()')<submit.indexOf("promptInput.value=''"));
});
