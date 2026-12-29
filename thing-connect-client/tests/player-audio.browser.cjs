const { webkit, chromium, devices } = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const assert = require('node:assert/strict');
const { app, routePlayer } = require('./player-transport.cjs');

function observe(apple) {
  localStorage.setItem('token', 'fixture');
  if (apple) {
    Object.defineProperty(navigator, 'platform', { value: 'iPhone' });
    document.ontouchend = null;
  }
  const events = window.events = [];
  const outputs = window.outputs = [];
  window.observeOutput = name => events.push([name, window.event?.type, window.event?.eventPhase]);
  window.addEventListener('touchend', () => {
    const output = outputs.at(-1);
    if (output) output.beforeRelease = output.ctx.state;
  }, true);
  const listen = window.addEventListener;
  window.addEventListener = function (type, handler, options) {
    if (options?.capture && options.passive && ['touchend', 'click'].includes(type)) {
      window.observeOutput('register-' + type);
    }
    return listen.call(this, type, handler, options);
  };
  const play = HTMLMediaElement.prototype.play;
  HTMLMediaElement.prototype.play = function () {
    if (this.loop && this.src.startsWith('data:audio/mpeg')) window.observeOutput('play');
    return play.call(this);
  };
  // The WASM renderer can open an auxiliary SDL context. Identify playback
  // by the output gain connected to the hardware destination.
  const contexts = window.contexts = [];
  window.AudioContext = class extends AudioContext {
    constructor(...args) {
      super(...args);
      contexts.push(this);
      this.createdBy = window.event?.type;
      const worklet = this.audioWorklet;
      const add = worklet.addModule.bind(worklet);
      worklet.addModule = (...args) => {
        window.observeOutput('worklet');
        return add(...args);
      };
    }
    resume() {
      if (outputs.some(o => o.ctx === this)) window.observeOutput('resume-' + this.state);
      return super.resume();
    }
  };
  const connect = AudioNode.prototype.connect;
  AudioNode.prototype.connect = function (target, ...args) {
    if (target === this.context.destination && this instanceof GainNode) {
      const ctx = this.context;
      const analyser = ctx.createAnalyser();
      connect.call(this, analyser);
      const samples = new Float32Array(analyser.fftSize);
      const output = { ctx, signs: new Set(), peak: 0, initial: ctx.state };
      outputs.push(output);
      setInterval(() => {
        analyser.getFloatTimeDomainData(samples);
        const mean = samples.reduce((a, b) => a + b, 0) / samples.length;
        if (ctx.state === 'running' && Math.abs(mean) > 0.05) output.signs.add(Math.sign(mean));
        for (const value of samples) output.peak = Math.max(output.peak, Math.abs(value));
      }, 20);
    }
    return connect.call(this, target, ...args);
  };
}

async function stream(page, audioOnly) {
  await page.waitForFunction(() => !!window.feed);
  await page.evaluate(audioOnly => {
    if (!audioOnly) {
      const canvas = document.createElement('canvas');
      const jpeg = Uint8Array.from(atob(canvas.toDataURL('image/jpeg').split(',')[1]), c => c.charCodeAt(0));
      window.feed(11, 65, jpeg);
    }
    // G.711 A-law, mono 8 kHz, 320 samples per 40 ms frame.
    let n = 0;
    window.framesTimer = setInterval(() => window.feed(10, 2,
      new Uint8Array(320).fill(n++ % 50 < 25 ? 0x2a : 0xaa)), 40);
  }, audioOnly);
  await page.locator('.sound-toggle:enabled').waitFor();
}

