'use strict';
const {contextBridge,ipcRenderer,webUtils}=require('electron');
if(process.isMainFrame&&location.origin==='http://127.0.0.1:8766')contextBridge.exposeInMainWorld('drydockWorkspaceReset',{reset:reason=>ipcRenderer.invoke('drydock:reset-workspace',reason)});
if(process.isMainFrame&&location.origin==='http://127.0.0.1:8766')
 contextBridge.exposeInMainWorld('drydockSavedModel',{call:(action,payload)=>ipcRenderer.invoke('drydock:model-profile',action,payload)});
if(process.isMainFrame&&location.origin==='http://127.0.0.1:8766')
 contextBridge.exposeInMainWorld('drydockToolView',{
  call:(action,input)=>ipcRenderer.invoke('drydock:tool-view',action,input),
  onActivity:callback=>ipcRenderer.on('drydock:tool-activity',(_event,kind)=>callback(kind)),
  onEnded:callback=>ipcRenderer.on('drydock:tool-ended',(_event,reason)=>callback(reason))
 });
if(process.argv.includes('--drydock-local-build'))contextBridge.exposeInMainWorld('drydockLocalBuild',{
 refresh:()=>ipcRenderer.invoke('drydock:refresh-local-build'),
 reloadWorkspace:()=>ipcRenderer.invoke('drydock:reload-workspace')
});

if(process.platform==='darwin')contextBridge.exposeInMainWorld('drydockManualShell',{open:(rect,theme,target)=>ipcRenderer.invoke('drydock:open-manual-terminal',rect,theme,target),
 layout:(rect,theme)=>ipcRenderer.send('drydock:layout-manual-terminal',rect,theme),
 close:()=>ipcRenderer.invoke('drydock:close-manual-terminal')});


// Only genuine user input on the SSH picker can expose a local file path.
// Do not read its bytes or expose a general-purpose file API to the renderer.
if(process.isMainFrame&&location.origin==='http://127.0.0.1:8766'&&webUtils?.getPathForFile){
 contextBridge.exposeInMainWorld('drydockKeyFiles',{available:true});
 const zone=event=>event.target?.closest?.('[data-ssh-key-drop]');
 function setChosenPath(area,files){
  if(!area)return;
  const field=area.querySelector('[data-ssh-key-path]'), note=area.querySelector('[data-ssh-key-note]');
  if(!field||!note)return;
  if(files?.length!==1){note.textContent='Choose one local key file.';return;}
  let path='';
  try{path=webUtils.getPathForFile(files[0]);}catch{}
  if(!path){note.textContent='Could not read the local path. Enter it manually instead.';return;}
  field.value=path;
  const filename=files[0].name||path.split(/[/\\]/).at(-1);
  note.textContent=filename+' selected. The key stays on this computer.';
 }
 window.addEventListener('dragover',event=>{
  if(event.isTrusted&&zone(event)&&Array.from(event.dataTransfer?.types||[]).includes('Files'))event.preventDefault();
 },true);
 window.addEventListener('drop',event=>{
  const area=zone(event);
  if(!event.isTrusted||!area||!event.dataTransfer?.files?.length)return;
  event.preventDefault();event.stopPropagation();
  setChosenPath(area,event.dataTransfer.files);
 },true);
 window.addEventListener('change',event=>{
  if(!event.isTrusted||!event.target?.matches?.('input[type=file][data-ssh-key-picker]'))return;
  setChosenPath(zone(event),event.target.files);
  event.target.value='';
 },true);
}
