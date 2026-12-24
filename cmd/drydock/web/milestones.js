'use strict';
const milestoneOperations=Object.freeze({
 'source-review':['preview','Reading source'],
 'target-check':['infrastructure','Checking target','SSH and capacity verified · setup not verified'],
 'infra-check':['infrastructure','Checking infrastructure'],
 'infra-draft':['infrastructure','Preparing infrastructure draft'],
 'ci-check':['build','Checking build tool'],
 'ci-draft':['build','Preparing CI draft'],
 'registered-build':['build','Building the reviewed commit','Build passed'],
 'delivery-draft':['delivery','Preparing delivery draft'],
 'rehearsal':['delivery','Running isolated rehearsal','Rehearsal passed · not deployed'],
 'release':['delivery','Running approved release','Private release verified'],
 'health-check':['monitoring','Checking health','Deployed application health verified']
});
function milestoneReceiptText(row){
 const [,_verb,done]=milestoneOperations[row.name];
 const states={done:'Completed',failed:'Failed',unverified:'Not verified','rolled-back':'Previous release restored'};
 return row.status==='done'&&done?done:_verb+' · '+states[row.status];
}
// Each task has its own completion evidence. Drafts, successful shell exit,
 // or rehearsal alone must not be counted as a successful release.
const milestoneProof=Object.freeze({
 preview:'source-review',infrastructure:'target-check',build:'registered-build',
 delivery:'release',monitoring:'health-check'
});
function milestoneStageState(stage,events,history,{sourceReviewed=false,targetReady=false}={}){
 const running=events.some(e=>milestoneOperations[e.name][0]===stage);
 const proof=history.filter(e=>e.name===milestoneProof[stage]).at(-1);
 const latest=history.filter(e=>milestoneOperations[e.name][0]===stage).at(-1);
 if(running)return 'running';
 if(stage==='infrastructure'&&!targetReady&&proof?.status==='done')return 'pending';
 if(proof?.status==='done' || (!proof&&((stage==='preview'&&sourceReviewed)||(stage==='infrastructure'&&targetReady))))return 'done';
 return latest?(['failed','unverified','rolled-back'].includes(latest.status)?'attention':'partial'):'pending';
}
function makeMilestoneLedger(storage,getScope,onChange,now=()=>Date.now()){
 const active=new Map();
 const notify=()=>{try{onChange();}catch(_){/* Progress UI must never block the tracked operation. */}};
 const supported=x=>Object.hasOwn(milestoneOperations,x);
 const outcomes=new Set(['done','failed','unverified','rolled-back']);
 const storageKey=scope=>'drydock.milestones.v1:'+scope;
 function read(scope){
  if(!scope)return [];
  try{
   const saved=JSON.parse(storage.getItem(storageKey(scope))||'[]');
   if(!Array.isArray(saved))return [];
   return saved.slice(-40).filter(r=>r&&supported(r.name)&&outcomes.has(r.status)&&Number.isFinite(r.at)&&
    (r.revision===''||/^[a-f0-9]{12}$/i.test(r.revision)));
  }catch(_){return [];}
 }
 function begin(name){
  if(!supported(name))return ()=>{};
  const scope=getScope(name);
  if(!scope)return ()=>{};
  const token=Symbol(name);
  const event={name,scope,at:now()};
  active.set(token,event);notify();
  return (status,revision='')=>{
   if(!active.delete(token))return;
   if(scope===getScope(name)&&outcomes.has(status)){
    const row={name,status,at:now(),revision:/^[a-f0-9]{12,64}$/i.test(revision)?revision.slice(0,12):''};
    try{storage.setItem(storageKey(scope),JSON.stringify([...read(scope),row].slice(-40)));}catch(_){}
   }
   notify();
  };
 }
 const events=()=>[...active.values()].filter(a=>a.scope===getScope(a.name));
 const history=()=>[...new Set([getScope(),getScope('source-review')])].flatMap(read).sort((a,b)=>a.at-b.at);
 return {begin,events,history};
}

