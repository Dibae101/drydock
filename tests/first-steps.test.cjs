const fs=require('node:fs');
const vm=require('node:vm');
const assert=require('node:assert/strict');
const {test}=require('node:test');
const source=fs.readFileSync('cmd/drydock/web/first-steps.js','utf8');

function setup({origin='http://127.0.0.1:8766',hidden=false,chatHidden=false}={}){
 const note={hidden:true},chat={hidden:chatHidden},events={},timers=new Map();
 const nodes=new Map([['first-steps-note',note],['chat-pane',chat]]);
 const get=id=>{if(!nodes.has(id))nodes.set(id,{addEventListener:(type,fn)=>events[id+'-'+type]=fn,click(){this.clicked=true;}});return nodes.get(id);};
 let now=0,id=0,update;
 const document={readyState:'interactive',hidden,getElementById:get,addEventListener:(name,fn)=>events[name]=fn};
 vm.runInNewContext(source,{
  document,location:{origin},performance:{now:()=>now},
  MutationObserver:class{constructor(fn){update=fn;}observe(){}},
  setTimeout:(fn,ms)=>{timers.set(++id,{fn,ms});return id;},clearTimeout:i=>timers.delete(i)
 });
 return {note,chat,document,events,timers,get,mutate:()=>update(),advance:ms=>{now+=ms;}};
}

test('First steps appears on load and up-to-date refresh and does not disappear on unrelated clicks',()=>{
 const t=setup();
 assert.equal(t.note.hidden,false);
 assert.equal([...t.timers.values()][0].ms,4000);
 assert.equal(t.events.pointerdown,undefined);
 t.events['drydock:local-build-refreshed']();
 assert.equal(t.timers.size,1);
 [...t.timers.values()][0].fn();
 assert.equal(t.note.hidden,true);
 t.events['drydock:replay-first-steps']();
 assert.equal(t.note.hidden,false);
 assert.equal([...t.timers.values()][0].ms,4000);
 t.events['first-steps-model-click']();
 t.events['first-steps-target-click']();
 assert.equal(t.get('status-model').clicked,true);
 assert.equal(t.get('status-target').clicked,true);
 t.events['first-steps-close-click']();
 assert.equal(t.note.hidden,true);
 assert.equal(setup({origin:'http://127.0.0.1:8765'}).note.hidden,true);
});

test('the timer counts only when the workspace and Chat are visible',()=>{
 const t=setup({hidden:true,chatHidden:true});
 assert.equal(t.timers.size,0);
 t.document.hidden=false;t.events.visibilitychange();
 assert.equal(t.note.hidden,true);
 t.chat.hidden=false;t.mutate();
 assert.equal([...t.timers.values()][0].ms,4000);
 t.advance(900);t.chat.hidden=true;t.mutate();
 assert.equal(t.note.hidden,true);
 assert.equal(t.timers.size,0);
 t.advance(8000);t.chat.hidden=false;t.mutate();
 assert.equal(t.note.hidden,false);
 assert.equal([...t.timers.values()][0].ms,3100);
});

test('First steps is right-aligned and lists model connection before target selection',()=>{
 const css=fs.readFileSync('cmd/drydock/web/workspace-polish.css','utf8');
 const html=fs.readFileSync('cmd/drydock/web/index.html','utf8');
 assert.doesNotMatch(css,/#chat-pane:has\([^)]*#first-steps-note/);
 assert.match(css,/#overview #chat-pane \{position:relative;\}/);
 assert.match(css,/\.first-steps-note \{[^}]*inset-inline-end:0/);
 assert.match(css.match(/\.first-steps-note \{[^}]+\}/)[0],/position:absolute/);
 const design=fs.readFileSync('cmd/drydock/web/design-system.css','utf8');
 assert.match(design,/grid-template-columns:19px minmax\(0,1fr\) 14px/);
 assert.match(html,/<ol class="first-steps-actions"[^>]*>[\s\S]*?Connect an LLM[\s\S]*?Choose a deployment target[\s\S]*?<\/ol>/);
});
