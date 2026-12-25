'use strict';
const {randomUUID}=require('node:crypto');

function allowedRequest(request,origin,interactive){
 try{
  const url=new URL(request.url);
  if(url.origin!==origin||url.username||url.password||url.protocol!=='http:'||['subFrame','webSocket','object','ping'].includes(request.resourceType))return false;
  if(interactive)return true;
  if(!['GET','HEAD'].includes(request.method))return false;
  // View mode loads one page and its assets. Do not follow a tool's action links.
  const path=decodeURIComponent(url.pathname);
  if(/\b(?:logout|delete|restart|stop|toggle|disable|enable|cancel|buildWithParameters|doSubmit|doBuild|script|shutdown|exit)\b/i.test(path))return false;
  return request.resourceType!=='mainFrame'||/^\/(?:$|(?:login|signin|welcome|graph|query|overview|dashboard|status|manage|setupWizard)\/?$|drydock-static-preview\/[a-f0-9]{32}\/$)/.test(path);
 }catch{return false;}
}

function installToolView({owner,valid,origin,secret}){
 const {BrowserWindow,WebContentsView,ipcMain,session}=require('electron');
 ipcMain.on('drydock:tool-event',(e,kind)=>{
  if(lease?.interactive&&lease.web===e.sender&&e.senderFrame===e.sender.mainFrame&&!owner.isDestroyed()&&['button','link','field','form'].includes(kind))owner.webContents.send('drydock:tool-activity',kind);
 });
 let lease=null;
 function close(){
  const v=lease;lease=null;
  if(!v)return;
  clearInterval(v.heartbeat);v.cancel.abort();
  if(v.child&&!owner.isDestroyed())owner.contentView.removeChildView(v.child);
  if(v.hidden&&!v.hidden.isDestroyed())v.hidden.destroy();
  else if(v.web&&!v.web.isDestroyed())v.web.close();
  if(v.sandbox)void v.sandbox.clearStorageData().catch(()=>{});
 }
 owner.on('closed',close);
 owner.webContents.on('did-start-navigation',(_e,_url,inPlace,main)=>{if(main&&!inPlace)close();});
 owner.webContents.on('render-process-gone',close);
 function position(v,r){
  if(!v.child)return;
  if(!r||![r.x,r.y,r.width,r.height].every(Number.isFinite)){v.child.setVisible(false);return;}
  const zoom=owner.webContents.getZoomFactor(),bounds=owner.getContentBounds();
  const x=Math.round(r.x*zoom),y=Math.round(r.y*zoom);
  const width=Math.min(bounds.width-x,Math.floor(r.width*zoom)),height=Math.min(bounds.height-y,Math.floor(r.height*zoom));
  if(x<0||y<90||width<160||height<100){v.child.setVisible(false);return;}
  v.child.setBounds({x,y,width,height});v.child.setVisible(true);
 }
 function end(v,message){
  if(v!==lease)return;
  close();
  if(!owner.isDestroyed())owner.webContents.send('drydock:tool-ended',message);
 }
 async function open(input){
  close();
  if(!input||!['jenkins','grafana','prometheus','app','custom'].includes(input.tool))return {error:'Unknown tool.'};
  const interactive=input.interactive===true;
  const v=lease={cancel:new AbortController(),interactive};
  const timer=setTimeout(()=>end(v,'This tool did not respond. Check the selected port and SSH connection.'),32000);
  try{
   const reply=await fetch(origin+'/api/workflow/tool-view',{method:'POST',redirect:'error',signal:v.cancel.signal,
    headers:{'Content-Type':'application/json','X-Drydock-Desktop':secret,'X-Drydock-View':secret},
    body:JSON.stringify({Project:input.project,Run:input.run,Tool:input.tool,Port:input.port,Interactive:interactive})});
   if(!reply.ok){
    const error=reply.status===409?(await reply.text()).trim():'Choose a connected project and try again.';
    if(lease===v)close();return {error};
   }
   const reader=reply.body.getReader();
   let line='';
   while(!line.includes('\n')){
    const part=await reader.read();
    if(part.done||line.length>3000)throw Error();
    line+=Buffer.from(part.value).toString('utf8');
   }
   const relay=JSON.parse(line);
   if(v!==lease)return {};
   if(!/^http:\/\/127\.0\.0\.1:\d+$/.test(relay.origin)||!relay.key||new URL(relay.path,relay.origin).origin!==relay.origin)throw Error();
   reader.read().then(()=>end(v,'Private view ended. Reconnect to refresh it.'),()=>end(v,'Tool connection lost. Check the server and reopen the view.'));
   const isolated=v.sandbox=session.fromPartition('tool-'+randomUUID(),{cache:false});
   isolated.setPermissionCheckHandler(()=>false);
   isolated.setPermissionRequestHandler((_wc,_permission,done)=>done(false));
   isolated.setDevicePermissionHandler(()=>false);
   isolated.on('will-download',event=>event.preventDefault());
   isolated.webRequest.onBeforeRequest((d,done)=>done({cancel:!allowedRequest(d,relay.origin,interactive)}));
   isolated.webRequest.onBeforeSendHeaders((d,done)=>{
    if(!allowedRequest(d,relay.origin,interactive))return done({cancel:true});
    done({requestHeaders:{...d.requestHeaders,'X-Drydock-View':relay.key}});
   });
   isolated.webRequest.onHeadersReceived((d,done)=>{
    const headers=d.responseHeaders||{};
    const csp=Object.keys(headers).find(k=>k.toLowerCase()==='content-security-policy')||'Content-Security-Policy';
    headers[csp]=[...(headers[csp]||[]),"connect-src 'self'; frame-src 'none'; object-src 'none'; worker-src 'none'; form-action "+(interactive?"'self'":"'none'")];
    done({responseHeaders:headers});
   });
   const webPreferences={session:isolated,sandbox:true,nodeIntegration:false,contextIsolation:true,webviewTag:false,webSecurity:true,devTools:false,disableDialogs:true,backgroundThrottling:false,autoplayPolicy:'document-user-activation-required'};
   if(interactive){
    webPreferences.preload=require('node:path').join(__dirname,'tool-activity.cjs');
    v.child=new WebContentsView({webPreferences});v.child.setVisible(false);
    owner.contentView.addChildView(v.child);v.web=v.child.webContents;
   }else{
    // No focusable child is attached in view mode. The workspace only sees a bitmap.
    v.hidden=new BrowserWindow({show:false,width:1120,height:760,useContentSize:true,webPreferences:{...webPreferences,offscreen:true}});
    v.web=v.hidden.webContents;
    v.web.setFrameRate(3);
    v.web.on('paint',(_event,_dirty,image)=>{if(!image.isEmpty())v.image=image;});
   }
   const wc=v.web;
   wc.setWindowOpenHandler(()=>({action:'deny'}));
   wc.setWebRTCIPHandlingPolicy('disable_non_proxied_udp');
   wc.on('will-attach-webview',e=>e.preventDefault());
   wc.on('will-navigate',(e,url)=>{if(!interactive||!allowedRequest({url,method:'GET',resourceType:'mainFrame'},relay.origin,true))e.preventDefault();});
   wc.on('will-redirect',(e,url)=>{if(!allowedRequest({url,method:'GET',resourceType:'mainFrame'},relay.origin,interactive))e.preventDefault();});
   wc.on('render-process-gone',()=>end(v,'The tool window stopped. Reopen it to continue.'));
   wc.on('did-navigate',(_e,_url,code)=>{v.status=code;if(v.ready&&interactive&&v===lease&&!owner.isDestroyed())owner.webContents.send('drydock:tool-activity','page');if(code===502||code===504)end(v,'No response on this port. Check that the service is running on the selected target.');});
   const home=relay.origin+(input.tool==='jenkins'?'/login':relay.path);
   await wc.loadURL(home);
   if(v!==lease)return {};
   v.ready=true;
   // An SSH heartbeat alone says nothing about a stopped service. Probe the
   // original endpoint without cookies, following no redirects.
   v.heartbeat=setInterval(async()=>{
    try{
     const res=await fetch(home,{method:'HEAD',headers:{'X-Drydock-View':relay.key},redirect:'manual',signal:AbortSignal.any([v.cancel.signal,AbortSignal.timeout(10000)])});
     if(res.status>=500)end(v,'The tool stopped responding. Check the service and reopen the view.');
    }catch{end(v,'The tool connection was interrupted. Check the service and reopen the view.');}
   },20000);
   return {port:relay.port,status:v.status,interactive};
  }catch{
   if(v===lease)close();
   return {error:'Could not load the private page. Check its port, HTTP support and SSH permissions.'};
  }finally{clearTimeout(timer);}
 }
 ipcMain.handle('drydock:tool-view',async(e,action,arg)=>{
  if(!valid(e))return {};
  if(action==='open')return open(arg);
  if(action==='close'){close();return {};}
  const v=lease;
  if(!v?.ready)return {};
  if(action==='layout'){position(v,arg);return {};}
  if(action==='snapshot'&&!v.interactive&&!v.busy){
   v.busy=true;
   try{
    // Only geometry leaves the guest, never DOM text, typed values or cookies.
    const points=arg?.guided?await v.web.executeJavaScript(`['header,nav,[role="banner"]','main,[role="main"],form,table','button,input[type="submit"],a[href]'].map(s=>{
     const node=document.querySelector(s);if(!node)return null;
     const r=node.getBoundingClientRect();if(r.width<3||r.height<3)return null;
     return [Math.round((r.x+Math.min(36,r.width/2))/innerWidth*1000),Math.round((r.y+Math.min(24,r.height/2))/innerHeight*1000)];
    })`).catch(()=>[]):[];
    const pic=v.image;
    if(lease===v&&pic&&!pic.isEmpty())return {image:new Uint8Array(pic.resize({width:1120}).toJPEG(86)),points:Array.isArray(points)?points.slice(0,3).map(point=>Array.isArray(point)&&point.length===2&&point.every(x=>Number.isFinite(x)&&x>=0&&x<=1000)?point:null):[]};
   }catch{return {};}finally{v.busy=false;}
  }
  return {};
 });
}
module.exports={installToolView,allowedRequest};
