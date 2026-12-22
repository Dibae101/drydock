import {spawn} from 'node:child_process';
import {mkdtemp,rm} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
if(!process.argv[2]) throw Error('Usage: node scripts/check-chat-contrast.mjs /path/to/chrome-headless-shell (start Drydock first)');
const profile=await mkdtemp(join(tmpdir(),'drydock-visual-'));
const child=spawn(process.argv[2],['--remote-debugging-port=0','--user-data-dir='+profile,'--window-size=1440,900','about:blank'],{stdio:['ignore','ignore','pipe']});
const delay=ms=>new Promise(r=>setTimeout(r,ms));
let ws;
try {
 const origin=await new Promise((ok,no)=>{let timer=setTimeout(()=>no(Error('Chromium startup timeout')),8000);child.stderr.on('data',d=>{const m=String(d).match(/DevTools listening on ws:\/\/([^/]+)/);if(m){clearTimeout(timer);ok('http://'+m[1])}});child.on('error',no)});
 const [tab]=await (await fetch(origin+'/json/list')).json();
 ws=new WebSocket(tab.webSocketDebuggerUrl);
 await new Promise((r,j)=>{ws.onopen=r;ws.onerror=j});
 let n=0;const pending=new Map();
 ws.onmessage=e=>{const m=JSON.parse(e.data); if(pending.has(m.id)){const [r,j]=pending.get(m.id);pending.delete(m.id);m.error?j(m.error):r(m.result)}};
 const send=(method,params={})=>new Promise((r,j)=>{const id=++n;pending.set(id,[r,j]);ws.send(JSON.stringify({id,method,params}))});
 async function run(expression){const x=await send('Runtime.evaluate',{expression,awaitPromise:true,returnByValue:true});if(x.exceptionDetails)throw Error(x.result.description);return x.result.value}
 const wait=async(exp)=>{for(let i=0;i<100;i++){if(await run(exp))return;await delay(120)}throw Error('Timed out: '+exp)};
 await send('Page.navigate',{url:'http://127.0.0.1:8765/'});
 await wait("document.querySelector('#starter-pipeline')?.checkVisibility()");
 await wait("!!document.querySelector('#chat-starters [data-start-route=local]')");
 await run("document.querySelector('#chat-starters [data-start-route=local]').click()");
 await wait("!!document.querySelector('.chat-connection-review .chat-primary-action')");
 const primary='.chat-connection-review .chat-primary-action';
 if(await run("document.querySelector("+JSON.stringify(primary)+").textContent")!=='Continue to project source')throw Error('wrong connection action');
 async function rect(s){return run("(()=>{const e=document.querySelector("+JSON.stringify(s)+");e.scrollIntoView({block:'center'});const r=e.getBoundingClientRect();return {x:r.x+r.width/2,y:r.y+r.height/2}})()")}
 async function colors(s){
  return run("(()=>{const e=document.querySelector("+JSON.stringify(s)+");const st=getComputedStyle(e);let b=e;while(b&&getComputedStyle(b).backgroundColor==='rgba(0, 0, 0, 0)')b=b.parentElement;const rd=c=>{let a=c.match(/[\\d.]+/g).slice(0,3).map(Number);return c.startsWith('color(srgb')?a.map(x=>x*255):a};const lum=c=>rd(c).reduce((s,x,i)=>{x/=255;return s+[.2126,.7152,.0722][i]*(x<=.04045?x/12.92:((x+.055)/1.055)**2.4)},0);const bg=getComputedStyle(b||document.body).backgroundColor;let x=lum(st.color),y=lum(bg);return {ratio:(Math.max(x,y)+.05)/(Math.min(x,y)+.05),bg,fg:st.color,hover:e.matches(':hover'),outline:st.outlineWidth,filter:st.filter}})()");
 }
 function check(x,label){if(x.ratio<4.5||!Number.isFinite(x.ratio))throw Error(label+' '+JSON.stringify(x));}
 for(const theme of ['light','dark']){
  await run("document.documentElement.dataset.theme="+JSON.stringify(theme));
  for(const sel of [primary,'.chat-connection-review .chat-secondary-action','#target-check .composer-send']){
   await send('Input.dispatchMouseEvent',{type:'mouseMoved',x:2,y:2});
   const normal=await colors(sel);check(normal,theme+' normal '+sel);
   const p=await rect(sel);
   await send('Input.dispatchMouseEvent',{type:'mouseMoved',...p});await delay(80);
   const hover=await colors(sel);check(hover,theme+' hover '+sel);if(!hover.hover||normal.bg===hover.bg) throw Error('Hover did not change: '+sel);
   if(sel===primary){
    await send('Input.dispatchMouseEvent',{type:'mousePressed',button:'left',clickCount:1,...p});
    check(await colors(sel),theme+' pressed');
    await send('Input.dispatchMouseEvent',{type:'mouseMoved',x:4,y:4,buttons:1});
    await send('Input.dispatchMouseEvent',{type:'mouseReleased',x:4,y:4,button:'left',clickCount:1});
    await send('Input.dispatchKeyEvent',{type:'keyDown',key:'Tab',code:'Tab',windowsVirtualKeyCode:9});
    await run("document.querySelector("+JSON.stringify(sel)+").focus()");
    if((await colors(sel)).outline!=='2px')throw Error('Keyboard focus ring missing');
   }
   console.log(theme,sel,normal.ratio.toFixed(2),hover.ratio.toFixed(2));
  }
  await run("(()=>{const e=document.querySelector("+JSON.stringify(primary)+");e.disabled=true})()");
  const p=await rect(primary);
  await send('Input.dispatchMouseEvent',{type:'mouseMoved',...p});await delay(60);
  if(await run("getComputedStyle(document.querySelector("+JSON.stringify(primary)+")).cursor")!=='not-allowed')throw Error('Disabled action cursor');
  await run("document.querySelector("+JSON.stringify(primary)+").disabled=false");
  for(const panel of ['files','project','tools','cloud','status','settings']){
   await run("document.querySelector('[data-panel-toggle=\""+panel+"\"]').click()");
   await wait("document.getElementById('panel-"+panel+"').checkVisibility()");
   const summary=await run("Array.from(document.querySelectorAll('#panel-"+panel+" :is(button,select,summary)')).filter(e=>e.checkVisibility()).length");
   if(!summary)throw Error('No visible controls '+panel);
   console.log(theme,panel,summary,'visible controls');
   await run("document.querySelector('[data-panel-toggle=\""+panel+"\"]').click()");
  }
 }
} finally {ws?.close();child.kill();await delay(350);await rm(profile,{recursive:true,force:true,maxRetries:2})}
