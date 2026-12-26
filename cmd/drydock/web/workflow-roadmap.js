'use strict';

// The execution engine owns the ordered steps. An empty workspace only previews
// the standard path. Never insert a preview stage into a configured workflow.
const roadmapStages={
 infra:['Infrastructure','Choose where to run your app.','Drydock checks the machine before making changes.'],
 github:['Codebase','Add the code you want to ship.','Drydock reads a fixed copy to find the build settings.'],
 host:['Server setup','Prepare the tools on the chosen machine.','Check what is already installed before adding software.'],
 'lab-setup':['Lab setup','Prepare a private test environment.','The lab needs a disposable Ubuntu machine.'],
 images:['Images','Download the app’s building blocks.','Check each download against its expected contents.'],
 cluster:['Cluster','Create a private place to run the app.','The app and database share this test environment.'],
 build:['Build & test','Turn the chosen code into a runnable version.','Check that the build used the intended source.'],
 plan:['Plan','List what will be created, changed or removed.','Review the changes before they take effect.'],
 rehearsal:['Rehearsal','Try the new version in isolation.','Check that it responds before releasing it.'],
 release:['Release','Make the tested version available.','Check that it works and review how to recover.'],
 verify:['Health checks','Test the app and its supporting services.','Confirm that the new version works for users.'],
 monitor:['Monitoring','Track whether the service is healthy.','Look for fresh measurements from the new version.'],
 logs:['Logging','Collect recent messages from the app.','Use them to find the cause of a problem.'],
 recover:['Rollback drill','Test how the app recovers from a failed release.','The healthy version must stay available.'],
 destroy:['Cleanup','Remove the temporary lab resources.','Save anything you need before cleanup.']
};
const roadmapTools={
 go:['Go','Turns Go source files into a program and runs its tests.'],
 java:['Java','Runs the project’s compiled Java application.'],
 rscript:['R','Runs data analysis scripts written in R.'],
 cc:['C compiler','Turns C source files into a program for the chosen machine.'],
 'c++':['C++ compiler','Turns C++ source files into a program for the chosen machine.'],
 cmake:['CMake','Prepares the build for the chosen operating system and compiler.'],
 packer:['Packer','Creates a reusable machine image with the software already installed.'],
 kustomize:['Kustomize','Adapts a shared Kubernetes setup to this environment.'],
 flux:['Flux','Keeps a Kubernetes cluster in sync with changes saved in Git.'],
 nomad:['Nomad','Chooses where services run and restarts them if they fail.'],
 tekton:['Tekton','Runs build and test tasks inside Kubernetes.'],
 buildkite:['Buildkite','Schedules build jobs on the team’s machines.'],
 buildah:['Buildah','Builds a container image from the app and its dependencies.'],
 skopeo:['Skopeo','Inspects or copies container images without running them.'],
 ghcr:['GitHub Container Registry','Stores built images alongside the GitHub project.'],
 harbor:['Harbor','Stores and controls access to container images.'],
 alertmanager:['Alertmanager','Groups alerts and sends them to the right people.'],
 jaeger:['Jaeger','Shows the path a request takes through your services.'],
 cloudwatch:['CloudWatch','Collects logs and measurements from AWS resources.'],
 'azure-monitor':['Azure Monitor','Collects logs and measurements from Azure resources.'],
 trivy:['Trivy','Checks packages and images for known security problems.'],
 syft:['Syft','Lists the packages included in a software build.'],
 caddy:['Caddy','Serves websites and forwards requests to the app.'],
 ruby:['Ruby','Runs the project’s Ruby code.'],
 php:['PHP','Runs the server-side code for PHP applications.'],
 shellcheck:['ShellCheck','Finds common problems in shell scripts without running them.'],
 elixir:['Elixir','Builds and runs Elixir applications.'],
 phoenix:['Phoenix','Provides web routes and request handling for Elixir apps.'],
 kotlin:['Kotlin','Builds the project’s Kotlin code.'],
 javascript:['JavaScript','Powers browser behavior and server-side application code.'],
 vue:['Vue','Builds the interactive parts of a web page.'],
 angular:['Angular','Organizes web pages, forms and navigation in the app.'],
 laravel:['Laravel','Handles requests, database access and background work in PHP.'],
 mysql:['MySQL','Stores the app’s records in database tables.'],
 mongodb:['MongoDB','Stores application data as documents.'],
 elasticsearch:['Elasticsearch','Indexes data so teams can search and analyze it.'],
 django:['Django','Provides web routes and database access for Python apps.'],
 fastapi:['FastAPI','Handles requests to a Python web service.'],
 flask:['Flask','Connects web requests to Python functions.'],
 spring:['Spring Boot','Runs a Java web service and its application settings.'],
 react:['React','Builds the interactive parts of a web interface.'],
 nextjs:['Next.js','Builds and serves pages written with React.'],
 vite:['Vite','Packages the web app into files for release.'],
 aspnet:['ASP.NET Core','Handles incoming web requests in a .NET app.'],
 rails:['Rails','Handles web requests and database access in Ruby.'],
 typescript:['TypeScript','Checks code for type errors and builds JavaScript.'],
 ssh:['SSH','Connects to the selected machine using a secure session.'],
 local:['This computer','Runs the workflow on the machine running Drydock.'],
 server:['Linux server','Runs the app on a machine you connect to over SSH.'],
 aws:['AWS','Hosts the selected server in your Amazon cloud account.'],
 'aws-account':['AWS','Runs the app in your Amazon cloud account.'],
 cloudformation:['CloudFormation','Creates and updates the app’s AWS resources, and undoes a failed change.'],
 azure:['Azure','Hosts the selected server in your Microsoft cloud account.'],
 github:['GitHub','Holds your source code. Drydock reads one specific version.'],
 zip:['Project ZIP','Provides a local copy of your code for this project.'],
 sample:['Warehouse sample','Provides the sample app used in the private lab.'],
 static:['Static files','Packages the site files without running application code.'],
 preview:['Private preview','Serves the tested site on this computer for a limited time.'],
 docker:['Docker','Packages the app with the software it needs to run.'],
 kubernetes:['Kubernetes','Runs containers and replaces unhealthy copies of the app.'],
 kubectl:['Kubernetes CLI','Lets the workflow check and manage a Kubernetes cluster.'],
 jenkins:['Jenkins','Runs automated jobs to build and test the code.'],
 terraform:['Terraform','Describes infrastructure in files and applies the reviewed changes.'],
 opentofu:['OpenTofu','Plans and manages infrastructure from configuration files.'],
 pulumi:['Pulumi','Uses a program to describe and manage cloud resources.'],
 ansible:['Ansible','Sets up machines using a saved list of repeatable steps.'],
 prometheus:['Prometheus','Collects measurements that show whether the app is healthy.'],
 grafana:['Grafana','Turns service measurements into charts and dashboards.'],
 loki:['Loki','Stores application logs so you can search for errors.'],
 postgres:['PostgreSQL','Keeps the application’s data in a database.'],
 redis:['Redis','Keeps frequently used data ready for quick access.'],
 dotnet:['.NET','Builds and runs the .NET application.'],
 node:['Node.js','Runs JavaScript and the project’s build tools.'],
 git:['Git','Tracks changes and identifies the exact version to build.'],
 gh:['GitHub CLI','Lets a job interact with GitHub from the command line.'],
 'github-actions':['GitHub Actions','Runs automated jobs defined in your GitHub repository.'],
 gitlab:['GitLab','Hosts source code and runs project pipelines.'],
 'gitlab-runner':['GitLab Runner','Runs build and test jobs for GitLab.'],
 helm:['Helm','Installs a packaged application into Kubernetes.'],
 argocd:['Argo CD','Keeps a Kubernetes app in sync with the version in Git.'],
 otel:['OpenTelemetry','Collects measurements and traces from the app.'],
 podman:['Podman','Builds and runs isolated copies of the app.'],
 nginx:['NGINX','Routes web requests to the right service.'],
 python:['Python','Runs Python code and tests.'],
 python3:['Python 3','Runs Python code and tests.'],
 cargo:['Cargo','Builds Rust packages and runs their tests.'],
 make:['Make','Runs the build steps listed in the project’s Makefile.'],
 maven:['Maven','Builds Java projects and manages the packages they use.'],
 gradle:['Gradle','Builds the selected project and runs its tests.'],
 mix:['Mix','Builds Elixir projects and runs their tests.']
};
const roadmapMarks=new Set(('amazonwebservices ansible apple argocd azure c cmake cplusplus debian docker dotnetcore elixir git github githubactions gitlab go gradle grafana grafanaloki helm java javascript kotlin kubernetes linux maven nginx nodejs opentelemetry packer php phoenix podman postgresql prometheus pulumi python r react redis ruby rust spring terraform typescript ubuntu windows11').split(' '));
const roadmapAliases={aws:'amazonwebservices','aws-account':'amazonwebservices',cloudformation:'amazonwebservices',server:'linux',dotnet:'dotnetcore',postgres:'postgresql',node:'nodejs',python3:'python',cargo:'rust','github-actions':'githubactions','gitlab-runner':'gitlab',gh:'github',otel:'opentelemetry',loki:'grafanaloki',kubectl:'kubernetes',cc:'c','c++':'cplusplus',mix:'elixir',rscript:'r'};
function roadmapMark(id,target){
 if(id==='jenkins'||id==='sample')return id==='jenkins'?'/jenkins.svg':'/drydock.svg';
 let mark=Object.hasOwn(roadmapAliases,id)?roadmapAliases[id]:id;
 if(id==='local')mark=/darwin|macos/i.test(target?.os)?'apple':/windows/i.test(target?.os)?'windows11':/linux/i.test(target?.os)?'linux':'';
 if(id==='server'&&/ubuntu|debian/i.test(target?.os))mark=/ubuntu/i.test(target.os)?'ubuntu':'debian';
 return roadmapMarks.has(mark)?'/tool-marks/'+mark+'.svg':'';
}
function roadmapTool(id,state,task){
 const key=id.toLowerCase();
 const known=Object.hasOwn(roadmapTools,key)?roadmapTools[key]:null;
 const label=known?.[0]||id;
 const purpose=known?.[1]||(task?'Handles “'+task.Action+'” for this project.':'Provides '+label+' for this step.');
 return {id,key,label,purpose,mark:roadmapMark(key,state?.Target)};
}
function roadmapSelection(step,state,task){
 const config=state?.Config||{};
 if(task)return [task.Tool];
 switch(step.ID){
  case 'infra':return state?.Target?[state.Target.target]:[];
  case 'github':return state?.Snapshot?[config.Warehouse?'sample':state.Repo?'github':'zip']:[];
  case 'host':return [config.CI==='jenkins'?'jenkins':config.Driver?'docker':'ansible',config.Docker&&'docker',...(config.Tools||[]),'ansible'];
  case 'build':return [step.Tool,config.CI,config.Build];
  case 'logs':return ['loki'];
  case 'rehearsal':case 'release':
   if(config.Build==='static'&&!step.Tool)return ['preview'];
   break;
 }
 if(config.Warehouse){
  if(step.ID==='lab-setup')return ['ansible','terraform','docker'];
  if(step.ID==='verify')return ['prometheus','grafana','postgres'];
  if(step.ID==='rehearsal')return ['terraform','kubernetes','postgres'];
 }
 return [step.Tool];
}
function workflowRoadmap(state){
 const config=state?.Config||{};
 const steps=state?.Steps?.length?state.Steps:['infra','github','build','rehearsal','release'].map(ID=>({ID,State:'planned'}));
 const finished=s=>['verified','skipped'].includes(s.State);
 const focus=state?.Active||state?.Review?.Kind||steps.find(s=>!finished(s))?.ID;
 const paused=['paused','stopped'].includes(state?.Status);
 let previous=null;
 return steps.map((step,index)=>{
  const task=step.ID.startsWith('tool-')?config.Tasks?.[Number(step.ID.slice(5))-1]:null;
  const kind=task?({setup:'host',build:'build',rehearse:'rehearsal',deploy:'release',verify:'verify'})[task.Stage]:step.ID;
  const guide=Object.hasOwn(roadmapStages,kind)?roadmapStages[kind]:[step.Title,'Complete the selected action.','Check the result before continuing.'];
  const title=kind==='release'&&config.Build==='static'&&!step.Tool?'Private preview':guide[0];
  const tools=[...new Set(roadmapSelection(step,state,task).filter(x=>x&&x!=='registered'))].map(id=>roadmapTool(id,state,task));
  const done=finished(step);
  const current=step.ID===focus&&!done;
  const locked=!done&&!current&&step.State==='planned'&&(!!previous||!!state?.Lab?.Closed);
  const status=locked?'locked':current&&paused&&step.State==='planned'?'paused':current&&step.State==='planned'?'ready':step.State;
  const blocker=locked?(state?.Lab?.Closed?'This lab is closed.':'Finish '+previous.title+' first.'):'';
  const linked=task&&state?.Capabilities?.some(a=>a.Stage===task.Stage&&a.Tool===task.Tool&&a.Action===task.Action);
  const host=({local:'this computer',aws:'the AWS server',azure:'the Azure server',server:'the Linux server','aws-account':'your AWS account'})[state?.Target?.target];
  const cloud=config.Driver==='cloudformation';
  let where=task?'In the connected “'+task.Action+'” job.':'In the '+title.toLowerCase()+' step.';
  if(task&&state?.ExecutionPins?.[step.ID])where='Ansible runs “'+task.Action+'” on '+(host||'the selected target')+'.';
  if(kind==='infra')where=cloud?'In account '+state.Target.account+' · '+state.Target.region+'.':state?.Target?'On '+host+' · '+[state.Target.os,state.Target.architecture].filter(Boolean).join(' '):'Choose the computer that will run the app.';
  else if(kind==='github')where=state?.Snapshot?(state.Repo||'Local project folder')+' · '+(state.Files?.length||0)+' files.':'Use a GitHub link or upload a ZIP.';
  else if(!task&&['lab-setup','host','images','cluster','destroy'].includes(kind)&&host)where='On '+host+'.';
  else if(!task&&config.Warehouse)where='Inside the private warehouse lab.';
  else if(!task&&kind==='build')where=config.Build==='static'&&!step.Tool?'On this computer.':cloud?'On this computer, then in your private bucket.':config.Driver&&host?'Inside Docker on '+host+'.':'In the project’s build job.';
  else if(!task&&kind==='rehearsal')where=config.Driver&&host?'In a temporary copy on '+host+'.':'In the isolated test environment.';
  else if(!task&&['release','monitor','logs'].includes(kind))where='In the '+(config.Environment||'selected')+' environment.';
  const access=task&&!linked?'Connect this action for the selected server.':task&&task.Tool==='jenkins'&&kind==='build'?state?.JenkinsBuild?.Job?'Job · '+state.JenkinsBuild.Job:'Choose a Jenkins job and test rules.':'';
  const node={step,index,kind,title,tools,status,done,current,locked,blocker,where,access,task,what:guide[1],why:guide[2]};
  if(!done)previous=node;
  return node;
 });
}

