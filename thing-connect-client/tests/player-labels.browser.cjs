const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium, webkit } = require('playwright');
const { defaults } = require('../player/controls.ts');
const { app, routePlayer } = require('./player-transport.cjs');
const runtime = fs.readFileSync(path.resolve(__dirname, '../../thing-connect/internal/webui/runtime.js'), 'utf8');
const output = path.resolve(__dirname, '../../output/playwright/player-256');

async function check(browser, mini) {
  const engine = browser.browserType().name();
  const tag = engine + (mini ? '-mini' : '-h5');
  const page = await browser.newPage({ viewport: { width: 320, height: 568 }, hasTouch: true });
  page.setDefaultTimeout(8000);
  const loc = selector => page.locator(selector);
  const tap = selector => loc(selector).tap();
  const base = structuredClone(defaults);
  base.center.label = '归位';
  const config = structuredClone(defaults);
  config.center.mode = 'confirm';
  Object.assign(config.keys[4], { label: '$&', mode: 'confirm' });
  const view = { can_edit: true, has_override: true, effective: config, device_default: base };
  const profile = { up_video_mt: [] };
  const connect = async () => {
    await page.waitForFunction(() => !!window.feed);
    await page.evaluate(() => window.feed(10, 2, new Uint8Array(320)));
    await loc('.talk:enabled').waitFor();
  };
  const reconnect = async expected => {
    await page.evaluate(() => { window.feed = null; window.remoteClose(); });
    await loc('.center:disabled').waitFor();
    assert.equal(await loc('.center').textContent(), expected);
    await tap('.player-placeholder button');
    await connect();
  };
  const verify = async english => {
    for (const [id, name] of [['center', '重置'], ['k5', '$&']]) {
      const key = loc('[data-control=' + id + ']');
      assert.equal(await key.textContent(), name);
      assert.equal(await key.getAttribute('aria-label'), name);
      await key.tap();
      assert.equal(await loc('#question').textContent(), english ? 'Run “' + name + '”?' : '确定执行「' + name + '」吗？');
      await tap('.hardware dialog .primary');
      assert.equal(await page.evaluate(() => window.commands.pop().control), id);
    }
    await tap('.hardware-card > .hardware-title button');
    for (const [index, name] of [[2, '重置'], [7, '$&']]) {
      const section = loc('.drawer details:nth-of-type(' + index + ')');
      assert.ok((await section.locator('summary').textContent()).endsWith(' · ' + name));
      await section.locator('summary').tap();
      assert.equal(await section.locator('input[maxlength]').inputValue(), name);
    }
    await page.keyboard.press('Escape');
  };
  try {
    await page.addInitScript(useMic => {
      localStorage.token = 'fixture';
      if (useMic) window.packets = [];
    }, engine === 'chromium');
    await routePlayer(page.context(), profile, { player_controls: view });
    await page.route('**/v1/config/language.js', route => route.fulfill({
      contentType: 'text/javascript', body: 'window.WebLanguageConfig={default:"zh-CN",allow_switch:true};' + runtime,
    }));
    await page.goto(app + '/player?device_id=one' + (mini ? '&source=miniprogram&lang=en#mini_token=f' : ''));
    await connect();
    await tap('[aria-expanded]');
    if (!mini) {
      await verify(false);
      await tap('.language');
    }
    await verify(true);
    await reconnect('重置');
    await verify(true);
    await tap('.talk');
    await tap('.consent .primary');
    await loc('#on-air').waitFor();
    if (engine === 'chromium') await page.waitForFunction(() => window.packets.length > 3);
    await tap('[data-control=k1]');
    await page.evaluate(() => window.receipt({ ...window.commands.at(-1), ok: false, message: 'W'.repeat(160) }));
    const toast = loc('.control-toast');
    await toast.waitFor();
    assert.equal(await toast.textContent(), 'W'.repeat(160));
    for (const [width, height] of [[320, 568], [390, 844], [568, 320]]) {
      await page.setViewportSize({ width, height });
      const measured = await toast.evaluate(el => {
        const rect = el.getBoundingClientRect();
        const clear = [...document.querySelectorAll('.connection,.talk-stop,.language,.resize')].every(button => {
          const b = button.getBoundingClientRect();
          return (rect.top >= b.bottom || rect.bottom <= b.top || rect.right <= b.left || rect.left >= b.right) &&
            button.contains(document.elementFromPoint(b.x + b.width / 2, b.y + b.height / 2));
        });
        el.scrollTop = el.scrollHeight;
        const end = el.scrollTop + el.clientHeight >= el.scrollHeight - 1;
        el.scrollTop = 0;
        return { clear, end, visible: el.clientHeight, total: el.scrollHeight };
      });
      console.log(tag, width, measured);
      assert.ok(measured.clear && measured.end && measured.visible >= 16);
      await page.screenshot({
        path: path.join(output, tag + '-toast-' + width + '.png'),
        // WebKit exercises a test input. Chromium uses the bundled SDK and fake mic.
        style: '.player-stage::after{content:"仿真";position:absolute;left:39%;top:14px;color:white;background:#922826;font:600 12px/20px system-ui;padding:0 4px;pointer-events:none}',
      });
    }
    await tap('.player-stage .talk-stop');
    await loc('.talk:enabled').waitFor();
    assert.equal(await loc('#on-air').count(), 0);

    // A K override must not relabel the inherited center. An explicit device
    // name remains literal even for guests without the owner view.
    base.center.label = defaults.center.label;
    await reconnect('重置');
    assert.equal(await loc('.center').textContent(), 'Reset');
    profile.controls = { center: { label: '重置' } };
    view.can_edit = false;
    delete view.device_default;
    await reconnect('Reset');
    assert.equal(await loc('.center').textContent(), '重置');
    assert.equal(await loc('.hardware-title button').count(), 0);
    console.log(tag, 'PASS');
  } finally { await page.close(); }
}

(async () => {
  for (const engine of [chromium, webkit]) {
    const browser = await engine.launch(engine === chromium ?
      { args: ['--use-fake-device-for-media-stream', '--use-fake-ui-for-media-stream'] } : {});
    try {
      for (const mini of [false, true]) await check(browser, mini);
    } finally { await browser.close(); }
  }
})();
