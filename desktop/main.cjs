'use strict';
const {app, BrowserWindow, dialog, ipcMain, Menu, nativeImage, safeStorage, session, shell}=require('electron');
const {createHash,randomBytes}=require('node:crypto');
const {spawn}=require('node:child_process');
const fs=require('node:fs');
const path=require('node:path');
const {createInterface}=require('node:readline');
const origin='http://127.0.0.1:8766';
const {stageWorkspaceReset}=require('./workspace-reset.cjs');
const {modelProfileStore}=require('./model-profile.cjs');
const {installManualTerminal}=require('./manual-terminal/main.cjs');
let engine, win, runningBuild, terminalBusy, modelProfileBusy, refreshing=false, reloadPending=false;
function modelSettingsPath(){return path.join(app.getPath('userData'),'local-muse.json');}
function modelEnv(){
 if(process.env.DRYDOCK_MUSE_TOKEN||process.env.DRYDOCK_MUSE_TOKEN_FILE)return {};
 try{
  const config=modelSettingsPath();
  const info=fs.lstatSync(config);
  if(!info.isFile()||info.size>8192)return {};
  const {tokenFile}=JSON.parse(fs.readFileSync(config,'utf8'));
  if(typeof tokenFile==='string'&&path.isAbsolute(tokenFile))return {DRYDOCK_MUSE_TOKEN_FILE:tokenFile};
 }catch{}
 return {};
}
async function configureLocalMuse(){
 const picked=await dialog.showOpenDialog(win,{title:'Choose the local Muse gateway token file',buttonLabel:'Use token file',properties:['openFile','showHiddenFiles']});
 if(picked.canceled||picked.filePaths.length!==1)return;
 try{
  const tokenFile=picked.filePaths[0],info=fs.lstatSync(tokenFile);
  if(!info.isFile()||info.size<1||info.size>1024||(process.platform!=='win32'&&(info.mode&0o077)))
   throw Error('Not a private regular file');
  const settings=modelSettingsPath(),temporary=settings+'.'+randomBytes(12).toString('hex');
  try{
   fs.writeFileSync(temporary,JSON.stringify({tokenFile}),{mode:0o600,flag:'wx'});
   fs.renameSync(temporary,settings);
  }finally{fs.rmSync(temporary,{force:true});}
 }catch{
  await dialog.showMessageBox(win,{type:'error',message:'Could not save the Muse connection',detail:'Choose a private token file from your local Muse gateway. Do not select an SSH private key.'});
  return;
 }
 await dialog.showMessageBox(win,{message:'Muse token file selected',detail:'Quit and reopen Drydock to use the local gateway. Drydock stores the file location, not a copy of the token.'});
}
function installMenu(){
 const nativeMac=process.platform==='darwin';
 const model={label:'Connect local Muse…',click:()=>{void configureLocalMuse();}};
 Menu.setApplicationMenu(Menu.buildFromTemplate([
  ...(nativeMac?[{label:app.name,submenu:[{role:'about'},{type:'separator'},model,{type:'separator'},{role:'hide'},{role:'hideOthers'},{role:'unhide'},{type:'separator'},{role:'quit'}]}]:
   [{label:'File',submenu:[model,{type:'separator'},{role:'quit'}]}]),
  {role:'editMenu'},{role:'viewMenu'},{role:'windowMenu'}
 ]));
}
function enginePath(){
 const exe=process.platform==='win32'?'drydock.exe':'drydock';
 return path.join(app.isPackaged?process.resourcesPath:__dirname,'engine',exe);
}
function buildMarker(){
 const p=enginePath(),stat=fs.lstatSync(p);
 if(!stat.isFile()||stat.size===0||stat.size>256*1024*1024)throw Error('No ready local build.');
 return createHash('sha256').update(fs.readFileSync(p)).digest('hex');
}
function startEngine(secret){
 const binary=enginePath();
 const marker=app.isPackaged?null:buildMarker();
 const workspace=path.join(app.getPath('userData'),'workspace');
 fs.mkdirSync(workspace,{recursive:true,mode:0o700});
 const importRoot=fs.existsSync(path.join(workspace,'.reset-imports-isolated'))?{DRYDOCK_DESKTOP_IMPORT_ROOT:path.join(workspace,'project-imports')}:{};
 return new Promise((resolve,reject)=>{
  const child=spawn(binary,['serve'],{cwd:workspace,env:{...process.env,...modelEnv(),...importRoot,DRYDOCK_DESKTOP_SESSION:secret},stdio:['pipe','pipe','ignore'],windowsHide:true});
  engine=child;
  const reader=createInterface({input:child.stdout});
  const timer=setTimeout(()=>{child.kill();reject(new Error('The bundled workspace did not start.'));},10000);
  child.once('error',()=>{clearTimeout(timer);if(engine===child)engine=null;reject(new Error('The bundled Drydock engine could not start.'));});
  child.once('exit',()=>{clearTimeout(timer);if(engine===child)engine=null;reject(new Error('The workspace stopped. Check whether another Drydock Desktop process is running.'));});
  reader.on('line',line=>{if(line==='DRYDOCK_DESKTOP_READY'){clearTimeout(timer);runningBuild=marker;resolve();}});

 });
}
async function stopEngine(){
 const old=engine;
 if(!old||old.exitCode!==null||old.signalCode!==null)return;
 await new Promise((resolve,reject)=>{
  function done(){clearTimeout(timer);resolve();}
  const timer=setTimeout(()=>{old.removeListener('exit',done);reject(Error('The previous build did not stop.'));},3000);
  old.once('exit',done);
  old.kill();
 });
}
function isWorkspaceSender(event){
 const sender=event.senderFrame;
 return !!(win&&sender&&event.sender===win.webContents&&sender===win.webContents.mainFrame&&sender.url===origin+'/');
}
async function loadWorkspacePage(window){
 let failure;
 for(let attempt=0;attempt<3;attempt++){
  if(window.isDestroyed())return false;
  try{
   if(attempt>0)await window.webContents.session.clearCache();
   await window.loadURL(origin+'/');
   if(await window.webContents.executeJavaScript('!!document.getElementById("project-workspace")'))return true;
   failure=new Error('The workspace did not render.');
  }catch(error){failure=error;}
  if(attempt<2)await new Promise(resolve=>setTimeout(resolve,150*(attempt+1)));
 }
 throw failure||new Error('The workspace did not load.');
}
function installLocalRefresh(secret){
 if(app.isPackaged)return;
 ipcMain.handle('drydock:refresh-local-build',async event=>{
  if(!isWorkspaceSender(event))return {status:'unavailable'};
  if(refreshing)return {status:'busy'};
  let marker;
  try{marker=buildMarker();}catch{return {status:'missing'};}
  if(engine&&marker===runningBuild)return {status:'unchanged'};
  refreshing=true;
  try{await stopEngine();await startEngine(secret);reloadPending=true;return {status:'refreshed'};}
  catch{return {status:engine?'busy':'failed'};}
  finally{refreshing=false;}
 });
 ipcMain.handle('drydock:reload-workspace',async event=>{
  if(!isWorkspaceSender(event)||!reloadPending||!engine)return {status:'unavailable'};
  reloadPending=false;
  const window=win;
  try{await loadWorkspacePage(window);return {status:'loaded'};}
  catch{
   if(!window.isDestroyed())await dialog.showMessageBox(window,{type:'error',title:'Drydock did not reload',message:'The workspace did not reopen.',detail:'Quit and reopen Drydock to recover the window. Saved projects and files were not deleted.'});
   return {status:'failed'};
  }
 });
}
function installWorkspaceReset(secret){
 ipcMain.handle('drydock:reset-workspace',async(event,reason)=>{
  if(!isWorkspaceSender(event)||!['settings','development'].includes(reason)||reason==='development'&&app.isPackaged)return {status:'unavailable'};
  if(refreshing||terminalBusy?.()||modelProfileBusy?.())return {status:'busy'};
  const window=win;
  refreshing=true;
  let reset;
  let freshStarted=false;
  try{
   if(reason==='development'){try{buildMarker();}catch{return {status:'missing'};}}
   const result=await dialog.showMessageBox(window,{type:'warning',title:'Reset Drydock?',
    message:reason==='development'?'Refresh and start a clean test session?':'Reset this Drydock workspace?',
    detail:'This clears saved projects and drafts, chat, activity, settings, model connections, and saved SSH and tool profiles from Drydock. A local copy of the workspace files is kept for recovery. Your PEM files, original project files, and remote servers are not changed.',
    buttons:['Cancel',reason==='development'?'Refresh and reset':'Reset Drydock'],defaultId:0,cancelId:0,noLink:true});
   if(result.response!==1)return {status:'cancelled'};
   if(!isWorkspaceSender(event)||terminalBusy?.()||modelProfileBusy?.())return {status:'busy'};
   await stopEngine();
   reset=await stageWorkspaceReset(app.getPath('userData'));
   await startEngine(secret);freshStarted=true;
   const contents=window.webContents;
   await contents.executeJavaScript('sessionStorage.clear()');
   await window.loadURL('about:blank');
   await contents.session.clearStorageData({origin});
   await contents.session.clearCache();
   await loadWorkspacePage(window);
   if(reason==='development')await contents.executeJavaScript("document.dispatchEvent(new Event('drydock:replay-first-steps'))");
   return {status:'reset'};
  }catch{
   if(!freshStarted){
    try{await stopEngine();if(reset)await reset.rollback();await startEngine(secret);}catch{}
   }else{
    try{await loadWorkspacePage(window);}catch{}
    if(!window.isDestroyed())await dialog.showMessageBox(window,{type:'error',message:'Drydock could not finish clearing the window.',detail:'A local recovery copy of the previous workspace exists. Quit and reopen Drydock before trying again.'});
   }
   return {status:'failed'};
  }finally{refreshing=false;}
 });
}

