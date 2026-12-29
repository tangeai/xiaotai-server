const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium, webkit } = require('playwright');
const { defaults } = require('../player/controls.ts');
const { app, routePlayer } = require('./player-transport.cjs');

const runtime = fs.readFileSync(path.resolve(__dirname, '../../thing-connect/internal/webui/runtime.js'), 'utf8');
const output = path.resolve(__dirname, '../../output/256-r4');
const text = 'W'.repeat(152) + 'END-9876';

async function check(browser, mini, language) {
  const id = [browser.browserType().name(), mini ? 'mini' : 'h5', language].join('-');
  const page = await browser.newPage({ hasTouch: true, viewport: { width: 320, height: 568 } });
  page.setDefaultTimeout(6000);
  const key = page.keyboard;
  const toast = page.locator('.control-toast');
  const origin = page.locator(mini ? '.resize' : '.language');
  const tab = () => key.press(mini ? 'Shift+Tab' : 'Tab');
  const snap = async phase => {
    const data = await page.evaluate(() => ({
      ms: Math.round(performance.now()), focus: document.activeElement.className || document.activeElement.tagName,
      scroll: document.querySelector('.control-toast')?.scrollTop,
      events: window.timeline, modal: !!document.querySelector('dialog[open]'),
    }));
    console.log(JSON.stringify({ id, phase, ...data }));
    assert.equal(data.modal, false);
    return data;
  };
  const shot = phase => page.screenshot({
    path: path.join(output, id + '-receipt-' + phase + '.png'),
    style: '.player-stage::after{content:"仿真 · SIMULATION";position:absolute;right:10px;top:12px;color:white;background:#922826;font:600 12px/20px system-ui;padding:0 6px;pointer-events:none}',
  });
  const controls = structuredClone(defaults);
  if (language === 'zh-CN') controls.center.mode = 'confirm';
  try {
    await page.addInitScript(() => { localStorage.token = 'fixture'; });
    await routePlayer(page.context(), { up_video_mt: [] }, { player_controls: { effective: controls } });
    await page.route('**/v1/config/language.js', route => route.fulfill({
      contentType: 'text/javascript', body: 'window.WebLanguageConfig=' +
        JSON.stringify({ default: language, allow_switch: true }) + ';' + runtime,
    }));
    await page.goto(app + '/player?device_id=one' + (mini ? '&source=miniprogram&lang=' + language + '#mini_token=f' : ''));
    await page.waitForFunction(() => !!window.feed);
    await page.evaluate(() => window.feed(10, 2, new Uint8Array(320)));
    await page.locator('.talk:enabled').waitFor();
    await page.locator('[aria-expanded]').tap();
    await page.locator('[data-control=k1]').tap();
    await page.evaluate(message => {
      window.receipt({ ...window.commands.pop(), ok: false, message });
      window.timeline = [];
      window.commands.push = function (command) {
        window.timeline.push([Math.round(performance.now()), command.control, command.action, command.value]);
        return Array.prototype.push.call(this, command);
      };
    }, text);
    await toast.waitFor();
    await origin.focus();
    await key.down('ArrowLeft');
    await page.waitForFunction(() => window.commands.at(-1)?.action === 'hold_ping');
    await tab();
    const focused = await snap('tab');
    assert.equal(focused.focus, 'control-toast warning');
    assert.equal(focused.events.at(-1)[2], 'hold_stop');
    assert.equal(focused.scroll, 0);
    await key.down('ArrowLeft');
    await key.up('ArrowLeft');
    await shot('focused');
    await key.down('ArrowDown');
    await page.waitForTimeout(360);
    await key.up('ArrowDown');
    await key.press('Space');
    await page.waitForTimeout(360);
    const scrolled = await snap('native-scroll');
    assert.ok(scrolled.scroll > 0);
    assert.deepEqual(scrolled.events, focused.events);
    await shot('scrolled');
    // Exercise focus within nested receipt content as well as the scroll container.
    await toast.evaluate(el => {
      const child = document.createElement('span');
      child.tabIndex = -1;
      child.textContent = el.textContent;
      el.replaceChildren(child);
      child.focus({ preventScroll: true });
    });
    for (const code of ['ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight', 'w', 'a', 's', 'd', 'Space', 'Enter']) {
      await key.down(code);
      await key.down(code);
      await key.up(code);
    }
    assert.deepEqual((await snap('child')).events, focused.events);
    await key.down('ArrowDown');
    await toast.waitFor({ state: 'detached', timeout: 14000 });
    await key.down('ArrowDown');
    await page.waitForTimeout(360);
    await key.up('ArrowDown');
    assert.deepEqual((await snap('expired')).events, focused.events);
    await page.locator('[data-control=k2]').focus();
    await key.press('ArrowDown');
    const fresh = await snap('fresh');
    assert.deepEqual(fresh.events.slice(focused.events.length).map(e => e.slice(1)), [
      ['dpad_down', 'hold_start', 'down'], ['dpad_down', 'hold_stop', 'stop'],
    ]);
  } finally { await page.close(); }
}

(async () => {
  for (const engine of [chromium, webkit]) {
    const browser = await engine.launch();
    try {
      const cases = [true, false].flatMap(mini => ['zh-CN', 'en'].map(lang => check(browser, mini, lang)));
      for (const result of await Promise.allSettled(cases)) if (result.status === 'rejected') {
        console.error(result.reason);
        process.exitCode = 1;
      }
    } finally { await browser.close(); }
  }
})();
