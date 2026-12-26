'use strict';

// Keep the logical path shown in Explorer separate from the API lookup key.
// In particular, two attachments can have the same name and different IDs.
function workflowFiles({Files,Deploy,References,Scripts}){
 const ran=(Scripts||[]).filter(s=>s.Saved).flatMap(s=>[/python/.test(s.Body.split('\n')[0])?'run.py':'run.sh',...Object.keys(s.Files||{}),...(s.Ended?['output.log']:[])].map(n=>s.Saved+'/'+n));
 return [
  ...(Files||[]).map(f=>({path:'source/'+f.Path,key:'source/'+f.Path,excluded:f.Excluded})),
  ...(Deploy||[]).map(f=>({path:f.Path,key:f.Path})),
  ...ran.map(path=>({path,key:path})),
  ...(References||[]).map(ref=>({path:'references/'+ref.Name,key:'references/'+ref.ID,ref}))
 ];
}
function workflowFileIndex(entries,query=''){
 const term=query.trim().toLowerCase();
 const directory=(name,path)=>({name,path,count:0,dirs:new Map(),files:[]});
 const root=directory('','');
 for(const entry of entries){
  if(!entry.path.toLowerCase().includes(term))continue;
  const parts=entry.path.split('/');
  const name=parts.pop();
  let dir=root;
  dir.count++;
  for(const part of parts){
   const path=dir.path?dir.path+'/'+part:part;
   if(!dir.dirs.has(part))dir.dirs.set(part,directory(part,path));
   dir=dir.dirs.get(part);dir.count++;
  }
  dir.files.push({...entry,name});
 }
 return root;
}
function mountWorkflowTree(parent,entries,{button,viewFile,remove,search=false,expanded=['source']}){
 const tree=add('div','',parent,'fw-tree');
 const open=new Set(expanded);
 const collator=new Intl.Collator(undefined,{numeric:true,sensitivity:'base'});
 const sort=(a,b)=>collator.compare(a.name,b.name);
 let filter='',selected='';
 let input;
 if(search){
  const tools=add('div','',tree,'fw-tree-toolbar');
  const label=add('label','',tools);
  workflowIcon(label,'search');
  input=add('input','',label);input.type='search';input.placeholder='Find files or folders';
  input.setAttribute('aria-label','Find files or folders');
  input.addEventListener('input',()=>{filter=input.value.trim();paint();});
  const collapse=button(tools,'',()=>{
   if(filter){filter='';input.value='';}
   open.clear();paint();
  },'plain');
  collapse.title='Collapse all folders';collapse.setAttribute('aria-label',collapse.title);workflowIcon(collapse,'collapse');
 }
 const list=add('div','',tree,'fw-tree-list');
 list.setAttribute('aria-label','Project directory');list.setAttribute('role','group');
 function draw(dir,box,depth){
  const folders=[...dir.dirs.values()];
  if(depth)folders.sort(sort);
  const items=folders.concat(dir.files.sort(sort));
  let cursor=0;
  function page(){
   const end=Math.min(cursor+100,items.length);
   for(;cursor<end;cursor++){
    const item=items[cursor];
    if(item.dirs){
     const folder=add('details','',box,'fw-folder');
     const summary=add('summary','',folder);
     decorateTreeRow(summary,item.name,true);
     summary.title=item.path+'/';
     add('span',String(item.count),summary,'fw-tree-count');
     const children=add('div','',folder,'fw-tree-children');
     function expand(){
      if(folder.open&&!children.childElementCount)draw(item,children,depth+1);
     }
     folder.open=!!filter||open.has(item.path);
     if(folder.open)expand();
     folder.addEventListener('toggle',()=>{
      if(!folder.isConnected)return;
      if(!filter){if(folder.open)open.add(item.path);else open.delete(item.path);}
      expand();
     });
     continue;
    }
    const line=add('div','',box,'fw-leaf');
    const file=button(line,'',async()=>{
     list.querySelector('[aria-current]')?.removeAttribute('aria-current');
     selected=item.key;file.setAttribute('aria-current','true');
     await viewFile(item.key,item.path);
    },'fw-tree-file');
    decorateTreeRow(file,item.name,false,deploymentFileTool(item.path));
    file.title=item.path+(item.excluded?' · Excluded from model analysis':'');
    file.setAttribute('aria-label',file.title);
    if(selected===item.key)file.setAttribute('aria-current','true');
    if(item.excluded)file.classList.add('excluded');
    if(item.ref){
     const r=item.ref;
     const del=button(line,'',()=>remove(r),'plain fw-remove-ref');
     del.title='Remove '+item.name;del.setAttribute('aria-label',del.title);workflowIcon(del,'trash');
     add('small',r.Pages+' '+(r.Pages===1?'page':'pages')+' · '+r.Status+' · '+(r.Share?'Shared with model':'Local only'),line,'fw-sub');
    }
   }
   if(cursor<items.length){
    const more=button(box,'Show more ('+(items.length-cursor)+')',()=>{
     const prev=more.previousElementSibling;
     more.remove();page();
     prev.nextElementSibling?.querySelector('summary,button')?.focus();
    },'plain');
   }
  }
  page();
 }
 function paint(){
  list.replaceChildren();
  const root=workflowFileIndex(entries,filter);
  if(!root.count)add('p',filter?'No matching files.':'Import a project or attach a reference to see files here.',list,'fw-sub');
  else draw(root,list,0);
 }
 list.addEventListener('keydown',e=>{
  const row=e.target.closest('.explorer-tree-row');
  if(!row||e.altKey||e.metaKey||e.ctrlKey)return;
  const folder=row.matches('summary')?row.parentElement:null;
  if(e.key==='ArrowRight'&&folder&&!folder.open){e.preventDefault();folder.open=true;return;}
  if(e.key==='ArrowLeft'){
   e.preventDefault();
   if(folder?.open)folder.open=false;
   else row.closest('.fw-tree-children')?.parentElement.querySelector('summary').focus();
   return;
  }
  if(!['ArrowDown','ArrowUp','Home','End'].includes(e.key)&&!(e.key==='ArrowRight'&&folder))return;
  e.preventDefault();
  const rows=[...list.querySelectorAll('.explorer-tree-row')].filter(n=>n.getClientRects().length);
  const next=e.key==='Home'?0:e.key==='End'?rows.length-1:rows.indexOf(row)+(e.key==='ArrowUp'?-1:1);
  rows[next]?.focus();
 });
 paint();
}
if(typeof module!=='undefined')module.exports={workflowFiles,workflowFileIndex};
