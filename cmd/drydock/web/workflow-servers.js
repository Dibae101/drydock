'use strict';

// Pick a machine that already works, or connect a new one with one short form.

const sshHostPattern=/^(?:\d{1,3}(?:\.\d{1,3}){3}|[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+|\[?[0-9a-f:]{3,39}\]?)$/i;
// Understands "ssh -i key.pem -p 22 ubuntu@host", "ubuntu@host" and sentences
// such as "server 203.0.113.4 user ubuntu key ~/Downloads/a.pem".
function sshDetails(message){
 const text=message.trim();
 const out={host:'',user:'',port:0,key:''};
 const key=text.match(/(?:"((?:~|\/)[^"\n]+)"|'((?:~|\/)[^'\n]+)'|((?:~|\/)(?:\\ |[^\s"'])+))/);
 if(key)out.key=(key[1]||key[2]||key[3]).replaceAll('\\ ',' ').replace(/[.,;]$/,'');
 const rest=key?text.replace(key[0],' '):text;
 const at=rest.match(/(?:^|[\s<("'])([a-z_][a-z0-9_.-]{0,63})@([a-z0-9.\-:[\]]+)/i);
 if(at&&sshHostPattern.test(at[2].replace(/[.:]$/,''))){out.user=at[1];out.host=at[2].replace(/[.:]$/,'').replace(/^\[|\]$/g,'');}
 if(!out.host)out.host=rest.split(/[\s,;()"']+/).map(w=>w.replace(/[.:]$/,'')).find(w=>/^\d{1,3}(?:\.\d{1,3}){3}$/.test(w)||/\.compute(?:-\d+)?\.amazonaws\.com$|\.cloudapp\.azure\.com$/i.test(w))||rest.match(/\b(?:server|host|machine|vm)\s+(?:is\s+|at\s+)?([a-z0-9-]+(?:\.[a-z0-9-]+)+)/i)?.[1]||'';
 if(!out.user)out.user=rest.match(/\b(?:user(?:name)?|login)\s*(?:is|=|:)?\s*([a-z_][a-z0-9_.-]{0,63})\b/i)?.[1]||'';
 const port=rest.match(/(?:^|\s)-p\s*(\d{1,5})\b|\bport\s*(?:is|=|:)?\s*(\d{1,5})\b/i);
 out.port=Number(port?.[1]||port?.[2]||0);
 const asks=/\b(?:ssh|server|host|machine|vm|ec2|pem|key)\b/i.test(rest)||!!at&&rest.trim()===at[0].trim();
 return out.host&&asks&&!/https?:\/\//i.test(rest)&&!/\.git\b/.test(rest)?out:null;
}
const fingerprintHelp={
 server:'Your provider’s console or your administrator can show it. On the server itself, run: ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub',
 aws:'In the EC2 console choose the instance, then Actions, Monitor and troubleshoot, Get system log. Look for “SSH HOST KEY FINGERPRINTS”.',
 azure:'In the Azure portal open the VM, choose Run command, and run: ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub'
};
const serverName=s=>s.User+'@'+(s.Host.includes(':')?'['+s.Host+']':s.Host)+(s.Port===22?'':':'+s.Port);

function createWorkflowServers(ctx){
 const {row,button,title,text,small,group,dialog,modal,views,notice,get}=ctx;
 async function list(){
  const r=await fetch('/api/ssh/servers',{headers:{'X-Drydock-Workspace':'ssh-profile'},cache:'no-store'});
  if(!r.ok)throw Error((await r.text()).trim());
  return (await r.json()).Servers;
 }
 async function use(server,status){
  if(status)status.textContent='Checking '+serverName(server)+'…';
  await ctx.useTarget({target:server.Target,sshScope:server.Scope,sshAuth:server.Auth});
 }
 // Used both in the conversation and in the "Change target" dialog.
 function choices(parent,done=()=>{}){
  const state=get();
  const list_=add('div','',parent,'fs-servers');
  const status=text(parent,'','');status.setAttribute('role','status');status.hidden=true;
  const busy=async(b,work)=>{
   for(const x of parent.querySelectorAll('button'))x.disabled=true;
   status.hidden=false;status.className='fw-copy';
   try{await work();done();}
   catch(err){status.className='fw-copy error';status.textContent=err.message;}
   finally{for(const x of parent.querySelectorAll('button'))x.disabled=false;}
  };
  const saved=add('div','',list_,'fs-saved');
  void list().then(servers=>{
   for(const s of servers){
    const current=state?.Target?.sshScope===s.Scope;
    const line=row(saved,'fs-server');
    const icon=add('span','',line,'fs-icon');workflowIcon(icon,'ssh');
    const label=add('div','',line);
    add('strong',serverName(s),label);
    small(label,current?'Used by this project':({aws:'AWS',azure:'Azure'})[s.Target]||'Linux server');
    const b=button(line,current?'Check again':'Use this server',()=>busy(b,()=>use(s,status)),servers.length===1||current?'primary':'');
   }
  }).catch(()=>{});
  if(state?.Target?.target==='aws-account')small(saved,'Now using AWS account '+state.Target.account+' in '+state.Target.region+'.');
  const more=row(parent);
  button(more,'Connect a server',()=>connect(),'');
  if(!state?.Config.Warehouse){const b=button(more,'Use this computer',()=>busy(b,()=>{status.textContent='Checking this computer…';return ctx.connectLocal();}));}
  if(!state?.Config.Warehouse)button(more,'AWS Lambda or CloudFormation',()=>account(),'');
 }
 // Uses the sign-ins the AWS CLI already has. No key or token is entered here.
 async function account(){
  const body=dialog('Deploy to your AWS account');
  text(body,'For Lambda functions, serverless apps and CloudFormation templates. Drydock uses a sign-in from the AWS CLI on this computer and shows every change before it happens.');
  const wait=small(body,'Looking for AWS profiles…');
  let data;
  try{
   const r=await fetch('/api/cloud/aws/accounts',{headers:{'X-Drydock-Conversation':'1'},cache:'no-store'});
   if(!r.ok)throw Error((await r.text()).trim());
   data=await r.json();
  }catch(err){wait.textContent=err.message;return;}
  if(!body.isConnected)return;
  wait.remove();
  if(!data.CLI||!data.Profiles.length){
   const steps=add('ol','',body,'ft-steps');
   if(!data.CLI){
    const li=add('li','',steps);
    const a=add('a','Install the AWS CLI version 2 ↗',li);a.href='https://docs.aws.amazon.com/cli/latest/userguide/getting-started-install.html';a.target='_blank';a.rel='noopener noreferrer';
   }
   add('li','In Terminal, run: aws configure sso',steps);
   add('li','Give the profile a name you will recognise, such as my-app-staging.',steps);
   add('li','Come back here and choose Look again.',steps);
   small(body,'No IAM Identity Center? A profile that assumes an IAM role works too. A role with only the access it needs is safer than a permanent key.');
   button(row(body),'Look again',account,'primary');
   return;
  }
  const form=add('form','',body,'fw-form');
  const grid=add('div','',form,'fw-grid');
  const wrap=(name,el)=>{const w=add('label','',grid,'fw-field');add('span',name,w);w.append(el);return el;};
  const profile=wrap('AWS profile',document.createElement('select'));
  const kinds={sso:'',role:' · IAM role',key:' · permanent key'};
  for(const p of data.Profiles)profile.add(new Option(p.Name+kinds[p.Kind],p.Name));
  const region=wrap('Region',document.createElement('input'));region.placeholder='us-east-1';region.required=true;region.autocomplete='off';region.pattern='[a-z]{2}(-[a-z]+)+-[0-9]{1,2}';
  const chosen=()=>data.Profiles.find(p=>p.Name===profile.value);
  const old=get()?.Target;
  if(old?.target==='aws-account'&&data.Profiles.some(p=>p.Name===old.awsProfile))profile.value=old.awsProfile;
  const paint=()=>{region.value=(old?.awsProfile===profile.value&&old.region)||chosen().Region||region.value;};
  profile.addEventListener('change',paint);paint();
  const status=text(form,'','');status.setAttribute('role','status');status.hidden=true;
  const controls=row(form);
  const save=add('button','Use this account',controls,'fw-btn primary');save.type='submit';
  const login=button(controls,'Sign in to AWS',async()=>{
   status.hidden=false;status.className='fw-copy';status.textContent='Finish signing in on the AWS page that opened in your browser…';
   await localPost('/api/cloud/aws/login',{Profile:profile.value});
   form.requestSubmit();
  });
  const failed=err=>{status.hidden=false;status.className='fw-copy error';status.textContent=err.message;login.hidden=chosen().Kind!=='sso'||!/sign-in expired/i.test(err.message);};
  login.hidden=true;
  small(form,'Drydock only works on stacks it names, starting with dd-. The exact permissions it needs are in Files after you choose an account.');
  form.addEventListener('submit',async e=>{
   e.preventDefault();save.disabled=true;status.hidden=false;status.className='fw-copy';status.textContent='Checking who this profile is…';
   try{await ctx.useTarget({target:'aws-account',sshScope:profile.value,sshAuth:region.value.trim()});modal.close();}
   catch(err){failed(err);}finally{save.disabled=false;}
  });
 }
 function connect(prefill={}){
  const body=dialog('Connect a server');
  text(body,'Drydock signs in with your SSH key. The key file stays on this computer.');
  const form=add('form','',body,'fw-form');
  const field=(label,value,placeholder)=>{
   const wrap=add('label','',form,'fw-field');add('span',label,wrap);
   const input=add('input','',wrap);input.value=value||'';input.placeholder=placeholder||'';input.autocomplete='off';input.spellcheck=false;return input;
  };
  const host=field('Server address',prefill.host,'203.0.113.10 or app.example.com');host.required=true;
  const user=field('Username',prefill.user,'ubuntu');user.required=true;
  const key=field('Key file on this computer',prefill.key,'~/Downloads/server.pem');
  // The desktop app can read a chosen file's path. A browser can't.
  if(window.drydockKeyFiles?.available){
   const area=key.parentElement;area.dataset.sshKeyDrop='';key.dataset.sshKeyPath='';
   const pick=add('input','',area,'fs-key-pick');pick.type='file';pick.dataset.sshKeyPicker='';pick.setAttribute('aria-label','Choose the key file');
   const note=small(area,'Choose the file, drop it here, or type its path.');note.dataset.sshKeyNote='';
  }
  const more=group(form,'More options',!!prefill.port&&prefill.port!==22);
  const grid=add('div','',more,'fw-grid');
  const portWrap=add('label','',grid,'fw-field');add('span','SSH port',portWrap);
  const port=add('input','',portWrap);port.type='number';port.min=1;port.max=65535;port.value=prefill.port||22;
  const whereWrap=add('label','',grid,'fw-field');add('span','Hosted on',whereWrap);
  const where=add('select','',whereWrap);
  for(const [v,t] of [['server','Any provider or my own machine'],['aws','AWS EC2'],['azure','Azure']])where.add(new Option(t,v));
  where.value=prefill.target||(/amazonaws\.com$/i.test(prefill.host||'')?'aws':'server');
  const agentWrap=add('label','',more,'fw-check');
  const agent=add('input','',agentWrap);agent.type='checkbox';add('span','Use the key loaded in my SSH agent instead of a file',agentWrap);
  agent.addEventListener('change',()=>{key.disabled=agent.checked;});
  // A whole command pasted into the address box fills the rest of the form.
  host.addEventListener('change',()=>{
   const d=sshDetails(host.value.includes('@')||/\s/.test(host.value)?'ssh '+host.value:'');
   if(!d)return;
   host.value=d.host;if(d.user)user.value=d.user;if(d.port)port.value=d.port;if(d.key)key.value=d.key;
  });
  const result=add('div','',form,'fs-verify');result.setAttribute('role','status');
  const controls=row(form);
  const next=add('button','Check server',controls,'fw-btn primary');next.type='submit';
  small(form,'Drydock reads the server’s identity first. It signs in only after you confirm it.');
  const fail=message=>{result.replaceChildren();text(result,message,'error');};
  let checked=null;
  form.addEventListener('input',()=>{if(checked){checked=null;result.replaceChildren();next.textContent='Check server';}});
  form.addEventListener('submit',async e=>{
   e.preventDefault();
   if(!agent.checked&&!key.value.trim()){fail('Enter the path to your key file, or choose to use your SSH agent.');key.focus();return;}
   next.disabled=true;
   const address={Host:host.value.trim(),Port:Number(port.value)};
   try{
    if(!checked){
     next.textContent='Checking…';result.replaceChildren();
     const {Keys}=await localPost('/api/ssh/host',address);
     const k=checked=Keys[0];
     const box=add('div','',result,'ft-note');
     if(k.Known)text(box,'This is a server your computer already trusts.');
     else{
      add('strong','Is this your server?',box);
      add('code',k.Fingerprint,box,'fs-print');
      text(box,'Compare this fingerprint with the real one before you continue. '+fingerprintHelp[where.value]);
      small(box,'If you can’t check it now, you are trusting the network between you and the server, the same as answering “yes” to ssh.');
     }
     next.textContent=k.Known?'Connect':'It matches, connect';next.focus();
     return;
    }
    next.textContent='Signing in…';
    const r=await localPost('/api/ssh/profile',{Target:where.value,...address,User:user.value.trim(),Key:agent.checked?'':key.value.trim(),Agent:agent.checked,Fingerprint:checked.Fingerprint,Replace:true});
    const server={Target:where.value,...address,User:user.value.trim(),Scope:r.Scope,Auth:agent.checked?'agent':'key'};
    next.textContent='Checking what is installed…';
    await use(server);
    modal.close();
    notice('Verified and connected '+serverName(server)+'.');
   }catch(err){const kept=checked;fail(err.message);checked=null;next.textContent='Check server';void kept;}
   finally{next.disabled=false;}
  });
  (host.value?(user.value?key:user):host).focus();
 }
 return {choices,connect,list,account};
}
if(typeof module!=='undefined')module.exports={sshDetails};
