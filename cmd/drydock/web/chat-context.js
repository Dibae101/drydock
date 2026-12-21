'use strict';
// Recent conversation belongs to the active project, not its current stage.
// Project handoff notes and plan decisions have a separate, durable record.
function createProjectConversation(){
 let key=null, epoch=0, turns=[];
 function select(repo, importID){
  const next=JSON.stringify([repo.toLowerCase(),importID||'']);
  if(key!==next){key=next;epoch++;turns=[];}
  return epoch;
 }
 return {
  select,
  clear(){key=null;epoch++;turns=[];},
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
if(typeof module!=='undefined')module.exports={createProjectConversation,chatEmphasisParts,chatRevealOffset,splitDeploymentReply,projectSourceResume};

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
