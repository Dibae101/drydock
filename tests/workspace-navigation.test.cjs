const assert=require('node:assert/strict');
const fs=require('node:fs');
const vm=require('node:vm');
const {test}=require('node:test');
const file=name=>fs.readFileSync('cmd/drydock/web/'+name,'utf8');

test('Tool Library renders eight compact rows, expands one detail, and scrolls only its sidebar',async()=>{
 let id=0;
 const els=new Map();
 const get=name=>{
  if(!els.has(name))els.set(name,{
   children:[],handlers:{},attrs:{},dataset:{},value:'',scrollTop:0,textContent:'',hidden:false,disabled:false,
   append(el){this.children.push(el);},replaceChildren(){this.children=[];},
   setAttribute(k,v){this.attrs[k]=v;},addEventListener(k,v){this.handlers[k]=v;},
   querySelector(k){return get(k);},
   querySelectorAll(){return name==='panel-tools'?[get('tile')]:[];},
   getBoundingClientRect(){return name==='integration-library'?{top:160}:{bottom:50};},
   scrollIntoView(){assert.fail('must not scroll the layout');},
   focus({preventScroll}={}){assert.equal(preventScroll,true);}
  });
  return els.get(name);
 };
 get('tile').dataset.integrationsGroup='code';
 const panelTools=Array.from({length:51},(_,i)=>({ID:'tool'+i,Label:'Tool '+i,Category:i<27?'Runtime':'Infrastructure',Summary:'Description '+i,Mode:'guided'}));
 const add=(kind,text,parent,klass='')=>{const el=get('new'+id++);el.kind=kind;el.textContent=text;el.className=klass;parent.append(el);return el;};
 const handlers={};
 let confirmed=[];
 const document={getElementById:get,addEventListener:(event,fn)=>{handlers[event]=fn;},createElement:()=>get('new'+id++)};
 vm.runInNewContext(file('integrations.js'),{
  document,window:{drydockWorkflow:{confirmedIntegrationIDs:()=>confirmed}},project:{target:'',pending:false},localStorage:{getItem:()=>null},targetNames:{},add,
  URL,MutationObserver:class{observe(){}},fetch:async()=>({ok:true,json:async()=>panelTools})
 });
 get('tile').handlers.click();
 for(let i=0;i<100&&get('integrations-page-range').textContent!=='1–8 of 27';i++)await new Promise(r=>setTimeout(r,3));
 const items=get('integration-items');
 assert.equal(items.children.length,8);
 assert.equal(get('integrations-page-range').textContent,'1–8 of 27');
 assert.equal(get('workspace-sidebar').scrollTop,104);
 const a=items.children[0], b=items.children[1];
 assert.equal(a.children[1].hidden,true);assert.equal(b.children[1].hidden,true);
 a.children[0].children[0].handlers.click();
 assert.equal(a.children[1].hidden,false);
 b.children[0].children[0].handlers.click();
 assert.equal(a.children[1].hidden,true);assert.equal(b.children[1].hidden,false);
 get('integrations-next').handlers.click();
 assert.equal(get('integrations-page-range').textContent,'9–16 of 27');
 assert.equal(items.children.length,8);
 get('integration-search').value='tool26';
 get('integration-search').handlers.input();
 assert.equal(get('integrations-page-range').textContent,'1–1 of 1');
 assert.equal(items.children.length,1);
 const inspect=()=>items.children[0].children[1].children.find(x=>x.className==='integration-actions').children.map(x=>x.textContent);
 assert.ok(!inspect().includes('Check installed'));
 assert.ok(!inspect().includes('Return to deployment plan'));
 confirmed=['tool26'];handlers['drydock:plan-memory-changed']();
 assert.ok(inspect().includes('Check installed'));
 assert.ok(inspect().includes('Return to deployment plan'));
 assert.equal(items.children[0].children[0].children[1].textContent,'In plan');
 assert.equal(get('integration-pin-count').textContent,'Pinned (1)');
 confirmed=[];handlers['drydock:plan-memory-changed']();
 assert.ok(!inspect().includes('Check installed'));
 assert.equal(get('integration-pin-count').textContent,'Pinned');
});

