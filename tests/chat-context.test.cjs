'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const {createProjectConversation,splitDeploymentReply,projectSourceResume,planningReplyAnswer,wantsPlanningOptions}=require('../cmd/drydock/web/chat-context.js');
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

test('the reported SQLite and Jenkins answers are explicit and separate',()=>{
 assert.deepEqual(planningReplyAnswer('keep sqlite'),{database:'sqlite'});
 assert.deepEqual(planningReplyAnswer('run jenkins in the linux server we connected'),{'jenkins-host':'same-server'});
 assert.deepEqual(planningReplyAnswer('in the server','jenkins-host'),{'jenkins-host':'same-server'});
 assert.equal(planningReplyAnswer('in the server','database'),null);
 assert.deepEqual(planningReplyAnswer('use anonymous HTTPS','jenkins-checkout'),{'jenkins-checkout':'public'});
 assert.equal(planningReplyAnswer('GitHub App or deploy key?','jenkins-checkout'),null);
 assert.equal(planningReplyAnswer('what are my options','jenkins-host'),null);
 assert.equal(wantsPlanningOptions('what are my options'),true);
 assert.equal(wantsPlanningOptions('give me options'),true);
});
test('an unanswered question cannot bleed into a second project or decision',()=>{
 const chat=createProjectConversation(), a=chat.select('owner/one');
 chat.ask(a,'jenkins-host','Where does Jenkins run?');
 assert.equal(chat.question('jenkins-host'),'Where does Jenkins run?');
 assert.equal(chat.question('jenkins-checkout'),'');
 chat.select('owner/two');chat.ask(a,'jenkins-host','Late reply?');
 assert.equal(chat.question('jenkins-host'),'');
});

test('expanding a pending reply follows the bottom but does not move an older reader',()=>{
 const {chatAtEnd,followChatEnd}=require('../cmd/drydock/web/chat-context.js');
 const pane={scrollTop:620,clientHeight:380,scrollHeight:1000};
 const follow=chatAtEnd(pane);
 pane.scrollHeight=1160;
 followChatEnd(pane,follow);
 assert.equal(pane.scrollTop,1160);
 pane.scrollTop=270;
 const reading=chatAtEnd(pane);
 pane.scrollHeight=1300;
 followChatEnd(pane,reading);
 assert.equal(pane.scrollTop,270);
});

test('previous chat step buttons stay visible but cannot become actionable again',()=>{
 const {createChatStepControls}=require('../cmd/drydock/web/chat-context.js');
 const controls=createChatStepControls();
 const old={}, current={}, prior={dataset:{}}, same={dataset:{}}, next={dataset:{}};
 controls.stamp(old);
 controls.add(old,prior);
 controls.add(old,same);
 assert.equal(prior.disabled,undefined);
 controls.stamp(current);
 controls.add(current,next);
 assert.equal(prior.disabled,true);
 assert.equal(same.dataset.completedStep,'true');
 assert.equal(next.disabled,undefined);
 const late={dataset:{}};
 controls.add(old,late);
 assert.equal(late.disabled,true);
 assert.equal(next.disabled,undefined);
 controls.advance();
 assert.equal(next.disabled,true);
 const lateAfterAnswer={dataset:{}};
 controls.add(current,lateAfterAnswer);
 assert.equal(lateAfterAnswer.disabled,true);
 const fresh={}, enabled={dataset:{}};
 controls.stamp(fresh);
 controls.add(fresh,enabled);
 assert.equal(enabled.disabled,undefined);
});

test('BTW and guided clarifications stay out of the deployment interview',()=>{
 const {sideChatIntent}=require('../cmd/drydock/web/chat-context.js');
 assert.deepEqual(sideChatIntent('BTW: Why Java 17?'),{message:'Why Java 17?'});
 assert.deepEqual(sideChatIntent('/btw'),{message:''});
 assert.deepEqual(sideChatIntent('What is Maven?',true),{message:'What is Maven?'});
 assert.equal(sideChatIntent('What is Maven?',false),null);
 assert.equal(sideChatIntent('Java 17',true),null);
 assert.equal(sideChatIntent('MySQL',true),null);
});

