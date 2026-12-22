const test=require('node:test');
const assert=require('node:assert/strict');
const vm=require('node:vm');
const fs=require('node:fs');
const code=fs.readFileSync('cmd/drydock/web/editor.js','utf8');
const path='deploy/compose.yaml';
const scope='drydock.server-drafts.v2:'+JSON.stringify(['local','local','']);
function runtime(initial=null){
 const data=new Map(initial===null?[]:[[scope,initial]]);
 const deploymentFiles=new Map([[path,{content:'trusted original',status:'Built-in',name:'compose.yaml',path}]]);
 const stub={addEventListener(){}};
 const sandbox=vm.createContext({Event,deploymentFiles,openTabs:new Map(),activeTab:'chat',
  document:{getElementById:()=>stub,addEventListener(){},dispatchEvent(){}},
  localStorage:{getItem:key=>data.get(key)??null,setItem:(key,value)=>data.set(key,value),removeItem:key=>data.delete(key)}});
 vm.runInContext(code,sandbox);
 vm.runInContext("renderDraftTree=()=>{}; draftProfiles={local:'local'}; selectDraftScope('local','',true);",sandbox);
 return {eval:source=>vm.runInContext(source,sandbox),data,deploymentFiles};
}
test('server file drafts accept only bounded deploy paths',()=>{
 const e=runtime();
 for(const x of ['../deploy/a.yaml','deploy/../a.yaml','deploy/.env','deploy/ab//x','deploy/ab\\x','/deploy/a','README.md','deploy/'+ 'x'.repeat(100)])
  assert.equal(e.eval('validServerDraftPath('+JSON.stringify(x)+')'),false,x);
 assert.equal(e.eval('validServerDraftPath("deploy/ansible/docker-runner.yaml")'),true);
});
test('drafts and deletions survive reopening without changing the original',()=>{
 let e=runtime();
 e.eval('writeServerDraft("deploy/compose.yaml","local edit")');
 assert.equal(e.eval('visibleServerDrafts().get("deploy/compose.yaml").content'),'local edit');
 assert.equal(e.deploymentFiles.get(path).content,'trusted original');
 e=runtime(e.data.get(scope));
 assert.equal(e.eval('visibleServerDrafts().get("deploy/compose.yaml").content'),'local edit');
 e.eval('writeServerDraft("deploy/compose.yaml",null)');
 assert.equal(e.eval('visibleServerDrafts().has("deploy/compose.yaml")'),false);
 assert.equal(e.deploymentFiles.get(path).content,'trusted original');
});
test('draft saves refuse to overwrite a newer version from another tab',()=>{
 const e=runtime();
 e.data.set(scope,'[["deploy/compose.yaml","newest"]]') ;
 assert.throws(()=>e.eval('writeServerDraft("deploy/compose.yaml","stale")'),/another tab/);
 assert.match(e.data.get(scope),/newest/);
});

test('a saved target name does not unlock file writes until the connection is verified',()=>{
 const e=runtime();
 e.eval("selectDraftScope('local','',false);");
 assert.throws(()=>e.eval('writeServerDraft("deploy/compose.yaml","not yet")'),/verify its connection/);
 assert.equal(e.data.size,0);
 e.eval("selectDraftScope('local','',true);");
 e.eval('writeServerDraft("deploy/compose.yaml","verified draft");');
 assert.match(e.data.get(scope),/verified draft/);
 e.eval("selectDraftScope('','',false);");
 assert.throws(()=>e.eval('writeServerDraft("deploy/compose.yaml","not here")'),/verify its connection/);
});

test('saved drafts stay hidden until their target verifies, without deleting them',()=>{
 const saved='[["deploy/test.md","keep this file"]]';
 const e=runtime(saved);
 e.eval("selectDraftScope('local','',false);");
 assert.equal(e.eval('visibleServerDrafts().size'),0);
 assert.equal(e.data.get(scope),saved);
 e.eval("selectDraftScope('local','',true);");
 assert.equal(e.eval('visibleServerDrafts().get("deploy/test.md").content'),'keep this file');
 e.eval("selectDraftScope('azure','',false);");
 assert.equal(e.eval('visibleServerDrafts().size'),0);
 e.eval("selectDraftScope('local','',true);");
 assert.equal(e.eval('visibleServerDrafts().get("deploy/test.md").content'),'keep this file');
});