async function check(browser, apple, audioOnly, mini, cancel = false) {
  const page = await browser.newPage(apple ? devices['iPhone 13'] : devices['Pixel 7']);
  page.setDefaultTimeout(10000);
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  try {
    await page.addInitScript(observe, apple);
    // The shipping SDK fetches its reporting configuration even with a
    // simulated transport. Keep WebKit's pageerror check independent of DNS.
    await page.route(url => /^https?:$/.test(url.protocol) && url.origin !== app, route => {
      const request = route.request();
      if (request.method() === 'GET' && request.url() === 'https://stats-sdk.tange365.com/v2/stats/report/config') {
        return route.fulfill({ json: {}, headers: { 'Access-Control-Allow-Origin': app } });
      }
      errors.push(`Unexpected external request: ${request.method()} ${new URL(request.url()).origin}`);
      return route.abort();
    });
    await routePlayer(page.context(), audioOnly ? { up_video_mt: [] } : {});
    await page.route('https://res.wx.qq.com/**', route => route.abort());
    await page.goto(app + '/player?device_id=one' + (mini ? '&source=miniprogram#mini_token=fixture' : ''));
    const button = page.locator('.sound-toggle');
    for (let i = 0; i < (apple && !audioOnly ? 2 : 1); i++) {
      await stream(page, audioOnly);
      if (!i) {
        await page.locator('[aria-expanded]').tap();
        await page.locator('[data-control=dpad_up]').tap({ position: { x: 90, y: 20 } });
        await page.waitForFunction(() => window.commands.some(c => c.control === 'dpad_up'));
        await page.locator('[data-control=k3]').press('Enter');
        await page.waitForFunction(() => window.commands.some(c => c.control === 'k3'));
      }
      await page.locator('.player-stage').tap();
      assert.equal(await page.evaluate(() => window.outputs.length), i);
      if (!i) assert.deepEqual(await page.evaluate(() => window.events), []);
      await page.evaluate(() => { window.events.length = 0; });
      if (cancel) {
        const box = await button.boundingBox();
        await page.mouse.move(box.x + 10, box.y + 10);
        await page.mouse.down();
        await page.mouse.move(10, 10);
        await page.mouse.up();
        await page.waitForTimeout(1200);
        assert.equal(await button.getAttribute('aria-pressed'), 'false');
        assert.equal(await page.evaluate(() => window.outputs[0].peak), 0);
        // Once a gesture has reached the SDK it can resume from statechange,
        // even before another tap. Exercise this separately from natural taps.
        await page.waitForFunction(() => window.outputs[0].ctx.state === 'running');
        await page.evaluate(() => window.outputs[0].ctx.suspend());
        await page.waitForFunction(() => window.events.some(([n, type]) =>
          n === 'resume-suspended' && type === 'statechange') && window.outputs[0].ctx.state === 'running');
        assert.equal(await page.evaluate(() => window.outputs[0].peak), 0);
      }
      await button.tap();
      await page.locator('.sound-toggle.listening').waitFor();
      const events = await page.evaluate(() => window.events);
      const names = events.map(([name]) => name);
      assert.deepEqual(names.filter(n => ['attach', 'detach'].includes(n)),
        apple ? ['attach', 'detach', 'attach'] : ['attach']);
      if (apple) {
        for (const name of ['attach', 'register-touchend', 'register-click', 'worklet', 'detach']) {
          assert.equal(events.find(e => e[0] === name)?.[1], 'pointerdown', name);
          assert.ok(names.indexOf(name) <= names.indexOf('detach'));
        }
        if (!cancel) {
          assert.ok(events.some(([n, type, phase]) => n === 'play' && type === 'touchend' && phase === 1));
          if (await page.evaluate(i => window.outputs[i].beforeRelease === 'suspended', i)) {
            assert.ok(events.some(([n, type, phase]) => n === 'resume-suspended' && type === 'touchend' && phase === 1));
          }
        }
      } else {
        assert.ok(!names.some(n => n.startsWith('register-') || n === 'play'));
      }
      assert.equal(events.findLast(e => e[0] === 'attach')[1], 'click');
      await page.waitForFunction(i => window.outputs[i]?.signs.size === 2, i);
      assert.equal(await page.evaluate(() => window.outputs.length), i + 1);
      assert.equal(await page.evaluate(i => window.outputs[i].ctx.createdBy, i), apple ? 'pointerdown' : 'click');
      console.log({ mini, apple, audioOnly, cancel, i, events, ...await page.evaluate(i => ({
        contexts: window.contexts.length, initial: window.outputs[i].initial, signs: [...window.outputs[i].signs],
      }), i) });
      await button.tap();
      await page.evaluate(() => {
        clearInterval(window.framesTimer);
        window.feed = undefined;
        window.remoteClose();
      });
      await page.locator('.sound-toggle:disabled[aria-pressed=false]').waitFor();
      if (audioOnly) assert.equal(await page.locator('.frozen').count(), 0);
      if (i === 0 && apple && !audioOnly) await page.getByRole('button', { name: '重新连接' }).tap();
    }
    assert.deepEqual(errors, []);
  } catch (error) {
    console.error(errors, await page.evaluate(() => [window.events, window.contexts.length, window.outputs.map(o =>
      [o.ctx.createdBy, o.ctx.state, o.peak, [...o.signs]])]));
    throw error;
  } finally { await page.close(); }
}

(async () => {
  const safari = await webkit.launch();
  try {
    for (const mini of [false, true]) {
      await check(safari, true, false, mini);
      await check(safari, true, true, mini);
      await check(safari, true, true, mini, true);
    }
  } finally { await safari.close(); }
  const chrome = await chromium.launch({ args: ['--no-sandbox'] });
  try { for (const mini of [false, true]) await check(chrome, false, false, mini); }
  finally { await chrome.close(); }
})().catch(error => { console.error(error); process.exitCode = 1; });
