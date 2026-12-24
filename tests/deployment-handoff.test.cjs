'use strict';
const test=require('node:test');
const assert=require('node:assert/strict');
const {deploymentReadinessContext:context,deploymentReadinessSummary:summary}=require('../cmd/drydock/web/deployment-handoff.js');
const project={repo:'owner/project',repoFresh:true,target:'server',probe:{reachable:true,sshScope:'profile',sshAuth:'agent'}};
const flow={memory:{decisions:{delivery:'docker',build:'jenkins','jenkins-host':'same-server'}}};
const rows=[{id:'jenkins-service',status:'completed',output:'Jenkins system service: active'},{id:'runtimes',status:'completed',output:'git: found'}];
test('readiness is bound to the exact repo, revision, SSH identity and selected setup',()=>{
 const c=context(project,flow,'rev-one');
 assert.ok(c.docker&&c.jenkinsHere);
 assert.notEqual(c.key,context(project,flow,'rev-two').key);
 assert.notEqual(c.key,context({...project,probe:{...project.probe,sshScope:'other'}},flow,'rev-one').key);
 assert.equal(context({...project,probe:{reachable:true}},flow,'rev-one'),null);
 assert.equal(context({...project,repoFresh:false},flow,'rev-one'),null);
});
test('successful command execution does not mean Docker or Jenkins is present',()=>{
 const c=context(project,flow,'rev-one');
 assert.equal(summary(c,{state:'simulated'},[{id:'jenkins-service',status:'completed',output:'Jenkins system service: not verified'},{id:'runtimes',status:'completed',output:'git: not found'}]).length,3);
 assert.deepEqual(summary(c,{state:'installed'},rows),[]);
 assert.match(summary({...c,jenkinsHere:false},{state:'installed'},rows)[0],/actually run/);
});

const fs=require('node:fs');
const vm=require('node:vm');
const code=fs.readFileSync(require.resolve('../cmd/drydock/web/deployment-handoff.js'),'utf8');
function chatFixture(response){
 const calls=[],messages=[],terminal=[],feedback=[],milestones=[];
 const node=()=>({querySelector(){return this;},addEventListener(){}});
 const supply={
  document:{},setInterval,clearInterval,window:{drydockWorkflow:{chatContext:()=>flow},drydockMilestones:{begin(name,revision){milestones.push([name,'running',revision]);return status=>milestones.push([name,status,revision]);}}},project:{...project},
  planningSourceRevision:()=>supply.revision,revision:'a'.repeat(40),thread:{},lane:{deployment:{busy:false}},
  showMessage(_t,role,text){const m=node();m.textContent=text;messages.push(m);return m;},
  add(_tag,text){const m=node();m.textContent=text;messages.push(m);return m;},appendCodeBlock(){},
  beginDrydockTerminal(){return 'log';},writeDrydockTerminal(_log,text){terminal.push(text);},
  async talk(_mode,_request,_thread,opts){feedback.push(opts);},
  async localPost(path,body){calls.push({path,body:{...body}});return response(path,body);}
 };
 vm.runInNewContext(code,supply);
 return {send:supply.window.drydockDeploymentHandoff.handleChat,calls,messages,terminal,feedback,milestones,supply};
}
test('package setup is catalog-driven, reviews warnings, and needs specific one-use approval',async()=>{
 const f=chatFixture(path=>path.endsWith('/plan')?
  {State:'awaiting-approval',Detail:'Review',ID:'plan',Digest:'hash',Package:'caddy=1',Host:'host',Recipe:'fixed',Warning:'May start HTTP'}:
  {State:'verified',Detail:'Package verified',Terminal:[{Text:'Checked version'}]});
 await f.send('Prepare tool setup caddy');
 assert.deepEqual(f.calls,[{path:'/api/integrations/plan',body:{Target:'server',ID:'caddy',Profile:'profile',Auth:'agent'}}]);
 assert.ok(f.messages.some(m=>m.textContent==='May start HTTP'));
 await f.send('Approve tool setup nginx');
 assert.equal(f.calls.length,1);
 await f.send('Approve tool setup caddy');
 await f.send('Approve tool setup caddy');
 assert.equal(f.calls.length,2);
 assert.equal(f.calls[1].path,'/api/integrations/approve');
 assert.deepEqual(f.terminal,['Checked version']);
 assert.equal(f.feedback.length,1);
 assert.equal(f.feedback[0].runnerEvidence.outcome,'verified');
});
test('registered rehearsal and release use separate approvals and refuse stale project context',async()=>{
 const expiry=new Date(Date.now()+60000).toISOString();
 const f=chatFixture(path=>{
  if(path==='/api/agent/rehearsal/preview')return {Expires:expiry,Ticket:'test',Destination:'selected host',Image:'image'};
  if(path==='/api/agent/rehearsal/run')return {Status:'passed',CleanupVerified:true};
  if(path==='/api/agent/service-release/preview')return {Expires:expiry,Ticket:'apply',Plan:{Destination:'selected host',Service:'service',Candidate:'next',Previous:'before',Image:'image'}};
  if(path==='/api/agent/service-release/apply')return {Status:'previous-verified'};
  throw Error('Unexpected request');
 });
 await f.send('Prepare rehearsal');
 assert.equal(f.calls.length,1);
 await f.send('yes, deploy this');
 assert.equal(f.calls.length,1);
 await f.send('Approve rehearsal');
 assert.ok(f.messages.some(m=>/No deployment ran/.test(m.textContent)));
 await f.send('Prepare private release');
 f.supply.revision='b'.repeat(40);
 await f.send('Approve private release');
 assert.equal(f.calls.length,3);
 f.supply.revision='a'.repeat(40);
 await f.send('Prepare private release');
 await f.send('Approve private release');
 assert.equal(f.calls[4].body.ticket,'apply');
 assert.ok(f.messages.some(m=>/previous release was restored and verified/.test(m.textContent)));
});

