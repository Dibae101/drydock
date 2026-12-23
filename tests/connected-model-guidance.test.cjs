'use strict';
const fs=require('node:fs');
const vm=require('node:vm');
const {test}=require('node:test');
const assert=require('node:assert/strict');
const script=fs.readFileSync('cmd/drydock/web/conversation.js','utf8');
const flow=script.slice(script.indexOf('let pendingDeploymentGuidance='),script.indexOf('async function talk('));
function setup(status){
 const text={},buttons={},opened=[];
 let requests=0,activated;
 const card={dataset:{},isConnected:true,closest:()=>null,querySelector:selector=>selector==='.message-text'?text:null};
 const context={document:{addEventListener:(name,fn)=>{if(name==='drydock:model-activated')activated=fn;}},card,project:{target:'server',probe:{reachable:true}},window:{drydockModelConnection:{
  refreshStatus:async()=>status,openSettings:value=>opened.push(value)
 }},thread:{},AbortController,activeConversation:()=>1,
 add(_tag,label){const el={textContent:label,dataset:{},append(value){this.textContent+=value;},addEventListener(_type,fn){this.click=fn;}};buttons[label]=el;return el;},
 chatAtEnd:()=>false,followChatEnd(){},currentRepoReview:()=>({}),projectSourceContext:()=>({}),
 workflowConversationFields:()=>({}),projectConversation:{messages:()=>[]},localPost:async()=>{requests++;throw Error('offline');}
 };
 vm.createContext(context);vm.runInContext(flow,context);
 return {run:()=>vm.runInContext("deploymentGuidance(card,'connected','next')",context),text,buttons,opened,card,activate(){status={ready:true,activeProvider:'openai'};activated({detail:{model:'test-model'}});},requests:()=>requests};
}
test('SSH review does not call the model without an active provider and links to setup',async()=>{
 const h=setup({ready:false});await h.run();
 assert.match(h.text.textContent,/No LLM connected/);assert.equal(h.requests(),0);
 h.buttons['Connect an LLM'].click();assert.deepEqual(h.opened,[true]);
});
test('an active model that needs a check is distinct from a failed guidance reply',async()=>{
 const unverified=setup({ready:false,activeProvider:'openai'});await unverified.run();
 assert.match(unverified.text.textContent,/needs a connection check/);assert.equal(unverified.requests(),0);
 const failed=setup({ready:true,activeProvider:'openai'});await failed.run();
 assert.match(failed.text.textContent,/didn’t respond/);assert.equal(failed.requests(),1);
 assert.equal(failed.buttons['Retry guidance'].hidden,false);
 failed.buttons['Connect an LLM'].click();assert.deepEqual(failed.opened,[false]);
});

test('activating a model announces it and resumes only the current connected review',async()=>{
 const h=setup({ready:false});await h.run();h.activate();
 await new Promise(resolve=>setImmediate(resolve));
 assert.ok(h.buttons['LLM connected · test-model.']);
 assert.equal(h.requests(),1);
 const stale=setup({ready:false});await stale.run();stale.card.isConnected=false;stale.activate();
 await new Promise(resolve=>setImmediate(resolve));
 assert.equal(stale.requests(),0);
});
