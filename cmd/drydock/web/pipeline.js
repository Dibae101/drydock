'use strict';
{
 const textByStep=[
  {id:'infrastructure',title:'Infrastructure',question:'Are we using your existing target as-is, or managing infrastructure as code?',choices:[
   ['existing','Use existing infrastructure'],['pulumi','Pulumi'],['opentofu','OpenTofu'],['terraform','Terraform'],['ansible','Ansible host setup']]},
  {id:'build',title:'CI and build',question:'What should build and test the release?',choices:[
   ['github-actions','GitHub Actions'],['jenkins','Jenkins'],['gitlab-runner','GitLab CI'],['manual','Use a manually verified artifact']]},
  {id:'delivery',title:'Delivery',question:'How should the tested artifact reach the target?',choices:[
   ['docker','Docker & Compose'],['argocd','Argo CD'],['flux','Flux'],['native','Native service or existing CD']]},
  {id:'monitoring',title:'Monitoring',question:'What should we use to observe the deployment?',choices:[
   ['prometheus','Prometheus'],['grafana','Grafana'],['otel','OpenTelemetry'],['existing','Use existing monitoring']]}
 ];
 const storagePrefix='drydock.pipeline.v1:';
 let activeCard=null;
 function planKey(){return serverDraftKey?storagePrefix+serverDraftKey:null;}
 function planChoices(storage){
  try{
   const raw=storage?JSON.parse(localStorage.getItem(storage)||'{}'):{};
   return Object.fromEntries(textByStep.filter(step=>step.choices.some(([value])=>value===raw?.[step.id])).map(step=>[step.id,raw[step.id]]));
  }catch(_){return {};}
 }
 function action(card,label,run){
  const button=add('button',label,card,'rail-action');
  button.type='button';button.addEventListener('click',run);return button;
 }
 const nextButton=document.getElementById('project-next-step');
 const releaseSteps=[
  {id:'target',title:'Verify the target'},
  {id:'repository',title:'Preview the repository'},
  ...textByStep,
  {id:'prepare',title:'Prepare deployment files'},
  {id:'approval',title:'Dry run and approve'},
  {id:'deploy',title:'Deploy and verify'}
 ];
 const helpFor={
  target:'Choose This computer or configure your AWS or Azure VM, then run the read-only connection check.',
  repository:'In deployment chat, enter the GitHub URL and wait for the repository preview. For a private repo, register its local checkout first.',
  infrastructure:'Choose whether to use the existing target or an infrastructure-as-code tool.',
  build:'Choose what will build and test this release, such as Jenkins or a manually verified artifact.',
  delivery:'Choose how the artifact reaches the selected target, such as Docker & Compose.',
  monitoring:'Choose how to observe the deployment.',
  prepare:'Review the exact files and tools for this project. Drafts do not apply to the server.',
  approval:'Review and rehearse the exact changes on the selected target. This preview has tool checks and install review, but no general release executor.',
  deploy:'This preview cannot approve or launch an app release from this workflow. A verified external run can appear separately as evidence.'
 };
 function current(){
  if(!project.probe?.reachable||!project.target||project.pending)return 'target';
  if(!project.repoFresh||!project.repo)return 'repository';
  const key=planKey();
  if(!key)return 'infrastructure';
  const choices=planChoices(key);
  return textByStep.find(step=>!Object.hasOwn(choices,step.id))?.id||'prepare';
 }
 function rank(id){return releaseSteps.findIndex(stage=>stage.id===id);}
 function showGate(feature,stage){
  document.dispatchEvent(new CustomEvent('drydock:feature-locked',{detail:{
   feature,reason:helpFor[stage],resumeLabel:stage==='approval'||stage==='deploy'?'Open release plan':'Go to the next step'
  }}));
 }
 function block(feature){
  const required={tools:'prepare',integrations:'prepare',files:'prepare',terminal:'repository',deployment:'prepare'}[feature];
  if(!required)return false;
  const stage=current();
  if(rank(stage)>=rank(required))return false;
  showGate(feature,stage);return true;
 }
 function wouldBlock(feature){
  const required={tools:'prepare',integrations:'prepare',files:'prepare',terminal:'repository'}[feature];
  return !!required&&rank(current())<rank(required);
 }
 function chooseDelivery(method){
  const at=current();
  if(rank(at)<rank('delivery')){showGate('deployment',at);return false;}
  const key=planKey();if(!key)return false;
  const choices=planChoices(key);
  const delivery=method==='docker'?'docker':'native';
  if(choices.delivery===delivery)return true;
  if(at!=='delivery'){showGate('deployment','delivery');return false;}
  try{localStorage.setItem(key,JSON.stringify({...choices,delivery}));}
  catch(_){return false;}
  project.method=method;project.draft=false;renderTools();render();
  selectDraftScope(project.target,project.repo,project.probe?.reachable&&!project.pending);
  writeGuide();return false;
 }
 function render(){
  const at=current(), atIndex=rank(at), choices=planChoices(planKey());
  nextButton.textContent=at==='target'?'Start workflow':at==='prepare'?'Review deployment plan':'Continue: '+releaseSteps[atIndex].title;
  document.getElementById('starter-pipeline').textContent=at==='target'?'Start workflow':'Continue workflow';
  stagesProject.replaceChildren();
  for(const [i,stage] of releaseSteps.entries()){
   const state=i<atIndex?'done':i===atIndex?'active':'locked';
   const row=add('li','',stagesProject,'project-stage '+state);
   const head=add('button','',row,'project-stage-row project-stage-button');
   head.type='button';
   if(state==='active')head.setAttribute('aria-current','step');
   if(state==='locked')head.title='Locked · Open troubleshooting';
   add('strong',(i+1)+'. '+stage.title,head);
   add('span',state==='done'?'Done':state==='active'?'Next':'Locked',head,'project-chip');
   if(state==='active')add('small',helpFor[stage.id],row);
   if(state==='done'&&choices[stage.id])add('small',stage.choices.find(([v])=>v===choices[stage.id])?.[1]||'',row);
   head.addEventListener('click',()=>state==='locked'?showGate('deployment',at==='prepare'&&i===atIndex+1?'approval':at==='prepare'?'deploy':at):writeGuide());
  }
  document.querySelectorAll('[data-panel-toggle],#terminal-toggle').forEach(button=>{
   button.classList.toggle('workflow-locked',wouldBlock(button.dataset.panelToggle||'terminal'));
   const original=button.dataset.workflowOriginalTitle||(button.dataset.workflowOriginalTitle=button.title);
   button.title=button.classList.contains('workflow-locked')?'Locked · '+original+' · click for help':original;
  });
 }
 window.drydockWorkflow={block,wouldBlock,chooseDelivery,render};
 nextButton.addEventListener('click',()=>{document.dispatchEvent(new Event('drydock:close-setup'));writeGuide();});
 function focusChat(){selectWorkspaceTab('chat');}
 function writeGuide(){
  focusChat();activeCard?.remove();
  if(!project.target||!project.probe?.reachable||project.pending){
   const card=showMessage(thread,'assistant','Step 1 · Choose and verify the server you want to deploy to.');
   activeCard=card;suggestTargets(card,project.target&&draftProfiles?.[project.target]?project.target:'');
   add('p','Connection checks are read-only. We’ll choose tools together after seeing what the project needs.',card,'muted');
   return;
  }
  if(!project.repoFresh){
   const card=showMessage(thread,'assistant','Step 2 · Share the GitHub URL so we can check the project’s stack. Private repositories need a registered local checkout.');
   activeCard=card;
   if(project.repo)action(card,'Preview '+project.repo,()=>{if(!lane.deployment.busy)scanRepo('https://github.com/'+project.repo);});
   return;
  }
  const key=planKey();
  if(!key){
   activeCard=showMessage(thread,'assistant','The target is connected, but its saved workspace is not ready. Reopen the deployment plan once the workspace loads.');
   return;
  }
  const choices=planChoices(key);
  const next=textByStep.find(step=>!Object.hasOwn(choices,step.id));
  const lines=textByStep.filter(step=>Object.hasOwn(choices,step.id));
  const line=(step)=>step.choices.find(([value])=>value===choices[step.id])?.[1]||'';
  const card=showMessage(thread,'assistant',next?
   'Step '+(textByStep.indexOf(next)+3)+' · '+next.title+'\n'+next.question:
   'Deployment plan ready for review · No deployment has run.');
  activeCard=card;
  add('small',targetNames[project.target]+' · '+project.repo,card,'muted');
  if(project.target==='aws'&&(next?.id==='infrastructure'||!next))
   action(card,'Review AWS security setup',showAWSSecurity);

  if(lines.length){
   const list=add('ul','',card,'repo-signals');
   for(const step of lines)add('li',step.title+': '+line(step),list);
  }
  if(next){
   const buttons=add('div','',card,'suggested-targets');
   for(const [value,label] of next.choices)action(buttons,label,()=>{
    if(planKey()!==key||!project.probe?.reachable)return;
    if(current()!==next.id)return;
    try{localStorage.setItem(key,JSON.stringify({...planChoices(key),[next.id]:value}));}
    catch(_){add('p','Could not save that choice; no changes were made.',card,'muted');return;}
    if(next.id==='delivery'){project.method=value==='docker'?'docker':value==='native'?'native':'';project.draft=false;}
    renderTools();
    render();
    selectDraftScope(project.target,project.repo,project.probe?.reachable&&!project.pending);
    showMessage(thread,'user',label);
    writeGuide();
   });
   add('p','This records a choice only. We’ll check and review any needed tool before installing it.',card,'muted');
  }else{
   action(card,'Open deployment files',()=>document.dispatchEvent(new CustomEvent('drydock:panel',{detail:'files'})));
   action(card,'Open tool library',()=>document.getElementById('integration-open-settings').click());
   add('p','Next: review the exact infrastructure and delivery files, rehearse the changes, and approve the release. A deployment URL is only ready after a real service check.',card);
   const tools=add('div','',card,'suggested-targets');
   for(const step of lines){
    const id=choices[step.id];
    if(!['existing','manual','native'].includes(id))
     action(tools,'Review '+line(step),()=>document.dispatchEvent(new CustomEvent('drydock:integration',{detail:id})));
   }
   action(card,'Open workflow map',()=>document.getElementById('about-toggle').click());
  }
  if(lines.length)action(card,'Edit choices from the start',()=>{
   if(planKey()!==key)return;
   try{localStorage.removeItem(key);}catch(_){return;}
   project.method='';project.draft=false;renderTools();render();selectDraftScope(project.target,project.repo);
   document.dispatchEvent(new Event('drydock:workflow-changed'));
   writeGuide();
  });
  const help=action(card,'Troubleshoot deployment plan',()=>{});help.dataset.helpFeature='deployment';
  card.scrollIntoView({block:'nearest'});
 }
 function showAWSSecurity(){
  focusChat();
  const card=showMessage(thread,'assistant','AWS security review · Before you install tools or publish an app');
  const list=add('ol','',card,'repo-signals');
  for(const item of [
   'Admin access: prefer AWS Systems Manager Session Manager where available. This Drydock build uses SSH with host verification; if you use SSH, restrict port 22 to a trusted admin IP or VPN.',
   'Public access: keep the instance and admin tools private where possible. Expose only the intended HTTPS endpoint. Keep databases, Docker, CI admin, and dashboards off the public internet.',
   'Identity: use least-privilege IAM roles and temporary credentials. Keep keys and tokens out of chat, repositories, and logs; use an approved secrets store.',
   'Operations: plan patching, audit logs, monitoring, and backups before going live. Review any network or IAM changes as code before applying them.'
  ])add('li',item,list);
  const docs=add('div','',card,'suggested-targets');
  for(const [label,url] of [['EC2 security','https://docs.aws.amazon.com/AWSEC2/latest/UserGuide/ec2-security.html'],['IAM best practices','https://docs.aws.amazon.com/IAM/latest/UserGuide/best-practices.html'],['Session Manager','https://docs.aws.amazon.com/systems-manager/latest/userguide/session-manager.html']]){
   const link=add('a',label,docs,'rail-action');link.href=url;link.target='_blank';link.rel='noopener noreferrer';
  }
  add('p','This is guidance. Drydock has not audited your AWS account, VPC, or IAM settings, and nothing was changed.',card,'muted');
  action(card,'Continue deployment plan',writeGuide);
  card.scrollIntoView({block:'nearest'});
 }
 render();
 document.dispatchEvent(new Event('drydock:workflow-changed'));
 document.addEventListener('drydock:aws-security',showAWSSecurity);
 document.addEventListener('drydock:continue-deployment',writeGuide);
 document.getElementById('starter-pipeline').addEventListener('click',writeGuide);
 document.addEventListener('drydock:optional-tool',event=>{
  const {label,message}=event.detail||{};
  if(typeof label!=='string'||typeof message!=='string')return;
  const card=showMessage(thread,'assistant',label+' · Optional tool setup\n'+message);
  action(card,'Continue deployment plan',writeGuide);
  add('p','You can set this up now or leave it for later. We’ll walk through the project together in the main chat and check each tool when we need it.',card,'muted');
 });
}