function installSavedModel(secret){
 const store=modelProfileStore(path.join(app.getPath('userData'),'workspace','model-profile.json'),safeStorage);
 let busy=false;
 ipcMain.handle('drydock:model-profile',async(event,action,payload)=>{
  if(!isWorkspaceSender(event)||!['status','save','test','forget'].includes(action))return {status:'unavailable'};
  if(busy||refreshing)return {status:'busy'};
  busy=true;
  try{
   if(action==='status')return {status:'ok',...await store.status()};
   if(action==='save'){await store.save(payload);return {status:'ok'};}
   if(action==='forget'){
    const choice=await dialog.showMessageBox(win,{type:'warning',message:'Forget the saved model profile?',detail:'This removes the saved connection and key from Drydock. It does not revoke the key at your provider.',buttons:['Cancel','Forget profile'],defaultId:0,cancelId:0,noLink:true});
    if(choice.response!==1)return {status:'cancelled'};
    await store.forget();return {status:'ok'};
   }
   const saved=await store.load();if(!saved)return {status:'missing'};
   const reply=await fetch(origin+'/api/model/connection',{method:'POST',redirect:'error',signal:AbortSignal.timeout(65000),
    headers:{'Content-Type':'application/json','Origin':origin,'X-Drydock-Conversation':'1','X-Drydock-Desktop':secret},
    body:JSON.stringify({action:'test',...saved})});
   if(!reply.ok)return {status:'failed'};
   const result=await reply.json();
   // Do not return the saved token, endpoint, or an arbitrary engine payload to the renderer.
   return {status:'ok',result:{state:result.state,ready:result.ready,canUse:result.canUse,
    activeProvider:result.activeProvider,activeModel:result.activeModel,pendingProvider:result.pendingProvider,pendingModel:result.pendingModel}};
  }catch{return {status:'failed'};}
  finally{busy=false;}
 });
 return ()=>busy;
}

