'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const {createProjectPlanningMemory}=require('../cmd/drydock/web/chat-context.js');
test('confirmed Jenkins survives later Docker and Kubernetes choices, restart, and project switching',()=>{
 const memory=new Map();
 const storage={getItem:k=>memory.get(k)||null,setItem:(k,v)=>memory.set(k,v)};
 let store=createProjectPlanningMemory(storage);
 const rows=[{task:'CI',choice:'Jenkins',evidence:'Use Jenkins'},{task:'Packaging',choice:'Docker',evidence:'Use Docker'},{task:'Delivery',choice:'Kubernetes',evidence:'Use Kubernetes'}];
 for(const c of rows)assert.equal(store.remember('repo A',c,c.evidence),true);
 assert.equal(store.remember('repo A',rows[1],'What about Docker?'),false);
 assert.equal(store.remember('repo A',{task:'CI',choice:'Jenkins',evidence:'Use Jenkins token=private'},'Use Jenkins token=private'),false);
 store=createProjectPlanningMemory(storage);
 assert.deepEqual(store.read('repo A'),rows);
 assert.deepEqual(store.read('repo B'),[]);
 assert.equal(store.remember('repo A',{task:'CI',choice:'New CI',evidence:'Use New CI'},'Use New CI'),true);
 assert.deepEqual(store.read('repo A').map(c=>c.choice),['Jenkins','Docker','Kubernetes','New CI']);
});
