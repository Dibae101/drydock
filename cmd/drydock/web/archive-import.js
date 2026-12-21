'use strict';
{
 const widget=document.getElementById('archive-import');
 const drop=document.getElementById('archive-drop');
 const browse=document.getElementById('archive-browse');
 const input=document.getElementById('archive-input');
 const status=document.getElementById('archive-status');
 const archiveTree=document.getElementById('archive-tree');
 const actions=document.getElementById('archive-actions');
 const resume=document.getElementById('archive-resume');
 const remove=document.getElementById('archive-remove');
 const dialog=document.getElementById('archive-remove-dialog');
 let entries=new Map(), active='', busy=false, chatResume=null, removalSource='';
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
  active='';entries.clear();archiveTree.hidden=true;archiveTree.replaceChildren();status.hidden=true;
  actions.hidden=true;chatResume?.remove();chatResume=null;
  closeSourceTabs();
 }
 resume.addEventListener('click',()=>document.dispatchEvent(new Event('drydock:continue-deployment')));
 remove.addEventListener('click',()=>{
  if(!current()||busy||dialog.open)return;
  if(unsavedServerDrafts.size){tell('Save your open deployment drafts before removing this import.');return;}
  removalSource=active;dialog.returnValue='cancel';dialog.showModal();
 });
 dialog.addEventListener('close',()=>{
  if(dialog.returnValue!=='remove'||active!==removalSource||!current()||busy)return;
  if(unsavedServerDrafts.size){tell('Save your open deployment drafts before removing this import.');return;}
  const id=active;
  hideImport();
  document.dispatchEvent(new CustomEvent('drydock:archive-removed',{detail:id}));
  tell('Import removed. Your original ZIP and deployment drafts are unchanged.');
  browse.focus({preventScroll:true});
 });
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
  function draw(node,parent){
   const ul=add('ul','',parent,'tree-list');
   for(const [label,child] of [...node.dirs].sort(([a],[b])=>a.localeCompare(b))){
    const folder=add('details','',add('li','',ul));
    add('summary',label,folder);
    draw(child,folder);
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
  draw(root,folder);
  archiveTree.hidden=false;
 }
 async function inspect(file){
  if(!file||busy)return;
  if(!/\.zip$/i.test(file.name)||file.size>16*1024*1024){tell('Choose a .zip file up to 16 MiB.');return;}
  if(hasUnsavedDrafts()){tell('Save your open draft edits before importing a new project.');return;}
  const source=project.repo;
  busy=true;browse.disabled=true;tell('Inspecting ZIP files locally…');
  try{
   const response=await fetch('/api/archive-preview',{method:'POST',headers:{'Content-Type':'application/zip','X-Drydock-Conversation':'1'},body:file});
   if(!response.ok)throw Error((await response.text()).trim());
   const report=await response.json();
   if(project.repo!==source||hasUnsavedDrafts()){tell('Workspace changed during import. Select the ZIP again to open it here.');return;}
   if(!/^zip:[a-f0-9]{64}$/.test(report.Repo)||!Array.isArray(report.Entries))throw Error('Drydock could not read this ZIP.');
   closeSourceTabs();
   chatResume?.remove();
   entries=new Map(report.Entries.map(entry=>[entry.Path,entry]));
   active=report.Repo;
   report.ArchiveName=file.name.slice(0,120);
   document.dispatchEvent(new CustomEvent('drydock:repo',{detail:report}));
   makeTree(report.ArchiveName);
   const count=report.Entries.filter(entry=>!entry.Directory).length;
   tell(count+' file'+(count===1?'':'s')+' opened locally for this session. Nothing was sent to a server.');
   const card=showMessage(thread,'assistant','Imported '+report.ArchiveName+' as a local project. Browse its folders in Files and continue when you’re ready.');
   if(report.Signals.length)add('p',report.Signals.join(' · '),card,'muted');
   chatResume=add('button','Continue deployment setup',card,'rail-action');chatResume.type='button';
   chatResume.addEventListener('click',()=>document.dispatchEvent(new Event('drydock:continue-deployment')));
   actions.hidden=false;
  }catch(error){tell(error.message||'Drydock could not inspect this ZIP.');}
  finally{busy=false;browse.disabled=false;input.value='';}
 }
 browse.addEventListener('click',()=>input.click());
 input.addEventListener('change',()=>inspect(input.files[0]));
 drop.addEventListener('dragover',event=>{event.preventDefault();drop.dataset.dragging='true';});
 drop.addEventListener('dragleave',()=>{delete drop.dataset.dragging;});
 widget.addEventListener('drop',event=>{
  event.preventDefault();delete drop.dataset.dragging;
  if(event.dataTransfer.files.length!==1){tell('Drop one project ZIP at a time.');return;}
  inspect(event.dataTransfer.files[0]);
 });
 document.addEventListener('dragover',event=>{if(Array.from(event.dataTransfer.types).includes('Files')&&widget.contains(event.target))event.preventDefault();});
 document.addEventListener('drydock:repo',event=>{
  if(active&&event.detail.Repo!==active)hideImport();
 });
 document.getElementById('archive-repo').addEventListener('click',()=>document.dispatchEvent(new Event('drydock:choose-repository')));
 document.addEventListener('drydock:open-archive',()=>{
  document.dispatchEvent(new CustomEvent('drydock:panel',{detail:'files'}));
  browse.focus();
 });
}
