'use strict';
{
 const panel=document.getElementById('panel-cloud');
 const profilesStatus=document.getElementById('aws-profile-status');
 const profileBadge=document.getElementById('aws-profile-badge');
 const accounts=document.getElementById('cloud-account-options');
 const providers=[...panel.querySelectorAll('[data-cloud-provider]')];
 const refresh=document.getElementById('aws-profiles-reload');
 const form=document.getElementById('aws-account-form');
 const profile=document.getElementById('aws-profile');
 const region=document.getElementById('aws-region');
 const check=document.getElementById('aws-account-check');
 const output=document.getElementById('aws-account-result');
 const nameValue=value=>typeof value==='string'?value.trim():'';
 const validRegion=value=>/^[a-z]{2}(?:-[a-z0-9]+){1,4}-[0-9]{1,2}$/.test(value);
 const profiles=new Map();
 let loaded=false,loading=false,checking=false;
 let selected='aws';
 for(const button of providers)button.addEventListener('click',()=>{
  accounts.open=true;
  selected=button.dataset.cloudProvider;
  for(const option of providers){
   const active=option===button;
   option.setAttribute('aria-pressed',String(active));
   document.getElementById(option.getAttribute('aria-controls')).hidden=!active;
  }
  if(selected==='aws'&&!loaded)loadProfiles();
 });
 function refreshControls(){
  refresh.disabled=loading||checking;
  profile.disabled=loading||checking;
  region.disabled=loading||checking;
  check.disabled=loading||checking||!profiles.has(profile.value)||!validRegion(region.value.trim());
 }
 function clearResult(){output.hidden=true;output.replaceChildren();}
 function pickProfile(){
  const chosen=profiles.get(profile.value);
  region.value=validRegion(chosen||'')?chosen:'';
  clearResult();refreshControls();
 }
 async function loadProfiles(){
  if(loading||checking)return;
  const previous=profile.value;
  clearResult();loading=true;refreshControls();
  profilesStatus.textContent='Checking for named local SSO profiles…';
  try{
   const response=await fetch('/api/cloud/aws/profiles',{headers:{'X-Drydock-Conversation':'1'},cache:'no-store'});
   if(!response.ok)throw Error();
   const data=await response.json();
   profiles.clear();profile.replaceChildren();
   if(Array.isArray(data.Profiles))for(const item of data.Profiles.slice(0,100)){
    const name=nameValue(item?.Name);
    if(!name||name.length>80||profiles.has(name))continue;
    profiles.set(name,nameValue(item.Region));
    const option=document.createElement('option');
    option.value=name;option.textContent=name;profile.append(option);
   }
   if(profiles.has(previous))profile.value=previous;
   form.hidden=!profiles.size;
   profileBadge.textContent=profiles.size?'Profile ready':'Setup needed';
   profileBadge.dataset.state=profiles.size?'ready':'setup';
   profilesStatus.textContent=profiles.size?'Choose a profile to check.':'No local AWS SSO profile found.';
   pickProfile();
  }catch(_){
   profiles.clear();profile.replaceChildren();form.hidden=true;profileBadge.textContent='Retry needed';profileBadge.dataset.state='setup';
   profilesStatus.textContent='Could not load AWS profiles. Check that the CLI is installed, then retry.';
  }finally{loaded=true;loading=false;refreshControls();}
 }
 function result(title,value){
  add('dt',title,output);
  add('dd',value,output);
 }
 function showCheck(data,selectedRegion){
  output.hidden=false;output.replaceChildren();
  const account=nameValue(data.Account), identity=nameValue(data.Role), actualRegion=nameValue(data.Region);
  const permission=data.VPCRead;
  const verified=data.Status==='verified'&&account&&identity;
  result('AWS identity',verified?'Verified':{
   'sign-in-required':'Sign-in required',
   'identity-mismatch':'Profile identity did not match',
   failed:'Check failed'
  }[data.Status]||'Not verified');
  if(verified){
   result('Account',account);
   result('Role',identity);
  }
  const at=' in '+(actualRegion||selectedRegion);
  if(verified&&(permission===true||permission==='allowed'))result('VPC read access','Verified'+at);
  else if(verified&&permission==='denied')result('VPC read access','Denied'+at);
  else if(verified&&(permission===false||permission==='failed'))result('VPC read access','Check failed'+at);
  else result('VPC read access','Not checked'+at);
  if(nameValue(data.Detail))result('Details',data.Detail);

 }
 refresh.addEventListener('click',loadProfiles);
 profile.addEventListener('change',pickProfile);
 region.addEventListener('input',()=>{clearResult();refreshControls();});
 form.addEventListener('submit',async event=>{
  event.preventDefault();
  const chosen=profile.value,selectedRegion=region.value.trim();
  if(checking||loading||!profiles.has(chosen)||!validRegion(selectedRegion))return;
  checking=true;refreshControls();
  output.hidden=false;output.replaceChildren();result('AWS account','Checking identity and regional VPC read access…');
  try{
   const data=await localPost('/api/cloud/aws/check',{profile:chosen,region:selectedRegion});
   showCheck(data,selectedRegion);
  }catch(error){
   output.replaceChildren();result('AWS identity','Not verified');result('VPC read access','Not checked');
   result('Details',error.message||'AWS profile check failed. Sign in through the AWS CLI and try again.');
  }finally{checking=false;refreshControls();}
 });
 accounts.addEventListener('toggle',()=>{if(accounts.open&&selected==='aws'&&!loaded)loadProfiles();});
 const hostChecks=[...panel.querySelectorAll('.cloud-ssh-check')];
 for(const button of hostChecks){
  button.addEventListener('click',async()=>{
   const target=button.dataset.cloudTarget;
   const note=button.parentElement.querySelector('.cloud-ssh-result');
   if(project.pending)return;
   hostChecks.forEach(control=>control.disabled=true);note.textContent='Checking connection…';
   try{
    await checkTarget(target,{quiet:true});
    if(project.target===target&&project.probe?.reachable){
     note.textContent=target==='local'?'Selected as the deployment target. Read-only readiness checked.':targetNames[target]+' passed the SSH check at '+new Date(project.probe.checkedAt).toLocaleTimeString()+'.';
     if(target==='local')document.dispatchEvent(new Event('drydock:continue-deployment'));
    }
    else {
     note.textContent=targetNames[target]+' connection not verified.';
     if(target!=='local'){
      const guide=add('button','Open SSH connection setup',note,'rail-action');guide.type='button';
      guide.addEventListener('click',()=>openSSHSetup(target));
     }
    }
   }catch(_){note.textContent='Connection check failed. No changes were made.';}
   finally{hostChecks.forEach(control=>control.disabled=false);}
  });
 }
 document.getElementById('cloud-setup-chat').addEventListener('click',()=>{
  document.dispatchEvent(new CustomEvent('drydock:setup',{detail:{provider:selected}}));
 });

 let chatAccount;
 window.drydockCloudChat={show(parent){
  chatAccount?.remove();
  const card=add('section','',parent,'ssh-inline-guide ssh-chat-wizard');
  chatAccount=card;
  card.setAttribute('aria-label','AWS account check in Chat');
  add('h3','AWS account',card);
  add('p','This checks your AWS identity and regional read access, not SSH or deployment readiness.',card,'muted');
  const guide=add('a','AWS: Set up or sign in with SSO ↗',card);
  guide.href='https://docs.aws.amazon.com/cli/latest/userguide/cli-configure-sso.html';guide.target='_blank';guide.rel='noopener noreferrer';
  const form=add('form','',card,'ssh-chat-fields');
  const available=new Map();
  const profileLabel=add('label','AWS SSO profile',form), select=add('select','',profileLabel);
  const regionLabel=add('label','AWS Region',form), input=add('input','',regionLabel);input.placeholder='us-east-1';input.autocomplete='off';
  const controls=add('div','',form,'workbench-action-row');
  const reload=add('button','Find profiles',controls,'rail-action');reload.type='button';
  const verify=add('button','Check AWS connection',controls,'rail-action workbench-primary');verify.type='submit';
  const status=add('p','',card,'ssh-inline-check-status');status.setAttribute('role','status');
  let busy=false;
  const live=()=>card===chatAccount&&card.isConnected;
  function paint(){reload.disabled=select.disabled=input.disabled=busy;verify.disabled=busy||!available.has(select.value)||!validRegion(input.value.trim());}
  select.addEventListener('change',()=>{input.value=available.get(select.value)||'';paint();});
  input.addEventListener('input',paint);
  async function refresh(){
   if(busy||!live())return;
   busy=true;paint();status.textContent='Looking for local AWS SSO profiles…';
   try{
    const response=await fetch('/api/cloud/aws/profiles',{headers:{'X-Drydock-Conversation':'1'},cache:'no-store'});
    if(!response.ok)throw Error();
    const data=await response.json();if(!live())return;
    available.clear();select.replaceChildren();add('option','Select a profile',select).value='';
    for(const row of Array.isArray(data.Profiles)?data.Profiles.slice(0,100):[]){
     const name=nameValue(row?.Name), region=nameValue(row?.Region);
     if(!name||name.length>80||available.has(name))continue;
     available.set(name,validRegion(region)?region:'');add('option',name,select).value=name;
    }
    input.value='';
    status.textContent=available.size?'Choose a profile and region.':'No local SSO profile found. Follow the AWS guide, then select Find profiles.';
   }catch{if(live())status.textContent='Could not load AWS profiles. Check your AWS CLI setup and retry.';}
   finally{busy=false;if(live())paint();}
  }
  reload.addEventListener('click',refresh);
  form.addEventListener('submit',async event=>{
   event.preventDefault();const chosen=select.value, region=input.value.trim();
   if(busy||!live()||!available.has(chosen)||!validRegion(region))return;
   busy=true;paint();status.textContent='Checking AWS identity and read access…';
   try{
    const data=await localPost('/api/cloud/aws/check',{profile:chosen,region});
    if(!live())return;
    const read=data.VPCRead===true||data.VPCRead==='allowed'?'VPC read access verified.':data.VPCRead==='denied'?'VPC read access denied.':'VPC read access not verified.';
    status.textContent=data.Status==='verified'?'AWS identity verified. '+read:
     data.Status==='sign-in-required'?'Sign in with the AWS CLI using the guide above, then retry.':'AWS identity could not be verified.';
   }catch{if(live())status.textContent='The AWS connection check failed. No resources were changed.';}
   finally{busy=false;if(live())paint();}
  });
  paint();
  void refresh();
 }};
 refreshControls();
}
