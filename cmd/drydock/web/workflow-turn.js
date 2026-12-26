'use strict';

// One card at the end of the conversation always says what Drydock is waiting
// for. The engine decides what that is, so chat and the model agree with it.

const settingHelp=[
 [/^(SECRET_KEY|APP_KEY|APP_SECRET|SESSION_SECRET|JWT_SECRET(_KEY)?|NEXTAUTH_SECRET|AUTH_SECRET|COOKIE_SECRET|SECRET_KEY_BASE|ENCRYPTION_KEY)$/,'Random text that protects sign-ins and sessions. Generate one.','generate'],
 [/^(EMAIL|SMTP|MAIL)_(HOST|SERVER)$/,'Your mail server, for example smtp.gmail.com.'],
 [/^(EMAIL|SMTP|MAIL)_PORT$/,'Mail server port. Usually 587.'],
 [/^(EMAIL|SMTP|MAIL)_(HOST_)?USER(NAME)?$/,'The mail account the app sends from.'],
 [/^(EMAIL|SMTP|MAIL)_(HOST_)?PASS(WORD)?$/,'The password or app password for that mail account.'],
 [/^(EMAIL|SMTP|MAIL)_USE_TLS$/,'Yes for port 587.'],
 [/^DATABASE_URL$|^DB_|^PG|POSTGRES|MYSQL/,'Where the database is. Drydock can also create a PostgreSQL or MySQL database for you in Settings.'],
 [/REDIS/,'Address of your Redis server. Drydock can create one for you in Settings.'],
 [/^STRIPE_/,'From your Stripe dashboard, under Developers.'],
 [/^AWS_/,'From AWS IAM. Use a key with only the access this app needs.'],
 [/^OPENAI_|^ANTHROPIC_/,'An API key from your model provider.'],
 [/_URL$|_URI$/,'A web address, for example https://example.com.'],
 [/_TOKEN$|_KEY$|_SECRET$/,'A key from the service this name refers to.']
];
function settingGuide(name){return settingHelp.find(([pattern])=>pattern.test(name))||[null,''];}
// Harmless values that let a test copy start. Features that depend on the real
// service will not work until it is configured.
function testSetting(need,random){
 if(settingGuide(need.Name)[2]==='generate')return random();
 if(need.Type==='yes or no')return 'False';
 if(need.Type==='number'||/_PORT$/.test(need.Name))return /MAIL|SMTP/.test(need.Name)?'25':'1';
 if(/HOST$|SERVER$/.test(need.Name))return 'localhost';
 if(/_URL$|_URI$/.test(need.Name))return 'http://localhost';
 return 'test';
}
function settingRandom(){
 const bytes=crypto.getRandomValues(new Uint8Array(36));
 return btoa(String.fromCharCode(...bytes)).replaceAll('+','-').replaceAll('/','_');
}

