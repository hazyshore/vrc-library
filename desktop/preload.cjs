'use strict';
const {contextBridge,ipcRenderer}=require('electron');
contextBridge.exposeInMainWorld('desktop',{
  command:(action,payload)=>ipcRenderer.invoke('desktop-command',{action,payload}),
  state:()=>ipcRenderer.invoke('desktop-state'),
  onState:handler=>ipcRenderer.on('desktop-state',(_event,value)=>handler(value))
});
