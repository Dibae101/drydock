'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const {watchTargetHealth}=require('../cmd/drydock/web/target-health.js');
const {workflowIntent}=require('../cmd/drydock/web/workflow-chat.js');

const remote={target:'server',sshScope:'profile-a',sshAuth:'key',checkedAt:'2024-01-01T00:00:00Z',reachable:true};
const answer=reachable=>({checkedAt:new Date().toISOString(),reachable,detail:reachable?'':'SSH sign-in was rejected.'});
const tick=()=>new Promise(resolve=>setImmediate(resolve));
function fixture(){
 const calls=[],updates=[],timers=new Map();
 let next=0,now=100000;
 const monitor=watchTargetHealth({
  change:value=>updates.push(value.status),
  now:()=>now,
  delay:(fn,ms)=>{timers.set(++next,{fn,ms});return next;},
  cancel:id=>timers.delete(id),
  probe:(binding,signal)=>new Promise((resolve,reject)=>{
   calls.push({binding,signal,resolve,reject});
   signal.addEventListener('abort',()=>reject(Error('aborted')));
  })
 });
 const advance=ms=>{
  const entry=[...timers.entries()].find(([,v])=>v.ms===ms);
  assert.ok(entry,'expected timer '+ms);
  timers.delete(entry[0]);now+=ms;entry[1].fn();
 };
 return {monitor,calls,updates,timers,advance};
}
test('a persisted SSH target starts unverified and loses and regains connectivity without running a command',async()=>{
 const {monitor,calls,advance,updates}=fixture();
 monitor.select('one',remote);
 assert.equal(monitor.value.status,'checking');
 assert.deepEqual(calls[0].binding,{ID:'one',Target:'server',Profile:'profile-a',Auth:'key'});
 monitor.select('one',{...remote});monitor.check();
 assert.equal(calls.length,1);
 calls[0].resolve(answer(true));await tick();
 advance(20000);calls[1].resolve(answer(false));await tick();
 assert.equal(monitor.value.status,'disconnected');
 await assert.rejects(monitor.requireConnection(),/SSH sign-in/);
 advance(20000);calls[2].resolve(answer(true));await tick();
 assert.deepEqual(updates,['checking','connected','disconnected','connected']);
 await monitor.requireConnection();
});
test('expired probes, unreadable results and local API failures never retain a green status',async()=>{
 const {monitor,calls,advance}=fixture();
 monitor.select('one',remote);
 calls[0].resolve(answer(true));await tick();
 advance(20000);advance(9500);await tick();
 assert.equal(monitor.value.status,'unverified');
 const check=monitor.check();
 calls.at(-1).resolve({reachable:true});await check;
 assert.equal(monitor.value.status,'unverified');
 const retry=monitor.check();
 calls.at(-1).reject(Error('engine unavailable'));await retry;
 assert.equal(monitor.value.status,'unverified');
});
test('superseded probes and project switches cannot apply an old result or authorize a pending action',async()=>{
 const {monitor,calls,timers}=fixture();
 monitor.select('one',remote);
 const operation=monitor.requireConnection();
 monitor.select('two',{...remote,sshAuth:'agent'});
 assert.equal(calls[0].signal.aborted,true);
 await assert.rejects(operation,/changed/);
 calls[1].resolve(answer(false));await tick();
 assert.equal(monitor.value.status,'disconnected');
 monitor.select('two',{target:'local'});
 assert.equal(monitor.value.status,'none');
 assert.equal(timers.size,0);
 assert.equal(calls.length,2);
});
test('failure invalidates an in-flight check and approval requires fresh evidence',async()=>{
 const {monitor,calls}=fixture();
 monitor.select('one',remote);
 const retry=monitor.check({invalidate:true});
 calls[1].resolve(answer(true));await retry;
 const approval=monitor.requireConnection(true);
 calls[2].resolve(answer(false));
 await assert.rejects(approval,/SSH sign-in/);
 assert.equal(monitor.value.status,'disconnected');
});
test('ordinary connection questions open the live status card',()=>{
 for(const q of ['Is my server connected?', 'is the Linux server still up?', 'Check my SSH connection','Is the server down?', 'Verify server status'])
  assert.equal(workflowIntent(q)?.view,'connections',q);
});
