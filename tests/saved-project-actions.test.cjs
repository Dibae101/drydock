const assert=require('node:assert/strict');
const fs=require('node:fs');
const vm=require('node:vm');
const {test}=require('node:test');
test('saved workspace favorites survive reload and can be removed independently',()=>{
 const src=fs.readFileSync('cmd/drydock/web/project.js','utf8');
 const definitions=src.slice(src.indexOf('function projectFavorites(){'),src.indexOf('function projectRowIcon('));
 const storage=new Map();
 const key='drydock.project-favorites.v1';
 const load=()=>vm.runInNewContext(definitions+';({projectFavorites,setProjectFavorite})',{
  favoritesKey:key,localStorage:{getItem:k=>storage.get(k),setItem:(k,v)=>storage.set(k,v)}
 });
 const a=load(),first='["aws","owner/shop"]',second='["server","owner/shop"]';
 assert.equal(a.setProjectFavorite(first,true),true);
 assert.equal(a.setProjectFavorite(second,true),true);
 const b=load();
 assert.equal(b.projectFavorites().has(first),true);
 assert.equal(b.setProjectFavorite(first,false),true);
 assert.deepEqual([...load().projectFavorites()],[second]);
 storage.set(key,'{invalid');
 assert.equal(load().projectFavorites().size,0);
});
test('tool settings is an accessible disclosure with a descriptive label and chevron',()=>{
 const html=fs.readFileSync('cmd/drydock/web/index.html','utf8');
 assert.match(html,/<details class="workspace-group integration-settings settings-card">\s*<summary><span><strong>Tool settings<\/strong><small>[^<]+<\/small><\/span><svg/);
});
