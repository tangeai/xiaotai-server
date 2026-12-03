import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import ts from 'typescript';

const client = path.resolve(import.meta.dirname, '..');
const server = path.resolve(client, '../thing-connect');
const dictionary = file => JSON.parse(fs.readFileSync(file, 'utf8'));
const common = dictionary(path.join(server, 'internal/webui/common.json'));
const user = dictionary(path.join(server, 'user-server/user-i18n.json'));
const consoleMessages = {
  ...common, ...user,
  ...dictionary(path.join(server, 'ai-server/ai-i18n.json')),
  ...dictionary(path.join(server, 'call-server/handler/call-i18n.json')),
  ...dictionary(path.join(client, 'src/platform/console-en.json')),
};
function sources(dir) {
  return fs.readdirSync(dir, { withFileTypes: true }).flatMap(entry => {
    const file = path.join(dir, entry.name);
    if (entry.isDirectory()) return entry.name === 'sdk' ? [] : sources(file);
    return /\.tsx?$/.test(file) && !/\.(weapp|test|d)\.tsx?$/.test(file) ? [file] : [];
  });
}

test('H5 pages, components, platform and player copy have English translations', () => {
  const missing = [];
  for (const dir of ['src/pages', 'src/components', 'src/platform', 'player']) {
    const messages = dir === 'player' ? { ...common, ...user } : consoleMessages;
    for (const file of sources(path.join(client, dir))) {
      const source = ts.createSourceFile(file, fs.readFileSync(file, 'utf8'), ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
      function visit(node) {
        if (ts.isStringLiteralLike(node) || ts.isJsxText(node)) {
          const text = ts.isJsxText(node) ? node.text.trim() : node.text;
          // Language controls show the destination language in its native spelling.
          if (text === '简体中文' || text === '中文') return;
          if (/\p{Script=Han}/u.test(text) && !messages[text]) missing.push(path.relative(client, file) + ': ' + text);
        }
        ts.forEachChild(node, visit);
      }
      visit(source);
    }
  }
  assert.deepEqual(missing, []);
});
