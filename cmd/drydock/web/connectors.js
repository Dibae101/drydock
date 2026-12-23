'use strict';
{
 const desktop=location.origin==='http://127.0.0.1:8766';
 const dialog=document.getElementById('connectors-dialog');
 const side=document.getElementById('connector-session-list'), newConnection=document.getElementById('new-connector');
 const sidebarNote=document.getElementById('connector-sidebar-note');
 const examples=document.getElementById('connector-examples');
 const infrastructure=new Set(['aws','ssh','azure','gcp','ec2','aws sso','aws account','azure account','google cloud']);

 if(desktop){
  newConnection.hidden=false;
  sidebarNote.hidden=true;
  const form=document.getElementById('connector-form'), picker=document.getElementById('connector-picker');
  const info=document.getElementById('connector-info'), guide=document.getElementById('connector-docs');
  const fields=document.getElementById('connector-fields'), status=document.getElementById('connector-status');
  const submit=document.getElementById('connector-submit'), clear=document.getElementById('connector-clear');
  const verify=document.getElementById('connector-verify'), reuse=document.getElementById('connector-reuse');
  const custom=document.getElementById('connector-custom'), name=document.getElementById('connector-name');
  const recommend=document.getElementById('connector-recommend');
  const docs=document.getElementById('connector-excerpt'), suggest=document.getElementById('connector-suggest');
  const page=crypto.randomUUID();
  const templates={
   password:[['username','Username','text'],['password','Password','password']],
   token:[['token','Access token','password']],
   jenkins:[['url','Jenkins HTTPS URL','url'],['username','Jenkins username','text'],['token','Jenkins API token','password']],
   registry:[['host','Registry hostname','text'],['username','Registry username','text'],['token','Registry token','password']],
   pem:[['key','Private key file (.pem or .key)','file']]
  };
  let catalog=new Map(), selected=null, view=0, busy=false, inputs=[], kind='', customName='', keyFile=null, loaded=false;
  const context=()=>window.drydockWorkflow?.memoryScope?.()||project.planSession||'workspace';
  let attachedContext='';
  async function send(payload){
   const res=await fetch('/api/connectors',{method:'POST',mode:'same-origin',cache:'no-store',redirect:'error',
    headers:{'Content-Type':'application/json','X-Drydock-Credential-Card':'1'},body:JSON.stringify(payload)});
   if(!res.ok)throw Error();
   return res.json();
  }
  async function scope(source,toolName){
   const hash=await crypto.subtle.digest('SHA-256',new TextEncoder().encode(JSON.stringify([page,source,toolName])));
   return Array.from(new Uint8Array(hash),value=>value.toString(16).padStart(2,'0')).join('');
  }
  const valid=(epoch,source)=>dialog.open&&epoch===view&&source===context();
  function setBusy(value){
   busy=value;
   for(const el of [picker,submit,clear,verify,suggest,recommend,reuse,...inputs.map(x=>x.input)])el.disabled=value;
  }
  function scrub(){
   for(const {input} of inputs)input.value='';
   keyFile=null;
  }
  function reflect(result){
   clear.hidden=!result.staged;
   verify.hidden=!result.staged||!selected.verify;
   verify.dataset.destination=result.destination||'';
   switch(result.verification){
   case 'verified':status.textContent='Sign-in verified. Deployment permissions were not checked.';break;
   case 'failed':status.textContent='Sign-in could not be verified. Check the destination and credential.';break;
   default:status.textContent=result.staged?'Staged in this Desktop session; not verified.':'Nothing staged for this connector.';
   }
  }
  async function act(action,value){
   if(busy||!selected||!templates[kind])return;
   const epoch=view,source=context(), id=selected.id, label=customName, shape=kind;
   setBusy(true);
   try{
    const ref=await scope(source,'');
    if(!valid(epoch,source))return;
    const reply=await send({action,id,scope:ref,...(id==='custom'?{kind:shape,name:label}:{}),...(value?{fields:value}:{})});
    if(valid(epoch,source)){reflect(reply);if(action!=='status')void refreshList();}
   }catch(_){if(valid(epoch,source))status.textContent='The connector could not complete this request. Check the fields and try again.';}
   finally{setBusy(false);}
  }
  function renderFields(){
   scrub();fields.replaceChildren();inputs=[];
   for(const [id,title,type] of templates[kind]||[]){
    const label=document.createElement('label'), input=document.createElement('input');
    label.textContent=title;input.type=type;input.required=true;input.autocomplete='off';input.spellcheck=false;
    if(type==='file'){
     input.accept='.pem,.key';input.addEventListener('change',()=>{keyFile=input.files[0]||null;});
     label.addEventListener('dragover',event=>{event.preventDefault();});
     label.addEventListener('drop',event=>{
      event.preventDefault();if(busy)return;
      keyFile=event.dataTransfer.files.length===1?event.dataTransfer.files[0]:null;
      input.value='';input.required=!keyFile;
      status.textContent=keyFile?'Key selected. Stage it to continue.':'Choose one private key file.';
     });
    }else{input.maxLength=id==='url'?400:1024;input.setAttribute('autocapitalize','off');}
    label.append(input);fields.append(label);inputs.push({id,input});
   }
   submit.hidden=!inputs.length;
   clear.hidden=true;verify.hidden=true;
   if(inputs.length)return act('status');
  }
  function update(){
   view++;selected=catalog.get(picker.value);kind=selected?.kind||'';customName='';
   status.textContent='';info.textContent=selected?.note||'Choose a connector.';
   recommend.hidden=!selected?.guide;guide.hidden=!selected?.guide;if(selected?.guide)guide.href=selected.guide;else guide.removeAttribute('href');
   custom.hidden=kind!=='custom';docs.value='';name.value='';
   reuse.hidden=!['aws','pem'].includes(kind);reuse.textContent=kind==='aws'?'Open AWS SSO setup':'Open SSH setup';
   return renderFields();
  }
  async function open(tool='',existing=null){
   if(dialog.open||busy)return;
   attachedContext=context();dialog.showModal();status.textContent='Loading connectors…';
   const epoch=++view;setBusy(true);
   try{
    if(!loaded){
     const list=await send({action:'catalog'});
     if(!Array.isArray(list))throw Error();
     const tools=list.filter(card=>!infrastructure.has(card.id));
     catalog=new Map(tools.map(c=>[c.id,c]));
     for(const card of tools){const option=document.createElement('option');option.value=card.id;option.textContent=card.label;picker.append(option);}
     loaded=true;
    }
    if(!valid(epoch,attachedContext))return;
    const needle=tool.toLowerCase();
    const id=(catalog.has(needle)?needle:null)||({'docker registry':'registry','github enterprise':'custom'}[needle])||
     Array.from(catalog.values()).find(c=>c.label.toLowerCase()===needle)?.id;
    picker.value=id||(needle?'custom':'');
    setBusy(false);
    if(existing?.id==='custom'){
     selected=catalog.get('custom');picker.value='custom';kind=existing.kind;customName=existing.label;
     custom.hidden=false;docs.value='';name.value=existing.label;guide.hidden=true;recommend.hidden=true;reuse.hidden=true;
     info.textContent='Custom card for '+existing.label+'. Staging does not verify sign-in.';
     await renderFields();
    }else{
     await update();
     if(needle&&!id)name.value=tool;

    }
   }catch(_){if(dialog.open)status.textContent='Could not load Desktop connectors.';}
   finally{if(busy&&!selected)setBusy(false);}
  }
  let listEpoch=0;
  async function refreshList(){
   const source=context(), order=++listEpoch;
   side.replaceChildren();examples.hidden=true;
   try{
    const ref=await scope(source,'');
    const rows=await send({action:'list',scope:ref});
    if(order!==listEpoch||source!==context()||!Array.isArray(rows))return;
    const toolRows=rows.filter(row=>!infrastructure.has(row.id));
    examples.hidden=toolRows.length>0;
    for(const row of toolRows){
     const item=document.createElement('p'),button=document.createElement('button');
     button.type='button';button.className='rail-action';
     button.textContent=row.label+' · '+(row.verification==='verified'?'Sign-in checked':row.verification==='failed'?'Check failed':'Staged, not checked');
     button.addEventListener('click',()=>{if(source===context())void open(row.id,row);});
     item.append(button);side.append(item);
    }
   }catch(_){if(order===listEpoch&&source===context())side.textContent='Connection list unavailable.';}
  }
  newConnection.addEventListener('click',()=>void open());
  for(const id of ['github','jenkins','registry'])document.getElementById('connector-example-'+id).addEventListener('click',()=>void open(id));
  document.querySelector('[data-panel-toggle="connectors"]').addEventListener('click',()=>void refreshList());
  document.addEventListener('drydock:panel',event=>{if(event.detail==='connectors')void refreshList();});
  picker.addEventListener('change',update);
  name.addEventListener('input',()=>{
   if(selected?.id==='custom'&&customName&&name.value.trim()!==customName){
    kind='';customName='';renderFields();
    status.textContent='Review the public docs for the updated tool name.';
   }
  });
  suggest.addEventListener('click',async()=>{
   if(busy||selected?.id!=='custom')return;
   const title=name.value.trim(), excerpt=docs.value.trim(), epoch=++view, source=context();
   if(!title||excerpt.length<30||maybeCredential.test(excerpt)){status.textContent='Enter the tool name and a public docs excerpt without secrets.';return;}
   scrub();kind='';customName='';renderFields();setBusy(true);
   try{
    const ref=await scope(source,title);
    if(!valid(epoch,source))return;
    const reply=await send({action:'suggest',id:'custom',scope:ref,name:title,docs:excerpt});
    if(!valid(epoch,source))return;
    if(!Object.hasOwn(templates,reply.kind)||reply.kind==='jenkins'){status.textContent='No supported credential format was clear from that excerpt.';return;}
    kind=reply.kind;customName=title;docs.value='';
    info.textContent='the LLM suggested a '+kind+' card from the excerpt. Review the fields. Values are staged locally only; this is not a verified connector.';
   }catch(_){if(valid(epoch,source))status.textContent='the LLM could not review the public excerpt.';}
   finally{setBusy(false);if(valid(epoch,source)&&kind)renderFields();}
  });
  async function reviewGuide(){
   if(busy||!selected?.guide)return;
   const epoch=view,source=context(),id=selected.id;
   setBusy(true);status.textContent='Reading the official guide before asking the LLM…';
   try{
    const ref=await scope(source,'');
    if(!valid(epoch,source))return;
    const reply=await send({action:'recommend',id,scope:ref});
    if(!valid(epoch,source))return;
    status.textContent=reply.kind!=='unsupported'?'the LLM found evidence for this card in the guide. Sign-in is not verified.':'the LLM could not establish the login method from the guide. Check the vendor documentation.';
   }catch(_){if(valid(epoch,source))status.textContent='The docs check did not finish. You can open the official guide directly.';}
   finally{setBusy(false);}
  }
  recommend.addEventListener('click',()=>void reviewGuide());
  form.addEventListener('submit',async event=>{
   event.preventDefault();if(busy||!templates[kind])return;
   const epoch=view,source=context(),values={};
   for(const {id,input} of inputs)if(id!=='key')values[id]=input.value;
   const selectedFile=keyFile; scrub();
   if(kind==='pem'){
    if(!selectedFile||selectedFile.size>24*1024){status.textContent='Choose a private key file no larger than 24 KB.';return;}
    setBusy(true);
    try{values.key=await selectedFile.text();}catch(_){status.textContent='Could not read the selected key file.';return;}finally{setBusy(false);}
   }
   if(valid(epoch,source))void act('stage',values);
  });
  clear.addEventListener('click',()=>void act('clear'));
  verify.addEventListener('click',()=>{
   if(!verify.dataset.destination)return;
   if(window.confirm('Check sign-in with the staged credentials at '+verify.dataset.destination+'?'))void act('verify');
  });
  reuse.addEventListener('click',()=>{
   const action=kind;dialog.close();
   if(action==='aws'){
    document.dispatchEvent(new CustomEvent('drydock:panel',{detail:'cloud'}));
    document.querySelector('[data-cloud-provider="aws"]')?.click();
   }else document.dispatchEvent(new CustomEvent('drydock:open-ssh-setup',{detail:'server'}));
  });
  document.getElementById('connector-close').addEventListener('click',()=>{scrub();dialog.close();});
  dialog.addEventListener('close',()=>{view++;scrub();docs.value='';name.value='';});
  for(const event of ['drydock:workspace-reset','drydock:source-cleared','drydock:target','drydock:workflow-changed'])
   document.addEventListener(event,()=>{if(dialog.open&&attachedContext!==context()){scrub();dialog.close();} if(!document.getElementById('panel-connectors').hidden)void refreshList();});
  window.drydockConnectors={
   offer(message){
    const match=message.match(/^(?:(?:open|show) connectors(?: for ([A-Za-z0-9][A-Za-z0-9 ._+/-]{0,62}))?|connect (?:to )?([A-Za-z0-9][A-Za-z0-9 ._+/-]{0,62}))$/i);
    if(!match)return false;
    const tool=(match[1]||match[2]||'').trim();
    if(infrastructure.has(tool.toLowerCase()))return false;
    if(match[2]&&/\b(?:server|linux|instance|machine|host|windows|mac|computer)\b/i.test(tool))return false;
    const card=showMessage(thread,'assistant','Open the tool’s secure connector card. Don’t enter credentials in Chat.');
    const button=add('button',tool?'Open connector for '+tool:'Open Connectors',card,'rail-action');
    button.type='button';
    const source=context();
    button.addEventListener('click',()=>{if(card.isConnected&&context()===source)void open(tool);});
    return true;
   }
  };
 }
}
