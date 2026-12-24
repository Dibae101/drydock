'use strict';

// Only recognize deployment-target decisions and requests for connection help.
// Questions about providers stay in chat. This parser never accepts shell arguments.
function deploymentTargetIntent(text, pending=''){
 const msg=text.toLowerCase().replace(/[‘’]/g,"'").trim().replace(/[.!?,]+$/,'').trim();
 const providers={
  aws:/\b(?:aws|ec2|amazon web services)\b/,
  azure:/\b(?:azure|microsoft cloud)\b/,
  local:/\b(?:locally|localhost|local|this computer|(?:my|this) (?:mac|computer|machine|laptop))\b/
 };
 if(/^(?:(?:i want to|let's|please) )?(?:choose|pick|use|switch to|try) (?:a |an )?(?:different|another|other) (?:target|server|platform|computer)$/.test(msg))
  return {action:'choose'};
 if(/^(?:(?:please|can you|could you|let's|i (?:want|need) to|i (?:already )?have) )?(?:connect(?: to)?|set up|sign in to|check|use|link)? ?(?:my |an? |the )?(?:(aws|azure|gcp|google cloud) )?(?:cloud account|aws account|azure account|google cloud account|managed service|managed cloud|aks|gke|eks)$/.test(msg)){
  const provider=/\b(?:azure|aks)\b/.test(msg)?'azure':/\b(?:gcp|google cloud|gke)\b/.test(msg)?'gcp':/\b(?:aws|eks)\b/.test(msg)?'aws':'';
  return {action:'cloud',target:provider};
 }
 if(/^(?:i|we) (?:already )?have (?:an? )?(?:existing )?(?:linux )?server (?:to |for )?(?:deploy|deployment|hosting|run)(?:\b.*)?$/.test(msg)||
  /^(?:(?:please|i want to|i need to|let's) )?(?:deploy|host|run)(?: (?:the |my |this |an? )?(?:app|application|project))? (?:to|on) (?:an? |my |the )?(?:existing )?(?:linux )?server$/.test(msg))
  return pending?{action:'offer',target:pending}:{action:'server'};
 if(/^(?:(?:please|let's|i want to|i need to) )?connect(?: to)? (?:my |an? |the )?(?:existing )?(?:linux )?(?:server|vm)$/.test(msg)&&!pending)
  return {action:'server'};
 if(/^(?:i|we) (?:already )?have (?:an? )?(?:existing )?(?:linux )?(?:server|vm)(?: to connect to)?$/.test(msg))
  return pending?{action:'offer',target:pending}:{action:'server'};
 // A CI/validation instruction can mention a machine without selecting it
 // as the deployment destination. Keep build, test and checkout in planning.
 if(/^(?:(?:please|let's|i want to) )?(?:run|do|move|keep|put|use|host)\b/.test(msg)&&
    /\b(?:checks?|tests?|builds?|ci|checkout|jenkins|github actions|pull requests?)\b/.test(msg)&&
    !/^(?:(?:please|let's|i want to) )?(?:run|host|use) (?:the |my |this )?(?:app|application|service|deployment|project) (?:on|in)\b/.test(msg))return null;
 const ids=Object.entries(providers).filter(([,pattern])=>pattern.test(msg)).map(([id])=>id);
 if(ids.length>1||/\b(?:versus|vs\.?|difference|compare|instead of|do not|don't|not ready|not using|not have|can't|cannot)\b/.test(msg))return null;
 // Accept a direct destination answer even when the user adds a bounded rehearsal qualifier.
 if(!text.includes('?')&&/^(?:(?:use|choose) )?(?:this computer|this machine|my mac|my laptop|locally)(?:[,.; ]+)(?:just |only )?(?:for (?:a |the |my )?)?(?:local |private )?(?:rehearsal|dry run|test run|testing)(?:[,. ;]+(?:no public access|keep it private|nothing public|do not expose it))*$/.test(msg))
  return {action:'offer',target:'local'};
 const exact=/^(?:(check|use) )?(aws|ec2|azure|local|locally|localhost|this computer)$/.exec(msg);
 if(exact)return {action:exact[1]==='check'?'check':'offer',target:ids[0]};
 const serverCheck=/^(?:(?:please|can you|could you|let's) )?(?:check|test|verify)\b(?=[^!?]*\b(?:connection|server|host|ssh|ec2|vm)\b)/.test(msg);
 if(serverCheck&&ids.length)return {action:'check',target:ids[0]};
 if(serverCheck&&pending&&!ids.length&&/\b(?:saved|connection|ssh)\b/.test(msg))return {action:'check',target:pending};
 const setup=/^(?:(?:please|can you|could you|let's|how (?:do|can) i|i (?:want|need) to) )?(?:set up|configure|add|connect(?: to)?)\b/.test(msg);
 const help=/^how (?:do|can) i (?:ssh\b|connect\b|set up\b)/.test(msg);
 const affirmative=/^(?:(?:yes|yep|yeah|okay|ok)[, ]+)?(?:i (?:already )?have|i've got|we (?:already )?have|my server (?:is|runs)|the server (?:is|runs))\b/.test(msg);
 const targetDecision=/^(?:(?:please|let's|i (?:want|need) to|i(?:'d| would) like to) )?(?:use|deploy|run|host|switch to)\b/.test(msg);
 if(ids.length&&(setup||help||affirmative||targetDecision))return {action:'offer',target:ids[0]};
 if(pending&&(help||/^(?:(?:please|let's) )?(?:set up|configure|add|connect(?: to)?) (?:ssh|(?:(?:this|my|the) )?(?:server|connection))$/.test(msg)))
  return {action:'offer',target:pending};
 return null;
}

// A chat message can populate a draft, never start a network check or replace a
// profile. Accept only unambiguous, independently validated address fields.
function sshChatDetails(text,inSetup=false,expectLogin=false){
 const msg=text.trim();
 if(msg.length>420||/\?\s*$/.test(msg)||/[;`<>|&$\\]/.test(msg)||/\b(?:not|don't|instead of|or|example|e\.g\.)\b/i.test(msg))return null;
 const namedLogin=msg.match(/^(?:my\s+|the\s+)?(?:ssh\s+)?(?:username|user|login)\s+([a-z_][\w.-]{0,63})[.]?$/i);
 const bareLogin=expectLogin?msg.match(/^(ubuntu|ec2-user|admin|debian|centos|fedora|rocky|almalinux|opc|azureuser)[.]?$/i):null;
 const endpoint=msg.match(/^(?:ssh\s+)?([a-z_][\w.-]{0,63})@([a-z\d.:\[\]-]+)$/i);
 const hosts=[...msg.matchAll(/\b(?:server\s+(?:address|ip|host(?:name)?)|ip(?:\s+address)?|hostname|host)\s*(?::|=|\bis\b)\s*([a-z\d.:\[\]-]+)/gi)];
 const users=[...msg.matchAll(/\b(?:ssh\s+)?(?:username|user|login)\s*(?::|=|\bis\b)\s*([a-z_][\w.-]{0,63})/gi)];
 const ports=[...msg.matchAll(/\bport\s*(?::|=|\bis\b)\s*(\d{1,5})\b/gi)];
 if([hosts,users,ports].some(values=>values.length>1))return null;
 const ips=[...new Set([...msg.matchAll(/(?<![\w.])(?:\d{1,3}\.){3}\d{1,3}(?![\w]|\.\d)/g)].map(x=>x[0]))];
 if(ips.length>1||ips.some(ip=>ip.split('.').some(part=>Number(part)>255)))return null;
 const ip=ips.length===1&&(users.length||/^(?:\d{1,3}\.){3}\d{1,3}\.?$/.test(msg)||/\bip(?: address)?\b/i.test(msg))?ips[0]:'';
 const host=(endpoint?.[2]||hosts[0]?.[1]||ip).replace(/^\[|\]$|\.$/g,'');
 const shorthand=inSetup&&host?msg.match(/^([a-z_][\w.-]{0,63})\s+(?:and|,\s*)\s*(?:the\s+)?(?:ip(?: address)?|host(?:name)?|server address)\s*(?::|=|\bis\b)/i):null;
 const user=(endpoint?.[1]||users[0]?.[1]||shorthand?.[1]||namedLogin?.[1]||bareLogin?.[1]||'').replace(/\.$/,'');
 const port=ports.length?Number(ports[0][1]):0;
 if((host&&!sshDraftHost(host))||(user&&!/^[a-z_][\w.-]{0,63}$/i.test(user))||(ports.length&&(port<1||port>65535)))return null;
 return host||user||port?{...(host?{host}:{}),...(user?{user}:{}),...(port?{port}:{})}:null;
}
function sshDraftHost(host){
 return host.length<=253&&(host.includes(':')?/^[a-f\d:.]+$/i.test(host):host.split('.').every(x=>/^[a-z\d](?:[a-z\d-]{0,61}[a-z\d])?$/i.test(x)));
}
function chatWorkspaceIntent(text){
 const match=text.trim().match(/^(?:(?:please|can you|could you)\s+)?(?:open|show(?: me)?|view)\s+(?:the\s+|my\s+|all\s+my\s+|all\s+|saved\s+)?(projects?|tools?|integrations?|cloud(?: platforms?)?|(?:server )?status|terminal|(?:project |deployment )?files|task map|deployment map|settings)\s*[.!?]?$/i);
 if(!match)return '';
 const key=match[1].toLowerCase();
 return ({project:'project',projects:'project',tool:'tools',tools:'tools',integration:'tools',integrations:'tools',cloud:'cloud','cloud platform':'cloud','cloud platforms':'cloud',status:'status','server status':'status',terminal:'terminal',files:'project-files','project files':'project-files','deployment files':'deployment-files','task map':'map','deployment map':'map',settings:'settings'})[key];
}

function sshChatProvider(text){
 const msg=text.trim().toLowerCase().replace(/[.!]+$/,'');
 const prefix=/^(?:(?:yes|yep|yeah|sure|correct)[, ]+)?(?:(?:it is|it's|this is) )?(?:an? )?/;
 const value=msg.replace(prefix,'');
 return /^(?:aws(?: ec2)?|ec2)(?: (?:instance|server|vm))?$/.test(value)?'aws':
  /^azure(?: (?:vm|server|virtual machine))?$/.test(value)?'azure':'';
}
// Model suggestions are hints. Accept only explicit values grounded in the latest
// user message and leave all verification to the existing local SSH workflow.
function groundedSSHHint(hint,text){
 if(!hint||typeof hint!=='object'||text.length>420||/[;`<>|&$\\]/.test(text)||
   /\b(?:not|don't|instead of|or|example|compare|versus|vs)\b/i.test(text)||/\?\s*$/.test(text))return null;
 const tokens=text.match(/[\w.:[\]-]+/g)||[];
 const contains=v=>tokens.some(token=>token.replace(/\.$/,'').replace(/^\[|\]$/g,'')===v);
 const result={};
 if(typeof hint.host==='string'&&sshDraftHost(hint.host)&&contains(hint.host))result.host=hint.host;
 if(typeof hint.user==='string'&&/^[a-z_][\w.-]{0,63}$/i.test(hint.user)&&contains(hint.user))result.user=hint.user;
 if(Number.isInteger(hint.port)&&hint.port>=1&&hint.port<=65535&&[...text.matchAll(/\bport\s*(?::|=|is)?\s*(\d{1,5})\b/gi)].some(m=>Number(m[1])===hint.port))result.port=hint.port;
 const target=hint.target==='aws'&&/\b(?:aws|ec2|amazon)\b/i.test(text)?'aws':
  hint.target==='azure'&&/\bazure\b/i.test(text)?'azure':'';
 return Object.keys(result).length||target?{details:result,target}:null;
}

// An explicit connection request opens a form; it never runs a probe.
function sshCardRequest(text, hasDraft=false){
 const message=text.trim().replace(/[.!?]+$/,'');
 if(hasDraft&&/^(?:i (?:don['’]?t|can['’]?t) see (?:it|anything below)|(?:how (?:do i|to) add (?:it|that)[, ]*)?(?:(?:show|send|give) me (?:the |a )?card))$/i.test(message))return true;
 if(/\b(?:not|don['’]t|without|instead of|compare|versus)\b/i.test(message))return false;
 if(/^(?:check|test|verify) (?:the )?connection (?:over )?ssh(?: to (?:the )?(?:server|ec2))?$/i.test(message))return true;
 return /^(?:(?:please|can you|could you|help me|how (?:do i|to)) )?(?:(?:show|send|give)(?: me)? (?:the |an? )?(?:ssh|ec2) (?:setup |connection )?(?:card|guide)|(?:set up|configure|add|verify|check|test|recheck|connect(?: to)?|log in to)(?: the| my| an?)? (?:ssh(?: (?:to (?:the |my )?)?(?:server|ec2)| connection(?: (?:to|for) (?:the |my )?(?:server|ec2))?)?|(?:existing )?(?:linux server|ec2 (?:instance|server))))$/i.test(message);
}

function awsLoginRequest(text){
 return /^(?:(?:please|can you|could you|help me|how (?:do i|to)) )?(?:aws (?:sso )?(?:login|sign[ -]in)|(?:log in|sign in|connect)(?: to)? (?:my |an |the )?aws(?: account| sso)?|(?:check|verify|test) (?:my |the )?aws (?:account|sso|profile|login))[.!?]*$/i.test(text.trim());
}

function sshDirectEndpoint(text){
 const suffix=text.trim().match(/^(?:(?:yes|yep|yeah|sure)[, ]+)?(?:(?:i|we) (?:already )?have |my (?:server|ec2 instance) is |the server is )?(?:ssh )?([a-z_][\w.-]{0,63}@[a-z\d.:[\]-]+)$/i);
 if(!suffix)return null;
 // A normal email address is not an SSH request unless the user says so.
 if(!/\b(?:ssh|ec2|server)\b/i.test(text)&&!/@(?:\d{1,3}\.){3}\d{1,3}$/.test(suffix[1])&&!/@\[?[0-9a-f]*:/i.test(suffix[1]))return null;
 return sshChatDetails(suffix[1]);
}

function canVerifyFromSSHGuide(clientOS,workspaceOS){
 const unix=os=>os==='darwin'||os==='linux';
 return unix(clientOS)&&(!workspaceOS||unix(workspaceOS));
}

function savedSSHMatchesDraft(saved,draft){
 return !!(saved?.Saved&&typeof saved.Host==='string'&&typeof draft?.host==='string'&&
  saved.Host.toLowerCase()===draft.host.toLowerCase()&&saved.User===draft.user&&saved.Port===(draft.port||22));
}

function mergeSSHDraft(previous,fields,scope,target){
 const same=previous?.scope===scope&&(!previous.target||!target||previous.target===target);
 const replacing=fields?.host&&previous?.host&&fields.host!==previous.host;
 return {...(same&&!replacing?previous:{}),...fields,scope,target};
}
// App-owned fallback uses only validated fields and never attempts a connection.
function sshDraftNextStep(draft){
 if(draft.host&&draft.user)return ['SSH details captured. Use the guide below to verify the host fingerprint and connection.',''];
 if(draft.host)return ['I have the server address. It has not been checked.','What is the SSH username?'];
 if(draft.user)return ['I have the SSH username.','What is the server hostname or IP address?'];
 return ['No connection check has run.','What is the server hostname or IP address and SSH username?'];
}
function sshDraftReplyFits(reply,draft){
 if(sshReplyNamesAnotherIP(reply,draft.host))return false;
 const questions=reply.match(/[^!?.]+[?]/g)||[];
 const asksHost=questions.some(q=>/\b(?:ip(?: address)?|host(?:name| address| key)?|server address)\b/i.test(q)&&!/\b(?:fingerprint|host key)\b/i.test(q));
 const asksUser=questions.some(q=>/\b(?:user(?:name)?|login name|ssh login)\b/i.test(q));
 if(draft.host&&draft.user)return !asksHost&&!asksUser&&!sshReplyRepeatsSetup(reply);
 if(draft.host)return asksUser&&!asksHost;
 if(draft.user)return asksHost&&!asksUser;
 return asksHost&&asksUser;
}
function sshReplyNamesAnotherIP(reply,host){
 return [...reply.matchAll(/(?<![\w.])(?:\d{1,3}\.){3}\d{1,3}(?![\w]|\.\d)/g)].some(x=>x[0]!==host);
}

// Interpret explicit deployment decisions, not tool comparisons or questions.
function deploymentRecipeIntent(input){
 let msg=input.toLowerCase().trim().replace(/[.!]+$/,'');
 if(!msg||msg.length>850||msg.includes('?')||/\b(?:versus|vs|compare|difference|whether|not sure|maybe)\b/.test(msg)||
  /^(?:what|which|why|how|should|would|could|can (?:i|we))\b/.test(msg))return null;
 if(/^(?:please )?(?:reuse|use|keep) (?:it|this (?:machine|computer)|the existing (?:server|target|machine))(?: as[- ]is)(?: (?:for (?:a |the |my )?(?:local |private )?(?:rehearsal|dry run|test)|without installing anything))?(?:[,.; ]+(?:without installing anything|no installs?|no changes))*$/.test(msg))
  return {choices:{infrastructure:'existing'}};
 if(/^(?:please )?(?:show(?: me)?|create|draft|make|generate|build|plan) (?:the |a |my )?(?:deployment (?:plan|pipeline|workflow)|pipeline|workflow|plan (?:for deployment|for this project))$/.test(msg))
  return {choices:{},request:true};
 const edit=/^(?:please )?(?:switch|change|replace|swap)\b/.test(msg);
 const contrast=msg.match(/\s+instead of\s+/);
 if(contrast)msg=msg.slice(0,contrast.index);
 else if(edit&&/\s(?:to|with|for)\s/.test(msg))msg=msg.split(/\s(?:to|with|for)\s/).at(-1);
 const choices={};
 const labels={
  infrastructure:[['terraform',/\bterraform\b/],['opentofu',/\bopen\s?tofu\b/],['pulumi',/\bpulumi\b/],['ansible',/\bansible\b/],['existing',/\b(?:skip (?:terraform|iac|infrastructure)|no (?:terraform|iac)|existing (?:target|infrastructure)|(?:reuse|keep|use) (?:it|this (?:computer|machine)|the existing (?:target|server)) as[- ]is|without (?:terraform|iac))\b/]],
  build:[['jenkins',/\bjenkins\b/],['github-actions',/\bgithub actions\b/],['gitlab-runner',/\bgitlab(?: ci| runner)?\b/],['manual',/\b(?:manual build|manually verified artifact|prebuilt artifact|skip ci|no ci)\b/]],
  delivery:[['docker',/\b(?:docker(?: compose)?|compose)\b/],['kubernetes',/\b(?:kubernetes|k8s)\b/],['argocd',/\bargo\s?cd\b/],['flux',/\bflux\b/],['native',/\b(?:run natively|native (?:service|delivery)|without docker|no docker)\b/]],
  monitoring:[['prometheus',/\bprometheus\b/],['grafana',/\bgrafana\b/],['otel',/\b(?:opentelemetry|otel)\b/],['basic',/\bcontainer logs and health checks\b/],['existing',/\b(?:skip monitoring|no monitoring|existing monitoring)\b/]]
 };
 for(const [stage,options] of Object.entries(labels)){
  let found=options.filter(([,re])=>re.test(msg)).map(([id])=>id);
  if(stage==='infrastructure'&&found.includes('existing')&&/\b(?:skip|no|without) (?:terraform|iac|infrastructure)\b/.test(msg))found=['existing'];
  if(stage==='delivery'&&found.includes('native')&&/\b(?:without|no) docker\b/.test(msg))found=found.filter(id=>id!=='docker');
  if(stage==='delivery'&&found.includes('kubernetes')&&found.includes('docker')&&/\b(?:docker images?|build (?:with|using) docker)\b/.test(msg))found=found.filter(id=>id!=='docker');
  if(found.length>1)return {ambiguous:stage};
  if(found.length)choices[stage]=found[0];
 }
 if(!Object.keys(choices).length)return null;
 if(Object.keys(choices).length===1&&((choices.build==='manual'&&/^(?:a )?manually verified artifact$/.test(msg))||
    (choices.delivery==='docker'&&/^docker(?: [&+]| and)? compose$/.test(msg))||
    (choices.delivery==='native'&&/^native service$/.test(msg))||
    (choices.monitoring==='existing'&&/^existing monitoring$/.test(msg))||(choices.monitoring==='basic'&&/^container logs and health checks$/.test(msg))))return {choices,edit:false};
 if(/\b(?:do not|don't|never)\b/.test(msg))return null;
 if(Object.keys(choices).length===1&&!edit&&!contrast&&!/^(?:(?:please|i want to|i prefer to|we should) )?(?:reuse|keep|use|choose|deploy|skip|run|no\b)/.test(msg)&&
    !Object.values(labels).flat().some(([id])=>id===msg))return null;
 if(/\bor\b/.test(msg))return {ambiguous:'tools'};
 return {choices,edit:edit||!!contrast};
}
function deploymentRecipeTasks(choices,signals=[],guided=false){
 const django=signals.includes('Django entry point (manage.py)');
 const staticNative=choices.delivery==='native'&&signals.includes('HTML entry point (index.html)')&&
  signals.every(signal=>['HTML entry point (index.html)','GitHub configuration directory','Jenkins pipeline definition'].includes(signal));
 const tasks=[{
  id:'app',title:staticNative?'Confirm the static site files':django?'Confirm Django production settings':'Confirm how the app runs',
  detail:staticNative?'Confirm the publish directory, HTML entry point, and linked assets. Only add a build step if the source needs one.':django?'Confirm the Django settings module, database, static files, migrations and health endpoint. Keep secrets outside the repository.':'Confirm the application directory, build/test commands, service port and required environment settings.'
 }];
 const infra={terraform:'Terraform',opentofu:'OpenTofu',pulumi:'Pulumi',ansible:'Ansible'};
 if(infra[choices.infrastructure])tasks.push({id:'infra-'+choices.infrastructure,title:'Define the '+infra[choices.infrastructure]+' scope',detail:'Keep the verified server as the destination. Decide whether this tool should manage any existing resources or be guidance-only. No provisioning, import or apply without a separately reviewed plan.'});
 const delivery={docker:['Prepare Docker deployment files','Draft the Dockerfile and Compose settings as needed. Pin the runtime and rehearse build, startup and health checks.'],kubernetes:['Prepare Kubernetes manifests','Confirm the intended cluster and namespace. A verified SSH server is not proof of cluster access. Validate manifests before any apply.'],argocd:['Prepare the Argo CD delivery plan','Confirm the cluster, namespace and Git source before drafting a sync plan.'],flux:['Prepare the Flux delivery plan','Confirm the cluster, namespace and Git source before drafting reconciliation manifests.'],native:['Prepare the native service','Draft the service and runtime setup for the verified target.']};
 if(!staticNative&&delivery[choices.delivery])tasks.push({id:'delivery-'+choices.delivery,title:delivery[choices.delivery][0],detail:delivery[choices.delivery][1]});
 const build={jenkins:['Prepare the Jenkins pipeline','Confirm where Jenkins runs, its trusted checkout credentials, build agent and artifact destination. Draft a Jenkinsfile that tests before publishing or deploying.'],'github-actions':['Prepare GitHub Actions CI','Draft a workflow that tests the build and produces a versioned release artifact.'],'gitlab-runner':['Prepare GitLab CI','Confirm the runner, then draft build and test jobs for a versioned artifact.'],manual:['Review the build artifact','Identify the artifact, source revision and test evidence.']};
 if(build[choices.build])tasks.push({id:'build-'+choices.build,title:build[choices.build][0],detail:staticNative?(choices.build==='manual'?'Check the HTML entry point and local assets at the selected revision.':'Draft checks for the HTML entry point and its local assets. Do not add publishing or an artifact upload unless requested.'):build[choices.build][1]});
 if(guided){
  const buildAt=tasks.findIndex(task=>task.id.startsWith('build-'));
  const deliveryAt=tasks.findIndex(task=>task.id.startsWith('delivery-'));
  if(deliveryAt>=0&&buildAt>deliveryAt){const [buildTask]=tasks.splice(buildAt,1);tasks.splice(deliveryAt,0,buildTask);}
 }
 if(choices.monitoring&&(guided||choices.monitoring!=='existing'))tasks.push({id:'monitor-'+choices.monitoring,title:'Plan monitoring',detail:choices.monitoring==='basic'?'Define container log access and app/database health checks; metrics history, dashboards and alerts are not included.':'Define the service health checks, metrics and alert destination for the chosen monitoring tool.'});
 if(guided)tasks.push({id:'exposure',title:'Review application access',detail:'Confirm private access or review an explicit route later. Do not open a port or change DNS without separate approval.'});
 tasks.push({id:'review',title:staticNative?'Review the static site rehearsal':'Review release, health check and rollback',detail:staticNative?'Review the selected revision, file checks, and target. If publishing is requested later, review the publish destination, HTTP checks, and rollback separately. Nothing is published in this preview.':'Rehearse the exact files, source revision and verified destination. Agree on approval, health evidence and rollback before a release. This preview does not apply the plan.'});
 return tasks;
}

// A complete structured draft takes precedence over a model re-asking for it.
function sshReplyRepeatsSetup(reply){
 return /(?:what(?:'s|’s| is| are)|(?:please )?(?:provide|share|enter|send|give)|(?:i |we )?need).{0,100}\b(?:host(?:name)?|ip(?: address)?|server address|(?:ssh )?user(?:name)?|login username)\b/i.test(reply);
}

// Only explicit validation requests opt into a bounded catalog check.
function terminalChatIntent(input){
 const msg=input.toLowerCase().trim().replace(/[.!?]+$/,'').trim();
 if(!msg||/[;&|$`<>]/.test(msg)||/\b(?:do not|don't|never|instead|install|download|deploy to|without|before i|should i|how|why)\b/.test(msg))return null;
 const command=msg.replace(/^(?:(?:can|could|would) you |please )/,'');
 if(/^(?:(?:run|start|perform|do) (?:the )?(?:(?:read[- ]only|local|server|preflight|readiness|deployment) )?(?:checks|preflight)|(?:validate|verify) (?:the |this |my )?(?:deployment plan|target readiness|readiness|setup)|(?:start|begin) (?:the |this )?(?:plan|planned work|first task)|start working(?: on (?:the|this) plan)?)$/.test(command))return ['system','disk','runtimes'];
 if(/^(?:check|show|verify) (?:the |my |current |available )?(?:disk space|disk usage|storage capacity)$/.test(command))return ['disk'];
 if(/^(?:check|show|verify|find) (?:the |my |currently )?(?:installed tools|installed runtimes|what tools are installed|what is installed)$/.test(command))return ['runtimes'];
 if(/^(?:check|show|verify) (?:the )?(?:docker and compose versions|docker version|docker versions|if docker is installed)$/.test(command))return ['docker-version'];
 if(/^(?:check|show|verify) (?:the )?(?:docker service status|docker service|whether docker is running)$/.test(command))return ['docker-service'];
 if(/^(?:check|show|verify) (?:the )?(?:system architecture|os and architecture|operating system and architecture)$/.test(command))return ['system'];
 return null;
}

// An SSH clone URL identifies a GitHub repo, not a deployment target. Use
// anonymous HTTPS preview; never use this input to initiate an SSH session.
function githubRepoChatLinks(message){
 const pattern=/(?:^|[\s(<])((?:https:\/\/github\.com\/|git@github\.com:)[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+)(?:\/(?:commit|tree)\/([a-f0-9]{40})|\/?)(?=$|[\s>),;])/gi;
 return [...message.matchAll(pattern)].map(match=>({
  input:match[0].trim().replace(/^[<(]/,''),
  url:match[1].replace(/^git@github\.com:/i,'https://github.com/')+(match[2]?'':match[0].endsWith('/')?'/':''),
  ...(match[2]?{revision:match[2].toLowerCase()}:{}),
 }));
}

if(typeof module!=='undefined')module.exports={githubRepoChatLinks};