test('Terminal tab opens before shell startup and restoring an existing shell does not launch another',()=>{
 const app=file('app.js'), bench=file('workbench.js');
 const events=[];
 const start=app.indexOf('function openWorkspaceTerminal(){');
 const end=app.indexOf("for(const choice",start);
 const controls={};
 vm.runInNewContext(app.slice(start,end),{
  selectWorkspaceTab:name=>events.push(name),
  activateDrydockShell:()=>events.push('shell'),
  document:{getElementById:id=>({focus:()=>events.push('focused'),addEventListener:(_event,run)=>{controls[id]=run;}})}
 });
 controls['terminal-tab']();
 assert.deepEqual(events,['terminal','focused','shell']);
 const shellStart=bench.search(/ openDefaultShell=\(\)=>\{\r?\n  if\(activeTab/);
 const shellEnd=bench.indexOf(" document.addEventListener('drydock:ssh-profile-forgotten'",shellStart);
 assert.ok(shellStart>=0&&shellEnd>shellStart,'Terminal handler not found');
 const fn=bench.slice(shellStart,shellEnd);
 let opened=0,shown=0;
 vm.runInNewContext("let openDefaultShell;"+fn+";openDefaultShell();",{
  activeTab:'terminal',manualShellButton:{disabled:false},manualShellActive:true,note(){},
  showManualShell(on){assert.equal(on,true);shown++;},openShell(){opened++;}
 });
 assert.equal(shown,1);assert.equal(opened,0);
});

test('window frame stays separate from scrolling and Drafts stays file-first',()=>{
 const style=file('workspace-polish.css'), html=file('index.html');
 assert.match(style,/body\.drydock-workbench-page #project-workspace\s*\{\s*position:fixed;inset:0;[^}]*overflow:clip/);
 assert.match(html,/<body class="drydock-workbench-page">/);
 assert.doesNotMatch(html,/Common deployment tools/);
 assert.match(html,/<template id="deployment-file-icons">[\s\S]*?data-tool="docker"[\s\S]*?data-tool="jenkins"/);
 assert.doesNotMatch(html,/Examples only\. Your saved drafts appear in the list below\./);
 assert.doesNotMatch(html,/deploy-compose-sample/);
});

test('Terminal is in the header immediately before the sidebar toggle, and Progress closes before Plan',()=>{
 const html=file('index.html');
 const toolbar=html.slice(html.indexOf('class="workbench-top-actions"'),html.indexOf('class="workbench-actions"'));
 assert.ok(toolbar.indexOf('id="terminal-tab"')>=0);
 assert.doesNotMatch(html,/id="terminal-toggle"/);
 assert.ok(toolbar.indexOf('id="terminal-tab"')<toolbar.indexOf('id="sidebar-toggle"'));
 assert.match(html,/id="milestone-stage-list"><\/div><\/div><div id="map-plan-view"/);
 assert.match(html,/id="map-plan-view"[\s\S]*?id="milestone-chat-next"[^>]*>Continue in Chat\s+<svg[^>]*aria-hidden="true"/);
});

test('panel actions stay grouped, guide text stays visible, and sidebars keep native scrolling',()=>{
 const html=fs.readFileSync('cmd/drydock/web/index.html','utf8');
 const app=fs.readFileSync('cmd/drydock/web/app.js','utf8');
 const scroll=fs.readFileSync('cmd/drydock/web/scroll-controls.js','utf8');
 assert.match(html,/class="project-file-shortcuts workbench-action-row"[^>]*>[\s\S]*?id="project-start-chat" class="rail-action workbench-primary"/);
 assert.match(html,/class="integration-hero-actions workbench-action-row"[^>]*>[\s\S]*?id="integration-browse" class="rail-action workbench-primary"/);
 assert.match(html,/class="gate-actions workbench-action-row"[^>]*>[\s\S]*?id="tools-next-step" class="rail-action workbench-primary"/);
 assert.match(html,/class="about-footer-actions workbench-action-row"[^>]*>[\s\S]*?id="about-open-tools" class="rail-action workbench-primary"/);
 assert.match(html,/id="server-status-empty"[\s\S]*?<details id="server-status"[^>]*hidden>/);
 assert.match(html,/id="waterfall-summary" class="workbench-disclosure"/);
 assert.match(html,/Choose a provider<\/strong><\/span><svg class="workbench-chevron"/);
 assert.match(app,/emptyServerStatus\.hidden=true;\s*waterfall\.hidden=false;/);
 assert.doesNotMatch(scroll,/'workspace-sidebar'|'btw-guide'|'setup-guide'/);
});

test('the final model script cannot swallow the workspace body',()=>{
 const html=fs.readFileSync('cmd/drydock/web/index.html','utf8');
 assert.match(html,/<script src="\/model-providers\.js(?:\?[^"\s<>]+)?" defer><\/script><\/head>\s*<body\b[^>]*>/);
});

test('Models sits beside Cloud while About lives in the footer with Help',()=>{
 const html=file('index.html');
 const rail=html.match(/<nav class="workbench-actions"[^>]*>(.*?)<\/nav>/s)?.[1]||'';
 assert.doesNotMatch(rail,/about-toggle/);
 assert.deepEqual([...rail.matchAll(/data-panel-toggle="([^"]+)"/g)].map(x=>x[1]).slice(-4),['cloud','models','status','settings']);
 assert.match(html,/<div class="workbench-status">[\s\S]*?id="about-toggle"[\s\S]*?<\/button>\s*<button type="button" id="help-launcher"/);
});
