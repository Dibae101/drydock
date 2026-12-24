'use strict';
const fs=require('node:fs');
const vm=require('node:vm');
const {test}=require('node:test');
const assert=require('node:assert/strict');
const script=fs.readFileSync('cmd/drydock/web/conversation.js','utf8');
const flow=script.slice(script.indexOf('let pendingDeploymentGuidance='),script.indexOf('async function talk('));
function setup(status,reply=async()=>{throw Error('offline');},workflow,kind='connected',modelLed=false){
 const text={},buttons={},opened=[];
 let requests=0,activated;const questions=[],optionRows=[],displayQuestions=[],pending=[];
 const card={dataset:{},isConnected:true,closest:()=>null,querySelector:selector=>selector==='.message-text'?text:null};
 const context={modelPlanEnabled:()=>modelLed,rememberPendingModelPlanOption:(card,reply,options)=>{
  const option=require('../cmd/drydock/web/chat-context.js').singleAffirmedPlanOption('yes',reply,options);
  if(option)pending.push(option);
 },document:{dispatchEvent(){},addEventListener:(name,fn)=>{if(name==='drydock:model-activated')activated=fn;}},card,project:{target:'server',probe:{reachable:true}},window:{drydockWorkflow:workflow,drydockModelConnection:{
  refreshStatus:async()=>status,openSettings:value=>opened.push(value)
 }},thread:{},AbortController,activeConversation:()=>1,
 add(_tag,label){const el={textContent:label,dataset:{},append(value){this.textContent+=value;},addEventListener(_type,fn){this.click=fn;}};buttons[label]=el;return el;},
 chatAtEnd:()=>false,followChatEnd(){},currentRepoReview:()=>({}),projectSourceContext:()=>({}),
 workflowConversationFields:()=>({}),projectConversation:{messages:()=>[],ask:(_epoch,_scope,question)=>questions.push(question),offer(){}},maybeCredential:/never-match-fixture/,Event,localPost:async()=>{requests++;return reply();},
 splitDeploymentReply:require('../cmd/drydock/web/chat-context.js').splitDeploymentReply,renderDecisionReply:(node,body)=>{node.textContent=body;},paintChatCopy:(node,body)=>{node.textContent=body;},appendDecisionQuestion:(_node,question)=>displayQuestions.push(question),labelModelReply(){},renderModelSuggestions:(_card,options,label='')=>{if(options.length)optionRows.push([options,label]);}
 };
 vm.createContext(context);vm.runInContext(flow,context);
 return {run:()=>vm.runInContext("deploymentGuidance(card,"+JSON.stringify(kind)+",'next')",context),questions,optionRows,displayQuestions,pending,text,buttons,opened,card,activate(){status={ready:true,activeProvider:'openai'};activated({detail:{model:'test-model'}});},requests:()=>requests};
}
test('SSH review does not call the model without an active provider and links to setup',async()=>{
 const h=setup({ready:false});await h.run();
 assert.match(h.text.textContent,/No LLM connected/);assert.equal(h.requests(),0);
 h.buttons['Connect an LLM'].click();assert.deepEqual(h.opened,[true]);
});
test('an active model that needs a check is distinct from a failed guidance reply',async()=>{
 const unverified=setup({ready:false,activeProvider:'openai'});await unverified.run();
 assert.match(unverified.text.textContent,/needs a connection check/);assert.equal(unverified.requests(),0);
 const failed=setup({ready:true,activeProvider:'openai'});await failed.run();
 assert.match(failed.text.textContent,/didn’t respond/);assert.equal(failed.requests(),1);
 assert.equal(failed.buttons['Retry guidance'].hidden,false);
 failed.buttons['Connect an LLM'].click();assert.deepEqual(failed.opened,[false]);
});

test('activating a model announces it and resumes only the current connected review',async()=>{
 const h=setup({ready:false});await h.run();h.activate();
 await new Promise(resolve=>setImmediate(resolve));
 assert.ok(h.buttons['LLM connected · test-model.']);
 assert.equal(h.requests(),1);
 const stale=setup({ready:false});await stale.run();stale.card.isConnected=false;stale.activate();
 await new Promise(resolve=>setImmediate(resolve));
 assert.equal(stale.requests(),0);
});

test('guidance distinguishes timeout from an unusable model reply',async()=>{
 const ready={ready:true,activeProvider:'compatible'};
 const timeout=setup(ready,async()=>{throw Object.assign(Error('timeout'),{status:504,replyWaitSeconds:180});});
 await timeout.run();
 assert.match(timeout.text.textContent,/timed out.*180 seconds/);
 assert.equal(timeout.buttons['Retry guidance'].hidden,false);
 const unusable=setup(ready,async()=>{throw Object.assign(Error('invalid'),{status:502});});
 await unusable.run();
 assert.match(unusable.text.textContent,/didn’t return usable guidance/);
});
test('a valid late reply remains attached when only the workflow display changes',async()=>{
 let notes='before';
 const workflow={chatContext:()=>({scope:'same-plan',phase:'prepare',memory:{decisions:{},note:notes}})};
 const h=setup({ready:true,activeProvider:'compatible'},async()=>{notes='after';return {reply:'Choose a project source next.'};},workflow);
 await h.run();
 assert.match(h.text.textContent,/Choose a project source next/);
});

