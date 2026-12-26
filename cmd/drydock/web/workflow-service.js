'use strict';

// The released app: where it is, whether it is healthy, and what can be done
// about it. Reads run at once. Changes ask first and name the exact effect.

const serviceQuestions={
 restart:['Restart the app?','It is unavailable for a few seconds.','Restart'],
 stop:['Stop the app?','It stays offline until you start it again. Alerts pause while it is stopped.','Stop'],
 start:null,
 rollback:['Go back to the previous version?','The previous version starts and must pass its health check. If it fails, the current one comes back. Database changes are not undone.','Roll back'],
 remove:['Remove this app from the server?','Both kept versions are deleted. Databases, uploaded files and backups stay on the server.','Remove'],
 unwatch:['Stop health checks and alerts?','The server no longer watches this app.','Stop checks']
};
function serviceSummary(v){
 if(!v)return ['Checking…',''];
 if(v.Release?.Kind==='job')return v.State==='exited'?['Finished','good']:[v.State,'warn'];
 if(v.State==='missing')return ['Not on the server','bad'];
 if(v.Healthy)return ['Healthy','good'];
 if(v.State==='running')return ['Running, but its check fails','bad'];
 if(v.State==='exited'||v.State==='created')return ['Stopped','warn'];
 if(v.State==='stopped')return ['Needs attention','bad'];
 return [v.State||'Unknown','warn'];
}
const isCloud=rel=>['function','stack'].includes(rel?.Kind);
// The name people gave the project. The app name on the server is a slug.
function projectName(state){
 return (state?.Name?.split('/').at(-1)||state?.App||'').replace(/-[0-9a-f]{6}$/,'');
}
function serviceAge(iso,now=Date.now()){
 const s=Math.max(0,(now-Date.parse(iso))/1000);
 if(!Number.isFinite(s))return '';
 return s<90?Math.round(s)+' seconds':s<5400?Math.round(s/60)+' minutes':s<172800?Math.round(s/3600)+' hours':Math.round(s/86400)+' days';
}

