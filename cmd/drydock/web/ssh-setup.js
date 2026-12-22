'use strict';
function showSSHKeyLoadingGuide(parent){
 const choices=add('div','',parent,'ssh-key-paths');
 const drag=add('details','',choices);
 drag.open=true;
 add('summary','Drag the key from Finder',drag);
 const instruction=add('p','In Mac Terminal, type ',drag);
 add('code','ssh-add',instruction);
 instruction.append(' followed by a space. Drag your existing PEM file from Finder into Terminal, then press Return.');
 const folder=add('details','',choices);
 add('summary','Terminal is already in the key’s folder',folder);
 add('p','If you aren’t there yet, type cd and a space, drag the folder into Terminal, and press Return.',folder);
 add('p','Then use your actual PEM filename. For example, if it’s named my-server.pem:',folder);
 add('code','ssh-add "./my-server.pem"',add('pre','',folder));
 add('p','The quotes also work if the filename contains spaces.',folder,'muted');
}
{
 const box=document.getElementById('ssh-setup');
 const form=document.getElementById('ssh-setup-form');
 const platform=document.getElementById('ssh-platform');
 const host=document.getElementById('ssh-host');
 const user=document.getElementById('ssh-user');
 const port=document.getElementById('ssh-port');
 const auth=document.getElementById('ssh-auth');
 const authNote=document.getElementById('ssh-auth-note');
 const result=document.getElementById('ssh-setup-steps');
 const guide=document.getElementById('ssh-guide-document');
 const reopen=document.getElementById('ssh-guide-reopen');
 const dismiss=document.getElementById('ssh-document-close');
 function openGuide(){if(!guide.open)guide.showModal();dismiss.focus();}
 reopen.addEventListener('click',openGuide);
 dismiss.addEventListener('click',()=>guide.close());
 guide.addEventListener('close',()=>{if(!reopen.hidden&&document.getElementById('setup-panel').hidden)reopen.focus();});
 const providerHelp=document.getElementById('ssh-provider-help');
 const generate=document.getElementById('ssh-generate');
 const savedCard=document.getElementById('ssh-saved-profile');
 const forgetDialog=document.getElementById('ssh-forget-dialog');
 const forgetConfirm=document.getElementById('ssh-forget-confirm');
 const forgetError=document.getElementById('ssh-forget-error');
 let forgetSelection=null;
 function offerForget(target,profile){
  if(forgetDialog.open||testing||checkingTarget||project.pending)return;
  forgetSelection={target,profile};
  document.getElementById('ssh-forget-note').textContent='Remove '+profile.User+'@'+profile.Host+' from Drydock. SSH keys, trusted host records, and the server are not changed.';
  forgetError.hidden=true;forgetConfirm.disabled=false;forgetDialog.showModal();
 }
 forgetConfirm.addEventListener('click',async()=>{
  const entry=forgetSelection;
  if(!entry||!forgetDialog.open||forgetConfirm.disabled||testing||checkingTarget||project.pending)return;
  forgetConfirm.disabled=true;
  try{
   const result=await localPost('/api/ssh/profile/forget',{target:entry.target,revision:entry.profile.Revision});
   if(!result.Removed)throw Error('The profile was not removed.');
   ++profileSequence;
   savedProfiles.delete(entry.target);savedViews.delete(entry.target);profileStatus.delete(entry.target);
   document.dispatchEvent(new CustomEvent('drydock:ssh-profile-forgotten',{detail:entry}));
   if(project.target===entry.target)showWaterfall(entry.target,{reachable:false,gaps:['The saved SSH profile was removed. Verify a new profile to reconnect.']});
   await loadDraftProfiles();
   forgetDialog.close();newProfile.open=true;renderSavedProfile(entry.target);
   showMessage(thread,'assistant','Saved SSH profile removed. The server and SSH keys were not changed.');
  }catch(error){forgetError.textContent=error.message||'Could not remove this saved profile.';forgetError.hidden=false;}
  finally{forgetConfirm.disabled=false;}
 });
 const newProfile=document.getElementById('ssh-new-profile');
 const newLabel=document.getElementById('ssh-new-profile-label');
 const loadedProfiles=new Set();
 let chatGuide=null;
 let testing=false,profileSequence=0;
 let savedProfiles=new Map(), profileStatus=new Map(), savedViews=new Map();
 const savedStatus=document.createElement('p');
 savedStatus.id='ssh-saved-profile-status';savedStatus.setAttribute('role','status');
 function action(parent,label,run){
  const button=add('button',label,parent,'rail-action');button.type='button';
  button.addEventListener('click',run);return button;
 }
 function draftMatches(profile){
  return savedSSHMatchesDraft(profile,{host:host.value.trim(),user:user.value.trim(),port:Number(port.value)})&&profile.Auth===auth.value;
 }
 function updateNext(){
  generate.textContent=draftMatches(savedProfiles.get(platform.value))?'Check this connection':'Next: verify connection';
 }
 function renderSavedProfile(target){
  if(platform.value!==target)return;
  const profile=savedProfiles.get(target),status=profileStatus.get(target);
  savedCard.hidden=!profile&&!status;
  savedCard.replaceChildren();
  newLabel.textContent=profile?.Saved?'Replace saved profile':'Set up a server';
  updateNext();
  if(!profile&&!status)return;
  const verified=!!(profile?.Saved&&savedViews.get(target)?.Scope===profile.Scope&&project.target===target&&project.probe?.reachable&&!project.pending);
  savedCard.dataset.connected=String(verified);
  if(profile?.Saved){
   const head=add('div','',savedCard,'ssh-saved-head');
   add('strong','Saved profile',head);
   if(verified)add('span','✓ Connected',head,'ssh-connected-badge');
   const address=profile.Host.includes(':')?'['+profile.Host+']':profile.Host;
   add('p',profile.User+'@'+address+':'+profile.Port,savedCard,'ssh-profile-destination');
   const controls=add('div','',savedCard,'ssh-saved-actions');
   const check=action(controls,verified?'Recheck connection':'Check saved connection',()=>runConnection(target,profile));
   check.classList.add('cloud-primary');
   check.disabled=testing||checkingTarget||project.pending;
   if(profile.CanForget){
    const forget=action(controls,'Forget profile',()=>offerForget(target,profile));
    forget.classList.add('ssh-forget-profile');forget.disabled=check.disabled;
   }
   if(verified){
    action(controls,'Back to Chat',()=>{guide.close();document.dispatchEvent(new Event('drydock:close-sidebar'));selectWorkspaceTab('chat');});
    const details=add('details','',savedCard,'ssh-profile-details');
    add('summary','Connection details',details);
    add('p',profile.Auth==='agent'?'Sign-in: local SSH agent':'Sign-in: local key file',details,'muted');
    savedStatus.textContent=status||'The saved profile is verified.';
    details.append(savedStatus);
    return;
   }
  }
  savedStatus.textContent=status||'Not checked in this session.';
  savedCard.append(savedStatus);
 }
 async function refreshSavedProfile(target){
  const sequence=++profileSequence;
  try{
   const r=await fetch('/api/ssh/profile?target='+encodeURIComponent(target),{
    headers:{'X-Drydock-Workspace':'ssh-profile'},cache:'no-store'
   });
   if(!r.ok)throw Error('Could not read the saved profile.');
   const profile=await r.json();
   if(sequence!==profileSequence)return;
   const previous=savedProfiles.get(target);
   if(previous?.Scope!==profile.Scope||previous?.Auth!==profile.Auth){
    savedViews.delete(target);profileStatus.delete(target);
   }
   if(profile.Saved)savedProfiles.set(target,profile);
   else savedProfiles.delete(target);
   if(!loadedProfiles.has(target)&&!profile.Saved)newProfile.open=true;
   loadedProfiles.add(target);
   renderSavedProfile(target);
  }catch(_){
   if(sequence!==profileSequence)return;
   savedProfiles.delete(target);savedViews.delete(target);
   profileStatus.set(target,'Could not read the saved profile. Reopen SSH setup to retry.');
   renderSavedProfile(target);
  }
 }
 async function runConnection(target,saved,status=null,save=null,trigger=null,inline=false){
  if(testing||checkingTarget||project.pending||(!saved?.Saved&&!save)){
   if(status)status.textContent=testing||checkingTarget||project.pending?'A connection check is already running. Try again when it finishes.':'No saved profile is available for this connection.';
   return;
  }
  const tell=message=>{
   profileStatus.set(target,message);
   if(status){
    status.classList.remove('ssh-connection-result');status.textContent=message;
    const badge=status.closest('.ssh-inline-guide')?.querySelector('.ssh-inline-state');
    if(badge){badge.textContent=message.startsWith('Checking')?'Checking…':'Not verified';delete badge.dataset.verified;}
   }
   renderSavedProfile(target);
  };
  testing=true;if(trigger)trigger.disabled=true;
  try{
   tell('Checking the trusted SSH connection…');
   let profile=saved;
   if(save){
    const response=await localPost('/api/ssh/profile',save);
    profile={Saved:true,Host:save.host,User:save.user,Port:save.port,Auth:save.agent?'agent':'key',Scope:response.Scope};
    ++profileSequence;
    savedViews.delete(target);savedProfiles.set(target,profile);
    await loadDraftProfiles();
    await refreshSavedProfile(target);
    profile=savedProfiles.get(target)||profile;
   }
   const report=await checkTarget(target,{quiet:true,profile:profile.Scope,auth:profile.Auth});
   if(!report?.reachable){
    savedViews.delete(target);
    const hint=report?.gaps?.[0]||'Readiness did not return a result. Check the saved connection again.';
    const text=save?'Profile saved and SSH verified, but readiness could not confirm the deployment target. ':'Saved profile not verified. ';
    tell(text+hint);
    return;
   }
   savedViews.set(target,profile);
   const verification='SSH login and trusted host key verified. '+report.os+' / '+report.architecture+'. '+
    (report.ready?'Capacity check passed.':'Capacity needs review in Server Status.')+' Nothing was installed.';
   tell(verification);
   if(status){
    status.classList.add('ssh-connection-result');
    status.textContent='✓ Connected. '+verification;
   }
   showMessage(thread,'assistant',(target==='server'?'Linux server':targetNames[target]+' Linux server')+' connected. This read-only check did not start a deployment.');
   if(inline&&status){
    const badge=status.closest('.ssh-inline-guide')?.querySelector('.ssh-inline-state');
    if(badge){badge.textContent='✓ Connected';badge.dataset.verified='true';}
   }
   await continueAfterTarget();
   if(status&&!inline){
    const back=action(status.parentElement,'Back to Chat',()=>{guide.close();document.dispatchEvent(new Event('drydock:close-sidebar'));selectWorkspaceTab('chat');});
    back.classList.add('ssh-back-to-chat');
   }
  }catch(error){tell(error.message||'Drydock couldn’t verify this connection.');}
  finally{testing=false;if(trigger)trigger.disabled=false;renderSavedProfile(target);}
 }
 const guides={
  server:[],
  aws:['AWS Session Manager','https://docs.aws.amazon.com/AWSEC2/latest/UserGuide/connect-with-systems-manager-session-manager.html','EC2 Instance Connect','https://docs.aws.amazon.com/AWSEC2/latest/UserGuide/connect-linux-inst-eic.html'],
  azure:['Azure Bastion','https://learn.microsoft.com/en-us/azure/bastion/bastion-connect-vm-ssh','Microsoft Entra sign-in through Bastion','https://learn.microsoft.com/en-us/azure/bastion/bastion-entra-id-authentication']
 };
 function link(label,url,parent){
  const a=add('a',label,parent);a.href=url;a.target='_blank';a.rel='noopener noreferrer';
 }
 function inputsChanged(){
  reopen.hidden=true;result.replaceChildren();
  const mode=auth.value, noCredential=mode==='provider';
  generate.hidden=noCredential;
  for(const input of [host,user,port])input.disabled=noCredential;
  authNote.textContent=mode==='agent'?'Use a key loaded in your local SSH agent.':
   mode==='key'?'Use the path to a private key on this computer.':'Ask your admin for SSH access.';
  updateNext();
  providerHelp.hidden=!noCredential;providerHelp.replaceChildren();
  if(noCredential){
   if(platform.value==='server'){
    add('p','Ask your server administrator to authorize your public key. If the host has an admin console, you can use it to get the SSH host fingerprint from a trusted source. Return here once you have key-based access. Never paste a private key into Chat.',providerHelp);
    return;
   }
   add('p','These provider options can get you into an eligible VM without your own PEM. They are manual access paths; they do not connect the VM to Drydock. For Drydock, return here when you have authorized SSH access from this computer.',providerHelp);
   const links=add('ul','',providerHelp);
   const [first,firstURL,second,secondURL]=guides[platform.value];
   link(first,firstURL,add('li','',links));link(second,secondURL,add('li','',links));
  }
 }
 function select(id){
  if(!Object.hasOwn(guides,id))return;
  const changed=platform.value!==id;
  platform.value=id;
  if(changed)newProfile.open=loadedProfiles.has(id)&&!savedProfiles.has(id);
  inputsChanged();renderSavedProfile(id);refreshSavedProfile(id);
 }
 document.addEventListener('drydock:open-ssh-setup',({detail})=>{
  document.dispatchEvent(new CustomEvent('drydock:panel',{detail:'cloud'}));
  const id=Object.hasOwn(guides,detail)?detail:'server';
  if(id==='server')select(id);
  else document.querySelector('[data-cloud-provider="'+id+'"]')?.click();
  box.open=true;(savedCard.querySelector('button')||(host.disabled?auth:host)).focus({preventScroll:true});
  box.scrollIntoView({block:'nearest'});
 });
 document.addEventListener('drydock:target',()=>renderSavedProfile(platform.value));
 document.addEventListener('drydock:workspace-ready',()=>renderSavedProfile(platform.value));
 // The card reflects only checks done in this session, not a prior connection.
 form.addEventListener('input',inputsChanged);
 platform.addEventListener('change',()=>{newProfile.open=loadedProfiles.has(platform.value)&&!savedProfiles.has(platform.value);select(platform.value);});
 box.addEventListener('toggle',()=>{if(box.open)refreshSavedProfile(platform.value);});
 form.addEventListener('submit',event=>{
  event.preventDefault();
  if(testing||auth.value==='provider'||!form.reportValidity()) return;
  const destination=host.value.trim(), login=user.value.trim(), number=Number(port.value), target=platform.value;
  const profile=savedProfiles.get(target);
  if(draftMatches(profile)){void runConnection(target,profile,null,null,generate);return;}
  result.replaceChildren();reopen.hidden=false;openGuide();
  if(!sshDraftHost(destination.replace(/\.$/,''))||!/^[a-z_][a-z\d_.-]{0,63}$/i.test(login)||!Number.isInteger(number)||number<1||number>65535){
   add('p','Enter only the server DNS name or IP, its SSH username, and the port. Don’t paste a full SSH command or any credentials.',result);return;
  }
  renderSteps(result,{destination,login,number,target,agent:auth.value==='agent'});
 });
 function renderSteps(result,{destination,login,number,target,agent,inline=false,client='',current=()=>true}){
  const osOptions=[['darwin','macOS'],['linux','Linux'],['windows','Windows']];
  let clientOS=client||(/windows/i.test(navigator.userAgent)?'windows':/macintosh/i.test(navigator.userAgent)?'darwin':'linux');
  let workspaceOS='';
  const platforms=add('div','',result,'suggested-targets ssh-client-platforms');
  platforms.setAttribute('role','group');platforms.setAttribute('aria-label','Computer running the SSH client');
  if(!client)add('strong','Where will you run SSH?',platforms);
  platforms.hidden=!!client;
  const panels=add('div','',result);
  const buttons=(client?[]:osOptions).map(([id,name])=>{
   const button=add('button',name,platforms,'rail-action');
   button.type='button';
   button.addEventListener('click',()=>{if(!testing){clientOS=id;renderClientGuide();}});
   return [id,button];
  });
  function renderClientGuide(){
   if(testing)return;
   for(const [id,button] of buttons)button.setAttribute('aria-pressed',String(id===clientOS));
   panels.replaceChildren();
   const windows=clientOS==='windows',mac=clientOS==='darwin';
   if(windows)add('p','Windows instructions use PowerShell. Choose macOS or Linux to save a profile from that computer.',panels);
   if(!inline)add('p',login+'@'+destination+' · port '+number,panels,'ssh-profile-destination');
   const list=add('ol','',panels,'ssh-steps');
   function step(title,note,command){
    const item=add('li','',list);
    const row=inline?item:add('details','',item,'ssh-step-disclosure');
    add(inline?'strong':'summary',title,row);add('p',note,row);
    if(command)appendCodeBlock(row,command,windows?'PowerShell on this computer':'Terminal on this computer',command.includes('StrictHostKeyChecking'));
    return row;
   }
   const first=step('Check the OpenSSH client','If ssh is not found, install or enable your operating system’s OpenSSH Client feature before continuing.','ssh -V');
   if(windows)link('Microsoft: install and use OpenSSH','https://learn.microsoft.com/en-us/windows-server/administration/openssh/openssh_install_firstuse',first);
   if(agent){
    const keyStep=step('Load your existing private key','The matching public key must already be authorized for this server. The private key stays on this computer.');
    if(mac)showSSHKeyLoadingGuide(keyStep);
    else{
     add('p',windows?'If the SSH agent service is stopped, follow Microsoft’s instructions. Then open PowerShell in the folder containing the key.':'Open Terminal in the key’s folder. If no agent is available to Drydock, use the local-key option or launch Drydock from the same session as your agent.',keyStep);
     if(windows)link('Microsoft: enable and use ssh-agent','https://learn.microsoft.com/en-us/windows-server/administration/openssh/openssh_keymanagement',keyStep);
     add('p','Use your actual filename in place of my-server.pem:',keyStep);
     add('code',windows?'ssh-add ".\\my-server.pem"':'ssh-add "./my-server.pem"',add('pre','',keyStep));
    }
    step('Confirm your agent lists the key','A fingerprint means a key is loaded. “The agent has no identities” means you need to load the key first.','ssh-add -l');
   }else step('Find the private key on this computer','Use its absolute path in the example below. Do not paste or upload the contents of the key.');
   const targetArgs=' -p '+number+' -l '+login+' -- '+destination;
   const authArgs=agent?' -o IdentityFile=none -o IdentitiesOnly=no':
    ' -o IdentitiesOnly=yes -o IdentityAgent=none -i '+(windows?'"C:\\path\\to\\my-server.pem"':'"/full/path/to/my-server.pem"');
   const common=' -o StrictHostKeyChecking=ask -o UpdateHostKeys=no -o ForwardAgent=no -o ForwardX11=no -o ClearAllForwardings=yes -o PasswordAuthentication=no -o KbdInteractiveAuthentication=no';
   const verify=windows?
    'New-Item -ItemType Directory -Force -Path "$HOME/.ssh" | Out-Null\n'+
    'ssh -F none -o GlobalKnownHostsFile=none -o UserKnownHostsFile=~/.ssh/drydock_known_hosts'+common+authArgs+targetArgs:
    'mkdir -p "$HOME/.ssh"\nssh -F /dev/null -o GlobalKnownHostsFile=/dev/null -o UserKnownHostsFile="$HOME/.ssh/drydock_known_hosts"'+common+authArgs+targetArgs;
   step('Verify the server’s host key','Get the expected fingerprint from your admin or trusted cloud console. Accept only if the displayed fingerprint matches. The Linux check should print Linux.',
    verify+' uname -s');
   if(windows){
    step('Checking a Windows server instead?','Manual check only, and only if OpenSSH Server is enabled. Drydock does not save profiles from the Windows guide or deploy to Windows servers.',
     verify+' cmd.exe /c ver');
   }else if(!canVerifyFromSSHGuide(clientOS,workspaceOS)){
    step('Save from the computer running Drydock','Automatic verification is available when Drydock itself runs on macOS or Linux. You can still use these instructions to check SSH manually.');
   }else{
    const last=document.createElement('section');
    last.className='ssh-inline-verify';
    panels.insertBefore(last,list);
    add('strong','Verify and save',last);
    add('p','Confirm the host fingerprint in the steps below first. Nothing is installed on the server.',last);
    let path;
    if(!agent){
     const label=add('label','Absolute key path on this computer',last,'ssh-local-path');
     path=add('input','',label);path.type='text';path.placeholder='/full/path/to/my-server.pem';path.autocomplete='off';path.spellcheck=false;path.maxLength=4096;
     add('p','Enter the path only, without shell quotes. The key itself is not uploaded.',last,'muted');
    }
    const saved=savedProfiles.get(target);
    const hasSaved=!!saved?.Saved;
    const status=add('p','',last,'muted');status.setAttribute('role','status');
    const options=last;
    const opt=add('label','',options,'ssh-replace-option');opt.hidden=!hasSaved;
    const replace=add('input','',opt);replace.type='checkbox';
    opt.append('Replace saved '+targetNames[target]+' profile');
    const test=add('button','Verify and save connection',options,'rail-action ssh-verify-action');test.type='button';
    test.addEventListener('click',async()=>{
     if(testing||project.pending)return;
     if(!current()){status.textContent='This setup is no longer active. Ask in Chat for a fresh connection guide.';return;}
     if(hasSaved&&!replace.checked){
      status.textContent='To save this different server, explicitly confirm replacement of the old profile.';replace.focus();return;
     }
     const key=path?.value.trim()||'';
     if(!agent&&!key){status.textContent='Enter the absolute path to your local key.';path.focus();return;}
     last.querySelector('.ssh-back-to-chat')?.remove();
     await runConnection(target,saved,status,{target,host:destination,user:login,port:number,key,agent,replace:hasSaved&&replace.checked},test,inline);
    });
   }
   const refs=add('p','',panels);
   link('OpenSSH host verification guide','https://man.openbsd.org/ssh_config',refs);
  }
  renderClientGuide();
  // Detect the hosting OS separately from the browser OS. Never silently change a guide already chosen.
  fetch('/api/workspace/platform',{cache:'no-store'}).then(r=>r.ok?r.json():null).then(info=>{
   if(info&&osOptions.some(([id])=>id===info.OS)&&panels.isConnected){workspaceOS=info.OS;if(workspaceOS!==clientOS)renderClientGuide();}
  }).catch(()=>{});

 }
 window.drydockSSHChat={
  prefill(target,draft){
   if(!Object.hasOwn(guides,target))return;
   platform.value=target;
   host.value=draft.host||'';user.value=draft.user||'';port.value=draft.port||22;
   auth.value='agent';newProfile.open=true;inputsChanged();renderSavedProfile(target);refreshSavedProfile(target);
  },
  show(parent,target,draft,current){
   chatGuide?.remove();chatGuide=add('section','',parent,'ssh-inline-guide');
   const surface=chatGuide;
   surface.setAttribute('aria-label','SSH setup in Chat');
   const header=add('header','',surface,'ssh-inline-header');
   const title=add('div','',header);
   add('h3','Connect to your server',title);
   add('code',draft.user+'@'+draft.host+' · port '+(draft.port||22),title,'ssh-inline-destination');
   add('span','Not verified',header,'ssh-inline-state');
   const savedArea=add('div','',surface,'ssh-inline-saved');
   const status=add('p','',surface,'ssh-inline-check-status');status.setAttribute('role','status');
   function renderSavedShortcut(){
    if(!surface.isConnected)return;
    savedArea.replaceChildren();
    const saved=savedProfiles.get(target);
    if(savedSSHMatchesDraft(saved,draft)){
     const check=action(savedArea,'Check saved connection',()=>{
      if(!current()||!savedSSHMatchesDraft(savedProfiles.get(target),draft)||savedProfiles.get(target)?.Scope!==saved.Scope){
       status.textContent='This connection draft or saved profile changed. Open the current SSH setup and try again.';return;
      }
      void runConnection(target,saved,status,null,check,true);
     });
    }else if(saved?.Saved){
     add('p','The saved profile is for a different address or login. It will not be checked or replaced automatically.',savedArea);
    }
   }
   const details=add('details','',surface,'ssh-inline-steps');
   add('summary','Use SSH',details);
   const controls=add('div','',details,'ssh-inline-selectors');
   const platformLabel=add('label','Terminal platform',controls);
   const client=add('select','',platformLabel);
   add('option','Choose a platform',client).value='';
   for(const [id,name] of [['darwin','macOS'],['linux','Linux'],['windows','Windows']])add('option',name,client).value=id;
   const authLabel=add('label','Sign-in method',controls);authLabel.hidden=true;
   const method=add('select','',authLabel);
   for(const [id,name] of [['agent','SSH agent'],['key','Local key file']])add('option',name,method).value=id;
   const steps=add('div','',details,'ssh-inline-content');
   function show(){
    if(testing)return;
    const selected=client.value;
    authLabel.hidden=!selected;
    steps.replaceChildren();
    if(!selected)return;
    auth.value=method.value;inputsChanged();
    renderSteps(steps,{destination:draft.host,login:draft.user,number:draft.port||22,target,agent:method.value==='agent',client:selected,inline:true,current});
   }
   function reveal(control,focus=false){
    if(!control)return;
    requestAnimationFrame(()=>{
     if(!details.open||!control.isConnected||!current())return;
     const transcript=surface.closest('#setup-thread');
     if(!transcript)return;
     const rail=transcript.getBoundingClientRect();
     const composer=document.getElementById('target-check')?.getBoundingClientRect();
     const boundary={top:Math.max(0,rail.top),bottom:Math.min(window.innerHeight,rail.bottom,composer?.top??Infinity)};
     if(focus)control.focus({preventScroll:true});
     const offset=chatRevealOffset(control.getBoundingClientRect(),boundary);
     if(offset)transcript.scrollTop+=offset;
    });
   }
   details.addEventListener('toggle',()=>{if(details.open&&!client.value)reveal(client,true);});
   client.addEventListener('change',()=>{
    details.open=true;show();reveal(authLabel.hidden?client:method);
   });
   method.addEventListener('change',()=>{details.open=true;show();reveal(method);});
   renderSavedShortcut();
   refreshSavedProfile(target).then(()=>{renderSavedShortcut();if(client.value)show();});
  },
  clear(){chatGuide?.remove();chatGuide=null;}
 };
 inputsChanged();
}
