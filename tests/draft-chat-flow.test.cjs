'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const vm=require('node:vm');
const source=fs.readFileSync(require.resolve('../cmd/drydock/web/pipeline.js'),'utf8');
const flow=source.slice(source.indexOf(' function draftPlanSignature('),source.indexOf(' function showSequence('));
const settle=()=>new Promise(resolve=>setImmediate(resolve));
function preview(replies=[],readiness=async ids=>({results:ids.map(id=>({id,status:'completed'}))})){
 const mode={value:'plan',addEventListener(type,fn){this[type]=fn;}};
 const files=new Map(), cards=[], requests=[], form={disabled:false};
 const project={repo:'example/app',target:'local',repoFresh:true,probe:{reachable:true},facts:{Revision:'1'.repeat(40)}};
 let reviewed=true,choice='docker',key='profile/project',pending='',rendered=0;
 const context=vm.createContext({
  project,AbortController,window:{drydockTerminal:{verified:()=>project.probe?.reachable,runCatalogChecks:readiness}},add(){},chatAtEnd:()=>true,followChatEnd(){},lane:{deployment:{busy:false}},thread:{},pendingDeploymentGuidance:null,Event,CustomEvent,
  targetForm:{querySelector:()=>form},
  planKey:()=>key,planChoices:()=>({infrastructure:'existing',build:'jenkins',delivery:choice}),
  planFacts:()=>({database:'sqlite'}),planNote:()=>'',recordedSequenceNotes:()=>({}),
  sequence:()=>({reviewed:reviewed?['app','review']:[]}),sequenceTask:()=>reviewed?null:{id:'app',title:'Application requirements',detail:'Check the entry point.'},
  targetNeedsReview:()=>false,decisionFocus:()=>pending,canWriteServerDrafts:()=>true,
  planningSourceRevision:()=>project.facts.Revision, currentRepoReview:()=>({}),projectSourceContext:()=>({}),
  chatContext:()=>({memory:{brief:'Saved files: '+[...files.keys()].join(', '), decisions:{delivery:choice}}}),
  visibleServerDrafts:()=>files,
  draftArtifacts:()=>[['dockerfile','Dockerfile','deploy/Dockerfile'],['compose','Compose','deploy/compose.yml']],
  draftCredentialText:require('../cmd/drydock/web/chat-context.js').draftCredentialText,maybeCredential:/password\s*:/i,validServerDraftPath:()=>true,
  document:{dispatchEvent(){},getElementById:()=>mode},
  showMessage(_thread,role,text){const status={textContent:text};const card={role,status,buttons:new Map(),isConnected:true,querySelector:()=>status,scrollIntoView(){},remove(){this.isConnected=false;}};cards.push(card);return card;},
  action(card,label,run){const button={disabled:false,run};card.buttons.set(label,button);return button;},
  appendCodeBlock(card,content){card.preview=content;},
  async localPost(path,body){requests.push([path,body]);const i=replies.shift();if(i instanceof Error)throw i;if(typeof i==='function')return i(body);return i||{path:body.draftKind==='compose'?'deploy/compose.yml':'deploy/Dockerfile',content:'# review-only test fixture\n'};},
  writeServerDraft(path,text){if(files.has(path))throw Error('exists');files.set(path,text);},
  writeAgentDraftBundle(drafts){for(const file of drafts)if(files.has(file.Path))throw Error('exists');for(const file of drafts)files.set(file.Path,file.Content);},
  renderDraftTree(){rendered++;},
 });
 vm.runInContext(flow,context);
 return {bundle:()=>vm.runInContext("prepareDockerDrafts('Prepare Docker files')",context),run:()=>vm.runInContext('prepareNextDraft()',context),auto:()=>vm.runInContext('runAutoWorkflow()',context),mode,files,cards,requests,form,project,
  button(label){const b=cards.at(-1).buttons.get(label);assert.ok(b,label);return b;},
  setReview(value){reviewed=value;},setPending(value){pending=value;},setChoice(value){choice=value;},setKey(value){key=value;},
  rendered:()=>rendered,
 };
}
test('interview decisions and review block creation before any model call',()=>{
 const p=preview();
 p.setReview(false);p.setPending('jenkins-checkout');p.run();
 assert.match(p.cards.at(-1).status.textContent,/decision is still open/);
 p.setPending('');p.run();
 assert.match(p.cards.at(-1).status.textContent,/Confirm the plan/);
 assert.equal(p.requests.length,0);
 assert.equal(p.files.size,0);
});
test('failure unlocks the composer and retry previews without saving; save and next advance in order',async()=>{
 const p=preview([new Error('The model timed out')]); p.run(); await settle();
 assert.equal(p.form.disabled,false);
 assert.match(p.cards.at(-1).status.textContent,/timed out/);
 p.button('Retry draft preview').run(); await settle();
 assert.equal(p.files.size,0);
 p.button('Save local draft').run(); assert.equal(p.files.size,1);
 p.run('Prepare next draft');await settle();
 assert.deepEqual(p.requests.map(([path,body])=>[path,body.draftKind]),[
  ['/api/conversation','dockerfile'],['/api/conversation','dockerfile'],['/api/conversation','compose']
 ]);
 assert.equal(p.files.size,1);
 p.button('Save local draft').run();assert.equal(p.rendered(),2);
 assert.equal(p.files.has('deploy/compose.yml'),true);
});
test('revision, target, decision, or a concurrently saved file blocks an already offered save',async()=>{
 for(const mutate of [p=>{p.project.facts.Revision='2'.repeat(40);},p=>p.setKey('different/project'),
  p=>p.setChoice('native'),p=>{p.files.set('deploy/Dockerfile','an existing file');}]){
  const p=preview();p.run();await settle();mutate(p);
  p.button('Save local draft').run();
  assert.match(p.cards.at(-1).status.textContent,/Nothing was overwritten/);
  assert.equal(p.rendered(),0);
  assert.notEqual(p.files.get('deploy/Dockerfile'),'# review-only test fixture\n');
 }
});

