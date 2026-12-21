'use strict';
// Browser-only overlay. The originals in deploymentFiles are never changed here.
const serverDraftKey='drydock.server-drafts.v1';
const serverDrafts=new Map();
const unsavedServerDrafts=new Map();
const editorSave=document.getElementById('workspace-save');
const editorDelete=document.getElementById('workspace-delete');
const editorCreate=document.getElementById('workspace-create');
const editorNotice=document.getElementById('workspace-editor-status');
const editorCaret=document.getElementById('workspace-caret');
const editorGutter=document.getElementById('workspace-line-numbers');
const editorFileNote=document.getElementById('workspace-file-note');
const editorDialog=document.getElementById('workspace-file-dialog');
const editorDialogTitle=document.getElementById('workspace-dialog-title');
const editorDialogNote=document.getElementById('workspace-dialog-note');
const editorDialogCancel=document.getElementById('workspace-dialog-cancel');
const editorDialogConfirm=document.getElementById('workspace-dialog-confirm');
const editorDialogError=document.getElementById('workspace-dialog-error');
const editorPathLabel=document.getElementById('workspace-new-label');
const editorPath=document.getElementById('workspace-new-path');
const editorTreeStatus=document.getElementById('workspace-tree-status');
let editorDialogIntent=null, editorDialogPath='', editorDialogTrigger=null, editorFetchNote='';
function validServerDraftPath(path){
 return typeof path==='string'&&path.length<=160&&
  /^deploy\/(?:[A-Za-z0-9_][A-Za-z0-9._-]{0,63}\/){0,7}[A-Za-z0-9_][A-Za-z0-9._-]{0,63}$/.test(path);
}
try{
 const rows=JSON.parse(localStorage.getItem(serverDraftKey)||'[]');
 if(Array.isArray(rows)&&rows.length<=100)
  for(const row of rows){
   if(!Array.isArray(row)||row.length!==2||!validServerDraftPath(row[0]))continue;
   if(row[1]===null||(typeof row[1]==='string'&&row[1].length<=64000))serverDrafts.set(row[0],row[1]);
  }
}catch(_){}
function writeServerDraft(path,value){
 const next=new Map(serverDrafts);next.set(path,value);
 const payload=JSON.stringify([...next]);
 if(next.size>100||payload.length>512000)throw Error('Draft storage is full. Remove a draft or shorten this file.');
 if(localStorage.getItem(serverDraftKey)!==JSON.stringify([...serverDrafts])&&
    !(localStorage.getItem(serverDraftKey)===null&&serverDrafts.size===0))
  throw Error('Drafts changed in another tab. Copy any unsaved text, then refresh before editing.');
 localStorage.setItem(serverDraftKey,payload);
 serverDrafts.set(path,value);
}
function visibleServerDrafts(){
 const files=new Map(deploymentFiles);
 for(const [path,content] of serverDrafts){
  if(content===null)files.delete(path);
  else files.set(path,{name:path.split('/').at(-1),path,content,status:'Local draft'});
 }
 return files;
}
function renderDraftTree(note=editorFetchNote){
 editorFetchNote=note;
 editorTreeStatus.hidden=!note;
 editorTreeStatus.textContent=note;
 const expanded=new Set([...tree.querySelectorAll('details[open]')].map(n=>n.dataset.folder));
 const root={dirs:new Map(),files:[]};
 const files=visibleServerDrafts();
 for(const file of [...files.values()].sort((a,b)=>a.path.localeCompare(b.path))){
  const parts=file.path.split('/');
  let node=root;
  for(const part of parts.slice(0,-1)){
   if(!node.dirs.has(part))node.dirs.set(part,{dirs:new Map(),files:[]});
   node=node.dirs.get(part);
  }
  node.files.push(file);
 }
 function draw(node,parent,prefix,depth){
  const listing=add('ul','',parent,'tree-list');
  for(const [name,child] of node.dirs){
   const folder=document.createElement('details');
   const dir=prefix+name+'/';
   folder.dataset.folder=dir;
   folder.open=depth===0||expanded.has(dir)||activeTab.startsWith(dir);
   add('li','',listing).append(folder);
   add('summary','▱ '+name,folder);
   draw(child,folder,dir,depth+1);
  }
  for(const file of node.files){
   const button=add('button',file.name,add('li','',listing),'tree-file');
   button.type='button';
   button.dataset.file=file.path;
   if(activeTab===file.path)button.setAttribute('aria-current','true');
   if(serverDrafts.has(file.path))button.title='Local draft';
   button.addEventListener('click',()=>{openWorkspaceTab(file.path,file.name);fileCode.focus();});
  }
 }
 tree.replaceChildren();
 if(files.size)draw(root,tree,'',0);
 else add('p','No server files in this draft workspace.',tree,'muted');
}
function updateEditorPosition(){
 const lineCount=fileCode.value.split('\n').length;
 if(editorGutter.dataset.count!==String(lineCount)){
  editorGutter.textContent=Array.from({length:lineCount},(_,i)=>i+1).join('\n');
  editorGutter.dataset.count=String(lineCount);
 }
 editorGutter.scrollTop=fileCode.scrollTop;
 const before=fileCode.value.slice(0,fileCode.selectionStart);
 const line=before.split('\n').length;
 const col=before.length-before.lastIndexOf('\n');
 editorCaret.textContent='Ln '+line+', Col '+col;
}
function showDraftEditor(key){
 const isOriginal=key.startsWith('original:');
 const path=isOriginal?key.slice('original:'.length):key;
 const file=isOriginal?deploymentFiles.get(path):visibleServerDrafts().get(path);
 if(!file){selectWorkspaceTab('chat');return;}
 const editable=!isOriginal&&validServerDraftPath(path)&&file.content.length<=64000;
 const pending=editable&&unsavedServerDrafts.has(path);
 fileTitle.textContent=file.path;
 editorFileNote.textContent=isOriginal?'Built-in original · read-only':serverDrafts.has(path)?'Local draft · not applied':file.status+' · edits create a local draft';
 fileCode.value=pending?unsavedServerDrafts.get(path):file.content;
 fileCode.readOnly=!editable;
 editorSave.hidden=editorDelete.hidden=!editable;
 editorSave.disabled=!pending;
 editorNotice.textContent=pending?'Unsaved edits':'No server changes are made here.';
 fileCode.scrollTop=fileCode.scrollLeft=0;
 fileCode.setSelectionRange(0,0);
 updateEditorPosition();
}
function saveVisibleServerDraft(){
 if(fileCode.readOnly||!unsavedServerDrafts.has(activeTab))return;
 try{
  writeServerDraft(activeTab,fileCode.value);
  unsavedServerDrafts.delete(activeTab);
  editorSave.disabled=true;
  editorFileNote.textContent='Local draft · not applied';
  editorNotice.textContent='Draft saved in this browser. Nothing was applied.';
  renderDraftTree();
 }catch(error){editorNotice.textContent=error.message||'This browser could not save the draft.';}
}
function openDraftDialog(intent,path,trigger){
 editorDialogIntent=intent;
 editorDialogPath=path;
 editorDialogTrigger=trigger;
 editorDialogError.hidden=true;
 editorDialogConfirm.className=intent==='delete'?'danger-button':'rail-action';
 editorPathLabel.hidden=intent!=='create';
 editorPath.value='';
 editorDialogTitle.textContent=intent==='delete'?'Delete '+path.split('/').at(-1)+'?':'Create a deployment draft';
 editorDialogNote.textContent=intent==='delete'
  ?'This removes the file from this browser workspace, not the server or the built-in original.'
  :'Choose a path under deploy/. The file exists only as a draft in this browser.';
 editorDialogConfirm.textContent=intent==='delete'?'Delete file':'Create file';
 editorDialog.showModal();
 (intent==='delete'?editorDialogCancel:editorPath).focus();
}
editorCreate.addEventListener('click',()=>openDraftDialog('create','',editorCreate));
editorDelete.addEventListener('click',()=>{if(!fileCode.readOnly)openDraftDialog('delete',activeTab,editorDelete);});
editorDialogCancel.addEventListener('click',()=>editorDialog.close());
editorDialog.addEventListener('close',()=>{if(editorDialogTrigger&&!editorDialogTrigger.closest('[hidden]'))editorDialogTrigger.focus();});
editorDialogConfirm.addEventListener('click',()=>{
 if(!editorDialog.open)return;
 try{
  if(editorDialogIntent==='create'){
   const path=editorPath.value.trim();
   if(!validServerDraftPath(path))throw Error('Use a file path such as deploy/compose.yaml, without absolute paths or "..".');
   const known=[...visibleServerDrafts().keys()];
   if(known.some(other=>other===path||other.startsWith(path+'/')||path.startsWith(other+'/')))
    throw Error('That file or folder already exists. Choose a different path.');
   writeServerDraft(path,'');
   editorDialog.close();
   openWorkspaceTab(path,path.split('/').at(-1));
   renderDraftTree();
   editorNotice.textContent='Local draft created. No server changes.';
   fileCode.focus();
  }else if(editorDialogIntent==='delete'){
   const path=editorDialogPath;
   writeServerDraft(path,null);
   unsavedServerDrafts.delete(path);
   const entry=openTabs.get(path);
   entry?.slot.remove();openTabs.delete(path);
   editorDialog.close();
   selectWorkspaceTab('chat');
   tabs.hidden=openTabs.size===0;
   renderDraftTree('Removed from this browser workspace. No server changes.');
   editorCreate.focus();
  }
 }catch(error){editorDialogError.textContent=error.message||'This browser could not save the change.';editorDialogError.hidden=false;}
});
editorSave.addEventListener('click',saveVisibleServerDraft);
editorPath.addEventListener('keydown',event=>{if(event.key==='Enter'){event.preventDefault();editorDialogConfirm.click();}});
document.addEventListener('DOMContentLoaded',()=>{
 const input=document.getElementById('workspace-source');
 input.addEventListener('input',()=>{
  if(input.readOnly)return;
  const file=visibleServerDrafts().get(activeTab);
  if(file&&file.content!==input.value)unsavedServerDrafts.set(activeTab,input.value);
  else unsavedServerDrafts.delete(activeTab);
  editorSave.disabled=!unsavedServerDrafts.has(activeTab);
  editorNotice.textContent=editorSave.disabled?'No unsaved edits.':'Unsaved edits';
  updateEditorPosition();
 });
 for(const event of ['scroll','click','keyup','select'])input.addEventListener(event,updateEditorPosition);
 input.addEventListener('keydown',event=>{
  if((event.metaKey||event.ctrlKey)&&event.key.toLowerCase()==='s'){event.preventDefault();saveVisibleServerDraft();}
 });
});
