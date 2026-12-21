'use strict';
const test=require('node:test');
const assert=require('node:assert/strict');
const {buildDeploymentTaskMap,taskMapPath,validateTaskMapProposal}=require('../cmd/drydock/web/task-map.js');
const fs=require('node:fs'),vm=require('node:vm');
const chatWorkspaceIntent=vm.runInNewContext(fs.readFileSync(require.resolve('../cmd/drydock/web/target-intent.js'),'utf8')+'\nchatWorkspaceIntent');
const fixture=()=>({
 target:'Linux server',revision:'commit-a',isVerified:true,repoFresh:true,planReady:true,
 tools:[{id:'choice-build',title:'Build',value:'Jenkins',status:'confirmed'}],
 memory:[{id:'fact-database',title:'Database',value:'SQLite',status:'confirmed'}],
 milestones:[{id:'plan-app',title:'Confirm runtime',status:'reviewed',value:'Check the app.'}],
 files:[{id:'file-compose',title:'Compose',path:'deploy/compose.yaml',status:'next'}],
 readyFiles:[]
});
const custom={id:'task-a',title:'Check service health',detail:'Verify against the approved health criteria.',needs:['plan-app'],file:'deploy/compose.yaml',note:'Use the approved local smoke test.'};
test('map cards reflect the same choices and next setup question',()=>{
 const map={...fixture(),focus:'jenkins-host',question:'Where should Jenkins run?',planReady:false};
 const nodes=buildDeploymentTaskMap(map,[custom]);
 assert.equal(nodes.find(n=>n.id==='choice-build').value,'Jenkins');
 assert.equal(nodes.find(n=>n.id==='fact-database').value,'SQLite');
 assert.equal(nodes.find(n=>n.id==='decisions').value,'Where should Jenkins run?');
 assert.equal(nodes.find(n=>n.id===custom.id).status,'blocked');
 assert.equal(chatWorkspaceIntent('Open task map'),'map');
});
test('a custom task needs its file and earlier review, and invalidates review when decisions change',()=>{
 const map=fixture(), dependent={...custom,id:'task-b',needs:[custom.id],file:''};
 let rows=buildDeploymentTaskMap(map,[custom,dependent]);
 assert.deepEqual(rows.slice(-2).map(n=>n.status),['needs file','blocked']);
 map.readyFiles=['deploy/compose.yaml'];
 rows=buildDeploymentTaskMap(map,[custom,dependent]);
 assert.deepEqual(rows.slice(-2).map(n=>n.status),['next','blocked']);
 const reviewed={...custom,reviewed:rows.at(-2).stamp};
 assert.deepEqual(buildDeploymentTaskMap(map,[reviewed,dependent]).slice(-2).map(n=>n.status),['reviewed','next']);
 map.memory[0].value='PostgreSQL';
 assert.deepEqual(buildDeploymentTaskMap(map,[reviewed,dependent]).slice(-2).map(n=>n.status),['next','blocked']);
 map.isVerified=false;
 assert.equal(buildDeploymentTaskMap(map,[reviewed]).at(-1).status,'blocked');
});
test('proposal output cannot escape draft paths, commit secrets, or invent dependencies',()=>{
 const known=new Set(['plan-app']);
 const proposal=({title:'Check release',detail:'Keep verified results with the review.',needs:['plan-app'],file:'deploy/compose.yaml'});
 assert.ok(validateTaskMapProposal([proposal],known,99));
 assert.equal(validateTaskMapProposal([proposal],known,100),null);
 for(const file of ['deploy/../config.yml','/tmp/unrelated.yml','deploy/.env','deploy/./credentials','deploy//compose.yml'])
  assert.equal(taskMapPath(file),'',file);
 assert.equal(validateTaskMapProposal([{...proposal,needs:['invented']}],known),null);
 assert.equal(validateTaskMapProposal([{...proposal,detail:'token=secretvalue'}],known),null);
 assert.equal(validateTaskMapProposal([proposal,{...proposal,title:'check release'}],known),null);
});
test('map preserves 100 extra tasks and evaluates the dependency chain in order',()=>{
 const tasks=Array.from({length:100},(_,i)=>({...custom,file:'',id:'task-'+i,title:'Task '+i,needs:[i?'task-'+(i-1):'plan-app']}));
 const rows=buildDeploymentTaskMap(fixture(),tasks).filter(n=>n.task);
 assert.equal(rows.length,100);
 assert.equal(rows[0].status,'next');
 assert.equal(rows[99].status,'blocked');
});
