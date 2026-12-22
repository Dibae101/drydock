'use strict';
const fs=require('node:fs');
const path=require('node:path');

// The published Darwin prebuild archives unpack the node-pty helper without
// an executable bit. Set it at install time, before desktop packaging/signing.
if(process.platform==='darwin'){
 const root=path.join(__dirname,'..','node_modules','node-pty');
 for(const arch of ['arm64','x64']){
  const helper=path.join(root,'prebuilds','darwin-'+arch,'spawn-helper');
  try{
   const info=fs.lstatSync(helper);
   if(info.isFile()&&!info.isSymbolicLink())fs.chmodSync(helper,info.mode|0o111);
  }catch(error){if(error.code!=='ENOENT')throw error;}
 }
}
