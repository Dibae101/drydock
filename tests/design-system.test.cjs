'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const read=file=>fs.readFileSync('cmd/drydock/web/'+file,'utf8');

test('the SSH sign-in choice is visible and port remains an optional disclosure',()=>{
 const html=read('index.html');
 const form=html.match(/<form id="ssh-setup-form"[\s\S]*?<\/form>/)?.[0];
 assert.ok(form);
 assert.match(form,/<select id="ssh-auth" required>[\s\S]*?<\/select>[\s\S]*?<details class="ssh-form-advanced"><summary><span>SSH port<\/span><small id="ssh-port-summary">22/);
 assert.match(html,/<details class="ssh-troubleshooting"><summary><span>Troubleshoot SSH<\/span>/);
 assert.match(read('ssh-setup.js'),/port\.addEventListener\('invalid'/);
});

test('one design layer supplies native disclosure affordances and preserves file tree controls',()=>{
 const html=read('app.css'),css=read('design-system.css');
 assert.ok(html.indexOf('/design-system.css')>html.indexOf('/workspace-polish.css'));
 assert.match(css,/:not\(\.explorer-tree-row\).*::after/);
 assert.match(css,/details\[open\].*::after/);
 assert.match(css,/border-width:0 1\.7px 1\.7px 0/);
 assert.match(css,/:focus-visible\s*\{\s*outline:2px/);
});

test('the design sheet sits above every older sheet and stays flat',()=>{
 const html=read('index.html'),app=read('app.css'),dir='cmd/drydock/web/';
 assert.ok(html.indexOf('/ui.css')>html.indexOf('/app.css'));
 assert.equal((html.match(/rel="stylesheet"/g)||[]).length,2);
 const files=fs.readdirSync(dir).filter(f=>f.endsWith('.css'));
 for(const f of files){
  assert.doesNotMatch(read(f),/(?:linear|radial|conic)-gradient\(/,f+' uses a gradient');
 }
 for(const [,sheet] of app.matchAll(/@import url\("\/([a-z-]+\.css)"\) layer\(base\)/g))assert.ok(files.includes(sheet),sheet);
 assert.ok((app.match(/@import/g)||[]).length>20);
 for(const font of ['archivo','jetbrains-mono'])assert.ok(fs.statSync(dir+'fonts/'+font+'.woff2').size<120000);
 assert.match(read('fonts/LICENSE.txt'),/SIL OPEN FONT LICENSE/i);
});

test('files and code blocks never trap the mouse wheel',()=>{
 // Chromium applies overscroll containment even when there is nothing to scroll.
 assert.doesNotMatch(read('workflow-files.css'),/fw-tree-list\{[^}]*overscroll-behavior/);
 assert.doesNotMatch(read('chat-density.css'),/chat-code pre\{[^}]*overscroll-behavior/);
});