// A short line diff for a suggested Dockerfile. Files are capped at 16 KiB.
function lineDiff(before,after){
 const a=(before||'').trimEnd().split('\n'),b=(after||'').trimEnd().split('\n');
 const size=Array.from({length:a.length+1},()=>new Uint16Array(b.length+1));
 for(let i=a.length-1;i>=0;i--)for(let j=b.length-1;j>=0;j--)size[i][j]=a[i]===b[j]?size[i+1][j+1]+1:Math.max(size[i+1][j],size[i][j+1]);
 const out=[];
 let i=0,j=0;
 while(i<a.length||j<b.length){
  if(i<a.length&&j<b.length&&a[i]===b[j]){out.push([' ',a[i]]);i++;j++;}
  else if(j<b.length&&(i===a.length||size[i][j+1]>=size[i+1][j]))out.push(['+',b[j++]]);
  else out.push(['-',a[i++]]);
 }
 return out;
}
const settingLabels={Component:'Application folder',Kind:'Application type',Build:'Build recipe',Port:'App port',Health:'Health page',Dockerfile:'Dockerfile',Template:'CloudFormation template',Env:'Plain settings',Services:'Databases and caches',Migrate:'Migration command',Volumes:'Data folders',HostPort:'Server port',Expose:'Access',Domain:'Domain',Output:'Build output',Goal:'Where to stop',CI:'Build tool',Monitor:'Monitoring',Logs:'Log check',Tasks:'Connected tools',Language:'Language',Framework:'Framework',Environment:'Environment'};
function suggestedChanges(current,draft){
 const same=(a,b)=>JSON.stringify(a||null)===JSON.stringify(b||null)||!a&&!b||Array.isArray(a)&&!a.length&&!b||Array.isArray(b)&&!b.length&&!a;
 return Object.keys(settingLabels).filter(k=>!same(current[k],draft[k])).map(k=>({key:k,label:settingLabels[k],before:current[k],after:draft[k]}));
}
function settingText(v){
 if(v===undefined||v===null||v===''||v===0)return 'not set';
 if(v===true)return 'on';if(v===false)return 'off';
 if(Array.isArray(v))return v.length?v.map(x=>typeof x==='object'?Object.values(x).join(' · '):x).join(', '):'none';
 if(typeof v==='object')return Object.entries(v).map(([k,x])=>k+'='+x).join(', ')||'none';
 return v==='.'?'project root':String(v);
}

async function privatePost(body){
 const r=await fetch('/api/workflow/secrets',{method:'POST',headers:{'Content-Type':'application/json','X-Drydock-Credential-Card':'1'},body:JSON.stringify(body)});
 if(!r.ok)throw Error((await r.text()).trim());
 return r.json();
}

