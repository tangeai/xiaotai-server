import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';

test('both legal documents can be read without scripts',()=>{
  for(const name of ['terms','privacy']){
    const document=fs.readFileSync(new URL('../src/legal/'+name+'.html', import.meta.url),'utf8');
    assert.match(document,/<h1>[^<]*小钛/);
    const contacts=[...document.matchAll(/mailto:([^"\s]+)/g)].map(match=>match[1]);
    assert.ok(contacts.length>0);
    assert.ok(contacts.every(email=>email==='openapi@tange.ai'));
    const withoutScripts=document.replace(/<script\b[^>]*>[\s\S]*?<\/script>/g,'');
    assert.match(withoutScripts,/<h2 id="s1">/);
    assert.match(withoutScripts,/文本更新日期/);
    assert.deepEqual([...document.matchAll(/<script src="([^"]+)"/g)].map(match=>match[1]),['/v1/config/language.js','language.js']);
  }
});