test('review-only environment references do not hide literal credentials',()=>{
 const {draftCredentialText}=require('../cmd/drydock/web/chat-context.js');
 const guard=/(?:token|password)\s*[:=]\s*\S+/i;
 for(const valid of ['MYSQL_PASSWORD: ${MYSQL_PASSWORD}','MYSQL_PASSWORD: "${MYSQL_PASSWORD}"'])
  assert.equal(guard.test(draftCredentialText(valid,guard)),false,valid);
 for(const invalid of ['MYSQL_PASSWORD: demo','MYSQL_PASSWORD: ${MYSQL_PASSWORD:-demo}','MYSQL_PASSWORD: ${MYSQL_PASSWORD} trailing','MYSQL_PASSWORD: ${MYSQL_PASSWORD}\nTOKEN: demo'])
  assert.equal(guard.test(draftCredentialText(invalid,guard)),true,invalid);
});

test('expanded chat regions reveal the complete reply when it fits and the active section otherwise',()=>{
 const {chatRevealRegionOffset}=require('../cmd/drydock/web/chat-context.js');
 const viewport={top:20,bottom:420};
 assert.equal(chatRevealRegionOffset({top:180,bottom:560},{top:250,bottom:410},viewport,10),150);
 assert.equal(chatRevealRegionOffset({top:10,bottom:900},{top:330,bottom:510},viewport,10),100);
 assert.equal(chatRevealRegionOffset({top:10,bottom:900},{top:300,bottom:820},viewport,10),270);
 assert.equal(chatRevealRegionOffset({top:40,bottom:400},{top:180,bottom:250},viewport,10),0);
});

test('model-offered replies are exact, scoped and cannot carry into another project or question',()=>{
 const {createProjectConversation}=require('../cmd/drydock/web/chat-context.js');
 const c=createProjectConversation(), epoch=c.select('owner/service');
 c.offer(epoch,'phase1',['Use a private database','Managed database']);
 assert.equal(c.offered('phase1','Use a private database'),true);
 assert.equal(c.offered('phase1','Use a private database and deploy'),false);
 assert.equal(c.offered('phase2','Use a private database'),false);
 c.select('owner/other');
 assert.equal(c.offered('phase1','Use a private database'),false);
 c.offer(epoch,'phase1',['Use a private database']);
 assert.equal(c.offered('phase1','Use a private database'),false);
});

test('chat formats literal Markdown emphasis safely without modifying code spans',()=>{
 const {chatMarkdownParts}=require('../cmd/drydock/web/chat-context.js');
 const parts=chatMarkdownParts('- **Reuse the server as-is:** Keep it.\n- **Terraform:** Optional. `**literal**` <img onerror=bad>',[]);
 assert.deepEqual(parts.filter(x=>x.markdown).map(x=>x.text),['Reuse the server as-is:','Terraform:']);
 assert.equal(parts.find(x=>x.code).text,'**literal**');
 assert.ok(parts.some(x=>!x.strong&&!x.code&&x.text.includes('<img onerror=bad>')));
 assert.equal(chatMarkdownParts('**incomplete',[])[0].text,'**incomplete');
});

test('a clear reuse choice or a scoped yes records only server reuse',()=>{
 const {acceptsServerReuse}=require('../cmd/drydock/web/chat-context.js');
 assert.equal(acceptsServerReuse('reuse server as it is'),true);
 assert.equal(acceptsServerReuse('yes','Do you want to confirm reusing the existing server as-is?'),true);
 assert.equal(acceptsServerReuse('yes','Reuse the verified server as-is?'),true);
 assert.equal(acceptsServerReuse('yes','Reuse the server or create a new one?'),false);
 assert.equal(acceptsServerReuse('yes','Install Docker?'),false);
 assert.equal(acceptsServerReuse('no','Reuse the verified server as-is?'),false);
});

test('server reuse is recorded before guided planning hands the message back to the model',()=>{
 const source=require('node:fs').readFileSync('cmd/drydock/web/conversation.js','utf8');
 const choice=source.indexOf('acceptServerReuseChoice?.(msg)');
 const guided=source.indexOf("if(interview?.phase==='prepare'");
 assert.ok(choice>=0&&guided>choice);
});
