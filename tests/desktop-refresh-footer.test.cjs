const fs=require('node:fs');
const vm=require('node:vm');
const assert=require('node:assert/strict');
const {test}=require('node:test');
test('footer shows the running build and a shell blocks refresh with a direct terminal shortcut',async()=>{
 const map=new Map(), notices=[];
 const node=id=>{
  if(!map.has(id))map.set(id,{hidden:true,textContent:'',events:{},addEventListener(ev,fn){this.events[ev]=fn;},click(){this.clicked=true;},focus(){this.focused=true;}});
  return map.get(id);
 };
 let shell=true, calls=0, updateCalls=0, available=true;
 const timers=new Map();let timerID=0;
 const setTimeout=(fn,ms)=>{timers.set(++timerID,{fn,ms});return timerID;};
 const clearTimeout=id=>timers.delete(id);
 const promptInput={value:''};
 const window={drydockLocalBuild:{refresh:async()=>{calls++;return {status:'unchanged'};}},drydockTerminal:{hasManualShell:()=>shell}};
 vm.runInNewContext(fs.readFileSync('cmd/drydock/web/desktop-update.js','utf8'),{
  window,document:{getElementById:node,dispatchEvent:e=>notices.push(e.type)},Event:class{constructor(type){this.type=type;}},setTimeout,clearTimeout,sessionStorage:{getItem:()=>null},
  promptInput,checkingTarget:false,lane:{deployment:{busy:false},side:{busy:false}},hasUnsavedDrafts:()=>false,
  fetch:async url=>{
   if(url==='/api/desktop/build')return {ok:true,json:async()=>({version:'0.1.3',local:true,build:'abcd1234'})};
   assert.equal(url,'/api/desktop/update');updateCalls++;
   return {ok:true,json:async()=>({available,current:'0.1.3',latest:available?'desktop-v0.1.4':'desktop-v0.1.1',url:'https://github.com/Dibae101/drydock/releases/tag/desktop-v0.1.4'})};
  }
 });
 await new Promise(resolve=>setImmediate(resolve));
 assert.equal(node('running-build').textContent,' · v0.1.3 local abcd1234');
 assert.equal(node('running-build').hidden,false);
 const quick=node('footer-refresh-build'), update=node('footer-check-update');
 assert.equal(quick.hidden,false);
 await quick.events.click();
 assert.equal(calls,0);
 assert.equal(node('footer-update-feedback').hidden,false);
 assert.equal(node('footer-update-terminal').hidden,false);
 assert.match(node('footer-update-status').textContent,/End the open shell/);
 assert.equal(timers.size,0);
 await update.events.click();
 assert.equal(updateCalls,1);
 assert.equal(calls,0);
 assert.equal(node('footer-update-terminal').hidden,true);
 assert.equal(node('footer-update-release').hidden,false);
 assert.match(node('footer-update-status').textContent,/v0\.1\.4 is available/);
 assert.equal(timers.size,0);
 available=false;
 await update.events.click();
 assert.equal(node('footer-update-release').hidden,true);
 assert.equal(node('footer-update-status').textContent,'No newer release. Running v0.1.3.');
 assert.equal(timers.size,1);
 assert.equal([...timers.values()][0].ms,5000);
 [...timers.values()][0].fn();
 assert.equal(node('footer-update-feedback').hidden,true);
 await update.events.click();
 const close=node('footer-update-dismiss').events.click;
 close({detail:1});
 assert.equal(node('footer-update-feedback').hidden,true);
 assert.equal(update.focused,undefined);
 await update.events.click();
 close({detail:0});
 assert.equal(update.focused,true);
 await update.events.click();
 node('help-launcher').events.click();
 assert.equal(node('footer-update-feedback').hidden,true);
 await update.events.click();
 node('chat-pane').events.click();
 assert.equal(node('footer-update-feedback').hidden,true);
 await update.events.click();
 node('chat-tab').events.click();
 assert.equal(node('footer-update-feedback').hidden,true);
 const refresh=node('refresh-local-build').events.click;
 await refresh();
 assert.equal(calls,0);
 assert.equal(node('refresh-open-terminal').hidden,false);
 node('refresh-open-terminal').events.click();
 assert.equal(node('terminal-tab').clicked,true);
 shell=false;promptInput.value='unsent';
 await refresh();
 assert.equal(calls,0);
 assert.match(node('local-build-status').textContent,/unsent Chat draft/);
 promptInput.value='';
 await refresh();
 assert.equal(calls,1);
 assert.equal(node('refresh-open-terminal').hidden,true);
 assert.match(node('local-build-status').textContent,/Already running/);
 assert.deepEqual(notices,['drydock:replay-first-steps']);
 await quick.events.click();
 assert.equal(timers.size,1);
 assert.equal([...timers.values()][0].ms,5000);
 [...timers.values()][0].fn();
 assert.equal(node('footer-update-feedback').hidden,true);
});

test('footer actions are icon-only, named, and keep the Settings controls',()=>{
 const html=fs.readFileSync('cmd/drydock/web/index.html','utf8');
 assert.match(html,/id="footer-refresh-build"[^>]*aria-label="Refresh local build"[^>]*hidden><svg/);
 assert.match(html,/id="footer-check-update"[^>]*aria-label="Check GitHub for updates"[^>]*><svg/);
 assert.match(html,/id="refresh-local-build"/);
 assert.match(html,/id="check-app-update"/);
});

test('native refresh preserves only panel navigation and restores it after loading',async()=>{
 const map=new Map(), saved=new Map(), dispatched=[];
 const node=id=>{
  if(!map.has(id))map.set(id,{events:{},textContent:'',open:id==='model-provider-settings',value:'',addEventListener(ev,fn){this.events[ev]=fn;},focus(){}});
  return map.get(id);
 };
 const refreshes=[];
 const load=()=>{
  const events={};
  const window={drydockLocalBuild:{refresh:async()=>({status:'refreshed'}),reloadWorkspace:async()=>{refreshes.push('native reload');return {status:'loaded'};}},addEventListener:(key,fn)=>{events[key]=fn;}};
  const document={getElementById:node,querySelector:q=>q.includes('panel-toggle')?{dataset:{panelToggle:'settings'}}:null,dispatchEvent:evt=>dispatched.push([evt.name,evt.detail])};
  vm.runInNewContext(fs.readFileSync('cmd/drydock/web/desktop-update.js','utf8'),{
   window,document,setTimeout:()=>1,clearTimeout:()=>{},Event:class{constructor(name){this.name=name;}},CustomEvent:class{constructor(name,{detail}){this.name=name;this.detail=detail;}},
   sessionStorage:{getItem:k=>saved.get(k),setItem:(k,v)=>saved.set(k,v),removeItem:k=>saved.delete(k)},
   promptInput:{value:''},checkingTarget:false,lane:{deployment:{busy:false},side:{busy:false}},hasUnsavedDrafts:()=>false,
   fetch:async()=>({ok:true,json:async()=>({version:'0.1.3'})})
  });
  return events;
 };
 load();
 await node('footer-refresh-build').events.click();
 assert.deepEqual(refreshes,['native reload']);
 assert.deepEqual(JSON.parse(saved.get('drydock:local-build-refreshed')),{source:'footer',panel:'settings',files:'source',disclosures:['model-provider-settings']});
 node('model-provider-settings').open=false;
 load().DOMContentLoaded();
 assert.deepEqual(dispatched,[['drydock:panel','settings'],['drydock:local-build-refreshed',undefined]]);
 assert.equal(node('model-provider-settings').open,true);
 assert.equal(node('footer-update-status').textContent,'Local build refreshed.');
 assert.equal(saved.size,0);
});
