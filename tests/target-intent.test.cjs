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

const drydockIntent=(name)=>vm.runInNewContext(fs.readFileSync(path.join(__dirname,'../cmd/drydock/web/target-intent.js'),'utf8')+'\n'+name);
test('SSH draft extracts explicitly provided details and never accepts extra command options',()=>{
 const parse=drydockIntent('sshChatDetails');
 const fields=(s)=>JSON.parse(JSON.stringify(parse(s)));
 assert.deepEqual(fields('The username is ubuntu and the IP address is 192.0.2.42.'),{host:'192.0.2.42',user:'ubuntu'});
 assert.deepEqual(fields('ssh ubuntu@192.0.2.42'),{host:'192.0.2.42',user:'ubuntu'});
 assert.deepEqual(fields('host: [2001:db8::1], port: 2222'),{host:'2001:db8::1',port:2222});
 assert.deepEqual(fields('SSH username: ubuntu'),{user:'ubuntu'});
 for(const msg of ['ssh -i key ubuntu@192.0.2.42','host: bad; echo hello','username: ubuntu or admin','host: --test','port: 65536','host: alpha host: beta'])
  assert.equal(parse(msg),null,msg);
});
test('explicit workspace navigation does not interpret execution requests as actions',()=>{
 const view=drydockIntent('chatWorkspaceIntent');
 for(const [msg,route] of [['Show me server status','status'],['Open deployment files','deployment-files'],['Open tools','tools'],['Open my project','project'],['Show cloud platforms','cloud'],['Open terminal','terminal']])
  assert.equal(view(msg),route,msg);
 for(const msg of ['Run a shell command','Open terminal and run ssh','Should I open tools?'])
  assert.equal(view(msg),'',msg);
});

test('SSH draft follows ordinary chat wording and short server confirmations',()=>{
 const parse=drydockIntent('sshChatDetails');
 const provider=drydockIntent('sshChatProvider');
 const fields=(s)=>JSON.parse(JSON.stringify(parse(s)));
 assert.deepEqual(fields('192.0.2.42 user is ubuntu'),{host:'192.0.2.42',user:'ubuntu'});
 assert.deepEqual(fields('192.0.2.42 is the ip address'),{host:'192.0.2.42'});
 assert.equal(parse('192.0.2.42 or 192.0.2.99 user is ubuntu'),null);
 assert.equal(provider('yes ec2 instance'),'aws');
 assert.equal(provider('yeah, it is an Azure VM'),'azure');
 assert.equal(provider('is an EC2 instance good?'),'');
});
test('model SSH hints cannot invent or execute anything',()=>{
 const hint=drydockIntent('groundedSSHHint');
 const plain=(v)=>JSON.parse(JSON.stringify(v));
 assert.deepEqual(plain(hint({user:'ubuntu',host:'other.example',port:2222,target:'aws'},'I log in as ubuntu on my EC2 box')), {details:{user:'ubuntu'},target:'aws'});
 assert.equal(hint({host:'192.0.2.42',user:'ubuntu'},'Should I use ubuntu?'),null);
 assert.equal(hint({host:'example.org',user:'admin'},'I log in as ubuntu'),null);
});

