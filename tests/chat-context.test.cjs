'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const {createProjectConversation,splitDeploymentReply,projectSourceResume}=require('../cmd/drydock/web/chat-context.js');
test('same project carries turns through target and planning changes',()=>{
 const c=createProjectConversation();
 const before=c.select('owner/Example');
 c.remember(before,'Use the existing server','We will keep it.');
 assert.equal(c.select('owner/example'),before);
 assert.deepEqual(c.messages('What should Jenkins build?').map(x=>x.content),
  ['Use the existing server','We will keep it.','What should Jenkins build?']);
});
test('switches and late results never leak into a different project',()=>{
 const c=createProjectConversation();
 const old=c.select('zip:digest','project-1');
 c.remember(old,'Only this project knows this','Understood.');
 c.select('zip:digest','project-2');
 c.remember(old,'Stale request','Stale response');
 assert.deepEqual(c.messages('What now?'),[{role:'user',content:'What now?'}]);
 c.select('zip:digest','project-1');
 assert.equal(c.messages('What now?').length,1);
});
test('workspace reset invalidates old responses even when reopening the same repo',()=>{
 const c=createProjectConversation();
 const before=c.select('owner/repo');
 c.clear();c.select('owner/repo');
 c.remember(before,'old question','old answer');
 assert.equal(c.messages('current').length,1);
});
test('the conversational window is bounded',()=>{
 const c=createProjectConversation();
 const e=c.select('owner/repo');
 for(let i=0;i<8;i++)c.remember(e,'question '+i,'x'.repeat(1200));
 const m=c.messages('now');
 assert.equal(m.length,7);
 assert.equal(m[0].content,'question 5');
 assert.equal(m[1].content.length,900);
});

test('highlights known SSH and project facts without turning model text into markup',()=>{
 const {chatEmphasisParts}=require('../cmd/drydock/web/chat-context.js');
 const parts=chatEmphasisParts('Use ubuntu@192.0.2.33 for KomicKart. Confirm the SSH username. <i>other</i>.',['ubuntu','192.0.2.33','KomicKart','SSH username']);
 assert.deepEqual(parts.filter(x=>x.strong).map(x=>x.text),['ubuntu','192.0.2.33','KomicKart','SSH username']);
 assert.ok(parts.some(x=>!x.strong&&x.text.includes('<i>other</i>')));
 assert.equal(chatEmphasisParts('192x0x2x33',['192.0.2.33']).some(x=>x.strong),false);
});

test('reveals a setup control above the composer without scrolling visible controls',()=>{
 const {chatRevealOffset}=require('../cmd/drydock/web/chat-context.js');
 const viewport={top:20,bottom:420};
 assert.equal(chatRevealOffset({top:390,bottom:448},viewport),38);
 assert.equal(chatRevealOffset({top:5,bottom:45},viewport),-25);
 assert.equal(chatRevealOffset({top:60,bottom:120},viewport),0);
});

test('closing decision question is separated without rendering model markup',()=>{
 for(const [input,body,question] of [
  ['I reviewed settings.py.\nNext question: What hostname should we use?','I reviewed settings.py.','What hostname should we use?'],
  ['The server passed the check. **Should we reuse it?**','The server passed the check.','Should we reuse it?'],
  ['Should we use this server?','','Should we use this server?'],
  ['No commands ran.','No commands ran.','']
 ]){
  assert.equal(splitDeploymentReply(input).body,body);
  assert.equal(splitDeploymentReply(input).question,question);
 }
});

test('after checking a target only an empty workspace needs a source URL',()=>{
 assert.equal(projectSourceResume('',false),'choose');
 assert.equal(projectSourceResume('Dibae101/KomicKart',false),'refresh');
 assert.equal(projectSourceResume('Dibae101/KomicKart',true),'continue');
 assert.equal(projectSourceResume('zip:'+'a'.repeat(64),true),'continue');
 assert.equal(projectSourceResume('https://other-site.test/x',false),'choose');
});
