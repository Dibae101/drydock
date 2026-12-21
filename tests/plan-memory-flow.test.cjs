
'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const vm=require('node:vm');
const {planningReplyAnswer,sshSetupTurn,draftChatRequest}=require('../cmd/drydock/web/chat-context.js');
const intent=fs.readFileSync(require.resolve('../cmd/drydock/web/target-intent.js'),'utf8');
const deploymentRecipeTasks=vm.runInNewContext(intent+'\ndeploymentRecipeTasks;');
const pipeline=fs.readFileSync(require.resolve('../cmd/drydock/web/pipeline.js'),'utf8');
function plan(store=new Map(),key='verified-profile/komickart'){
 const project={repo:'Dibae101/KomicKart',repoFresh:true,probe:{reachable:true},target:'server',facts:{Signals:['Django entry point (manage.py)']}};
 const writes=[];
 const context=vm.createContext({
  serverDraftKey:key,project,pendingCloud:'',targetNeedsReview:()=>false,maybeCredential:/nevermatches/,archiveID:/^zip:/,
  localStorage:{getItem:k=>store.get(k)||null,setItem:(k,v)=>store.set(k,v)},
  planningReplyAnswer,deploymentRecipeTasks,thread:{},showMessage(){},render(){},writeGuide(){},Event,document:{dispatchEvent(){}},
  lane:{deployment:{busy:false}}, targetForm:{querySelector:()=>({disabled:false})},canWriteServerDrafts:()=>true,
  visibleServerDrafts:()=>new Map(writes),pendingDeploymentGuidance:null,
  currentRepoReview:()=>({}),projectSourceContext:()=>({}),chatContext:()=>({memory:{decisions:{}}}),
 });
 const src=pipeline.slice(pipeline.indexOf(' const textByStep='),pipeline.indexOf(' function composeDeployment('));
 vm.runInContext(src,context);
 const flow=vm.runInContext('({planKey, savePlan, writeSequence, acceptPlanningAnswer, decisionFocus, planChoices, planFacts, sequence})',context);
 return {...flow,focus:()=>flow.decisionFocus(flow.planKey(),flow.planChoices(flow.planKey()))};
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
