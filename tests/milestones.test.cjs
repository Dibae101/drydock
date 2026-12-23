const assert=require('node:assert/strict');
const fs=require('node:fs');
const {test}=require('node:test');
const {makeMilestoneLedger}=require('../cmd/drydock/web/milestones');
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

test('Milestones keeps the expandable checklist separate from its primary Chat action',()=>{
 const html=fs.readFileSync('cmd/drydock/web/index.html','utf8');
 const progress=html.split('id="map-progress-view"')[1].split('id="map-plan-view"')[0];
 const checklist=progress.match(/<details class="workspace-group project-milestones">[\s\S]*?<\/details>/)[0];
 const summary=checklist.match(/<summary[\s\S]*?<\/summary>/)[0];
 assert.match(summary,/>Plan checklist</);
 assert.match(summary,/class="milestone-checklist-chevron"[^>]*aria-hidden="true"/);
 assert.doesNotMatch(summary,/<button/);
 assert.match(progress.slice(progress.indexOf(checklist)+checklist.length),/<div class="milestone-actions">\s*<button id="milestone-chat-next" class="rail-action workbench-primary"[^>]*>Continue in Chat/);
});
