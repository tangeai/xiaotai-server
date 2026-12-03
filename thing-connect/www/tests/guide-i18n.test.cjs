const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const root=path.resolve(__dirname,'../..');
const han=/[\u3400-\u9fff]/;
test('all built-in guide and FAQ content has an English translation', () => {
 const vm=require('node:vm');let guideMessages;
 vm.runInNewContext(fs.readFileSync(path.join(root,'www/assets/public-guide-i18n.js'),'utf8'),{window:{WebI18n:{addMessages:value=>{guideMessages=value;}}}});
 const missing=[];
 for(const file of ['public_content.go','public_tutorials.go']) {
  const source=fs.readFileSync(path.join(root,'admin/publicsite',file),'utf8');
  for(const match of source.matchAll(/"(?:[^"\\]|\\.)*"/g)) {
   const text=JSON.parse(match[0]);
   if(han.test(text)&&(!guideMessages[text]||han.test(guideMessages[text])))missing.push(text);
  }
 }
 assert.deepEqual(missing,[]);
});
