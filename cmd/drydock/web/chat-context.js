'use strict';
// Recent conversation belongs to the active project, not its current stage.
// Project handoff notes and plan decisions have a separate, durable record.
function createProjectConversation(){
 let key=null, epoch=0, turns=[], openQuestion=null;
 function select(repo, importID){
  const next=JSON.stringify([repo.toLowerCase(),importID||'']);
  if(key!==next){key=next;epoch++;turns=[];openQuestion=null;}
  return epoch;
 }
 return {
  select,
  clear(){key=null;epoch++;turns=[];openQuestion=null;},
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
// Amount to scroll only the conversation, keeping the composer in place.
function chatRevealOffset(control,viewport,gap=10){
 if(control.bottom>viewport.bottom-gap)return control.bottom-viewport.bottom+gap;
 if(control.top<viewport.top+gap)return control.top-viewport.top-gap;
 return 0;
}
if(typeof module!=='undefined')module.exports={createProjectConversation,chatEmphasisParts,chatRevealOffset,splitDeploymentReply,projectSourceResume,planningReplyAnswer,wantsPlanningOptions};

// Plain text in, plain text out; markup never reaches innerHTML.
function splitDeploymentReply(input){
 const text=String(input??'').trim();
 const explicit=text.match(/(?:^|\n)\s*\**(?:next question|next)\s*:\s*\**\s*(.+?)\s*\**$/i);
 if(explicit&&explicit[1].trim().endsWith('?'))
  return {body:text.slice(0,explicit.index).trim(),question:explicit[1].replace(/^\*+|\*+$/g,'').trim()};
 const last=text.match(/(?:^|\n+|[.!]\s+)(\*{0,2}[^.!?\n]+\?\*{0,2})$/);
 if(!last)return {body:text,question:''};
 return {body:text.slice(0,last.index+last[0].length-last[1].length).trim(),
  question:last[1].replace(/^\*+|\*+$/g,'').trim()};
}

// A saved GitHub identity is still a selection even if its preview expired.
function projectSourceResume(repo,fresh){
 if(!repo)return 'choose';
 if(fresh)return 'continue';
 return /^[A-Za-z0-9][A-Za-z0-9_.-]{0,99}\/[A-Za-z0-9][A-Za-z0-9_.-]{0,99}$/.test(repo)?'refresh':'choose';
}

function wantsPlanningOptions(message){
 return /^(?:(?:please )?(?:give|show|tell|list)(?: me)? (?:the |my )?options|(?:what|which)(?: are|'re)? (?:my |the )?(?:options|choices|alternatives)|options)[.!?]*$/i.test(message.trim());
}
function planningReplyAnswer(message,focus=''){
 const m=message.toLowerCase().trim().replace(/[.!]+$/,'');
 if(!m||m.includes('?')||/\b(?:or|versus|maybe|might|don't|do not|not sure)\b/.test(m))return null;
 if(/^(?:(?:i (?:want to|will)|let's|please) )?(?:(?:use|keep|choose|stick with|switch to) )?(?:the )?(sqlite|postgres(?:ql)?)(?: (?:database|on (?:the )?server|for (?:production|the smoke test)))?$/.test(m))
  return {database:m.includes('sqlite')?'sqlite':'postgres'};
 if(/^(?:(?:please|i want to|let's) )?(?:(?:run|host|use) )?(?:jenkins(?: (?:runs|is|should run))? )?(?:on|in) (?:the |my |our )?(?:same |existing |connected )?(?:linux |test |deployment )?server(?: we connected(?: to)?)?$/.test(m)&&(focus==='jenkins-host'||/\bjenkins\b/.test(m)))
  return {'jenkins-host':'same-server'};
 if(focus==='jenkins-host'||/\bjenkins\b/.test(m)){
  if(/^(?:run |host |use )?(?:jenkins )?(?:on|in) (?:a |my |the )?(?:separate|dedicated|another) (?:server|host|machine)$/.test(m))return {'jenkins-host':'separate-server'};
  if(/^(?:run |host |use )?(?:jenkins )?(?:on|in) (?:this computer|my mac|my laptop|locally)$/.test(m)||m==='run jenkins locally')return {'jenkins-host':'local'};
 }
 if(focus==='jenkins-checkout'){
  const choice=m.replace(/^(?:use|choose|keep|go with) (?:a |the )?/,'');
  const values={
   'read-only deploy key':'deploy-key','deploy key':'deploy-key','github app':'github-app',
   'https credential':'https','jenkins-stored https credential':'https',
   'anonymous https':'public','public checkout':'public','no credential':'public','no credentials':'public'
  };
  if(Object.hasOwn(values,choice))return {'jenkins-checkout':values[choice]};
 }
 return null;
}