test('question-shaped SSH details do not stage a destination',()=>{
 const parse=drydockIntent('sshChatDetails');
 for(const msg of ['Is username: ubuntu?','host: 192.0.2.999','Should I use host: server.example?'])assert.equal(parse(msg),null,msg);
 assert.equal(parse('ssher@[2001:db8::1]').host,'2001:db8::1');
 assert.equal(drydockIntent('chatWorkspaceIntent')('Show me all my projects'),'project');
});
test('SSH draft preserves corrections, never values from another host, provider or project',()=>{
 const merge=drydockIntent('mergeSSHDraft');
 const first=merge(null,{user:'deployer'},'source-a','');
 const second=merge(first,{host:'192.0.2.20',port:2222},'source-a','aws');
 assert.equal(second.user,'deployer');
 assert.equal(merge(second,{user:'ubuntu'},'source-a','aws').host,'192.0.2.20');
 assert.equal(merge(second,{host:'192.0.2.21'},'source-a','aws').user,undefined);
 assert.equal(merge(second,{},'source-a','azure').port,undefined);
 assert.equal(merge(second,{},'source-b','aws').host,undefined);
});
test('fresh SSH turns ask for only the missing field, without older facts',()=>{
 const parse=drydockIntent('sshChatDetails');
 const fits=drydockIntent('sshDraftReplyFits');
 const merge=drydockIntent('mergeSSHDraft');
 const user=merge(null,parse('username Ubuntu'),'project','server');
 assert.equal(user.host,undefined);
 assert.equal(fits('Got Ubuntu. What is the server IP address?',user),true);
 assert.equal(fits('What is your SSH username?',user),false);
 assert.equal(fits('Use 192.0.2.20. What is your IP?',user),false);
 const ip=merge(null,parse('192.0.2.20'),'project','server');
 assert.equal(ip.user,undefined);
 assert.equal(fits('Got 192.0.2.20. What is the SSH username?',ip),true);
 assert.equal(fits('What is the hostname?',ip),false);
 assert.equal(parse('ubuntu',true,true).user,'ubuntu');
 assert.equal(parse('ubuntu'),null);
 assert.equal(parse('thanks',true,true),null);
 assert.equal(drydockIntent('sshReplyNamesAnotherIP')('Try 198.51.100.1','192.0.2.20'),true);
 const hint=drydockIntent('groundedSSHHint');
 assert.equal(hint({port:2222},'Please use port 2222').details.port,2222);
});

test('existing server intent needs no account or provider',()=>{
 equal('I have a server to deploy the application',undefined,'server');
 equal('I want to deploy the application to a server',undefined,'server');
});
test('one deployment request records multiple tools without treating questions as choices',()=>{
 const parse=drydockIntent('deploymentRecipeIntent');
 const plain=(v)=>JSON.parse(JSON.stringify(v));
 assert.deepEqual(plain(parse('i want to just deploy to the server using terraform and jenkins and docker').choices),
  {infrastructure:'terraform',build:'jenkins',delivery:'docker'});
 assert.deepEqual(plain(parse('Switch Jenkins to GitHub Actions').choices),{build:'github-actions'});
 assert.deepEqual(plain(parse('Use Kubernetes instead of Docker').choices),{delivery:'kubernetes'});
 assert.deepEqual(plain(parse('deploy without docker').choices),{delivery:'native'});
 assert.equal(parse('Can Jenkins and Docker work together?'),null);
 assert.equal(parse('use Terraform or OpenTofu').ambiguous,'infrastructure');
});
test('Django plan uses the connected target and regenerates only changed recipes',()=>{
 const derive=drydockIntent('deploymentRecipeTasks');
 const a=derive({infrastructure:'terraform',build:'jenkins',delivery:'docker'},['Django entry point (manage.py)']);
 const b=derive({infrastructure:'terraform',build:'github-actions',delivery:'docker'},['Django entry point (manage.py)']);
 assert.match(a[0].title,/Django/);
 assert.match(a[1].detail,/Keep the verified server/);
 assert.deepEqual(Array.from(a.slice(0,3),x=>x.id),Array.from(b.slice(0,3),x=>x.id));
 assert.equal(a[3].id,'build-jenkins');
 assert.equal(b[3].id,'build-github-actions');
});

test('the reported SSH shorthand retains both fields only in a connection conversation',()=>{
 const parse=drydockIntent('sshChatDetails');
 const fields=(m,s)=>JSON.parse(JSON.stringify(parse(m,s)));
 assert.deepEqual(fields('ubuntu and ip is 192.0.2.33',true),{host:'192.0.2.33',user:'ubuntu'});
 assert.deepEqual(fields('ubuntu and ip is 192.0.2.33',false),{host:'192.0.2.33'});
 assert.equal(drydockIntent('sshReplyRepeatsSetup')('What’s your SSH username?'),true);
 assert.equal(drydockIntent('sshReplyRepeatsSetup')('Check the server fingerprint using the inline guide.'),false);
});

