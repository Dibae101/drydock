'use strict';
const {app,WebContentsView,dialog,ipcMain,session}=require('electron');
const path=require('node:path');
const {pathToFileURL}=require('node:url');
const {execFile}=require('node:child_process');
const {promisify}=require('node:util');
const resolveFile=promisify(execFile);

function installManualTerminal(getWorkspace,origin,getEnginePath,getWorkspacePath){
 const page=path.join(__dirname,'index.html'),pageURL=pathToFileURL(page).href;
 let view=null,owner=null,terminal=null,pending=0,paused=false,theme='light',launch=null,opening=false;
 const supported=process.platform==='darwin';
 const ownsTerminal=event=>view&&!view.webContents.isDestroyed()&&event.sender===view.webContents&&
  event.senderFrame===event.sender.mainFrame&&event.senderFrame.url===pageURL;
 const ownsWorkspace=event=>{
  const workspace=getWorkspace();
  return workspace&&!workspace.isDestroyed()&&event.sender===workspace.webContents&&
   event.senderFrame===event.sender.mainFrame&&event.senderFrame.url===origin+'/';
 };
 const emit=(channel,data)=>{if(view&&!view.webContents.isDestroyed())view.webContents.send(channel,data);};
 function stop(){
  const prior=terminal;terminal=null;pending=0;paused=false;
  if(prior)try{prior.kill();}catch{}
 }
 function dispose(){
  stop();
  const old=view,workspace=owner;view=null;owner=null;launch=null;
  if(!old)return;
  if(workspace&&!workspace.isDestroyed()&&workspace.contentView.children.includes(old))workspace.contentView.removeChildView(old);
  if(!old.webContents.isDestroyed())old.webContents.close();
 }
 function hide(){
  if(!view||!owner||owner.isDestroyed())return;
  view.setVisible(false);
  if(owner.contentView.children.includes(view))owner.contentView.removeChildView(view);
 }
 function layout(dimensions,newTheme){
  const color=newTheme==='dark'?'dark':'light';
  if(color!==theme){theme=color;emit('drydock:manual-terminal-theme',theme);}
  if(!view||!owner||owner.isDestroyed())return false;
  if(!dimensions){hide();return true;}
  const {x,y,width,height}=dimensions;
  if(![x,y,width,height].every(Number.isFinite))return false;
  const scale=owner.webContents.getZoomFactor();
  const bounds=owner.getContentBounds();
  const left=Math.max(0,Math.round(x*scale)),top=Math.max(0,Math.round(y*scale));
  const w=Math.min(bounds.width-left,Math.floor(width*scale)),h=Math.min(bounds.height-top,Math.floor(height*scale));
  if(w<100||h<100){hide();return false;}
  if(!owner.contentView.children.includes(view))owner.contentView.addChildView(view);
  view.setBounds({x:left,y:top,width:w,height:h});
  view.setVisible(true);
  return true;
 }
 async function resolveSSH(request){
  if(!['server','aws','azure'].includes(request.target)||!['agent','key'].includes(request.auth)||
     typeof request.profile!=='string'||!/^[a-f0-9]{64}$/.test(request.profile))throw Error('Unverified profile');
  const {stdout}=await resolveFile(getEnginePath(),['manual-ssh-launch',request.target,request.profile,request.auth],
   {cwd:getWorkspacePath(),env:{HOME:app.getPath('home')},timeout:3000,maxBuffer:32768});
  const result=JSON.parse(stdout);
  if(typeof result.label!=='string'||result.label.length>340||!Array.isArray(result.args)||
     result.args.some(arg=>typeof arg!=='string'||arg.includes('\0'))||typeof result.agent!=='boolean')throw Error('Invalid launch request');
  return result;
 }
 async function open(dimensions,color,request){
  const workspace=getWorkspace();
  if(!supported||!workspace||workspace.isDestroyed())return {status:'unavailable'};
  const kind=request?'ssh':'local';
  if(request&&(!['server','aws','azure'].includes(request.target)||!['agent','key'].includes(request.auth)||
     typeof request.profile!=='string'||!/^[a-f0-9]{64}$/.test(request.profile)))return {status:'verify'};
  const binding=kind==='ssh'?JSON.stringify([request.target,request.profile,request.auth]):'local';
  if(view&&launch?.binding!==binding)return {status:'end-first'};
  if(!view){
   let ssh=null;
   if(request){
    try{ssh=await resolveSSH(request);}catch{return {status:'verify'};}
    const confirm=await dialog.showMessageBox(workspace,{type:'question',message:'Open SSH shell on '+ssh.label+'?',
     detail:'Commands you type here run on that server. This session is separate from Drydock Chat and deployment runs.',
     buttons:['Cancel','Connect'],defaultId:0,cancelId:0,noLink:true});
    if(confirm.response!==1||workspace.isDestroyed())return {status:'cancelled'};
    // Re-read after consent; if the saved profile was replaced, do not connect.
    try{const latest=await resolveSSH(request);if(JSON.stringify(latest)!==JSON.stringify(ssh))return {status:'verify'};}catch{return {status:'verify'};}
   }
   launch={kind,binding,ssh};
   const isolated=session.fromPartition('drydock-private-terminal');
   isolated.setPermissionRequestHandler((_c,_p,answer)=>answer(false));
   isolated.setPermissionCheckHandler(()=>false);
   isolated.webRequest.onBeforeRequest({urls:['http://*/*','https://*/*','ws://*/*','wss://*/*']},(_request,done)=>done({cancel:true}));
   const child=new WebContentsView({webPreferences:{session:isolated,preload:path.join(__dirname,'preload.cjs'),sandbox:true,
    contextIsolation:true,nodeIntegration:false,webviewTag:false}});
   view=child;owner=workspace;
   child.setVisible(false);
   child.webContents.on('will-navigate',event=>event.preventDefault());
   child.webContents.on('will-redirect',event=>event.preventDefault());
   child.webContents.setWindowOpenHandler(()=>({action:'deny'}));
   child.webContents.once('render-process-gone',()=>{if(view===child)dispose();});
   workspace.once('closed',()=>{if(view===child)dispose();});
   workspace.webContents.once('did-start-loading',()=>{if(view===child)dispose();});
   if(!layout(dimensions,color)){dispose();return {status:'unavailable'};}
   try{await child.webContents.loadFile(page);}
   catch{if(view===child)dispose();return {status:'failed'};}
  }else if(!layout(dimensions,color))return {status:'unavailable'};
  view?.webContents.focus();
  return {status:'opened'};
 }
 ipcMain.handle('drydock:open-manual-terminal',async(event,dimensions,color,request)=>{
  if(!ownsWorkspace(event)||opening)return {status:'unavailable'};
  opening=true;
  try{return await open(dimensions,color,request);}
  finally{opening=false;}
 });
 ipcMain.on('drydock:layout-manual-terminal',(event,dimensions,color)=>{
  if(ownsWorkspace(event))layout(dimensions,color);
 });
 ipcMain.handle('drydock:close-manual-terminal',event=>{
  if(!ownsWorkspace(event))return false;
  dispose();return true;
 });
 ipcMain.handle('drydock:manual-terminal-start',(event,size)=>{
  if(!ownsTerminal(event)||!supported||terminal||!launch)return false;
  const cols=Number(size?.cols),rows=Number(size?.rows);
  if(!Number.isInteger(cols)||!Number.isInteger(rows)||cols<20||cols>350||rows<5||rows>120)return false;
  try{
   const {spawn}=require('node-pty');
   const home=app.getPath('home');
   // The manual shell inherits no Drydock session tokens, model tokens, or SSH agent configuration.
   const env={HOME:home,USER:app.getPath('home').split(path.sep).at(-1),SHELL:'/bin/zsh',
    PATH:'/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin',TERM:'xterm-256color',COLORTERM:'truecolor',
    LANG:'en_US.UTF-8'};
   const ssh=launch.ssh;
   if(ssh?.agent&&process.env.SSH_AUTH_SOCK)env.SSH_AUTH_SOCK=process.env.SSH_AUTH_SOCK;
   const child=spawn(ssh?'/usr/bin/ssh':'/bin/zsh',ssh?ssh.args:['-f'],{name:'xterm-256color',cols,rows,cwd:home,env});
   terminal=child;
   child.onData(data=>{
    if(child!==terminal)return;
    pending+=data.length;
    emit('drydock:manual-terminal-output',data);
    if(pending>262144&&!paused){paused=true;child.pause();}
   });
   child.onExit(({exitCode})=>{
    if(child!==terminal)return;
    terminal=null;paused=false;pending=0;
    emit('drydock:manual-terminal-exited',exitCode);
   });
   return {running:true,theme,remote:!!ssh,label:ssh?.label||''};
  }catch{return false;}
 });
 ipcMain.on('drydock:manual-terminal-input',(event,data)=>{
  if(ownsTerminal(event)&&terminal&&typeof data==='string'&&data.length<=16384)terminal.write(data);
 });
 ipcMain.on('drydock:manual-terminal-resize',(event,size)=>{
  const {cols,rows}=size||{};
  if(ownsTerminal(event)&&terminal&&Number.isInteger(cols)&&Number.isInteger(rows)&&cols>=20&&cols<=350&&rows>=5&&rows<=120)
   terminal.resize(cols,rows);
 });
 ipcMain.on('drydock:manual-terminal-consumed',(event,length)=>{
  if(!ownsTerminal(event)||!terminal||!Number.isInteger(length)||length<0||length>pending)return;
  pending-=length;
  if(paused&&pending<65536){paused=false;terminal.resume();}
 });
 app.on('will-quit',dispose);
 return ()=>!!(terminal||view||opening);
}
module.exports={installManualTerminal};
