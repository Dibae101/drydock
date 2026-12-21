'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const {createProjectConversation}=require('../cmd/drydock/web/chat-context.js');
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
