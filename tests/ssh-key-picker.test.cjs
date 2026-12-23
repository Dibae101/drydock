'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const vm=require('node:vm');
const preload=fs.readFileSync('desktop/local-refresh.cjs','utf8');
test('the native SSH picker accepts genuine local files without reading credentials',()=>{
 const handlers={},bridged={},keys=[];
 const pathField={value:''},note={textContent:''};
 const container={querySelector:s=>s==='[data-ssh-key-path]'?pathField:note};
 const card={closest:s=>s==='[data-ssh-key-drop]'?container:null,matches:()=>true};
 const original={path:'/Users/fixture/Keys/test server.pem'};
 vm.runInNewContext(preload,{
  require:()=>({contextBridge:{exposeInMainWorld:(n,v)=>bridged[n]=v},ipcRenderer:{},
   webUtils:{getPathForFile:file=>{keys.push(file);return file.path;}}}),
  process:{argv:[],isMainFrame:true,platform:'linux'},location:{origin:'http://127.0.0.1:8766'},
  window:{addEventListener:(name,fn)=>handlers[name]=fn}
 });
 assert.equal(bridged.drydockKeyFiles.available,true);
 let prevented=0;
 const drop={target:card,dataTransfer:{files:[original]},preventDefault:()=>prevented++,stopPropagation(){}};
 handlers.drop({...drop,isTrusted:false});assert.equal(keys.length,0);
 handlers.drop({...drop,isTrusted:true});
 assert.equal(prevented,1);assert.equal(pathField.value,original.path);assert.equal(keys.length,1);
 handlers.drop({...drop,isTrusted:true,dataTransfer:{files:[original,original]}});
 assert.equal(keys.length,1);assert.match(note.textContent,/one local key/);
 const picker={...card,files:[original],value:'masked'};
 handlers.change({target:picker,isTrusted:true});
 assert.equal(picker.value,'');assert.equal(keys.length,2);
});
