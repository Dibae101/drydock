const test=require('node:test');
const assert=require('node:assert/strict');
const vm=require('node:vm');
const fs=require('node:fs');
const code=fs.readFileSync('cmd/drydock/web/dictation.js','utf8');
function setup(initial,available=true){
 const ids=['voice-input','voice-status','voice-download','target-prompt'];
 const elements=Object.fromEntries(ids.map(id=>[id,{hidden:true,value:'Draft',maxLength:100,disabled:false,focus(){},setAttribute(){},addEventListener(k,fn){this[k]=fn;}}]));
 elements['voice-status'].textContent='Changes require review and approval.';
 const timers=new Map();let clock=0,nextTimer=0;
 const advance=ms=>{clock+=ms;for(const [id,timer] of timers){if(timer.at<=clock){timers.delete(id);timer.fn();}}};
 let state=initial,starts=0,installs=0,rec;
 class Speech{
  static async available(opts){assert.equal(opts.processLocally,true);return state;}
  static async install(opts){assert.equal(opts.processLocally,true);installs++;state='available';return true;}
  get processLocally(){return this.local;}
  set processLocally(value){this.local=value;}
  start(){assert.equal(this.processLocally,true);starts++;rec=this;}
 }
 vm.runInNewContext(code,{document:{getElementById:id=>elements[id]},window:{SpeechRecognition:available?Speech:undefined},navigator:{platform:'MacIntel'},setTimeout:(fn,ms)=>{timers.set(++nextTimer,{fn,at:clock+ms});return nextTimer;},clearTimeout:id=>timers.delete(id)});
 return {advance,mic:elements['voice-input'],notice:elements['voice-status'],download:elements['voice-download'],input:elements['target-prompt'],counts:()=>[starts,installs],recognizer:()=>rec};
}
test('download is explicit and never starts the mic',async()=>{
 const d=setup('downloadable');await d.mic.click();
 assert.equal(d.download.hidden,false);assert.deepEqual(d.counts(),[0,0]);
 await d.download.click();assert.deepEqual(d.counts(),[0,1]);assert.match(d.notice.textContent,/Click Mic/);
 await d.mic.click();assert.deepEqual(d.counts(),[1,1]);
 d.recognizer().onresult({results:[[{transcript:'hello'}]]});assert.equal(d.input.value,'Draft hello');
});
test('unsupported browser falls back without remote recognition',async()=>{
 const d=setup('unavailable',false);await d.mic.click();
 assert.match(d.notice.textContent,/Mac’s Dictation shortcut/);assert.deepEqual(d.counts(),[0,0]);
});
test('denied microphone has actionable copy',async()=>{
 const d=setup('available');await d.mic.click();d.recognizer().onerror({error:'not-allowed'});
 assert.match(d.notice.textContent,/check the site’s microphone permission/i);
});

test('offline warning clears after 2.5 seconds and restores the normal notice',async()=>{
 const d=setup('unavailable');await d.mic.click();
 d.advance(2499);assert.match(d.notice.textContent,/offline English dictation/);
 d.advance(1);assert.equal(d.notice.textContent,'Changes require review and approval.');
});
test('a previous notice cannot clear the listening status',async()=>{
 const d=setup('downloadable');await d.mic.click();await d.download.click();
 await d.mic.click();d.advance(5000);
 assert.match(d.notice.textContent,/Listening on this device/);
});
