const fs=require('node:fs');
const vm=require('node:vm');
const assert=require('node:assert/strict');
const {test}=require('node:test');
const source=fs.readFileSync('cmd/drydock/web/first-steps.js','utf8');
test('first steps appears once on launch and reappears only after a real refresh',()=>{
 const preference=new Map();
 function launch(origin='http://127.0.0.1:8766'){
  const note={hidden:true},events={},timers=[];
  vm.runInNewContext(source,{
   location:{origin},document:{readyState:'interactive',getElementById:id=>id==='chat-pane'?{hidden:false}:note,addEventListener:(name,fn)=>{events[name]=fn;}},
   localStorage:{getItem:k=>preference.get(k),setItem:(k,v)=>preference.set(k,v)},
   setTimeout:(fn,ms)=>{timers.push({fn,ms});return timers.length;},clearTimeout:()=>{}
  });
  return {note,events,timers};
 }
 const fresh=launch();
 assert.equal(fresh.note.hidden,false);
 assert.equal(fresh.timers[0].ms,4000);
 fresh.timers[0].fn();
 assert.equal(fresh.note.hidden,true);
 const repeat=launch();
 assert.equal(repeat.note.hidden,true);
 repeat.events['drydock:local-build-refreshed']();
 assert.equal(repeat.note.hidden,false);
 repeat.events.pointerdown();
 assert.equal(repeat.note.hidden,true);
 repeat.events['drydock:local-build-refreshed']();
 assert.equal(repeat.note.hidden,true);
 assert.equal(launch('http://127.0.0.1:8765').note.hidden,true);
});
test('first steps is right-aligned inside the chat grid, not a fixed overlay',()=>{
 const css=fs.readFileSync('cmd/drydock/web/workspace-polish.css','utf8');
 assert.match(css,/#chat-pane:has\(>#first-steps-note:not\(\[hidden\]\)\)[^{]*\{\s*grid-template-rows:/);
 assert.match(css,/\.first-steps-note \{[^}]*justify-self:end/);
 assert.doesNotMatch(css.match(/\.first-steps-note \{[^}]+\}/)[0],/position:\s*(?:fixed|absolute)/);
});
test('the refresh guide waits for Chat to be visible before counting down',()=>{
 const note={hidden:true},chat={hidden:true},events={},timers=[];
 let update;
 const document={readyState:'interactive',hidden:true,getElementById:id=>id==='chat-pane'?chat:note,addEventListener:(name,fn)=>events[name]=fn};
 vm.runInNewContext(source,{
  document,location:{origin:'http://127.0.0.1:8766'},
  localStorage:{getItem:()=> '1',setItem(){}},
  MutationObserver:class{constructor(fn){update=fn;} observe(){}},
  setTimeout:(fn,ms)=>timers.push({fn,ms}),clearTimeout(){}
 });
 events['drydock:local-build-refreshed']();
 assert.equal(note.hidden,true);
 assert.equal(timers.length,0);
 document.hidden=false;events.visibilitychange();
 assert.equal(note.hidden,true);
 chat.hidden=false;update();
 assert.equal(note.hidden,false);
 assert.equal(timers[0].ms,4000);
});
