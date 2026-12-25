'use strict';

// One in-flight check per active binding. Never infer a live session from a
// saved readiness report, and never replay a command after reconnecting.
function watchTargetHealth({probe,change,now=Date.now,delay=setTimeout,cancel=clearTimeout}){
 let binding=null,key='',running,timer,last=0,promise;
 let health={status:'none'};
 function publish(status,detail='',checkedAt=''){
  health={status,detail,checkedAt};change(health,binding);
 }
 function stop(){
  cancel(timer);running?.abort();running=null;
 }
 function check({invalidate=false}={}){
  if(!binding)return;
  if(running&&!invalidate)return promise;
  promise=run(invalidate);
  return promise;
 }
 async function run(invalidate){
  stop();
  const job=running=new AbortController();
  if(invalidate||health.status==='none'||health.status==='connected'&&now()-last>30000)publish('checking');
  const timeout=delay(()=>job.abort(),9500);
  try{
   const result=await probe(binding,job.signal);
   if(running!==job)return;
   if(job.signal.aborted||typeof result?.reachable!=='boolean'||!Number.isFinite(Date.parse(result.checkedAt)))throw Error();
   last=now();
   publish(result.reachable?'connected':'disconnected',result.detail,result.checkedAt);
  }catch{
   if(running===job)publish('unverified','Drydock could not check the connection. Check the local app and retry.');
  }finally{
   cancel(timeout);
   if(running===job){
    running=null;
    timer=delay(()=>void check(),20000);
   }
  }
 }
 function select(id,t){
  const next=t&&['server','aws','azure'].includes(t.target)?JSON.stringify([id,t.target,t.sshScope,t.sshAuth,t.checkedAt]):'';
  if(next===key)return;
  stop();
  key=next;last=0;health={status:'none'};
  binding=key?{ID:id,Target:t.target,Profile:t.sshScope,Auth:t.sshAuth}:null;
  if(binding)void check();
  else publish('none');
 }
 async function requireConnection(fresh=false){
  if(!binding)return;
  const selected=binding;
  if(fresh||health.status==='checking'||now()-last>30000)await check();
  if(binding!==selected)throw Error('The selected server changed. Try again on the current target.');
  if(health.status!=='connected')throw Error((health.detail||'SSH is not verified.')+' Open Connections to check again.');
 }
 return {select,check,requireConnection,get value(){return health;}};
}
function refreshTargetOnWake(watch){
 const wake=()=>{if(!document.hidden)void watch.check();};
 document.addEventListener('visibilitychange',wake);
 for(const event of ['focus','online','offline','pageshow'])window.addEventListener(event,wake);
}
if(typeof module!=='undefined')module.exports={watchTargetHealth};

// Classic sessions have no workflow ID. Keep the same profile binding and
// invalidate their existing readiness gates on failure, without firing a new
// target-selection event on each successful heartbeat.
function watchClassicTarget(handled=()=>false){
 let lost=false;
 const watch=watchTargetHealth({
  async probe({Target,Profile,Auth},signal){
   const query=new URLSearchParams({mode:'connection',target:Target,profile:Profile,auth:Auth});
   const r=await fetch('/api/readiness?'+query,{signal,headers:{'X-Drydock-Check':'readiness'},cache:'no-store'});
   if(!r.ok)throw Error();
   return r.json();
  },
  change(health,binding){
   if(!binding)return;
   if(health.status==='connected'&&lost&&!checkingTarget){
    lost=false;
    void checkTarget(binding.Target,{quiet:true,profile:binding.Profile,auth:binding.Auth});
   }else if(['disconnected','unverified'].includes(health.status)&&!lost){
    lost=true;
    showWaterfall(binding.Target,{reachable:false,connection:health.status,gaps:[health.detail]});
   }
  }
 });
 refreshTargetOnWake(watch);
 function sync(report){
  lost=false;
  watch.select('',report?.reachable&&!handled(report)?report:null);
 }
 document.addEventListener('drydock:target',({detail})=>{
  if(!detail.report?.connection)sync(detail.report);
 });
 document.addEventListener('drydock:check-failed',()=>void watch.check({invalidate:true}));
 return sync;
}
