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
if(typeof module!=='undefined')module.exports={createProjectConversation};
