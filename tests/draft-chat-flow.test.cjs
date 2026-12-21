'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const vm=require('node:vm');
const source=fs.readFileSync(require.resolve('../cmd/drydock/web/pipeline.js'),'utf8');
const flow=source.slice(source.indexOf(' function draftPlanSignature('),source.indexOf(' function showSequence('));
const settle=()=>new Promise(resolve=>setImmediate(resolve));
function preview(replies=[]){
 const files=new Map(), cards=[], requests=[], form={disabled:false};
 const project={repo:'example/app',target:'local',repoFresh:true,probe:{reachable:true},facts:{Revision:'1'.repeat(40)}};
 let reviewed=true,choice='docker',key='profile/project',pending='',rendered=0;
 const context=vm.createContext({
  project,chatAtEnd:()=>true,followChatEnd(){},lane:{deployment:{busy:false}},thread:{},pendingDeploymentGuidance:null,Event,CustomEvent,
  targetForm:{querySelector:()=>form},
  planKey:()=>key,planChoices:()=>({infrastructure:'existing',build:'jenkins',delivery:choice}),
  planFacts:()=>({database:'sqlite'}),planNote:()=>'',recordedSequenceNotes:()=>({}),
  sequence:()=>({reviewed:reviewed?['app','review']:[]}),sequenceTask:()=>reviewed?null:{id:'app'},
  targetNeedsReview:()=>false,decisionFocus:()=>pending,canWriteServerDrafts:()=>true,
  planningSourceRevision:()=>project.facts.Revision, currentRepoReview:()=>({}),projectSourceContext:()=>({}),
  chatContext:()=>({memory:{brief:'Saved files: '+[...files.keys()].join(', '), decisions:{delivery:choice}}}),
  visibleServerDrafts:()=>files,
  draftArtifacts:()=>[['dockerfile','Dockerfile','deploy/Dockerfile'],['compose','Compose','deploy/compose.yml']],
  maybeCredential:/password\s*:/,validServerDraftPath:()=>true,
  document:{dispatchEvent(){}},
  showMessage(_thread,role,text){const status={textContent:text};const card={role,status,buttons:new Map(),isConnected:true,querySelector:()=>status,scrollIntoView(){},remove(){this.isConnected=false;}};cards.push(card);return card;},
  action(card,label,run){const button={disabled:false,run};card.buttons.set(label,button);return button;},
  appendCodeBlock(card,content){card.preview=content;},
  async localPost(path,body){requests.push([path,body]);const i=replies.shift();if(i instanceof Error)throw i;if(typeof i==='function')return i(body);return i||{path:body.draftKind==='compose'?'deploy/compose.yml':'deploy/Dockerfile',content:'# review-only test fixture\n'};},
  writeServerDraft(path,text){if(files.has(path))throw Error('exists');files.set(path,text);},
  renderDraftTree(){rendered++;},
 });
 vm.runInContext(flow,context);
 return {run:()=>vm.runInContext('prepareNextDraft()',context),files,cards,requests,form,project,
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
 p.button('Prepare next draft').run();await settle();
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
