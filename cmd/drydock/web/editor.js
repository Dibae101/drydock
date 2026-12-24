'use strict';
// Local drafts are isolated per configured destination and repository.
const legacyDraftKey='drydock.server-drafts.v1';
const scopeDraftPrefix='drydock.server-drafts.v2:';
let draftTargetVerified=false;
let serverDraftKey=null, serverDraftRaw=null, serverDrafts=new Map(), unsavedServerDrafts=new Map();
const unsavedDraftScopes=new Map();
let draftProfiles=null;
let currentDraftTarget='', currentDraftRepo='';
const editorSave=document.getElementById('workspace-save');
const editorDelete=document.getElementById('workspace-delete');
const editorGuide=document.getElementById('workspace-file-guide');
const editorLock=document.getElementById('workspace-file-lock');
const editorCreate=document.getElementById('workspace-create');
const editorNotice=document.getElementById('workspace-editor-status');
const editorCaret=document.getElementById('workspace-caret');
const editorGutter=document.getElementById('workspace-line-numbers');
const editorFileKind=document.getElementById('workspace-file-kind');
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
function parseStoredDrafts(raw){
 const files=new Map();
 const rows=JSON.parse(raw||'[]');
 if(!Array.isArray(rows)||rows.length>100)throw Error('Saved drafts could not be read.');
 for(const row of rows){
  if(Array.isArray(row)&&row.length===2&&validServerDraftPath(row[0])&&typeof row[1]==='string'&&row[1].length<=64000)files.set(row[0],row[1]);
 }
 return files;
}
async function loadDraftProfiles(){
 try{
  const response=await fetch('/api/workspace/profiles',{headers:{'X-Drydock-Workspace':'profiles'},cache:'no-store'});
  if(!response.ok)throw Error();
  const data=await response.json();
  draftProfiles={};
  if(data.local==='local')draftProfiles.local=data.local;
  for(const target of ['server','aws','azure'])if(typeof data[target]==='string'&&/^[a-f0-9]{64}$/.test(data[target]))draftProfiles[target]=data[target];
 }catch(_){draftProfiles={};}
 selectDraftScope(currentDraftTarget,currentDraftRepo);
 document.dispatchEvent(new Event('drydock:workspace-ready'));
}
function selectDraftScope(target, repo, verified=draftTargetVerified&&target===currentDraftTarget){
 const wasEditable=canWriteServerDrafts();
 draftTargetVerified=!!verified;
 currentDraftTarget=target;currentDraftRepo=repo;
 const profile=Object.hasOwn(draftProfiles??{},target)?draftProfiles[target]:null;
 const next=profile?scopeDraftPrefix+JSON.stringify([target,profile,repo.toLowerCase()]):null;
 if(serverDraftKey!==next){
  if(serverDraftKey){
   if(unsavedServerDrafts.size)unsavedDraftScopes.set(serverDraftKey,unsavedServerDrafts);
   else unsavedDraftScopes.delete(serverDraftKey);
  }
  for(const [key,entry] of openTabs){
   entry.slot.remove();openTabs.delete(key);
   if(activeTab===key)selectWorkspaceTab('chat');
  }
  if(editorDialog.open)editorDialog.close();
  serverDraftKey=next;
  serverDraftRaw=null;
  serverDrafts=new Map();
  unsavedServerDrafts=unsavedDraftScopes.get(next)||new Map();
  editorFetchNote='';
  if(next)try{
   serverDraftRaw=localStorage.getItem(next);
   serverDrafts=parseStoredDrafts(serverDraftRaw);
  }catch(_){editorFetchNote='Saved drafts could not be read.';serverDraftKey=null;}
 }
 editorCreate.hidden=!canWriteServerDrafts();
 editorGuide.hidden=canWriteServerDrafts();
 editorLock.hidden=canWriteServerDrafts();
 if (!canWriteServerDrafts()&&editorDialog.open) editorDialog.close();
 if (!canReadServerDrafts()) {
  for (const [key,entry] of openTabs) {
   if (!validServerDraftPath(key)) continue;
   entry.slot.remove();openTabs.delete(key);
   if (activeTab===key) selectWorkspaceTab('chat');
  }
 }
 if(wasEditable!==canWriteServerDrafts()&&openTabs.has(activeTab))showDraftEditor(activeTab);
 renderDraftTree();
}
document.addEventListener('drydock:workflow-changed',()=>selectDraftScope(currentDraftTarget,currentDraftRepo));
function canWriteServerDrafts(){return !!serverDraftKey&&draftTargetVerified&&!(typeof window!=='undefined'&&window.drydockWorkflow?.wouldBlock('files'));}
function writeServerDraft(path,value){
 if(!canWriteServerDrafts())throw Error('Choose a platform and verify its connection before changing deployment drafts.');
 const next=new Map(serverDrafts);
 if(value===null)next.delete(path);else next.set(path,value);
 const payload=JSON.stringify([...next]);
 if(next.size>100||payload.length>512000)throw Error('Draft storage is full. Remove a draft or shorten this file.');
 if(localStorage.getItem(serverDraftKey)!==serverDraftRaw)
  throw Error('Drafts changed in another tab. Copy any unsaved text, then refresh before editing.');
 if(next.size)localStorage.setItem(serverDraftKey,payload);
 else localStorage.removeItem(serverDraftKey);
 serverDraftRaw=next.size?payload:null;
 serverDrafts=next;
 document.dispatchEvent(new Event('drydock:drafts-changed'));
}
function writeAgentDraftBundle(drafts){
 if(!canWriteServerDrafts())throw Error('Finish the project and target setup before saving deployment drafts.');
 if(!Array.isArray(drafts)||drafts.length<1||drafts.length>5)throw Error('Invalid draft bundle.');
 const next=new Map(serverDrafts);
 for(const draft of drafts){
  const {Path:path,Content:value}=draft;
  const credentialText=typeof value==='string'&&typeof draftCredentialText==='function'?draftCredentialText(value,maybeCredential):value;
  if(!validServerDraftPath(path)||typeof value!=='string'||value.length>5200||maybeCredential.test(credentialText))
   throw Error('A proposed draft did not pass validation.');
  if((next.has(path)&&next.get(path)!==value)||unsavedServerDrafts.has(path))
   throw Error('A file named '+path+' already exists. Existing files were not changed.');
  next.set(path,value);
 }
 const payload=JSON.stringify([...next]);
 if(next.size>100||payload.length>512000)throw Error('Draft storage is full.');
 if(localStorage.getItem(serverDraftKey)!==serverDraftRaw)throw Error('Drafts changed in another tab. Refresh before saving.');
 localStorage.setItem(serverDraftKey,payload);serverDraftRaw=payload;serverDrafts=next;
 document.dispatchEvent(new Event('drydock:drafts-changed'));
}
function canReadServerDrafts(){return !!serverDraftKey&&draftTargetVerified;}
function visibleServerDrafts(){
 if(!canReadServerDrafts())return new Map();
 return new Map([...serverDrafts].map(([path,content])=>[path,{name:path.split('/').at(-1),path,content,status:'Local draft'}]));
}
function hasUnsavedDrafts(){return unsavedServerDrafts.size>0||[...unsavedDraftScopes.values()].some(drafts=>drafts.size>0)||!!window.drydockArchive?.hasEdits();}
function draftDeleteSnapshot(){
 return serverDraftKey?{key:serverDraftKey,raw:localStorage.getItem(serverDraftKey)}:null;
}
function removeDraftScope(snapshot){
 if(!snapshot)return;
 if(snapshot.key!==serverDraftKey||localStorage.getItem(snapshot.key)!==snapshot.raw)
  throw Error('These deployment drafts changed. Reopen the confirmation before deleting.');
 localStorage.removeItem(snapshot.key);
}
const exportLegacyDrafts=document.getElementById('export-legacy-drafts');
try{exportLegacyDrafts.hidden=!localStorage.getItem(legacyDraftKey);}catch(_){}
exportLegacyDrafts.addEventListener('click',()=>{
 try{
  const data=localStorage.getItem(legacyDraftKey);
  if(!data)return;
  const url=URL.createObjectURL(new Blob([data],{type:'application/json'}));
  const link=document.createElement('a');
  link.href=url;link.download='drydock-unassigned-drafts.json';link.click();
  setTimeout(()=>URL.revokeObjectURL(url),1000);
 }catch(_){}
});
// Built-in, dependency-free icons shared by project and deployment trees.
function explorerIcon(type,glyph=''){
 const shapes={
  folder:['M2 6h6l2 2h8v8H2Z','M2 16V6h5l2 2h7v2m-14 6h14l2-6H5Z'],
  image:['M2 3h16v14H2Zm0 11 5-5 4 4 3-2 4 4m-5-8h.01'],
  container:['m10 2 7 4v8l-7 4-7-4V6Zm0 8v8M3 6l7 4 7-4'],
  file:['M4 2h7l5 5v11H4Zm7 0v5h5']
 };
 const icon=document.createElement('span');
 icon.className='explorer-file-icon';icon.dataset.icon=type;icon.setAttribute('aria-hidden','true');
 const svg=document.createElementNS('http://www.w3.org/2000/svg','svg');
 svg.setAttribute('viewBox','0 0 20 20');svg.setAttribute('focusable','false');
 for(const [i,shape] of (shapes[type]||shapes.file).entries()){
  const path=document.createElementNS(svg.namespaceURI,'path');
  path.setAttribute('d',shape);
  if(type==='folder')path.setAttribute('class',i?'explorer-folder-open':'explorer-folder-closed');
  svg.append(path);
 }
 icon.append(svg);
 if(glyph){const tag=document.createElement('span');tag.className='explorer-type-tag';tag.textContent=glyph;icon.append(tag);}
 return icon;
}
const deploymentIconNames={docker:'Docker',kubernetes:'Kubernetes',terraform:'Terraform',jenkins:'Jenkins',ansible:'Ansible','github-actions':'GitHub Actions'};
function deploymentFileTool(path){
 const lower=path.toLowerCase(),name=lower.split('/').at(-1);
 if(name==='dockerfile'||name.startsWith('dockerfile.')||/^(?:docker-)?compose(?:[.-][\w.-]+)?\.ya?ml$/.test(name)||/^docker\.ya?ml$/.test(name))return 'docker';
 if(/^jenkinsfile(?:\.[\w.-]+)?$/.test(name))return 'jenkins';
 if(/(?:^|\/)(?:terraform|tofu)\//.test(lower)||/\.(?:tf|tfvars)(?:\.json)?$/.test(name))return 'terraform';
 if(/(?:^|\/)(?:k8s|kubernetes|helm)\//.test(lower)||/^(?:k8s|kubernetes)(?:[.-][\w.-]+)?\.ya?ml$/.test(name))return 'kubernetes';
 if(/(?:^|\/)ansible\//.test(lower)||/^(?:ansible|playbook)\.ya?ml$/.test(name))return 'ansible';
 if(/(?:^|\/)\.github\/workflows\//.test(lower)||/^github-actions(?:[.-][\w.-]+)?\.ya?ml$/.test(name))return 'github-actions';
 return '';
}
function deploymentFileIcon(tool){
 const template=document.getElementById('deployment-file-icons');
 const logo=template?.content.querySelector('svg[data-tool="'+tool+'"]');
 if(!logo)return null;
 const icon=document.createElement('span');
 icon.className='explorer-file-icon deployment-file-logo';
 icon.dataset.tool=tool;icon.setAttribute('aria-hidden','true');
 icon.append(logo.cloneNode(true));
 return icon;
}
function decorateTreeRow(row,label,folder=false,tool=''){
 const types={
  js:['script','JS'],mjs:['script','JS'],jsx:['script','JS'],ts:['script','TS'],tsx:['script','TS'],
  json:['config','{}'],yaml:['config','Y'],yml:['config','Y'],toml:['config','T'],
  py:['runtime','Py'],go:['runtime','Go'],rs:['runtime','Rs'],java:['runtime','J'],cs:['runtime','C♯'],
  html:['markup','<>'],htm:['markup','<>'],css:['markup','#'],scss:['markup','#'],
  md:['docs','M'],txt:['docs',''],sh:['terminal','>'],bash:['terminal','>'],ps1:['terminal','>'],
  png:['image',''],jpg:['image',''],jpeg:['image',''],webp:['image',''],svg:['image',''],gif:['image',''],
  lock:['config',''],ini:['config',''],conf:['config','']
 };
 const lower=label.toLowerCase();
 const [type,glyph]=folder?['folder','']:lower==='dockerfile'||lower.startsWith('dockerfile.')?['container','']:
  (Object.hasOwn(types,lower.split('.').at(-1))?types[lower.split('.').at(-1)]:['file','']);
 row.classList.add('explorer-tree-row');
 const icon=(tool&&deploymentFileIcon(tool))||explorerIcon(type,glyph);
 const caption=document.createElement('span');caption.className='explorer-tree-label';caption.textContent=label;
 row.replaceChildren(icon,caption);row.title=label;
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
   decorateTreeRow(add('summary','',folder),name,true);
   draw(child,folder,dir,depth+1);
  }
  for(const file of node.files){
   const button=add('button','',add('li','',listing),'tree-file');
   const tool=deploymentFileTool(file.path);
   decorateTreeRow(button,file.name,false,tool);
   button.type='button';
   button.dataset.file=file.path;
   if(activeTab===file.path)button.setAttribute('aria-current','true');
   button.title=file.path+(tool?' · '+deploymentIconNames[tool]:'')+(serverDrafts.has(file.path)?' · Local draft':'');
   button.addEventListener('click',()=>{openWorkspaceTab(file.path,file.name);fileCode.focus();});
  }
 }
 tree.replaceChildren();
 if(files.size)draw(root,tree,'',0);
 else if(!note&&canWriteServerDrafts())add('p','No deployment files for this workspace.',tree,'muted');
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
 if(key.startsWith('archive:')){
  const entry=window.drydockArchive?.entry(key.slice(8));
  if(!entry){selectWorkspaceTab('chat');return;}
  fileTitle.textContent=entry.Path;
  editorFileKind.textContent='Project files';
  fileCode.setAttribute('aria-label','Project file contents');
  document.getElementById('file-pane')?.setAttribute('aria-label','Project file editor');
  editorFileNote.textContent='Local project copy · opens without running code';
  fileCode.value=entry.Text??'';
  fileCode.readOnly=true;
  editorSave.hidden=editorDelete.hidden=true;
  editorNotice.textContent='Opening the local file…';
  fileCode.scrollTop=fileCode.scrollLeft=0;fileCode.setSelectionRange(0,0);updateEditorPosition();
  void window.drydockArchive.load(entry.Path).then(file=>{
   if(activeTab!==key||window.drydockArchive?.entry(entry.Path)!==entry)return;
   fileCode.value=file.text;fileCode.readOnly=false;editorSave.hidden=false;editorSave.disabled=!file.dirty;
   editorFileNote.textContent='Local project copy · edits are not pushed or deployed';
   editorNotice.textContent=file.dirty?'Unsaved edits':'Changes are saved only in this local copy.';
   fileCode.setSelectionRange(0,0);updateEditorPosition();
  }).catch(err=>{
   if(activeTab===key&&window.drydockArchive?.entry(entry.Path)===entry)
    editorNotice.textContent=err.message||'The local file is not editable.';
  });
  return;
 }
 const isOriginal=key.startsWith('original:');
 const path=isOriginal?key.slice('original:'.length):key;
 const file=isOriginal?deploymentFiles.get(path):visibleServerDrafts().get(path);
 if(!file){selectWorkspaceTab('chat');return;}
 const editable=!isOriginal&&canWriteServerDrafts()&&validServerDraftPath(path)&&file.content.length<=64000;
 const pending=!isOriginal&&unsavedServerDrafts.has(path);
 fileTitle.textContent=file.path;
 editorFileKind.textContent='Deployment files';
 fileCode.setAttribute('aria-label','Deployment file contents');
 document.getElementById('file-pane')?.setAttribute('aria-label','Deployment file editor');
 editorFileNote.textContent=isOriginal?'Built-in original · read-only':serverDrafts.has(path)?'Local draft · not applied':file.status+' · edits create a local draft';
 fileCode.value=pending?unsavedServerDrafts.get(path):file.content;
 fileCode.readOnly=!editable;
 editorSave.hidden=editorDelete.hidden=!editable;
 editorSave.disabled=!pending;
 editorNotice.textContent=!editable&&!isOriginal?'Saved local draft. Refresh the project source and finish setup in Chat before editing.':pending?'Unsaved edits':'No server changes are made here.';
 fileCode.scrollTop=fileCode.scrollLeft=0;
 fileCode.setSelectionRange(0,0);
 updateEditorPosition();
}
async function saveVisibleServerDraft(){
 if(activeTab.startsWith('archive:')){
  if(fileCode.readOnly||editorSave.disabled)return;
  const key=activeTab,entry=window.drydockArchive?.entry(key.slice(8));
  editorSave.disabled=true;editorNotice.textContent='Saving the local copy…';
  try{
   const dirty=await window.drydockArchive.save(key.slice(8));
   if(activeTab!==key||window.drydockArchive?.entry(key.slice(8))!==entry)return;
   editorSave.disabled=!dirty;
   editorNotice.textContent=dirty?'New edits are still unsaved.':'Saved locally. Nothing was pushed or deployed.';
  }catch(err){
   if(activeTab===key&&window.drydockArchive?.entry(key.slice(8))===entry){
    editorSave.disabled=false;editorNotice.textContent=err.message||'Could not save the local file.';
   }
  }
  return;
 }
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
 if(!canWriteServerDrafts()){openFileGuide();return;}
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
function openFileGuide(){
 if(typeof window!=='undefined'&&window.drydockWorkflow?.block('files'))return;
 guideAction('Deployment drafts',!serverDraftKey&&draftTargetVerified?
  'The target responded, but no configured draft workspace is available. In Cloud Platforms, check the target configuration, then reload Drydock and verify the connection again.':
  'Choose This computer, AWS, or Azure and verify the connection. Then open Files → New file and pick a path under deploy/. Drafts stay in this browser; nothing is written to the server.',{
  target:true,actionLabel:'Open Files',action:()=>document.dispatchEvent(new CustomEvent('drydock:files-view',{detail:'deploy'}))
 });
}
editorGuide.addEventListener('click',openFileGuide);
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
  if(activeTab.startsWith('archive:')){
   const dirty=window.drydockArchive.change(activeTab.slice(8),input.value);
   editorSave.disabled=!dirty;editorNotice.textContent=dirty?'Unsaved edits':'No unsaved edits.';updateEditorPosition();return;
  }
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
