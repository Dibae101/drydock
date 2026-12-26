'use strict';

// Scripts in the conversation: the proposal to review, the live output while it
// runs, and the result. The engine writes the warnings and decides what counts
// as read-only. This file only shows them.

// A message that is a command or a whole script goes straight to a script card.
function typedCommand(message){
 const s=message.trim();
 return /^\$ \S/.test(s)||/^(?:run|execute)\s+`[^`\n]+`[.\s]*$/i.test(s)||
  /^(?:(?:run|execute)(?: this| the following)?[: ]*\n?)?```(?:bash|sh|shell|zsh|python3?)?\n[\s\S]+```$/i.test(s);
}
function scriptLines(warnings=[]){
 return new Set(warnings.map(w=>w.match(/^Line (\d+) /)?.[1]).filter(Boolean).map(Number));
}
function scriptTime(from,to){
 const s=Math.max(0,Math.round((Date.parse(to)-Date.parse(from))/1000));
 return s<60?s+' s':Math.floor(s/60)+' min '+(s%60?s%60+' s':'');
}
function shellFences(text){
 return [...(text||'').matchAll(/```([\w.+-]*)[^\n]*\n([\s\S]*?)```/g)].map(m=>/^(?:bash|sh|shell|zsh|console)$/i.test(m[1])?m[2]:null);
}

function createWorkflowScripts(ctx){
 const {row,button,title,text,small,group,act,get,viewFile,dialog,modal}=ctx;
 const ready=()=>document.getElementById('status-model')?.dataset.ready==='true';
 const say=place=>place==='this computer'?'this computer':place.split('@').at(-1);
 // What the person has open or typed survives the redraw after each update.
 const memory={tab:new Map(),edit:new Map(),share:new Map(),open:new Set()};

 function code(box,source,{marked=new Set(),name='Script'}={}){
  const pre=add('pre','',box,'sc-code');pre.tabIndex=0;pre.setAttribute('aria-label',name);
  source.trimEnd().split('\n').forEach((line,i)=>{
   const l=add('span',line||' ',pre,'sc-line');
   if(marked.has(i+1))l.dataset.mark='warn';
   else if(/^\s*(?:#|\/\/|--\s)/.test(line))l.dataset.mark='quiet';
  });
  return pre;
 }
 function sources(card,c,editable){
  const names=['Script',...Object.keys(c.Files||{}).sort()];
  let current=memory.tab.get(c.ID)||'Script';
  if(!names.includes(current))current='Script';
  if(names.length>1){
   const tabs=row(card,'sc-tabs');
   for(const n of names){
    const b=button(tabs,n,()=>{memory.tab.set(c.ID,n);draw();for(const x of tabs.children)x.setAttribute('aria-pressed',String(x===b));},'sc-tab');
    b.setAttribute('aria-pressed',String(n===current));
   }
  }
  const holder=add('div','',card,'sc-source');
  function draw(){
   holder.replaceChildren();
   const n=memory.tab.get(c.ID)||'Script';
   if(n!=='Script'&&names.includes(n)){code(holder,c.Files[n],{name:n});return;}
   if(editable&&memory.edit.has(c.ID)){
    const area=add('textarea','',holder,'sc-edit');area.value=memory.edit.get(c.ID);area.spellcheck=false;
    area.rows=Math.min(26,area.value.split('\n').length+1);area.setAttribute('aria-label','Edit the script');
    area.addEventListener('input',()=>memory.edit.set(c.ID,area.value));
    return;
   }
   code(holder,c.Body,{marked:scriptLines(c.Warnings)});
  }
  draw();
 }

 // The proposal. It is the "Your turn" card.
 function review(card,state){
  const c=state.Scripts.at(-1),place=state.ScriptWhere,editing=memory.edit.has(c.ID);
  const facts=add('ul','',card,'ft-facts');
  add('li','Runs on '+(place==='this computer'?'this computer':place),facts);
  add('li',c.Reads?'Only reads. Drydock checked every command.':'Can change '+(place==='this computer'?'this computer':'this server'),facts);
  if(c.Source)add('li','Gets a copy of your code in source/',facts);
  if(c.Undo)add('li','To undo it: '+c.Undo,facts);
  if(c.Warnings?.length){
   const list=add('ul','',card,'sc-warnings');list.setAttribute('aria-label','Check these lines');
   for(const w of c.Warnings)add('li',w,list);
  }
  sources(card,c,true);
  const controls=row(card);
  if(editing){
   button(controls,'Save changes',async()=>{const Body=memory.edit.get(c.ID);await act('script',{Kind:'edit',Script:{ID:c.ID,Body}});memory.edit.delete(c.ID);ctx.renderChat();},'primary');
   button(controls,'Discard changes',()=>{memory.edit.delete(c.ID);ctx.renderChat();});
   return;
  }
  const run=button(controls,c.Warnings?.length?'Run it anyway':'Run it',async()=>{
   if(place!=='this computer')await ctx.health.requireConnection(true);
   if(quiet?.checked)await act('script',{Kind:'reads',Script:{Reads:true}},get());
   await act('script',{Kind:'run',Script:{ID:c.ID,Digest:c.Digest,Where:place,Share:share?share.checked:c.Share}},get());
  },'primary'+(c.Warnings?.length?' sc-danger':''));
  // Enter runs a command you typed yourself, unless a line needs a closer look.
  if(c.By==='you'&&!c.Warnings?.length)requestAnimationFrame(()=>{if(run.isConnected&&!document.activeElement?.closest('.fw-modal'))run.focus({preventScroll:true});});
  button(controls,'Edit',()=>{memory.tab.delete(c.ID);memory.edit.set(c.ID,c.Body);ctx.renderChat();});
  button(controls,'Not now',()=>act('script',{Kind:'dismiss',Script:{ID:c.ID}}));
  let share=null,quiet=null;
  if(ready()){
   const box=add('label','',card,'fw-check ft-quiet');share=add('input','',box);share.type='checkbox';
   share.checked=memory.share.get(c.ID)??c.Share;
   share.addEventListener('change',()=>memory.share.set(c.ID,share.checked));
   add('span','Let the model read the output and suggest the next step',box);
  }
  if(c.Reads&&!state.AutoRead){
   const box=add('label','',card,'fw-check ft-quiet');quiet=add('input','',box);quiet.type='checkbox';
   add('span','From now on, run checks that only read without asking',box);
  }
 }

 function output(box,c,live){
  if(!c.Output){if(!live)small(box,'It printed nothing.');return;}
  const pre=add('pre','',box,'sc-output');pre.tabIndex=0;pre.setAttribute('aria-label','Output');
  const lines=c.Output.trimEnd().split('\n');
  const all=live||memory.open.has(c.ID);
  const shown=all?lines:lines.slice(-14);
  if(shown.length<lines.length)button(box,'Show all '+lines.length+' lines',()=>{memory.open.add(c.ID);ctx.renderChat();},'plain').classList.add('sc-more');
  for(const l of shown){
   const s=add('span',l+'\n',pre);const level=logLevel(l);if(level)s.dataset.level=level;
  }
  if(live)requestAnimationFrame(()=>{pre.scrollTop=pre.scrollHeight;});
 }
 // One card for a script that ran or was turned down.
 function result(main,c){
  if(c.State==='proposed')return;
  if(c.State==='dismissed'){small(main,'Not run: '+c.Title).classList.add('ft-event');return;}
  const state=get(),live=c.State==='running';
  const box=add('section','',main,'fw-run ft-run sc-run');
  box.dataset.state={running:'running',done:'verified',failed:'failed',stopped:'restored',unknown:'unknown'}[c.State];
  box.setAttribute('aria-label',c.Title);
  const head=row(box,'ft-run-head');
  add('span','',head,'ft-dot').setAttribute('aria-hidden','true');
  add('strong',c.Title,head);
  const status={running:'Running',done:'Done in '+scriptTime(c.Started,c.Ended),failed:'Failed with exit code '+c.Exit,stopped:'Stopped',unknown:'No confirmed result'}[c.State];
  small(head,status+' on '+say(c.Where));
  if(c.State==='unknown')text(box,'The connection or Drydock closed while it ran. The script may still be working on '+say(c.Where)+'.');
  output(box,c,live);
  const controls=row(box);
  if(live){button(controls,'Stop',()=>act('script',{Kind:'stop',Script:{ID:c.ID}}),'danger');return;}
  const idle=!state.Active;
  if(c.State==='unknown'&&idle)button(controls,'Check the result',()=>act('script',{Kind:'check',Script:{ID:c.ID}}),'primary');
  if(c.State==='failed'&&idle&&ready()&&c===state.Scripts.at(-1)&&!c.Share)button(controls,'Ask Drydock to fix it',()=>ctx.send('The last script failed. Find out why and write a corrected one.'));
  button(controls,'See the script',()=>show(c),'plain');
  if(idle)button(controls,'Run again',()=>act('script',{Kind:'again',Script:{ID:c.ID}}),'plain');
 }
 // The side panel of a project without code is the record of what ran.
 function list(box,state){
  const ran=(state.Scripts||[]).filter(s=>s.Saved);
  if(!ran.length)return false;
  const ol=add('ol','',box,'sc-list');
  for(const c of [...ran].reverse()){
   const li=add('li','',ol);
   const b=button(li,'',()=>show(c),'sc-item');
   add('span','',b,'mark').dataset.tone={done:'good',failed:'bad',running:'good',unknown:'warn',stopped:'warn'}[c.State]||'';
   add('strong',c.Title,b);
   small(b,{running:'Running now',done:'Done',failed:'Failed with exit code '+c.Exit,stopped:'Stopped',unknown:'No confirmed result'}[c.State]+', '+new Date(c.Started).toLocaleTimeString([],{hour:'numeric',minute:'2-digit'}));
  }
  return true;
 }
 function show(c){
  const body=dialog(c.Title);
  small(body,(c.By==='you'?'Written by you':'Written by the model')+'. Saved in '+c.Saved+'/');
  sources(body,c,false);
  if(c.Ended)button(row(body),'Full output',()=>{modal.close();return viewFile(c.Saved+'/output.log','output.log');});
 }
 // Any shell snippet in an answer can become a script to review.
 function snippets(card,reply){
  const blocks=card.querySelectorAll('.chat-code');
  shellFences(reply).forEach((body,i)=>{
   if(!body||!blocks[i])return;
   const bar=blocks[i].querySelector('.chat-code-toolbar');
   if(bar)button(bar,'Use as a script',()=>act('script',{Kind:'propose',Message:'```bash\n'+body.replaceAll('```','')+'```'}));
  });
 }
 const propose=message=>act('script',{Kind:'propose',Message:message},get());
 return {review,result,snippets,propose,list};
}
if(typeof module!=='undefined')module.exports={typedCommand,scriptLines,scriptTime,shellFences};
