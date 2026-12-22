
'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const vm=require('node:vm');
const {planningReplyAnswer,sshSetupTurn,draftChatRequest}=require('../cmd/drydock/web/chat-context.js');
const intent=fs.readFileSync(require.resolve('../cmd/drydock/web/target-intent.js'),'utf8');
const deploymentRecipeTasks=vm.runInNewContext(intent+'\ndeploymentRecipeTasks;');
const pipeline=fs.readFileSync(require.resolve('../cmd/drydock/web/pipeline.js'),'utf8');
function plan(store=new Map(),key='verified-profile/komickart',profile=null){
 const project={repo:'Dibae101/KomicKart',repoFresh:true,probe:{reachable:true},target:'server',facts:{Signals:profile?['Java / Maven manifest']:['Django entry point (manage.py)']}};
 const writes=new Map();let redraws=0;
 const context=vm.createContext({
  serverDraftKey:key,project,planningSourceRevision:()=>project.facts.Revision||'',projectSourceLabel:()=>project.repo,targetNames:{server:'Linux server'},pendingCloud:'',targetNeedsReview:()=>false,maybeCredential:/password\s*:/i,archiveID:/^zip:/,
  localStorage:{getItem:k=>store.get(k)||null,setItem:(k,v)=>store.set(k,v)},
  guidedDeploymentProfile:()=>profile,planningReplyAnswer,deploymentRecipeTasks,thread:{},showMessage(){},render(){},writeGuide(){redraws++;},Event,document:{dispatchEvent(){}},
  lane:{deployment:{busy:false}}, targetForm:{querySelector:()=>({disabled:false})},canWriteServerDrafts:()=>true,
  visibleServerDrafts:()=>writes,pendingDeploymentGuidance:null,
  currentRepoReview:()=>({}),projectSourceContext:()=>({}),chatContext:()=>({memory:{decisions:{}}}),
 });
 const src=pipeline.slice(pipeline.indexOf(' const textByStep='),pipeline.indexOf(' function composeDeployment('));
 const section=(start,end)=>pipeline.slice(pipeline.indexOf(start),pipeline.indexOf(end));
 vm.runInContext(src+section(' function draftArtifacts(', ' const draftsReady=')+
  section(' function modelMemoryBrief(', ' function chatContext('),context);
 const flow=vm.runInContext('({planKey, savePlan, writeSequence, acceptPlanningAnswer, offerPlanningAnswer, recordModelTask, modelTaskNodes, decisionCandidates, decisionFocus, planChoices, planFacts, sequence, savedPlanningQuestion, rememberPlanningQuestion, modelMemoryBrief, draftPlanSignature,captureTaskAnswer,saveTaskAnswer})',context);
 return {...flow,project,writes,redraws:()=>redraws,focus:()=>flow.decisionFocus(flow.planKey(),flow.planChoices(flow.planKey()))};
}
test('the KomicKart replay records each answer and resumes the next decision after reload',()=>{
 const store=new Map(), p=plan(store), key=p.planKey();
 p.savePlan(key,{infrastructure:'opentofu',build:'jenkins',delivery:'docker'});p.writeSequence(key);
 for(const [input,before,after] of [
  ['keep sqlite','database','jenkins-host'],['in the server','jenkins-host','jenkins-checkout'],
  ['yes use anonymous for now','jenkins-checkout','django-host'],
  ['servers public IP is fine for now','django-host','django-debug'],
  ['yes do it','django-debug','django-secret'],['read from env variable','django-secret','']
 ]){
  assert.equal(p.focus(),before);
  assert.equal(p.acceptPlanningAnswer(input),true,input);
  assert.equal(p.focus(),after);
  assert.equal(plan(store).focus(),after);
 }
 const restored=plan(store);
 assert.deepEqual({...restored.planFacts(key)},{database:'sqlite','jenkins-host':'same-server','jenkins-checkout':'public','django-host':'server-ip','django-debug':'off','django-secret':'environment'});
 assert.deepEqual({...plan(store,'other-profile/komickart').planFacts(key+'-other')},{});
 assert.equal(restored.acceptPlanningAnswer('yes use anonymous HTTPS and continue'),true);
 assert.equal(restored.focus(),'');
 assert.equal(restored.acceptPlanningAnswer('okay next?'),false);
});
test('the pasted wording records public checkout and same-server settings',()=>{
 const p=plan(), key=p.planKey();
 p.savePlan(key,{infrastructure:'opentofu',build:'jenkins',delivery:'docker'});p.writeSequence(key);
 assert.equal(p.acceptPlanningAnswer('keep sqlite'),true);
 assert.equal(p.acceptPlanningAnswer('in the server'),true);
 assert.equal(p.acceptPlanningAnswer('main branch'),false);
 assert.equal(p.acceptPlanningAnswer('what do you mean by that? How should Jenkins check out the repository?'),false);
 assert.equal(p.acceptPlanningAnswer('https repo and its public'),true);
 assert.equal(p.focus(),'django-host');
 assert.equal(p.acceptPlanningAnswer('allow server IP address I have earlier and we are deploying jenkins and application on same machine'),true);
 assert.equal(p.focus(),'django-debug');
 assert.equal(p.acceptPlanningAnswer('anonymous HTTP for jenkins checkout'),true);
 assert.equal(p.focus(),'django-debug');
 assert.equal(p.planFacts(key)['jenkins-checkout'],'public');
 assert.equal(p.planFacts(key)['jenkins-host'],'same-server');
 assert.equal(p.planFacts(key)['django-host'],'server-ip');
 assert.equal(p.acceptPlanningAnswer('trusted checkout',{key,field:'jenkins-checkout',value:'https'}),false);
 assert.equal(p.acceptPlanningAnswer('only production settings',{key,field:'django-debug',value:'off'}),true);
 assert.equal(p.focus(),'django-secret');
});
test('mentioning the verified server in app settings does not reopen SSH',()=>{
 for(const text of ['servers public IP is fine for now','use server IP','what is the server public IP','use the server we have connected'])
  assert.equal(sshSetupTurn(text,true,false),false,text);
 assert.equal(sshSetupTurn('ubuntu@192.0.2.1',true,false),true);
 assert.equal(sshSetupTurn('192.0.2.1',false,false),true);
 assert.deepEqual(planningReplyAnswer('use app.example.test','django-host'),{'django-host':'domain:app.example.test'});
 assert.equal(planningReplyAnswer('use app.example.test or test.example.test','django-host'),null);
});
test('chat recognizes draft requests but not advice or existing-file handoffs',()=>{
 for(const input of ['Prepare next draft','Generate a Jenkinsfile','work on your own you are supposed to help me create those and put it in deployment files','please draft the deployment files'])
  assert.equal(draftChatRequest(input),true,input);
 for(const input of ['How do I draft a Jenkinsfile?','don’t create a Jenkinsfile','review the existing Jenkinsfile','deploy the application'])
  assert.equal(draftChatRequest(input),false,input);
});

