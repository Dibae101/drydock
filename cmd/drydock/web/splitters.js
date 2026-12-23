'use strict';
{
 const desktop=matchMedia('(min-width:761px)');
 const workspace=document.getElementById('project-workspace');
 const handle=workspace?.querySelector('[data-rail=right]');
 if(handle){
 const storage='drydock.panel-widths.v1';
 const min=210, center=396, limit=700, defaultWidth=286;
 let desired=null, actual=defaultWidth, drag=null;
 try{
  const data=JSON.parse(localStorage.getItem(storage)||'{}');
  if(Number.isFinite(data.right)&&data.right>=180&&data.right<=limit)desired=Math.max(min,data.right);
 }catch(_){}
 const max=()=>Math.max(min,Math.min(limit,workspace.clientWidth-center));
 const save=()=>{try{localStorage.setItem(storage,JSON.stringify({right:desired}));}catch(_){}};
 function paint(){
  actual=Math.min(max(),desired??defaultWidth);
  workspace.style.setProperty('--right-rail-width',actual+'px');
  handle.setAttribute('aria-valuemin',min);
  handle.setAttribute('aria-valuemax',max());
  handle.setAttribute('aria-valuenow',actual);
  handle.setAttribute('aria-valuetext',actual+' pixels wide');
 }
 function apply(width){desired=Math.round(Math.max(min,Math.min(max(),width)));paint();}
 handle.addEventListener('pointerdown',event=>{
  if(event.button!==0||!desktop.matches||drag)return;
  event.preventDefault();handle.focus();
  drag={id:event.pointerId,x:event.clientX,width:actual};
  handle.setPointerCapture(event.pointerId);
  handle.setAttribute('data-dragging','');
  document.documentElement.classList.add('rail-resizing');
 });
 handle.addEventListener('pointermove',event=>{
  if(drag?.id===event.pointerId)apply(drag.width+event.clientX-drag.x);
 });
 handle.addEventListener('lostpointercapture',()=>{
  if(!drag)return;
  drag=null;handle.removeAttribute('data-dragging');document.documentElement.classList.remove('rail-resizing');save();
 });
 handle.addEventListener('dblclick',()=>{desired=null;paint();save();});
 handle.addEventListener('keydown',event=>{
  const step=event.shiftKey?48:16;
  if(event.key==='Home')apply(min);
  else if(event.key==='End')apply(max());
  else if(event.key==='ArrowLeft')apply(actual-step);
  else if(event.key==='ArrowRight')apply(actual+step);
  else return;
  event.preventDefault();save();
 });
 new ResizeObserver(paint).observe(workspace);
 paint();
 }
}