function createWorkflowTurn(ctx){
 const {row,button,title,text,small,group,act,api,notice,get,proceed,settings,send,showReview,chooseSource,chooseTarget,github,attach,dialog,modal,viewFile,openApp,newChat}=ctx;
 let form=null;
 const production=env=>/^(prod|live|production)/.test(env||'');

 function field(box,name,options={}){
  const line=add('div','',box,'ft-field');
  const label=add('label','',line);
  add('code',name,label);
  if(options.where)small(label,options.where);
  const control=row(line,'ft-control');
  let input;
  if(options.type==='yes or no'){
   input=add('select','',control);
   for(const [v,t] of [['','Choose…'],['True','Yes'],['False','No']])input.add(new Option(t,v));
  }else{
   input=add('input','',control);input.type=/PASS|SECRET|TOKEN|KEY|DSN|URL$|URI$/.test(name)?'password':'text';
   input.autocomplete='off';input.spellcheck=false;
   if(options.saved)input.placeholder='Saved. Type to replace.';
  }
  input.setAttribute('aria-label',name);
  label.htmlFor=input.id='ft-'+crypto.randomUUID();
  if(input.type==='password'){
   const show=button(control,'Show',()=>{const hidden=input.type==='password';input.type=hidden?'text':'password';show.textContent=hidden?'Hide':'Show';},'plain');
  }
  if(options.generate)button(control,'Generate',()=>{input.value=settingRandom();input.dispatchEvent(new Event('input'));},'plain');
  if(options.help)small(line,options.help);
  return {line,input,control};
 }

 // The private form. Values go from here to the engine and then to the server.
 function secretsForm(box,state,needs,done){
  const key=[state.ID,state.Config.Environment,needs.map(n=>n.Name).join()].join(':');
  if(form?.key===key){
   const focused=form.node.contains(document.activeElement)?document.activeElement:null;
   box.append(form.node);focused?.focus({preventScroll:true});
   return;
  }
  const node=add('form','',box,'ft-form');form={key,node};
  node.autocomplete='off';
  const inputs=new Map(),skipped=new Set();
  const list=add('div','',node,'ft-fields');
  function addNeed(n){
   const [,help,mode]=settingGuide(n.Name);
   const f=field(list,n.Name,{type:n.Type,where:n.File?'read in '+n.File:'',help,generate:mode==='generate',saved:n.saved});
   inputs.set(n.Name,f.input);
   button(f.control,n.saved?'Remove':'Not needed',()=>{
    inputs.delete(n.Name);if(!n.saved)skipped.add(n.Name);f.line.remove();
   },'plain');
  }
  needs.forEach(addNeed);
  const extra=row(node);
  if(!production(state.Config.Environment)&&needs.some(n=>!n.saved)){
   const b=button(extra,'Fill in test values',()=>{for(const n of needs)if(inputs.has(n.Name)&&!inputs.get(n.Name).value&&!n.saved)inputs.get(n.Name).value=testSetting(n,settingRandom);});
   b.title='Lets a test copy start. Features that use these values will not work.';
  }
  button(extra,'Add another',()=>{
   const line=row(list,'ft-add');
   const name=add('input','',line);name.placeholder='NAME';name.setAttribute('aria-label','Setting name');
   button(line,'Add',()=>{
    const v=name.value.trim();
    if(!/^[A-Za-z_][A-Za-z0-9_]{0,63}$/.test(v)||inputs.has(v)){name.setCustomValidity('Use letters, numbers and underscores.');name.reportValidity();return;}
    line.remove();addNeed({Name:v,Type:'text'});inputs.get(v).focus();
   });
   name.focus();
  });
  const error=text(node,'','error');error.setAttribute('role','alert');
  const controls=row(node);
  const save=add('button','Save and continue',controls,'fw-btn primary');save.type='submit';
  small(controls,'Sent to your '+(state.Config.Driver==='cloudformation'?'AWS account':'server')+' only. Never shown in chat or to the model.');
  node.addEventListener('submit',async e=>{
   e.preventDefault();
   const empty=[...inputs].filter(([name,el])=>!el.value&&!needs.find(n=>n.Name===name)?.saved);
   if(empty.length){error.textContent='Enter a value for '+empty.map(([n])=>n).join(', ')+', or choose Not needed.';empty[0][1].focus();return;}
   save.disabled=true;error.textContent='';
   try{
    const kept=(state.SecretNames||[]).filter(n=>!needs.some(x=>x.Name===n));
    await privatePost({Action:'save',ID:state.ID,Environment:state.Config.Environment,Names:[...new Set([...kept,...inputs.keys()])],Values:Object.fromEntries([...inputs].filter(([,el])=>el.value).map(([n,el])=>[n,el.value])),Skip:[...skipped]});
    form=null;await done();
   }catch(err){error.textContent=err.message;}finally{save.disabled=false;}
  });
 }
 function secretsDialog(){
  const state=get();
  if(!state)return;
  const body=dialog('Secret values · '+state.Config.Environment);
  text(body,state.Config.Driver==='cloudformation'?'Drydock keeps these in memory and saves them in AWS Secrets Manager in your account.':'Your app receives these as environment variables. Drydock keeps them in memory and in a private file on your server.');
  const saved=(state.SecretNames||[]).map(Name=>({Name,Type:'text',saved:true}));
  const open=(state.Needs||[]).filter(n=>!saved.some(s=>s.Name===n.Name));
  form=null;
  secretsForm(body,state,[...open,...saved],async()=>{modal.close();notice('Verified and saved the secret values. Release again to use them in the running app.');});
  const other=(state.Required||[]).filter(n=>!saved.some(s=>s.Name===n)&&!open.some(s=>s.Name===n)&&n!=='PORT');
  if(other.length)small(body,'Also mentioned in the source, usually optional: '+other.slice(0,14).join(', '));
 }
 function gitAccess(){
  const body=dialog('Private repository access');
  text(body,'If Git already works in your terminal for this repository, just paste the link in chat. Drydock uses the same sign-in.');
  text(body,'Otherwise add a GitHub token that can read this repository.');
  const steps=add('ol','',body,'ft-steps');
  const first=add('li','',steps);
  const link=add('a','Create a fine-grained token on GitHub ↗',first);link.href='https://github.com/settings/personal-access-tokens/new';link.target='_blank';link.rel='noopener noreferrer';
  add('li','Choose only the repositories you want to deploy.',steps);
  add('li','Under Repository permissions, set Contents to Read-only.',steps);
  const node=add('form','',body,'ft-form');
  const f=field(node,'GitHub token',{help:'Kept in memory until you close Drydock. It is sent only to github.com.'});f.input.type='password';
  const status=text(node,'','error');status.setAttribute('role','alert');
  const controls=row(node);
  const save=add('button','Check and use token',controls,'fw-btn primary');save.type='submit';
  button(controls,'Forget token',async()=>{await privatePost({Action:'github-clear'});status.className='fw-copy';status.textContent='The token was removed from memory.';});
  node.addEventListener('submit',async e=>{
   e.preventDefault();save.disabled=true;status.textContent='';
   try{const r=await privatePost({Action:'github',Values:{token:f.input.value.trim()}});f.input.value='';modal.close();notice('Verified GitHub access as '+r.Login+'. Paste your repository link again.');}
   catch(err){status.className='fw-copy error';status.textContent=err.message;}finally{save.disabled=false;}
  });
  f.input.focus();
 }

 function approval(card,state){
  const review=state.Review;
  const list=add('ul','',card,'ft-facts');
  for(const line of review.Detail.split('\n').filter(Boolean))add('li',line,list);
  const controls=row(card);
  const label=({build:'Build it',rehearsal:'Start the rehearsal',release:'Release to '+state.Config.Environment,plan:'Preview the changes',host:'Install and continue',monitor:'Turn on monitoring'})[review.Kind]||'Approve';
  const cloud=state.Config.Driver==='cloudformation';
  button(controls,cloud&&review.Kind==='build'?'Package it':label,async()=>{
   if(quiet?.checked)await act('autopilot',{Kind:'rehearse'});
   await act('approve',{Review:review.ID},get());
  },'primary');
  button(controls,'Not now',()=>act('dismiss',{Review:review.ID}));
  button(controls,'See the files',showReview,'plain');
  let quiet=null;
  if(['build','rehearsal','plan'].includes(review.Kind)&&!state.Autopilot&&state.Config.Driver){
   const box=add('label','',card,'fw-check ft-quiet');quiet=add('input','',box);quiet.type='checkbox';
   add('span',cloud?'Don’t ask again for packaging and previews in this project':'Don’t ask again for builds and rehearsals in this project',box);
  }
 }
 function suggestion(card,state){
  const draft=state.Turns.at(-1).Draft;
  const changes=suggestedChanges(state.Config,draft);
  for(const c of changes){
   if(c.key==='Dockerfile'||c.key==='Template'){
    small(card,c.label);
    const box=add('pre','',card,'ft-diff');
    const old=c.key==='Template'?state.Config.Template||'':state.Config.Dockerfile||state.Recipe?.Dockerfile||'';
    for(const [mark,line] of lineDiff(old,c.after)){const l=add('span',mark+' '+line,box);l.dataset.mark=mark;}
    continue;
   }
   const line=add('div','',card,'ft-change');
   add('span',c.label,line);
   if(c.before)add('del',settingText(c.before),line);
   add('strong',settingText(c.after),line);
  }
  const controls=row(card);
  button(controls,'Accept and continue',async()=>{
   await act('settings',{Config:draft});await proceed();
  },'primary');
  button(controls,'Edit first',()=>settings(draft));
  button(controls,'Keep my settings',()=>act('keep-settings'));
 }
 function problem(card,state,ask){
  const failure=state.Failure;
  if(failure?.Log){
   const log=group(card,'Last lines of the log');
   add('pre',failure.Log.split('\n').slice(-24).join('\n'),log,'fw-preview ft-log');
  }
  const controls=row(card);
  const step=state.Steps.find(s=>s.State===state.Status);
  const ships=!!state.Config.Driver;
  if(state.Target?.target==='aws-account'&&/sign-in expired/i.test(ask.Text))button(controls,'Sign in to AWS',async()=>{
   notice('Finish signing in on the AWS page that opened in your browser.');
   await localPost('/api/cloud/aws/login',{Profile:state.Target.awsProfile});notice();await act('review');
  },'primary');
  if(ask.Kind==='unknown'&&state.Config.Driver==='container')button(controls,'Check result',()=>act('service',{Kind:'check'}),'primary');
  else if(ships&&['failed','restored','unknown'].includes(ask.Kind))button(controls,'Start a new attempt',async()=>{await act('rerun');await proceed();},'primary');
  else if(ask.Kind==='blocked')button(controls,'Try again',()=>act('review'),'primary');
  if(failure)button(controls,'Ask Drydock to fix it',()=>send('Find the cause of this failure and suggest the smallest fix.'));
  if(failure)button(controls,'Full log',()=>viewFile('log/'+failure.Step,failure.Step+'.log'),'plain');
  button(controls,'Settings',()=>settings(),'plain');
  return step;
 }

 const actions={
  script(card,state){ctx.scripts.review(card,state);},
  source(card){
   const c=row(card);
   button(c,'Git repository',github,'primary');button(c,'ZIP file',()=>attach('source'));button(c,'Folder on this computer',()=>chooseSource('folder'));
  },
  target(card){ctx.servers.choices(card);},
  resume(card){button(row(card),'Resume',async()=>{await act('resume');await proceed();},'primary');},
  approve:approval,
  expired(card,state){button(row(card),'Refresh the review',()=>act('review'),'primary');},
  suggestion,
  component(card,state,ask){
   const c=row(card);
   for(const name of ask.Items.slice(0,12))button(c,name==='.'?'Project root':name,async()=>{await act('settings',{Config:{...state.Config,Component:name,Build:'',Port:0}});await proceed();});
  },
  recipe(card,state){
   const c=row(card);
   button(c,'Ask Drydock to write it',()=>send('Read this project and draft a Dockerfile for it. Tell me what kind of app it is.'),'primary');
   button(c,'Settings',()=>settings());
  },
  settings(card,state){secretsForm(card,state,state.Needs,async()=>{const s=await api('state',{ID:state.ID});ctx.actionState(s);await proceed();});},
  blocked:problem,failed:problem,unknown:problem,restored:problem,
  start(card,state){
   const c=row(card);
   button(c,'Continue',()=>act('review'),'primary');button(c,'Change settings',()=>settings());
  }
 };
 const marks={script:'act',blocked:'warn',failed:'bad',unknown:'warn',restored:'warn',approve:'act',settings:'act',suggestion:'act'};
 function render(main){
  const state=get(),ask=state?.Ask;
  if(!ask||!actions[ask.Kind])return null;
  if(state.Active)return null;
  const card=add('section','',main,'ft-turn');
  card.dataset.tone=marks[ask.Kind]||'next';card.dataset.kind=ask.Kind;
  card.setAttribute('aria-label','Your turn: '+ask.Title);
  add('span',({blocked:'Needs attention',failed:'Did not work',restored:'Rolled back',unknown:'Check the result'})[ask.Kind]||'Your turn',card,'ft-badge');
  title(card,ask.Title);
  if(ask.Kind!=='approve')text(card,ask.Text);
  actions[ask.Kind](card,state,ask);
  return card;
 }
 function privacy(main){
  const state=get();
  if(!state?.Private||state.SourceShare||!state.Snapshot||localStorage.getItem('drydock.private.'+state.ID)||document.getElementById('status-model')?.dataset.ready!=='true')return;
  const box=add('section','',main,'ft-note');
  text(box,'This code is private, so the model can’t read it. Drydock can still deploy it. Let the model read a filtered copy to get better answers?');
  const c=row(box);
  button(c,'Allow for this project',()=>act('share',{Kind:'on'}));
  button(c,'Keep it private',()=>{localStorage.setItem('drydock.private.'+state.ID,'1');box.remove();},'plain');
 }
 return {render,privacy,secretsDialog,gitAccess,field,reset(){form=null;}};
}
if(typeof module!=='undefined')module.exports={settingGuide,testSetting,lineDiff,suggestedChanges,settingText};
