const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const runtime = require('../../tests/helpers/web-i18n.cjs');

test('overseas default overrides browser language, explicit preference wins only when allowed', () => {
  assert.equal(runtime({default:'en',allow_switch:true}).getLanguage(), 'en');
  assert.equal(runtime({default:'en',allow_switch:true}, 'zh-CN').getLanguage(), 'zh-CN');
  const locked=runtime({default:'en',allow_switch:false}, 'zh-CN');
  locked.setLanguage('zh-CN'); assert.equal(locked.getLanguage(),'en');
  assert.equal(runtime({default:'auto',allow_switch:true},'invalid').getLanguage(),'zh-CN');
});

test('switching updates bound output and retires superseded bindings', () => {
  const ui=runtime({default:'en',allow_switch:true});
  const label={isConnected:true,textContent:''};
  ui.bindText(label,()=>ui.t('保存'));
  assert.equal(label.textContent,'Save');
  ui.setLanguage('zh-CN');assert.equal(label.textContent,'保存');
  label.textContent='用户自定义内容';ui.setLanguage('en');
  assert.equal(label.textContent,'用户自定义内容');
});

test('English errors use codes and operation fallback, never Chinese upstream messages', () => {
  const ui=runtime({default:'en',allow_switch:true});
  assert.equal(ui.errorMessage({code:40012,msg:'任意服务端说明'}),'Verification failed. Try again.');
  assert.equal(ui.errorMessage({code:4091,msg:'任意服务端说明'}),'Incorrect account or password.');
  assert.equal(ui.errorMessage({code: 40014, msg: '原始说明'}), 'Enter a mainland China mobile number or use email for other regions.');
  assert.equal(ui.errorMessage({code: 503, msg: '原始说明'}), 'Service is temporarily unavailable. Try again later.');
  assert.equal(ui.errorMessage({code:4002,msg:'任意服务端说明'}),'The verification code is incorrect or has expired');
  assert.equal(ui.errorMessage({code:123456,msg:'不应原样显示'},'保存失败'),'Could not save');
  ui.setLanguage('zh-CN');assert.equal(ui.errorMessage({code:123456,msg:'具体中文说明'}),'具体中文说明');
});

test('session cleanup retains the language preference', () => {
  const storage=new Map([['xiaotai.site.language','en'],['token','expired-token']]);
  const ui=runtime({default:'zh-CN',allow_switch:true},null,storage);
  const changes = [];
  storage.set = key => changes.push(['set', key]);
  storage.clear = () => changes.push(['clear']);
  storage.delete = key => {
    changes.push(['remove', key]);
    return Map.prototype.delete.call(storage, key);
  };
  ui.clearLocalSession();
  assert.deepEqual(changes, [['remove', 'token']]);
  assert.deepEqual([...storage],[['xiaotai.site.language','en']]);
});

test('session cleanup tolerates inaccessible storage', () => {
  const storage = new Map();
  Object.defineProperty(storage, 'size', { get() { throw new Error('storage disabled'); } });
  const ui = runtime({ default: 'auto', allow_switch: true }, null, storage);
  assert.doesNotThrow(() => ui.clearLocalSession());
});

test('a document detached by a language redirect does not start observing its body', () => {
  let onReady;
  const document = {
    documentElement: {},
    body: null,
    addEventListener(event, listener) {
      assert.equal(event, 'DOMContentLoaded');
      onReady = listener;
    },
    querySelectorAll: () => [],
  };
  const window = { document, WebLanguageConfig: { default: 'en' }, addEventListener() {} };
  const MutationObserver = class { observe(target) { assert.ok(target); } };
  vm.runInNewContext(fs.readFileSync(require.resolve('./runtime.js'), 'utf8'), { window, MutationObserver });
  assert.doesNotThrow(onReady);
});

test('only embedded /player accepts a supported per-visit language', () => {
  for (const [embedded, pathname, search, saved, expected] of [
    [true, '/player', '?lang=en', 'zh-CN', 'en'],
    [true, '/player', '?lang=zh-CN', 'en', 'zh-CN'],
    [false, '/player', '?lang=en', 'zh-CN', 'zh-CN'],
    [true, '/devices', '?lang=en', 'zh-CN', 'zh-CN'],
    [true, '/player', '?lang=fr', 'en', 'en'],
    [true, '/player', '', 'en', 'en'],
  ]) {
    const window = {
      MiniProgramPage: { embedded }, location: { pathname, search },
      WebLanguageConfig: { default: 'zh-CN', allow_switch: true },
      localStorage: { getItem: () => saved },
      document: { documentElement: {}, addEventListener() {}, querySelectorAll: () => [] },
      addEventListener() {},
    };
    vm.runInNewContext(fs.readFileSync(require.resolve('./runtime.js'), 'utf8'), { window, URLSearchParams });
    assert.equal(window.WebI18n.getLanguage(), expected);
  }
});
