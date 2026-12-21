'use strict';
{
 const desktop=matchMedia('(min-width:821px)');
 const compact=matchMedia('(max-width:1050px)');
 const workspace=document.getElementById('project-workspace');
 const storage='drydock.panel-widths.v1';
 const handles=Object.fromEntries([...workspace.querySelectorAll('[data-rail]')].map(el=>[el.dataset.rail,el]));
 const min={left:164,right:180}, center=320, limit=700;
 const desired={left:null,right:null};
 let actual={left:204,right:260};
 try{
  const data=JSON.parse(localStorage.getItem(storage)||'{}');
  for(const side in desired)if(Number.isFinite(data[side])&&data[side]>=min[side]&&data[side]<=limit)desired[side]=data[side];
 }catch(_){}
 const defaults=()=>compact.matches?{left:174,right:208}:{left:204,right:260};
 const other=side=>side==='left'?'right':'left';
 const available=()=>Math.max(min.left+min.right,workspace.clientWidth-center);
 const saved=()=>{try{localStorage.setItem(storage,JSON.stringify(desired));}catch(_){}};
 const max=(side,pair)=>Math.min(limit,available()-pair[other(side)]);
 function paint(){
  if(!desktop.matches||!workspace.clientWidth)return;
  const base=defaults(), a=available();
  const proposed={left:desired.left??base.left,right:desired.right??base.right};
  const extra=Math.max(0,proposed.left+proposed.right-a);
  const room=proposed.left+proposed.right-min.left-min.right;
  const left=proposed.left-(room>0?Math.ceil(extra*(proposed.left-min.left)/room):0);
  actual={left,right:proposed.right-extra+(proposed.left-left)};
  for(const side in handles){
   workspace.style.setProperty('--'+side+'-rail-width',actual[side]+'px');
   handles[side].setAttribute('aria-valuemin',min[side]);
   handles[side].setAttribute('aria-valuemax',max(side,actual));
   handles[side].setAttribute('aria-valuenow',actual[side]);
   handles[side].setAttribute('aria-valuetext',actual[side]+' pixels wide');
  }
 }
 function apply(side,width){
  // Snapshot the opposite rail only if its preferred size would squeeze the chat.
  const opposite=other(side);
  const preferred=desired[opposite]??defaults()[opposite];
  if(preferred!==actual[opposite])desired[opposite]=actual[opposite];
  desired[side]=Math.round(Math.max(min[side],Math.min(max(side,actual),width)));
  paint();
 }
 for(const [side,handle] of Object.entries(handles)){
  let drag=null;
  handle.addEventListener('pointerdown',e=>{
   if(e.button!==0||!desktop.matches||drag)return;
   e.preventDefault();handle.focus();
   drag={id:e.pointerId,x:e.clientX,width:actual[side]};
   handle.setPointerCapture(e.pointerId);
   handle.setAttribute('data-dragging','');
   document.documentElement.classList.add('rail-resizing');
  });
  handle.addEventListener('pointermove',e=>{
   if(drag?.id!==e.pointerId)return;
   apply(side,drag.width+(e.clientX-drag.x)*(side==='left'?1:-1));
  });
  handle.addEventListener('lostpointercapture',()=>{
   if(!drag)return;
   drag=null;handle.removeAttribute('data-dragging');document.documentElement.classList.remove('rail-resizing');saved();
  });
  handle.addEventListener('dblclick',()=>{desired[side]=null;paint();saved();});
  handle.addEventListener('keydown',e=>{
   const step=e.shiftKey?48:16;
   const delta=((e.key==='ArrowRight')?step:-step)*(side==='left'?1:-1);
   if(e.key==='Home')apply(side,min[side]);
   else if(e.key==='End')apply(side,max(side,actual));
   else if(e.key==='ArrowLeft'||e.key==='ArrowRight')apply(side,actual[side]+delta);
   else return;
   e.preventDefault();saved();
  });
 }
 new ResizeObserver(paint).observe(workspace);
 desktop.addEventListener('change',paint);
 compact.addEventListener('change',paint);
 paint();
}
