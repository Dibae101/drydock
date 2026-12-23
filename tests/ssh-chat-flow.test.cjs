'use strict';
// Exercise the actual asynchronous chat functions, not just the intent parser.
const test=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
const vm=require('node:vm');
const web=path.join(__dirname,'../cmd/drydock/web');
const source=fs.readFileSync(path.join(web,'conversation.js'),'utf8');
const intent=fs.readFileSync(path.join(web,'target-intent.js'),'utf8');
const flow=source.slice(source.indexOf('function resetSSHChat(){'),source.indexOf("document.addEventListener('drydock:workspace-reset'"))+
 source.slice(source.indexOf('function sshContextFor('),source.indexOf('function showWorkspaceFromChat('));
function element(tag, own='', classes='', parent=null){
 const e={
  tag,own,classes,parent,children:[],dataset:{},isConnected:true,
  get textContent(){return this.own+this.children.map(n=>n.textContent).join('');},
  set textContent(v){this.own=v;this.children=[];},
  remove(){this.isConnected=false;if(this.parent)this.parent.children=this.parent.children.filter(n=>n!==this);},
  addEventListener(key,fn){this[key]=fn;},scrollIntoView(){},
  querySelector(selector){return this.find(selector)[0]||null;},
  find(selector){
   const [name,desc]=selector.split(' ');
   const match=n=>name.startsWith('.')?n.classes.split(' ').includes(name.slice(1)):n.tag===name;
   const rows=this.children.flatMap(n=>[n,...n.find('*')]);
   const matches=name==='*'?rows:rows.filter(match);
   return desc?matches.flatMap(n=>n.find(desc)):matches;
  }
 };
 if(parent)parent.children.push(e);return e;
}
function harness(post){
 const thread=element('div'), requests=[], prefills=[], guides=[];
 const box=vm.createContext({
  AbortController,thread,scope:'workspace-1',pendingCloud:'',pendingTargetActions:null,sshPromptCard:null,pendingSSHGuidance:null,sshChatDraft:null,
  sshDraftScope(){return box.scope;},activeConversation:()=>1,projectSourceContext:()=>({}),
  projectConversation:{messages:content=>[{role:'user',content}],remember(){}},
  maybeCredential:/^never matches$/,draftProfiles:{},serverNames:{server:'Linux server'},
  localPost(endpoint,body,signal){requests.push({endpoint,body,signal});return post(body,signal);},
  add:(tag,value,parent,cls)=>element(tag,value,cls,parent),showMessage(parent,_,text){const card=element('article','','',parent);element('p',text,'message-text',card);return card;},
  renderDecisionReply(node,reply){node.textContent=reply;},highlightDeploymentReply(){},
  labelModelReply(card){card.dataset.origin='model';},
  window:{drydockSSHChat:{clear(){},prefill(target,d){prefills.push([target,d.host,d.user]);},show(_node,target,d){guides.push([target,d.host,d.user]);}}}
 });
 vm.runInContext(intent+'\n'+flow,box);
 const ask=(draft,opts={})=>{
  box.sshChatDraft={scope:box.scope,target:'server',...draft};
  return box.presentSSHChat(opts);
 };
 return {box,ask,thread,requests,prefills,guides,last:()=>thread.children.at(-1)};
}
const answer=(reply)=>Promise.resolve({reply});
test('IP-first and username-first call the model with an abort signal and only the known SSH field',async()=>{
 for(const [draft,reply,known,missing] of [
  [{host:'192.0.2.134'},'What is your SSH username?','host','user'],
  [{user:'ubuntu'},'What is the server address?','user','host']
 ]){
  const t=harness(()=>answer(reply));
  await t.ask(draft,{message:draft[known]});
  assert.equal(t.requests.length,1);
  assert.equal(t.requests[0].body.sshContext[known],true);
  assert.equal(t.requests[0].body.sshContext[missing],false);
  assert.equal(t.requests[0].signal.aborted,false);
  assert.equal(t.last().dataset.origin,'model');
  assert.equal(t.last().find('.ssh-draft-controls').length,1);
 }
});
test('bad model responses and repeated retries leave only one set of controls and a usable next question',async()=>{
 let loops=0;
 const t=harness(()=>++loops%2===1?Promise.reject(Error('offline')):answer('What is your server address and SSH username?'));
 const draft={host:'192.0.2.134'};
 await t.ask(draft);
 const card=t.last();
 for(let i=0;i<3;i++){
  assert.equal(card.find('.ssh-draft-controls').length,1);
  assert.equal(card.find('.deployment-next-question').length,1);
  assert.equal(card.find('.ssh-draft-controls button').length,1);
  assert.match(card.textContent,/What is the SSH username/);
  await t.box.presentSSHChat({existing:card,message:draft.host});
 }
 assert.equal(card.find('.ssh-draft-controls').length,1);
 assert.equal(t.guides.length,0);
});
test('model outage does not block the complete guide or start an SSH check',async()=>{
 const t=harness(()=>Promise.reject(Error('offline')));
 await t.ask({host:'192.0.2.134',user:'ubuntu'});
 assert.equal(t.requests.length,1);
 assert.equal(t.requests[0].endpoint,'/api/conversation');
 assert.deepEqual(t.guides,[['server','192.0.2.134','ubuntu']]);
 assert.equal(t.last().find('.ssh-draft-controls button').length,0);
 assert.match(t.last().textContent,/verify the host fingerprint/);
});
test('correcting the address aborts the previous reply and prevents late prefill',async()=>{
 let old;
 const t=harness((body)=>body.sshContext.hostValue==='192.0.2.134'?
  new Promise(resolve=>{old=resolve;}):answer('What is your SSH username?'));
 const first=t.ask({host:'192.0.2.134'});
 await t.ask({host:'192.0.2.135'});
 assert.equal(t.requests[0].signal.aborted,true);
 old({reply:'What is your SSH username?'});
 await first;
 assert.deepEqual(t.prefills,[['server','192.0.2.135',undefined]]);
 assert.equal(t.thread.children.length,1);
});
test('project reset interrupts a pending SSH turn and rejects its late response',async()=>{
 let old;
 const t=harness(()=>new Promise(resolve=>{old=resolve;}));
 const pending=t.ask({host:'192.0.2.134'});
 t.box.scope='workspace-2';
 t.box.resetSSHChat();
 assert.equal(t.thread.children.length,0);
 assert.equal(t.requests[0].signal.aborted,true);
 old({reply:'What is your SSH username?'});
 await pending;
 assert.equal(t.prefills.length,0);
 assert.equal(t.guides.length,0);
});

test('complete destination opens its SSH card immediately, before guidance returns',async()=>{
 let complete;
 const t=harness(()=>new Promise(resolve=>{complete=resolve;}));
 const work=t.ask({host:'192.0.2.75',user:'ubuntu'});
 assert.deepEqual(t.guides,[['server','192.0.2.75','ubuntu']]);
 complete({reply:'Use the card to verify the host fingerprint.'});
 await work;
 assert.equal(t.guides.length,1);
});
