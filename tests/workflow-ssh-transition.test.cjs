const test=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
const vm=require('node:vm');
const {workflowSourceRequest,workflowNeedsSource,workflowLocalImport}=require('../cmd/drydock/web/workflow-chat.js');

function slice(file,start,end){
 const js=fs.readFileSync(path.join(__dirname,'../cmd/drydock/web',file),'utf8');
 const from=js.indexOf(start),to=js.indexOf(end,from);
 assert.ok(from>=0&&to>from);
 return js.slice(from,to);
}

test('SSH completion continues exactly one interface and ignores stale project selections',async()=>{
 const connect=slice('ssh-setup.js','async function runConnection(',' const guides=');
 const begin=slice('workflow.js','function beginSSH(',' async function useSSH(');
 for(const mode of ['workflow','classic','standalone','switched','failed']){
  const events=[];
  const report={target:'server',reachable:mode!=='failed',ready:true,sshScope:'scope',sshAuth:'key'};
  const ctx={
   testing:false,checkingTarget:false,project:{},profileStatus:new Map(),savedViews:new Map(),
   window:{},guide:{open:false},thread:{},renderSavedProfile(){},
   selected:'first',views:{intent:1},
   targetIntent:mode==='standalone'?false:{project:'first',provider:'server',intent:1},
   checkTarget:async()=>{if(mode==='switched')ctx.selected='second';return report;},
   target:async r=>{assert.equal(r,report);events.push('workflow');},
   newChat:()=>events.push('chat'),notice:()=>events.push('error'),
   showMessage:()=>{events.push('receipt');return {dataset:{}};},
   continueAfterTarget:()=>events.push('classic')
  };
  vm.runInNewContext(begin+connect,ctx);
  if(mode!=='classic')ctx.window.drydockFlow={beginSSH:ctx.beginSSH};
  await ctx.runConnection('server',{Saved:true,Scope:'scope',Auth:'key'});
  assert.deepEqual(events,mode==='classic'?['receipt','classic']:mode==='workflow'?['workflow','chat']:[],mode);
  assert.equal(ctx.testing,false);
 }
});

test('the codebase prompt follows the active project and source imports can finish without a model',()=>{
 const p={Target:{target:'server'},Config:{Goal:'deploy'},Status:'planning',Steps:[{ID:'infra',State:'verified'},{ID:'github',State:'planned'},{ID:'build',State:'planned'}]};
 assert.equal(workflowNeedsSource(p),true);
 for(const patch of [{Target:null},{Snapshot:'commit'},{Config:{Goal:'setup'}},{Status:'paused'},{Active:'host'},{Review:{}}])assert.equal(workflowNeedsSource({...p,...patch}),false);
 p.Snapshot='commit';p.Steps[1].State='verified';
 for(const ready of ['checking','false'])assert.equal(workflowLocalImport(p,ready),true);
 assert.equal(workflowLocalImport(p,'true'),false);
 assert.equal(workflowLocalImport({...p,Target:{target:'local'}},'false'),false);
 p.Steps[2].ID='host';
 assert.equal(workflowLocalImport(p,'false'),false);
});

test('source commands only open the matching picker',()=>{
 assert.equal(workflowSourceRequest('choose project source'),'choose');
 assert.equal(workflowSourceRequest('Add GitHub repo'),'github');
 assert.equal(workflowSourceRequest('Import project ZIP'),'zip');
 for(const msg of ['open https://github.com/octocat/Hello-World','import zip and deploy','choose source and run','open github settings'])assert.equal(workflowSourceRequest(msg),'');
});
