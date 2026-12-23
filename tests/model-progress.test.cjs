const {test}=require('node:test');
const assert=require('node:assert/strict');
const {readFileSync}=require('node:fs');
const {runInNewContext}=require('node:vm');
const root='cmd/drydock/web/';
const read=name=>readFileSync(root+name,'utf8');

test('footer model spinner tracks overlapping requests and clears on success or rejection',async()=>{
 const badge={hidden:true},text={textContent:''},window={};
 runInNewContext(read('model-progress.js'),{window,document:{getElementById:id=>id==='status-model-progress'?badge:text}});
 let reply,fail;
 const chat=window.drydockModelProgress.track('Waiting for LLM…',()=>new Promise(resolve=>{reply=resolve;}));
 assert.equal(badge.hidden,false);
 assert.equal(text.textContent,'Waiting for LLM…');
 const check=window.drydockModelProgress.track('Testing LLM…',()=>new Promise((_,reject)=>{fail=reject;}));
 assert.equal(text.textContent,'Testing LLM…');
 fail(new Error('fixture timeout'));
 await assert.rejects(check,/fixture timeout/);
 assert.equal(text.textContent,'Waiting for LLM…');
 reply('done');
 assert.equal(await chat,'done');
 assert.equal(badge.hidden,true);
 assert.equal(text.textContent,'');
});

test('the footer indicator is wired to Chat and both connection checks',()=>{
 assert.match(read('index.html'),/id="status-model-progress" hidden role="status"/);
 assert.match(read('index.html'),/src="\/model-progress\.js" defer/);
 assert.match(read('conversation.js'),/drydockModelProgress\.track\(modelWorkLabels\[endpoint\],send\)/);
 assert.match(read('model-providers.js'),/track\('Testing LLM…'/);
 assert.match(read('desktop-update.js'),/track\('Checking LLM…'/);
 assert.match(read('workspace-polish.css'),/prefers-reduced-motion:reduce\) \{\.model-progress-spinner \{animation:none/);
});