test('the durable brief links a model question to the accepted answer and tracks the next step',()=>{
 const store=new Map(), p=plan(store), key=p.planKey();
 p.savePlan(key,{infrastructure:'opentofu',build:'jenkins',delivery:'docker'});p.writeSequence(key);
 const scope=JSON.stringify([key,'database']);
 assert.equal(p.rememberPlanningQuestion(scope,'Keep the existing SQLite database?','The initial source review found SQLite.'),true);
 assert.equal(plan(store).savedPlanningQuestion(key,'database'),'Keep the existing SQLite database?');
 assert.equal(p.acceptPlanningAnswer('keep SQLite'),true);
 assert.equal(p.savedPlanningQuestion(key,'database'),'');
 assert.equal(p.rememberPlanningQuestion(scope,'This old database response arrived late?'),false);
 const restored=plan(store);
 const brief=restored.modelMemoryBrief(key,restored.planChoices(key),restored.focus());
 assert.match(brief,/Drydock asked: "Keep the existing SQLite database\?"/);
 assert.match(brief,/Prior model guidance, not verified/);
 assert.match(brief,/User answered: "keep SQLite"/);
 assert.match(brief,/Open decision: Jenkins location/);
 assert.match(brief,/Pending: Prepare the Jenkins pipeline/);
 assert.match(brief,/Draft not saved: Jenkins build and test/);
 const other=plan(store,'different-verified-profile/komickart');
 assert.doesNotMatch(other.modelMemoryBrief(other.planKey()),/Keep the existing SQLite database/);
 assert.equal(p.rememberPlanningQuestion(JSON.stringify([key,'jenkins-host']),'password: bad-sample?'),false);
});

