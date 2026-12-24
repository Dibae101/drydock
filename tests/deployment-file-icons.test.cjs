'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const vm=require('node:vm');
const fs=require('node:fs');
const script=fs.readFileSync('cmd/drydock/web/editor.js','utf8');
const start=script.indexOf('function deploymentFileTool(');
const lookup=vm.runInNewContext(script.slice(start,script.indexOf('function deploymentFileIcon(',start))+'\ndeploymentFileTool');
test('deployment logos follow recognizable filenames and paths, not all YAML',()=>{
 for(const [path,tool] of [
  ['deploy/Dockerfile','docker'],['deploy/compose.override.yaml','docker'],['deploy/Jenkinsfile','jenkins'],
  ['deploy/terraform/main.tf','terraform'],['deploy/ansible/setup.yaml','ansible'],['deploy/k8s/service.yml','kubernetes'],
  ['deploy/github-actions.yaml','github-actions'],['deploy/custom.yaml',''],['deploy/readme.md','']
 ])assert.equal(lookup(path),tool,path);
 assert.match(script,/decorateTreeRow\(button,file.name,false,tool\)/);
});
