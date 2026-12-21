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
  const list=add('ol','',result,'ssh-steps');
  function step(title, note, command){
   const row=add('li','',list);add('strong',title,row);add('p',note,row);
   if(command)appendCodeBlock(row,command,'Terminal on this computer',false);
   return row;
  }
  const agent=auth.value==='agent';
  if(agent){
   const keyStep=step('Load your existing key on this Mac','Use the key for this server from wherever you saved it. Nothing is uploaded. If the key is already loaded, skip to the next step.');
   showSSHKeyLoadingGuide(keyStep);
   const load=step('Confirm that the key loaded','Run this in the same Terminal. A fingerprint means a key is loaded. “The agent has no identities” means the list is empty: go back to step 1. The matching public key must be authorized for this server’s SSH username.','ssh-add -l');
   const help=add('button','The agent has no identities',load,'rail-action');
   help.type='button';help.dataset.helpFeature='ssh';help.dataset.helpQuestion='The agent has no identities.';
  }
  else step('Locate your key on this computer','Find your existing PEM in Finder. Replace the example path in both commands with the full path to that file, keeping the quotes if the path contains spaces. Use the path only in Mac Terminal, never the file contents.');
  const trust='"$HOME/.ssh/drydock_known_hosts"';
  const exampleKey='"/full/path/to/my-server.pem"';
  const command='ssh -F /dev/null -o StrictHostKeyChecking=ask -o GlobalKnownHostsFile=/dev/null -o UserKnownHostsFile='+trust+
   ' -o ForwardAgent=no -o ForwardX11=no -o PasswordAuthentication=no -o KbdInteractiveAuthentication=no'+
   (agent?' -o IdentityFile=none':' -o IdentitiesOnly=yes -o IdentityAgent=none -i '+exampleKey)+
   ' -p '+number+' -l '+login+' -- '+destination+' uname -s';
  step('Verify the server’s host key','Get the expected fingerprint from your admin or a trusted provider console first. When SSH prompts, accept only if it matches. If it differs, stop. A successful check prints Linux.',
   'mkdir -p "$HOME/.ssh"\n'+command);
  const save='go run ./cmd/drydock ssh-profile --target '+target+' --host '+destination+' --user '+login+' --port '+number+
   ' --known-hosts '+trust+(agent?' --agent':' --identity '+exampleKey);
  step('Verify and save the local profile','From the Drydock checkout, run this to verify Linux over strict SSH and save the connection settings locally. If the platform already has a profile, the command refuses to replace it unless you deliberately add --replace.',save);
  const last=step('Test from Drydock','After it says the profile was saved, click here. This checks the selected server and reads its basic capacity; it does not install or change anything.');
  const test=add('button','Test connection in Drydock',last,'rail-action');test.type='button';
  const status=add('p','',last,'muted');status.setAttribute('role','status');
  test.addEventListener('click',async()=>{
   if(testing||project.pending)return;
   testing=true;test.disabled=true;status.textContent='Testing the saved SSH connection…';
   try{
    const name=destination.toLowerCase();
    const hostKey=number===22?name:(name.includes(':')?'['+name+']':name)+':'+number;
    const material=new TextEncoder().encode([target,hostKey,login].join('\0'));
    const bytes=new Uint8Array(await crypto.subtle.digest('SHA-256',material));
    const profile=[...bytes].map(byte=>byte.toString(16).padStart(2,'0')).join('');
    await loadDraftProfiles();
    const report=await checkTarget(target,{quiet:true,profile,auth:agent?'agent':'key'});
    status.textContent=project.target===target&&project.probe?.reachable?
     'Connection verified: '+targetNames[target]+' · '+project.probe.os+' / '+project.probe.architecture+'. You can continue in chat.':
     report?.gaps?.[0]||'Connection not verified. Save the intended profile, then see Troubleshoot SSH.';
    if(project.target===target&&project.probe?.reachable){
     const next=add('button','Continue in chat',last,'rail-action');next.type='button';
     next.addEventListener('click',()=>document.dispatchEvent(new CustomEvent('drydock:continue-deployment')),{once:true});
    }
   }catch(_){status.textContent='The test could not finish. Check the saved profile and retry.';}
   finally{testing=false;test.disabled=false;}
  });
  const refs=add('p','',result);
  link('OpenSSH host verification guide','https://man.openbsd.org/ssh_config',refs);
 });
 inputsChanged();
}
