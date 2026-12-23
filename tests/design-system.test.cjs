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
 const html=read('index.html'),css=read('design-system.css');
 assert.ok(html.indexOf('/design-system.css')>html.indexOf('/workspace-polish.css'));
 assert.match(css,/:not\(\.explorer-tree-row\).*::after/);
 assert.match(css,/details\[open\].*::after/);
 assert.match(css,/border-width:0 1\.7px 1\.7px 0/);
 assert.match(css,/:focus-visible\s*\{\s*outline:2px/);
});
