'use strict';

// The Status page: is the app up, what is it running on, what went wrong
// before, and what it is printing now. Everything here is read from the server
// or the cloud account. Buttons that change something open their own dialog.

function statusSentence(name,v){
 if(!v)return ['Checking '+name,'idle'];
 if(v.Release?.Kind==='job')return v.State==='exited'?[name+' finished its run','good']:[name+' is '+(v.State||'in an unknown state'),'warn'];
 if(v.State==='missing')return [name+' is not on the server','bad'];
 if(v.Healthy)return [name+' is healthy','good'];
 if(v.State==='running')return [name+' is running, but its check fails','bad'];
 if(v.State==='exited'||v.State==='created')return [name+' is stopped','warn'];
 return [name+' needs attention','bad'];
}
function statusDetail(v,now=Date.now()){
 const parts=[];
 if(v.Code&&v.Code!=='000')parts.push('Answered HTTP '+v.Code+(v.MS?' in '+v.MS+' ms':''));
 else if(v.Code)parts.push('No answer on its health address');
 if(v.State==='running'&&v.Started)parts.push('up for '+serviceAge(v.Started,now));
 if(['exited','created'].includes(v.State)&&v.Release?.Kind!=='job')parts.push('offline until you start it');
 if(v.Restarts)parts.push('restarted '+v.Restarts+(v.Restarts===1?' time':' times'));
 const line=parts.join(', ');
 return line&&line[0].toUpperCase()+line.slice(1)+'.';
}
function logLevel(line){
 if(/\b(error|exception|fatal|panic|critical|traceback)\b/i.test(line)||/" 5\d\d /.test(line))return 'error';
 return /\bwarn(ing)?\b/i.test(line)?'warn':'';
}
function gauge(free,total){
 if(!total)return null;
 const used=Math.min(1,Math.max(0,1-free/total));
 return {share:used,tone:used>=.9?'bad':used>=.75?'warn':''};
}
function sizeText(mib){return mib>=1024?(mib/1024).toFixed(mib>=10240?0:1)+' GB':Math.round(mib)+' MB';}

function createStatusWorkspace(ctx){
 const {get,button,row,text,small,health,service,serverPanel}=ctx;
 const pane=add('section','',document.getElementById('overview'),'sv-pane');
 pane.id='status-workspace';pane.hidden=true;pane.setAttribute('aria-label','Status');
 panes.status=pane;
 const tab=button(document.getElementById('workspace-tabs'),'Status',()=>open());
 tab.id='status-tab';(document.getElementById('tool-tab')||document.getElementById('chat-tab')).after(tab);
 const railButton=document.querySelector('[data-panel-toggle="status"]');

 const hero=add('header','',pane,'sv-hero');
 const places=add('div','',hero,'sv-places');
 const headline=add('h1','',hero);headline.setAttribute('role','status');
 const detail=add('p','',hero);
 const actions=row(hero,'sv-actions');
 const grid=add('div','',pane,'sv-grid');
 const section=(name,cls='')=>{
  const box=add('section','',grid,'sv-section '+cls);
  const head=row(box,'between');add('h2',name,head);
  return {box,head,tools:row(head),body:add('div','',box,'sv-body')};
 };
 const checks=section('Health checks','sv-wide');
 const running=section('What is running','sv-wide');
 const release=section('This release');
 const server=section('Server');
 const logs=section('App log','sv-wide sv-logs');

 let view=null,viewOf='',seq=0,timer,liveTimer,busy=false,lastKey='',lines=[],problem='';
 const key=()=>{const s=get();return s?[s.ID,s.Release?.Target,s.Release?.Environment,s.Release?.Run,s.Release?.Image].join(':'):'';};
 const name=()=>projectName(get())||'This project';
 const shown=()=>activeTab==='status'&&!document.hidden;

 function fact(box,label,value,title=''){
  if(value===undefined||value===null||value==='')return;
  const line=add('div','',box,'sv-fact');add('span',label,line);
  const v=add('strong',String(value),line);if(title)v.title=title;
 }
 function meter(box,label,g,value){
  if(!g)return;
  const line=add('div','',box,'sv-meter');
  add('span',label,line);add('strong',value,line);
  const bar=add('div','',line,'sv-bar');bar.dataset.tone=g.tone;
  bar.setAttribute('role','meter');bar.setAttribute('aria-label',label+' in use');
  bar.setAttribute('aria-valuemin','0');bar.setAttribute('aria-valuemax','100');bar.setAttribute('aria-valuenow',String(Math.round(g.share*100)));
  add('i','',bar).style.inlineSize=Math.max(1,g.share*100)+'%';
 }

 function paintHero(){
  const s=get(),rel=s?.Release,v=view;
  places.replaceChildren();actions.replaceChildren();
  let sentence,tone,line='';
  if(!rel){
   [sentence,tone]=['Nothing is running yet','idle'];
   line=s?.Snapshot?'Release this project and its health, logs and history appear here.':'Open a project and release it. Its health, logs and history appear here.';
   button(actions,'Continue in chat',()=>ctx.newChat(),'primary');
  }else if(problem&&!v){
   [sentence,tone]=['Can’t check '+name()+' right now','bad'];line=problem;
   button(actions,'Try again',()=>load(),'primary');
  }else{
   [sentence,tone]=statusSentence(name(),v);
   if(v)line=[statusDetail(v),'Checked '+new Date(v.CheckedAt).toLocaleTimeString()+'.'].filter(Boolean).join(' ');
   if(problem)line=problem+' '+line;
   service.environments(places);
   if(!places.childElementCount)add('span',rel.Environment,places,'sv-env');
   const up=!v||v.State==='running';
   if(!up);
   else if(/^https:\/\//.test(rel.Address)||!ctx.openApp&&/^http:\/\//.test(rel.Address)){const a=add('a','Open app',actions,'fw-btn primary');a.href=rel.Address;a.target='_blank';a.rel='noopener noreferrer';}
   else if(rel.HostPort&&ctx.openApp)button(actions,'Open app',ctx.openApp,'primary');
   const cloud=isCloud(rel),after=()=>load();
   if(v){
    if(['exited','created'].includes(v.State)&&rel.Kind!=='job')button(actions,'Start',()=>service.ask('start',after),'primary');
    if(v.State==='running'&&!cloud)button(actions,'Restart',()=>service.ask('restart',after));
    if(v.HasPrevious)button(actions,'Roll back',()=>service.ask('rollback',after));
    if(v.State==='running'&&rel.Kind!=='job'&&!cloud)button(actions,'Stop',()=>service.ask('stop',after));
    button(actions,'Remove',()=>service.ask('remove',after));
   }
  }
  headline.textContent=sentence;detail.textContent=line;
  hero.dataset.tone=tone;
  if(railButton){if(rel&&tone!=='idle')railButton.dataset.tone=tone;else delete railButton.dataset.tone;}
 }
 function paintChecks(){
  const v=view,rel=get()?.Release;
  checks.box.hidden=!v||['job','stack'].includes(rel?.Kind);
  if(checks.box.hidden)return;
  checks.tools.replaceChildren();checks.body.replaceChildren();
  const cloud=isCloud(rel);
  button(checks.tools,v.Watch?'Change alerts':'Turn on',()=>service.alerts(()=>load()),v.Watch?'':'primary');
  if(v.Watch&&!cloud)button(checks.tools,'Stop checks',()=>service.ask('unwatch',()=>load()),'plain');
  if(cloud){text(checks.body,v.Watch?'An AWS alarm watches this app and sends email when requests fail.':'Turn on an AWS alarm to get an email when requests fail.');return;}
  if(!v.Checks?.length){
   text(checks.body,v.Watch?'The first check runs within a minute.':'The server can check this app every minute, keep a history, and message you on Slack, Discord, Teams or ntfy when it goes down.');
   return;
  }
  const chart=add('div','',checks.body,'sv-checks');chart.setAttribute('role','img');
  const down=v.Checks.filter(c=>c.State!=='up').length;
  chart.setAttribute('aria-label','The last '+v.Checks.length+' checks. '+(down?down+' failed.':'None failed.'));
  const top=Math.max(50,...v.Checks.map(c=>c.MS));
  for(let i=v.Checks.length;i<60;i++)add('i','',chart).dataset.state='none';
  for(const c of v.Checks){
   const bar=add('i','',chart);bar.dataset.state=c.State;
   bar.style.blockSize=(c.State==='up'?Math.max(10,c.MS/top*100):100)+'%';
   bar.title=new Date(c.At).toLocaleString()+', '+(c.State==='up'?'answered '+c.Code+(c.MS?' in '+c.MS+' ms':''):'failed: '+c.Code);
  }
  const ends=row(checks.body,'between');
  small(ends,new Date(v.Checks[0].At).toLocaleTimeString([],{hour:'numeric',minute:'2-digit'}));
  const times=v.Checks.filter(c=>c.State==='up'&&c.MS).map(c=>c.MS).sort((a,b)=>a-b);
  if(times.length)small(ends,'Usually '+times[Math.floor(times.length/2)]+' ms, slowest '+times.at(-1)+' ms');
  small(ends,new Date(v.Checks.at(-1).At).toLocaleTimeString([],{hour:'numeric',minute:'2-digit'}));
  const facts=add('div','',checks.body,'sv-facts');
  fact(facts,'Passed',v.Uptime);
  fact(facts,'Messages',v.Alerts?'Sent to '+v.Alerts:'Off');
  if(v.Incidents?.length){
   const list=add('ul','',checks.body,'sv-outages');
   for(const x of [...v.Incidents].reverse()){
    const minutes=Math.max(1,Math.round((Date.parse(x.To)-Date.parse(x.From))/60000)+1);
    const li=add('li','',list);li.dataset.open=String(!!x.Open);
    add('strong',x.Open?'Down now':'Down for '+minutes+(minutes===1?' minute':' minutes'),li);
    add('span',new Date(x.From).toLocaleString([],{month:'short',day:'numeric',hour:'numeric',minute:'2-digit'})+', '+x.Checks+(x.Checks===1?' failed check':' failed checks')+', last result '+x.Code,li);
   }
  }else small(checks.body,'No outages in this history.');
 }
 function paintRunning(){
  const v=view;
  running.box.hidden=!v?.Parts?.length;
  if(running.box.hidden)return;
  running.body.replaceChildren();
  const table=add('table','',running.body,'sv-table');
  const head=add('tr','',add('thead','',table));
  for(const h of ['Part','State','Since','Image'])add('th',h,head).scope='col';
  const body=add('tbody','',table);
  const order=p=>p.Role==='app'?0:p.Role==='previous'?2:1;
  for(const p of [...v.Parts].sort((a,b)=>order(a)-order(b))){
   const line=add('tr','',body);
   const cell=add('th','',line);cell.scope='row';
   add('strong',p.Role==='app'?'App':p.Role==='previous'?'Previous version':p.Role[0].toUpperCase()+p.Role.slice(1),cell);
   const state=add('td','',line);
   const kept=p.Role==='previous';
   const mark=add('span','',state,'mark');mark.dataset.tone=p.State==='running'?'good':kept?'':'bad';
   add('span',kept&&p.State!=='running'?'Kept for a rollback':p.State==='exited'?'Stopped':p.State[0].toUpperCase()+p.State.slice(1),state);
   add('td',p.Status.replace(/^Exited \(\d+\) /,'').replace(/ \(healthy\)$/,', healthy').replace(/ \(unhealthy\)$/,', unhealthy'),line);
   add('code',p.Image.replace(/^sha256:/,'').slice(0,/^(sha256:|[0-9a-f]{12,}$)/.test(p.Image)?12:60),add('td','',line)).title=p.Image;
  }
 }
 function paintRelease(){
  const s=get(),rel=s?.Release,v=view;
  release.box.hidden=!rel;
  if(!rel)return;
  release.tools.replaceChildren();release.body.replaceChildren();
  if(s.Status==='complete')button(release.tools,/^(prod|live)/.test(rel.Environment)?'Add environment':'Promote',service.promote);
  const facts=release.body;
  fact(facts,'Version',(rel.Revision||'').slice(0,8),rel.Revision);
  fact(facts,'Released',serviceAge(rel.At)+' ago',new Date(rel.At).toLocaleString());
  fact(facts,'Environment',rel.Environment);
  fact(facts,'Address',rel.Address||'');
  fact(facts,'Health address',rel.Health);
  if(v){
   fact(facts,'Memory',v.Memory?.split(' / ')[0].replace(/([\d.]+)([KMG])iB/,(_,n,u)=>(+n).toFixed(u==='G'?1:0)+' '+u+'B'));
   fact(facts,'Processor',v.CPU);
   if(!isCloud(rel)&&v.State!=='missing')fact(facts,'Restarts',v.Restarts);
   for(const [k,val] of v.Facts||[])fact(facts,k,val);
  }
 }
 function paintServer(){
  const h=view?.Host,s=get();
  server.box.hidden=!s;
  server.body.replaceChildren();
  if(h){
   const facts=server.body;
   fact(facts,'Name',h.Name);fact(facts,'System',h.System);
   if(h.Up)fact(facts,'On for',serviceAge(h.Up),new Date(h.Up).toLocaleString());
   meter(facts,'Memory',gauge(h.MemFree,h.Memory),sizeText(h.Memory-h.MemFree)+' of '+sizeText(h.Memory));
   meter(facts,'Disk',gauge(h.DiskFree,h.Disk),sizeText(h.DiskFree)+' free of '+sizeText(h.Disk));
   const load=h.CPUs?h.Load/h.CPUs:0;
   meter(facts,'Load',{share:Math.min(1,load),tone:load>=1.5?'bad':load>=1?'warn':''},h.Load.toFixed(2)+' on '+h.CPUs+(h.CPUs===1?' processor':' processors'));
  }
  server.body.append(serverPanel);serverPanel.hidden=false;
  serverPanel.classList.toggle('sv-brief',!!h);
 }

 // Log
 const filter=add('input','',logs.tools);filter.type='search';filter.placeholder='Filter';filter.setAttribute('aria-label','Filter the log');
 const onlyErrors=button(logs.tools,'Errors',()=>{toggle(onlyErrors);paintLog();},'sv-toggle');
 const live=button(logs.tools,'Live',()=>{toggle(live);clearInterval(liveTimer);if(on(live)){void loadLog();liveTimer=setInterval(()=>{if(shown())void loadLog();},5000);}},'sv-toggle');
 for(const b of [onlyErrors,live])b.setAttribute('aria-pressed','false');
 button(logs.tools,'Ask Drydock',()=>{ctx.newChat();return ctx.send('Look at the state of the running app and tell me if anything needs attention.');},'plain');
 const out=add('pre','',logs.body,'sv-log');out.tabIndex=0;out.setAttribute('aria-label','App log');
 const on=b=>b.getAttribute('aria-pressed')==='true';
 function toggle(b){b.setAttribute('aria-pressed',String(!on(b)));}
 filter.addEventListener('input',paintLog);
 function paintLog(){
  const stay=out.scrollHeight-out.scrollTop-out.clientHeight<40;
  const term=filter.value.trim().toLowerCase();
  const picked=lines.filter(l=>(!term||l.toLowerCase().includes(term))&&(!on(onlyErrors)||logLevel(l)==='error'));
  out.replaceChildren();
  if(!picked.length){add('span',lines.length?'No lines match.':logs.empty||'The app has not written any output.',out);return;}
  for(const l of picked){
   const line=add('span','',out);const level=logLevel(l);if(level)line.dataset.level=level;
   const at=l.match(/^(\d{4}-\d\d-\d\dT[\d:.]+Z?) (.*)$/s);
   if(at){add('time',new Date(at[1].replace(/(\.\d{3})\d+/,'$1')).toLocaleTimeString([],{hour12:false}),line);line.append(at[2]);}
   else line.append(l);
  }
  if(stay)out.scrollTop=out.scrollHeight;
 }
 async function loadLog(){
  const at=key();
  if(!get()?.Release)return;
  try{
   const l=await service.read('logs');
   if(at!==key())return;
   lines=(l.Log||'').split('\n').filter(Boolean);logs.empty=l.Detail||'';
  }catch(err){if(at===key()&&!lines.length)logs.empty=err.message;}
  paintLog();
 }

 function paint(){
  paintHero();paintChecks();paintRunning();paintRelease();paintServer();
  logs.box.hidden=!get()?.Release;
 }
 async function load(){
  clearTimeout(timer);
  const mine=++seq,at=key();
  if(viewOf!==at){view=null;viewOf=at;lines=[];problem='';paint();paintLog();}
  if(!get()?.Release||get().Active){paint();return;}
  busy=true;pane.setAttribute('aria-busy','true');
  try{
   await health.requireConnection();
   const v=await service.read('status');
   if(mine!==seq||at!==key())return;
   view=v;problem='';service.remember(v);
  }catch(err){if(mine!==seq||at!==key())return;problem=err.message;}
  finally{if(mine===seq){busy=false;pane.removeAttribute('aria-busy');}}
  paint();
  if(!lines.length)await loadLog();
  if(mine===seq)timer=setTimeout(()=>{if(shown())void load();},30000);
 }
 function open(){
  if(ctx.views.active)ctx.views.close();
  document.dispatchEvent(new CustomEvent('drydock:close-sidebar'));
  selectWorkspaceTab('status');
  void health.check();
  return load();
 }
 // Called on every project update.
 function update(){
  const now=key();
  if(now===lastKey)return;
  lastKey=now;
  if(activeTab==='status')void load();
  else if(!get()?.Release&&railButton)delete railButton.dataset.tone;
 }
 document.addEventListener('drydock:tab',({detail:at})=>{
  const active=at==='status';
  if(active)tab.setAttribute('aria-current','true');else{tab.removeAttribute('aria-current');clearTimeout(timer);}
  railButton?.setAttribute('aria-expanded',String(active));
 });
 document.addEventListener('visibilitychange',()=>{if(shown()&&!busy)void load();});
 return {open,update,get value(){return view;}};
}
if(typeof module!=='undefined')module.exports={statusSentence,statusDetail,logLevel,gauge,sizeText};
