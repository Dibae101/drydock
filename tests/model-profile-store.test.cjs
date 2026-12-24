'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs/promises');
const path=require('node:path');
const os=require('node:os');
const {modelProfileStore}=require('../desktop/model-profile.cjs');
const value={provider:'openai',model:'fixture-model',baseURL:'',token:'test-fixture-only'};
async function setup(t,enabled=true,platform=process.platform==='win32'?'win32':'darwin'){
 const dir=await fs.mkdtemp(path.join(os.tmpdir(),'drydock-model-fixture-'));
 t.after(()=>fs.rm(dir,{recursive:true,force:true}));
 const file=path.join(dir,'model-profile.json');
 let memory='',decrypts=0;
 const secure={isEncryptionAvailable:()=>enabled,encryptString(input){memory=input;return Buffer.from('sealed-fixture');},
  decryptString(input){assert.equal(input.toString(),'sealed-fixture');decrypts++;return memory;}};
 return {file,store:modelProfileStore(file,secure,platform),decrypts:()=>decrypts};
}
test('saved model writes only protected bytes and does not decrypt on status',async t=>{
 const {store,file,decrypts}=await setup(t);
 await store.save(value);
 const raw=await fs.readFile(file,'utf8');
 for(const key of [value.token,value.model,value.provider])assert.ok(!raw.includes(key));
 if(process.platform!=='win32')assert.equal((await fs.stat(file)).mode&0o777,0o600);
 assert.deepEqual(await store.status(),{available:true,saved:true});
 assert.equal(decrypts(),0);
 assert.deepEqual(await store.load(),value);
 await store.forget();
 assert.deepEqual(await store.status(),{available:true,saved:false});
});
test('no plain text fallback when protected storage is unavailable or unsupported',async t=>{
 for(const [enabled,platform] of [[false,'darwin'],[true,'linux']]){
  const {store,file}=await setup(t,enabled,platform);
  await assert.rejects(store.save(value));
  await assert.rejects(fs.stat(file),{code:'ENOENT'});
 }
});

test('Windows uses protected storage without requiring POSIX file bits',async t=>{
 const {store,file}=await setup(t,true,'win32');
 await store.save(value);
 if(process.platform!=='win32')await fs.chmod(file,0o644);
 assert.deepEqual(await store.status(),{available:true,saved:true});
 assert.deepEqual(await store.load(),value);
});
