const assert=require('node:assert/strict');
const fs=require('node:fs');
const vm=require('node:vm');
const {test}=require('node:test');
const conversation=fs.readFileSync('cmd/drydock/web/conversation.js','utf8');
const preference=conversation.slice(conversation.indexOf('const chatReplyWaitKey='),conversation.indexOf('async function localPost('));
const providerScript=preference+fs.readFileSync('cmd/drydock/web/model-providers.js','utf8');
test('first Chat send is held unless the shared model connection is ready',async()=>{
 const map=new Map();
 const node=id=>{
  if(!map.has(id))map.set(id,{
   listener:{},dataset:{},classList:{toggle(name,enabled){this[name]=enabled;}},textContent:'',open:false,hidden:false,value:'openai',parentElement:{},
   setAttribute(name,value){this[name]=value;},addEventListener(event,f){this.listener[event]=f;},showModal(){this.open=true;},close(){this.open=false;},focus(){this.focused=true;},
   getBoundingClientRect(){return {top:20,bottom:14};},querySelector(){return null;}
  });
  return map.get(id);
 };
 let ready=false,failed=false,activeProvider='',activeModel='',candidate=false;
 const panelEvents=[];const stored=new Map();
 class CustomEvent{constructor(type,{detail}){this.type=type;this.detail=detail;}}
 const window={};
 vm.runInNewContext(providerScript,{
  localStorage:{getItem:key=>stored.get(key),setItem:(key,value)=>stored.set(key,value)},
  CustomEvent,document:{getElementById:node,dispatchEvent:event=>panelEvents.push(event)},location:{origin:'http://127.0.0.1:8766'},window,
  fetch:async(url,options)=>{
   assert.equal(url,'/api/model/connection');
   const {action}=JSON.parse(options.body);
   if(failed)throw Error('Unavailable');
   let state='saved';
   if(action==='test'){candidate=true;state='connected';}
   if(action==='use'&&candidate){ready=true;activeProvider='openai';activeModel='example-model';candidate=false;}
   if(action==='reset'){ready=false;activeProvider='';activeModel='';}
   return {ok:true,json:async()=>({ready,activeProvider,activeModel,canUse:candidate,state,...(candidate?{pendingProvider:'openai',pendingModel:'example-model'}:{})})};
  }
 });
 assert.equal(node('model-reply-wait').value,'100');
 node('model-reply-wait').value='180';node('model-reply-wait').listener.change();
 assert.equal(stored.get('drydock:model-reply-wait'),'180');

 assert.equal(node('check-model-connection').textContent,'Choose a provider');
 assert.equal(window.drydockModelConnection.openSetupIfUnselected(),true);
 panelEvents.length=0;
 assert.equal(await window.drydockModelGate.allow(),false);
 assert.equal(node('model-needed-dialog').open,true);
 assert.equal(node('model-needed-status').textContent,'Your draft stays in Chat.');
 assert.equal(node('status-model-text').textContent,'Connect LLM');
 assert.equal(node('status-model').dataset.ready,'false');
 node('model-needed-cancel').listener.click();
 assert.equal(node('model-needed-dialog').open,false);
 failed=true;
 assert.equal(await window.drydockModelGate.allow(),false);
 assert.match(node('model-needed-status').textContent,/Connection check unavailable/);
 node('model-needed-settings').listener.click();
 assert.equal(node('model-needed-dialog').open,false);
 assert.equal(panelEvents[0].type,'drydock:panel');
 assert.equal(panelEvents[0].detail,'models');
 assert.equal(node('model-provider-settings').open,true);
 assert.equal(node('model-provider').focused,true);
 failed=false;
 assert.equal(node('model-provider-test').classList['workbench-primary'],true);
 await node('model-provider-form').listener.submit({preventDefault(){}});
 assert.equal(node('model-provider-test').classList['workbench-primary'],false);
 assert.equal(node('model-provider-apply').hidden,false);
 assert.equal(node('model-provider-test').hidden,true);
 assert.equal(node('model-tested-name').textContent,'example-model');
 assert.equal(node('status-model-text').textContent,'Connect LLM');
 await node('model-provider-apply').listener.click();
 assert.equal(node('model-provider-test').classList['workbench-primary'],true);
 assert.equal(node('model-provider-apply').hidden,true);
 assert.equal(node('status-model-text').textContent,'LLM connected · example-model');
 assert.match(node('status-model')['aria-label'],/OpenAI/);
 assert.equal(node('status-model').dataset.ready,'true');
 assert.equal(node('check-model-connection').textContent,'Check connection');
 assert.equal(node('model-provider-active').textContent,'example-model');
 assert.equal(node('model-active-provider').textContent,'OpenAI');
 assert.equal(window.drydockModelConnection.openSetupIfUnselected(),false);
 assert.equal(await window.drydockModelGate.allow(),true);
 await node('model-provider-reset').listener.click();
 assert.equal(node('status-model-text').textContent,'Connect LLM');
 window.drydockModelConnection.checkingActive();
 assert.equal(node('status-model').dataset.ready,'checking');
 node('status-model').listener.click();
 assert.equal(panelEvents.at(-1).detail,'models');
 assert.equal(node('model-needed-dialog').open,false);
 const conversation=fs.readFileSync('cmd/drydock/web/conversation.js','utf8');
 const submit=conversation.slice(conversation.indexOf("targetForm.addEventListener('submit'"));
 assert.ok(submit.indexOf('drydockModelGate.allow()')<submit.indexOf("promptInput.value=''"));
});

