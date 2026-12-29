const assert = require('node:assert/strict');
const path = require('node:path');
const { chromium, webkit } = require('playwright');
const { defaults } = require('../player/controls.ts');
const { app, routePlayer } = require('./player-transport.cjs');
const output = path.resolve(__dirname, '../../output/playwright/player-256');

async function swipe(page, cdp, selector) {
  await page.evaluate(() => scrollTo(0, 0));
  await page.waitForFunction(() => scrollY === 0);
  const box = await page.locator(selector).boundingBox();
  const x = selector === '.hardware' ? 3 : box.x + box.width / 2;
  const y = Math.min(550, box.y + box.height / 2);
  assert.ok(await page.evaluate(({ x, y, selector }) =>
    !!document.elementFromPoint(x, y)?.closest(selector), { x, y, selector }));
  const touch = (type, touchPoints) => cdp.send('Input.dispatchTouchEvent', { type, touchPoints });
  await touch('touchStart', [{ x, y }]);
  for (let i = 1; i <= 10; i++) {
    await touch('touchMove', [{ x, y: y - i * 21 }]);
    await page.waitForTimeout(20);
  }
  await touch('touchEnd', []);
  await page.waitForFunction(() => scrollY > 0);
  await page.waitForTimeout(200);
  assert.deepEqual(await page.evaluate(() => window.commands), []);
  console.log(selector, await page.evaluate(() => scrollY));
}

