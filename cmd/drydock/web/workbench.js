'use strict';
{
 const workspace=document.getElementById('project-workspace');
 const rail=document.getElementById('right-rail');
 const divider=workspace.querySelector('[data-rail=right]');
 const buttons=[...workspace.querySelectorAll('[data-panel-toggle]')];
 const panels=new Map(buttons.map(button=>[button.dataset.panelToggle,document.getElementById(button.getAttribute('aria-controls'))]));
 let selected='files';
 function show(panel){
  if(panel!==null&&!panels.has(panel))return;
  if(panel!==selected)rail.scrollTop=0;
  selected=panel;
  rail.hidden=divider.hidden=panel===null;
  workspace.classList.toggle('sidebar-closed',panel===null);
  for(const button of buttons){
   const active=button.dataset.panelToggle===panel;
   button.setAttribute('aria-expanded',String(active));
   panels.get(button.dataset.panelToggle).hidden=!active;
  }
 }
 for(const button of buttons)button.addEventListener('click',()=>show(selected===button.dataset.panelToggle?null:button.dataset.panelToggle));
 document.addEventListener('drydock:panel',event=>{
  if(!panels.has(event.detail))return;
  show(event.detail);
  if(event.detail==='tools')buttons.find(button=>button.dataset.panelToggle==='tools').focus({preventScroll:true});
 });
 rail.addEventListener('keydown',event=>{
  if(event.key!=='Escape'||event.defaultPrevented)return;
  const button=buttons.find(button=>button.dataset.panelToggle===selected);
  show(null);
  button?.focus();
 });
 show('files');
}
