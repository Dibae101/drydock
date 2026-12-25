'use strict';
// Commands for showing workspace information stay local. These routes never
// approve a deployment, register an endpoint or evaluate a shell string.
function workflowIntent(message){
 const raw=message.trim().toLowerCase().replace(/[.?!]+$/,'').replace(/\s+/g,' ');
 if(!raw||raw.includes('://')||/[\r\n]/.test(message))return null;
 let s=raw.replace(/^(?:hey )?drydock[, ]+/,'').replace(/^(?:can|could|would) you /,'').replace(/^please /,'').replace(/ please$/,'').replace(/^\//,'');
 if(/^(?:is (?:my |the )?(?:ssh |linux )?(?:server|target) (?:still )?(?:online|up|connected|reachable|running|down)|(?:check|verify|recheck|test) (?:my |the )?(?:server|ssh|target) (?:connection|status)|server status)$/.test(s))return {view:'connections'};
 const checks={
  'disk space':'disk','disk usage':'disk','disk':'disk','df -h .':'disk','df -h':'disk',
  'system info':'system','operating system':'system','uname -srm':'system','uptime':'uptime',
  'installed tools':'runtimes','runtimes':'runtimes','docker version':'docker-version','docker status':'docker-service','jenkins status':'jenkins-service'
 };
 const command=s.replace(/^(?:run|check|show|show me|what is|what's) (?:the |my )?/,'');
 if(Object.hasOwn(checks,command))return {view:'terminal',check:checks[command]};
 if(/^(?:what(?:'s| is) connected|what (?:clouds|accounts|tools|servers) (?:are|do i have) connected|which (?:clouds|accounts|servers) are connected|am i connected|what am i connected to)$/.test(s))return {view:'connections'};
 if(/^(?:(?:can|could) i see|show me|draw|open|view|display|bring up|let me see) (?:a |the |my |our )?(?:(?:visual|project|deployment|workflow|tool|milestone) )*(?:road ?map|diagram|flowchart|flow chart)(?: in (?:the )?chat)?$/.test(s))return {view:'progress'};
 if(/^(?:where are we|what(?:'s| is) (?:the |my )?(?:current )?(?:status|progress|stage)|how far (?:along )?are we|how(?:'s| is) (?:it|the deployment) going)$/.test(s))return {view:'progress'};
 if(/^(?:what went wrong|what failed|troubleshoot|troubleshoot (?:this|the error)|why did (?:it|this|the build|the deployment) fail)$/.test(s))return {view:'errors'};
 if(/^(?:what can you do|help|commands|how (?:can|do) i use drydock)$/.test(s))return {view:'help'};
 if(/^(?:use|select|connect to) (?:this computer|localhost|my computer|local machine)$/.test(s))return {view:'local'};
 const mode=s.match(/^(?:(?:switch|change|set|use)(?: the)?(?: theme)?(?: to)? )?(dark|light)(?: mode| theme)?$/);
 if(mode)return {view:mode[1]};
 s=s.replace(/^(?:(?:show|open|view|display|list|see|get|bring up|pull up|go to|take me to|connect to|connect|check|inspect)(?: me)?|i want to (?:see|open)) (?:the |my |our )?/,'').replace(/ (?:for me|here|in (?:the )?chat)$/,'');
 s=s.replace(/^(?:current |latest |recent |project |deployment |workflow )(?=logs?|runs?|progress|milestones?|settings|status|activity|timeline|errors?|history|files|output)/,'');
 for(const [view,terms] of Object.entries({
  progress:['roadmap','road map','workflow roadmap','deployment roadmap','visual roadmap','visual workflow','workflow diagram','milestone map','deployment map','workflow map','tool roadmap','plan','progress','milestone','milestones','workflow','steps','timeline','status','workflow progress','run status','deployment','current stage'],
  logs:['log','logs','activity','runs','run','output','history','command history','run history','build logs','jenkins logs','background processes','terminal output','running commands'],
  terminal:['shell','terminal','terminals','console','terminal logs','local terminal','command line'],
  cloud:['cloud','clouds','cloud accounts','cloud providers','cloud settings','cloud platforms'],
  connections:['what is connected','connections','connected accounts','connected clouds','connected tools','connected servers','connection status','integrations status'],
  aws:['aws','aws account','aws sso','aws profiles','aws connection'],
  azure:['azure','azure account','azure subscriptions','azure connection'],
  ssh:['ssh','linux','server','servers','linux server','ssh server','server connection','ssh connection','target','server status'],
  settings:['preferences','settings','configuration','app settings','workflow settings','theme','appearance'],
  tools:['tools','integrations','skills','tool library','skill library','all skills'],
  files:['files','source','deployment files','references','code'],
  models:['model','model settings','models','llm','llm settings','model connection'],
  projects:['projects','project','workspace'],connectors:['connectors','mcp','mcp servers'],errors:['errors','error','diagnostics','troubleshooting'],review:['review','approval','pending approval']
 })){
  if(terms.includes(s))return {view};
 }
 const probe=raw.match(/^(?:(?:can|could) you )?(?:please )?(?:(?:check (?:if )?|is )([a-z0-9.+#-]{1,48})(?: (?:installed|available|on (?:my |the )?(?:server|target)))?|(?:run |do )?([a-z0-9.+#-]{1,48}) preflight)$/);
 if(probe&&(!raw.includes('is ')||/ (installed|available)$/.test(raw)))return {view:'tools',tool:probe[1]||probe[2],probe:probe[2]?'project':'target'};
 const tool=s.match(/^([a-z0-9.+#-]{1,48}) skills?$/)||s.match(/^(?:skills? for|how to use) ([a-z0-9.+#-]{1,48})$/);
 if(tool)return {view:'tools',tool:tool[1]};
 return null;
}

// Leave the detail of an approval in its review. Help is a short explanation
// of the decision and the options the user has at this step.
const workflowGuides={
 host:['Prepare the server','This can install software or start services.','Check the machine and the list of changes.'],
 build:['Build and test','A job will run the chosen code.','Check the version and the tests it must pass.'],
 rehearse:['Test before release','Run the new version in a separate test area.','Check what it creates and how it will be removed.'],
 release:['Release','The new version can replace the current one.','Check the server and how to restore the old version.','Database changes may need a separate recovery plan.'],
 destroy:['Cleanup','Remove the temporary lab resources.','Save any data you need first.'],
 lab:['Private lab','Try a release and a rollback on a test server.','Choose an Ubuntu machine you can erase.','Check which actions need administrator access.'],
 plan:['Review infrastructure','List what will change on the server.','Check anything marked for removal before you approve.'],
 connections:['Connections','See which model and server this project uses.','Check an account again if its sign-in has expired.'],
 projects:['Projects','Each project keeps its own code, files and chat.','Switching keeps saved runs and clears temporary checks.'],
 help:['Chat controls','Ask to see a view or describe your goal.','You can ask questions while a task runs.'],
 source:['Project code','Drydock reads the code to find the build settings.','Use a public GitHub link or a project ZIP.','Remove private keys and passwords first.'],
 target:['Choose a machine','This is where the app will run.','Use this computer or a Linux server.','The first check only reads system details.'],
 cloud:['Cloud access','Confirm which account you can access.','Sign in privately and choose the account to check.','Choose a server separately.'],
 tools:['Choose a tool','A skill explains how the tool fits your project.','Check whether it is available before planning a change.'],
 settings:['Project settings','Choose where the workflow should stop.','Keep the suggested settings unless they need changing.','Saving cancels any earlier approval.'],
 terminal:['Terminal','Run a read-only check on the selected machine.','Only you can type in a private shell.','End the shell when you finish.'],
 logs:['Run history','Review the commands and results from this run.','Private shell contents stay out of chat.'],
 progress:['Read the roadmap','Select a logo to learn what the tool does.','Open the small info icon for step details.','A lock shows which earlier step must finish first.'],
 review:['Approval','This change is waiting for you.','Check the destination and what will change.','Close this card to leave it on hold.'],
 files:['Project files','Browse the code and deployment files.','Attach a document for context or a ZIP for source code.'],
 errors:['Troubleshooting','Check the last result before you retry.','If the outcome is unclear, check the server first.'],
 models:['Language model','The model reads shared files and suggests changes.','Use the private provider form to enter its key.'],
 bindings:['App settings','Your code asks for these values.','Enter the saved names of secrets, never their values.','Leave optional fields blank.']
};
function workflowSuggestionHelp(question){
 const message=question.toLowerCase();
 if(/next|where.*start/.test(message))return 'Find the next step and what it needs.';
 if(/fail|error|wrong|block|fix/.test(message))return 'Ask what went wrong and how to check it.';
 if(/rollback|roll back|recover/.test(message))return 'Review how to restore the previous version.';
 if(/rehears|test|health/.test(message))return 'See how to check that the app works.';
 if(/jenkins|build|pipeline/.test(message))return 'Review how the code will be built and tested.';
 if(/deploy|release/.test(message))return 'Review what would change on the server.';
 if(/plan|workflow|steps/.test(message))return 'See how the steps fit together.';
 if(/server|cloud|connect/.test(message))return 'Check what access the project needs.';
 if(/file|source|repository/.test(message))return 'Look at the project files behind this answer.';
 return 'Edit this question before sending it.';
}
function workflowIssue(detail){
 const s=(detail||'').toLowerCase();
 if(/fingerprint|host key|trust/.test(s))return ['Verify the host identity','Compare the fingerprint with the server administrator or console. Stop if it differs.','ssh'];
 if(/credential|password|token|secret/.test(s))return ['Keep credentials private','Use a local credential alias for project inputs or sign in with the provider privately.','settings'];
 if(/subscription|tenant|azure/.test(s))return ['Check Azure access','Sign in to the correct tenant and verify subscription read access.','azure'];
 if(/aws|sso|vpc/.test(s))return ['Check AWS access','Refresh your SSO session, profile and region before trying again.','aws'];
 if(/ssh|profile|permission denied|unreachable|sudo/.test(s))return ['Check the connection','Confirm the host, username and SSH agent. Check network access and the permissions required by this step.','ssh'];
 if(/mcp|bridge|connector|registration|adapter|registered/.test(s))return ['Check the connector','Compare this task with the operations registered for this project and target. Check the preview and apply methods.','connectors'];
 if(/checkout|artifact|mismatch|restored|interrupted|unknown|receipt/.test(s))return ['Inspect the original run','Compare the source revision, artifact and last recorded result. Check the target before attempting another release.','logs'];
 if(/model|provider|llm/.test(s))return ['Check the model','Confirm the active provider and test its connection. Your workflow and files are saved independently.','models'];
 if(/source|archive|zip|github|file/.test(s))return ['Check project files','Confirm repository access and the source revision. Review changed files before trying again.','files'];
 return ['Inspect this step','Read the last command and result. Check the required tools and target before retrying.','logs'];
}

function workflowReviewGuide(state){
 const kind=state?.Review?.Kind;
 if(!kind)return 'progress';
 if(kind==='lab-setup')return 'lab';
 const task=kind.startsWith('tool-')?state.Config.Tasks?.[Number(kind.slice(5))-1]:null;
 const step=task?.Stage||kind;
 return ({deploy:'release',setup:'host',build:'build',release:'release',rehearsal:'rehearse',rehearse:'rehearse',host:'host',destroy:'destroy',plan:'plan'})[step]||'review';
}
function workflowInfo(parent,key,stage,guide){
 const content=guide||(Object.hasOwn(workflowGuides,key)?workflowGuides[key]:workflowGuides.progress);
 const node=add('details','',parent,'fw-info');
 if(parent.classList.contains('fw-body')){
  const top=parent.parentElement.querySelector(':scope > .fw-row');
  if(top)top.lastElementChild.before(node);
 }
 const toggle=add('summary','i',node);
 toggle.setAttribute('aria-label','About '+content[0]);
 toggle.title='Why is this needed?';
 const body=add('div','',node);
 add('strong',content[0],body);
 if(stage&&stage!==content[0])add('small','Current step · '+stage,body,'fw-info-topic');
 const list=add('ul','',body,'fw-map-bullets');
 for(const point of content.slice(1))add('li',point,list);
 node.addEventListener('toggle',()=>{if(node.open&&node.contains(document.activeElement))body.scrollIntoView({block:'nearest'});});
 return node;
}
if(typeof module!=='undefined')module.exports={workflowIntent,workflowIssue,workflowGuides,workflowSuggestionHelp};
