const {test}=require('node:test');
const assert=require('node:assert/strict');
const {allowedRequest}=require('../desktop/tool-view.cjs');
const {workflowIntent}=require('../cmd/drydock/web/workflow-chat.js');
const {toolActivity}=require('../cmd/drydock/web/tool-workspace.js');

test('tool viewer opens by explicit request and does not interpret edit instructions as navigation',()=>{
 assert.deepEqual(workflowIntent('Open Jenkins in the browser'),{view:'browser',tool:'jenkins',guided:false});
 assert.deepEqual(workflowIntent('Guide me through Grafana'),{view:'browser',tool:'grafana',guided:true});
 assert.equal(workflowIntent('Open Docker CLI').tool,'docker');
 assert.equal(workflowIntent('show my running containers').check,'docker-containers');
 for(const sentence of ['restart Jenkins','show Jenkins and build','Open http://localhost:8080','open Docker; docker stop xyz','show the Jenkins token'])assert.equal(workflowIntent(sentence),null);
});

test('isolated viewer is same-origin in both modes and blocks changes in view mode',()=>{
 const origin='http://127.0.0.1:51001';
 const check=(p,method='GET',edit=false,type='mainFrame')=>allowedRequest({url:new URL(p,origin).href,resourceType:type,method},origin,edit);
 assert.ok(check('/login'));
 assert.ok(check('/js/tool.js','GET',false,'script'));
 assert.ok(!check('/job/a/build','POST'));
 assert.ok(!check('/logout','GET',false,'xhr'));
 assert.ok(!check('/job/a/build','GET'));
 assert.ok(check('/job/a/build','POST',true));
 for(const edit of [true,false]){
  for(const path of ['http://127.0.0.1:8766/','https://example.org/','file:///tmp/page','javascript:alert(1)','http://user@127.0.0.1:51001/'])assert.ok(!check(path,'GET',edit),path);
  assert.ok(!check('/','GET',edit,'subFrame'));
 }
});

test('recorded tool activity is scoped to this run and only uses reviewed event kinds',()=>{
 const p={Config:{Warehouse:true},Run:'new',Events:[
  {Run:'old',Step:'build',Kind:'step',Text:'another project'},
  {Run:'new',Step:'build',Kind:'running',Text:'Run tests'},
  {Run:'new',Step:'build',Kind:'output',Text:'private'},
  {Run:'new',Step:'cluster',Kind:'command',Text:'Check cluster'}
 ]};
 assert.deepEqual(toolActivity(p,'jenkins').map(e=>e.Text),['Run tests']);
 assert.deepEqual(toolActivity(p,'docker').map(e=>e.Text),['Check cluster']);
});

test('skill dashboard links require a verified step in the current workflow',()=>{
 const {verifiedDashboards}=require('../cmd/drydock/web/tool-workspace.js');
 const project={ExecutionPins:{'tool-01':{DashboardPort:7878}},Steps:[{ID:'tool-01',State:'verified',Tool:'aurora'}]};
 assert.deepEqual(verifiedDashboards(project),[{tool:'aurora',port:7878}]);
 for(const State of ['failed','unknown','restored','running','planned'])assert.deepEqual(verifiedDashboards({...project,Steps:[{ID:'tool-01',State}]}),[]);
 assert.deepEqual(verifiedDashboards({...project,Steps:[...project.Steps,{State:'restored'}]}),[]);
});
