const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium, webkit } = require('playwright');
const { defaults } = require('../player/controls.ts');
const { app, routePlayer } = require('./player-transport.cjs');

const runtime = fs.readFileSync(path.resolve(__dirname, '../../thing-connect/internal/webui/runtime.js'), 'utf8');
const output = path.resolve(__dirname, '../../output/playwright/player-256');
const text = suffix => 'W'.repeat(152) + 'END-' + suffix;

async function check(browser, mini, language) {
  const id = [browser.browserType().name(), mini ? 'mini' : 'h5', language].join('-');
  const page = await browser.newPage({ hasTouch: true, viewport: { width: 320, height: 568 } });
  page.setDefaultTimeout(10000);
  const key = page.keyboard;
  const toast = page.locator('.control-toast');
  const origin = page.locator(mini ? '.resize' : 'header .language');
  const tab = () => key.press(mini ? 'Shift+Tab' : 'Tab');
  const snap = async phase => {
    const data = await page.evaluate(() => ({
      ms: Math.round(performance.now()), focus: document.activeElement.className || document.activeElement.tagName,
      scroll: document.querySelector('.control-toast')?.scrollTop,
      suffix: document.querySelector('.control-toast')?.textContent.slice(-4),
      inFlight: window.pending.map(c => [c.control, c.req_id]),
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
    await page.locator('[data-control=k2]').tap();
    await origin.focus();
    await page.evaluate(() => {
      window.pending = window.commands.splice(0);
      window.timeline = [];
      window.commands.push = function (command) {
        window.timeline.push([Math.round(performance.now()), command.control, command.action, command.value]);
        return Array.prototype.push.call(this, command);
      };
    });
    const receive = async (control, suffix) => {
      const request = await page.evaluate(({ control, message }) => {
        const sent = window.pending.shift();
        if (sent.control !== control) throw Error('Unexpected receipt source');
        window.receipt({ ...sent, ok: false, message });
        return [sent.control, sent.req_id, sent.action];
      }, { control, message: text(suffix) });
      await toast.filter({ hasText: text(suffix) }).waitFor();
      console.log(JSON.stringify({ id, request, suffix }));
    };
    const read = async phase => {
      await key.down('ArrowDown');
      await page.waitForTimeout(360);
      await key.up('ArrowDown');
      await key.press('Space');
      await page.waitForTimeout(360);
      const data = await snap(phase);
      assert.ok(data.scroll > 0);
      assert.equal(data.focus, 'control-toast warning');
      return data;
    };
    await receive('k1', '1111');
    assert.ok(await origin.evaluate(el => document.activeElement === el));
    await tab();
    await toast.evaluate(el => { window.firstToast = el; });
    const checkReset = async phase => {
      assert.ok(await toast.evaluate(el => el === window.firstToast && el === document.activeElement));
      const data = await snap(phase);
      assert.equal(data.scroll, 0);
      await shot(phase);
      return data;
    };
    await checkReset('focused');
    assert.deepEqual((await read('first-read')).events, []);
    await receive('k2', '2222');
    await checkReset('k2');
    assert.deepEqual((await read('k2-read')).events, []);
    await origin.focus();
    await key.down('ArrowLeft');
    await page.waitForFunction(() => window.commands.at(-1)?.action === 'hold_ping');
    await tab();
    const focused = await snap('tab');
    assert.equal(focused.focus, 'control-toast warning');
    assert.equal(focused.events.at(-1)[2], 'hold_stop');
    assert.equal(focused.events.filter(e => e[2] === 'hold_stop').length, 1);
    await key.down('ArrowLeft');
    await key.up('ArrowLeft');
    await page.evaluate(() => { window.pending.push(window.commands.at(-1)); });
    await receive('dpad_left', '3333');
    await checkReset('stop');
    assert.deepEqual((await read('stop-read')).events, focused.events);
    await shot('scrolled');
    await key.down('ArrowDown');
    await page.waitForTimeout(12300);
    await key.down('ArrowDown');
    await key.up('ArrowDown');
    const stillReading = await snap('after-timeout');
    assert.equal(stillReading.focus, 'control-toast warning');
    assert.equal(stillReading.suffix, '3333');
    assert.deepEqual(stillReading.events, focused.events);
    assert.deepEqual((await read('fresh-reading-keys')).events, focused.events);
    await toast.locator('span').evaluate(child => {
      child.tabIndex = -1;
      child.focus({ preventScroll: true });
    });
    for (const code of ['ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight', 'w', 'a', 's', 'd', 'Space', 'Enter']) {
      await key.down(code);
      await key.down(code);
      await key.up(code);
    }
    assert.deepEqual((await snap('child')).events, focused.events);
    await key.down('ArrowDown');
    await page.locator('[data-control=k2]').focus();
    await toast.waitFor({ state: 'detached', timeout: 15000 });
    await key.down('ArrowDown');
    await page.waitForTimeout(360);
    await key.up('ArrowDown');
    assert.deepEqual((await snap('expired')).events, focused.events);
    await key.press('ArrowDown');
    const fresh = await snap('fresh');
    assert.deepEqual(fresh.events.slice(focused.events.length).map(e => e.slice(1)), [
      ['dpad_down', 'hold_start', 'down'], ['dpad_down', 'hold_stop', 'stop'],
    ]);
    for (const action of ['Escape', 'click']) {
      await page.locator('[data-control=k1]').tap();
      await page.evaluate(() => window.receipt({ ...window.commands.at(-1), ok: true, message: 'OK' }));
      await toast.waitFor();
      if (action === 'Escape') {
        await toast.focus();
        await key.press('Escape');
      } else await toast.tap();
      assert.ok(await toast.evaluate(el => !el.contains(document.activeElement)));
      await toast.waitFor({ state: 'detached', timeout: 5000 });
    }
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
