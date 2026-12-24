'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const {githubRepoChatLinks}=require('../cmd/drydock/web/target-intent.js');
test('Chat accepts a complete public commit link but does not infer a branch',()=>{
 const full='a'.repeat(40);
 const pinned='https://github.com/owner/repo/tree/'+full;
 assert.deepEqual(githubRepoChatLinks('Review ('+pinned+') first'),[{input:pinned,url:'https://github.com/owner/repo',revision:full}]);
 assert.deepEqual(githubRepoChatLinks('https://github.com/owner/repo/tree/main'),[]);
});