test('only offers a saved SSH check for the exact pending address, login, and port',()=>{
 const matches=drydockIntent('savedSSHMatchesDraft');
 const saved={Saved:true,Host:'Foo.example',User:'ubuntu',Port:22};
 assert.equal(matches(saved,{host:'foo.example',user:'ubuntu'}),true);
 assert.equal(matches(saved,{host:'bar.example',user:'ubuntu'}),false);
 assert.equal(matches(saved,{host:'foo.example',user:'deploy'}),false);
 assert.equal(matches(saved,{host:'foo.example',user:'ubuntu',port:2222}),false);
 assert.equal(matches({...saved,Saved:false},{host:'foo.example',user:'ubuntu'}),false);
});

test('a newer bare address supersedes the saved draft instead of copying the previous login',()=>{
 const parse=drydockIntent('sshChatDetails');
 const merge=drydockIntent('mergeSSHDraft');
 const old={host:'192.0.2.1',user:'ubuntu',port:2222,scope:'project',target:'server'};
 const next=merge(old,parse('198.51.100.2',true),'project','server');
 assert.equal(next.host,'198.51.100.2');
 assert.equal(next.user,undefined);
 assert.equal(next.port,undefined);
});

test('macOS and Linux SSH guides both support verification on either Unix host, but Windows is manual',()=>{
 const allowed=drydockIntent('canVerifyFromSSHGuide');
 for(const client of ['darwin','linux']){
  for(const host of ['darwin','linux']) assert.equal(allowed(client,host),true);
  assert.equal(allowed(client,'windows'),false);
 }
 for(const host of ['', 'darwin','linux','windows'])assert.equal(allowed('windows',host),false);
});

test('username first during target intake merges with the next bare IP',()=>{
 const parse=drydockIntent('sshChatDetails');
 const merge=drydockIntent('mergeSSHDraft');
 const first=merge(null,parse('ubuntu',false,true),'project','server');
 assert.equal(first.user,'ubuntu');
 assert.equal(first.host,undefined);
 const next=merge(first,parse('192.0.2.111',true),'project','server');
 assert.equal(next.user,'ubuntu');
 assert.equal(next.host,'192.0.2.111');
});

test('SSH guidance can continue with one missing field if the model is unavailable',()=>{
 const next=drydockIntent('sshDraftNextStep');
 assert.equal(next({host:'192.0.2.134'})[1],'What is the SSH username?');
 assert.equal(next({user:'ubuntu'})[1],'What is the server hostname or IP address?');
 assert.equal(next({host:'192.0.2.134',user:'ubuntu'})[1],'');
});

 test('rehearsal qualifiers do not hide an explicit local destination or an as-is plan decision',()=>{
  const plan=drydockIntent('deploymentRecipeIntent');
  assert.deepEqual({...route('This computer, just for a rehearsal. No public access.')},{action:'offer',target:'local'});
  assert.equal(route('This computer for a rehearsal or the AWS server?'),null);
  assert.equal(route('What about this computer for a rehearsal?'),null);
  assert.equal(route('Do not use this computer for a rehearsal.'),null);
  assert.equal(plan('Reuse it as-is for the rehearsal, without installing anything.').choices.infrastructure,'existing');
  assert.equal(plan('Should we reuse it as-is?'),null);
 });
test('CI and test instructions that mention a machine do not reopen target checks',()=>{
 for(const input of [
  'Run the checks alongside my GitHub pull requests, off this Mac.',
  'Run tests on this computer.',
  'Run my Jenkins build on the existing Azure machine.',
  'Use this computer for a CI build only.'
 ])assert.equal(route(input),null,input);
 equal('Run the app on this computer',undefined,'offer','local');
});
test('chat readiness accepts only explicit requests for catalog checks',()=>{
 const check=drydockIntent('terminalChatIntent');
 assert.deepEqual([...check('Run readiness checks.')],['system','disk','runtimes']);
 assert.deepEqual([...check('Can you check available disk space?')],['disk']);
 assert.deepEqual([...check('Please start working on the plan')],['system','disk','runtimes']);
 for(const input of ['How do I run readiness checks?', 'Do not check disk space', 'Run readiness checks; install Docker',
 'Check disk space on another server','What are readiness checks?', 'Check disk space then download the package', 'continue'])assert.equal(check(input),null,input);
});

