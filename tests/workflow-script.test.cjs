const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs');
const {typedCommand,scriptLines,scriptTime,shellFences}=require('../cmd/drydock/web/workflow-script.js');
global.serviceAge=require('../cmd/drydock/web/workflow-service.js').serviceAge;
const {statusSentence,statusDetail,logLevel,gauge,sizeText}=require('../cmd/drydock/web/status-workspace.js');

test('a typed command or script goes to a script card, a question does not',()=>{
 for(const s of ['$ df -h','run `docker ps`.','```bash\nls\n```','Run this:\n```sh\nls\nid\n```','```\nuptime\n```'])assert.ok(typedCommand(s),s);
 for(const s of ['What does `df -h` do?','$HOME is wrong','run the tests','```yaml\na: 1\n```','Why does this fail?\n```bash\nls\n```'])assert.ok(!typedCommand(s),s);
});
test('warnings point at lines of the script, not at its files',()=>{
 assert.deepEqual([...scriptLines(['Line 4 deletes folders.','main.sql, line 9 deletes database data.','Line 12 restarts or turns off the machine.'])],[4,12]);
});
test('only shell snippets can become scripts, in the order they appear',()=>{
 assert.deepEqual(shellFences('a\n```yaml\nx: 1\n```\nb\n```bash\nls\n```'),[null,'ls\n']);
 assert.equal(scriptTime('2026-01-01T00:00:00Z','2026-01-01T00:02:05Z'),'2 min 5 s');
});
test('the status page says what is true in one sentence',()=>{
 assert.deepEqual(statusSentence('Shop',{Healthy:true,State:'running'}),['Shop is healthy','good']);
 assert.deepEqual(statusSentence('Shop',{State:'running'}),['Shop is running, but its check fails','bad']);
 assert.deepEqual(statusSentence('Shop',{State:'exited'}),['Shop is stopped','warn']);
 assert.deepEqual(statusSentence('Shop',{State:'missing'}),['Shop is not on the server','bad']);
 assert.equal(statusDetail({State:'exited',Release:{Kind:'service'}}),'Offline until you start it.');
 assert.match(statusDetail({State:'running',Code:'200',MS:12,Started:new Date(Date.now()-7200000).toISOString()}),/^Answered HTTP 200 in 12 ms, up for 2 hours\.$/);
 assert.equal(logLevel('10.0.0.1 "GET / HTTP/1.1" 502 11'),'error');
 assert.equal(logLevel('WARNING: low disk'),'warn');
 assert.equal(logLevel('ok'),'');
 assert.equal(gauge(5,100).tone,'bad');assert.equal(gauge(60,100).tone,'');assert.equal(gauge(1,0),null);
 assert.equal(sizeText(2048),'2.0 GB');
});
test('the message box takes several lines, and Enter sends',()=>{
 const html=fs.readFileSync('cmd/drydock/web/index.html','utf8'),app=fs.readFileSync('cmd/drydock/web/app.js','utf8');
 assert.match(html,/<textarea id="target-prompt"[^>]*maxlength="20000"/);
 assert.match(app,/e\.key!=='Enter'\|\|e\.shiftKey\|\|e\.isComposing/);
});
