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
test('Settings excludes navigation-only shortcuts, while Chat and About can still open the library',()=>{
 const html=fs.readFileSync('cmd/drydock/web/index.html','utf8');
 const settings=html.split('id="panel-settings"')[1].split('</aside>')[0];
 assert.doesNotMatch(settings,/Tool settings|Open tool library|Open Connectors|integration-open-settings/);
 assert.doesNotMatch(settings,/Model connection/);
 const js=fs.readFileSync('cmd/drydock/web/integrations.js','utf8');
 const listener=js.slice(js.indexOf(" document.addEventListener('drydock:open-tool-library'"),js.indexOf(' new MutationObserver'));
 const actions=[];
 vm.runInNewContext(listener,{
  document:{addEventListener:(event,open)=>{assert.equal(event,'drydock:open-tool-library');open();},
   dispatchEvent:evt=>actions.push([evt.name,evt.detail])},
  CustomEvent:class{constructor(name,{detail}){this.name=name;this.detail=detail;}},
  openLibrary:()=>actions.push('open')
 });
 assert.deepEqual(actions,[['drydock:panel','tools'],'open']);
 for(const f of ['about','pipeline'])assert.match(fs.readFileSync('cmd/drydock/web/'+f+'.js','utf8'),/new Event\('drydock:open-tool-library'\)/);
});
