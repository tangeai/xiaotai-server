import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';

test('both legal documents include the support address and language scripts',()=>{
  for(const name of ['terms','privacy']){
    const document=fs.readFileSync(new URL('../src/legal/'+name+'.html', import.meta.url),'utf8');
    assert.match(document,/<h1>[^<]*小钛/);
    const contacts=[...document.matchAll(/mailto:([^"\s]+)/g)].map(match=>match[1]);
    assert.ok(contacts.length>0);
    assert.ok(contacts.every(email=>email==='openapi@tange.ai'));
    assert.deepEqual([...document.matchAll(/<script src="([^"]+)"/g)].map(match=>match[1]),['/v1/config/language.js','language.js']);
  }
});
