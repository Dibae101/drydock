'use strict';
const fs=require('node:fs/promises');
const path=require('node:path');
const entries=['workspace','local-muse.json'];

async function stageWorkspaceReset(root){
 const backup=await fs.mkdtemp(path.join(root,'workspace-before-reset-'));
 const moved=[];
 if(process.platform!=='win32')await fs.chmod(backup,0o700);
 async function rollback(){
  for(const name of moved.slice().reverse()){
   if(name==='workspace')await fs.rm(path.join(root,name),{recursive:true,force:true});
   await fs.rename(path.join(backup,name),path.join(root,name));
  }
  if(!moved.includes('workspace'))await fs.rm(path.join(root,'workspace'),{recursive:true,force:true});
 }
 try{
  for(const name of entries){
   try{await fs.rename(path.join(root,name),path.join(backup,name));moved.push(name);}
   catch(error){if(error.code!=='ENOENT')throw error;}
  }
  const workspace=path.join(root,'workspace');
  await fs.mkdir(workspace,{mode:0o700});
  await fs.writeFile(path.join(workspace,'.reset-imports-isolated'),'',{mode:0o600,flag:'wx'});
 }catch(error){
  // Never remove the original workspace if the first move itself failed.
  if(moved.includes('workspace'))await rollback();
  else for(const name of moved.slice().reverse())await fs.rename(path.join(backup,name),path.join(root,name));
  throw error;
 }
 return {backup,rollback};
}

module.exports={stageWorkspaceReset};