test('an unbound proposal stays readable but does not become the active planning question',async()=>{
 const status={ready:true,activeProvider:'compatible'};
 const workflow={chatContext:()=>({scope:'fixture-plan',phase:'prepare',focus:'build'})};
 const text='The project is ready for a build decision. What should Jenkins build first?';
 const h=setup(status,async()=>({reply:text,keepPlanningQuestion:true}),workflow,'sequence');
 await h.run();
 assert.equal(h.text.textContent,text);assert.deepEqual(h.questions,[]);
 assert.equal(h.buttons['Retry guidance'].hidden,true);
});
test('a reply with formatted options still registers its one valid question',async()=>{
 const status={ready:true,activeProvider:'compatible'};
 const workflow={chatContext:()=>({scope:'fixture-plan',phase:'prepare',focus:'build'})};
 const text='Build options:\n- Jenkins\n- Existing CI\n**Next question:** Which should build and test the .NET app?';
 const h=setup(status,async()=>({reply:text}),workflow,'sequence');
 await h.run();
 assert.equal(h.text.textContent,text);
 assert.deepEqual(h.questions,['Which should build and test the .NET app?']);
});
test('main Chat only opens Side chat on the explicit side-chat command',()=>{
 assert.match(script,/const side=sideChatIntent\(msg\);/);
});

test('Drydock does not invent choices when the model omits suggestions',async()=>{
 const supported=['GitHub Actions','Jenkins','GitLab CI','Use a manually verified artifact'];
 const workflow={chatContext:()=>({scope:'build',phase:'prepare',focus:'build',eligibleDecisions:['build']}),activeBuildOptionLabels:()=>supported};
 const h=setup({ready:true},async()=>({reply:'We’ll reuse your server. What build approach would you like?'}),workflow,'sequence');
 await h.run();
 assert.deepEqual(h.optionRows,[]);
 assert.deepEqual(h.questions,['What build approach would you like?']);
 assert.equal(h.buttons['Retry guidance'].hidden,true);
});
test('a build reply without a question remains plain prose without invented controls',async()=>{
 const supported=['GitHub Actions','Jenkins'];
 const workflow={chatContext:()=>({scope:'build',phase:'prepare',focus:'build',eligibleDecisions:['build']}),activeBuildOptionLabels:()=>supported};
 const h=setup({ready:true},async()=>({reply:'The existing server is ready for the plan.',keepPlanningQuestion:true}),workflow,'sequence');
 await h.run();
 assert.equal(h.text.textContent,'The existing server is ready for the plan.');
 assert.deepEqual(h.displayQuestions,[]);
 assert.deepEqual(h.optionRows,[]);
 assert.equal(h.buttons['Retry guidance'].hidden,true);
});

test('a delivery reply with an opening question still shows Muse’s options and retains its validated task',async()=>{
 const options=['Use Docker Compose','Use a native service','Use Kubernetes'];
 const task={title:'Choose delivery approach',field:'delivery',feature:'none'};
 const captured=[];
 const workflow={chatContext:()=>({scope:'delivery',phase:'prepare',focus:'delivery',eligibleDecisions:['delivery']}),
  recordModelTask(scope,item,question){captured.push([scope,item,question]);return true;}};
 const text='With Jenkins building the release, how should it be delivered and run on your existing server? Docker Compose fits a single server.\nHow would you like to deliver and run it?';
 const h=setup({ready:true},async()=>({reply:text,suggestions:options,nextTask:task}),workflow,'sequence');
 await h.run();
 assert.deepEqual(h.optionRows,[[options,'']]);assert.equal(h.buttons['Retry guidance'].hidden,true);
 assert.deepEqual(h.questions,['How would you like to deliver and run it?']);
 assert.deepEqual(captured,[['delivery',task,'How would you like to deliver and run it?']]);
 assert.ok(h.buttons['Choose delivery approach']);
});

test('the first planning reply after SSH registers its exact option for a typed yes',async()=>{
 const ready={ready:true,activeProvider:'compatible'};
 const reply='The source specifies Java 17 in pom.xml.\nShould we use Java 17 as the runtime?';
 const h=setup(ready,async()=>({reply,suggestions:['Java 17']}),undefined,'connected',true);
 await h.run();
 assert.deepEqual(h.pending,['Java 17']);
 const ambiguous=setup(ready,async()=>({reply,suggestions:['Java 17','Java 21']}),undefined,'connected',true);
 await ambiguous.run();
 assert.deepEqual(ambiguous.pending,[]);
});