test('source-only checkout excludes saved drafts and requires its own approval',async()=>{
 const f=chatFixture((path)=>{
  assert.equal(path,'/api/deployment-stage/plan');
  return {Ticket:'source-review',Repo:'owner/project',Revision:'a'.repeat(40),Host:'selected host'};
 });
 f.supply.window.drydockTerminal={};
 f.supply.visibleServerDrafts=()=>{throw Error('Source-only checkout must never read drafts');};
 let runs=0;
 f.supply.streamTerminalCheck=async (payload,signal,line,endpoint)=>{
  assert.equal(endpoint,'/api/deployment-stage/run');assert.equal(payload.Ticket,'source-review');runs++;
  line('Verified source checkout: /home/user/.drydock-stage.fixture');return {Status:'completed'};
 };
 await f.send('Stage source only');
 assert.equal(f.calls[0].body.SourceOnly,true);
 assert.equal(f.calls[0].body.Files.length,0);
 await f.send('Approve staging');
 assert.equal(runs,0);
 await f.send('Stage source only');
 await f.send('Approve source checkout');
 await f.send('Approve source checkout');
 assert.equal(runs,1);
 assert.ok(f.messages.some(m=>m.textContent==='/home/user/.drydock-stage.fixture'));
});

test('the registered build has its own scope and reports an image, not a deployment',async()=>{
 const image='sha256:'+'f'.repeat(64);
 const f=chatFixture(path=>path.endsWith('/preview')?
  {Expires:new Date(Date.now()+60000).toISOString(),Ticket:'build-only',Runner:'fixture-ci',Host:'test host'}:
  {Status:'build-reported',Image:image});
 await f.send('Prepare build');
 assert.equal(f.calls.length,1);
 await f.send('Approve build');
 assert.equal(f.calls[1].path,'/api/agent/build/run');
 assert.equal(f.calls[1].body.ticket,'build-only');
 assert.ok(f.messages.some(m=>m.textContent.includes(image)&&m.textContent.includes('deployment have not run')));
 await f.send('Approve build');
 assert.equal(f.calls.length,2);
});

test('a model-proposed tool check never runs before consent and is scoped to the selected target',async()=>{
 const f=chatFixture(path=>{
  assert.equal(path,'/api/integrations/check');
  return {Status:'missing',Output:'An unfamiliar CLI was not found on this server.'};
 });
 const flow=f.supply.window.drydockDeploymentHandoff;
 flow.offerRunnerProposal({children:[]},'tool-check:fixture-ci');
 assert.equal(f.calls.length,0);
 await f.send('Run proposed check');
 assert.deepEqual(f.calls,[{path:'/api/integrations/check',body:{Target:'server',Profile:'profile',Auth:'agent',ID:'fixture-ci'}}]);
 assert.match(flow.contextNote(),/Read-only tool check/);
 await f.send('Run proposed check');
 assert.equal(f.calls.length,1);
});

test('runner status goes back to the model once, without inventing deployment success or retrying',async()=>{
 const expiry=new Date(Date.now()+60000).toISOString();
 const f=chatFixture(path=>{
  if(path.endsWith('/preview'))return {Expires:expiry,Ticket:'build-once',Host:'fixture',Runner:'registered'};
  if(path.endsWith('/run'))throw Error('Runner response unavailable');
  throw Error('Unexpected request');
 });
 await f.send('Prepare build');
 assert.equal(f.feedback.length,0);
 await f.send('Approve build');
 await f.send('Approve build');
 assert.equal(f.calls.length,2);
 assert.deepEqual(f.milestones,[['registered-build','running',f.supply.revision],['registered-build','unverified',f.supply.revision]]);
 assert.deepEqual(JSON.parse(JSON.stringify(f.feedback)),[{runnerEvidence:{kind:'build',outcome:'unverified'},echo:false}]);
 assert.ok(f.messages.some(m=>/Verify the runner status/.test(m.textContent)));
});

test('all model-requested previews use the same dispatcher, but model choices cannot reach apply',async()=>{
 const f=chatFixture(()=>({State:'blocked',Detail:'No matching install capability.'}));
 const preview=f.supply.window.drydockDeploymentHandoff.handlePreview;
 for(const id of ['tool-docker','jenkins','an-unfamiliar-tool']){
  assert.equal(await preview('Prepare tool setup '+id),true);
  assert.equal(await preview('Approve tool setup '+id),false);
 }
 assert.deepEqual(f.calls.map(c=>[c.path,c.body.ID]),[['/api/integrations/plan','tool-docker'],['/api/integrations/plan','jenkins'],['/api/integrations/plan','an-unfamiliar-tool']]);
 assert.equal(f.feedback.length,3);
 assert.ok(f.feedback.every(r=>r.runnerEvidence.kind==='tool-setup'&&r.runnerEvidence.outcome==='preview-blocked'));
 assert.equal(await preview('Approve build'),false);
 assert.equal(await preview('Approve source checkout'),false);
});