test('saving a file changes the memory but does not invalidate the next draft action',()=>{
 const p=plan(), key=p.planKey();
 p.project.facts.Revision='1'.repeat(40);
 p.savePlan(key,{infrastructure:'existing',build:'github-actions',delivery:'docker'});
 p.writeSequence(key,['app','delivery-docker','build-github-actions','review']);
 const before=p.draftPlanSignature();
 const brief=()=>p.modelMemoryBrief(key,p.planChoices(key),p.focus());
 assert.match(brief(),/Draft not saved: Dockerfile/);
 p.writes.set('deploy/Dockerfile','test draft');
 assert.match(brief(),/Saved local draft: Dockerfile/);
 assert.equal(before,p.draftPlanSignature());
 p.savePlan(key,{infrastructure:'existing',build:'jenkins',delivery:'docker'});
 assert.notEqual(before,p.draftPlanSignature());
});
test('a changed source revision invalidates old reviews without forgetting confirmed answers',()=>{
 const store=new Map(), p=plan(store), key=p.planKey();
 p.project.facts.Revision='1'.repeat(40);
 p.savePlan(key,{infrastructure:'existing',build:'jenkins',delivery:'docker'});
 p.writeSequence(key,['app'],{}, {database:'sqlite','jenkins-host':'same-server'});
 assert.equal(p.sequence().reviewed.length,1);
 p.project.facts.Revision='';
 assert.equal(p.sequence().reviewed.length,0,'a pinned review needs a verified revision to resume');
 p.project.facts.Revision='2'.repeat(40);
 assert.equal(p.sequence().reviewed.length,0);
 assert.equal(p.planFacts(key).database,'sqlite');
 assert.equal(p.planFacts(key)['jenkins-host'],'same-server');
 assert.equal(p.focus(),'jenkins-checkout');
});

test('saving the active task note refreshes the approval card for the changed plan',()=>{
 const p=plan(), key=p.planKey();
 p.savePlan(key,{infrastructure:'existing',build:'github-actions',delivery:'native'});
 p.writeSequence(key);
 const before=p.draftPlanSignature();
 assert.equal(p.saveTaskAnswer(p.captureTaskAnswer(),'Private rehearsal; test only.'),true);
 assert.notEqual(p.draftPlanSignature(),before);
 assert.equal(p.redraws(),1);
 assert.equal(p.sequence().notes.app,'Private rehearsal; test only.');
});

test('a reviewed Java app gathers runtime and database before tools, one typed choice at a time',()=>{
 const store=new Map(), scope='verified-profile/maven', profile={runtime:'java',database:true};
 const p=plan(store,scope,profile), key=p.planKey();
 p.writeSequence(key);
 assert.equal(p.focus(),'java-runtime');
 for(const invalid of ['MySQL','Should we use Java 17?','Java 17 and MySQL','Java 17 and Docker Compose'])
  assert.equal(p.acceptPlanningAnswer(invalid),false,invalid);
 assert.equal(p.acceptPlanningAnswer('Java 17'),true);
 assert.equal(p.focus(),'database');
 assert.equal(plan(store,scope,profile).focus(),'database');
 assert.equal(p.acceptPlanningAnswer('MySQL'),true);
 assert.equal(p.focus(),'database-location');
 assert.equal(p.acceptPlanningAnswer('MySQL on the verified server'),true);
 assert.equal(p.focus(),'database-mode');
 assert.equal(p.acceptPlanningAnswer('Native database service'),true);
 assert.equal(p.focus(),'infrastructure');
 assert.deepEqual({...p.planFacts(key)},{'java-runtime':'17',database:'mysql','database-location':'same-server','database-mode':'native'});
 p.savePlan(key,{infrastructure:'existing',build:'manual',delivery:'docker'});
 assert.equal(p.focus(),'monitoring');
 p.savePlan(key,{infrastructure:'existing',build:'manual',delivery:'docker',monitoring:'existing'});
 assert.equal(p.focus(),'exposure');
 assert.equal(p.acceptPlanningAnswer('Keep it private'),true);
 assert.equal(p.focus(),'');
 assert.equal(plan(store,scope,profile).planFacts(key).exposure,'private');
});

test('model interpretation of an explicitly offered answer saves without another confirmation',()=>{
 const p=plan(new Map(),'verified-profile/model-interview',{runtime:'java',database:true});
 const key=p.planKey();p.writeSequence(key);
 assert.equal(p.acceptPlanningAnswer('Java 17'),true);
 assert.equal(p.focus(),'database');
 const card={isConnected:true};
 const result=p.offerPlanningAnswer(card,{field:'database',value:'mysql',evidence:'MySQL'},'MySQL',{exactOffered:true});
 assert.equal(result,'accepted');
 assert.equal(p.planFacts(key).database,'mysql');
 assert.equal(p.focus(),'database-location');
 assert.equal(p.offerPlanningAnswer(card,{field:'database',value:'mysql',evidence:'MySQL'},'MySQL',{exactOffered:true}),false);
});

