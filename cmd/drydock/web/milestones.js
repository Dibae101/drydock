'use strict';
const milestoneOperations=Object.freeze({
 'source-review':['preview','Reading source'],
 'target-check':['infrastructure','Checking target'],
 'infra-check':['infrastructure','Checking infrastructure'],
 'infra-draft':['infrastructure','Preparing infrastructure draft'],
 'ci-check':['build','Checking build tool'],
 'ci-draft':['build','Preparing CI draft'],
 'delivery-draft':['delivery','Preparing delivery draft'],
 'rehearsal':['delivery','Running isolated rehearsal'],
 'release':['delivery','Running approved release'],
 'health-check':['monitoring','Checking health']
});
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
  const scope=getScope();
  if(!scope)return ()=>{};
  const token=Symbol(name);
  const event={name,scope,at:now()};
  active.set(token,event);notify();
  return (status,revision='')=>{
   if(!active.delete(token))return;
   if(scope===getScope()&&outcomes.has(status)){
    const row={name,status,at:now(),revision:/^[a-f0-9]{12,64}$/i.test(revision)?revision.slice(0,12):''};
    try{storage.setItem(storageKey(scope),JSON.stringify([...read(scope),row].slice(-40)));}catch(_){}
   }
   notify();
  };
 }
 const events=()=>[...active.values()].filter(a=>a.scope===getScope());
 const history=()=>read(getScope());
 return {begin,events,history};
}

if(typeof module!=='undefined'&&module.exports)module.exports={makeMilestoneLedger,milestoneOperations};
if(typeof document!=='undefined'){
 const rail=document.getElementById('deployment-map-rail');
 const list=document.getElementById('milestone-stage-list');
 const live=document.getElementById('milestone-live');
 const next=document.getElementById('milestone-chat-next');
 const stages=[
  ['preview','Preview','Source and target are reviewed before planning.','M4 5h16v14H4zM7 9h10m-10 4h6'],
  ['infrastructure','Infrastructure','Choose how to prepare or reuse the target.','m12 3 8 4-8 4-8-4zm-8 9 8 4 8-4m-16 5 8 4 8-4'],
  ['build','CI / build','Build and test a versioned artifact.','M5 5h7v5H5zM12 10l6 5m-1-3 2 3-3 2m-4 2h7'],
  ['delivery','Delivery','Review drafts, rehearse, and approve the exact release.','M4 6h16v11H4zM8 12h8m-3-3 3 3-3 3'],
  ['monitoring','Monitoring','Choose health checks, logs, or observability tools.','M3 13h5l3-6 3 11 3-5h4']
 ];
 const labels={done:'Completed',failed:'Failed',unverified:'Not verified','rolled-back':'Previous release restored'};
 const scope=()=>{
  if(!project.repo||!project.planSession)return '';
  const fingerprint=project.probe?.sshScope||draftProfiles?.[project.target]||'';
  if(['server','aws','azure'].includes(project.target)&&!fingerprint)return '';
  return project.planSession+':'+JSON.stringify([project.repo.toLowerCase(),project.target,fingerprint]);
 };
 const ledger=makeMilestoneLedger(localStorage,scope,render);
 function icon(parent,path){
  const svg=document.createElementNS('http://www.w3.org/2000/svg','svg');
  svg.setAttribute('viewBox','0 0 24 24');svg.setAttribute('aria-hidden','true');
  const shape=document.createElementNS('http://www.w3.org/2000/svg','path');
  shape.setAttribute('d',path);svg.append(shape);parent.append(svg);
 }
 function render(){
  const plan=window.drydockWorkflow?.taskMapSnapshot?.();
  const events=ledger.events(), history=ledger.history();
  const current=events.at(-1), liveStage=current?milestoneOperations[current.name][0]:'';
  rail.dataset.running=liveStage;
  if(liveStage)rail.querySelector('.map-live-mark path').setAttribute('d',stages.find(s=>s[0]===liveStage)[3]);
  rail.title=current?milestoneOperations[current.name][1]:'Deployment map';
  rail.setAttribute('aria-label',current?'Deployment map: '+milestoneOperations[current.name][1]:'Deployment map');
  live.textContent=current?milestoneOperations[current.name][1]+'…':'No tracked task is running.';
  next.disabled=!project.repo;
  const expanded=new Set([...list.querySelectorAll('details[open]')].map(row=>row.dataset.stage));
  list.replaceChildren();
  const choiceMap=Object.fromEntries((plan?.tools||[]).map(entry=>[entry.id.replace(/^choice-/,''),entry.value]));
  for(const [id,title,description,path] of stages){
   const choice=id==='preview'?(project.repoFresh?'Source preview loaded':project.repo?'Refresh the saved source preview':'No source selected'):choiceMap[id]||'No confirmed choice';
   const running=events.filter(x=>milestoneOperations[x.name][0]===id).at(-1);
   const remembered=history.filter(x=>milestoneOperations[x.name][0]===id).slice(-3).reverse();
   const row=document.createElement('details');row.className='milestone-stage';row.dataset.stage=id;row.open=expanded.has(id);list.append(row);
   const summary=add('summary','',row,'milestone-summary');
   const glyph=add('span','',summary,'milestone-icon');icon(glyph,path);
   const copy=add('span','',summary,'milestone-copy');
   add('strong',title,copy);
   const last=remembered[0];
   add('small',running?milestoneOperations[running.name][1]+'…':choice+(last?' · Last: '+labels[last.status].toLowerCase():''),copy,running?'milestone-running':'');
   add('span','›',summary,'milestone-chevron').setAttribute('aria-hidden','true');
   const body=add('div','',row,'milestone-detail');add('p',description,body);
   if(remembered.length){
    const receipts=add('ul','',body,'milestone-receipts');
    for(const receipt of remembered){
     const when=new Date(receipt.at).toLocaleString();
     add('li',milestoneOperations[receipt.name][1]+' · '+labels[receipt.status]+' · '+when+(receipt.revision?' · '+receipt.revision:''),receipts);
    }
   }else add('p','No recorded result for this stage yet.',body,'muted');
  }
 }
 window.drydockMilestones={
  begin(name){
   const finish=ledger.begin(name);
   return status=>finish(status,typeof planningSourceRevision==='function'?planningSourceRevision():'');
  }
 };
 const tabs=['progress','plan'].map(id=>({id,button:document.getElementById('map-'+id+'-tab'),panel:document.getElementById('map-'+id+'-view')}));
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
 next.addEventListener('click',()=>document.dispatchEvent(new Event('drydock:continue-deployment')));
 for(const name of ['drydock:workflow-changed','drydock:plan-memory-changed','drydock:target','drydock:repo','drydock:source-cleared','drydock:workspace-ready','drydock:draft'])
  document.addEventListener(name,render);
 render();
}
