'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const {workflowFileIndex,workflowFiles}=require('../cmd/drydock/web/workflow-files.js');
const entries=workflowFiles({
 Files:[{Path:'api/src/Main.cs'},{Path:'web/src/Main.cs',Excluded:true},{Path:'.github/workflows/check.yml'}],
 Deploy:[{Path:'deploy/environments/prod/main.tf'},{Path:'deploy/workflow.json'}],
 References:[{ID:'1',Name:'design.pdf'},{ID:'2',Name:'design.pdf'}]
});
test('explorer keeps nested folders, dotfiles and duplicate names in their original namespaces',()=>{
 const root=workflowFileIndex(entries);
 assert.equal(root.count,7);
 assert.deepEqual([...root.dirs.keys()],['source','deploy','references']);
 const source=root.dirs.get('source');
 assert.equal(source.dirs.get('.github').count,1);
 assert.equal(source.dirs.get('web').dirs.get('src').files[0].excluded,true);
 assert.equal(source.dirs.get('api').dirs.get('src').files[0].key,'source/api/src/Main.cs');
 assert.equal(root.dirs.get('deploy').files[0].key,'deploy/workflow.json');
 assert.deepEqual(root.dirs.get('references').files.map(f=>f.key),['references/1','references/2']);
});
test('matching paths retain ancestors and accurate counts, including files past the old display limit',()=>{
 assert.equal(workflowFileIndex(entries,' MAIN.CS ').dirs.get('source').count,2);
 assert.equal(workflowFileIndex(entries,'environments/prod').dirs.get('deploy').count,1);
 assert.equal(workflowFileIndex(entries,'not-a-file').count,0);
 const many=workflowFiles({Files:Array.from({length:401},(_,i)=>({Path:'__proto__/file'+i}))});
 assert.equal(workflowFileIndex(many,'file400').dirs.get('source').dirs.get('__proto__').files[0].name,'file400');
});