test('plain static native plan validates assets without manufacturing a service',()=>{
 const plan=drydockIntent('deploymentRecipeTasks');
 const evidence=['HTML entry point (index.html)','GitHub configuration directory'];
 const choices={infrastructure:'existing',build:'github-actions',delivery:'native'};
 const tasks=plan(choices,evidence);
 assert.deepEqual(Array.from(tasks,x=>x.id),['app','build-github-actions','review']);
 assert.match(tasks[0].detail,/linked assets/);
 assert.match(tasks[1].detail,/Do not add publishing/);
 assert.match(tasks[2].title,/static site rehearsal/);
 assert.ok(plan(choices,[...evidence,'Node.js package manifest']).some(x=>x.id==='delivery-native'));
 assert.ok(plan({...choices,delivery:'docker'},evidence).some(x=>x.id==='delivery-docker'));
});

test('explicit existing machine, CI and native delivery resolve as a single batch',()=>{
 const parse=drydockIntent('deploymentRecipeIntent');
 const answer=parse('Reuse this computer as-is, use GitHub Actions for CI, and use native delivery for this local static-site rehearsal.');
 assert.deepEqual(JSON.parse(JSON.stringify(answer.choices)),{infrastructure:'existing',build:'github-actions',delivery:'native'});
 assert.equal(parse('Can we reuse this computer as-is and use GitHub Actions for CI?'),null);
});

test('GitHub clone URLs use public preview, not target SSH',()=>{
 const links=drydockIntent('githubRepoChatLinks');
 const fromChat=(s)=>JSON.parse(JSON.stringify(links(s)));
 const input='git@github.com:Sirajuddin135/E-Commerce-Application.git';
 assert.deepEqual(fromChat(input),[{input,url:'https://github.com/Sirajuddin135/E-Commerce-Application.git'}]);
 assert.equal(fromChat('preview ('+input+')').length,1);
 assert.equal(fromChat('https://github.com/owner/app').length,1);
 for(const value of ['git@other.example:owner/project.git','git@github.com.evil:owner/project.git','https://github.com/owner/app/issues','ubuntu@192.0.2.42'])
  assert.deepEqual(fromChat(value),[]);
});

test('guided task milestones follow setup, CI, delivery, monitoring and exposure',()=>{
 const tasks=drydockIntent('deploymentRecipeTasks')({infrastructure:'existing',build:'manual',delivery:'docker',monitoring:'existing'},[],true);
 assert.equal(tasks.map(t=>t.id).join(','),'app,build-manual,delivery-docker,monitor-existing,exposure,review');
});

test('the model’s exact manual artifact reply is a single CI choice',()=>{
 const route=drydockIntent('deploymentRecipeIntent');
 assert.equal(JSON.stringify(route('Manually verified artifact')),JSON.stringify({choices:{build:'manual'},edit:false}));
 assert.equal(route('What is a manually verified artifact?'),null);
});

test('short offered delivery and monitoring choices route without extra wording',()=>{
 const route=drydockIntent('deploymentRecipeIntent');
 for(const [text,field,value] of [['Docker Compose','delivery','docker'],['Native service','delivery','native'],['Existing monitoring','monitoring','existing']])
  assert.equal(JSON.stringify(route(text)),JSON.stringify({choices:{[field]:value},edit:false}));
 assert.equal(route('What is Docker Compose?'),null);
});

test('explicit SSH and AWS requests open cards but do not select or probe arbitrary targets',()=>{
 const card=drydockIntent('sshCardRequest');
 const endpoint=drydockIntent('sshDirectEndpoint');
 const aws=drydockIntent('awsLoginRequest');
 assert.equal(card('check connection ssh to server'),true);
 assert.equal(card('how to add that send me a card',true),true);
 assert.equal(card('i dont see anything below',true),true);
 assert.equal(card('compare using a local target versus SSH'),false);
 assert.equal(card("don't verify SSH"),false);
 assert.deepEqual(JSON.parse(JSON.stringify(endpoint('yes I have ubuntu@192.0.2.75'))),{host:'192.0.2.75',user:'ubuntu'});
 assert.equal(endpoint('name@example.org'),null);
 assert.equal(endpoint('ssh ubuntu@192.0.2.75; whoami'),null);
 assert.equal(aws('AWS SSO login'),true);
 assert.equal(aws('Check my AWS profile'),true);
 assert.equal(aws('Check the EC2 SSH connection'),false);
});
