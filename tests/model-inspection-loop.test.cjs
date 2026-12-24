'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const {continueModelInspection}=require('../cmd/drydock/web/chat-context.js');
test('model can use results to inspect the next selected tool with no intermediate prompt',async()=>{
 const ran=[], receipts=[];
 const reply=await continueModelInspection({
  result:{reply:'Checking CI',runnerProposal:'tool-check:jenkins'},selected:['Jenkins','Docker'],
  current:()=>true,inspect:async id=>{ran.push(id);return id==='jenkins'?'found':'missing';},
  ask:async evidence=>evidence.length===1?{reply:'Now checking packaging',runnerProposal:'tool-check:docker'}:{reply:'CI found; packaging is missing.'},
  onResult:r=>receipts.push(r)
 });
 assert.deepEqual(ran,['jenkins','docker']);
 assert.deepEqual(receipts,[{tool:'jenkins',status:'found'},{tool:'docker',status:'missing'}]);
 assert.equal(reply.reply,'CI found; packaging is missing.');
});
test('unselected tool, change of scope, and repeated proposals cannot run automatically',async()=>{
 let ran=0, asks=0, active=true;
 const offer={reply:'First check',runnerProposal:'tool-check:jenkins'};
 const config={result:offer,selected:['Docker'],current:()=>active,inspect:async()=>{ran++;return 'found';},
  ask:async()=>{asks++;return offer;}};
 assert.equal(await continueModelInspection(config),offer);
 assert.equal(ran,0);
 const next=await continueModelInspection({...config,selected:['Jenkins']});
 assert.equal(next.runnerProposal,undefined);
 assert.equal(ran,1);
 assert.equal(asks,1);
 assert.equal(await continueModelInspection({...config,selected:['Jenkins'],inspect:async()=>{active=false;return 'found';}}),null);
 assert.equal(asks,1);
});
test('state-changing proposal is returned without calling the automatic adapter',async()=>{
 const offer={reply:'Review the release',runnerProposal:'private-release'};
 assert.equal(await continueModelInspection({
  result:offer,selected:['Docker'],current:()=>true,inspect:async()=>assert.fail('release executed'),ask:async()=>assert.fail('unexpected model call')
 }),offer);
});
