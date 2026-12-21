const test=require('node:test');
const assert=require('node:assert/strict');
const vm=require('node:vm');
const fs=require('node:fs');
const code=fs.readFileSync('cmd/drydock/web/editor.js','utf8');
const path='deploy/compose.yaml';
function runtime(initial=null){
 const data=new Map(initial===null?[]:[['drydock.server-drafts.v1',initial]]);
 const deploymentFiles=new Map([[path,{content:'trusted original',status:'Built-in',name:'compose.yaml',path}]]);
 const stub={addEventListener(){}};
 const sandbox=vm.createContext({deploymentFiles,
  document:{getElementById:()=>stub,addEventListener(){}},
  localStorage:{getItem:key=>data.get(key)??null,setItem:(key,value)=>data.set(key,value)}});
 vm.runInContext(code,sandbox);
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
 e=runtime(e.data.get('drydock.server-drafts.v1'));
 assert.equal(e.eval('visibleServerDrafts().get("deploy/compose.yaml").content'),'local edit');
 e.eval('writeServerDraft("deploy/compose.yaml",null)');
 assert.equal(e.eval('visibleServerDrafts().has("deploy/compose.yaml")'),false);
 assert.equal(e.deploymentFiles.get(path).content,'trusted original');
});
test('draft saves refuse to overwrite a newer version from another tab',()=>{
 const e=runtime();
 e.data.set('drydock.server-drafts.v1','[["deploy/compose.yaml","newest"]]') ;
 assert.throws(()=>e.eval('writeServerDraft("deploy/compose.yaml","stale")'),/another tab/);
 assert.match(e.data.get('drydock.server-drafts.v1'),/newest/);
});
