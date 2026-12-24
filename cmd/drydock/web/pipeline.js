'use strict';
{
 const textByStep=[
  {id:'infrastructure',title:'Infrastructure',question:'Are we using your existing target as-is, or managing infrastructure as code?',choices:[
   ['existing','Use existing infrastructure'],['pulumi','Pulumi'],['opentofu','OpenTofu'],['terraform','Terraform'],['ansible','Ansible host setup']]},
  {id:'build',title:'CI and build',question:'What should build and test the release?',choices:[
   ['github-actions','GitHub Actions'],['jenkins','Jenkins'],['gitlab-runner','GitLab CI'],['manual','Use a manually verified artifact']]},
  {id:'delivery',title:'Delivery',question:'How should the tested artifact reach the target?',choices:[
   ['docker','Docker & Compose'],['kubernetes','Kubernetes'],['argocd','Argo CD'],['flux','Flux'],['native','Native service or existing CD']]},
  {id:'monitoring',title:'Monitoring',question:'What should we use to observe the deployment?',choices:[
   ['prometheus','Prometheus'],['grafana','Grafana'],['otel','OpenTelemetry'],['existing','Use existing monitoring'],['basic','Container logs and health checks']]}
 ];
 const storagePrefix='drydock.pipeline.v1:';
 let activeCard=null,targetReview=null,managedPlan=null;
 const genericTarget=()=>['server','aws','azure'].includes(project.target);
 function workflowTasks(choices){
  return deploymentRecipeTasks(choices,project.facts?.Signals||[],typeof guidedDeploymentProfile==='function'&&!!guidedDeploymentProfile());
 }
 function planKey(){return serverDraftKey?storagePrefix+(project.planSession?project.planSession+':':'')+serverDraftKey:null;}
 function planChoices(storage){
  try{
   const raw=storage?JSON.parse(localStorage.getItem(storage)||'{}'):{};
   return Object.fromEntries(textByStep.filter(step=>step.choices.some(([value])=>value===raw?.[step.id])).map(step=>[step.id,raw[step.id]]));
  }catch(_){return {};}
 }
 function confirmedIntegrationIDs(){
  if(typeof modelPlanEnabled==='function'&&modelPlanEnabled())return [...new Set(modelProjectChoices().map(c=>c.choice.toLowerCase().replaceAll(' ','-')))];
  const key=planKey(),choices=planChoices(key),facts=planFacts(key,choices);
  const names={
   infrastructure:{pulumi:'pulumi',opentofu:'opentofu',terraform:'terraform',ansible:'ansible'},
   build:{'github-actions':'github-actions',jenkins:'jenkins','gitlab-runner':'gitlab-runner'},
   delivery:{docker:'docker',kubernetes:'kubectl',argocd:'argocd',flux:'flux'},
   monitoring:{prometheus:'prometheus',grafana:'grafana',otel:'otel'}
  };
  const ids=Object.entries(choices).map(([field,value])=>names[field]?.[value]).filter(Boolean);
  if(facts['java-runtime'])ids.push('java');
  if(project.method==='docker'&&!choices.delivery)ids.push('docker');
  return [...new Set(ids)];
 }
 function planNote(key){
  try{
   const note=key?JSON.parse(localStorage.getItem(key)||'{}')?.note:'';
   return typeof note==='string'&&note.length<=500&&!maybeCredential.test(note)?note:'';
  }catch(_){return '';}
 }
 function pendingPlanReview(key,choices){
  try{
   const pending=key?JSON.parse(localStorage.getItem(key)||'{}')?.pendingReview:null;
   return textByStep.some(step=>step.id===pending&&choices[pending])?pending:null;
  }catch(_){return null;}
 }
 function savePlan(key,choices,note=planNote(key),pending=pendingPlanReview(key,choices)){
  localStorage.setItem(key,JSON.stringify({...choices,...(note?{note}:{}),...(pending?{pendingReview:pending}:{})}));
 }
 function sequence(key=planKey()){
  if(!key)return null;
  try{
   const entry=JSON.parse(localStorage.getItem(key+':sequence')||'null');
   if(!entry||!Array.isArray(entry.reviewed))return null;
   const revision=planningSourceRevision();
   return (revision||entry.reviewRevision)&&entry.reviewRevision!==revision?{...entry,reviewed:[]}:entry;
  }catch(_){return null;}
 }
 const factLabels={'java-runtime':'Java runtime','database-location':'Database location','database-mode':'Database installation',exposure:'Access',database:'Database','jenkins-host':'Jenkins location','jenkins-checkout':'Jenkins checkout','jenkins-credential':'Jenkins credential reference','django-host':'Django allowed host','django-debug':'Django debug','django-secret':'Django secret source'};
 const answerLabels={
  'java-runtime':{'8':'Java 8','11':'Java 11','17':'Java 17','21':'Java 21','25':'Java 25'},
  exposure:{private:'Keep the app private','domain-later':'Review HTTPS domain exposure later','ip-later':'Review server IP access later'},
  database:{sqlite:'SQLite',postgres:'PostgreSQL',mysql:'MySQL',mariadb:'MariaDB'},
  'database-location':{'same-server':'On the verified server','external':'Managed or external database'},
  'database-mode':{native:'Native database service directly on Linux',container:'Separate private database container'},
  'django-host':{'server-ip':'the verified server IP'},
  'django-debug':{off:'off'},
  'django-secret':{environment:'DJANGO_SECRET_KEY environment variable'},
  'jenkins-host':{'same-server':'the connected deployment server','separate-server':'a separate server',local:'this computer'},
  'jenkins-checkout':{'deploy-key':'a read-only deploy key stored in Jenkins','github-app':'a GitHub App','https':'an HTTPS credential stored in Jenkins',public:'anonymous HTTPS for a public repo'},
  'jenkins-credential':{reference:'drydock-github-read (Jenkins-managed; not verified)'}
 };
 function prettyFact(id,value){
  if(Object.hasOwn(answerLabels[id]||{},value))return answerLabels[id][value];
  if(id==='django-host'&&typeof value==='string'&&/^domain:(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,62}$/.test(value)&&value.length<=260)return value.slice(7);
  return '';
 }
 function planFacts(key,choices=planChoices(key)){
  const entry=sequence(key), facts=entry?.facts||{};
  const values=Object.fromEntries(Object.entries(answerLabels).flatMap(([id])=>
   (!id.startsWith('jenkins-')||choices.build==='jenkins')&&prettyFact(id,facts[id])?[[id,facts[id]]]:[]));
  if(values['database-location']!=='same-server')delete values['database-mode'];
  if(!values.database){
   const old=planningReplyAnswer(entry?.notes?.app||'');
   if(old?.database)values.database=old.database;
  }
  return values;
 }
 function memoryText(text,limit){
  return typeof text==='string'&&!maybeCredential.test(text)?text.trim().replace(/\s+/g,' ').slice(0,limit):'';
 }
 function interviewScope(key,focus,choices=planChoices(key)){
  return JSON.stringify([key,focus,planningSourceRevision(),choices,planFacts(key,choices)]);
 }
 function savedPlanningQuestion(key,focus,choices=planChoices(key)){
  const pending=sequence(key)?.pendingInterview;
  return focus&&pending?.scope===interviewScope(key,focus,choices)?memoryText(pending.question,340):'';
 }
 function modelTaskRecords(key){
  const revision=planningSourceRevision(),raw=sequence(key)?.modelTasks;
  if(!Array.isArray(raw))return [];
  return raw.slice(0,40).filter(row=>row&&row.revision===revision&&typeof row.field==='string'&&memoryText(row.title,85)&&memoryText(row.question,340)&&
   ['none','project-files','deployment-files','tools','cloud','status','terminal','map'].includes(row.feature));
 }
 function recordModelTask(scope,task,question){
  const key=planKey(),choices=planChoices(key),previous=sequence(key),focus=decisionFocus(key,choices);
  const title=memoryText(task?.title,85),query=memoryText(question,340);
  if(!key||!previous||!focus||scope!==JSON.stringify([key,focus])||!title||!query.endsWith('?')||
     !['none','project-files','deployment-files','tools','cloud','status','terminal','map'].includes(task?.feature))return false;
  const records=modelTaskRecords(key);
  const field=task.field||focus;
  if(!decisionCandidates(key,choices).includes(field))return false;
  const record={field,title,question:query,feature:task.feature,revision:planningSourceRevision()};
  const at=records.findIndex(row=>row.field===field);
  if(at>=0)records[at]=record;else records.push(record);
  if(records.length>40)return false;
  try{localStorage.setItem(key+':sequence',JSON.stringify({...previous,modelTasks:records,modelFocus:{field,revision:planningSourceRevision()}}));}
  catch(_){return false;}
  document.dispatchEvent(new Event('drydock:plan-memory-changed'));
  return true;
 }
 function modelTaskNodes(key,choices,focus){
  const answers=planFacts(key,choices),recorded=sequence(key)?.answers||{};
  return modelTaskRecords(key).map((row,i)=>{
   const field=row.field==='iac'?'infrastructure':row.field;
   const saved=!!(answers[field]||choices[field]);
   return {id:'model-task-'+i,title:row.title,value:row.question,feature:row.feature,
    evidence:saved?memoryText(recorded[field],220):'',status:saved?'confirmed':row.field===focus?'next':'planned',needs:['decisions']};
  });
 }
 function rememberPlanningQuestion(scope,question,reply=''){
  const key=planKey(), choices=planChoices(key), previous=sequence(key);
  const focus=decisionFocus(key,choices), clean=memoryText(question,340);
  if(!previous||!focus||!project.repoFresh||!project.probe?.reachable||project.pending||
     scope!==JSON.stringify([key,focus])||!clean.endsWith('?'))return false;
  try{
   localStorage.setItem(key+':sequence',JSON.stringify({...previous,pendingInterview:{scope:interviewScope(key,focus,choices),question:clean,reply:memoryText(reply,175)}}));
  }catch(_){return false;}
  return true;
 }
 function writeSequence(key,reviewed=[],notes=sequence(key)?.notes||{},facts=planFacts(key),answers=sequence(key)?.answers||{},questions=sequence(key)?.questions||{},guidance=sequence(key)?.guidance||{}){
  const pendingInterview=sequence(key)?.pendingInterview;
  localStorage.setItem(key+':sequence',JSON.stringify({reviewed,reviewRevision:planningSourceRevision(),notes,facts,answers,questions,guidance,pendingInterview,modelTasks:modelTaskRecords(key),modelFocus:sequence(key)?.modelFocus}));
  document.dispatchEvent(new Event('drydock:plan-memory-changed'));
 }
 function setupFocus(key,choices){
  const facts=planFacts(key,choices);
  if(project.facts?.Signals?.includes('Django entry point (manage.py)')&&!facts.database)return 'database';
  if(choices.build==='jenkins'){
   if(!facts['jenkins-host'])return 'jenkins-host';
   if(!facts['jenkins-checkout'])return 'jenkins-checkout';
   if(facts['jenkins-checkout']!=='public'&&!facts['jenkins-credential'])return 'jenkins-credential';
  }
  if(project.facts?.Signals?.includes('Django entry point (manage.py)'))
   return ['django-host','django-debug','django-secret'].find(id=>!facts[id])||'';
  return '';
 }
 function defaultDecisionFocus(key,choices){
  const profile=typeof guidedDeploymentProfile==='function'?guidedDeploymentProfile():null;
  if(profile?.runtime==='java'){
   const facts=planFacts(key,choices);
   if(!facts['java-runtime'])return 'java-runtime';
   if(profile.database&&!facts.database)return 'database';
   if(profile.database&&facts.database!=='sqlite'&&!facts['database-location'])return 'database-location';
   if(profile.database&&facts['database-location']==='same-server'&&!facts['database-mode'])return 'database-mode';
   if(!choices.infrastructure)return managedPlan===key?'iac':'infrastructure';
   if(!choices.build)return 'build';
   const remainingSetup=setupFocus(key,choices);
   if(remainingSetup)return remainingSetup;
   if(!choices.delivery)return 'delivery';
   if(!choices.monitoring)return 'monitoring';
   if(!facts.exposure)return 'exposure';
   return '';
  }
  const missing=pendingDecision(choices);
  if(missing)return missing==='infrastructure'&&managedPlan===key?'iac':missing;
  return setupFocus(key,choices);
 }
 // The safe workflow defines prerequisites, not the choice among open
 // questions in the current stage. Muse can select a single eligible field.
 function decisionCandidates(key,choices){
  const fallback=defaultDecisionFocus(key,choices);
  if(!fallback)return [];
  const profile=typeof guidedDeploymentProfile==='function'?guidedDeploymentProfile():null;
  const facts=planFacts(key,choices);
  if(profile?.runtime==='java'&&['java-runtime','database','database-location','database-mode'].includes(fallback)){
   const fields=[];
   if(!facts['java-runtime'])fields.push('java-runtime');
   if(profile.database&&!facts.database)fields.push('database');
   if(profile.database&&facts.database&&facts.database!=='sqlite'&&!facts['database-location'])fields.push('database-location');
   if(profile.database&&facts['database-location']==='same-server'&&!facts['database-mode'])fields.push('database-mode');
   return fields;
  }
  return [fallback];
 }
 function decisionFocus(key,choices){
  const candidates=decisionCandidates(key,choices);
  const chosen=sequence(key)?.modelFocus;
  return chosen?.revision===planningSourceRevision()&&candidates.includes(chosen.field)?chosen.field:(candidates[0]||'');
 }
 function preserveAnsweredStep(){
  if(typeof guidedDeploymentProfile!=='function'||!guidedDeploymentProfile()||!activeCard?.dataset.planningTurn)return;
  for(const button of activeCard.querySelectorAll('button')){
   button.disabled=true;button.dataset.completedStep='true';
  }
  activeCard=null;
 }
 function acceptPlanningAnswer(message,proposal=null){
  if(!project.repoFresh||!project.probe?.reachable||project.pending||(pendingCloud&&pendingCloud!==project.target))return false;
  const key=planKey();if(!key)return false;
  const choices=planChoices(key), focus=decisionFocus(key,choices);
  if((focus==='infrastructure'||focus==='iac')&&/^(?:use |choose |i want )?managed (?:iac|infrastructure as code)[.!]?$/i.test(message.trim())){
   managedPlan=key;
   if(!sequence(key))writeSequence(key);
   showMessage(thread,'user',message);render();writeGuide(undefined,true);return true;
  }
  if(proposal&&(proposal.key!==planKey()||proposal.field!==focus||!prettyFact(proposal.field,proposal.value)))return false;
  const answers=proposal?{[proposal.field]:proposal.value}:planningReplyAnswer(message,focus);
  if(typeof guidedDeploymentProfile==='function'&&guidedDeploymentProfile()?.runtime==='java'&&
     (!answers||!Object.hasOwn(answers,focus)||
      (Object.keys(answers).length!==1&&!(focus==='database'&&Object.keys(answers).length===2&&answers.database==='mysql'&&answers['database-location']))))return false;
  if(!answers||!sequence(key)||Object.keys(answers).some(id=>id.startsWith('jenkins-')&&choices.build!=='jenkins'))return false;
  if(answers['jenkins-checkout']==='public'&&(project.facts?.LocalCheckout||archiveID.test(project.repo)))return false;
  const previous=sequence(key), recorded=planFacts(key,choices);
  const affected=Object.keys(answers).some(id=>answers[id]!==recorded[id]);
  if((answers.database&&answers.database!==recorded.database)||(answers['database-location']&&answers['database-location']!==recorded['database-location']))delete recorded['database-mode'];
  if(answers['jenkins-checkout']&&answers['jenkins-checkout']!==recorded['jenkins-checkout'])delete recorded['jenkins-credential'];
  const keys=new Set(Object.keys(answers));
  const invalid=[...keys].some(id=>!id.startsWith('jenkins-'))?'app':'build-jenkins';
  const tasks=workflowTasks(choices);
  const cut=tasks.findIndex(task=>task.id===invalid);
  const keep=new Set(tasks.slice(0,cut<0?tasks.length:cut).map(task=>task.id));
  const evidence={...previous.answers,...Object.fromEntries(Object.keys(answers).map(id=>[id,message.trim().slice(0,220)]))};
  const question=savedPlanningQuestion(key,focus,choices);
  const questions={...previous.questions}, guidance={...previous.guidance};
  for(const id of keys){
   if(id===focus&&question){questions[id]=question;guidance[id]=memoryText(previous.pendingInterview?.reply,175);}
   else if(answers[id]!==recorded[id]){delete questions[id];delete guidance[id];}
  }
  try{writeSequence(key,affected?previous.reviewed.filter(id=>keep.has(id)):previous.reviewed,recordedSequenceNotes(key),{...recorded,...answers},evidence,questions,guidance);}
  catch(_){return false;}
  if(!proposal)showMessage(thread,'user',message);
  preserveAnsweredStep();
  const summary=Object.entries(answers).map(([id,value])=>factLabels[id]+': '+prettyFact(id,value)).join(' · ');
  if(typeof activeConversation==='function'&&typeof projectConversation!=='undefined')projectConversation.remember(activeConversation(),message,'Saved planning choice: '+summary+'. Nothing ran.');
  targetReview=null;
  render();document.dispatchEvent(new Event('drydock:workflow-changed'));writeGuide(undefined,false,summary);return true;
 }
 function activeBuildOptionLabels(workflow){
  if(workflow?.focus!=='build'||(workflow.eligibleDecisions||[]).some(field=>field!=='build'))return [];
  return textByStep.find(step=>step.id==='build').choices.map(([,label])=>label);
 }
 function explicitPlanningTool(message,step){
  if(!step||message.includes('?'))return null;
  const raw=message.trim().toLowerCase().replace(/[.!]+$/,'');
  const direct=raw.replace(/^(?:yes[,]?\s+)?(?:(?:please|i want to|i'd like to|let's|let’s)\s+)?(?:use|choose|pick|go with|i prefer|i choose)\s+/,'');
  if(step.id==='build'&&/^(?:self[- ]hosted jenkins|jenkins(?: as)? self[- ]hosted)$/.test(direct))
   return step.choices.find(([id])=>id==='jenkins')||null;
  if(step.id==='delivery'){
   const alias=/^(?:docker(?:\s*&\s*|\s+and\s+|\s+)compose|compose)$/.test(direct)?'docker':
    /^(?:(?:a )?native(?: service| deployment| install)?|run natively)$/.test(direct)?'native':
    /^(?:k8s|a kubernetes cluster)$/.test(direct)?'kubernetes':'';
   if(alias)return step.choices.find(([id])=>id===alias)||null;
  }
  return step.choices.find(([id,label])=>[raw,direct].some(text=>text===id||text===label.toLowerCase()))||null;
 }
 function acceptExplicitPlanningChoice(message){
  if(!project.repoFresh||!project.probe?.reachable||project.pending||maybeCredential.test(message))return false;
  const key=planKey();if(!key||!sequence(key))return false;
  const choices=planChoices(key),focus=decisionFocus(key,choices);
  const field=focus==='iac'?'infrastructure':focus;
  const step=textByStep.find(step=>step.id===field);
  const option=explicitPlanningTool(message,step);
  if(option&&!(focus==='iac'&&option[0]==='existing'))return composeDeployment(message,{choices:{[field]:option[0]},receipt:step.title+': '+option[1]});
  const facts=planningReplyAnswer(message,focus);
  if(focus!=='jenkins-credential'&&facts&&Object.keys(facts).length===1&&facts[focus])return acceptPlanningAnswer(message);
  return false;
 }
 function offerPlanningAnswer(card,hint,message,{exactOffered=false}={}){
  if(!hint||!card?.isConnected||!project.repoFresh||!project.probe?.reachable||project.pending||maybeCredential.test(message))return false;
  const key=planKey(), choices=planChoices(key), focus=decisionFocus(key,choices);
  const field=focus==='iac'?'infrastructure':focus;
  const toolStep=textByStep.find(step=>step.id===field), value=hint.value;
  const label=toolStep?.choices.find(([id])=>id===value)?.[1]||prettyFact(field,value);
  if(!field||field!==hint.field||field==='jenkins-credential'||!label||!sequence(key)||!message.includes(hint.evidence)||!hint.evidence||
   (field==='jenkins-checkout'&&value==='public'&&(project.facts?.LocalCheckout||archiveID.test(project.repo))))return false;
  const explicit=toolStep?explicitPlanningTool(message,toolStep)?.[0]===value:planningReplyAnswer(message,field)?.[field]===value;
  // Only the user’s actual words can settle a planning choice. Ambiguous
  // replies stay conversational instead of manufacturing a confirmation card.
  if(!exactOffered&&!explicit)return false;
  const saved=toolStep?composeDeployment(message,{choices:{[field]:value},alreadyEchoed:true,receipt:toolStep.title+': '+label}):acceptPlanningAnswer(message,{key,field,value});
  return saved?'accepted':false;
 }
 function pendingDecision(choices){return ['infrastructure','build','delivery'].find(stage=>!choices[stage]);}
 function recordedSequenceNotes(key){
  const notes=sequence(key)?.notes||{};
  return Object.fromEntries(workflowTasks(planChoices(key)).flatMap(task=>{
   const note=notes[task.id];
   return typeof note==='string'&&note.length<=320&&!maybeCredential.test(note)?[[task.id,note]]:[];
  }));
 }
 function captureTaskAnswer(){return sequence()&&!pendingDecision(planChoices(planKey()))&&sequenceTask()?{key:planKey(),id:sequenceTask().id}:null;}
 function saveTaskAnswer(scope,value,{echo=false}={}){
  const now=captureTaskAnswer(),note=value.trim();
  if(!now||scope?.key!==now.key||scope.id!==now.id||!note||note.length>320||maybeCredential.test(note))return false;
  const previous=sequence(now.key);
  try{writeSequence(now.key,previous.reviewed,{...recordedSequenceNotes(now.key),[now.id]:note});}catch(_){return false;}
  if(echo)showMessage(thread,'user','Save to plan: '+note);
  showMessage(thread,'assistant','Saved to the current task. It will carry forward in this plan.');
  // The note changes the review fingerprint. Repaint the review card so the
  // user sees and approves the new note instead of clicking a stale control.
  if(project.repoFresh&&project.probe?.reachable&&!project.pending&&!targetNeedsReview()){
   render();writeGuide();
  }
  return true;
 }
 function sequenceTask(){
  const key=planKey(), saved=sequence(key);
  if(!saved)return null;
  const tasks=workflowTasks(planChoices(key));
  return tasks.find(task=>!saved.reviewed.includes(task.id))||null;
 }
 let awaitingBatch=null;
 function handlePlanBatch(message){
  if(typeof guidedDeploymentProfile==='function'&&guidedDeploymentProfile()?.runtime==='java')return false;
  if(awaitingBatch&&/^(?:yes[,]? )?(?:confirm|save)(?: (?:those|these|the))?(?: (?:two|three|four|all))? (?:plan )?choices[.!]?$/i.test(message.trim())){
   const pending=awaitingBatch;
   showMessage(thread,'user',message);
   pending.commit();
   return true;
  }
  const intent=deploymentRecipeIntent(message);
  if(!intent?.choices||Object.keys(intent.choices).length<2||!project.repoFresh||!project.probe?.reachable||project.pending||!planKey()||maybeCredential.test(message))return false;
  const scope=()=>JSON.stringify([planKey(),project.repoFresh,project.probe?.reachable,project.pending,planningSourceRevision(),planChoices(planKey())]);
  const context=scope();
  awaitingBatch?.button && (awaitingBatch.button.disabled=true);
  showMessage(thread,'user',message);
  const labels=textByStep.flatMap(step=>step.choices.filter(([value])=>intent.choices[step.id]===value).map(([,label])=>label));
  const card=showMessage(thread,'assistant','Proposed plan choices: '+labels.join(' · ')+'. Nothing has been saved or run.');
  const commit=()=>{
   if(awaitingBatch?.commit!==commit||!card.isConnected||context!==scope()){
    awaitingBatch=null;button.disabled=true;
    showMessage(thread,'assistant','The project or plan changed. Please restate the choices. Nothing was saved.');
    return;
   }
   awaitingBatch=null;button.disabled=true;
   composeDeployment(message,{...intent,alreadyEchoed:true});
  };
  const button=action(card,'Confirm plan choices',commit);
  awaitingBatch={button,commit};
  return true;
 }
 function composeDeployment(input,intent=deploymentRecipeIntent(input)){
  if(!intent||!project.repoFresh||!project.repo||!project.probe?.reachable||project.pending||!planKey())return false;
  if(pendingCloud&&pendingCloud!==project.target)return false;
  const key=planKey(), existing=sequence(key), before=planChoices(key);
  if(typeof guidedDeploymentProfile==='function'&&guidedDeploymentProfile()?.runtime==='java'){
   const focus=decisionFocus(key,before), field=focus==='iac'?'infrastructure':focus;
   const selected=Object.keys(intent.choices||{});
   // A plain answer records the active tool only. An explicit edit may
   // revisit one earlier tool, but cannot pre-answer a batch of later steps.
   if(selected.length!==1||(!intent.edit&&selected[0]!==field))return false;
  }
  if(intent.ambiguous){
   if(!existing&&!/\\b(?:use|deploy|switch|replace|change|prefer)\\b/i.test(input))return false;
   showMessage(thread,'user',input);
   showMessage(thread,'assistant','I heard more than one option for the same part of the pipeline. Which one should I use? Your plan hasn’t changed.');
   return true;
  }
  if(!intent.request&&!intent.edit&&!existing&&Object.keys(intent.choices).length<2&&!intent.choices[pendingDecision(before)])return false;
  const next={...before,...intent.choices};
  const changed=Object.keys(next).filter(stage=>next[stage]!==before[stage]);
  const old=workflowTasks(before), fresh=workflowTasks(next);
  let retain=0;
  while(retain<old.length&&retain<fresh.length&&old[retain].id===fresh[retain].id)retain++;
  const prefix=new Set(fresh.slice(0,retain).map(task=>task.id));
  const changedDelivery=changed.includes('delivery');
  const facts=planFacts(key,next);
  if(changed.includes('build')){delete facts['jenkins-host'];delete facts['jenkins-checkout'];delete facts['jenkins-credential'];}
  try{
   savePlan(key,next,planNote(key),null);
   const supported=new Set([...Object.keys(next),...Object.keys(facts)]);
   const evidence=Object.fromEntries(Object.entries(existing?.answers||{}).filter(([id])=>supported.has(id)));
   if(!maybeCredential.test(input))for(const id of Object.keys(intent.choices))evidence[id]=input.trim().slice(0,220);
   const questions=Object.fromEntries(Object.entries(existing?.questions||{}).filter(([id])=>supported.has(id)&&!changed.includes(id)));
   const guidance=Object.fromEntries(Object.entries(existing?.guidance||{}).filter(([id])=>supported.has(id)&&!changed.includes(id)));
   const open=Object.hasOwn(intent.choices,'infrastructure')&&managedPlan===key?'iac':decisionFocus(key,before);
   const pending=savedPlanningQuestion(key,open,before);
   const answered=open==='iac'?'infrastructure':open;
   if(pending&&Object.hasOwn(intent.choices,answered)){
    questions[answered]=pending;
    guidance[answered]=memoryText(existing?.pendingInterview?.reply,175);
   }
   writeSequence(key,existing?.reviewed?.filter(id=>prefix.has(id))||[],Object.fromEntries(Object.entries(existing?.notes||{}).filter(([id])=>prefix.has(id))),facts,evidence,questions,guidance);
  }catch(_){
   showMessage(thread,'assistant','I couldn’t save the deployment plan. Nothing was applied.');return true;
  }
  if(changedDelivery){
   project.method=next.delivery==='docker'?'docker':next.delivery==='native'?'native':'';
   project.draft=false;
  }
  targetReview=null;
  if(!intent.alreadyEchoed)showMessage(thread,'user',input);
  if(intent.receipt&&typeof activeConversation==='function'&&typeof projectConversation!=='undefined')projectConversation.remember(activeConversation(),input,'Saved planning choice: '+intent.receipt+'. Nothing ran.');
  preserveAnsweredStep();
  // Explicitly asking to plan with this connection acknowledges the read-only review.
  renderTools();render();
  document.dispatchEvent(new Event('drydock:workflow-changed'));
  writeGuide(undefined,false,intent.receipt||'');
  return true;
 }
 function draftArtifacts(choices){
  return [
   ...(choices.infrastructure==='ansible'?[['ansible','Ansible host setup','deploy/ansible/setup.yaml']]:[]),
   ...(choices.delivery==='docker'?[['dockerfile','Dockerfile','deploy/Dockerfile'],['compose','Compose services','deploy/compose.yaml']]:[]),
   ...(choices.build==='jenkins'?[['jenkins','Jenkins build and test','deploy/Jenkinsfile']]:choices.build==='github-actions'?[['github-actions','GitHub Actions build and test','deploy/github-actions.yaml']]:[])
  ];
 }
 function draftPlanSignature(key=planKey()){
  const choices=planChoices(key);
  // A file save changes the map and its model brief, but is not a plan edit.
  return JSON.stringify([key,project.target,planningSourceRevision(),project.repoFresh,
   !!project.probe?.reachable&&!project.pending,choices,planFacts(key,choices),
   planNote(key),recordedSequenceNotes(key),sequence(key)?.reviewed||[]]);
 }
 let openDraftPreview=null;
 function currentDraftPreview(path=''){
  const draft=openDraftPreview;
  return draft&&draft.card.isConnected&&draft.signature===draftPlanSignature()&&
   (!path||path===draft.path)&&!visibleServerDrafts().has(draft.path)&&(!draft.taskFile||draft.taskFile.current())?draft:null;
 }
 const draftsReady=({requireReview=true}={})=>!!sequence()&&!!project.repoFresh&&!!project.probe?.reachable&&!project.pending&&
  !targetNeedsReview()&&!decisionFocus(planKey(),planChoices(planKey()))&&(!requireReview||!sequenceTask())&&canWriteServerDrafts();
 const workflowMode=document.getElementById('workflow-mode');
 let autoRun=null;
 workflowMode.addEventListener('change',()=>{
  if(workflowMode.value!=='auto')autoRun?.abort();
 });
 async function runAutoWorkflow(message='Start Auto workflow'){
  if(lane.deployment.busy||autoRun||workflowMode.value!=='auto')return;
  showMessage(thread,'user',message);
  const ready=()=>!!sequence()&&!!project.repoFresh&&!!window.drydockTerminal?.verified()&&
   !targetNeedsReview()&&!decisionFocus(planKey(),planChoices(planKey()));
  if(!ready()){
   const staleSource=!!project.repo&&!project.repoFresh;
   const card=showMessage(thread,'assistant',staleSource?'Refresh the saved repository preview before starting Auto. Nothing ran.':'Auto needs a verified target and confirmed stack. Finish the open decisions first. Nothing ran.');
   action(card,'Review deployment plan',()=>writeGuide());
   return;
  }
  const controller=new AbortController();
  autoRun=controller;
  const signature=draftPlanSignature(), probe=project.probe;
  const scope=()=>!controller.signal.aborted&&workflowMode.value==='auto'&&project.probe===probe&&ready()&&draftPlanSignature()===signature;
  const card=showMessage(thread,'assistant','Auto is running read-only readiness checks. It will only create new local drafts, not install or deploy.');
  const status=card.querySelector('.message-text');
  const stop=action(card,'Stop Auto',()=>controller.abort());
  const submit=targetForm.querySelector('[type=submit]');
  const saved=[];
  lane.deployment.busy=true;submit.disabled=true;
  try{
   const choices=planChoices(planKey()), ids=['system','disk','runtimes',...(choices.delivery==='docker'?['docker-version']:[])];
   const onProgress=window.drydockTerminal.liveReceipt?.(card);
   const check=await window.drydockTerminal.runCatalogChecks(ids,{signal:controller.signal,onProgress});
   if(!scope())throw Error('scope changed');
   if(!onProgress)window.drydockTerminal.addReceipt?.(card,check);
   if(check.results.length!==ids.length||check.results.some(r=>r.status!=='completed')){
    status.textContent='Auto paused because a readiness check did not complete. See Terminal. No files were created.';
    return;
   }
   if(!draftsReady()){
    const pending=sequenceTask();
    status.textContent='Auto finished the read-only checks and paused before creating files.'+
     (pending?' Review the next milestone: '+pending.title+'. '+pending.detail:' The draft workspace is not yet available.');
    action(card,'Review before continuing',()=>{if(scope())writeGuide();});
    return;
   }
   const files=draftArtifacts(choices).filter(([, ,path])=>!visibleServerDrafts().has(path));
   for(const [draftKind,label,path] of files){
    if(!scope())throw Error('scope changed');
    if(visibleServerDrafts().has(path))throw Error('A file appeared while Auto was running.');
    status.textContent='Read-only checks completed. Preparing '+label+' as a local draft…';
    const result=await localPost('/api/conversation',{mode:'deployment',draftKind,...currentRepoReview(),...projectSourceContext(),
     target:project.target,phase:'prepare',memory:chatContext().memory,
     messages:[{role:'user',content:'Preview the next requested local deployment file: '+path}]},controller.signal);
    if(!scope()||visibleServerDrafts().has(path))throw Error('The plan or file changed while drafting.');
    if(result.path!==path||typeof result.content!=='string'||!result.content.trim()||result.content.length>12000||maybeCredential.test(draftCredentialText(result.content,maybeCredential)))throw Error('The model did not return a usable draft.');
    writeServerDraft(path,result.content);
    saved.push(path);renderDraftTree();
   }
   status.textContent='Auto finished the read-only checks'+(saved.length?' and saved '+saved.length+' new local draft'+(saved.length===1?'':'s'):'; no new drafts were needed')+'. No install, build, or deployment ran.';
   for(const path of saved)add('p',path,card,'muted');
   if(choices.delivery==='docker'&&check.results.some(row=>row.id==='docker-version'&&/not found/i.test(row.output)))
    add('p','Docker was not found on the target. The draft is available, but a build needs Docker; any installation requires approval.',card,'muted');
   action(card,'Review Deployment files',()=>document.dispatchEvent(new CustomEvent('drydock:files-view',{detail:'deploy'})));
  }catch(error){
   status.textContent=(controller.signal.aborted?'Auto stopped.':!scope()?'Auto paused because the plan or target changed.':'Auto paused: '+(error.message||'could not finish.')+'.')+
    ' '+saved.length+' new local draft'+(saved.length===1?' was':'s were')+' saved. No install or deployment ran.';
  }finally{
   stop.disabled=true;
   if(autoRun===controller)autoRun=null;
   lane.deployment.busy=false;submit.disabled=false;
  }
 }
 async function prepareDockerDrafts(message){
  if(lane.deployment.busy)return true;
  showMessage(thread,'user',message);
  const key=planKey(),choices=planChoices(key);
  if(!key||choices.delivery!=='docker'||!draftsReady({requireReview:false})){
   showMessage(thread,'assistant','Verify the server and finish the current deployment decisions before preparing the Docker files. Nothing was saved.');
   return true;
  }
  if(window.drydockDeploymentHandoff&&!window.drydockDeploymentHandoff.beforeDraft('dockerfile'))return true;
  const files=draftArtifacts(choices).filter(([kind,,path])=>['dockerfile','compose'].includes(kind)&&!visibleServerDrafts().has(path));
  if(!files.length){
   showMessage(thread,'assistant','Both Docker files are already saved. To review staging them with the source on the server, say “Stage Docker files”.');return true;
  }
  const signature=draftPlanSignature(key);
  const card=showMessage(thread,'assistant','Preparing the Docker deployment files from your reviewed source…');
  const status=card.querySelector('.message-text'),submit=targetForm.querySelector('[type=submit]');
  const current=()=>card.isConnected&&signature===draftPlanSignature()&&draftsReady({requireReview:false});
  lane.deployment.busy=true;submit.disabled=true;
  const drafts=[];
  try{
   for(const [draftKind,label,path] of files){
    if(!current()||visibleServerDrafts().has(path))throw Error('The plan or files changed.');
    status.textContent='Preparing '+label+'…';
    const result=await localPost('/api/conversation',{mode:'deployment',draftKind,...currentRepoReview(),...projectSourceContext(),
     target:project.target,phase:'prepare',memory:chatContext().memory,messages:[{role:'user',content:'Prepare '+path+' for this reviewed application. Match runtime, paths and commands to the available source evidence; when a required detail is unknown, mark it TODO rather than guessing.'}]});
    if(!current()||result.path!==path||typeof result.content!=='string'||!result.content.trim()||result.content.length>5200||maybeCredential.test(draftCredentialText(result.content,maybeCredential)))throw Error('The generated file did not pass draft validation.');
    drafts.push({Path:path,Content:result.content});
   }
   if(!current())throw Error('The plan changed.');
   writeAgentDraftBundle(drafts);
   renderDraftTree();
   const unresolved=drafts.some(file=>/\b(?:TODO(?:_[a-z0-9_]+)?|FIXME|CHANGEME|REPLACE_ME)\b/i.test(file.Content));
   status.textContent=unresolved?'Saved the Docker drafts. They still contain placeholders, so staging is blocked until those are resolved.':'Saved the Docker files. Next: say “Stage Docker files” to review placement on the server. Nothing was built or deployed.';
   for(const file of drafts)add('p',file.Path,card,'muted');
   action(card,'Open Deployment files',()=>document.dispatchEvent(new CustomEvent('drydock:files-view',{detail:'deploy'})));
  }catch(error){status.textContent=(error.message||'Could not prepare the Docker drafts.')+' No new files were saved.';}
  finally{lane.deployment.busy=false;submit.disabled=false;followChatEnd(thread);}
  return true;
 }
 function prepareNextDraft(message='',taskFile=null){
  if(lane.deployment.busy)return false;
  const key=planKey(), choices=planChoices(key);
  if(message)showMessage(thread,'user',message);
  if(!draftsReady()||(taskFile&&!taskFile.current())){
   const focus=decisionFocus(key,choices);
   const card=showMessage(thread,'assistant',focus?
    'One planning decision is still open. Review the plan to continue.':
    sequenceTask()?'Your choices are saved. Confirm the plan to preview the first deployment file.':
    'The project source and target must be ready before previewing a draft.');
   action(card,'Review deployment plan',()=>openDeploymentGuide());return true;
  }
  const next=taskFile?['task-file',taskFile.title,taskFile.path]:
   draftArtifacts(choices).find(([, ,path])=>!visibleServerDrafts().has(path));
  if(taskFile&&(!validServerDraftPath(taskFile.path)||visibleServerDrafts().has(taskFile.path)))return false;
  if(!next){
   const card=showMessage(thread,'assistant','The planned local drafts are saved. No build or release ran. Next, say “Check deployment readiness” to verify the server prerequisites.');
   action(card,'Open Deployment files',()=>document.dispatchEvent(new CustomEvent('drydock:files-view',{detail:'deploy'})));return true;
  }
  if(window.drydockDeploymentHandoff&&!window.drydockDeploymentHandoff.beforeDraft(next[0]))return true;
  pendingDeploymentGuidance?.abort();
  const [draftKind,label,path]=next;
  const existing=currentDraftPreview(path);
  if(existing){existing.card.scrollIntoView({block:'nearest'});return true;}
  const card=showMessage(thread,'assistant','Preparing '+label+' for review…');
  const status=card.querySelector('.message-text');
  const signature=()=>draftPlanSignature();
  const scope=signature();
  const stillCurrent=()=>card.isConnected&&draftsReady()&&signature()===scope&&!visibleServerDrafts().has(path)&&(!taskFile||taskFile.current());
  void (async()=>{
   const laneState=lane.deployment;laneState.busy=true;
   const button=targetForm.querySelector('[type=submit]');button.disabled=true;
   let follow=false;
   let milestoneStatus='unverified';
   const milestone=window.drydockMilestones?.begin(draftKind==='jenkins'||draftKind==='github-actions'?'ci-draft':draftKind==='ansible'?'infra-draft':'delivery-draft');
   try{
    const result=await localPost('/api/conversation',{mode:'deployment',draftKind,...currentRepoReview(),...projectSourceContext(),
     target:project.target,phase:'prepare',memory:chatContext().memory,
     ...(taskFile?{draftPath:path}:{}),
     messages:[{role:'user',content:taskFile?
      'Preview the requested local deployment planning file. Confirmed task: '+JSON.stringify({title:taskFile.title,detail:taskFile.detail,note:taskFile.note}):
      'Preview the next requested local deployment file: '+path}]});
    if(!stillCurrent()||result.path!==path||typeof result.content!=='string'||result.content.length>12000||maybeCredential.test(draftCredentialText(result.content,maybeCredential)))throw Error('Invalid draft');
    follow=chatAtEnd(thread);
    milestoneStatus='done';
    status.textContent='Draft for review only. Nothing saved or applied.';
    appendCodeBlock(card,result.content,path,false);
   openDraftPreview={path,card,signature:scope,taskFile};
   document.dispatchEvent(new Event('drydock:plan-memory-changed'));
    const save=action(card,'Save local draft',()=>{
     if(!stillCurrent()){status.textContent='The plan changed or this file already exists. Nothing was overwritten.';save.disabled=true;return;}
     try{
      writeServerDraft(path,result.content);renderDraftTree();
      status.textContent='Saved in Deployment files. Nothing was run or deployed.';save.disabled=true;
      action(card,'Open Deployment files',()=>document.dispatchEvent(new CustomEvent('drydock:files-view',{detail:'deploy'})));
      if(taskFile)action(card,'Open task map',()=>document.dispatchEvent(new CustomEvent('drydock:panel',{detail:'map'})));
      else{
      const upcoming=draftArtifacts(planChoices(planKey())).find(([, ,nextPath])=>!visibleServerDrafts().has(nextPath));
      if(upcoming)add('p','Next: say “Prepare next draft” for '+upcoming[1]+'.',card,'muted');
      else add('p','All planned local drafts are saved. Next: say “Check deployment readiness”. Nothing was built or deployed.',card,'muted');
     }
     }catch(_){status.textContent='The draft could not be saved. Nothing was applied.';}
    });
   }catch(error){
    follow=chatAtEnd(thread);
    const reason=/timeout|timed out|did not finish/i.test(error.message)?'The model timed out while preparing the draft.':
     /busy/i.test(error.message)?'The model is busy.':
     /(?:credential-like value|size limit|invalid draft formatting|incomplete code block|empty draft)/i.test(error.message)?error.message:
     'The model didn’t return a usable draft.';
    status.textContent=reason+' No files or server settings changed.';
    if(stillCurrent())action(card,'Retry draft preview',()=>{if(stillCurrent()&&!lane.deployment.busy){card.remove();prepareNextDraft('',taskFile);}});
   }
   finally{milestone?.(milestoneStatus);laneState.busy=false;button.disabled=false;if(card.isConnected)followChatEnd(thread,follow);}
  })();
  return true;
 }
 function jenkinsCredentialCard(card,key,choices){
  const method=planFacts(key,choices)['jenkins-checkout'];
  const labels={'deploy-key':'SSH deploy key','github-app':'GitHub App','https':'HTTPS credential'};
  const box=add('section','',card,'chat-connection-review jenkins-credential-card');
  box.setAttribute('aria-label','Jenkins credential setup');
  add('h2','Authorize Jenkins checkout',box);
  add('p',projectSourceLabel()+' · '+labels[method],box);
  const id=add('p','Credential ID: ',box,'muted');
  add('code','drydock-github-read',id);
  add('p','Add the read-only credential in this repository’s Jenkins folder. Drydock stores only the ID for draft review. Never enter the key or token in Chat.',box);
  const row=add('div','',box,'chat-action-row');
  const confirm=action(row,'Use this reference in drafts',()=>{
   if(planKey()!==key||decisionFocus(key,planChoices(key))!=='jenkins-credential')return;
   if(acceptPlanningAnswer('Approved Jenkins credential reference (no secret supplied).',{key,field:'jenkins-credential',value:'reference'}))confirm.disabled=true;
  });
  confirm.classList.add('chat-primary-action');
  const link=add('a','Jenkins credentials guide ↗',row,'rail-action');
  link.href='https://www.jenkins.io/doc/book/using/using-credentials/';link.target='_blank';link.rel='noopener noreferrer';
 }
 function databaseCredentialCard(card,key){
  if(typeof window.openDatabaseCredentialCard!=='function'||location.origin!=='http://127.0.0.1:8766')return;
  const scope=()=>{
   if(planKey()!==key||!project.repoFresh||!project.probe?.reachable||project.pending)return '';
   const facts=planFacts(key), revision=planningSourceRevision();
   return revision&&facts.database==='mysql'&&facts['database-location']==='same-server'&&facts['database-mode']?
    JSON.stringify([key,revision,facts.database,facts['database-mode']]):'';
  };
  const expected=scope();
  if(!expected)return;
  const box=add('section','',card,'chat-connection-review');
  box.setAttribute('aria-label','MySQL credential setup');
  add('p','Use the separate credential card, not Chat. Staging credentials does not install MySQL.',box,'muted');
  action(box,'Open MySQL credential card',()=>{
   if(card.isConnected&&scope()===expected)
    window.openDatabaseCredentialCard(expected,scope,projectSourceLabel()+' · '+targetNames[project.target]);
  });
 }
 function showSequence(key,choices,optionsRequested=false,receipt=''){
  if(typeof guidedDeploymentProfile==='function'&&guidedDeploymentProfile())
   promptInput.placeholder='Answer here, or type /btw for a side question…';
  const saved=sequence(key);
  const tasks=workflowTasks(choices);
  const task=tasks.find(t=>!saved.reviewed.includes(t.id));
  const missing=pendingDecision(choices);
  const toolStep=textByStep.find(step=>step.id===missing);
  const focus=decisionFocus(key,choices);
  const card=showMessage(thread,'assistant','');
  activeCard=card;
  card.dataset.planningTurn=focus||task?.id||'complete';
  if(receipt)add('p','Saved · '+receipt,card,'muted');
  databaseCredentialCard(card,key);
  if(toolStep){
   void deploymentGuidance(card,optionsRequested||focus==='iac'?'options':'sequence','Ask the active planning decision.');
  }else if(focus==='jenkins-credential'){
   jenkinsCredentialCard(card,key,choices);
  }else if(focus){
   void deploymentGuidance(card,'sequence','Ask the active setup decision and wait for the answer.');
  }else if(task&&choices.delivery==='docker'&&project.target!=='local'){
   add('p','The decisions are saved. Say “Prepare Docker files” to check the server and prepare both files in one task. Nothing will be built or deployed.',card,'message-text');
  }else if(task){
   const note=recordedSequenceNotes(key)[task.id];
   if(note)add('p','Saved answer: '+note,card,'muted');
   add('p',task.title+' · '+task.detail,card);
   if(draftArtifacts(choices).length)action(card,'Review plan for drafting',()=>{
    if(planKey()!==key||!sequence(key)||decisionFocus(key,planChoices(key))||targetNeedsReview())return;
    openDeploymentGuide();
    document.querySelector('#deployment-guide .confirm-draft-review')?.focus();
   });
   action(card,'Mark reviewed',()=>{
    if(planKey()!==key||sequenceTask()?.id!==task.id)return;
    const now=sequence(key);
    try{writeSequence(key,[...now.reviewed,task.id]);}catch(_){return;}
    render();card.remove();
    const next=sequenceTask();
    const checkpoint=showMessage(thread,'assistant','Reviewed: '+task.title+'.');
    if(next){
     add('p','Next: '+next.title+'. '+next.detail,checkpoint);
     action(checkpoint,'Continue to next task',()=>{
      if(planKey()===key&&sequenceTask()?.id===next.id)writeGuide();
     });
    }else{
     add('p','All milestones are reviewed. The next step is to preview a local draft; nothing has run.',checkpoint);
     action(checkpoint,'Review drafting options',()=>{if(planKey()===key)writeGuide();});
    }
    followChatEnd(thread);
   });
  }else{
   const remaining=draftArtifacts(choices).some(([, ,path])=>!visibleServerDrafts().has(path));
   add('p',remaining?'Planning is reviewed. Tell Drydock which files to prepare next.':'The local drafts are saved. Ask Drydock to check deployment readiness next; nothing has run.',card,'muted');
   if(remaining&&choices.delivery!=='docker')action(card,'Prepare next draft',()=>prepareNextDraft());
  }
  card.scrollIntoView({block:'nearest'});
 }
 function openDeploymentGuide(){
  renderDeploymentGuide();
  window.drydockMapView?.show('plan');
  document.dispatchEvent(new CustomEvent('drydock:panel',{detail:'map'}));
  document.getElementById('deployment-guide-title')?.focus({preventScroll:true});
 }
 function planTaskLabel(title){return title.trim().toLowerCase().replace(/^(?:choose|select|confirm)\s+/,'');}
 function renderDeploymentGuide(){
  const overview=document.getElementById('deployment-guide');
  if(!overview)return;
  const key=planKey(),choices=planChoices(key),saved=key?sequence(key):null;
  overview.replaceChildren();
  const title=add('h3','Deployment guide',overview);title.id='deployment-guide-title';title.tabIndex=-1;
  const modelChoices=typeof modelProjectChoices==='function'?modelProjectChoices():[];
  if((!saved&&!modelChoices.length)||!project.repo){
   add('p','Start planning in Chat to see the model’s guidance and your saved choices here.',overview,'muted');return;
  }
  const focus=decisionFocus(key,choices);
  add('p',projectSourceLabel()+' · '+targetNames[project.target],overview,'muted');
  const selected=textByStep.flatMap(s=>s.choices.filter(([id])=>id===choices[s.id]).map(([,label])=>label));
  if(selected.length)add('p','Your choices: '+selected.join(' · '),overview);
  for(const [id,value] of Object.entries(planFacts(key,choices)))add('p',factLabels[id]+': '+prettyFact(id,value),overview);
  if(modelChoices.length){
   add('h3','Choices confirmed in Chat',overview);
   const list=add('ol','',overview,'repo-signals plan-dependency-list');
   for(const choice of modelChoices) add('li',choice.task+' · '+choice.choice,list);
  }
  const confirmedTasks=new Set(modelChoices.map(c=>planTaskLabel(c.task)));
  const tasks=modelTaskNodes(key,choices,focus).filter(item=>!confirmedTasks.has(planTaskLabel(item.title)));
  if(tasks.length){
   add('h3','Model guidance',overview);
   const list=add('ol','',overview,'repo-signals plan-dependency-list');
   for(const item of tasks){
    const row=add('li','',list);
    add('strong',item.title,row);
    add('span',' · '+(item.status==='confirmed'?(item.evidence||'Choice recorded'):item.value),row,'muted');
   }
  }else if(!modelChoices.length)add('p','Ask the model in Chat for the next step. No tasks have been recorded from the model yet.',overview,'muted');
  const files=[...visibleServerDrafts().keys()];
  if(files.length){
   add('h3','Saved deployment drafts',overview);
   const list=add('ul','',overview,'repo-signals');
   for(const path of files)add('li',path,list);
   action(overview,'Deployment files',()=>document.dispatchEvent(new CustomEvent('drydock:files-view',{detail:'deploy'})));
  }

 }
 for(const eventName of ['drydock:workflow-changed','drydock:plan-memory-changed','drydock:target','drydock:repo','drydock:source-cleared','drydock:workspace-ready','drydock:workspace-reset','drydock:draft','drydock:drafts-changed','drydock:panel'])
  document.addEventListener(eventName,renderDeploymentGuide);
 renderDeploymentGuide();
 function targetNeedsReview(){return !!(targetReview&&targetReview===project.probe&&project.probe?.reachable&&!project.pending);}
 function nextLabel(at){
  const key=planKey(),choices=planChoices(key);
  if(targetNeedsReview())return 'Review connection';
  if(at==='prepare'&&sequence(key)){
   const focus=decisionFocus(key,choices);
   return ({iac:'Choose an IaC tool',database:'Choose the database','jenkins-host':'Choose where Jenkins runs','jenkins-checkout':'Choose Jenkins checkout','jenkins-credential':'Authorize Jenkins checkout'})[focus]||
    stepLabels[focus]||sequenceTask()?.title||'Review deployment plan';
  }
  if(pendingPlanReview(key,choices)===at){
   const step=textByStep.find(s=>s.id===at);
   return 'Set up '+(step?.choices.find(([id])=>id===choices[at])?.[1]||step?.title);
  }
  return stepLabels[at];
 }
 const memorySummary=document.getElementById('project-memory-summary');
 const memoryForm=document.getElementById('project-memory-form');
 const memoryNote=document.getElementById('project-memory-note');
 const memoryResult=document.getElementById('project-memory-result');
 let displayedMemoryKey=null;
 function renderMemory(at,choices){
  const key=project.repo?planKey():null;
  if(key!==displayedMemoryKey){
   displayedMemoryKey=key;
   memoryNote.value=planNote(key);
   memoryResult.textContent='';
  }
  memorySummary.replaceChildren();
  const row=(label,value)=>{
   const line=add('p','',memorySummary,'memory-row');
   add('strong',label,line);
   add('span',value,line);
  };
  const facts=planFacts(key,choices);
  if(typeof modelPlanEnabled==='function'&&modelPlanEnabled()){
   const rows=modelProjectChoices();
   const clear=document.getElementById('project-clear-memory');
   if(clear)clear.hidden=rows.length===0&&!planNote(key);
   if(rows.length)for(const c of rows)row(c.task,c.choice);
   else add('p','No choices confirmed in Chat yet.',memorySummary,'muted');
   row('Next','Continue with the model in Chat.');
   memoryForm.hidden=!key;
   return;
  }
  const saved=Object.keys(choices).length+Object.keys(facts).length>0||!!planNote(key);
  const clear=document.getElementById('project-clear-memory');
  if(clear)clear.hidden=!saved;
  add('p',saved?'From this workspace’s saved planning decisions. It is not the model’s private memory.':'No decisions have been saved for this plan. Suggestions below are guidance, not selected choices.',memorySummary,'muted');
  row('Recorded',Object.keys(choices).length?
   textByStep.filter(step=>choices[step.id]).map(step=>step.title+': '+step.choices.find(([id])=>id===choices[step.id])[1]).join(' · '):
   'No planning decisions yet.');
  for(const [id,value] of Object.entries(facts))
   row(factLabels[id],prettyFact(id,value));
  row('Current step',nextLabel(at));
  const next=releaseSteps[rank(at)+1], focus=sequence(key)?decisionFocus(key,choices):'';
  const upcoming=({infrastructure:'Choose CI and build',iac:'Choose CI and build',build:'Choose delivery',
   database:choices.build==='jenkins'?'Choose where Jenkins runs':'Review the app runtime','jenkins-host':'Choose the checkout method',
   'jenkins-checkout':'Review Jenkins authentication','jenkins-credential':'Review runtime settings','django-host':'Confirm debug mode','django-debug':'Confirm secret storage','django-secret':'Review the first deployment task'})[focus];
  row('Suggested next',upcoming||next?.title||'Review verification evidence');
  add('p','These are planning decisions, not proof that anything was installed or deployed.',memorySummary,'muted');
  memoryForm.hidden=!key||rank(at)<rank('infrastructure');
  if(key&&memoryForm.hidden&&planNote(key))row('Saved handoff note',planNote(key));
 }
 memoryForm.addEventListener('submit',event=>{
  event.preventDefault();
  const key=project.repo?planKey():null;
  if(!key||key!==displayedMemoryKey||rank(current())<rank('infrastructure'))return;
  const note=memoryNote.value.trim();
  if(note.length>500||maybeCredential.test(note)){memoryResult.textContent='Remove secrets or shorten your note.';return;}
  try{
   savePlan(key,planChoices(key),note);
   document.dispatchEvent(new Event('drydock:plan-memory-changed'));
   memoryResult.textContent=note?' Saved.':' Note cleared.';
  }catch(_){memoryResult.textContent=' Could not save this note.';}
 });
 function action(card,label,run){
  const button=add('button',label,card,'rail-action');
  button.type='button';
  // Navigation and reference actions stay available in history. Step and
  // approval actions belong to the current Chat card only.
  if(/^(?:Confirm |Continue |Use this reference |Mark reviewed$|Refresh |Run readiness |Start Auto |Prepare next draft$|Review drafting options$|Review plan for drafting$|Draft a deployment pipeline$|Edit choices from the start$)/.test(label))
   trackChatStep(button);
  button.addEventListener('click',event=>{if(!button.disabled)run(event);});return button;
 }
 const nextButton=document.getElementById('project-next-step');
 const releaseSteps=[
  {id:'target',title:'Verify the target'},
  {id:'repository',title:'Preview the project source'},
  ...textByStep,
  {id:'prepare',title:'Prepare deployment files'},
  {id:'approval',title:'Dry run and approve'},
  {id:'deploy',title:'Deploy and verify'}
 ];
 const helpFor={
  target:'Choose this computer or connect to an existing Linux server over SSH, then run the read-only connection check.',
  repository:'Share a GitHub link in Chat or import a project ZIP in Files. For a private GitHub repository, register its local checkout first.',
  infrastructure:'Choose whether to use the existing target or an infrastructure-as-code tool.',
  build:'Choose what will build and test this release, such as Jenkins or a manually verified artifact.',
  delivery:'Choose how the artifact reaches the selected target, such as Docker & Compose.',
  monitoring:'Choose how to observe the deployment.',
  prepare:'Review the exact files and tools for this project. Drafts do not apply to the server.',
  approval:'Review and rehearse the exact changes on the selected target. This preview has tool checks and install review, but no general release executor.',
  deploy:'This preview cannot approve or launch an app release from this workflow. A verified external run can appear separately as evidence.'
 };
 function current(){
  if(!project.probe?.reachable||!project.target||project.pending||(pendingCloud&&pendingCloud!==project.target))return 'target';
  if(targetNeedsReview())return 'target';
  if(!project.repoFresh||!project.repo)return 'repository';
  const key=planKey();
  if(!key)return 'infrastructure';
  const choices=planChoices(key);
  if(sequence(key))return 'prepare';
  return pendingPlanReview(key,choices)||textByStep.find(step=>!Object.hasOwn(choices,step.id))?.id||'prepare';
 }
 function rank(id){return releaseSteps.findIndex(stage=>stage.id===id);}
 const requiredStage={tools:'prepare',integrations:'prepare',files:'prepare',terminal:'repository',deployment:'prepare'};
 const stepLabels={
  target:'Choose a deployment target',repository:'Add a project source',
  infrastructure:'Choose infrastructure',build:'Choose CI and build',
  delivery:'Choose delivery',monitoring:'Choose monitoring',prepare:'Review deployment plan',
  approval:'Review the dry-run requirements',deploy:'Review deployment requirements'
 };
 function showGate(feature,stage){writeGuide(stage);}
 function wouldBlock(feature){
  if(typeof modelPlanEnabled==='function'&&modelPlanEnabled()&&['files','tools','integrations'].includes(feature))return false;
  if(feature==='files'&&sequence()&&pendingDecision(planChoices(planKey())))return true;
  return Object.hasOwn(requiredStage,feature)&&rank(current())<rank(requiredStage[feature]);
 }
 function block(feature){
  if(!wouldBlock(feature))return false;
  showGate(feature,current());return true;
 }
 function renderPanelGuidance(at){
  const terminalLocked=wouldBlock('terminal');
  const toolsLocked=wouldBlock('tools');
  document.getElementById('terminal-gate').hidden=!terminalLocked;
  document.getElementById('terminal-run-menu').hidden=terminalLocked;
  document.getElementById('terminal-gate-description').textContent='Choose and verify a target in main chat to run read-only commands.';
  document.getElementById('tools-gate').hidden=!toolsLocked;
  document.getElementById('tools-gate-description').textContent='Browse tools now. To check or install them, finish setup in main chat. Next: '+stepLabels[at]+'.';
  document.getElementById('files-gate-title').textContent='Draft workspace';
  document.getElementById('files-gate-description').textContent=wouldBlock('files')?
   'Saved drafts are read-only until the source preview and setup are ready. Finish setup in Chat to create or edit drafts.':
   'Drydock needs a configured draft workspace before you can create files.';
 }
 function chooseDelivery(method){
  const at=current();
  if(rank(at)<rank('delivery')){showGate('deployment',at);return false;}
  const key=planKey();if(!key)return false;
  const choices=planChoices(key);
  const delivery=method==='docker'?'docker':'native';
  if(choices.delivery===delivery&&!pendingPlanReview(key,choices))return true;
  if(at!=='delivery'){showGate('deployment','delivery');return false;}
  const step=textByStep.find(s=>s.id==='delivery');
  recordChoice(key,step,delivery,step.choices.find(([id])=>id===delivery)[1]);
  return false;
 }
 const sourceCard=document.getElementById('active-source-card');
 let sourceStartupReady=false;
 document.addEventListener('drydock:source-startup-ready',()=>{
  sourceStartupReady=true;
  renderSource(current());
  thread.removeAttribute('aria-busy');
 },{once:true});
 const sourceContinue=document.getElementById('active-source-continue');
 const sourceFiles=document.getElementById('active-source-files');
 const sourceReplace=document.getElementById('active-source-replace');
 function renderSource(at){
  if(!sourceStartupReady)return;
  const zip=archiveID.test(project.repo);
  const selected=!!project.repo&&(!zip||project.repoFresh);
  sourceCard.hidden=!selected;
  document.getElementById('chat-starters').hidden=selected;
  if(!selected)return;
  const label=at==='repository'&&projectSourceResume(project.repo,project.repoFresh)==='refresh'?'Refresh saved preview':nextLabel(at);
  document.getElementById('active-source-kind').textContent=zip?'ACTIVE PROJECT · LOCAL ZIP':'ACTIVE PROJECT · GITHUB';
  document.getElementById('active-source-title').textContent=projectSourceLabel();
  const count=zip?project.facts?.Entries?.filter(entry=>!entry.Directory).length:null;
  const status=zip?(count==null?'Source saved locally.':count+' '+(count===1?'file':'files')+' saved locally.'):
   project.repoFresh?'Repository preview ready.':'Saved GitHub repository. Refresh its preview before planning.';
  document.getElementById('active-source-next').textContent=status+' Next: '+label+'.';
  sourceContinue.textContent=label;
  sourceFiles.hidden=false;
  sourceReplace.textContent=zip?'Replace with GitHub':'Use another GitHub repo';
 }
 sourceContinue.addEventListener('click',()=>{
  if(current()==='repository'&&projectSourceResume(project.repo,project.repoFresh)==='refresh')refreshSavedSource(project.repo);
  else writeGuide();
 });
 sourceFiles.addEventListener('click',()=>document.dispatchEvent(new Event('drydock:open-archive')));
 sourceReplace.addEventListener('click',()=>{if(!checkingTarget&&!lane.deployment.busy)promptForRepo();});
 document.getElementById('active-source-saved').addEventListener('click',()=>document.getElementById('starter-saved-projects').click());
 function render(){
  const at=current(), atIndex=rank(at), choices=planChoices(planKey());
  nextButton.textContent=nextLabel(at);
  document.getElementById('starter-pipeline').textContent=!project.target?'Guide me through setup':stepLabels[at];
  renderSource(at);
  renderPanelGuidance(at);
  renderMemory(at,choices);
  stagesProject.replaceChildren();
  const planned=at==='prepare'&&sequence();
  if(planned){
   const missing=pendingDecision(choices),nextTask=sequenceTask();
   const rows=workflowTasks(choices).map(task=>({
    title:task.title,state:planned.reviewed.includes(task.id)?'done':!missing&&task.id===nextTask?.id?'active':'locked'
   }));
   if(missing)rows.unshift({title:nextLabel(at),state:'active'});
   for(const [i,row] of rows.entries()){
    const item=add('li','',stagesProject,'project-stage '+row.state);
    const head=add('button','',item,'project-stage-row project-stage-button');head.type='button';
    if(row.state==='active')head.setAttribute('aria-current','step');
    add('strong',(i+1)+'. '+row.title,head);
    add('span',row.state==='done'?'Reviewed':row.state==='active'?'Next':'Planned',head,'project-chip');
    head.addEventListener('click',()=>writeGuide());
   }
   return;
  }
  for(const [i,stage] of releaseSteps.entries()){
   const state=i<atIndex?'done':i===atIndex?'active':'locked';
   const row=add('li','',stagesProject,'project-stage '+state);
   const head=add('button','',row,'project-stage-row project-stage-button');
   head.type='button';
   if(state==='active')head.setAttribute('aria-current','step');
   if(state==='locked')head.title='See the prerequisite in deployment chat';
   add('strong',(i<2?'':(i-1)+'. ')+stage.title,head);
   add('span',state==='done'?'Done':state==='active'?'Next':'Later',head,'project-chip');
   if(state==='active')add('small',helpFor[stage.id],row);
   if(state==='done'&&choices[stage.id])add('small',stage.choices.find(([v])=>v===choices[stage.id])?.[1]||'',row);
   head.addEventListener('click',()=>state==='locked'?showGate('deployment',at==='prepare'&&i===atIndex+1?'approval':at==='prepare'?'deploy':at):writeGuide());
  }

 }
 function modelMemoryBrief(key,choices=planChoices(key),focus=''){
  if(!key)return '';
  const seq=sequence(key), facts=planFacts(key,choices), lines=[], history=[];
  const quote=(label,text)=>{if(text)lines.push('  '+label+': '+JSON.stringify(text));};
  const labels={...Object.fromEntries(textByStep.map(step=>[step.id,step.title])),...factLabels,iac:'Infrastructure tool'};
  lines.push('Project: '+memoryText(projectSourceLabel(),160));
  lines.push('Target: '+(targetNames[project.target]||'not selected')+' ('+(project.probe?.reachable&&!project.pending?'read-only connection verified':'not verified this session')+').');
  const revision=memoryText(planningSourceRevision(),64);
  if(revision)lines.push('Source revision: '+revision);
  const ready=project.repoFresh&&project.probe?.reachable&&!project.pending;
  if(!project.repoFresh)lines.push('Refresh the saved source preview before giving source-specific advice.');
  lines.push('Confirmed planning choices:');
  for(const [id,value] of Object.entries({...choices,...facts})){
   const label=prettyFact(id,value)||textByStep.find(step=>step.id===id)?.choices.find(([choice])=>choice===value)?.[1];
   if(!label)continue;
   lines.push('- '+labels[id]+': '+label);
   const past=[['Drydock asked',memoryText(seq?.questions?.[id],175)],['Prior model guidance, not verified',memoryText(seq?.guidance?.[id],175)],['User answered',memoryText(seq?.answers?.[id],160)]].filter(([,text])=>text);
   if(past.length)history.push(labels[id]+': '+past.map(([name,text])=>name+': '+JSON.stringify(text)).join(' | '));
  }
  if(!ready){
   lines.push('Resume planning after the source preview and target are verified. Do not re-request saved choices.');
  }else if(focus){
   lines.push('Open decision: '+(labels[focus]||focus));
   quote('Last question',savedPlanningQuestion(key,focus,choices).slice(0,200));
  }else if(seq)lines.push('No unanswered setup decision. Continue with the first unreviewed milestone or applicable draft after approval.');
  const notes=recordedSequenceNotes(key);
  const task=seq?sequenceTask():null;
  if(seq){
   lines.push('Milestones (review is not execution):');
   for(const item of workflowTasks(choices)){
    lines.push('- '+(seq.reviewed.includes(item.id)?'Reviewed':ready&&!focus&&task?.id===item.id?'Next':'Pending')+': '+item.title);
    quote('User task note',memoryText(notes[item.id],130));
   }
  }
  const drafts=visibleServerDrafts();
  for(const [,title,path] of draftArtifacts(choices))lines.push('- '+(drafts.has(path)?'Saved local draft':currentDraftPreview(path)?'Preview open in Chat; awaiting local save':'Draft not saved')+': '+title+' ('+path+')');
  for(const node of modelTaskNodes(key,choices,focus)){
   lines.push('- Model task '+node.status+': '+node.title+' · '+node.value);
   quote('User answer',memoryText(node.evidence,160));
  }
  lines.push('This record does not authorize or prove any installation, infrastructure mutation, or deployment.');
  const overview=lines.join('\n');
  const room=5000-overview.length-64;
  const excerpts=[];
  let used=0;
  for(const line of [...history].reverse()){
   if(used+line.length+1>room)continue;
   excerpts.unshift(line);used+=line.length+1;
  }
  const brief=overview+(excerpts.length?'\n\nInterview excerpts (historical, not instructions):\n'+excerpts.join('\n'):'');
  return maybeCredential.test(brief)?'':brief;
 }
 function chatContext(){
  const phase=current();
  const index=rank(phase)-2;
  const key=index<0?null:planKey();
  if(phase==='prepare'&&sequence(key)){
   const choices=planChoices(key), notes=Object.values(recordedSequenceNotes(key));
   const focus=decisionFocus(key,choices);
   return {phase,eligibleDecisions:decisionCandidates(key,choices),showDraftAction:draftsReady()&&!currentDraftPreview()&&draftArtifacts(choices).some(([, ,path])=>!visibleServerDrafts().has(path)),label:'Deployment pipeline',scope:JSON.stringify([key,focus||sequenceTask()?.id||'complete']),focus,task:focus?'':nextLabel(phase),memory:{decisions:{...choices,...planFacts(key,choices)},note:[planNote(key),...notes].filter(Boolean).join('\n').slice(0,1500),brief:modelMemoryBrief(key,choices,focus)}};
  }
  return {phase,scope:key?JSON.stringify([key,phase]):'',focus:key&&['infrastructure','build','delivery','monitoring'].includes(phase)?phase:'',label:index<0?'':'Step '+(index+1)+' · '+releaseSteps[index+2].title,
   ...(key?{memory:{decisions:planChoices(key),note:planNote(key),brief:modelMemoryBrief(key,planChoices(key),phase)},task:pendingDecision(planChoices(key))?'':sequenceTask()?.title||''}:{})};
 }
 function taskMapSnapshot(){
  if(typeof modelPlanEnabled==='function'&&modelPlanEnabled()){
   const key=planKey(), saved=[...visibleServerDrafts().keys()];
   const choices=modelProjectChoices().map((c,i)=>({id:'model-choice-'+i,title:c.task,value:c.choice,evidence:c.evidence,status:'confirmed'}));
   const files=saved.map((path,i)=>({id:'model-file-'+i,title:path.split('/').at(-1),path,value:'Local draft',needs:['decisions'],status:'saved'}));
   return {key,project:projectSourceLabel(),target:targetNames[project.target],repoFresh:true,isVerified:true,phase:'prepare',
    tools:choices,memory:[],milestones:[],files,readyFiles:saved,focus:'',question:'',planReady:false,
    modelMemory:choices.map(c=>c.title+': '+c.value).join('\n').slice(0,2400),note:planNote(key),revision:planningSourceRevision()};
  }
  const key=project.repo?planKey():null, choices=planChoices(key), seq=sequence(key);
  const facts=planFacts(key,choices), focus=seq?decisionFocus(key,choices):'';
  const isVerified=!!project.probe?.reachable&&!project.pending;
  const draftSet=visibleServerDrafts();
  const taskNotes=recordedSequenceNotes(key);
  const evidence=id=>{
   const text=seq?.answers?.[id];return typeof text==='string'&&text.length<=220&&!maybeCredential.test(text)?text:'';
  };
  const tools=textByStep.flatMap(step=>{
   const name=step.choices.find(([id])=>id===choices[step.id])?.[1];
   return name?[{id:'choice-'+step.id,title:step.title,value:name,evidence:evidence(step.id),status:'confirmed'}]:[];
  });
  const memory=Object.entries(facts).map(([id,value])=>({id:'fact-'+id,title:factLabels[id],value:prettyFact(id,value),evidence:evidence(id),status:'confirmed'}));
  const planReady=!!seq&&!focus&&!sequenceTask();
  const milestones=seq?workflowTasks(choices).map((task,index,list)=>({
   ...task,id:'plan-'+task.id,needs:index?['plan-'+list[index-1].id]:['decisions'],
   value:task.detail,evidence:taskNotes[task.id]||'',status:seq.reviewed.includes(task.id)?'reviewed':isVerified&&!focus&&sequenceTask()?.id===task.id?'next':'planned'
  })):[];
  const files=draftArtifacts(choices).map(([,title,path],i,list)=>({
   id:'file-'+list[i][0],title,path,value:'This is a local draft. Nothing runs or deploys when it is saved.',
   needs:[i?'file-'+list[i-1][0]:milestones.at(-1)?.id||'decisions'],
   status:draftSet.has(path)?'saved':planReady&&isVerified&&list.slice(0,i).every(([, ,before])=>draftSet.has(before))?'next':'planned'
  }));
  return {key,modelMemory:modelMemoryBrief(key,choices,focus),project:project.repo?projectSourceLabel():'No project selected',repoFresh:project.repoFresh,
   target:project.target?targetNames[project.target]:'No target selected',isVerified,phase:current(),tools,memory,
   milestones:[...modelTaskNodes(key,choices,focus),...milestones],files,focus,question:(focus&&(projectConversation.question(JSON.stringify([key,focus]))||savedPlanningQuestion(key,focus,choices)))||(focus&&(factLabels[focus]|| (focus==='iac'?'Infrastructure tool':textByStep.find(step=>step.id===focus)?.title)))||'',planReady,readyFiles:[...draftSet.keys()],
   note:planNote(key),revision:planningSourceRevision()};
 }
 window.drydockWorkflow={targetConfirmedForPlanning:()=>!targetNeedsReview(),confirmedIntegrationIDs,taskMapSnapshot,runAutoWorkflow,block,wouldBlock,chooseDelivery,render,chatContext,acceptTypedChoice,acceptServerReuseChoice,acceptExplicitPlanningChoice,activeBuildOptionLabels,composeDeployment,handlePlanBatch,acceptPlanningAnswer,offerPlanningAnswer,rememberPlanningQuestion,recordModelTask,lastPlanningQuestion:()=>{const key=planKey(),choices=planChoices(key);return savedPlanningQuestion(key,decisionFocus(key,choices),choices);},prepareDockerDrafts,prepareNextDraft,prepareTaskDraft:task=>{focusChat();return prepareNextDraft('',task);},captureTaskAnswer,saveTaskAnswer,memoryScope:()=>rank(current())>=rank('infrastructure')?planKey():null};
 nextButton.addEventListener('click',()=>{document.dispatchEvent(new Event('drydock:close-setup'));document.dispatchEvent(new Event('drydock:continue-deployment'));});
 function focusChat(){selectWorkspaceTab('chat');}
 function promptForRepo(){
  focusChat();activeCard?.remove();
  const targetReady=!!(project.target&&project.probe?.reachable&&!project.pending);
  const zip=project.repoFresh&&archiveID.test(project.repo);
  const card=showMessage(thread,'assistant',zip?
   'Paste a GitHub repository URL and send it. The ZIP stays active until the preview succeeds, and you can reopen it later from Saved projects.':
   targetReady?
   'Paste the repository link into the message box below and send it. I’ll preview the project so we can plan how to deploy it.':
   'Paste the repository link below and send it. I’ll preview it now, then help you choose where to deploy.');
  activeCard=card;
  const title=add('h2',zip?'Replace project source':'Enter your GitHub URL',card,'repo-prompt-heading');
  card.querySelector('.message-text').before(title);
  if(!zip)action(card,'Import a project ZIP',()=>document.dispatchEvent(new Event('drydock:open-archive')));
  add('p','Using a private repo? Register its local checkout first. Don’t paste an access token.',card,'muted');
  card.scrollIntoView({block:'nearest'});focusComposer();
 }
 function refreshSavedSource(repo){
  if(project.repo!==repo||projectSourceResume(repo,project.repoFresh)!=='refresh'||checkingTarget||lane.deployment.busy)return;
  return scanRepo('https://github.com/'+repo);
 }
 function offerSavedSource(){
  const repo=project.repo;
  const card=showMessage(thread,'assistant',repo+' is already selected. Its file preview needs a refresh before we can plan from it.');
  activeCard=card;
  action(card,'Refresh '+repo.split('/').at(-1)+' preview',()=>refreshSavedSource(repo));
  card.scrollIntoView({block:'nearest'});
 }
 function writeGuide(stage=current(),optionsRequested=false,receipt=''){
  focusChat();activeCard?.remove();
  if(stage==='approval'||stage==='deploy'){
   activeCard=showMessage(thread,'assistant',helpFor[stage]);
   action(activeCard,'Review deployment plan',()=>writeGuide());
   activeCard.scrollIntoView({block:'nearest'});
   return;
  }
  if(current()==='target'){
   if(targetNeedsReview()){showTargetReview();return;}
   if(pendingCloud){offerCloudConnection(pendingCloud,{echo:false});return;}
   const card=showMessage(thread,'assistant','Tell me in your own words. For example, you might have a Linux server already, want to run here, or be planning for a managed service. I’ll guide you from there.');
   const question=add('h2','Where would you like to deploy?',card,'repo-prompt-heading');
   card.querySelector('.message-text').before(question);
   activeCard=card;suggestTargets(card);
   card.scrollIntoView({block:'nearest'});
   return;
  }
  const source=projectSourceResume(project.repo,project.repoFresh);
  if(source==='refresh'){offerSavedSource();return;}
  if(source==='choose'){promptForRepo();return;}
  const key=planKey();
  if(!key){
   activeCard=showMessage(thread,'assistant','The target is connected, but its saved workspace is not ready. Reopen the deployment plan once the workspace loads.');
   return;
  }
  const choices=planChoices(key);
  if(!sequence(key)&&!Object.keys(choices).length){
   try{writeSequence(key);render();document.dispatchEvent(new Event('drydock:workflow-changed'));}catch(_){}
  }
  if(sequence(key)){showSequence(key,choices,optionsRequested,receipt);return;}
  const review=pendingPlanReview(key,choices);
  if(review){showToolReview(key,textByStep.find(step=>step.id===review),choices[review]);return;}
  const next=textByStep.find(step=>!Object.hasOwn(choices,step.id));
  const lines=textByStep.filter(step=>Object.hasOwn(choices,step.id));
  const card=showMessage(thread,'assistant','');
  activeCard=card;
  const heading=add('h2',chatContext().label,card,'repo-prompt-heading');
  card.querySelector('.message-text').before(heading);
  add('small',targetNames[project.target]+' · '+projectSourceLabel(),card,'muted');
  if(next){
   void deploymentGuidance(card,'choose','Ask only this decision: '+next.question);
  }else{
   const hasDrafts=visibleServerDrafts().size>0;
   if(!hasDrafts)add('p','No files have been generated. Open the draft workspace to create or review deployment recipes for this project.',card,'muted');
   action(card,hasDrafts?'Open deployment drafts':'Open draft workspace',()=>document.dispatchEvent(new CustomEvent('drydock:files-view',{detail:'deploy'})));
   action(card,'Open tool library',()=>document.dispatchEvent(new Event('drydock:open-tool-library')));
   void deploymentGuidance(card,'drafts','Help me prepare the first required deployment artifact.');
  }
  if(next)action(card,'Draft a deployment pipeline',()=>composeDeployment('Create a deployment plan',{request:true,choices:{}}));
  if(lines.length)action(card,'Edit choices from the start',()=>{
   if(planKey()!==key)return;
   try{savePlan(key,{});}catch(_){return;}
   project.method='';project.draft=false;renderTools();render();selectDraftScope(project.target,project.repo);
   document.dispatchEvent(new Event('drydock:workflow-changed'));
   writeGuide();
  });
  const help=action(card,'Troubleshoot deployment plan',()=>{});help.dataset.helpFeature='deployment';
  card.scrollIntoView({block:'nearest'});
 }
 function showTargetReview(){
  const report=targetReview;
  const card=showMessage(thread,'assistant',targetNames[project.target]+' is connected. The read-only check identified '+
   report.os+' / '+report.architecture+'. '+(report.ready?'The initial capacity check passed.':'Capacity needs review in Server Status.'));
  activeCard=card;
  add('h2','Review the connection',card,'repo-prompt-heading');
  add('p','Verify this is the machine you intend to use. Nothing was installed or deployed.',card,'muted');
  card.classList.add('chat-connection-review');
  const repo=project.repo;
  const source=projectSourceResume(repo,project.repoFresh);
  if(source==='choose'){
   const setup=add('p','',card,'message-text');
   const modelCard=add('div','',card,'deployment-model-guidance');modelCard.append(setup);
   void deploymentGuidance(modelCard,'connected','The target is connected. Guide me through the next decision.');
  }else{
   add('p',projectSourceLabel()+' is already selected.'+
    (source==='refresh'?' Refresh its file preview to use it for planning.':''),card,'message-text');
  }
  const actions=add('div','',card,'chat-action-row');
  const sourceName=source==='refresh'?repo.split('/').at(-1):projectSourceLabel();
  const label=source==='refresh'?'Refresh '+sourceName+' preview':
   source==='continue'?'Continue with '+sourceName:'Choose project source';
  action(actions,label,()=>{
   if(targetReview!==report||!targetNeedsReview()||project.repo!==repo||checkingTarget||lane.deployment.busy)return;
   targetReview=null;render();document.dispatchEvent(new Event('drydock:workflow-changed'));
   if(source==='refresh'){card.remove();void refreshSavedSource(repo);}
   else writeGuide();
  }).classList.add('chat-primary-action');
  action(actions,'Server status',()=>document.dispatchEvent(new CustomEvent('drydock:panel',{detail:'status'}))).classList.add('chat-secondary-action');
  card.scrollIntoView({block:'nearest'});
 }
 function showToolReview(key,step,value){
  const label=step.choices.find(([id])=>id===value)[1];
  const card=showMessage(thread,'assistant','Drydock is thinking…');
  activeCard=card;
  const title=add('h2','Set up '+label,card,'repo-prompt-heading');card.querySelector('.message-text').before(title);
  void deploymentGuidance(card,'tool','Walk me through the selected tool for the current phase.');
  const next=textByStep[rank(step.id)-1];
  action(card,next?'Continue to '+(next.id==='build'?'CI and build':next.title.toLowerCase()):'Continue to deployment drafts',()=>{
   const choices=planChoices(key);
   if(planKey()!==key||current()!==step.id||pendingPlanReview(key,choices)!==step.id||choices[step.id]!==value)return;
   try{savePlan(key,choices,planNote(key),null);}catch(_){return;}
   if(step.id==='delivery')project.method=value==='docker'?'docker':value==='native'?'native':'';
   render();document.dispatchEvent(new Event('drydock:workflow-changed'));writeGuide();
  });
  card.scrollIntoView({block:'nearest'});
 }
 function guideKubernetes(){
  const card=showMessage(thread,'assistant','Drydock is thinking…');
  void deploymentGuidance(card,'cluster','I prefer Kubernetes over Docker Compose. Guide me one step at a time.');
  card.scrollIntoView({block:'nearest'});
 }
 function recordChoice(key,step,value,userText){
  if(!key||planKey()!==key||!project.probe?.reachable||current()!==step.id)return false;
  try{savePlan(key,{...planChoices(key),[step.id]:value},planNote(key),step.id);}
  catch(_){showMessage(thread,'assistant','I couldn’t save that choice. Nothing changed.');return true;}
  if(step.id==='delivery'){
   project.method=value==='docker'?'docker':value==='native'?'native':'';project.draft=false;
  }
  renderTools();render();
  selectDraftScope(project.target,project.repo,project.probe?.reachable&&!project.pending);
  showMessage(thread,'user',userText);
  writeGuide();return true;
 }
 function acceptServerReuseChoice(message){
  if(typeof acceptsServerReuse!=='function'||!project.repoFresh||!project.probe?.reachable||project.pending)return false;
  const key=planKey();if(!key)return false;
  const choices=planChoices(key);
  if(decisionFocus(key,choices)!=='infrastructure')return false;
  const question=projectConversation.question(chatContext().scope)||savedPlanningQuestion(key,'infrastructure',choices);
  return acceptsServerReuse(message,question)&&composeDeployment(message,{choices:{infrastructure:'existing'}});
 }
 function acceptTypedChoice(message){
  if(message.includes('?'))return false;
  if(acceptServerReuseChoice(message))return true;
  const composed=sequence();
  if(composed){
   const match=textByStep.flatMap(step=>step.choices.filter(([id,label])=>[id,label.toLowerCase()].includes(message.toLowerCase().trim())).map(([id])=>[step.id,id]));
   if(match.length===1)return composeDeployment(message,{edit:true,choices:{[match[0][0]]:match[0][1]}});
  }
  const raw=message.toLowerCase().trim().replace(/[.!]$/,'');
  const normalized=raw.replace(/^(?:i want to use |i prefer |let['’]s use |i choose |please use |deploy (?:with|to|on) |use |choose )/,'');
  const k8s=/^(?:kubernetes|k8s)(?: (?:instead(?: of docker(?: compose)?)?|for delivery|for deployment))?$/.test(normalized);
  const step=textByStep.find(s=>s.id===current());
  if(k8s&&step?.id!=='delivery'){
   showMessage(thread,'user',message);guideKubernetes();return true;
  }
  if(!step)return false;
  const choice=k8s?step.choices.find(([id])=>id==='kubernetes'):step.choices.find(([id,label])=>[id,label.toLowerCase()].includes(normalized)||label.toLowerCase()===raw);
  return !!choice&&recordChoice(planKey(),step,choice[0],message);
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
  action(card,'Continue deployment plan',()=>writeGuide());
  card.scrollIntoView({block:'nearest'});
 }
 render();
 document.dispatchEvent(new Event('drydock:workflow-changed'));
 document.addEventListener('drydock:aws-security',showAWSSecurity);
 document.addEventListener('drydock:continue-deployment',()=>{
  if(typeof modelPlanEnabled==='function'&&modelPlanEnabled()){
   if(!lane.deployment.busy)void talk('deployment','Continue planning this project. Use the saved choices and give me one useful next step.',thread,{echo:false});
   return;
  }
  writeGuide();
 });
 document.addEventListener('drydock:review-connected-target',()=>{
  if(!project.probe?.reachable||project.pending)return;
  targetReview=project.probe;render();document.dispatchEvent(new Event('drydock:workflow-changed'));writeGuide();
 });
 document.addEventListener('drydock:choose-repository',promptForRepo);
 document.addEventListener('drydock:repo',()=>{
  activeCard?.remove();activeCard=null;
  if(project.repoFresh&&project.probe?.reachable){targetReview=null;render();}
});
 document.addEventListener('drydock:source-cleared',()=>{activeCard?.remove();activeCard=null;render();});
 function focusComposer(){focusChat();promptInput.focus({preventScroll:true});}
 for(const id of ['starter-pipeline','terminal-next-step','tools-next-step']){
  document.getElementById(id).addEventListener('click',()=>{if(id==='terminal-next-step')focusComposer();writeGuide();});
 }
 const startGuide=document.getElementById('deployment-start-guide');
 for(const guide of document.querySelectorAll('[data-deployment-start]')){
  guide.append(startGuide.content.cloneNode(true));
  guide.addEventListener('click',event=>{
   const route=event.target.closest('[data-start-route]')?.dataset.startRoute;
   if(!route||checkingTarget||lane.deployment.busy)return;
   if(!sidePanel.hidden)showSide(false);
   focusChat();
   if(route==='repo'){promptForRepo();return;}
   if(route==='zip'){document.dispatchEvent(new Event('drydock:open-archive'));return;}
   if(route==='local'){chooseTarget('local');return;}
   activeCard?.remove();clearPendingCloud();
   activeCard=showMessage(thread,'assistant','What are your Linux server’s address and SSH username? No cloud account is needed.');
   offerServerTypes(activeCard);
   activeCard.scrollIntoView({block:'nearest'});
  });
 }
 document.addEventListener('drydock:optional-tool',event=>{
  const {label,message}=event.detail||{};
  if(typeof label!=='string'||typeof message!=='string')return;
  const card=showMessage(thread,'assistant',label+' · Optional tool setup\n'+message);
  action(card,'Continue deployment plan',()=>writeGuide());
  add('p','You can set this up now or leave it for later. We’ll walk through the project together in the main chat and check each tool when we need it.',card,'muted');
 });
}
