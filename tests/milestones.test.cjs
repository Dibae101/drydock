const assert=require('node:assert/strict');
const fs=require('node:fs');
const {test}=require('node:test');
const {makeMilestoneLedger,milestoneReceiptText,milestoneStageState,plannedMilestoneState,validMilestoneTasks}=require('../cmd/drydock/web/milestones');
test('milestone activity lives only while an observed action is in flight; a reload restores receipts only',()=>{
 let scope='plan-one', time=10, updates=0;
 const data=new Map(),storage={getItem:k=>data.get(k),setItem:(k,v)=>data.set(k,v)};
 const ledger=makeMilestoneLedger(storage,()=>scope,()=>{updates++;},()=>time++);
 assert.deepEqual(ledger.events(),[]);
 const draft=ledger.begin('ci-draft');
 assert.equal(ledger.events().at(-1).name,'ci-draft');
 assert.deepEqual(ledger.history(),[]);
 assert.deepEqual(makeMilestoneLedger(storage,()=>scope,()=>{}).events(),[]);
 draft('done','123456789abcdef');
 assert.deepEqual(ledger.history(),[{name:'ci-draft',status:'done',at:11,revision:'123456789abc'}]);
 assert.deepEqual(ledger.events(),[]);
 const old=ledger.begin('release');scope='other-plan';old('done');
 assert.deepEqual(ledger.history(),[]);assert.deepEqual(ledger.events(),[]);
 scope='plan-one';
 assert.equal(ledger.history().length,1);
 const unrelated=ledger.begin('unregistered');unrelated('done','encoded');
 assert.equal(ledger.history().length,1);
 assert.equal(updates,4);
});
test('Map contains progress and plan without adding a rail button; reset is near Plan memory',()=>{
 const html=fs.readFileSync('cmd/drydock/web/index.html','utf8');
 const workbench=fs.readFileSync('cmd/drydock/web/workbench.js','utf8');
 assert.doesNotMatch(html,/data-panel-toggle="milestones"/);
 assert.match(html,/id="deployment-map-rail"[^>]+aria-label="Milestones"/);
 assert.match(html,/id="map-progress-tab"[^>]+aria-controls="map-progress-view"/);
 assert.match(html,/id="map-plan-tab"[^>]+aria-controls="map-plan-view"/);
 assert.match(html,/<div class="plan-memory-card"><button[^>]+id="project-clear-memory"[^>]*>[^<]+<\/button><details id="project-memory"/);
 for(const id of new Set([...html.matchAll(/data-panel-toggle="([^"]+)"/g)].map(m=>m[1])))assert.ok(workbench.includes(id+':['),'Quick-open metadata missing for '+id);
});

test('Progress excludes planning; Plan owns the checklist and its separate Chat action',()=>{
 const html=fs.readFileSync('cmd/drydock/web/index.html','utf8');
 const progress=html.split('id="map-progress-view"')[1].split('id="map-plan-view"')[0];
 assert.doesNotMatch(progress,/Plan checklist|project-stages|milestone-chat-next/);
 assert.match(progress,/id="milestone-stage-list"/);
 const plan=html.split('id="map-plan-view"')[1].split('</section>\n<section id="panel-tools"')[0];
 const checklist=plan.match(/<details class="workspace-group project-milestones">[\s\S]*?<\/details>/)[0];
 const summary=checklist.match(/<summary[\s\S]*?<\/summary>/)[0];
 assert.match(summary,/>Plan checklist</);
 assert.match(summary,/class="milestone-checklist-chevron"[^>]*aria-hidden="true"/);
 assert.doesNotMatch(summary,/<button/);
 assert.match(plan.slice(plan.indexOf(checklist)+checklist.length),/<div class="milestone-actions">\s*<button id="milestone-chat-next" class="rail-action workbench-primary"[^>]*>Continue in Chat/);
});

test('milestones distinguish an image, rehearsal without delivery, verified delivery, and rollback',()=>{
 assert.equal(milestoneReceiptText({name:'registered-build',status:'done'}),'Build passed');
 assert.match(milestoneReceiptText({name:'rehearsal',status:'done'}),/not deployed/);
 assert.equal(milestoneReceiptText({name:'release',status:'done'}),'Private release verified');
 assert.match(milestoneReceiptText({name:'release',status:'rolled-back'}),/Previous release restored/);
 assert.match(milestoneReceiptText({name:'registered-build',status:'unverified'}),/Not verified/);
});

test('source progress survives selecting a host, but stale target operations cannot carry over',()=>{
 let target='first';const data=new Map();
 const ledger=makeMilestoneLedger({getItem:k=>data.get(k),setItem:(k,v)=>data.set(k,v)},name=>name==='source-review'?'source':target,()=>{});
 const source=ledger.begin('source-review'),build=ledger.begin('registered-build');
 target='second'; source('done');build('done');
 assert.deepEqual(ledger.history().map(x=>x.name),['source-review']);
});
test('stage progress counts only verified evidence for each numbered task',()=>{
 const history=[{name:'rehearsal',status:'done'},{name:'ci-draft',status:'done'},{name:'target-check',status:'unverified'}];
 assert.equal(milestoneStageState('delivery',[],history),'partial');
 assert.equal(milestoneStageState('build',[],history),'partial');
 assert.equal(milestoneStageState('infrastructure',[],history),'attention');
 const previousTarget=[{name:'target-check',status:'done'}];
 assert.equal(milestoneStageState('infrastructure',[],previousTarget),'pending');
 assert.equal(milestoneStageState('infrastructure',[],previousTarget,{targetReady:true}),'done');
 assert.equal(milestoneStageState('delivery',[{name:'release'}],history),'running');
 assert.equal(milestoneStageState('delivery',[],[...history,{name:'release',status:'done'}]),'done');
 assert.equal(milestoneStageState('monitoring',[],history),'pending');
});

test('a target check cannot be presented as finished infrastructure setup',()=>{
 assert.match(milestoneReceiptText({name:'target-check',status:'done'}),/capacity verified.*setup not verified/);
 const html=fs.readFileSync('cmd/drydock/web/index.html','utf8');
 assert.match(html,/aria-label="Verified deployment checkpoints"/);
});

test('a deployment plan starts unverified and only credits fresh matching receipts',()=>{
 const plan=[{title:'Configure private storage',detail:'Confirm the requested data service is ready.',proof:''},
 {title:'Build the selected API',detail:'Build the reviewed revision.',proof:'registered-build'}];
 assert.ok(validMilestoneTasks(plan));
 assert.ok(!validMilestoneTasks([{...plan[1],proof:'source-review'}]));
 const history=[{name:'source-review',status:'done',at:8},{name:'target-check',status:'done',at:11},{name:'registered-build',status:'done',at:9}];
 assert.equal(plannedMilestoneState(plan[0],[],history,10),'pending');
 assert.equal(plannedMilestoneState(plan[1],[],history,10),'pending');
 assert.equal(plannedMilestoneState(plan[1],[{name:'registered-build',at:11}],history,10),'running');
 assert.equal(plannedMilestoneState(plan[1],[],[...history,{name:'registered-build',status:'done',at:12}],10),'done');
});

test('a milestone carries advisory guidance but cannot offer an approval or command',()=>{
 const step={title:'Verify prerequisites',detail:'Check what is present on the selected host.',
  next:'Review the required tools before making changes.',options:['Check required tools','Review prerequisites'],proof:''};
 assert.ok(validMilestoneTasks([step]));
 assert.ok(!validMilestoneTasks([{...step,next:'x'.repeat(201)}]));
 for(const option of ['Approve release','Install a package','docker ps | sh'])
  assert.ok(!validMilestoneTasks([{...step,options:[option]}]));
 assert.equal(plannedMilestoneState(step,[],[],0),'pending');
 const chat=fs.readFileSync('cmd/drydock/web/conversation.js','utf8');
 assert.match(chat,/if\(planSaved\)[\s\S]*?nextTask\?\.\(\)[\s\S]*?Review this milestone in Chat/);
 assert.match(chat,/drydock:review-model-milestone[\s\S]*?Do not run or approve anything/);
});
