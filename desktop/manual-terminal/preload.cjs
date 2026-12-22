'use strict';
const {contextBridge,ipcRenderer}=require('electron');
contextBridge.exposeInMainWorld('manualTerminal',{
 start:(cols,rows)=>ipcRenderer.invoke('drydock:manual-terminal-start',{cols,rows}),
 write:data=>ipcRenderer.send('drydock:manual-terminal-input',data),
 resize:(cols,rows)=>ipcRenderer.send('drydock:manual-terminal-resize',{cols,rows}),
 consumed:length=>ipcRenderer.send('drydock:manual-terminal-consumed',length),
 onOutput:callback=>ipcRenderer.on('drydock:manual-terminal-output',(_e,data)=>callback(data)),
 onTheme:callback=>ipcRenderer.on('drydock:manual-terminal-theme',(_e,theme)=>callback(theme)),
 onExit:callback=>ipcRenderer.on('drydock:manual-terminal-exited',(_e,code)=>callback(code))
});