const roadmapStateText={verified:'Verified',locked:'Locked',ready:'Up next',planned:'Planned',running:'Running',review:'Review',failed:'Failed',blocked:'Blocked',unknown:'Check result',restored:'Restored',paused:'Paused',skipped:'Skipped'};
function roadmapSymbol(box,key){
 const symbol=workflowIcon(box,'progress');
 const d={
  locked:'M6 10h12v11H6zM8 10V7a4 4 0 1 1 8 0v3m-4 4v3',
  verified:'M4 12l5 5L20 6',ready:'M6 12h12m-5-5 5 5-5 5',
  running:'M12 4a8 8 0 1 0 8 8',review:'M12 5v8m0 5v.1',paused:'M8 5v14m8-14v14',
  infra:'M3 4h18v13H3zM8 21h8m-4-4v4',github:'M6 7v10m0-10a2 2 0 1 0 0-4 2 2 0 1 0 0 4Zm0 14a2 2 0 1 0 0-4 2 2 0 1 0 0 4Zm1-4c0-6 11-1 11-9m0 0a2 2 0 1 0 0-4 2 2 0 1 0 0 4Z',
  build:'M4 12l7-7 3 3-7 7zM13 7l4-4 4 4-4 4zm-3 6 8 8 3-3-8-8M3 21l6-6',
  rehearsal:'M9 3h6m-5 0v7L4 20h16l-6-10V3M8 14h8',
  release:'M4 15v5h16v-5M12 15V3M7 8l5-5 5 5',
  zip:'M5 3h10l4 4v14H5zM11 3v2m0 3v2m0 3v3',
  tool:'M4 7l8-4 8 4v10l-8 4-8-4zM4 7l8 4 8-4m-8 4v10'
 }[key];
 if(d)symbol.firstChild.setAttribute('d',d);
}
function roadmapLogo(box,tool,kind){
 if(tool?.mark){
  const img=add('img','',box);img.src=tool.mark;img.alt='';img.draggable=false;
 }else roadmapSymbol(box,tool?.key==='zip'?'zip':kind||'tool');
}

