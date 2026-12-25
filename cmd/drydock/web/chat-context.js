'use strict';
// Recent conversation belongs to the active project, not its current stage.
// Project handoff notes and plan decisions have a separate, durable record.
function createProjectConversation(){
 let key=null, epoch=0, turns=[], openQuestion=null, offered=null;
 function select(repo, importID){
  const next=JSON.stringify([repo.toLowerCase(),importID||'']);
  if(key!==next){key=next;epoch++;turns=[];openQuestion=null;offered=null;}
  return epoch;
 }
 return {
  select,
  clear(){key=null;epoch++;turns=[];openQuestion=null;offered=null;},
  offer(at,scope,options){
   if(at!==epoch||!scope)return;
   const values=Array.isArray(options)?options.filter(x=>typeof x==='string'&&x.trim()&&x.length<=80&&!x.includes('?')).slice(0,3):[];
   offered={scope,values};
  },
  offered(scope,message){
   return !!scope&&offered?.scope===scope&&offered.values.some(value=>value.trim().toLowerCase()===message.trim().toLowerCase());
  },
  question(scope){return scope&&openQuestion?.scope===scope?openQuestion.text:"";},
  ask(at,scope,text){if(at===epoch&&scope&&text&&text.length<=360)openQuestion={scope,text};},
  messages(message){return [...turns,{role:'user',content:message}].slice(-7);},
  remember(at,message,reply){
   if(at!==epoch||!message.trim()||!reply.trim())return;
   turns=[...turns,{role:'user',content:message},{role:'assistant',content:reply.slice(0,900)}].slice(-6);
  }
 };
}
// Highlight only app-known facts, without treating model text as HTML.
function chatEmphasisParts(text,known){
 const terms=[...new Set(known.filter(x=>typeof x==='string'&&x.trim().length>1))].sort((a,b)=>b.length-a.length);
 if(!terms.length)return [{text,strong:false}];
 const escaped=terms.map(term=>Array.from(term,c=>'.*+?^$\\{}()|[]'.includes(c)?'\\'+c:c).join(''));
 const matcher=new RegExp('(?<![A-Za-z0-9_])(`?)(?:'+escaped.join('|')+')(`?)(?![A-Za-z0-9_])','gi');
 const parts=[];let end=0;
 for(const match of text.matchAll(matcher)){
  if(match.index>end)parts.push({text:text.slice(end,match.index),strong:false});
  parts.push({text:match[0].replace(/^`|`$/g,''),strong:true});
  end=match.index+match[0].length;
 }
 if(end<text.length)parts.push({text:text.slice(end),strong:false});
 return parts;
}
// Keep model text literal except for safe inline emphasis and code spans.
function chatMarkdownParts(text,known=[]){
 const parts=[];let offset=0;
 for(const match of String(text).matchAll(/(?<![\\*])\*\*([^*\n]+)\*\*(?!\*)|(?<![\\`])`([^`\n]+)`(?!`)/g)){
  if(match.index>offset)parts.push(...chatEmphasisParts(text.slice(offset,match.index),known));
  parts.push(match[1]!==undefined?{text:match[1],strong:true,markdown:true}:{text:match[2],code:true});
  offset=match.index+match[0].length;
 }
 if(offset<text.length)parts.push(...chatEmphasisParts(text.slice(offset),known));
 return parts;
}
// Amount to scroll only the conversation, keeping the composer in place.
function chatRevealOffset(control,viewport,gap=10){
 if(control.bottom>viewport.bottom-gap)return control.bottom-viewport.bottom+gap;
 if(control.top<viewport.top+gap)return control.top-viewport.top-gap;
 return 0;
}
// Prefer showing the complete active reply if it fits. For an oversized
// reply, reveal the newly expanded section rather than jumping past its start.
function chatRevealRegionOffset(reply,region,viewport,gap=12){
 const space=Math.max(0,viewport.bottom-viewport.top-2*gap);
 const fits=box=>box&&box.bottom-box.top<=space;
 if(fits(reply))return chatRevealOffset(reply,viewport,gap);
 if(fits(region))return chatRevealOffset(region,viewport,gap);
 return region?region.top-(viewport.top+gap):0;
}
// Measure before replacing a loading bubble, then follow the final layout only
// if the reader was already at the end of this scrollport.
function chatAtEnd(pane,gap=28){
 return pane.scrollHeight-pane.scrollTop-pane.clientHeight<=gap;
}
function followChatEnd(pane,follow=true){
 if(follow)pane.scrollTop=pane.scrollHeight;
}
// Workflow turns and connection cards share a scrollport. Following the
// workflow means following its last reply, not the connection cards below it.
function chatRegionEnd(pane,region,gap=20){
 const bottom=pane.getBoundingClientRect().top+pane.clientTop+pane.clientHeight;
 const end=pane.scrollTop+region.getBoundingClientRect().bottom-bottom+gap;
 return Math.max(0,Math.min(pane.scrollHeight-pane.clientHeight,end));
}
if(typeof module!=='undefined')module.exports={chatRevealRegionOffset,draftCredentialText,sideChatIntent,createChatStepControls,createProjectConversation,chatEmphasisParts,chatMarkdownParts,acceptsServerReuse,chatRevealOffset,chatAtEnd,followChatEnd,chatRegionEnd,splitDeploymentReply,projectSourceResume,planningReplyAnswer,wantsPlanningOptions,sshSetupTurn,draftChatRequest};

// Plain text in, plain text out; markup never reaches innerHTML.
function splitDeploymentReply(input){
 const text=String(input??'').trim();
 const explicit=text.match(/(?:^|\n)\s*\**(?:next question|next)\s*\**:\s*\**\s*(.+?)\s*\**$/i);
 if(explicit&&explicit[1].trim().endsWith('?'))
  return {body:text.slice(0,explicit.index).trim(),question:explicit[1].replace(/^\*+|\*+$/g,'').trim()};
 const last=text.match(/(?:^|\n+|[.!]\s+)(\*{0,2}(?:(?![.!]\s)[^?\n])+\?\*{0,2})$/);
 if(!last)return {body:text,question:''};
 return {body:text.slice(0,last.index+last[0].length-last[1].length).trim(),
  question:last[1].replace(/^\*+|\*+$/g,'').trim()};
}

// Bind short affirmatives only to a named option in the immediately pending
// yes/no planning question. An open question or a list is not consent.
function singleAffirmedPlanOption(message,reply,suggestions=[]){
 if(!/^(?:yes|yeah|yep|true|go ahead|sure|sounds good|okay|ok)[.!]*$/i.test(String(message).trim()))return '';
 if(!Array.isArray(suggestions)||suggestions.length>1)return '';
 const {body,question}=splitDeploymentReply(reply);
 if(!/^(?:should|shall|can) we (?:use|choose|keep|reuse|go with) |^(?:do you want to|would you like to) (?:use|choose|keep|reuse|go with) /i.test(question)||
    /\b(?:or|rather than|instead of|not|unless)\b/i.test(question))return '';
 const inline=[...body.matchAll(/^\s*Options?:\s*([^\r\n]+)$/gim)];
 if(inline.length>1)return '';
 const fallback=inline[0]?.[1]?.trim()||'';
 const choice=suggestions.length===1?suggestions[0]:fallback;
 const valid=value=>typeof value==='string'&&value.length<=80&&
  /^[\p{L}\p{N}][\p{L}\p{N} +._&()-]*$/u.test(value)&&
  !/\b(?:or|and|not|approve|run|execute|install|deploy|apply|delete|destroy|expose)\b/i.test(value);
 if(!valid(choice)||fallback&&(!valid(fallback)||fallback.toLowerCase()!==choice.toLowerCase()))return '';
 const name=choice.replace(/^(?:use|choose|keep|reuse|go with) /i,'').toLowerCase();
 const named=question.replace(/^(?:should we|shall we|can we|do you want to|would you like to) (?:use|choose|keep|reuse|go with) /i,'').toLowerCase();
 return name&&(named===name+'?'||named.startsWith(name+' as ')||named.startsWith(name+' for '))?choice:'';
}
if(typeof module!=='undefined')module.exports.singleAffirmedPlanOption=singleAffirmedPlanOption;

// A saved GitHub identity is still a selection even if its preview expired.
function projectSourceResume(repo,fresh){
 if(!repo)return 'choose';
 if(fresh)return 'continue';
 return /^[A-Za-z0-9][A-Za-z0-9_.-]{0,99}\/[A-Za-z0-9][A-Za-z0-9_.-]{0,99}$/.test(repo)?'refresh':'choose';
}

// Accept a bare affirmative only for a matching, single live plan question.
function acceptsServerReuse(message,question=''){
 const reply=String(message).trim().replace(/[.!]$/,'');
 if(/^(?:yes,? )?(?:(?:please )?reuse (?:the )?(?:(?:existing|verified|current) )?(?:server|target)(?: as[- ](?:is|it is))?|use existing infrastructure)$/i.test(reply))return true;
 if(!/^(?:yes|yep|yeah|confirm)$/i.test(reply))return false;
 return /^(?:do you want to (?:confirm )?|would you like to |should we |shall we |can we )?reus(?:e|ing) (?:the |this |your )?(?:(?:existing|verified|current) )?(?:server|target)(?: as[- ](?:is|it is))?\?$/i.test(String(question).trim());
}
function wantsPlanningOptions(message){
 return /^(?:(?:please )?(?:give|show|tell|list)(?: me)? (?:the |my )?options|(?:what|which)(?: are|'re)? (?:my |the )?(?:options|choices|alternatives)|options)[.!?]*$/i.test(message.trim());
}
function planningReplyAnswer(message,focus=''){
 const m=message.toLowerCase().trim().replace(/[.!]+$/,'');
 if(!m||m.includes('?')||/\b(?:or|versus|maybe|might|don['’]t|do not|not sure|without)\b/.test(m))return null;
 const choice=m.replace(/^(?:please )?(?:use|choose|keep|go with) (?:the )?/,'');
 if(focus==='java-runtime'){
  const version=choice.match(/^(?:java|jdk) (8|11|17|21|25)(?: (?:lts|maven service))?$/)?.[1];
  return version?{'java-runtime':version}:null;
 }
 if(focus==='exposure'){
  if(/^(?:private|(?:it|the app) private|private only)(?: for now)?$/.test(choice))return {exposure:'private'};
  if(/^(?:https domain|a domain|domain|public domain)(?: later)?$/.test(choice))return {exposure:'domain-later'};
  if(/^(?:server ip|ip address|the server ip)(?: later)?$/.test(choice))return {exposure:'ip-later'};
  return null;
 }
 if(focus==='database-location'){
  if(/^(?:mysql |database )?(?:on |in )?(?:the )?(?:verified |connected |existing |same )server$/.test(choice))return {'database-location':'same-server'};
  if(/^(?:managed(?:\/external)?|external) (?:mysql|database)$/.test(choice))return {'database-location':'external'};
  return null;
 }
 if(focus==='database-mode'){
  if(/^(?:native database(?: service)?(?: directly on linux)?|native mysql(?: service)?|install mysql directly on linux)$/.test(choice))return {'database-mode':'native'};
  if(/^(?:separate (?:private )?database container|mysql container|container)$/.test(choice))return {'database-mode':'container'};
  return null;
 }
 if(focus==='database'){
  if(choice==='mysql on the verified server')return {database:'mysql','database-location':'same-server'};
  if(choice==='managed/external mysql'||choice==='external mysql')return {database:'mysql','database-location':'external'};
  if(/^(?:mysql|mariadb)(?: database)?$/.test(choice))return {database:choice.split(' ')[0]};
 }
 if(/^(?:(?:i (?:want to|will)|let's|please) )?(?:(?:use|keep|choose|stick with|switch to) )?(?:the )?(sqlite|postgres(?:ql)?)(?: (?:database|on (?:the )?server|for (?:production|the smoke test)))?$/.test(m))
  return {database:m.includes('sqlite')?'sqlite':'postgres'};
 if(/^(?:(?:please|i want to|let's) )?(?:(?:run|host|use) )?(?:jenkins(?: (?:runs|is|should run))? )?(?:on|in) (?:the |my |our )?(?:same |existing |connected )?(?:linux |test |deployment )?server(?: we connected(?: to)?)?$/.test(m)&&(focus==='jenkins-host'||/\bjenkins\b/.test(m)))
  return {'jenkins-host':'same-server'};
 const combined={};
 if(/\bjenkins and (?:the )?(?:app|application) (?:on|(?:will |are )?(?:run|running|deploy|deploying) on) (?:the )?same (?:machine|host|server)\b/.test(m))combined['jenkins-host']='same-server';
 const serverIP=m.match(/^(?:yes[, ]+)?(?:please )?(?:allow|use|add|include) (?:the |my |our )?(?:verified |connected )?server(?:['’]?s)? (?:public )?ip(?: address)?\b(.*)$/);
 if(serverIP&&(focus==='django-host'||/\ballowed_hosts\b/.test(m))&&
  /^(?: (?:i (?:have|had|gave|sent|shared|provided)(?: (?:you|it|the address))? (?:earlier|above)|(?:from|given) (?:earlier|above)|for (?:django(?:'s)? )?allowed_hosts))?(?: (?:and|for) .*|[,;].*)?$/.test(serverIP[1]))combined['django-host']='server-ip';
 if(Object.hasOwn(combined,'django-host'))return combined;
 if(focus==='jenkins-host'||/\bjenkins\b/.test(m)){
  if(/^(?:run |host |use )?(?:jenkins )?(?:on|in) (?:a |my |the )?(?:separate|dedicated|another) (?:server|host|machine)$/.test(m))return {'jenkins-host':'separate-server'};
  if(/^(?:run |host |use )?(?:jenkins )?(?:on|in) (?:this computer|my mac|my laptop|locally)$/.test(m)||m==='run jenkins locally')return {'jenkins-host':'local'};
 }
 if(focus==='django-host'&&/^(?:(?:yes[, ]+)?(?:use|keep|choose) )?(?:the )?server(?:['’]?s)? (?:public )?ip(?: address)?(?: is fine)?(?: for now)?$/.test(m))return {'django-host':'server-ip'};
 if(focus==='django-host'){
  const domain=m.match(/^(?:(?:yes[, ]+)?(?:use|keep|choose) (?:the domain )?|domain(?: is|:)? )?((?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,62})$/)?.[1];
  if(domain&&domain.length<=253)return {'django-host':'domain:'+domain};
 }
 if(focus==='django-debug'&&/^(?:yes(?:[, ]+do it)?|(?:turn|set|keep) (?:django )?debug (?:off|false)|debug\s*=\s*false)$/.test(m))return {'django-debug':'off'};
 if(focus==='django-secret'&&/^(?:(?:use|read(?: it)? from) (?:an? |the )?)?(?:env(?:ironment)? variable|django_secret_key)$/.test(m))return {'django-secret':'environment'};
 if(focus==='jenkins-checkout'||/\b(?:anonymous https?|jenkins checkout)\b/.test(m)){
  const choice=m.replace(/^(?:yes|okay|ok|sure)[, ]+/,'').replace(/^(?:use|choose|keep|go with) (?:a |the )?/,'').replace(/(?: for now| and continue)+$/,'');
  if(/^(?:(?:anonymous https?|https?)(?: checkout)? (?:for (?:the )?jenkins checkout|(?:repo(?:sitory)? )?(?:and )?(?:it['’]?s |is )?public)|public (?:github )?repo(?:sitory)? (?:over |via |using )?https)$/.test(choice))return {'jenkins-checkout':'public'};
  const values={
   'read-only deploy key':'deploy-key','deploy key':'deploy-key','github app':'github-app',
   'https credential':'https','jenkins-stored https credential':'https',
   'anonymous':'public','anonymous https':'public','public checkout':'public','no credential':'public','no credentials':'public'
  };
  if(Object.hasOwn(values,choice))return {'jenkins-checkout':values[choice]};
 }
 return Object.keys(combined).length?combined:null;
}

// Planning references to the server must not start a second SSH intake.
function sshSetupTurn(message,verified,alreadyConfiguring){
 if(!verified||alreadyConfiguring)return true;
 return /^(?:ssh\s+)?[a-z_][\w.-]*@[a-z\d.:[\]-]+$/i.test(message.trim())||
  /\b(?:different|another|new|replace|change)\b.{0,36}\b(?:server|ssh|target|host)\b/i.test(message);
}
function draftChatRequest(message){
 const text=message.trim();
 if(/\?|\b(?:how|why|don['’]t|do not|without|not yet)\b/i.test(text))return false;
 return /\b(?:prepare|generate|create|write|draft|build)\b.{0,90}\b(?:deployment files?|drafts?|jenkinsfile|jenkins pipeline|dockerfile|compose|playbook)\b/i.test(text)||
  /^(?:please )?(?:prepare|generate|create|write|draft) (?:the |next )?(?:drafts?|deployment files?)[.!]?$/i.test(text)||
  /\b(?:help me|work on your own)\b.{0,95}\b(?:create|write|draft) (?:those|them)\b/i.test(text);
}

// Only one chat card owns actionable step controls. A late model reply may
// still be shown as history, but may not reclaim controls from a later step.
function createChatStepControls(){
 const cards=new WeakMap();
 let epoch=0, serial=0, latest=0, buttons=new Set();
 const disable=button=>{button.disabled=true;button.dataset.completedStep='true';};
 const retire=()=>{buttons.forEach(disable);buttons.clear();};
 return {
  advance(){retire();epoch++;},
  stamp(card){cards.set(card,{epoch,serial:++serial});},
  add(card,button){
   const ref=cards.get(card);
   if(!ref||ref.epoch!==epoch||ref.serial<latest){disable(button);return;}
   if(ref.serial>latest){retire();latest=ref.serial;}
   for(const old of buttons)if(old.isConnected===false)buttons.delete(old);
   buttons.add(button);
  }
 };
}

// Side questions never become answers in the deployment interview.
function sideChatIntent(message,guided=false){
 const text=message.trim();
 const byTheWay=text.match(/^\/?btw(?:[ ,:]+([\s\S]*))?$/i);
 if(byTheWay)return {message:(byTheWay[1]||'').trim()};
 if(guided&&(text.endsWith('?')||/^(?:what|why|how|which|where|when|can|could|should|explain|compare)\b/i.test(text)))return {message:text};
 return null;
}

function draftCredentialText(value,secretPattern){
 const ref=/^[ \t]*([A-Za-z_][A-Za-z0-9_]{0,100})[ \t]*[:=][ \t]*(?:\$\{[A-Z_][A-Z0-9_]{0,80}\}|"\$\{[A-Z_][A-Z0-9_]{0,80}\}"|'\$\{[A-Z_][A-Z0-9_]{0,80}\}')[ \t]*$/;
 return value.split('\n').map(line=>{
  const match=line.replace(/\r$/,'').match(ref);
  return match&&!secretPattern.test(match[1])?'':line;
 }).join('\n');
}

// This is an ordered project decision record, not the bounded chat transcript.
// A later correction can supersede a choice without discarding other tasks.
function createProjectPlanningMemory(storage){
 const prefix='drydock:model-project-plan:';
 const safe=(c)=>c&&typeof c.task==='string'&&typeof c.choice==='string'&&typeof c.evidence==='string'&&
  c.task.length>0&&c.task.length<=64&&c.choice.length>0&&c.choice.length<=100&&c.evidence.length<=220&&
  !/[?<>\r\n]/.test(c.evidence)&&!/(?:api[_ -]?key|token|password)\s*[:=]|PRIVATE KEY|ghp_|github_pat_|sk-/i.test(c.task+' '+c.choice+' '+c.evidence)&&
  c.evidence.toLowerCase().includes(c.choice.toLowerCase());
 const key=(scope)=>prefix+scope;
 function read(scope){
  if(!scope)return [];
  try{
   const items=JSON.parse(storage.getItem(key(scope))||'[]');
   return Array.isArray(items)?items.filter(safe).slice(-24):[];
  }catch{return [];}
 }
 function remember(scope,c,latest){
  if(!scope||!safe(c)||c.evidence!==latest.trim())return false;
  try{
   const existing=read(scope);
   const previous=existing.findLast(x=>x.task.toLowerCase()===c.task.toLowerCase());
   if(previous?.choice.toLowerCase()===c.choice.toLowerCase())return false;
   storage.setItem(key(scope),JSON.stringify([...existing,c].slice(-24)));
   return true;
  }catch{return false;}
 }
 return {read,remember};
}
if(typeof module!=='undefined')module.exports.createProjectPlanningMemory=createProjectPlanningMemory;

// Only selected tool IDs can reach the bounded inspection adapter. Feed
// back typed status, never raw terminal output or text that might be a secret.
async function continueModelInspection({result, selected, current, inspect, ask, onStart=()=>{}, onResult=()=>{}}){
 const allowed=new Set(selected.map(s=>s.toLowerCase()));
 const seen=new Set(), results=[];
 let reply=result;
 for(let attempt=0;attempt<4&&current();attempt++){
  const proposal=reply?.runnerProposal;
  if(typeof proposal!=='string'||!proposal.startsWith('tool-check:'))break;
  const tool=proposal.slice(11).toLowerCase();
  if(!/^[a-z][a-z0-9+-]{0,63}$/.test(tool)||!allowed.has(tool))break;
  if(seen.has(tool)){
   reply={...reply,runnerProposal:undefined};
   break;
  }
  seen.add(tool);
  onStart(tool);
  let status='unavailable';
  try{
   const reported=await inspect(tool);
   if(['found','missing','manual'].includes(reported))status=reported;
  }catch(_){}
  if(!current())return null;
  const receipt={tool,status};
  results.push(receipt);onResult(receipt);
  // If the provider fails after the probe, keep the previous prose and
  // receipt but never reissue the probe or present it as still pending.
  let follow;
  try{follow=await ask(results.slice());}catch(_){return current()?{...reply,runnerProposal:undefined}:null;}
  if(!current())return null;
  if(!follow||typeof follow.reply!=='string')return {...reply,runnerProposal:undefined};
  reply=follow;
 }
 if(!current())return null;
 if(seen.size>=4&&reply?.runnerProposal?.startsWith('tool-check:'))return {...reply,runnerProposal:undefined};
 return reply;
}
if(typeof module!=='undefined')module.exports.continueModelInspection=continueModelInspection;

// An explicit install request asks for preparation; it is not permission for
// model prose, a question, a compound shell command, or an unspecified script.
function setupRequestTool(message){
 const m=/^(?:please\s+)?(?:install|set up)\s+([a-z0-9][a-z0-9 .+&_-]{0,64}?)(?:\s+on (?:this|the verified|the selected) server)?[.!]?$/i.exec(String(message||'').trim());
 return m?.[1].trim()||'';
}
function setupPlatformFacts(result){
 if(result?.Status!=='completed'||typeof result.Output!=='string')return null;
 const lines=result.Output.trim().split(/\r?\n/);
 if(lines.length!==3)return null;
 const match=(key,re)=>{
  const rows=lines.filter(line=>line.startsWith(key+'='));
  return rows.length===1&&re.test(rows[0].slice(key.length+1))?rows[0].slice(key.length+1):'';
 };
 const os=match('ID',/^[a-z0-9._-]{1,32}$/),version=match('VERSION_ID',/^[a-zA-Z0-9._-]{1,28}$/),arch=match('ARCH',/^[a-zA-Z0-9._-]{1,24}$/);
 return os&&version&&arch?{os,version,arch}:null;
}
if(typeof module!=='undefined'){module.exports.setupRequestTool=setupRequestTool;module.exports.setupPlatformFacts=setupPlatformFacts;}

// Opening an existing receipt is a viewport action, never a new runner call.
function isScriptOutputChoice(choice){
 return /^(?:view|show|open|read) (?:the )?(?:existing |recorded |console |terminal )?(?:output|logs)(?: (?:in chat|from chat|already in chat))?[.!]?$/i.test(String(choice||'').trim());
}
if(typeof module!=='undefined')module.exports.isScriptOutputChoice=isScriptOutputChoice;