async function launch(){
 const icon=nativeImage.createFromPath(path.join(__dirname,'branding','icon.png'));
 if(!icon.isEmpty())app.dock?.setIcon(icon);

 terminalBusy=installManualTerminal(()=>win,origin,enginePath,()=>path.join(app.getPath('userData'),'workspace'));
 installMenu();
 const secret=randomBytes(32).toString('hex');
 await startEngine(secret);
 installLocalRefresh(secret);
 installWorkspaceReset(secret);
 modelProfileBusy=installSavedModel(secret);
 const isolated=session.fromPartition('persist:drydock-desktop');
 isolated.setPermissionRequestHandler((_web,_permission,callback)=>callback(false));
 isolated.setPermissionCheckHandler(()=>false);
 isolated.webRequest.onBeforeSendHeaders({urls:[origin+'/*']},(details,done)=>done({requestHeaders:{...details.requestHeaders,'X-Drydock-Desktop':secret}}));
 win=new BrowserWindow({title:'Drydock',...(icon.isEmpty()?{}:{icon}),width:1250,height:820,minWidth:760,minHeight:570,show:false,webPreferences:{
  session:isolated,sandbox:true,contextIsolation:true,nodeIntegration:false,webviewTag:false,
  preload:path.join(__dirname,'local-refresh.cjs'),
  additionalArguments:app.isPackaged?[]:['--drydock-local-build']
 }});
 win.webContents.on('will-navigate',(event,url)=>{if(new URL(url).origin!==origin)event.preventDefault();});
 win.webContents.on('will-redirect',(event,url)=>{if(new URL(url).origin!==origin)event.preventDefault();});
 win.webContents.setWindowOpenHandler(({url})=>{
  try{
   const next=new URL(url);
   const localPreview=next.protocol==='http:'&&next.hostname==='127.0.0.1'&&/^[0-9]{4,5}$/.test(next.port)&&/^\/drydock-static-preview\/[a-f0-9]{32}\/$/.test(next.pathname)&&!next.search&&!next.hash;
   if((next.protocol==='https:'||localPreview)&&!next.username&&!next.password) void shell.openExternal(next.href);
  }catch{}
  return {action:'deny'};
 });
 require('./tool-view.cjs').installToolView({owner:win,valid:isWorkspaceSender,origin,secret});
 win.once('ready-to-show',()=>win.show());
 await loadWorkspacePage(win);
}
if(!app.requestSingleInstanceLock())app.quit();
else{
 app.on('second-instance',()=>{if(win){if(win.isMinimized())win.restore();win.focus();}});
 app.on('window-all-closed',()=>app.quit());
 app.on('will-quit',()=>engine?.kill());
 app.whenReady().then(launch).catch(error=>{dialog.showErrorBox('Could not start Drydock',error.message);app.quit();});
}
