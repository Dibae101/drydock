'use strict';
const test=require('node:test');
const assert=require('node:assert/strict');
const vm=require('node:vm');
const fs=require('node:fs');
const {followChatEnd}=require('../cmd/drydock/web/chat-context.js');
const source=fs.readFileSync('cmd/drydock/web/conversation.js','utf8');
test('model suggestions are readable text without auto-send or command controls',()=>{
 const start=source.indexOf('function renderModelSuggestions('), children=[];
 const card={querySelector:()=>null};
 const ctx={card,maybeCredential:/password/i,add:(tag,text,parent,classes)=>{children.push({tag,text,parent,classes});}};
 vm.runInNewContext(source.slice(start,source.indexOf('function suggestTargets(',start))+"\nrenderModelSuggestions(card,['Use Docker Compose','Use Kubernetes','password']);",ctx);
 assert.deepEqual(children.map(({tag,text})=>[tag,text]),[['p','Options: Use Docker Compose · Use Kubernetes']]);
});

test('model-led options wait for an explicit click and emit just one planning answer',()=>{
 const start=source.indexOf('function renderModelSuggestions('), nodes=[], sent=[];
 const thread={scrollTop:250,scrollHeight:1100};
 const card={querySelector:()=>null,closest:()=>thread};
 const ctx={card,thread,followChatEnd,maybeCredential:/password/i,add:(tag,text)=>{
  const node={tag,text,click:null,addEventListener(_type,fn){this.click=fn;}};
  nodes.push(node);return node;
 }, answer:v=>{assert.equal(thread.scrollTop,1100);sent.push(v);}};
 vm.runInNewContext(source.slice(start,source.indexOf('function suggestTargets(',start))+"\nrenderModelSuggestions(card,['MySQL','External database','password'],answer);",ctx);
 assert.deepEqual(sent,[]);
 const choices=nodes.filter(n=>n.tag==='button');
 assert.deepEqual(choices.map(n=>n.text),['MySQL','External database']);
 choices[0].click();choices[1].click();choices[0].click();
 assert.deepEqual(sent,['MySQL']);
});

test('successful reviewed source shows the model question and choices without parallel Drydock actions',()=>{
 const review=source.slice(source.indexOf('async function reviewGitHubSource'),source.indexOf('async function scanRepo'));
 assert.match(review,/What to confirm/);
 assert.match(review,/renderModelSuggestions\(reportCard,report.Summary\?\.options/);
 assert.doesNotMatch(review,/Draft with agent|Plan deployment|Choose a deployment target|addStaticCheck/);
});