async function check(browser, mini, mode) {
  const engine = browser.browserType().name();
  const id = [engine, mini ? 'mini' : 'h5', mode].join('-');
  const page = await browser.newPage({ hasTouch: true, viewport: { width: 320, height: 568 } });
  page.setDefaultTimeout(10000);
  const loc = selector => page.locator(selector);
  const tap = selector => loc(selector).tap();
  const view = { can_edit: true, effective: defaults, device_default: defaults };
  const lang = mode === 'scroll' ? 'zh-CN' : 'en';
  try {
    await routePlayer(page.context(), { up_video_mt: [] }, { player_controls: view }, lang);
    await page.route(app + '/devices', route => route.fulfill({ body: 'Devices', contentType: 'text/html' }));
    if (mode === 'timeout') await page.clock.install();
    await page.addInitScript(({ engine, mode }) => {
      localStorage.token = 'fixture';
      window.wx = { miniProgram: { navigateBack() { location.replace('/devices'); } } };
      window.packets = [];
      if (engine === 'webkit') {
        // Test the production adapter and UI with a synthetic WebKit audio source.
        window.testAudioInput = {
          setOptions() {}, attach() {}, detach() {},
          async start() { await navigator.mediaDevices.getUserMedia({ audio: true }); },
          stop() { window.track?.stop(); },
        };
      }
      const devices = navigator.mediaDevices;
      const get = devices.getUserMedia.bind(devices);
      devices.getUserMedia = async options => {
        if (['cancel', 'timeout'].includes(mode)) await new Promise(resolve => { window.grant = resolve; });
        const stream = engine === 'webkit'
          ? new AudioContext().createMediaStreamDestination().stream : await get(options);
        window.track = stream.getAudioTracks()[0];
        return stream;
      };
      window.attempts = 0;
      window.holdStop = async stop => {
        window.attempts++;
        if (['cancel', 'timeout'].includes(mode)) return stop();
        window.cleanup = stop;
        if (mode === 'noop') return;
        if (mode === 'pending' && window.attempts === 1)
          await new Promise(resolve => { window.resume = resolve; });
        throw Error('fixture stop');
      };
    }, { engine, mode });
    await page.goto(app + '/player?device_id=one' + (mini ? '&source=miniprogram&lang=' + lang + '#mini_token=f' : ''));
    await page.waitForFunction(() => !!window.feed);
    await page.evaluate(() => window.feed(10, 2, new Uint8Array(320)));
    await tap('[aria-expanded]');
    await tap('.talk:enabled');
    await tap('.consent .primary');
    if (['cancel', 'timeout'].includes(mode)) await page.waitForFunction(() => !!window.grant);
    else {
      await loc('#on-air').waitFor();
      if (engine === 'chromium') await page.waitForFunction(() => window.packets.length > 3);
    }
    assert.ok(await loc('.connection').evaluate(el => el.getBoundingClientRect().right <=
      document.querySelector('.player-stage .talk-stop').getBoundingClientRect().left));
    const drawer = mode !== 'scroll';
    if (drawer) {
      await tap('.hardware-card > .hardware-title button');
      assert.ok(await loc('.drawer .hardware-title').first().evaluate(el =>
        el.scrollWidth <= el.clientWidth && el.lastElementChild.getBoundingClientRect().right <= innerWidth));
    }
    if (mode === 'timeout') await page.clock.fastForward(31000);
    else await tap((drawer ? '.drawer' : '.player-stage') + ' .talk-stop');
    const warning = loc(drawer ? '.drawer .mic-recovery' : '.mic-recovery');
    const exit = warning.locator('button');
    const packets = await page.evaluate(() => window.packets.length);
    if (mode === 'timeout') {
      await warning.getByText(/timed out\. Respond/).waitFor();
      await exit.tap();
      await page.waitForURL(app + '/devices');
      return;
    }
    if (mode === 'cancel') {
      await warning.getByText(/cancelled\. Respond/).waitFor();
      await page.waitForTimeout(5200);
      assert.match(await warning.textContent(), /cancelled\. Respond/);
      assert.ok(await exit.isVisible());
      await page.evaluate(() => window.grant());
      await loc('.talk:enabled').waitFor();
      assert.deepEqual(await page.evaluate(() => [window.track.readyState, window.attempts,
        window.packets.length, window.inputCalls.includes('attach')]), ['ended', 2, 0, false]);
      return;
    }
    if (mode === 'pending') {
      await warning.getByText(/unconfirmed\. Exit/).waitFor();
      assert.equal(await page.evaluate(() => window.attempts), 1);
      await page.evaluate(() => window.resume());
    }
    await warning.getByText(drawer ? /locked\. Exit/ : /锁定。请退出/).waitFor();
    assert.equal(await loc('#on-air,.talk-stop').count(), 0);
    assert.ok(await loc('.talk').isDisabled());
    // DOM events exercise drift within the same button. Only CDP below drives native panning.
    if (mode === 'scroll') {
      const cdp = await page.context().newCDPSession(page);
      await loc('[data-control=k4]').evaluate(el => {
        const { x, y } = el.getBoundingClientRect();
        for (const [type, dy] of [['pointerdown', 10], ['pointermove', 25], ['pointerup', 10]]) {
          el.dispatchEvent(new PointerEvent(type, {
            bubbles: true, pointerId: 72, pointerType: 'touch', clientX: x + 10, clientY: y + dy,
          }));
        }
      });
      assert.deepEqual(await page.evaluate(() => window.commands), []);
      for (const selector of ['.hardware', '[data-control=k4]', '.mic-recovery span'])
        await swipe(page, cdp, selector);
      for (const key of ['k1', 'k2', 'k3']) {
        const selector = '[data-control=' + key + ']';
        assert.ok(await loc(selector).evaluate(el => el.getBoundingClientRect().bottom <= innerHeight + 1));
        await tap(selector);
      }
      assert.deepEqual(await page.evaluate(() => window.commands.map(c => c.control)), ['k1', 'k2', 'k3']);
    }
    assert.ok(await exit.evaluate(el => {
      const b = el.getBoundingClientRect();
      return b.top >= 0 && b.bottom <= innerHeight && document.elementFromPoint(b.x+b.width/2,b.y+b.height/2) === el;
    }));
    await page.screenshot({ path: path.join(output, id + '.png') });
    const calls = mode === 'noop' ? ['detach', 'stop'] : ['detach', 'stop', 'stop'];
    assert.deepEqual(await page.evaluate(() => [window.track.readyState, window.inputCalls, window.packets.length]),
      ['live', ['setOptions', 'start', 'attach', ...calls], packets]);
    await page.evaluate(() => window.cleanup());
    assert.ok(await loc('.talk').isDisabled());
    await exit.tap();
    await page.waitForURL(app + '/devices');
  } finally { await page.close(); }
}

(async () => {
  for (const engine of [chromium, webkit]) {
    const browser = await engine.launch(engine === chromium ?
      { args: ['--use-fake-device-for-media-stream', '--use-fake-ui-for-media-stream'] } : {});
    try {
      for (const mode of ['failed', 'pending', 'cancel', 'timeout', 'noop', ...(engine === chromium ? ['scroll'] : [])]) {
        console.log(engine.name(), mode);
        await Promise.all([false, true].map(mini => check(browser, mini, mode)));
      }
    } finally { await browser.close(); }
  }
})();
