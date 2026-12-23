'use strict';
{
 const select=document.getElementById('workflow-mode');
 const control=document.getElementById('workflow-mode-picker');
 const description=document.getElementById('workflow-mode-summary');
 const buttons=[...control.querySelectorAll('[data-mode]')];
 function sync(){
  const mode=select.value==='auto'?'auto':'plan';
  for(const button of buttons)button.setAttribute('aria-pressed',String(button.dataset.mode===mode));
  description.textContent=mode==='auto'?'Checks + local drafts only.':'Review one step at a time.';
 }
 for(const button of buttons)button.addEventListener('click',()=>{
  if(button.dataset.mode===select.value)return;
  select.value=button.dataset.mode;
  select.dispatchEvent(new Event('change',{bubbles:true}));
 });
 select.addEventListener('change',sync);
 select.addEventListener('focus',()=>buttons.find(button=>button.dataset.mode===select.value)?.focus({preventScroll:true}));
 window.focusDrydockMode=()=>buttons.find(button=>button.dataset.mode===select.value)?.focus({preventScroll:true});
 sync();
}
