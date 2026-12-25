'use strict';
// Privilege-free, one-way interaction categories. No exposed page API, selectors,
// page text, field contents, keys, coordinates or addresses leave the guest.
const {ipcRenderer}=require('electron');
if(process.isMainFrame){
 window.addEventListener('click',e=>{
  if(!e.isTrusted)return;
  const control=e.target?.closest?.('a,button,input,select,textarea,[role=button]');
  if(!control)return;
  const tag=control.tagName.toLowerCase();
  const kind=tag==='a'?'link':tag==='button'||control.getAttribute('role')==='button'||['submit','button'].includes(control.type)?'button':'field';
  ipcRenderer.send('drydock:tool-event',kind);
 },true);
 window.addEventListener('submit',e=>{if(e.isTrusted)ipcRenderer.send('drydock:tool-event','form');},true);
}
