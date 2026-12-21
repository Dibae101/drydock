'use strict';
{
 const widget=document.getElementById('archive-import');
 const drop=document.getElementById('archive-drop');
 const browse=document.getElementById('archive-browse');
 const input=document.getElementById('archive-input');
 const status=document.getElementById('archive-status');
 const archiveTree=document.getElementById('archive-tree');
 const actions=document.getElementById('archive-actions');
 const actionTrigger=actions.querySelector(':scope > summary');
 document.addEventListener('pointerdown',event=>{
  if(actions.open&&!actions.contains(event.target))actions.open=false;
 });
 actions.addEventListener('keydown',event=>{
  if(event.key!=='Escape'||!actions.open)return;
  actions.open=false;event.preventDefault();event.stopPropagation();actionTrigger.focus();
 });
 const locationBox=document.getElementById('archive-location');
 const localFolder=document.getElementById('archive-location-path');
 const intake=document.getElementById('archive-intake');
 const deploy=document.getElementById('archive-deploy');
 const remove=document.getElementById('archive-remove');
 const dialog=document.getElementById('archive-remove-dialog');
 let entries=new Map(), active='', busy=false, importID='', chatResume=null, removalSource='';
 const current=()=>active&&project.repo===active;
 window.drydockArchive={entry:path=>current()?entries.get(path):undefined};
 function tell(message){status.hidden=false;status.textContent=message;}
 function closeSourceTabs(){
  for(const [key,entry] of openTabs)if(key.startsWith('archive:')){
   entry.slot.remove();openTabs.delete(key);
   if(activeTab===key)selectWorkspaceTab('chat');
  }
 }
 function hideImport(){
  active='';importID='';entries.clear();
  locationBox.hidden=true;locationBox.open=false;localFolder.textContent='';archiveTree.hidden=true;archiveTree.replaceChildren();status.hidden=true;
  actions.hidden=true;actions.open=false;intake.hidden=false;
  widget.removeAttribute('data-project-open');
  chatResume?.remove();chatResume=null;
  closeSourceTabs();
 }
 function openProjectFolder(){
  if(!current())return;
  document.dispatchEvent(new CustomEvent('drydock:files-view',{detail:'source'}));
  const root=archiveTree.querySelector(':scope > details');
  if(!root)return;
  root.open=true;
  const summary=root.querySelector(':scope > summary');
  summary?.scrollIntoView({block:'nearest'});
  summary?.focus({preventScroll:true});
 }
 function continueDeployment(){
  if(!current())return;
  actions.open=false;
  document.dispatchEvent(new Event('drydock:close-sidebar'));
  document.dispatchEvent(new Event('drydock:continue-deployment'));
  promptInput.focus({preventScroll:true});
 }
 async function removeCopy(id){
  if(id)await localPost('/api/archive-remove',{ID:id});
 }

 deploy.addEventListener('click',continueDeployment);
 remove.addEventListener('click',()=>{
  if(!current()||busy||dialog.open)return;
  if(unsavedServerDrafts.size){tell('Save your open deployment drafts before removing this import.');return;}
  actions.open=false;removalSource=active;dialog.returnValue='cancel';dialog.showModal();
 });
 dialog.addEventListener('close',async()=>{
  if(dialog.returnValue!=='remove'||active!==removalSource||!current()||busy){
   if(current())actionTrigger.focus();
   return;
  }
  if(unsavedServerDrafts.size){tell('Save your open deployment drafts before removing this import.');return;}
  const id=active, savedID=importID;
  busy=true;remove.disabled=true;browse.disabled=true;
  try{
   await removeCopy(importID);
   if(active!==id||!current())return;
   hideImport();
   forgetImport();
   forgetSavedArchive(savedID);
   document.dispatchEvent(new CustomEvent('drydock:archive-removed',{detail:id}));
   tell('Saved project removed. Your original ZIP and deployment drafts are unchanged.');
  }catch(error){tell(error.message||'Could not remove the unpacked folder.');}
  finally{busy=false;remove.disabled=false;browse.disabled=false;browse.focus({preventScroll:true});}
 });
 function forgetImport(){
  try{if(localStorage.getItem(savedArchiveKey))localStorage.removeItem(savedArchiveKey);}catch(_){}
 }
 function showSavedProject(report){
  if(!/^zip:[a-f0-9]{64}$/.test(report.Repo)||!Array.isArray(report.Entries)||!/^project-[0-9]{1,16}$/.test(report.ImportID)||!report.LocalFolder)
   throw Error('Drydock could not read this saved project.');
  closeSourceTabs();
  chatResume?.remove();chatResume=null;
  entries=new Map(report.Entries.map(entry=>[entry.Path,entry]));
  active=report.Repo;importID=report.ImportID;
  report.ArchiveName=String(report.ArchiveName||'Imported project').replace(/\.zip$/i,'').slice(0,120);
  localFolder.textContent=report.LocalFolder;locationBox.hidden=false;
  document.dispatchEvent(new CustomEvent('drydock:repo',{detail:report}));
  makeTree(report.ArchiveName);
  intake.hidden=true;widget.dataset.projectOpen='true';
  actions.hidden=false;
  const count=report.Entries.filter(entry=>!entry.Directory).length;
  tell(count+' file'+(count===1?'':'s')+' saved on this computer.');
  openProjectFolder();
 }
 function makeTree(name){
  const root={dirs:new Map(),files:[]};
  const directory=(parts)=>{
   let cursor=root;
   for(const part of parts){
    if(!cursor.dirs.has(part))cursor.dirs.set(part,{dirs:new Map(),files:[]});
    cursor=cursor.dirs.get(part);
   }
   return cursor;
  };
  for(const entry of entries.values()){
   const parts=entry.Path.split('/');
   if(entry.Directory)directory(parts);
   else directory(parts.slice(0,-1)).files.push(entry);
  }
  function draw(node,parent,depth){
   const ul=add('ul','',parent,'tree-list');
   for(const [label,child] of [...node.dirs].sort(([a],[b])=>a.localeCompare(b))){
    const folder=add('details','',add('li','',ul));
    add('summary',label,folder);
    folder.open=depth===0&&node.dirs.size===1;
    draw(child,folder,depth+1);
   }
   for(const entry of node.files.sort((a,b)=>a.Path.localeCompare(b.Path))){
    const label=entry.Path.split('/').at(-1);
    const button=add('button',label,add('li','',ul),'tree-file');button.type='button';
    button.dataset.fileKind=({js:'JS',ts:'TS',json:'JSON',yaml:'YAML',yml:'YAML',py:'PY',go:'Go',md:'MD',toml:'TOML',sh:'SH',html:'HTML',css:'CSS'})[label.split('.').at(-1).toLowerCase()]||'FILE';
    button.addEventListener('click',()=>{openWorkspaceTab('archive:'+entry.Path,label);fileCode.focus();});
   }
  }
  archiveTree.replaceChildren();
  const folder=add('details','',archiveTree);
  folder.open=true;
  add('summary',name,folder);
  draw(root.files.length===0&&root.dirs.size===1?[...root.dirs.values()][0]:root,folder,0);
  archiveTree.hidden=false;
 }
 async function inspect(file){
  if(!file||busy)return;
  if(!/\.zip$/i.test(file.name)||file.size>16*1024*1024){tell('Choose a .zip file up to 16 MiB.');return;}
  if(hasUnsavedDrafts()){tell('Save your open draft edits before importing a new project.');return;}
  const source=project.repo;
  busy=true;browse.disabled=true;tell('Unpacking the ZIP into a local project folder…');
  try{
   const response=await fetch('/api/archive-preview',{method:'POST',headers:{'Content-Type':'application/zip','X-Drydock-Conversation':'1','X-Drydock-Archive-Name':encodeURIComponent(file.name)},body:file});
   if(!response.ok)throw Error((await response.text()).trim());
   const report=await response.json();
   if(project.repo!==source||hasUnsavedDrafts()){await removeCopy(report.ImportID);tell('Workspace changed during import. Select the ZIP again to open it here.');return;}
   showSavedProject(report);
   try{localStorage.setItem(savedArchiveKey,report.ImportID);}
   catch(_){tell('Project is saved on disk, but this browser did not remember it for the next visit.');}
  }catch(error){tell(error.message||'Drydock could not inspect this ZIP.');}
  finally{busy=false;browse.disabled=false;input.value='';}
 }
 browse.addEventListener('click',()=>input.click());
 input.addEventListener('change',()=>inspect(input.files[0]));
 drop.addEventListener('dragover',event=>{event.preventDefault();drop.dataset.dragging='true';});
 drop.addEventListener('dragleave',()=>{delete drop.dataset.dragging;});
 widget.addEventListener('drop',event=>{
  event.preventDefault();
  if(current())return;delete drop.dataset.dragging;
  if(event.dataTransfer.files.length!==1){tell('Drop one project ZIP at a time.');return;}
  inspect(event.dataTransfer.files[0]);
 });
 document.addEventListener('dragover',event=>{if(Array.from(event.dataTransfer.types).includes('Files')&&widget.contains(event.target))event.preventDefault();});
 document.addEventListener('drydock:repo',event=>{
  if(active&&!archiveID.test(event.detail.Repo)){hideImport();forgetImport();}
 });
 document.getElementById('archive-repo').addEventListener('click',()=>document.dispatchEvent(new Event('drydock:choose-repository')));
 document.addEventListener('drydock:open-archive',()=>{
  if(current()){openProjectFolder();return;}
  document.dispatchEvent(new CustomEvent('drydock:files-view',{detail:'source'}));
  browse.focus();
 });
 async function restoreProject(requested=''){
  let saved=requested;
  try{saved ||= localStorage.getItem(savedArchiveKey)||'';}catch(_){return;}
  if(!validArchiveSlot(saved)||busy)return;
  if(importID===saved&&current()){openProjectFolder();return;}
  const original=project.repo;
  try{
   const report=await localPost('/api/archive-load',{ID:saved});
   if(busy||project.repo!==original||hasUnsavedDrafts())return;
   if(!requested&&localStorage.getItem(savedArchiveKey)!==saved)return;
   showSavedProject(report);
   localStorage.setItem(savedArchiveKey,saved);
  }catch(error){
   if(requested){
    const note=document.getElementById('project-switch-note');
    note.textContent=error.message||'Could not reopen the saved project.';note.hidden=false;
   }else tell(error.message||'Could not reopen the saved project.');
  }
 }
 document.addEventListener('drydock:restore-archive',event=>restoreProject(event.detail));
 restoreProject();
}
