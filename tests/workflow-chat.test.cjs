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