test('asking for the same unsaved draft again returns to the existing preview',async()=>{
 const p=preview();
 p.run();await settle();p.run();await settle();
 assert.equal(p.requests.length,1);
 assert.equal(p.files.size,0);
 assert.ok(p.button('Save local draft'));
});

test('Auto is opt-in, waits for review, then runs only checks and saves new local drafts in order',async()=>{
 let checks=0;
 const p=preview([],async ids=>{checks++;return {results:ids.map(id=>({id,status:'completed'}))};});
 await p.auto();
 assert.equal(checks,0);
 p.mode.value='auto';p.setReview(false);
 await p.auto();
 assert.equal(checks,1);
 assert.equal(p.files.size,0);
 assert.match(p.cards.at(-1).status.textContent,/Review the next milestone: Application requirements/);
 p.setReview(true);
 await p.auto();
 assert.equal(checks,2);
 assert.deepEqual([...p.files.keys()],['deploy/Dockerfile','deploy/compose.yml']);
 assert.match(p.cards.at(-1).status.textContent,/No install, build, or deployment ran/);
});
test('Auto stops at a failed check and never saves when the exact target changes',async()=>{
 const bad=preview([],async()=>({results:[{id:'system',status:'failed'}]}));
 bad.mode.value='auto';
 await bad.auto();
 assert.equal(bad.files.size,0);
 assert.equal(bad.requests.length,0);
 const other=preview([()=>{other.setKey('other-project');return {path:'deploy/Dockerfile',content:'# test'};}]);
 other.mode.value='auto';
 await other.auto();
 assert.equal(other.requests.length,1);
 assert.equal(other.files.size,0);
});

test('one Docker task saves both validated drafts without overwriting or approving a release',async()=>{
 const p=preview();
 await p.bundle();
 assert.deepEqual([...p.files.keys()],['deploy/Dockerfile','deploy/compose.yml']);
 assert.match(p.cards.at(-1).status.textContent,/Nothing was built or deployed/);
 const failing=preview([null,new Error('model did not answer')]);
 await failing.bundle();
 assert.equal(failing.files.size,0);
 assert.match(failing.cards.at(-1).status.textContent,/No new files were saved/);
});