test('model connection prompt has a labeled close and one primary action',()=>{
 const html=fs.readFileSync('cmd/drydock/web/index.html','utf8');
 const gate=html.match(/<dialog id="model-needed-dialog"[\s\S]*?<\/dialog>/)?.[0];
 assert.ok(gate);
 assert.match(gate,/aria-describedby="model-needed-status"/);
 assert.match(gate,/<h2 id="model-needed-title">Connect an LLM<\/h2>/);
 assert.match(gate,/aria-label="Close model connection prompt"[^>]*>[\s\S]*?<svg[^>]*aria-hidden="true"[\s\S]*?<\/button>/);
 assert.match(gate,/id="model-needed-settings"[^>]*autofocus>Open Models<\/button>/);
 assert.equal((gate.match(/workbench-primary/g)||[]).length,1);
});

test('active model and provider setup are separate Settings cards',()=>{
 const html=fs.readFileSync('cmd/drydock/web/index.html','utf8');
 assert.match(html,/aria-labelledby="settings-model-title"[\s\S]*?id="model-provider-active"[\s\S]*?id="check-model-connection"[\s\S]*?<\/section>\s*<details id="model-provider-settings" class="settings-card settings-model-provider"/);
 const card=html.match(/<details id="model-provider-settings"[\s\S]*?<\/details>/)?.[0];
 assert.match(card,/Choose a provider[\s\S]*?id="model-provider-test"[^>]*workbench-primary/);
 assert.doesNotMatch(card,/id="check-model-connection"/);
});

test('a fresh Settings renderer restores the active and pending model summaries separately',async()=>{
 const nodes=new Map();
 const get=id=>{
  if(!nodes.has(id))nodes.set(id,{dataset:{},classList:{toggle(){}},parentElement:{},setAttribute(){},addEventListener(){}});
  return nodes.get(id);
 };
 const window={};
 let status={activeProvider:'openrouter',activeModel:'active/model',ready:true,canUse:true,pendingProvider:'compatible',pendingModel:'candidate/model'};
 vm.runInNewContext(providerScript,{
  document:{getElementById:get},location:{origin:'http://127.0.0.1:8766'},window,
  fetch:async()=>({ok:true,json:async()=>status})
 });
 await new Promise(resolve=>setImmediate(resolve));
 assert.equal(get('model-provider-active').textContent,'active/model');
 assert.equal(get('model-active-badge').textContent,'Connected');
 assert.equal(get('model-tested-name').textContent,'candidate/model');
 assert.equal(get('model-provider-test').hidden,true);
 assert.equal(get('model-provider-apply').hidden,false);
 assert.equal(get('model-provider-fields').hidden,true);
 status={...status,ready:false,canUse:false};
 await window.drydockModelConnection.refreshStatus();
 assert.equal(get('model-provider-active').textContent,'active/model');
 assert.equal(get('model-active-badge').textContent,'Check needed');
 assert.equal(get('model-tested-profile').hidden,true);
});

test('Models owns provider setup, saved profiles and every connection shortcut',()=>{
 const html=fs.readFileSync('cmd/drydock/web/index.html','utf8');
 const models=html.split('id="panel-models"')[1].split('id="panel-settings"')[0];
 const settings=html.split('id="panel-settings"')[1].split('</aside>')[0];
 for(const id of ['model-provider-settings','saved-model-connection','check-model-connection']){
  assert.ok(models.includes('id="'+id+'"'));
  assert.ok(!settings.includes('id="'+id+'"'));
 }
 assert.match(html,/data-panel-toggle="models" aria-controls="panel-models"/);
 assert.match(html,/id="status-model"[^>]*aria-controls="panel-models"/);
});
