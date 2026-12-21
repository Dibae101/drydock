const test=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
const vm=require('node:vm');
const route=vm.runInNewContext(fs.readFileSync(path.join(__dirname,'../cmd/drydock/web/target-intent.js'),'utf8')+'\ndeploymentTargetIntent');
const decision=(msg,pending)=>JSON.stringify(route(msg,pending));
const equal=(msg,pending,action,target)=>assert.equal(decision(msg,pending),JSON.stringify({action,...(target?{target}:{})}),msg);
test('typed choices use the same connection path as buttons',()=>{
 equal('I have a AWS server to connect to','aws','offer','aws');
 equal('I already have an EC2 instance we can connect to.',undefined,'offer','aws');
 equal('Connect to my Azure Linux server',undefined,'offer','azure');
 equal('I want to deploy on this computer',undefined,'offer','local');
});
test('follow-up requests stay on the chosen cloud, and checking is explicit',()=>{
 equal('How do I connect?','aws','offer','aws');
 equal('set up SSH','azure','offer','azure');
 equal('Check the saved connection','aws','check','aws');
 equal('Test my AWS SSH connection','aws','check','aws');
 equal('Choose another target','aws','choose');
 equal('Switch to Azure','aws','offer','azure');
 assert.equal(route('How do I connect?'),null);
});
test('comparisons, negation, and general questions do not select or probe a server',()=>{
 for(const msg of ['Should I use AWS or Azure?','How does AWS work?',"I don't have an AWS server","I have AWS but don't connect","What's the difference between EC2 and S3?","I use AWS at work","Do I need GitHub first?"])
  assert.equal(route(msg,'aws'),null,msg);
});
test('cloud account and managed service requests are not VM requests',()=>{
 equal('Connect my AWS account',undefined,'cloud','aws');
 equal('I want to sign in to my Azure account','aws','cloud','azure');
 equal('GKE',undefined,'cloud','gcp');
 equal('Connect to an existing Linux server',undefined,'server');
 equal('Connect to my AWS server',undefined,'offer','aws');
});
