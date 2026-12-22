'use strict';
const {contextBridge,ipcRenderer}=require('electron');
if(process.argv.includes('--drydock-local-build'))contextBridge.exposeInMainWorld('drydockLocalBuild',{
 refresh:()=>ipcRenderer.invoke('drydock:refresh-local-build')
});

if(process.platform==='darwin')contextBridge.exposeInMainWorld('drydockManualShell',{open:(rect,theme,target)=>ipcRenderer.invoke('drydock:open-manual-terminal',rect,theme,target),
 layout:(rect,theme)=>ipcRenderer.send('drydock:layout-manual-terminal',rect,theme),
 close:()=>ipcRenderer.invoke('drydock:close-manual-terminal')});
