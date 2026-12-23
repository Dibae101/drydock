'use strict';
const fs=require('node:fs/promises');
const path=require('node:path');
const {randomBytes}=require('node:crypto');

const providers=['openai','anthropic','openrouter','compatible'];
function fields(value){
 if(!value||!providers.includes(value.provider)||typeof value.model!=='string'||
   !/^[A-Za-z0-9][A-Za-z0-9:_.@/+\-]{0,129}$/.test(value.model)||
   typeof value.baseURL!=='string'||value.baseURL.length>350||
   typeof value.token!=='string'||value.token.length>1024||
   (value.provider!=='compatible'&&(value.baseURL!==''||!value.token)))return null;
 // The tested endpoint and token are still revalidated by the local engine before use.
 return {provider:value.provider,model:value.model,baseURL:value.baseURL,token:value.token};
}
function modelProfileStore(file,secure,platform=process.platform){
 const available=()=>['darwin','win32'].includes(platform)&&secure.isEncryptionAvailable();
 async function record(){
  let stat;
  try{stat=await fs.lstat(file);}catch(e){if(e.code==='ENOENT')return null;throw e;}
  if(!stat.isFile()||stat.size>8192||(platform!=='win32'&&(stat.mode&0o077)))throw Error('Invalid saved model profile');
  const value=JSON.parse(await fs.readFile(file,'utf8'));
  if(value?.version!==1||typeof value.sealed!=='string')throw Error('Invalid saved model profile');
  return value;
 }
 return {
  async status(){
   const value=await record();
   return {available:available(),saved:!!value};
  },
  async save(input){
   const value=fields(input);
   if(!available()||!value)throw Error('Protected model storage unavailable');
   const sealed=secure.encryptString(JSON.stringify(value)).toString('base64');
   const temp=path.join(path.dirname(file),'.model-profile-'+randomBytes(12).toString('hex'));
   try{
    await fs.writeFile(temp,JSON.stringify({version:1,sealed}),{flag:'wx',mode:0o600});
    await fs.rename(temp,file);
   }finally{await fs.rm(temp,{force:true});}
  },
  async load(){
   if(!available())throw Error('Protected model storage unavailable');
   const value=await record();
   if(!value)return null;
   return fields(JSON.parse(secure.decryptString(Buffer.from(value.sealed,'base64'))));
  },
  async forget(){await fs.rm(file,{force:true});}
 };
}
module.exports={modelProfileStore};
