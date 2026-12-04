const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const staticDir = path.join(__dirname, '..');
const source = fs.readFileSync(path.join(staticDir, 'assets/site-i18n.js'), 'utf8');

function loadSiteI18n(savedLanguage = null) {
  const storage = new Map();
  if (savedLanguage) storage.set('xiaotai.site.language', savedLanguage);
  const text = { dataset: { i18n: 'site.boards' }, textContent: '开发板' };
  const aria = {
    dataset: { i18nAriaLabel: 'site.mainNav' },
    value: '主导航',
    getAttribute() { return this.value; },
    setAttribute(_name, value) { this.value = value; },
  };
  const toggle = {
    textContent: 'English',
    value: '',
    addEventListener(_type, listener) { this.click = listener; },
    setAttribute(_name, value) { this.value = value; },
  };
  const elements = {
    '[data-i18n]': [text],
    '[data-i18n-aria-label]': [aria],
    '[data-site-language-toggle]': [toggle],
  };
  const listeners = {};
  const window = {
    addEventListener(type, listener) { listeners[type] = listener; },
    navigator: { language: 'zh-CN' },
    localStorage: {
      getItem(key) { return storage.get(key) || null; },
      setItem(key, value) { storage.set(key, value); },
    },
    document: {
      documentElement: { lang: 'zh-CN' },
      querySelectorAll(selector) { return elements[selector] || []; },
    },
  };
  vm.runInNewContext(source, { window });
  return { window, text, aria, toggle, storage, listeners };
}

test('switching language updates UI, language metadata, and persists across pages', () => {
  const { window, text, aria, toggle, storage } = loadSiteI18n();
  assert.equal(window.SiteI18n.getLanguage(), 'zh-CN');
  toggle.click();
  assert.equal(window.document.documentElement.lang, 'en');
  assert.equal(text.textContent, 'Boards');
  assert.equal(aria.value, 'Main navigation');
  assert.equal(toggle.textContent, '中文');
  assert.equal(storage.get('xiaotai.site.language'), 'en');
  assert.equal(loadSiteI18n('en').text.textContent, 'Boards');
  toggle.click();
  assert.equal(text.textContent, '开发板');
  assert.equal(aria.value, '主导航');
});

test('every marked home and boards UI string has an English translation', () => {
  const { window } = loadSiteI18n('en');
  for (const file of ['index.html', 'boards.html']) {
    const html = fs.readFileSync(path.join(staticDir, "templates", file), 'utf8');
    for (const [, key] of html.matchAll(/data-i18n(?:-aria-label|-content|-alt)?="([^"]+)"/g)) {
      assert.notEqual(window.SiteI18n.t(key), key, `${file}: ${key}`);
    }
  }
  for (const key of ['site.menuOpen', 'site.menuClose', 'home.copy', 'home.copied', 'home.copyCommand', 'home.commandCopied', 'boards.ready', 'boards.adapting', 'boards.planned', 'boards.details', 'boards.productImage', 'boards.count']) {
    assert.notEqual(window.SiteI18n.t(key), key, key);
  }
  assert.equal(window.SiteI18n.t('boards.productImage', { name: '原始板卡名' }), '原始板卡名 product image');
});

test('homepage interactive copy is available in both languages', () => {
  const english = loadSiteI18n('en').window.SiteI18n;
  const chinese = loadSiteI18n('zh-CN').window.SiteI18n;
  const html = fs.readFileSync(path.join(staticDir, 'templates/index.html'), 'utf8');
  const script = fs.readFileSync(path.join(staticDir, 'assets/home.js'), 'utf8');
  const keys = new Set([
    ...Array.from(html.matchAll(/"(landing\.[\w.]+)"/g), match => match[1]),
    ...Array.from(script.matchAll(/"(landing\.[\w.]+)"/g), match => match[1]),
    'home.description',
  ]);
  for (const key of keys) {
    assert.match(chinese.t(key), /[\u3400-\u9fff]/, key + ' Chinese');
    assert.notEqual(english.t(key), key, key + ' English');
    assert.doesNotMatch(english.t(key), /[\u3400-\u9fff]/, key + ' English');
  }
  assert.equal(chinese.t('landing.boardCTA'), '已有开发板 · 选型烧录 →');
  assert.equal(chinese.t('landing.hintDesktop'), '桌面模拟器免装 Python，下载后约 3 分钟即可体验全部功能。');
  assert.equal(chinese.t('landing.openSourceDrawer'), '命令行运行 ▾');
  assert.equal(english.t('landing.openSourceDrawer'), 'Run from the command line ▾');
  assert.equal(chinese.t('landing.simCaption'), '模拟器调用电脑摄像头和麦克风，启动后显示 6 位绑定码。');
  assert.equal([...keys].filter(key => key.startsWith('landing.chip.')).length, 16);
  assert.equal(chinese.t('landing.chip.espressif'), '乐鑫 ESP32 全系');
  assert.equal(english.t('landing.chip.espressif'), 'Espressif ESP32 family');
});

test('static preview follows the browser until the visitor chooses a language', () => {
  const { window, listeners, text, toggle, storage } = loadSiteI18n('invalid');
  window.navigator.language = 'de-DE';
  listeners.languagechange();
  assert.equal(text.textContent, 'Boards');
  assert.equal(storage.get('xiaotai.site.language'), 'invalid');
  window.navigator.language = 'zh-Hant-HK';
  listeners.languagechange();
  assert.equal(text.textContent, '开发板');
  toggle.click();
  listeners.languagechange();
  assert.equal(text.textContent, 'Boards');
  listeners.storage({key:'xiaotai.site.language', newValue:null});
  assert.equal(text.textContent, '开发板');
});

test('language list fallback and unsubscribe work in static previews', () => {
  const { window, listeners, toggle } = loadSiteI18n();
  const changes = [];
  const unsubscribe = window.SiteI18n.onChange(next => changes.push(next));
  window.navigator.language = '';
  window.navigator.languages = ['fr-FR'];
  listeners.languagechange();
  assert.equal(toggle.value, 'Switch to Chinese');
  unsubscribe();
  window.navigator.languages = ['zh-TW'];
  listeners.languagechange();
  assert.equal(window.SiteI18n.getLanguage(), 'zh-CN');
  assert.deepEqual(changes, ['en']);
});
