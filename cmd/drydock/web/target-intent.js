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
 if(/^(?:(?:please|let's|i want to|i need to) )?connect(?: to)? (?:my |an? |the )?(?:existing )?(?:linux )?(?:server|vm)$/.test(msg)&&!pending)
  return {action:'server'};
 if(/^(?:i|we) (?:already )?have (?:an? )?(?:existing )?(?:linux )?(?:server|vm)(?: to connect to)?$/.test(msg))
  return pending?{action:'offer',target:pending}:{action:'server'};
 const ids=Object.entries(providers).filter(([,pattern])=>pattern.test(msg)).map(([id])=>id);
 if(ids.length>1||/\b(?:versus|vs\.?|difference|compare|instead of|do not|don't|not ready|not using|not have|can't|cannot)\b/.test(msg))return null;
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
function sshChatDetails(text){
 const msg=text.trim();
 if(msg.length>420||/[;`<>|&$\\]/.test(msg)||/\b(?:not|don't|instead of|or|example|e\.g\.)\b/i.test(msg))return null;
 const endpoint=msg.match(/^(?:ssh\s+)?([a-z_][\w.-]{0,63})@([a-z\d.:\[\]-]+)$/i);
 const hosts=[...msg.matchAll(/\b(?:server\s+(?:address|ip|host(?:name)?)|ip(?:\s+address)?|hostname|host)\s*(?::|=|\bis\b)\s*([a-z\d.:\[\]-]+)/gi)];
 const users=[...msg.matchAll(/\b(?:ssh\s+)?(?:username|user|login)\s*(?::|=|\bis\b)\s*([a-z_][\w.-]{0,63})/gi)];
 const ports=[...msg.matchAll(/\bport\s*(?::|=|\bis\b)\s*(\d{1,5})\b/gi)];
 if([hosts,users,ports].some(values=>values.length>1))return null;
 const host=(endpoint?.[2]||hosts[0]?.[1]||(/^\d{1,3}(?:\.\d{1,3}){3}$/.test(msg)?msg:'')).replace(/^\[|\]$|\.$/g,'');
 const user=(endpoint?.[1]||users[0]?.[1]||'').replace(/\.$/,'');
 const port=ports.length?Number(ports[0][1]):0;
 if((host&&!sshDraftHost(host))||(user&&!/^[a-z_][\w.-]{0,63}$/i.test(user))||(ports.length&&(port<1||port>65535)))return null;
 return host||user||port?{...(host?{host}:{}),...(user?{user}:{}),...(port?{port}:{})}:null;
}
function sshDraftHost(host){
 return host.length<=253&&(host.includes(':')?/^[a-f\d:.]+$/i.test(host):host.split('.').every(x=>/^[a-z\d](?:[a-z\d-]{0,61}[a-z\d])?$/i.test(x)));
}
function chatWorkspaceIntent(text){
 const match=text.trim().match(/^(?:(?:please|can you|could you)\s+)?(?:open|show(?: me)?|view)\s+(?:the\s+|my\s+)?(projects?|tools?|integrations?|cloud(?: platforms?)?|(?:server )?status|terminal|(?:project |deployment )?files|settings)\s*[.!?]?$/i);
 if(!match)return '';
 const key=match[1].toLowerCase();
 return ({project:'project',projects:'project',tool:'tools',tools:'tools',integration:'tools',integrations:'tools',cloud:'cloud','cloud platform':'cloud','cloud platforms':'cloud',status:'status','server status':'status',terminal:'terminal',files:'project-files','project files':'project-files','deployment files':'deployment-files',settings:'settings'})[key];
}
