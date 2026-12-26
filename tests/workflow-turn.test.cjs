const {test}=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const web='../cmd/drydock/web/';
const {settingGuide,testSetting,lineDiff,suggestedChanges,settingText}=require(web+'workflow-turn.js');
const {sshDetails}=require(web+'workflow-servers.js');
const {serviceSummary,serviceAge}=require(web+'workflow-service.js');
const {workflowSourceLink,workflowSameRepo,workflowIntent}=require(web+'workflow-chat.js');

test('a pasted server line fills the connection form and other text does not',()=>{
 for(const [text,want] of [
  ['ubuntu@203.0.113.10 /Users/me/Downloads/a.pem',['203.0.113.10','ubuntu',0,'/Users/me/Downloads/a.pem']],
  ['server to test with 203.0.113.10 user ubuntu and pem file in ~/a.pem',['203.0.113.10','ubuntu',0,'~/a.pem']],
  ['ssh -i "~/My Keys/a.pem" -p 2222 deploy@ec2-1-2-3-4.compute-1.amazonaws.com',['ec2-1-2-3-4.compute-1.amazonaws.com','deploy',2222,'~/My Keys/a.pem']],
  ['ubuntu@10.0.0.4',['10.0.0.4','ubuntu',0,'']]
 ]){const d=sshDetails(text);assert.deepEqual([d.host,d.user,d.port,d.key],want,text);}
 for(const text of ['git@github.com:o/r.git','is my server up?','deploy https://github.com/a/b','what is 1.2.3.4?','email me at x@example.com please','connect to my server','deploy /Users/me/app'])assert.equal(sshDetails(text),null,text);
});
test('source links are found inside ordinary requests',()=>{
 for(const [text,want] of [
  ['deploy https://github.com/a/b please.','https://github.com/a/b'],
  ['https://github.com/a/b/tree/main/web','https://github.com/a/b/tree/main/web'],
  ['use git@example.com:team/app.git','git@example.com:team/app.git'],
  ['https://gitlab.com/group/sub/app','https://gitlab.com/group/sub/app'],
  ['deploy /Users/me/My App','/Users/me/My App'],
  ['what does /etc/passwd do','' ],['see https://example.com/docs','']
 ])assert.equal(workflowSourceLink(text),want,text);
 assert.ok(workflowSameRepo('git@github.com:A/b.git','https://github.com/a/b'));
 assert.ok(!workflowSameRepo('https://github.com/a/c','https://github.com/a/b'));
});
test('questions about the running app and private values open their cards',()=>{
 for(const q of ['Is my app healthy?','show app logs','restart my app','set up alerts','roll back'])assert.equal(workflowIntent(q)?.view,'service',q);
 for(const q of ['open secret values','add env vars'])assert.equal(workflowIntent(q)?.view,'secrets',q);
 // A change is only opened for review, never run from words.
 assert.deepEqual(Object.keys(workflowIntent('restart my app')),['view']);
});
test('settings explain themselves and test values are harmless',()=>{
 assert.match(settingGuide('EMAIL_HOST')[1],/mail server/i);
 assert.equal(settingGuide('SECRET_KEY')[2],'generate');
 const random=()=>'r'.repeat(48);
 assert.equal(testSetting({Name:'SECRET_KEY'},random).length,48);
 assert.equal(testSetting({Name:'TLS',Type:'yes or no'},random),'False');
 assert.equal(testSetting({Name:'EMAIL_HOST'},random),'localhost');
});
test('a suggestion shows only what changes',()=>{
 assert.deepEqual(suggestedChanges({Port:0,Env:null,Volumes:[]},{Port:8080,Env:{},Volumes:null}).filter(c=>c.key!=='Env').map(c=>c.key),['Port']);
 assert.equal(settingText(['a','b']),'a, b');
 assert.deepEqual(lineDiff('a\nb\nc','a\nx\nc').map(l=>l.join('')),[' a','+x','-b',' c'].sort((p,q)=>0));
});
test('service state is described from evidence',()=>{
 assert.deepEqual(serviceSummary({State:'running',Healthy:true}),['Healthy','good']);
 assert.equal(serviceSummary({State:'running',Healthy:false})[1],'bad');
 assert.equal(serviceSummary({State:'missing'})[1],'bad');
 assert.equal(serviceAge('2026-01-01T00:00:00Z',Date.parse('2026-01-01T03:00:00Z')),'3 hours');
});
test('private values never enter chat requests or browser storage',()=>{
 const turn=fs.readFileSync(require.resolve(web+'workflow-turn.js'),'utf8');
 assert.match(turn,/'X-Drydock-Credential-Card':'1'/);
 for(const line of turn.split('\n').filter(l=>/localStorage|sessionStorage/.test(l)))assert.match(line,/drydock\.private\./);
 assert.doesNotMatch(turn,/send\([^)]*\.value/);
});