function validMilestoneTasks(tasks){
 const proofs=new Set(['','registered-build','rehearsal','release','health-check']);
 return Array.isArray(tasks)&&tasks.length>0&&tasks.length<=10&&tasks.every(t=>t&&typeof t.title==='string'&&t.title.trim()&&t.title.length<=78&&
  typeof t.detail==='string'&&t.detail.trim()&&t.detail.length<=200&&proofs.has(t.proof)&&
  (t.next===undefined||typeof t.next==='string'&&t.next.trim()&&t.next.length<=200)&&
  (t.options===undefined||Array.isArray(t.options)&&t.options.length<=3&&t.options.every(x=>typeof x==='string'&&/^[A-Za-z0-9][A-Za-z0-9 .,/_:?!'&()-]{0,79}$/.test(x)&&
   !/^(?:approve|run|execute|install|deploy|apply|delete|destroy|open ports?)\b/i.test(x))));
}
function plannedMilestoneState(task,events,history,since){
 if(!task.proof)return 'pending';
 if(events.some(e=>e.name===task.proof&&e.at>=since))return 'running';
 const latest=history.filter(e=>e.name===task.proof&&e.at>=since).at(-1);
 return !latest?'pending':latest.status==='done'?'done':'attention';
}
if(typeof module!=='undefined'&&module.exports)module.exports={makeMilestoneLedger,milestoneOperations,milestoneReceiptText,milestoneStageState,validMilestoneTasks,plannedMilestoneState};
if(typeof document!=='undefined'){
 const rail=document.getElementById('deployment-map-rail');
 const list=document.getElementById('milestone-stage-list');
 const live=document.getElementById('milestone-live');
 const meter=document.getElementById('milestone-progress-meter');
 const count=document.getElementById('milestone-progress-count');
 const next=document.getElementById('milestone-chat-next');
 const taskIcon='M4 5h16v14H4zM7 9h10m-10 4h6';
 const planKey=()=>{
  const base=scope(),revision=typeof planningSourceRevision==='function'?planningSourceRevision():'';
  if(!base||!revision||!project.probe?.reachable||project.pending)return '';
  return 'drydock.project-milestones.v2:'+JSON.stringify([base,revision,typeof modelProjectChoices==='function'?modelProjectChoices():[]]);
 };
 function readPlan(){
  const k=planKey();
  if(!k)return null;
  try{
   const p=JSON.parse(localStorage.getItem(k)||'null');
   return p&&Number.isFinite(p.at)&&validMilestoneTasks(p.tasks)?p:null;
  }catch(_){return null;}
 }
 const scope=name=>{
  if(!project.repo||!project.planSession)return '';
  if(name==='source-review')return project.planSession+':source:'+project.repo.toLowerCase();
  const fingerprint=project.probe?.sshScope||draftProfiles?.[project.target]||'';
  if(['server','aws','azure'].includes(project.target)&&!fingerprint)return '';
  return project.planSession+':'+JSON.stringify([project.repo.toLowerCase(),project.target,fingerprint]);
 };
 const ledger=makeMilestoneLedger(localStorage,scope,render);
 let activeInspection=null;
 const inspectionKey=(key,index,planAt)=>'drydock.milestone-presence.v1:'+JSON.stringify([key,index,planAt]);
 function readInspection(key,index,planAt){
  try{
   const items=JSON.parse(localStorage.getItem(inspectionKey(key,index,planAt))||'[]');
   return Array.isArray(items)?items.slice(-8).filter(r=>r&&typeof r.tool==='string'&&/^[a-z][a-z0-9+-]{0,63}$/.test(r.tool)&&['found','missing','manual','unavailable'].includes(r.status)):[];
  }catch{return [];}
 }
 function icon(parent,path){
  const svg=document.createElementNS('http://www.w3.org/2000/svg','svg');
  svg.setAttribute('viewBox','0 0 24 24');svg.setAttribute('aria-hidden','true');
  const shape=document.createElementNS('http://www.w3.org/2000/svg','path');
  shape.setAttribute('d',path);svg.append(shape);parent.append(svg);
 }
 function render(){
  const plan=readPlan();
  const modelChecklist=document.getElementById('model-deployment-checklist');
  const legacyChecklist=document.querySelector('#map-plan-view .project-milestones');
  const modelRepo=!project.repo||typeof projectSourceContext==='function'&&projectSourceContext().source==='github';
  if(legacyChecklist)legacyChecklist.hidden=modelRepo;
  const legacyMap=document.getElementById('task-map-body');
  if(legacyMap)legacyMap.hidden=modelRepo;
  if(modelChecklist){
   modelChecklist.hidden=!modelRepo||!plan;
   const items=modelChecklist.querySelector('ol');
   items.replaceChildren();
   if(modelRepo&&plan){
    const first=plan.tasks.findIndex(t=>plannedMilestoneState(t,ledger.events(),ledger.history().filter(e=>e.revision===planningSourceRevision()?.slice(0,12)),plan.at)!=='done');
    for(const [i,task] of plan.tasks.entries()){
     const item=add('li','',items,'model-checklist-row');
     add('span',String(i+1),item,'model-checklist-index').setAttribute('aria-hidden','true');
     const copy=add('div','',item,'model-checklist-copy');
     const heading=add('div','',copy,'model-checklist-title');
     add('strong',task.title,heading);
     if(i===first)add('span','Next',heading,'model-checklist-badge');
     add('p',task.detail,copy);
    }
   }
  }
  const events=ledger.events(), revision=typeof planningSourceRevision==='function'?planningSourceRevision()?.slice(0,12):'';
  const history=ledger.history().filter(e=>e.name==='target-check'||(revision&&e.revision===revision));
  const readyModel=document.getElementById('status-model')?.dataset.ready==='true';
  const sourceReady=!!revision&&typeof currentRepoReview==='function'&&!!currentRepoReview().repoReview;
  const targetReady=!project.pending&&!!project.probe?.reachable&&!!project.probe?.ready;
  const prepActive=events.some(e=>e.name==='source-review'||e.name==='target-check');
  const active=events.at(-1);
  const ready=readyModel&&sourceReady&&targetReady;
  const taskStates=plan?plan.tasks.map(task=>plannedMilestoneState(task,events,history,plan.at)):[];
  const done=taskStates.filter(x=>x==='done').length;
  meter.hidden=count.hidden=!plan;
  if(plan){
   meter.max=plan.tasks.length;meter.value=done;
   meter.setAttribute('aria-valuetext',done+' of '+plan.tasks.length+' planned deployment tasks verified');
   count.textContent=done+' of '+plan.tasks.length+' planned deployment tasks verified';
  }
  rail.dataset.running=active?'active':'';
  if(active)rail.querySelector('.map-live-mark path').setAttribute('d',taskIcon);
  rail.title=active?milestoneOperations[active.name][1]:'Deployment milestones';
  rail.setAttribute('aria-label',active?'Milestones: '+milestoneOperations[active.name][1]:'Milestones');
  live.textContent=active?milestoneOperations[active.name][1]+'…':plan?'Deployment plan for this revision and target':ready?'Preparation complete. Deployment has not started.':'Preparing the workspace. Deployment has not started.';
  next.disabled=!project.repo;
  const expanded=new Set([...list.querySelectorAll('details[open]')].map(row=>row.dataset.stage));
  list.replaceChildren();
  function row(id,title,detail,state){
   const item=document.createElement('details');
   item.className='milestone-stage';item.dataset.stage=id;item.dataset.state=state;item.open=expanded.has(id)||state==='running';list.append(item);
   const head=add('summary','',item,'milestone-summary');
   icon(add('span','',head,'milestone-icon'),taskIcon);
   const copy=add('span','',head,'milestone-copy');
   add('strong',title,copy);add('small',detail,copy,state==='running'?'milestone-running':'');
   add('span','›',head,'milestone-chevron').setAttribute('aria-hidden','true');
   return add('div','',item,'milestone-detail');
  }
  const prep=row('preparation','Preparation',ready?'Model, source, and server verified':'Connect the model, review source, and verify the server',prepActive?'running':ready?'done':'pending');
  const checks=add('ul','',prep,'milestone-receipts');
  for(const text of [readyModel?'Model connected':'Model not connected',sourceReady?'Source reviewed':'Source review pending',targetReady?'SSH and capacity verified':'Server verification pending'])add('li',text,checks);
  if(!plan){
   add('p','Deployment tasks will appear here once the model has enough information to plan this app.',list,'muted milestone-plan-placeholder');
   return;
  }
  for(const [i,task] of plan.tasks.entries()){
   const state=taskStates[i];
   const key=planKey();
   const checking=activeInspection?.key===key&&activeInspection?.index===i&&activeInspection?.planAt===plan.at?activeInspection.tool:'';
   const readings=readInspection(key,i,plan.at);
   const title=checking?'Checking '+checking+'…':state==='pending'&&readings.length?'Presence checked · setup not verified':
    {running:'Running',done:'Verified',attention:'Needs review',pending:'Planned · not verified'}[state];
   const detail=row('planned-'+i,'Task '+(i+1)+' · '+task.title,title,checking?'running':state);
   add('p',task.detail,detail);
   if(readings.length){
    add('strong','Read-only server results',detail);
    const checks=add('ul','',detail,'milestone-receipts');
    const words={found:'Found on PATH',missing:'Not found on PATH',manual:'Requires a manual check',unavailable:'No result returned'};
    for(const reading of readings)add('li',reading.tool+' · '+words[reading.status],checks);
   }
   if(task.next){add('strong','What to do next',detail);add('p',task.next,detail);}
   if(task.options?.length){
    add('strong','Choices to discuss in Chat',detail);
    const options=add('ul','',detail,'milestone-receipts');
    for(const choice of task.options)add('li',choice,options);
   }
   const currentKey=planKey();
   const review=add('button','Review in Chat',detail,'rail-action workbench-secondary');review.type='button';
   review.addEventListener('click',()=>{
    if(currentKey!==planKey())return;
    document.dispatchEvent(new CustomEvent('drydock:review-model-milestone',{detail:{index:i}}));
   });
   const receipt=history.filter(r=>r.name===task.proof&&r.at>=plan.at).at(-1);
   if(receipt)add('small',milestoneReceiptText(receipt),detail,'muted');
  }
 }

 window.drydockMilestones={
  startInspection(index){
   const key=planKey(),plan=readPlan();
   if(!key||!Number.isInteger(index)||!plan?.tasks[index])return null;
   const run={key,index,planAt:plan.at,tool:''};
   activeInspection=run;
   const current=()=>activeInspection===run&&planKey()===key&&readPlan()?.at===plan.at;
   return {
    start(tool){if(current()){run.tool=tool;render();}},
    record(row){
     if(!current())return;
     const rows=readInspection(key,index,plan.at).filter(r=>r.tool!==row.tool);
     try{localStorage.setItem(inspectionKey(key,index,plan.at),JSON.stringify([...rows,row].slice(-8)));}catch(_){}
     run.tool='';render();
    },
    end(){if(activeInspection===run){activeInspection=null;render();}}
   };
  },
  task(index){return Number.isInteger(index)&&index>=0?readPlan()?.tasks[index]||null:null;},
  nextTask(){
   const plan=readPlan(),revision=typeof planningSourceRevision==='function'?planningSourceRevision()?.slice(0,12):'';
   if(!plan)return null;
   const events=ledger.events(),history=ledger.history().filter(e=>revision&&e.revision===revision);
   const index=plan.tasks.findIndex(t=>plannedMilestoneState(t,events,history,plan.at)!=='done');
   return index>=0?{index,task:plan.tasks[index]}:null;
  },
  recordPlan(tasks){
   const k=planKey();
   if(!k||!validMilestoneTasks(tasks))return false;
   try{
    const previous=readPlan();
    if(previous&&JSON.stringify(previous.tasks)===JSON.stringify(tasks))return true;
    localStorage.setItem(k,JSON.stringify({at:Date.now(),tasks}));
    render();return true;
   }catch(_){return false;}
  },
  begin(name,revision){
   const finish=ledger.begin(name);
   return status=>finish(status,revision??(typeof planningSourceRevision==='function'?planningSourceRevision():''));
  }
 };
 const tabs=['plan','progress'].map(id=>({id,button:document.getElementById('map-'+id+'-tab'),panel:document.getElementById('map-'+id+'-view')}));
 function switchView(id,focus=false){
  if(!tabs.some(tab=>tab.id===id))return;
  for(const tab of tabs){
   const selected=tab.id===id;
   tab.button.setAttribute('aria-selected',String(selected));
   tab.button.tabIndex=selected?0:-1;
   tab.panel.hidden=!selected;
   if(selected&&focus)tab.button.focus({preventScroll:true});
  }
 }
 for(const [i,tab] of tabs.entries()){
  tab.button.addEventListener('click',()=>switchView(tab.id));
  tab.button.addEventListener('keydown',event=>{
   if(!['ArrowRight','ArrowLeft','Home','End'].includes(event.key))return;
   event.preventDefault();switchView(tabs[event.key==='Home'?0:event.key==='End'?1:1-i].id,true);
  });
 }
 window.drydockMapView={show:switchView};
 next.addEventListener('click',()=>{
  const step=window.drydockMilestones?.nextTask();
  if(step){document.dispatchEvent(new CustomEvent('drydock:review-model-milestone',{detail:{index:step.index}}));return;}
  document.dispatchEvent(new Event('drydock:continue-deployment'));
 });
 for(const name of ['drydock:workflow-changed','drydock:plan-memory-changed','drydock:target','drydock:repo','drydock:source-cleared','drydock:workspace-ready','drydock:draft'])
  document.addEventListener(name,render);
 const modelStatus=document.getElementById('status-model');
 if(modelStatus)new MutationObserver(render).observe(modelStatus,{attributes:true,attributeFilter:['data-ready']});
 render();
}
