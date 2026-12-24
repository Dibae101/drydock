'use strict';
const fs=require('node:fs');
const vm=require('node:vm');
const {test}=require('node:test');
const assert=require('node:assert/strict');
const script=fs.readFileSync('cmd/drydock/web/conversation.js','utf8');
const source=script.slice(script.indexOf('const modelChatUsage='),script.indexOf('function labelModelReply('));
function setup(storage=new Map()){
 const parts={},nodes=[];
 const card={querySelector:()=>nodes.at(-1)};
 const box={
  document:{getElementById:id=>parts[id]||=( {textContent:''})},
  localStorage:{getItem:key=>storage.get(key),setItem:(k,v)=>storage.set(k,v)},
  add:(tag,label,parent,cls)=>{const el={tag,label,parent,cls,remove(){nodes.pop();}};nodes.push(el);return el;}
 };
 vm.createContext(box);
 const usage=vm.runInContext(source+'\nmodelChatUsage',box);
 return {usage,parts,nodes,card,storage};
}
test('adds model latency, exact token counts, and persisted reported totals',()=>{
 const h=setup();
 const one={elapsedMs:8425,tokens:{input:20,output:5,total:25}};
 const two={elapsedMs:612,tokens:{input:3,output:2,total:5}};
 h.usage.record(one);h.usage.render(h.card,one);
 assert.equal(h.nodes.at(-1).label,'8.4 s · 20 input · 5 output · 25 total');
 h.usage.record(two);
 const reopened=setup(h.storage);
 reopened.usage.updateView();
 assert.equal(reopened.parts['model-chat-usage'].textContent,'23 input · 7 output · 30 total');
 assert.match(reopened.parts['model-chat-usage-note'].textContent,/612 ms/);
});
test('missing usage shows actual timing and does not masquerade as zero tokens',()=>{
 const h=setup();
 h.usage.record({elapsedMs:80});
 h.usage.render(h.card,{elapsedMs:80});
 assert.equal(h.nodes.at(-1).label,'80 ms · token usage not reported');
 assert.match(h.parts['model-chat-usage'].textContent,/not reported/);
 assert.match(h.parts['model-chat-usage-note'].textContent,/1 reply lacks complete usage/);
 h.usage.render(h.card,{elapsedMs:1000,tokens:{output:3}});
 assert.equal(h.nodes.length,1);
 assert.equal(h.nodes.at(-1).label,'1.0 s · 3 output');
});
