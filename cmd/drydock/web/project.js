'use strict';
const entryPage=document.getElementById('project-entry'), workspacePage=document.getElementById('project-workspace');
const resumeProject=document.getElementById('resume-project');
const titleProject=document.getElementById('project-title'), stagesProject=document.getElementById('project-stages');
const listTools=document.getElementById('tool-list');
const stateKey='drydock.project.v1';
const safeName=/^[A-Za-z0-9][A-Za-z0-9_.-]{0,99}\/[A-Za-z0-9][A-Za-z0-9_.-]{0,99}$/;
const project={target:'',repo:'',probe:null,pending:false,repoFresh:false,draft:false};
function loadProject(){
 try{
  const saved=JSON.parse(localStorage.getItem(stateKey)||'null');
  if(!saved)return;
  if(Object.hasOwn(targetNames,saved.target))project.target=saved.target;
  if(typeof saved.repo==='string'&&safeName.test(saved.repo))project.repo=saved.repo;
 }catch(_){}
}
function saveProject(){
 try{localStorage.setItem(stateKey,JSON.stringify({target:project.target,repo:project.repo}));}catch(_){}
 resumeProject.hidden=!project.target&&!project.repo;
 document.getElementById('start-project').hidden=!resumeProject.hidden;
}
function renderProject(){
 titleProject.textContent=project.repo||'Deployment plan';
 const target=project.target?targetNames[project.target]:'No target selected';
 const stages=[
  ['Server',project.pending?'Checking':project.probe?.reachable?'Connected':project.target?'Needs check':'Choose target',target,project.probe?.reachable?'done':project.pending?'active':'waiting'],
  ['Repository',project.repoFresh?'Previewed':project.repo?'Saved · preview again':'Add GitHub URL',project.repo||'Public GitHub repository',project.repoFresh?'done':'waiting'],
  ['Deployment files',project.draft?'Draft reviewed':'No verified plan',project.draft?'Docker playbook · review only':'Propose a change after discovery',project.draft?'active':'waiting'],
  ['Dry run and approval','Not run','Requires a validated plan','waiting'],
  ['Deploy and verify','Not started','No server change applied','waiting']
 ];
 stagesProject.replaceChildren();
 for(const [label,state,note,kind] of stages){
  const li=add('li','',stagesProject,'project-stage '+kind);
  const head=add('div','',li,'project-stage-row');add('strong',label,head);add('span',state,head,'project-chip');
  add('small',note,li);
 }
}
const toolsCatalog=[
 {id:'docker',name:'Docker & Compose',icon:'◫',desc:'Container runtime and stack orchestration.'},
 {id:'jenkins',name:'Jenkins',icon:'⌘',desc:'CI pipelines and build automation.'},
 {id:'java',name:'Java',icon:'◇',desc:'Runtime prerequisite for many Java workloads.'}
];
function toolObservation(tool){
 const r=project.probe;
 if(!r?.reachable)return 'Not checked';
 if(tool.id==='docker'&&r.dockerVersion)return 'Installed · '+r.dockerVersion;
 return r.tools?.[tool.id]?'Found on server':'Not detected on server';
}
function showTool(id){
 if(id==='docker'){showDockerReview();return;}
 const tool=toolsCatalog.find(v=>v.id===id);if(!tool)return;
 selectWorkspaceTab('chat');
 const card=showMessage(thread,'assistant','Tool review · '+tool.name);
 add('p',tool.desc,card);
 add('p','Target: '+(project.target?targetNames[project.target]:'none selected')+' · '+toolObservation(tool),card);
 add('p',id==='jenkins'?'Before an install can be approved, Drydock needs a compatible Java runtime, a pinned Jenkins source, and a locally validated installer.':'Select the runtime version and target OS before drafting an install.',card);
 add('small','Install unavailable · no validated recipe or dry run. No changes made.',card,'muted');
 card.scrollIntoView({block:'nearest'});
}
function renderTools(){
 listTools.replaceChildren();
 for(const tool of toolsCatalog){
  const item=add('article','',listTools,'catalog-card');
  const icon=add('span',tool.icon,item,'catalog-icon');icon.setAttribute('aria-hidden','true');
  const body=add('div','',item,'catalog-body');
  add('strong',tool.name,body);
  add('small',toolObservation(tool),body,'catalog-status');
  add('small',tool.id==='docker'?'Draft available':'Install not wired',body,'muted');
  const btn=add('button',tool.id==='docker'?'Review draft':'View requirements',body,'rail-action');
  btn.type='button';btn.setAttribute('aria-label',(tool.id==='docker'?'Review Docker draft':'View '+tool.name+' requirements'));
  btn.addEventListener('click',()=>showTool(tool.id));
 }
}
function enterProject(resume=false){
 entryPage.hidden=true;workspacePage.hidden=false;selectWorkspaceTab('chat');
 if(resume&&project.repo&&!project.repoFresh)pendingRepo='https://github.com/'+project.repo;
 if(resume&&(project.target||project.repo)&&!checkedTarget){
  const card=showMessage(thread,'assistant','Your project is saved. Let’s recheck the target before continuing'+(project.repo?' with '+project.repo:'')+'.');
  suggestTargets(card,project.target);
 }
 promptInput.focus();
}
document.getElementById('start-project').addEventListener('click',()=>enterProject());
resumeProject.addEventListener('click',()=>enterProject(true));
document.getElementById('return-entry').addEventListener('click',()=>{showSide(false);workspacePage.hidden=true;entryPage.hidden=false;(resumeProject.hidden?document.getElementById('start-project'):resumeProject).focus();});
for(const btn of document.querySelectorAll('[data-starter]'))btn.addEventListener('click',()=>{promptInput.value=btn.dataset.starter;promptInput.focus();});
document.getElementById('starter-tools').addEventListener('click',()=>{const first=listTools.querySelector('button');first?.scrollIntoView({block:'nearest'});first?.focus();});
document.addEventListener('drydock:target',({detail})=>{
 if(project.target!==detail.target)project.draft=false;
 Object.assign(project,{target:detail.target,probe:detail.report,pending:detail.pending});
 saveProject();renderProject();renderTools();
});
document.addEventListener('drydock:repo',({detail})=>{
 if(!safeName.test(detail.Repo))return;
 if(project.repo!==detail.Repo)project.draft=false;
 project.repo=detail.Repo;project.repoFresh=true;
 saveProject();renderProject();
});
document.addEventListener('drydock:draft',()=>{project.draft=true;renderProject();});
document.addEventListener('drydock:tool',({detail})=>showTool(detail));
loadProject();saveProject();renderProject();renderTools();
if(location.hash==='#workspace')enterProject();
