'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs/promises');
const os=require('node:os');
const path=require('node:path');
const vm=require('node:vm');
const {stageWorkspaceReset}=require('../desktop/workspace-reset.cjs');

test('reset creates an isolated empty workspace without touching external PEM or sources',async t=>{
 const root=await fs.mkdtemp(path.join(os.tmpdir(),'drydock-reset-'));
 t.after(()=>fs.rm(root,{recursive:true,force:true}));
 const workspace=path.join(root,'workspace');
 await fs.mkdir(path.join(workspace,'.drydock'),{recursive:true});
 await fs.writeFile(path.join(workspace,'.drydock','ssh-server.json'),'fixture');
 await fs.writeFile(path.join(workspace,'draft.txt'),'draft');
 await fs.writeFile(path.join(root,'local-muse.json'),'provider-pointer');
 await fs.writeFile(path.join(root,'external.pem'),'not-a-key');
 const {backup,rollback}=await stageWorkspaceReset(root);
 assert.deepEqual(await fs.readdir(workspace),['.reset-imports-isolated']);
 assert.equal(await fs.readFile(path.join(backup,'workspace','.drydock','ssh-server.json'),'utf8'),'fixture');
 assert.equal(await fs.readFile(path.join(backup,'local-muse.json'),'utf8'),'provider-pointer');
 assert.equal(await fs.readFile(path.join(root,'external.pem'),'utf8'),'not-a-key');
 if(process.platform!=='win32')assert.equal((await fs.stat(backup)).mode&0o777,0o700);
 await rollback();
 assert.equal(await fs.readFile(path.join(workspace,'draft.txt'),'utf8'),'draft');
 assert.equal(await fs.readFile(path.join(root,'local-muse.json'),'utf8'),'provider-pointer');
});

async function resetHandler({answer,packaged=false,startFails=false}){
 const main=await fs.readFile('desktop/main.cjs','utf8');
 let handler,refreshing=false,starts=0;
 const steps=[],origin='http://127.0.0.1:8766';
 const win={isDestroyed:()=>false,loadURL:async url=>steps.push(url),webContents:{
  executeJavaScript:async script=>steps.push(script),
  session:{clearStorageData:async opts=>steps.push(opts.origin),clearCache:async()=>steps.push('cache')}
 }};
 vm.runInNewContext(main.slice(main.indexOf('function installWorkspaceReset('),main.indexOf('async function launch()'))+';installWorkspaceReset("test");',{
  ipcMain:{handle:(name,fn)=>{assert.equal(name,'drydock:reset-workspace');handler=fn;}},
  app:{isPackaged:packaged,getPath:()=>'/fake'},win,origin,refreshing,
  isWorkspaceSender:event=>event===true,terminalBusy:()=>false,modelProfileBusy:()=>false,buildMarker:()=>steps.push('build'),
  dialog:{showMessageBox:async(_,opts)=>{assert.equal(opts.defaultId,0);steps.push('confirm');return {response:answer};}},
  stopEngine:async()=>steps.push('stop'),
  stageWorkspaceReset:async()=>{steps.push('move');return {rollback:async()=>steps.push('restore')};},
  startEngine:async()=>{steps.push('start');if(startFails&&starts++===0)throw Error('fixture');},
  loadWorkspacePage:async()=>steps.push('reopen')
 });
 return {handler,steps};
}

test('confirmed settings reset clears state while a cancelled reset changes nothing',async()=>{
 const cancelled=await resetHandler({answer:0});
 assert.equal((await cancelled.handler(true,'settings')).status,'cancelled');
 assert.deepEqual(cancelled.steps,['confirm']);
 const accepted=await resetHandler({answer:1,packaged:true});
 assert.equal((await accepted.handler(false,'settings')).status,'unavailable');
 assert.equal((await accepted.handler(true,'development')).status,'unavailable');
 assert.equal((await accepted.handler(true,'settings')).status,'reset');
 assert.deepEqual(accepted.steps,['confirm','stop','move','start','sessionStorage.clear()','about:blank','http://127.0.0.1:8766','cache','reopen']);
});

test('development refresh confirms and resets even when there is no version change',async()=>{
 const accepted=await resetHandler({answer:1});
 assert.equal((await accepted.handler(true,'development')).status,'reset');
 assert.equal(accepted.steps[0],'build');
 assert.match(accepted.steps.at(-1),/replay-first-steps/);
});

test('failed fresh start restores the old workspace before retrying',async()=>{
 const rejected=await resetHandler({answer:1,startFails:true});
 assert.equal((await rejected.handler(true,'settings')).status,'failed');
 assert.deepEqual(rejected.steps,['confirm','stop','move','start','stop','restore','start']);
});
