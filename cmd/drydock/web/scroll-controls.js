'use strict';
(()=>{
 const targets={
  'setup-thread':'Chat messages','workspace-sidebar':'Workspace panel',
  'terminal-output':'Terminal output','terminal-controls':'Terminal controls',
  'file-pane':'File editor','workspace-source':'File contents','workspace-tabs':'Workspace tabs',
  'btw-guide':'Help guide','btw-thread':'Side chat','setup-guide':'Setup guide',
  'setup-chat-thread':'Setup chat','about-stage-detail':'About details'
 };
 const entries=[];
 let frame=0;
 const invalidate=()=>{
  if(!frame)frame=requestAnimationFrame(update);
 };
 const sizes=new ResizeObserver(invalidate);
 const svgNS='http://www.w3.org/2000/svg';
 function button(rail,port,label,direction,horizontal){
  const name=horizontal?(direction<0?'left':'right'):(direction<0?'up':'down');
  const node=document.createElement('button');
  node.type='button';
  node.setAttribute('aria-label','Scroll '+label+' '+name);
  node.setAttribute('aria-controls',port.id);
  node.title='Scroll '+name;
  const svg=document.createElementNS(svgNS,'svg');
  svg.setAttribute('viewBox','0 0 20 20');
  svg.setAttribute('aria-hidden','true');
  const path=document.createElementNS(svgNS,'path');
  path.setAttribute('d',{up:'M5 12l5-5 5 5',down:'M5 8l5 5 5-5',left:'M12 5l-5 5 5 5',right:'M8 5l5 5-5 5'}[name]);
  svg.append(path);node.append(svg);rail.append(node);
  node.addEventListener('click',()=>{
   if(node.getAttribute('aria-disabled')==='true')return;
   const size=horizontal?port.clientWidth:port.clientHeight;
   const amount=direction*Math.max(60,Math.round(size*.74));
   const behavior=matchMedia('(prefers-reduced-motion: reduce)').matches?'auto':'smooth';
   port.scrollBy(horizontal?{left:amount,behavior}:{top:amount,behavior});
  });
  return node;
 }
 for(const [id,label] of Object.entries(targets)){
  const port=document.getElementById(id);
  if(!port)continue;
  const horizontal=id==='workspace-tabs';
  const rail=document.createElement('div');
  rail.className='drydock-scroll-controls';
  rail.hidden=true;rail.setAttribute('role','group');rail.setAttribute('aria-label',label+' scrolling');
  if(horizontal)rail.style.gridAutoFlow='column';
  const back=button(rail,port,label,-1,horizontal),next=button(rail,port,label,1,horizontal);
  (port.closest('dialog')||document.body).append(rail);
  entries.push({port,rail,back,next,horizontal});
  port.addEventListener('scroll',invalidate,{passive:true});
  sizes.observe(port);
 }
 function update(){
  frame=0;
  // Read each scrollport first, then update the separate overlay controls.
  const measurements=entries.map(({port,horizontal})=>{
   const rect=port.getBoundingClientRect();
   const limit=horizontal?port.scrollWidth-port.clientWidth:port.scrollHeight-port.clientHeight;
   const position=horizontal?port.scrollLeft:port.scrollTop;
   return {rect,limit,position,visible:limit>3&&rect.width>80&&rect.height>(horizontal?28:76)&&port.getClientRects().length>0};
  });
  for(let i=0;i<entries.length;i++){
   const {rail,back,next,horizontal}=entries[i];
   const {rect,limit,position,visible}=measurements[i];
   if(rail.hidden===visible)rail.hidden=!visible;
   if(!visible)continue;
   rail.style.left=Math.round(rect.right-(horizontal?69:43))+'px';
   rail.style.top=Math.round(horizontal?(rect.top+3):(Math.min(rect.bottom,innerHeight)-66))+'px';
   back.setAttribute('aria-disabled',String(position<=2));
   next.setAttribute('aria-disabled',String(position>=limit-2));
  }
 }
 const root=document.getElementById('project-workspace');
 if(root){
  const changes=new MutationObserver(invalidate);
  changes.observe(root,{subtree:true,childList:true,characterData:true,attributes:true,attributeFilter:['hidden','open','class']});
 }
 for(const {port} of entries)port.closest('dialog')?.addEventListener('toggle',invalidate);
 addEventListener('resize',invalidate,{passive:true});
 invalidate();
})();
