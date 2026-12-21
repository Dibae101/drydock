'use strict';
const {app, BrowserWindow, dialog, session, shell}=require('electron');
const {randomBytes}=require('node:crypto');
const {spawn}=require('node:child_process');
const fs=require('node:fs');
const path=require('node:path');
const {createInterface}=require('node:readline');
const origin='http://127.0.0.1:8766';
let engine, win;
function startEngine(secret){
 const exe=process.platform==='win32'?'drydock.exe':'drydock';
 const binary=path.join(app.isPackaged?process.resourcesPath:__dirname,'engine',exe);
 const workspace=path.join(app.getPath('userData'),'workspace');
 fs.mkdirSync(workspace,{recursive:true,mode:0o700});
 return new Promise((resolve,reject)=>{
  engine=spawn(binary,['serve'],{cwd:workspace,env:{...process.env,DRYDOCK_DESKTOP_SESSION:secret},stdio:['pipe','pipe','ignore'],windowsHide:true});
  const reader=createInterface({input:engine.stdout});
  const timer=setTimeout(()=>reject(new Error('The bundled workspace did not start.')),10000);
  engine.once('error',()=>{clearTimeout(timer);reject(new Error('The bundled Drydock engine could not start.'));});
  engine.once('exit',()=>{clearTimeout(timer);reject(new Error('The workspace stopped. Check whether another Drydock Desktop process is running.'));});
  reader.on('line',line=>{if(line==='DRYDOCK_DESKTOP_READY'){clearTimeout(timer);resolve();}});
 });
}
async function launch(){
 const secret=randomBytes(32).toString('hex');
 await startEngine(secret);
 const isolated=session.fromPartition('persist:drydock-desktop');
 isolated.setPermissionRequestHandler((_web,_permission,callback)=>callback(false));
 isolated.setPermissionCheckHandler(()=>false);
 isolated.webRequest.onBeforeSendHeaders({urls:[origin+'/*']},(details,done)=>done({requestHeaders:{...details.requestHeaders,'X-Drydock-Desktop':secret}}));
 win=new BrowserWindow({title:'Drydock',width:1250,height:820,minWidth:760,minHeight:570,show:false,webPreferences:{
  session:isolated,sandbox:true,contextIsolation:true,nodeIntegration:false,webviewTag:false
 }});
 win.webContents.on('will-navigate',(event,url)=>{if(new URL(url).origin!==origin)event.preventDefault();});
 win.webContents.on('will-redirect',(event,url)=>{if(new URL(url).origin!==origin)event.preventDefault();});
 win.webContents.setWindowOpenHandler(({url})=>{
  try{
   const next=new URL(url);
   if(next.protocol==='https:'&&!next.username&&!next.password) void shell.openExternal(next.href);
  }catch{}
  return {action:'deny'};
 });
 win.once('ready-to-show',()=>win.show());
 await win.loadURL(origin+'/');
}
if(!app.requestSingleInstanceLock())app.quit();
else{
 app.on('second-instance',()=>{if(win){if(win.isMinimized())win.restore();win.focus();}});
 app.on('window-all-closed',()=>app.quit());
 app.on('will-quit',()=>engine?.kill());
 app.whenReady().then(launch).catch(error=>{dialog.showErrorBox('Could not start Drydock',error.message);app.quit();});
}