test('model-authored tasks appear in project memory and map with the real answer, and cannot cross scope',()=>{
 const store=new Map(), profile={runtime:'java',database:true};
 const p=plan(store,'guided-scope',profile),key=p.planKey(),rev='1'.repeat(40);
 p.project.facts.Revision=rev;p.writeSequence(key);
 const scope=JSON.stringify([key,'java-runtime']);
 const task={title:'Set the application runtime',feature:'tools'};
 assert.equal(p.recordModelTask(scope,{...task,feature:'shell'},'Which Java version?'),false);
 assert.equal(p.recordModelTask('wrong',task,'Which Java version?'),false);
 assert.equal(p.recordModelTask(scope,task,'Which Java version?'),true);
 let nodes=p.modelTaskNodes(key,p.planChoices(key),p.focus());
 assert.equal(nodes[0].title,task.title);
 assert.equal(nodes[0].status,'next');
 assert.equal(p.acceptPlanningAnswer('Java 17'),true);
 nodes=p.modelTaskNodes(key,p.planChoices(key),p.focus());
 assert.equal(nodes[0].status,'confirmed');
 assert.equal(nodes[0].evidence,'Java 17');
 assert.match(p.modelMemoryBrief(key,p.planChoices(key),p.focus()),/Model task confirmed: Set the application runtime/);
 const other=plan(store,'other-project',profile);other.project.facts.Revision=rev;
 assert.equal(other.modelTaskNodes(other.planKey(),other.planChoices(other.planKey()),'java-runtime').length,0);
 p.project.facts.Revision='2'.repeat(40);
 assert.equal(p.modelTaskNodes(key,p.planChoices(key),'java-runtime').length,0);
});

test('Muse can choose either unresolved setup question but cannot skip to delivery',()=>{
 const p=plan(new Map(),'model-order',{runtime:'java',database:true}),key=p.planKey();
 p.project.facts.Revision='3'.repeat(40);p.writeSequence(key);
 assert.equal(p.decisionCandidates(key,p.planChoices(key)).join(','),'java-runtime,database');
 const scope=JSON.stringify([key,'java-runtime']);
 assert.equal(p.recordModelTask(scope,{title:'Deploy it',feature:'tools',field:'delivery'},'Which delivery?'),false);
 assert.equal(p.recordModelTask(scope,{title:'Review database',feature:'project-files',field:'database'},'Which database engine?'),true);
 assert.equal(p.focus(),'database');
 assert.equal(p.acceptPlanningAnswer('MySQL'),true);
 assert.equal(p.decisionCandidates(key,p.planChoices(key)).join(','),'java-runtime,database-location');
});

test('database deployment mode is distinct from placement and saved by explicit model choice',()=>{
 const p=plan(new Map(),'database-placement',{runtime:'java',database:true}),key=p.planKey();
 p.writeSequence(key);
 assert.ok(p.acceptPlanningAnswer('Java 17'));
 assert.ok(p.acceptPlanningAnswer('MySQL'));
 assert.ok(p.acceptPlanningAnswer('MySQL on the verified server'));
 assert.equal(p.focus(),'database-mode');
 assert.equal(p.offerPlanningAnswer({isConnected:true},{field:'database-mode',value:'native',evidence:'Native database service'},'Native database service',{exactOffered:true}),'accepted');
 assert.equal(p.planFacts(key)['database-mode'],'native');
 assert.equal(p.focus(),'infrastructure');
});
test('basic log and health monitoring remains distinct from existing monitoring',()=>{
 const p=plan(new Map(),'basic-monitoring',{runtime:'java',database:true}),key=p.planKey();
 p.savePlan(key,{infrastructure:'existing',build:'manual',delivery:'docker',monitoring:'basic'});
 assert.equal(p.planChoices(key).monitoring,'basic');
 assert.match(p.modelMemoryBrief(key,p.planChoices(key),p.focus()),/Container logs and health checks/);
 assert.match(deploymentRecipeTasks({monitoring:'basic'},[],true).find(x=>x.id==='monitor-basic').detail,/metrics history, dashboards and alerts are not included/);
});
