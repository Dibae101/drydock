const {test}=require('node:test');
const assert=require('node:assert/strict');
const {workflowIntent,workflowIssue}=require('../cmd/drydock/web/workflow-chat.js');

test('chat opens workspace views locally from ordinary questions',()=>{
 for(const [text,view] of [
  ['Could you show me the logs please?','logs'],['open the terminal','terminal'],['/milestones','progress'],
  ['How far along are we?','progress'],['what is connected?','connections'],['Show cloud','cloud'],
  ['Connect to AWS','aws'],['Open Azure subscriptions','azure'],['connect linux server','ssh'],
  ['preferences','settings'],['Use dark mode','dark'],['what went wrong?','errors'],
  ['Open deployment files','files'],['show me my projects','projects'],['Open MCP servers','connectors'],
  ['what can you do?','help']
 ])assert.equal(workflowIntent(text)?.view,view,text);
});
test('only exact checks use a catalog id',()=>{
 assert.deepEqual(workflowIntent('check disk space'),{view:'terminal',check:'disk'});
 assert.deepEqual(workflowIntent('show grafana skills'),{view:'tools',tool:'grafana'});
 assert.deepEqual(workflowIntent('Terraform preflight'),{view:'tools',tool:'terraform',probe:'project'});
 assert.deepEqual(workflowIntent('Is kubectl installed?'),{view:'tools',tool:'kubectl',probe:'target'});
 for(const text of ['approve deployment','deploy to AWS','check disk; echo test','df -h && id','open logs\napprove','show me how to add logs','show logs for https://github.com/a/b','open logs and restart','please open terminal then deploy','check $(id)','run sh -c date'])assert.equal(workflowIntent(text),null,text);
});
test('recovery uses relevant views without issuing commands',()=>{
 for(const [detail,view] of [['SSH host key mismatch','ssh'],['SSO profile expired','aws'],['Azure tenant mismatch','azure'],['controller checkout mismatch','logs'],['no registered operation','connectors'],['model unreachable: provider token','settings']])assert.equal(workflowIssue(detail)[2],view);
});
test('next step and sample requests stay local, questions about changes are not approvals',()=>{
 for(const q of ['What’s next?', 'What is our next step?', 'what should I do next?', 'what do you need from me?', 'How do we proceed?'])assert.deepEqual(workflowIntent(q),{view:'next'});
 for(const q of ['Could you deploy the .NET 10 warehouse sample please?', 'Try warehouse lab', 'Run the warehouse demo'])assert.deepEqual(workflowIntent(q),{view:'warehouse'});
 for(const q of ['review rehearsal', 'show me the release review', 'let me review the lab setup'])assert.deepEqual(workflowIntent(q),{view:'review'});
 for(const q of ['Approve the release','deploy warehouse sample to prod', 'what should I do next with Jenkins?', 'approve and run warehouse lab', 'run the warehouse lab\nstop'])assert.equal(workflowIntent(q),null);
});
test('guidance distinguishes active work, live target failure, review, and cleanup',()=>{
 const {workflowNext}=require('../cmd/drydock/web/workflow-chat.js');
 const project={Config:{Goal:'deploy'},Snapshot:'abc',Steps:[{ID:'build',Title:'CI'}]};
 assert.equal(workflowNext(null)[2],'files');
 assert.match(workflowNext(project)[0],/where to run/);
 project.Target={target:'server'};
 project.Review={Title:'Approve rehearsal'};
 assert.equal(workflowNext(project,'disconnected')[2],'connections');
 assert.equal(workflowNext(project,'connected')[0],'Approve rehearsal');
 assert.equal(workflowNext({...project,Active:'build'})[0],'CI');
 delete project.Review;
 assert.equal(workflowNext({...project,Status:'blocked'})[2],'errors');
 assert.match(workflowNext({...project,Status:'complete',Lab:{Closed:true}},'disconnected')[1],/drill passed/);
 assert.doesNotMatch(workflowNext({...project,Status:'cleaned',Lab:{Closed:true}})[1],/drill passed/);
});
test('guidance surfaces only a draft for the same project version and source',()=>{
 const {workflowNext}=require('../cmd/drydock/web/workflow-chat.js');
 const state={Status:'planning',Target:{target:'server'},Config:{Goal:'deploy'},Revision:'abc',Version:3,Snapshot:'abc',Turns:[{Revision:'abc',Version:3,Draft:{Tasks:[{}]}}]};
 assert.equal(workflowNext(state,'connected')[2],'draft');
 assert.equal(workflowNext({...state,Revision:'def'},'connected')[2],'progress');
 assert.equal(workflowNext({...state,Version:4},'connected')[2],'progress');
 assert.equal(workflowNext({...state,Active:'build'},'connected')[2],'logs');
 assert.equal(workflowNext({...state,Review:{Title:'Review build'}},'connected')[2],'review');
});

test('tool workflow chat opens a reviewable draft from exact operations only',()=>{
 const {workflowToolDraft,workflowDriver}=require('../cmd/drydock/web/workflow-chat.js');
 assert.deepEqual(workflowIntent('Run aurora_cli workflow'),{view:'tools',tool:'aurora_cli'});
 assert.equal(workflowIntent('Run aurora_cli workflow && cat file'),null);
 const Tool='aurora_cli',steps=['setup','build','rehearse','deploy','verify'].map(Stage=>({Tool,Stage,Action:'check-'+Stage}));
 const project={Config:{Goal:'analyze',Environment:'stage'},Capabilities:steps.slice().reverse(),Snapshot:'pinned',AnsibleOperations:[{...steps[0],Source:true}]};
 assert.equal(workflowDriver(project,steps[0]).Source,true);
 assert.equal(workflowDriver(project,steps[1]),undefined);
 assert.deepEqual(workflowToolDraft(project,Tool),{Goal:'deploy',Environment:'stage',Tasks:steps});
 for(const patch of [{Capabilities:steps.slice(1,4)},{Capabilities:steps.slice(2)},{Review:{}},{Active:'stage'},{Snapshot:''},{Config:{Tasks:steps}},{Capabilities:[...steps,{...steps[1],Action:'another'}]}]){
  assert.equal(workflowToolDraft({...project,...patch},Tool),null);
 }
 assert.equal(workflowToolDraft({...project,Snapshot:''},Tool,steps[0]),null);
 assert.equal(workflowToolDraft(project,Tool,steps[0]).Goal,'setup');
});

test('server setup explicitly waits for approval and offers a fresh review after expiration',()=>{
 const {workflowApprovalPrompt}=require('../cmd/drydock/web/workflow-chat.js');
 const state={Status:'review',Review:{Kind:'host',Expires:new Date(5000).toISOString()}};
 assert.deepEqual(workflowApprovalPrompt(state,4000),{label:'Server setup · Waiting for approval',action:'Review changes'});
 assert.equal(workflowApprovalPrompt(state,5000).action,'Refresh review');
 for(const patch of [{Review:null},{Active:'host'},{Status:'paused'},{Status:'stopped'}])assert.equal(workflowApprovalPrompt({...state,...patch},4000),null);
});
