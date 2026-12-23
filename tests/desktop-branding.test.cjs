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