function createWorkflowService(ctx){
 const {row,button,title,text,small,group,act,api,notice,get,dialog,modal,views,field,proceed,health}=ctx;
 let last=null,lastID='';
 const read=async kind=>{const s=get();const v=await api('service',{ID:s.ID,Version:s.Version,Kind:kind});if(get()?.ID!==s.ID)throw Error('The project changed.');return v;};
 async function change(kind,message=''){
  const base=get();
  await health.requireConnection();
  const next=await api('service',{ID:base.ID,Version:base.Version,Kind:kind,Message:message});
  ctx.actionState(next);last=null;
 }
 const cloudQuestions={
  rollback:['Go back to the previous version?','CloudFormation applies the previous template and code again. Data in databases and buckets is not undone.','Roll back'],
  remove:['Delete this stack from AWS?','CloudFormation deletes everything the stack created, including databases and buckets, unless the template says to keep them. This can’t be undone. Secret values stay recoverable for 7 days.','Delete the stack']
 };
 function ask(kind,after){
  const q=(isCloud(get().Release)&&cloudQuestions[kind])||serviceQuestions[kind];
  if(!q)return change(kind).then(after);
  const body=dialog(q[0]);
  text(body,q[1]);
  const status=text(body,'','error');status.setAttribute('role','alert');
  const c=row(body);
  button(c,'Cancel',()=>modal.close());
  button(c,q[2],async()=>{
   status.className='fw-copy';status.textContent='Working on the server…';
   try{await change(kind);modal.close();await after?.();}catch(err){status.className='fw-copy error';status.textContent=err.message;}
  },kind==='remove'||kind==='stop'?'danger':'primary');
 }
 function cloudAlerts(after){
  const state=get(),body=dialog('Alerts');
  if(!state.Release.Watch){
   text(body,'Add a CloudWatch alarm that notices when the function fails. It becomes part of the stack, so it needs one more release.');
   button(row(body),'Add the alarm',async()=>{await act('settings',{Config:{...state.Config,Monitor:true}});modal.close();await proceed();},'primary');
   return;
  }
  text(body,'AWS emails you when the function fails and when it recovers.');
  const form=add('form','',body,'fw-form');
  const mail=field(form,'Email address','');mail.type='email';mail.required=true;
  const status=text(form,'','error');status.setAttribute('role','alert');
  const save=add('button','Send the confirmation',form,'fw-btn primary');save.type='submit';
  form.addEventListener('submit',async e=>{
   e.preventDefault();save.disabled=true;
   try{await change('subscribe',mail.value.trim());modal.close();notice('Verified. AWS sent a confirmation email. Alerts start after you confirm it.');await after?.();}
   catch(err){status.textContent=err.message;}finally{save.disabled=false;}
  });
 }
 function alerts(after){
  if(isCloud(get().Release))return cloudAlerts(after);
  const state=get(),body=dialog('Monitoring and alerts');
  text(body,'Your server checks the app every minute, even when this computer is off. You get a message when it goes down, recovers, crashes, logs many errors, or runs low on disk.');
  const form=add('form','',body,'fw-form');
  const url=field(form,'Alert address (optional)','');url.type='password';url.placeholder='https://hooks.slack.com/…';url.autocomplete='off';
  small(form,'Works with Slack, Discord, Teams, ntfy and other webhooks. Leave it empty to keep the saved address, or to record health without messages.');
  const box=add('label','',form,'fw-check');const heal=add('input','',box);heal.type='checkbox';add('span','Restart the app after three failed checks',box);
  const status=text(form,'','error');status.setAttribute('role','alert');
  const c=row(form);
  const save=add('button','Turn on',c,'fw-btn primary');save.type='submit';
  form.addEventListener('submit',async e=>{
   e.preventDefault();save.disabled=true;status.className='fw-copy';status.textContent='Setting up the check…';
   try{
    await privatePost({Action:'alerts',ID:state.ID,Version:state.Version,URL:url.value.trim(),Heal:heal.checked});
    const sent=!!url.value;url.value='';
    if(sent){status.textContent='Sending a test message…';await change('test');}
    modal.close();notice(sent?'Verified monitoring. A test message is on its way.':'Verified monitoring. The server now checks the app every minute.');
    ctx.actionState(await api('state',{ID:state.ID}));await after?.();
   }catch(err){status.className='fw-copy error';status.textContent=err.message;}finally{save.disabled=false;}
  });
 }
 // The same image moves on when the server stays the same. On another server
 // the same commit is built again there.
 function promote(){
  const state=get(),from=state.Release.Environment,body=dialog('Add an environment');
  text(body,isCloud(state.Release)?'Deploy this commit to another environment. It gets its own stack, settings and secret values.':'Send the version that is live in '+from+' to another environment. It gets its own settings, secret values, database and address.');
  const cloud=isCloud(state.Release);
  const form=add('form','',body,'fw-form');
  const names=['production','staging','dev'].filter(n=>n!==from&&!(state.Places||[]).some(p=>p.Environment===n));
  const env=field(form,'Environment name',names[0]||'');env.pattern='[a-z][a-z0-9\\-]{0,31}';env.required=true;
  const where=field(form,'Server','',[['','The same server as '+from]]);
  if(cloud)where.parentElement.hidden=true;
  else void ctx.servers.list().then(list=>{for(const s of list)if(s.Scope!==state.Target?.sshScope){const o=new Option(s.User+'@'+s.Host,s.Scope);o.server=s;where.add(o);}}).catch(()=>{});
  const note=small(form,'');
  const explain=()=>{note.textContent=cloud?'Uses the same AWS account and region. Change the target afterwards to use another account.':where.value?'Drydock builds the same commit on that server, then rehearses it there.':'Nothing is rebuilt. The exact tested image is rehearsed again, then released.';};
  where.addEventListener('change',explain);explain();
  const status=text(form,'','error');status.setAttribute('role','alert');
  const save=add('button','Continue',form,'fw-btn primary');save.type='submit';
  form.addEventListener('submit',async e=>{
   e.preventDefault();save.disabled=true;
   try{
    const server=where.selectedOptions[0]?.server;
    if(server){
     status.className='fw-copy';status.textContent='Checking '+server.User+'@'+server.Host+'…';
     await act('environment',{Kind:env.value.trim()});
     await ctx.useTarget({target:server.Target,sshScope:server.Scope,sshAuth:server.Auth});
     modal.close();
    }else{await act(cloud?'environment':'promote',{Kind:env.value.trim()});modal.close();await proceed();}
   }catch(err){status.className='fw-copy error';status.textContent=err.message;}finally{save.disabled=false;}
  });
 }
 // Shown once a project lives in more than one place.
 function environments(parent){
  const state=get(),places=state?.Places||[];
  const here=state?.Config.Environment;
  if(!places.length||places.length===1&&places[0].Environment===here&&places[0].Release.Target===(state.Release?.Target))return;
  const line=row(parent,'fs-places');line.setAttribute('role','group');line.setAttribute('aria-label','Environments');
  const current=places.some(p=>p.Environment===here&&p.Release.Target===state.Release?.Target);
  for(const p of places){
   const on=current&&p.Environment===here&&p.Release.Target===state.Release?.Target;
   const b=button(line,p.Environment,on?()=>{}:async()=>{last=null;await act('environment',{Kind:p.Environment,Profile:p.Release.Target});},'plain fs-place');
   b.setAttribute('aria-pressed',String(on));b.disabled=!!state.Active;
   b.title=(p.Target?.target==='local'?'This computer':'Released '+serviceAge(p.Release.At)+' ago');
  }
  if(!current){const b=button(line,here+' · not released yet',()=>{},'plain fs-place');b.setAttribute('aria-pressed','true');}
 }
 // A desktop app, CLI or library has no server. Its result is a file.
 function download(main){
  const state=get();
  if(!state?.Artifacts?.length||state.Active)return;
  const card=add('section','',main,'fs-live');
  const head=row(card,'between');
  add('strong','Your build is ready',head);
  button(head,'Download',async()=>{
   const r=await fetch('/api/workflow/artifact?id='+encodeURIComponent(state.ID),{headers:{'X-Drydock-Conversation':'1'}});
   if(!r.ok)throw Error((await r.text()).trim());
   const url=URL.createObjectURL(await r.blob());
   const a=document.createElement('a');a.href=url;a.download=(state.App||'build')+'.tar.gz';a.click();
   setTimeout(()=>URL.revokeObjectURL(url),60000);
  },'primary');
  small(card,state.Artifacts.slice(0,6).join(' · ')+(state.Artifacts.length>6?' and '+(state.Artifacts.length-6)+' more':''));
  small(card,'Built on Linux in Docker. Mac and Windows installers, and code signing, need a build on that system.');
 }
 // The small card in the conversation. Details stay one click away.
 function strip(main){
  download(main);
  const state=get(),rel=state?.Release;
  if(!rel||state.Active&&state.Active!=='service')return;
  const card=add('section','',main,'fs-live');
  const head=row(card,'between');
  const name=row(head);
  const dot=add('span','',name,'fs-dot');
  const known=last&&lastID===state.ID?last:null;
  const [label,tone]=known?serviceSummary(known):[rel.Kind==='job'?'Finished':'Released','good'];
  dot.dataset.tone=tone;
  add('strong',projectName(state)+' · '+rel.Environment,name);
  small(name,known?label:rel.Kind==='job'?'ran '+serviceAge(rel.At)+' ago':'released '+serviceAge(rel.At)+' ago');
  const c=row(head);
  // The desktop window opens only HTTPS pages outside. A plain address opens
  // in Drydock's own view instead.
  if(/^https:\/\//.test(rel.Address)||!ctx.openApp&&/^http:\/\//.test(rel.Address)){const a=add('a','Open app ↗',c,'fw-btn primary');a.href=rel.Address;a.target='_blank';a.rel='noopener noreferrer';}
  else if(rel.HostPort&&ctx.openApp)button(c,'Open app',ctx.openApp,'primary');
  button(c,'Health and logs',()=>ctx.openStatus?ctx.openStatus():views.open('service'));
  if(rel.Kind!=='job'&&!rel.Watch&&rel.Kind!=='stack')button(c,'Set up alerts',()=>alerts());
  if(state.Status==='complete')button(c,/^(prod|live)/.test(rel.Environment)?'Add environment':'Promote',promote);
  if(rel.Address)small(card,rel.Address.startsWith('http')||isCloud(rel)?rel.Address:'Private · '+rel.Address);
 }
 async function view(body){
  const state=get(),rel=state?.Release;
  if(!rel){text(body,'Nothing has been released from this project yet.');return;}
  const loading=small(body,'Asking the server…');
  let v;
  try{await health.requireConnection();v=await read('status');}catch(err){loading.textContent=err.message;button(body,'Try again',()=>views.open('service'));return;}
  if(!body.isConnected)return;
  last=v;lastID=state.ID;loading.remove();
  const again=()=>views.open('service');
  const [label,tone]=serviceSummary(v);
  const head=row(body,'fs-head');
  const dot=add('span','',head,'fs-dot');dot.dataset.tone=tone;
  add('strong',label,head);
  small(head,v.State==='running'&&v.Started?'up '+serviceAge(v.Started):'');
  const facts=add('div','',body,'fs-facts');
  const fact=(k,val)=>{if(!val)return;const f=add('div','',facts);small(f,k);add('strong',val,f);};
  fact('Environment',rel.Environment);
  fact('Address',rel.Address);
  fact('Health check',v.Code?'HTTP '+v.Code:'');
  fact('Memory',v.Memory?.split(' / ')[0]);fact('CPU',v.CPU);
  if(!isCloud(rel))fact('Restarts',String(v.Restarts));
  for(const [k,val] of v.Facts||[])fact(k,val);
  fact('Uptime',v.Uptime);
  if(rel.Kind!=='stack')fact('Alerts',isCloud(rel)?v.Watch?'Alarm on':'Off':v.Watch?(v.Alerts?'On · '+v.Alerts:'Checks on, no messages'):'Off');
  if(v.Checks?.length){
   const chart=add('div','',body,'fs-checks');chart.setAttribute('role','img');
   const down=v.Checks.filter(c=>c.State!=='up').length;
   chart.setAttribute('aria-label','Last '+v.Checks.length+' checks, '+down+' failed');
   const top=Math.max(50,...v.Checks.map(c=>c.MS));
   for(const c of v.Checks){const bar=add('i','',chart);bar.dataset.state=c.State;bar.style.blockSize=(c.State==='up'?Math.max(12,c.MS/top*100):100)+'%';bar.title=new Date(c.At).toLocaleString()+' · '+c.State+' · '+c.Code+(c.MS?' · '+c.MS+' ms':'');}
   small(body,'Last '+v.Checks.length+' checks · bar height is response time');
  }
  const c=row(body);
  const cloud=isCloud(rel);
  if(v.State==='running'&&!cloud)button(c,'Restart',()=>ask('restart',again));
  if(['exited','created'].includes(v.State)&&rel.Kind!=='job')button(c,'Start',()=>ask('start',again),'primary');
  if(v.HasPrevious)button(c,'Roll back',()=>ask('rollback',again));
  if(rel.Kind!=='job'&&rel.Kind!=='stack')button(c,v.Watch?'Change alerts':'Set up alerts',()=>alerts(again));
  if(v.Watch&&!cloud)button(c,'Stop checks',()=>ask('unwatch',again),'plain');
  if(v.State==='running'&&rel.Kind!=='job'&&!cloud)button(c,'Stop app',()=>ask('stop',again),'plain');
  button(c,'Remove',()=>ask('remove',()=>views.close()),'plain danger');
  const logs=add('div','',body,'fw-card-content');
  const bar=row(logs,'between');small(bar,'App log');
  const refresh=button(bar,'Refresh',()=>load(),'plain');
  const out=add('pre','Loading…',logs,'fw-preview ft-log');out.tabIndex=0;out.setAttribute('aria-label','App log');
  async function load(){
   try{const l=await read('logs');out.textContent=l.Log?.split('\n').map(x=>x.replace(/^(\d{4}-\d\d-\d\d)T(\d\d:\d\d:\d\d)\.\d+Z /,'$2 ')).join('\n')||l.Detail;out.scrollTop=out.scrollHeight;}
   catch(err){out.textContent=err.message;}
  }
  await load();
  button(logs,'Ask about this log',()=>ctx.send('Look at the state of the running app and tell me if anything needs attention.'),'plain');
  void refresh;
 }
 return {strip,view,alerts,promote,ask,environments,read,remember(v){last=v;lastID=get()?.ID||'';}};
}
if(typeof module!=='undefined')module.exports={serviceSummary,serviceAge};
