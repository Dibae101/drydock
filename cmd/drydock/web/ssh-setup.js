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
 let testing=false;
 const guides={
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
  authNote.textContent=mode==='agent'?'Use a key already loaded in your local SSH agent. Its matching public key must be authorized on the server. No key file is uploaded.':
   mode==='key'?'An OpenSSH private key works even if it does not end in .pem. Use its path only in Terminal. For a passphrase-protected key, load it into your agent and choose SSH agent.':
   'If you don’t have an authorized public key, ask your admin to add one or use your provider’s approved console access.';
  providerHelp.hidden=!noCredential;providerHelp.replaceChildren();
  if(noCredential){
   add('p','These provider options can get you into an eligible VM without your own PEM. They are manual access paths; they do not connect the VM to Drydock. For Drydock, return here when you have authorized SSH access from this computer.',providerHelp);
   const links=add('ul','',providerHelp);
   const [first,firstURL,second,secondURL]=guides[platform.value];
   link(first,firstURL,add('li','',links));link(second,secondURL,add('li','',links));
  }
 }
 function select(id){if(guides[id])platform.value=id;inputsChanged();}
 document.querySelectorAll('[data-cloud-provider]').forEach(b=>b.addEventListener('click',()=>{
  if(guides[b.dataset.cloudProvider])select(b.dataset.cloudProvider);
 }));
 document.addEventListener('drydock:open-ssh-setup',({detail})=>{
  document.dispatchEvent(new CustomEvent('drydock:panel',{detail:'cloud'}));
  const button=document.querySelector('[data-cloud-provider="'+(detail==='azure'?'azure':'aws')+'"]');
  button?.click();box.open=true;host.disabled?auth.focus():host.focus();
  box.scrollIntoView({block:'nearest'});
 });
 form.addEventListener('input',inputsChanged);
 form.addEventListener('submit',event=>{
  event.preventDefault();
  if(testing||auth.value==='provider'||!form.reportValidity()) return;
  const destination=host.value.trim(), login=user.value.trim(), number=Number(port.value), target=platform.value;
  const safeDNS=destination.length<=253&&destination.replace(/\.$/,'').split('.').every(x=>/^[a-z\d](?:[a-z\d-]{0,61}[a-z\d])?$/i.test(x));
  const safeIP6=destination.includes(':')&&/^[a-f\d:.]+$/i.test(destination);
  result.replaceChildren();reopen.hidden=false;openGuide();
  if((!safeDNS&&!safeIP6)||!/^[a-z_][a-z\d_.-]{0,63}$/i.test(login)||!Number.isInteger(number)||number<1||number>65535){
   add('p','Enter only the server DNS name or IP, its SSH username, and the port. Don’t paste a full SSH command or any credentials.',result);return;
  }
  const osOptions=[['darwin','macOS'],['linux','Linux'],['windows','Windows']];
  let clientOS=/windows/i.test(navigator.userAgent)?'windows':/macintosh/i.test(navigator.userAgent)?'darwin':'linux';
  let workspaceOS='';
  const platforms=add('div','',result,'suggested-targets ssh-client-platforms');
  platforms.setAttribute('role','group');platforms.setAttribute('aria-label','Computer running the SSH client');
  add('strong','Where will you run SSH?',platforms);
  const panels=add('div','',result);
  const buttons=osOptions.map(([id,name])=>{
   const button=add('button',name,platforms,'rail-action');
   button.type='button';
   button.addEventListener('click',()=>{if(!testing){clientOS=id;renderClientGuide();}});
   return [id,button];
  });
  const agent=auth.value==='agent';
  function renderClientGuide(){
   if(testing)return;
   for(const [id,button] of buttons)button.setAttribute('aria-pressed',String(id===clientOS));
   panels.replaceChildren();
   const windows=clientOS==='windows',mac=clientOS==='darwin';
   add('p',windows?'Run these commands on your Windows computer in PowerShell, not on the remote server.':'Run these commands in Terminal on this '+(mac?'Mac':'Linux computer')+', not on the remote server.',panels);
   const list=add('ol','',panels,'ssh-steps');
   function step(title,note,command){
    const row=add('li','',list);add('strong',title,row);add('p',note,row);
    if(command)appendCodeBlock(row,command,windows?'PowerShell on this computer':'Terminal on this computer',false);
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
   }else if(workspaceOS&&clientOS!==workspaceOS){
    step('Save from the computer running Drydock','The SSH guide you selected does not match the computer running this Drydock instance. Switch to that computer’s tab to save a profile there.');
   }else{
    const last=step('Verify and save in Drydock','This checks that Drydock itself can reach the same Linux server using the trusted fingerprint and selected credential. It saves the settings locally, then reads server basics. Nothing is installed or changed on the server.');
    let path;
    if(!agent){
     const label=add('label','Absolute key path on this computer',last,'ssh-local-path');
     path=add('input','',label);path.type='text';path.placeholder='/full/path/to/my-server.pem';path.autocomplete='off';path.spellcheck=false;path.maxLength=4096;
     add('p','Enter the path only, without shell quotes. The key itself is not uploaded.',last,'muted');
    }
    const opt=add('label','',last,'approval-check');
    const replace=add('input','',opt);replace.type='checkbox';
    opt.append('Replace an existing '+targetNames[target]+' profile (only if you intend to switch servers)');
    const test=add('button','Verify and save connection',last,'rail-action');test.type='button';
    const status=add('p','',last,'muted');status.setAttribute('role','status');
    test.addEventListener('click',async()=>{
     if(testing||project.pending)return;
     const key=path?.value.trim()||'';
     if(!agent&&!key){status.textContent='Enter the absolute path to your local key.';path.focus();return;}
     testing=true;test.disabled=true;status.textContent='Checking the trusted SSH connection…';
     try{
      const profile=await localPost('/api/ssh/profile',{target,host:destination,user:login,port:number,key,agent,replace:replace.checked});
      await loadDraftProfiles();
      const report=await checkTarget(target,{quiet:true,profile:profile.Scope,auth:agent?'agent':'key'});
      status.textContent=report?.reachable?'Profile saved. Connection verified · '+report.os+' / '+report.architecture+'.':
       'Profile saved after strict SSH verification. The separate capacity check did not complete.';
      if(report?.reachable){
       const next=add('button','Continue in chat',last,'rail-action');next.type='button';
       next.addEventListener('click',()=>{guide.close();document.dispatchEvent(new Event('drydock:continue-deployment'));},{once:true});
      }
     }catch(error){status.textContent=error.message||'Drydock couldn’t verify this connection.';}
     finally{testing=false;test.disabled=false;}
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

 });
 inputsChanged();
}