// Selected nodes are for inspection only. Execution remains in the workflow's
// existing controls, including the revision-bound approval and recovery gates.
function drawWorkflowRoadmap(parent,state,{inline,selection,action,button,row,small}){
 const nodes=workflowRoadmap(state);
 const figure=add('figure','',parent,'fw-map'+(inline?' fw-map-wide':''));
 figure.setAttribute('aria-label','Deployment roadmap');
 const list=add('ol','',figure,'fw-timeline');
 const detail=inline?add('div','',figure,'fw-map-note'):null;
 const items=[];
 function center(index){
  const item=items[index].li;
  if(!inline||list.scrollWidth<=list.clientWidth)return;
  const width=item.getBoundingClientRect().width;
  if(!width)return;
  const visible=Math.max(1,Math.round(list.clientWidth/width));
  list.scrollLeft=Math.max(0,index-Math.floor(visible/2))*width;
 }
 const active=nodes.find(n=>n.current)||nodes.at(-1);
 if(selection.active!==active.step.ID){
  selection.id='';selection.active=active.step.ID;selection.tool='';selection.why=false;
 }
 const selected=nodes.find(n=>n.step.ID===selection.id)||active;
 function reveal(node,tool,why,explicit=false,initial=false){
  if(!initial)selection.id=node.step.ID;
  selection.tool=tool?.id||'';selection.why=why;
  for(const item of items){
   const show=item.node===node;
   item.li.classList.toggle('is-inspected',show);
   item.pick.setAttribute('aria-pressed',String(show&&!why));
   item.info.setAttribute('aria-expanded',String(show&&why));
   if(!inline){item.note.hidden=!show;item.note.replaceChildren();}
  }
  const panel=detail||items[node.index].note;
  panel.replaceChildren();
  const head=row(panel,'fw-map-note-head');
  const label=why?node.title:tool?.label||node.title;
  add('strong',label,head);
  const nav=row(head,'fw-map-nav');
  function arrow(offset){
   const target=nodes[node.index+offset];
   const b=add('button',offset<0?'‹':'›',nav);
   b.type='button';b.disabled=!target;
   const name=(offset<0?'Previous':'Next')+' step details';
   b.title=name;b.setAttribute('aria-label',name);
   if(target)b.addEventListener('click',()=>{
    reveal(target,target.tools[0],false,true);
    const next=panel.querySelector('[aria-label="'+name+'"]:enabled')||panel.querySelector('.fw-map-nav button:enabled');
    next?.focus({preventScroll:true});
   });
  }
  if(inline&&nodes.length>1)arrow(-1);
  small(nav,'Step '+(node.index+1)+' of '+nodes.length);
  if(inline&&nodes.length>1)arrow(1);
  if(node.tools.length>1||why&&node.tools.length){
   const picks=row(panel,'fw-map-tools');
   for(const other of node.tools){
    const b=button(picks,other.label,()=>reveal(node,other,false,true));
    b.setAttribute('aria-pressed',String(other===tool&&!why));
    const mark=add('span','',b,'fw-mini-mark');b.prepend(mark);roadmapLogo(mark,other);
   }
  }
  let bullets;
  if(why||!tool)bullets=[node.what,node.why];
  else bullets=[tool.purpose,node.where];
  if(node.blocker)bullets.push(node.blocker);
  else if(node.current&&node.status==='review')bullets.push('Review this change before it runs.');
  else if(node.current&&node.status==='paused')bullets.push('Resume the workflow when you’re ready.');
  if(node.access&&!node.locked)bullets.push(node.access);
  const copy=add('ul','',panel,'fw-map-bullets');
  for(const line of bullets)add('li',line,copy);
  if(node.step.Detail&&node.step.State!=='planned'){
   const evidence=add('details','',panel,'fw-group fw-map-evidence');
   add('summary',node.done?'What Drydock checked':'Latest update',evidence);
   add('p',node.step.Detail,evidence,'fw-copy');
   evidence.open=selection.evidence===node.step.ID;
   evidence.addEventListener('toggle',()=>{if(evidence.isConnected)selection.evidence=evidence.open?node.step.ID:'';});
  }
  if(!node.locked)action(row(panel,'fw-map-actions'),node,tool);
  if(explicit){
   center(node.index);
   panel.scrollIntoView({block:'nearest'});
  }
 }
 for(const node of nodes){
  const li=add('li','',list);
  li.dataset.state=node.step.State;li.dataset.status=node.status;li.dataset.step=node.step.ID;
  if(node.current)li.setAttribute('aria-current','step');
  const pick=add('button','',li,'fw-map-pick');pick.type='button';
  const tool=node.tools[0];
  const name=tool?.label||({infra:'Select a server',github:'GitHub or ZIP',build:'Build job'})[node.kind]||'Automatic';
  const status=roadmapStateText[node.status]||node.status;
  pick.setAttribute('aria-label',node.title+' · '+name+' · '+status+'. Show details');
  pick.title='About '+(tool?.label||node.title);
  const mark=add('span','',pick,'fw-map-mark');roadmapLogo(mark,tool,node.kind);
  const badge=add('span','',mark,'fw-map-badge');
  roadmapSymbol(badge,['locked','verified','running','ready','paused'].includes(node.status)?node.status:'review');
  const copy=add('span','',pick,'fw-map-label');
  add('strong',node.title,copy);
  add('span',name+(node.tools.length>1?' +'+(node.tools.length-1):''),copy,'fw-map-name');
  add('span',status,copy,'fw-map-status');
  const info=add('button','i',li,'fw-map-info');info.type='button';
  info.title='About this step';info.setAttribute('aria-label','About step '+(node.index+1)+' · '+node.title);
  const note=inline?null:add('div','',li,'fw-map-note');
  items.push({li,pick,info,note,node});
  pick.addEventListener('click',()=>reveal(node,tool,false,true));
  info.addEventListener('click',()=>reveal(node,tool,info.getAttribute('aria-expanded')!=='true',true));
 }
 reveal(selected,selected.tools.find(t=>t.id===selection.tool)||selected.tools[0],!!selection.why,false,true);
 if(inline)requestAnimationFrame(()=>{
  if(!list.isConnected)return;
  center(selected.index);
 });
 return nodes;
}
if(typeof module!=='undefined')module.exports={workflowRoadmap,roadmapMark};
