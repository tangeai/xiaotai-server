import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import ts from 'typescript';
const root = path.resolve(import.meta.dirname, '../../thing-connect');
const messages = Object.assign({}, ...['internal/webui/common.json', 'user-server/static/user-i18n.json', 'ai-server/static/ai-i18n.json', 'call-server/handler/call-i18n.json'].map(file => JSON.parse(fs.readFileSync(path.join(root, file), 'utf8'))));
const han = /[\u3400-\u9fff]/;
const languageNames = new Set(['简体中文', '语言 / Language']);
function files(dir) { return fs.readdirSync(dir, {withFileTypes:true}).flatMap(entry => entry.isDirectory() ? files(path.join(dir,entry.name)) : [path.join(dir,entry.name)]); }
test('Chinese UI literals, including conditional labels, have English translations', () => {
 const missing=[];
 for(const file of files(path.join(root,'../thing-connect-client/src/platform/browser')).filter(file=>/\.tsx?$/.test(file)&&!file.endsWith('.test.ts'))) {
  const source=ts.createSourceFile(file,fs.readFileSync(file,'utf8'),ts.ScriptTarget.Latest,true,ts.ScriptKind.TSX);
  function visit(node) {
   if((ts.isStringLiteralLike(node)||ts.isJsxText(node)) && han.test(node.text)) {
    const text=ts.isJsxText(node) ? node.text.trim() : node.text;
    if(!(file.endsWith('LanguageSwitcher.tsx')&&languageNames.has(text)) && !messages[text])missing.push(path.relative(root,file)+': '+text);
   }
   ts.forEachChild(node,visit);
  }
  visit(source);
 }
 assert.deepEqual(missing,[]);
});
