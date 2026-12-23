'use strict';
// Project-scoped map entries contain summaries/confirmed excerpts, not transcripts.
const taskMapLimit=100;
const taskMapCredential=/(?:(?:password|secret|token|api.?key|private.?key)\s*[:=]\s*\S|-----BEGIN |(?:gh[pousr]_|github_pat_|AKIA|sk-)[a-z0-9_-]{10,})/i;
function taskMapString(value,max){
 return typeof value==='string'&&value.trim().length>0&&value.length<=max&&!/[\u0000-\u001f\u007f]/.test(value)&&!taskMapCredential.test(value)?value.trim():'';
}
function taskMapPath(value){
 return typeof value==='string'&&value.length<=120&&/^deploy\/(?:[a-zA-Z0-9][\w.-]*\/)*[a-zA-Z0-9][\w.-]*$/.test(value)?value:'';
}
function previewableTaskFile(path){
 return !!taskMapPath(path)&&/\.(?:md|txt|json|ya?ml|toml)$/i.test(path);
}
function validateTaskMapProposal(entries,known,count=0){
 if(!Array.isArray(entries)||!entries.length||entries.length>12||entries.length+count>taskMapLimit)return null;
 const names=new Set(),out=[];
 for(const item of entries){
  if(!item||typeof item!=='object'||Array.isArray(item))return null;
  const title=taskMapString(item.title,85),detail=taskMapString(item.detail,420);
  if(!title||!detail||names.has(title.toLowerCase()))return null;
  names.add(title.toLowerCase());
  const needs=item.needs??[];
  if(!Array.isArray(needs)||needs.length>6||needs.some(id=>typeof id!=='string'||!known.has(id)))return null;
  const file=item.file?taskMapPath(item.file):'';
  if(item.file&&!file)return null;
  out.push({title,detail,needs:[...new Set(needs)],file});
 }
 return out;
}
function taskMapReviewStamp(task,map,dependencies){
 return JSON.stringify([map.revision,map.target,map.tools.map(node=>[node.id,node.value]),map.memory.map(node=>[node.id,node.value]),
  task.title,task.detail,task.file,task.note,dependencies.map(node=>[node.id,node.status,node.value])]);
}
function buildDeploymentTaskMap(map,entries=[]){
 const ready=new Set(['confirmed','verified','reviewed','saved']);
 const result=[{id:'source',title:'Project source',value:map.repoFresh?'Source preview is current.':'Source preview not ready.',status:map.repoFresh?'confirmed':'planned'},
  {id:'target',title:'Deployment target',value:map.target,status:map.isVerified?'verified':'planned'},
  {id:'decisions',title:'Project decisions',value:map.question||(map.planReady||map.milestones.length?'No unanswered decision recorded.':'Start the deployment plan in Chat.'),needs:['source','target'],status:map.focus?'next':map.planReady||map.milestones.length?'confirmed':'planned'},
  ...map.tools,...map.memory,...map.milestones,...map.files];
 const ids=new Map(result.map(node=>[node.id,node]));
 for(const task of entries){
  const needs=task.needs.length?task.needs:['decisions'];
  const deps=needs.map(id=>ids.get(id));
  const unblocked=map.isVerified&&map.repoFresh&&map.planReady&&deps.every(node=>node&&ready.has(node.status));
  const fileReady=!task.file||map.readyFiles.includes(task.file);
  const stamp=taskMapReviewStamp(task,map,deps.filter(Boolean));
  const node={id:task.id,title:task.title,value:task.detail,path:task.file,evidence:task.note,needs,
   task:true,fileReady,unblocked,stamp,status:!unblocked?'blocked':!fileReady?'needs file':task.reviewed===stamp?'reviewed':'next'};
  ids.set(node.id,node);result.push(node);
 }
 return result;
}
if(typeof module!=='undefined')module.exports={taskMapPath,previewableTaskFile,buildDeploymentTaskMap,validateTaskMapProposal};
if(typeof document!=='undefined'){
 const body=document.getElementById('task-map-body'), panel=document.getElementById('panel-map');
 const storageKey=map=>map.key?map.key+':task-map.v1':'';
 let selection='',lastScope='',activeProposal=null,renderQueued=false,filterValue='';
 const snapshot=()=>window.drydockWorkflow.taskMapSnapshot();
 function read(map){
  const key=storageKey(map);
  if(!key)return [];
  try{
   const raw=JSON.parse(localStorage.getItem(key)||'[]');
   if(!Array.isArray(raw))return [];
   const ids=new Set([...map.milestones,...map.files,...map.tools,...map.memory].map(node=>node.id).concat(['source','target','decisions']));
   return raw.slice(0,taskMapLimit).flatMap(task=>{
    if(!task||typeof task!=='object'||typeof task.id!=='string'||!/^task-[a-f0-9-]{36}$/.test(task.id)||ids.has(task.id))return [];
    const title=taskMapString(task.title,85), detail=taskMapString(task.detail,420);
    if(!title||!detail||!Array.isArray(task.needs)||task.needs.length>6||
       task.needs.some(id=>typeof id!=='string'||!(/^(?:source|target|decisions|(?:choice|fact|plan|file|task)-[a-z0-9-]{1,62})$/).test(id)))return [];
    const file=task.file?taskMapPath(task.file):'';
    if(task.file&&!file)return [];
    ids.add(task.id);
    return [{id:task.id,title,detail,needs:task.needs,file,note:taskMapString(task.note,250),reviewed:typeof task.reviewed==='string'?task.reviewed.slice(0,9000):''}];
   });
  }catch(_){return [];}
 }
 function write(map,rows){
  if(!map.key||map.key!==snapshot().key||rows.length>taskMapLimit)return false;
  try{localStorage.setItem(storageKey(map),JSON.stringify(rows));}catch(_){return false;}
  schedule();return true;
 }
 function open(){window.drydockMapView?.show('plan');document.dispatchEvent(new CustomEvent('drydock:panel',{detail:'map'}));}
 function button(parent,label,onClick,css='rail-action'){
  const b=add('button',label,parent,css);b.type='button';b.addEventListener('click',onClick);return b;
 }
 function sendToChat(message,submit=false){
  selectWorkspaceTab('chat');promptInput.value=message;promptInput.focus({preventScroll:true});
  if(submit&&!lane.deployment.busy&&!checkingTarget)targetForm.requestSubmit();
 }
 function schedule(){
  if(renderQueued)return;
  renderQueued=true;
  queueMicrotask(()=>{renderQueued=false;if(!panel.hidden)render();});
 }
 function render(){
  const map=snapshot(), entries=read(map), nodes=buildDeploymentTaskMap(map,entries);
  if(lastScope!==map.key){selection='';filterValue='';lastScope=map.key;}
  const oldFocus=document.activeElement?.dataset?.mapNode;
  const memoryWasOpen=!!body.querySelector('.task-map-model-memory[open]');
  body.replaceChildren();
  const hero=add('header','',body,'task-map-hero');
  add('p','DEPLOYMENT WORKSPACE',hero,'task-map-kicker');
  add('h2',map.project,hero);
  add('p',map.key?'Live plan and saved project answers.':'Choose a target and project to start a task map.',hero,'muted');
  const groups=add('div','',body,'task-map-flow');
  groups.setAttribute('role','group');groups.setAttribute('aria-label','Deployment flow');
  const launch=[
   ['Source','source',map.repoFresh?'Ready':'Pending'],['Target','target',map.isVerified?'Verified':'Pending'],
   ['Decisions','decisions',map.question?'One open':map.milestones.length?'Saved':'Pending']
  ];
  for(const [title,id,status] of launch){
   const b=button(groups,'',()=>selectNode(id,true),'task-map-flow-node');
   b.dataset.mapNode=id;add('strong',title,b);add('small',status,b);
   b.setAttribute('aria-pressed',String(selection===id));
  }
  const details=add('div','',body,'task-map-inspector');details.setAttribute('aria-label','Selected map card');
  details.setAttribute('aria-live','polite');
  const memoryCount=map.tools.length+map.memory.length;
  const taskCount=map.milestones.length+map.files.length+entries.length;
  const counts=add('div','',body,'task-map-counts');
  add('span',memoryCount+' saved decisions',counts);
  add('span',taskCount+' tasks and files',counts);
  if(map.question){
   const line=add('div','',body,'task-map-next');
   add('strong','Next in Chat',line);add('p',map.question,line);
   button(line,'Continue in Chat',()=>sendToChat('continue',true));
  }
  if(map.note){
   const note=add('details','',body,'task-map-note');add('summary','Project handoff note',note);add('p',map.note,note);
  }
  if(map.modelMemory){
   const brief=add('details','',body,'task-map-note task-map-model-memory');
   brief.open=memoryWasOpen;
   add('summary','Model memory',brief);
   add('p','This is the project brief Drydock sends to the model when planning. It is not the full chat.',brief,'muted');
   const copy=add('pre',map.modelMemory,brief);
   copy.style.whiteSpace='pre-wrap';
  }
  const refs=new Map(nodes.map(node=>[node.id,node]));
  function renderDetail(node){
   details.replaceChildren();
   if(!node){add('p','Focus, hover over, or select a card to inspect it.',details,'muted');return;}
   add('strong',node.title,details);add('span',node.status,details,'task-map-badge '+node.status.replace(' ','-'));
   add('p',node.value,details);
   if(node.path){add('small','Deployment file',details,'task-map-kicker');add('code',node.path,details);}
   if(node.evidence){
    add('small',node.task||node.id.startsWith('plan-')?'Saved task note':'What you told Drydock',details,'task-map-kicker');
    add('blockquote',node.evidence,details);
   }else if(node.id.startsWith('choice-')||node.id.startsWith('fact-')){
    add('small','The saved value is shown above. No original wording was recorded for this older choice.',details,'muted');
   }
   if(node.needs?.length){
    add('small','Depends on',details,'task-map-kicker');
    add('p',node.needs.map(id=>refs.get(id)?.title||'(changed or removed dependency)').join(' → '),details,'muted');
   }
   const modelFeatures={'project-files':'Project files','deployment-files':'Deployment files',tools:'Tool Library',cloud:'Cloud Platforms',status:'Server status',terminal:'Terminal',map:'Task map'};
   if(node.id.startsWith('model-task-')&&node.status==='next'&&Object.hasOwn(modelFeatures,node.feature)&&node.feature!=='map'){
    button(details,'Open '+modelFeatures[node.feature],()=>{
     const now=snapshot();
     const current=now.milestones.find(item=>item.id===node.id);
     if(now.key!==map.key||now.revision!==map.revision||current?.status!=='next'||current.feature!==node.feature)return;
     showWorkspaceFromChat(node.feature,'',{receipt:false});
    });
   }
   if(node.path&&map.readyFiles.includes(node.path))
    button(details,'Open local draft',()=>{if(snapshot().key===map.key&&snapshot().readyFiles.includes(node.path))openWorkspaceTab(node.path,node.path.split('/').at(-1));});
   if(node.id.startsWith('file-')&&node.status==='next')button(details,'Preview next draft',()=>sendToChat('prepare next draft',true));
   if(node.task){
    if(!node.fileReady){
     add('p','Save the required draft in Deployment files before marking this task reviewed.',details,'muted');
     const standard=map.files.find(file=>file.path===node.path);
     if(node.unblocked&&standard?.status==='next')button(details,'Preview required file',()=>sendToChat('prepare next draft',true));
     else if(node.unblocked&&!standard&&previewableTaskFile(node.path)&&validServerDraftPath(node.path))
      button(details,'Preview required file',()=>{
       const current=()=>{
        const now=snapshot();
        if(now.key!==map.key)return false;
        const fresh=buildDeploymentTaskMap(now,read(now)).find(row=>row.id===node.id);
        return fresh?.status==='needs file'&&fresh.stamp===node.stamp;
       };
       if(current())window.drydockWorkflow.prepareTaskDraft({title:node.title,path:node.path,detail:node.value,note:node.evidence,current});
      });
    }
    button(details,'Ask Chat about this task',()=>sendToChat('Help me with this deployment task: '+node.title,true));
    const form=add('form','',details,'task-map-note-form');
    const input=add('textarea','',form);input.maxLength=250;input.rows=2;input.value=node.evidence||'';input.setAttribute('aria-label','Task memory note');input.placeholder='Add a non-secret decision or milestone note';
    const save=add('button','Save task note',form,'rail-action');save.type='submit';
    const result=add('small','',form);result.setAttribute('role','status');
    form.addEventListener('submit',event=>{
     event.preventDefault();
     const now=snapshot(),note=taskMapString(input.value.trim().replace(/[\r\n\t]+/g,' '),250);
     if(now.key!==map.key)return;
     if(input.value.trim()&&!note){result.textContent='Remove secrets or shorten the note.';return;}
     const current=read(now);
     if(write(now,current.map(task=>task.id===node.id?{...task,note,reviewed:task.note===note?task.reviewed:''}:task)))result.textContent='Task note saved.';
    });
    if(node.status==='next')button(details,'Mark task reviewed',()=>{
     const now=snapshot(), current=read(now);
     if(now.key!==map.key)return;
     const live=buildDeploymentTaskMap(now,current).find(row=>row.id===node.id);
     if(live?.status==='next'&&live.stamp===node.stamp)write(now,current.map(task=>task.id===node.id?{...task,reviewed:live.stamp}:task));
    });
   }
  }
  function selectNode(id,focus=false){
   selection=id;
   for(const b of body.querySelectorAll('[data-map-node]'))b.setAttribute('aria-pressed',String(b.dataset.mapNode===id));
   renderDetail(refs.get(id));
   if(focus)details.scrollIntoView({block:'nearest'});
  }
  for(const b of groups.querySelectorAll('[data-map-node]')){
   b.addEventListener('pointerenter',()=>renderDetail(refs.get(b.dataset.mapNode)));
   b.addEventListener('focus',()=>renderDetail(refs.get(b.dataset.mapNode)));
  }
  function section(title,items,expanded){
   if(!items.length)return;
   const box=add('details','',body,'task-map-group');box.open=expanded||items.some(node=>node.id===selection);
   add('summary',title+' · '+items.length,box);
   const list=add('ol','',box,'task-map-branch');
   for(const node of items){
    const row=add('li','',list);
    const b=button(row,'',()=>selectNode(node.id,true),'task-map-card');
    b.dataset.mapNode=node.id;b.title=node.value;
    b.setAttribute('aria-pressed',String(node.id===selection));
    add('strong',node.title,b);add('small',node.status,b,'task-map-badge '+node.status.replace(' ','-'));
    if(node.path||!node.task)add('span',node.path||(node.id.startsWith('choice-')||node.id.startsWith('fact-')?node.value:node.needs?.length?'Depends on '+(refs.get(node.needs[0])?.title||'a prior task'):'') ,b,'muted');
    b.addEventListener('pointerenter',()=>renderDetail(node));
    b.addEventListener('focus',()=>renderDetail(node));
   }
  }
  if(taskCount>12){
   const filter=add('input','',body,'task-map-filter');filter.type='search';filter.value=filterValue;
   filter.placeholder='Find a task or file';filter.setAttribute('aria-label','Filter tasks and files');
   const apply=()=>{
    filterValue=filter.value;
    const query=filterValue.trim().toLowerCase();
    for(const b of body.querySelectorAll('.task-map-branch [data-map-node]')){
     const row=refs.get(b.dataset.mapNode);
     b.closest('li').hidden=!!query&&![row.title,row.value,row.path,row.status].some(value=>value?.toLowerCase().includes(query));
    }
   };
   filter.addEventListener('input',apply);queueMicrotask(apply);
  }
  section('Saved decisions',[...map.tools,...map.memory],true);
  section('Plan milestones',map.milestones,true);
  section('Deployment files',map.files,true);
  section('Additional tasks',nodes.filter(n=>n.task),true);
  const helpers=add('div','',body,'task-map-actions');
  if(map.key){
   button(helpers,'Suggest tasks in Chat',()=>sendToChat('Suggest additional deployment tasks',true));
   button(helpers,'Add a task',()=>sendToChat('Add task: '));
  }
  renderDetail(refs.get(selection));
  if(oldFocus)body.querySelector('[data-map-node="'+oldFocus+'"]')?.focus({preventScroll:true});
 }
 function proposalScope(map,entries){
  return JSON.stringify([map.key,map.revision,map.isVerified,map.question,map.modelMemory,map.tools,map.memory,map.milestones,map.files,entries]);
 }
 function showProposal(card,map,items,scope){
  const status=card.querySelector('.message-text');
  status.textContent=items.length+' proposed task'+(items.length===1?'':'s')+'. Review before adding them to the project.';
  const list=add('ol','',card,'repo-signals');
  for(const item of items){
   const li=add('li',item.title,list);add('small',item.detail,li,'muted');
   if(item.file)add('code',item.file,li);
  }
  const approve=button(card,'Add tasks to map',()=>{
   const now=snapshot(),current=read(now);
   if(proposalScope(now,current)!==scope){status.textContent='This map changed. Ask for a fresh proposal.';approve.disabled=true;return;}
   const known=new Set(buildDeploymentTaskMap(now,current).map(node=>node.id));
   const checked=validateTaskMapProposal(items,known,current.length);
   if(!checked){status.textContent='The tasks could not be added. Nothing changed.';return;}
   const names=new Set(buildDeploymentTaskMap(now,current).map(node=>node.title.toLowerCase()));
   const fresh=checked.filter(item=>!names.has(item.title.toLowerCase()));
   if(!fresh.length){status.textContent='Those tasks are already on the map.';approve.disabled=true;return;}
   const additions=fresh.map(item=>({...item,id:'task-'+crypto.randomUUID(),note:'',reviewed:''}));
   if(!write(now,[...current,...additions])){status.textContent='The task map could not be saved.';return;}
   status.textContent=additions.length+' added to the project task map. No files were created or run.';
   approve.disabled=true;selection=additions[0].id;open();
  });
 }
 function handleChat(message){
  const addOne=message.match(/^add (?:a )?task\s*:\s*(.+)$/i);
  const update=message.match(/^(?:update|revise) task\s*:\s*(.+)$/i);
  const more=/^(?:(?:please|can you|could you) )?(?:(?:suggest|propose|plan|create|break down)(?: (?:some|more|additional|the|a|our|this|new|deployment|plan|into))* (?:tasks|task list|milestones))(?:\s*[:—-]\s*.+)?[.!?]?$/i.test(message);
  if(!addOne&&!more&&!update)return false;
  const map=snapshot(), entries=read(map), flow=window.drydockWorkflow.chatContext();
  showMessage(thread,'user',message);
  const card=showMessage(thread,'assistant','');
  const status=card.querySelector('.message-text');
  if(!map.key||!map.repoFresh||!map.isVerified){
   status.textContent='Choose a verified target and preview a project before adding deployment tasks.';return true;
  }
  if(!update&&entries.length>=taskMapLimit){status.textContent='This project has reached 100 additional tasks.';return true;}
  const scope=proposalScope(map,entries), knownMap=buildDeploymentTaskMap(map,entries);
  if(update){
   const [name,detail,inputFile]=update[1].split(/\s+\|\s+/,3);
   const prior=entries.find(item=>item.title.toLowerCase()===name.trim().toLowerCase());
   const change=taskMapString(detail,420);
   const file=inputFile===undefined?prior?.file:inputFile==='none'?'':taskMapPath(inputFile);
   if(!prior||!change||inputFile&&inputFile!=='none'&&!file){
    status.textContent='Use “Update task: exact title | new description | optional deploy/file”.';return true;
   }
   status.textContent='Proposed update · '+prior.title;
   add('p',change,card);if(file)add('code',file,card);
   const confirm=button(card,'Save task update',()=>{
    const now=snapshot(),current=read(now);
    if(proposalScope(now,current)!==scope){status.textContent='This map changed. Ask for a fresh update.';confirm.disabled=true;return;}
    if(write(now,current.map(task=>task.id===prior.id?{...task,detail:change,file,reviewed:''}:task))){
     status.textContent='Task updated. Its previous review was cleared.';confirm.disabled=true;selection=prior.id;open();
    }
   });
   return true;
  }
  if(addOne){
   const [title,detail=title,file='']=addOne[1].split(/\s+\|\s+/,3);
   const items=validateTaskMapProposal([{title,detail,file}],new Set(knownMap.map(node=>node.id)),entries.length);
   if(items)showProposal(card,map,items,scope);
   else status.textContent='Use a short task title and optional description. Don’t include credentials.';
   return true;
  }
  activeProposal?.abort();const controller=new AbortController();activeProposal=controller;
  status.textContent='Drydock is outlining the next deployment tasks…';
  const evidence=knownMap.slice(0,16).map(({id,title,status})=>[id,title.slice(0,54),status]);
  const input={request:message.slice(0,360),map:evidence,remaining:Math.min(12,taskMapLimit-entries.length)};
  const encode=()=>JSON.stringify(input);
  while(evidence.length&&new TextEncoder().encode(encode()).length>2100)evidence.pop();
  const request=encode();
  void (async()=>{
   try{
    const result=await localPost('/api/conversation',{mode:'deployment',phase:'prepare',guide:'task-map',target:project.target,
     ...projectSourceContext(),...currentRepoReview(),...(flow.memory?{memory:flow.memory}:{}),
     messages:[{role:'user',content:request}]},controller.signal);
    if(controller.signal.aborted||!card.isConnected||proposalScope(snapshot(),read(snapshot()))!==scope)return;
    const raw=JSON.parse(result.reply.trim().replace(/^\x60{3}(?:json)?\s*|\s*\x60{3}$/gi,''));
    const items=validateTaskMapProposal(raw,new Set(evidence.map(node=>node[0])),entries.length);
    if(!items)throw Error('invalid task proposal');
    showProposal(card,map,items,scope);
   }catch(_){if(!controller.signal.aborted)status.textContent='No reviewable task proposal came back. You can retry or say “Add task: …”.';}
   finally{if(activeProposal===controller){activeProposal=null;if(status.textContent==='Drydock is outlining the next deployment tasks…')status.textContent='The task context changed. No proposal was added.';}}
  })();
  return true;
 }
 function contextNote(){
  const map=snapshot();
  const entries=read(map);
  if(!entries.length)return '';
  const nodes=buildDeploymentTaskMap(map,entries).filter(node=>node.task);
  const selected=nodes.find(node=>node.id===selection),next=nodes.find(node=>node.status==='next');
  return ['Task map: '+nodes.length+' additional tasks; '+nodes.filter(node=>node.status==='reviewed').length+' reviewed.',
   ...[...new Set([selected,next].filter(Boolean))].map(node=>
    [node.title,node.status,node.value,node.path?'Required draft: '+node.path:'',node.evidence?'User note: '+node.evidence:''].filter(Boolean).join(' · '))
  ].join('\n').slice(0,900);
 }
 window.drydockTaskMap={handleChat,contextNote};
 for(const event of ['drydock:workflow-changed','drydock:plan-memory-changed','drydock:drafts-changed','drydock:workspace-ready','drydock:source-cleared','drydock:repo','drydock:workspace-reset','drydock:panel'])
  document.addEventListener(event,schedule);
 document.querySelector('[data-panel-toggle=map]').addEventListener('click',schedule);
 window.addEventListener('storage',event=>{if(event.key?.startsWith('drydock.'))schedule();});
}
