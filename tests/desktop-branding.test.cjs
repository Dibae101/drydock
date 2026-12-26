const {test}=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const cfg=require('../desktop/package.json').build;
const asset=name=>fs.readFileSync('desktop/'+name);
test('desktop packages use native Drydock assets on Mac and Windows',()=>{
 const mac=asset(cfg.mac.icon);
 assert.equal(mac.subarray(0,4).toString(),'icns');
 assert.equal(mac.readUInt32BE(4),mac.length);
 assert.equal(cfg.dmg.icon,cfg.mac.icon);
 const win=asset(cfg.win.icon);
 assert.equal(win.readUInt16LE(2),1);
 assert.ok(win.readUInt16LE(4)>=6);
 assert.ok(Array.from({length:win.readUInt16LE(4)},(_,i)=>win[6+16*i]).includes(0),'ICO has a 256px resource');
 for(const name of ['installerIcon','installerHeaderIcon','uninstallerIcon'])assert.equal(cfg.nsis[name],cfg.win.icon);
 assert.ok(cfg.files.includes('branding/icon.png'));
 assert.equal(asset('branding/icon.png').readUInt32BE(16),1024);
 assert.match(fs.readFileSync('desktop/main.cjs','utf8'),/app\.dock\?\.setIcon\(icon\)/);
});

test('the favicon carries the exact three brand colors and the workbench loads their tokens',()=>{
 const mark=fs.readFileSync('cmd/drydock/web/drydock.svg','utf8');
 const css=fs.readFileSync('cmd/drydock/web/brand.css','utf8');
 const index=fs.readFileSync('cmd/drydock/web/app.css','utf8');
 for(const [name,hex] of [['blue','2563c9'],['gold','e0a100'],['red','d1433b'],['slate','17212b']]){
  assert.match(mark,new RegExp('#'+hex,'i'));
  assert.match(css,new RegExp('--brand-'+name+':#'+hex,'i'));
 }
 assert.ok(index.indexOf('/brand.css')>index.indexOf('/design-system.css'));
});

test('brand text and action contrast stays readable in both themes',()=>{
 const css=fs.readFileSync('cmd/drydock/web/brand.css','utf8');
 const vars=section=>Object.fromEntries([...section.matchAll(/--([a-z-]+):([^;}]+)/g)].map(x=>[x[1],x[2].trim()]));
 const base=vars(css.match(/:root\s*\{([^}]+)\}/)[1]);
 const read=(map,v)=>v.startsWith('var(')?read(map,map[v.slice(6,-1)]):v;
 const luminance=color=>{
  const hex=color.slice(1).replace(/^(.)(.)(.)$/,'$1$1$2$2$3$3');
  assert.match(hex,/^[0-9a-f]{6}$/i);
  return [0,2,4].reduce((n,i)=>{const v=parseInt(hex.slice(i,i+2),16)/255;return n+[.2126,.7152,.0722][i/2]*(v<=.04045?v/12.92:((v+.055)/1.055)**2.4);},0);
 };
 for(const theme of ['light','dark']){
  const map={...base,...vars(css.match(new RegExp(':root\\[data-theme='+theme+'\\]\\s*\\{([^}]+)\\}'))[1])};
  for(const [fg,bg] of [['ink','panel'],['secondary','rail'],['action-link','action-soft'],['warn','warn-soft'],['bad','bad-soft'],['nav-ink','nav'],['nav-ink','action-blue'],['nav-quiet','nav'],['chat-user-ink','chat-user'],['on-gold','brand-gold'],['secondary','surface'],['secondary','code'],['good','accent-soft'],['bad','canvas'],['action-link','canvas']]){
   const a=luminance(read(map,map[fg])),b=luminance(read(map,map[bg]));
   assert.ok((Math.max(a,b)+.05)/(Math.min(a,b)+.05)>=4.5,theme+' '+fg+' on '+bg);
  }
 }
});
