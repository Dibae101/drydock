const {test}=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
const {workflowRoadmap,roadmapMark}=require('../cmd/drydock/web/workflow-roadmap.js');
const {workflowIntent,workflowGuides,workflowSuggestionHelp}=require('../cmd/drydock/web/workflow-chat.js');

const step=(ID,State='planned',Tool='')=>({ID,State,Tool});
const stages=()=>[step('infra'),step('github'),step('build','planned','jenkins'),step('rehearsal','planned','docker'),step('release','planned','docker')];

test('roadmap and diagram requests stay local and cannot execute changes',()=>{
 for(const text of ['show roadmap','Open the roadmap','Show me a visual roadmap','show my deployment roadmap in chat','road map','/roadmap','draw a workflow diagram','Can I see the workflow roadmap?']){
  assert.deepEqual(workflowIntent(text),{view:'progress'},text);
 }
 for(const text of ['open roadmap and deploy','draw the workflow diagram and approve','select Azure and release'])assert.equal(workflowIntent(text),null);
});
test('a tool choice is distinct from a verified step',()=>{
 const s={Config:{CI:'jenkins',Build:'dotnet'},Steps:stages()};
 assert.deepEqual(workflowRoadmap(null).map(x=>x.status),['ready','locked','locked','locked','locked']);
 assert.equal(workflowRoadmap(s)[2].locked,true);
 s.Target={target:'aws',os:'Ubuntu',reachable:true};s.Steps[0].State='verified';
 assert.equal(workflowRoadmap(s)[0].tools[0].mark,'/tool-marks/amazonwebservices.svg');
 assert.equal(workflowRoadmap(s)[1].status,'ready');
 s.Snapshot='code';s.Repo='example/project';s.Files=[{Path:'README.md'}];s.Steps[1].State='verified';
 const build=workflowRoadmap(s)[2];
 assert.equal(build.status,'ready');assert.equal(build.tools[0].label,'Jenkins');
 assert.equal(workflowRoadmap(s)[1].tools[0].id,'github');
 assert.match(workflowRoadmap(s)[1].where,/example\/project/);
 for(const status of ['running','review','unknown','failed','restored','blocked']){
  s.Steps[2].State=status;
  const nodes=workflowRoadmap(s);
  assert.equal(nodes[2].status,status);
  assert.equal(nodes[3].locked,true);
  assert.match(nodes[3].blocker,/Build & test/);
 }
 s.Steps[2].State='verified';
 assert.equal(workflowRoadmap(s)[3].status,'ready');
 s.Repo='';assert.equal(workflowRoadmap(s)[1].tools[0].id,'zip');
 s.Steps[0].State='planned';
 assert.equal(workflowRoadmap(s)[3].locked,true);
 assert.match(workflowRoadmap(s)[3].blocker,/Infrastructure/);
});
test('only actual workflow stages appear for analysis, custom steps and lab cleanup',()=>{
 const t={Stage:'verify',Tool:'fresh-probe',Action:'ready'};
 const s={Config:{Goal:'analyze'},Steps:[step('github')]};
 assert.deepEqual(workflowRoadmap(s).map(n=>n.kind),['github']);
 s.Config.Tasks=[t];s.Steps=[step('tool-01','planned','fresh-probe')];
 assert.match(workflowRoadmap(s)[0].access,/Connect/);
 s.Capabilities=[t];
 assert.equal(workflowRoadmap(s)[0].access,'');
 assert.match(workflowRoadmap(s)[0].tools[0].purpose,/ready/);
 s.Config={Warehouse:true};s.Steps=[step('github','verified'),step('verify'),step('release'),step('destroy','review','ansible')];
 s.Review={Kind:'destroy'};s.Snapshot='zip';
 const nodes=workflowRoadmap(s);
 assert.equal(nodes[0].tools[0].id,'sample');
 assert.deepEqual(nodes[1].tools.map(t=>t.id),['prometheus','grafana','postgres']);
 assert.equal(nodes.at(-1).current,true);
 assert.equal(nodes.at(-1).locked,false);
});
test('logo paths are local and allowlisted, with a safe fallback for custom tools',()=>{
 for(const id of ['github','jenkins','docker','aws','azure','kubectl','kubernetes','prometheus','grafana','ansible','terraform','postgres']){
  const mark=roadmapMark(id);
  assert.ok(mark.endsWith('.svg'));
  assert.ok(fs.existsSync(path.join(__dirname,'../cmd/drydock/web',mark)),mark);
 }
 assert.equal(roadmapMark('../../folder'),'');
 assert.equal(roadmapMark('https://example.org/a.svg'),'');
 assert.equal(roadmapMark('constructor'),'');
 assert.equal(roadmapMark('local',{os:'macOS'}),'/tool-marks/apple.svg');
});
test('step help and chat suggestions use short descriptions',()=>{
 for(const [label,...bullets] of Object.values(workflowGuides)){
  assert.ok(bullets.length>=2&&bullets.length<=3,label);
  for(const point of bullets)assert.ok(point.length<=85,point);
 }
 assert.match(workflowSuggestionHelp('What should I do next?'),/next step/);
 assert.match(workflowSuggestionHelp('How can I roll back?'),/previous version/);
});
