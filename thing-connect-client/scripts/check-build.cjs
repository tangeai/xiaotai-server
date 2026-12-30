const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const target = process.argv[2];
assert.ok(['weapp', 'h5'].includes(target), 'Specify weapp or h5');
const root = path.join(__dirname, '..', 'dist', target);
const read = name => fs.readFileSync(path.join(root, name), 'utf8');
if (target === 'h5') {
  const html = read('index.html');
  assert.match(html, /<script[^>]*type="module"[^>]*src=/, 'H5 must load its application entry');
  assert.doesNotMatch(html, /htmlWebpackPlugin/, 'Template placeholder must be compiled');

  const css = fs.readdirSync(path.join(root, 'css')).filter(file => file.endsWith('.css'))
    .map(file => read('css/' + file)).join('\n').replace(/\/\*[\s\S]*?\*\//g, '');
  const required = new Set(['.discard-confirmation-actions', '.discard-confirmation-button',
    '.confirm-modal', '.confirm-modal-actions', '.confirm-modal-button',
    '.knowledge-files-input', '.knowledge-files-button']);
  const centered = new Set(['.discard-confirmation', '.confirm-modal']);
  for (const [, selectors, declarations] of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
    for (const selector of selectors.split(',').map(value => value.trim())) {
      // Taro rewrites both descendant tags and qualified tags such as button.foo.
      const nativeControl = selector.match(/\.(?:confirm-modal|discard-confirmation|knowledge-files)\b/);
      if (nativeControl) {
        assert.doesNotMatch(selector.slice(nativeControl.index), /[\s>]taro-[\w-]+/, selector);
        assert.doesNotMatch(selector.slice(0, nativeControl.index), /(?:^|[\s>])taro-[\w-]+$/, selector);
      }
      required.delete(selector);
      if (/(?:^|;)\s*margin\s*:\s*auto\s*(?:;|$)/.test(declarations)) centered.delete(selector);
    }
  }
  assert.deepEqual([...centered], [], 'Native dialogs require margin:auto');
  assert.deepEqual([...required], [], 'Missing native H5 control styles');
} else {
  // Taro emits CSS without validating every WXSS selector. The WeChat compiler
  // rejects universal selectors even though browser previews render them.
  const wxss = read('app-origin.wxss').replace(/\/\*[\s\S]*?\*\//g, '');
  for (const match of wxss.matchAll(/(?:^|[{}])\s*([^{}]+)\{/g)) {
    assert.doesNotMatch(match[1], /(?:^|[\s>+~,])\*(?=$|[\s>+~,.#\[:])/, 'WXSS does not support universal selectors: ' + match[1]);
  }
  const packageBytes = dir => fs.readdirSync(dir, { withFileTypes: true }).reduce((sum, entry) => {
    const file = path.join(dir, entry.name);
    return sum + (entry.isDirectory() ? packageBytes(file) : fs.statSync(file).size);
  }, 0);
  const bytes = packageBytes(root);
  assert.ok(bytes < 1536 * 1024, 'Weapp build exceeds the 1.5 MiB budget; leave headroom for WeChat preview packaging');
  console.log('Weapp build size: ' + Math.ceil(bytes / 1024) + ' KiB (preview packaging still needs WeChat validation)');
  const embeddedLogo = JSON.parse(fs.readFileSync(path.join(__dirname, '../src/generated/auth-logo.json'), 'utf8'));
  assert.ok(read('common.js').includes(embeddedLogo), 'Auth logo must be embedded in the shared authentication bundle');
  const app = JSON.parse(read('app.json'));
  for (const tab of app.tabBar.list) {
    assert.ok(app.pages.includes(tab.pagePath), 'Tab page must be registered');
    for (const icon of [tab.iconPath, tab.selectedIconPath]) assert.ok(fs.statSync(path.join(root, icon)).size > 0, 'Tab icons must be emitted');
  }
  for (const page of app.pages) {
    assert.ok(read(`${page}.js`).length > 0);
    assert.ok(read(`${page}.wxml`).length > 0);
  }
  assert.equal(JSON.parse(read('native/captcha/index.json')).usingComponents['ne-captcha'], 'plugin://captcha/ne-captcha');
  assert.match(read('base.wxml'), /<auth-captcha\b/, 'Captcha must survive Taro template compilation');
  for (const [tag] of read('base.wxml').matchAll(/<auth-captcha\b[^>]*>/g)) {
    assert.match(tag, /\scaptchaId="\{\{[^"]+\}\}"/, 'Captcha ID must be bound on auth-captcha');
    for (const event of ['verify', 'close', 'error', 'ready']) {
      assert.ok(tag.includes(` bind${event}="eh"`), `auth-captcha must forward ${event} to Taro`);
    }
  }
  const widget = read('native/captcha/index.wxml').match(/<ne-captcha(?=\s|\/?>)[^>]*>/)?.[0];
  assert.ok(widget, 'Native captcha must render the plugin widget');
  assert.match(widget, /\swx:if="{{mounted && captchaId}}"(?=\s|\/?>)/, 'Captcha widget must support remounting');
  assert.match(widget, /\sdata-generation="{{generation}}"(?=\s|\/?>)/, 'ne-captcha must bind its generation');
  assert.match(widget, /\sid="verification"(?=\s|\/?>)/, 'ne-captcha must expose the verification selector');
  assert.match(widget, /\scaptcha-id="{{captchaId}}"(?=\s|\/?>)/, 'ne-captcha must bind its captcha ID');
  for (const event of ['Init', 'Ready', 'Error', 'Verify', 'Close']) {
    assert.match(widget, new RegExp(`\\sbind${event.toLowerCase()}="on${event}"(?=\\s|/?>)`), `ne-captcha must bind ${event}`);
  }
  assert.equal(app.plugins?.captcha?.provider, 'wxb7c8f9ea9ceb4663');
  assert.equal(app.plugins?.captcha?.version, '1.4.1');
  for (const page of ['login', 'register', 'forgot-password']) {
    const config = JSON.parse(read(`pages/${page}/index.json`));
    assert.equal(config.usingComponents?.['auth-captcha'], '../../native/captcha/index', `${page} must register auth-captcha`);
  }
  assert.match(read('base.wxml'), /<corner-close\b/, 'Corner close must use the native mini program component');
  assert.match(read('native/corner-close/index.wxml'), /<button\b[^>]*aria-label="\{\{label\}\}"/, 'Corner close must retain its accessible name');
  assert.match(wxss, /\.page \.corner-close::?after\s*\{\s*border:\s*0\s*\}/, 'Corner close must suppress the native button rim');
}
console.log(`${target} build artifacts verified`);
