const { chromium } = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const assert = require('node:assert/strict');
const { app, routePlayer } = require('./player-transport.cjs');

async function viewer(page, ordinal) {
  if (process.env.VERBOSE_PLAYER_TEST) {
    page.on('console', event => console.log(ordinal, event.text().slice(0, 160)));
    page.on('pageerror', error => console.log(ordinal, error.message));
  }
  await page.goto(app + '/player?device_id=one');
  await page.waitForFunction(() => !!window.feed);
  const status = page.getByRole('status');
  assert.doesNotMatch(await status.textContent(), /^已连接/);
  for (let frame = 0; frame < 2; ++frame) {
    await page.evaluate(async ({ ordinal, frame }) => {
      const canvas = document.createElement('canvas');
      canvas.width = 32; canvas.height = 24;
      const context = canvas.getContext('2d');
      context.fillStyle = `rgb(${ordinal * 45}, ${80 * (frame + 1)}, 100)`;
      context.fillRect(0, 0, 32, 24);
      const jpeg = Uint8Array.from(atob(canvas.toDataURL('image/jpeg').split(',')[1]), c => c.charCodeAt(0));
      // Feed a continuous stream through the SDK jitter buffer.
      for (let i = 0; i < 10; i++) {
        window.feed(11, 65, jpeg);
        await new Promise(resolve => setTimeout(resolve, 40));
      }
    }, { ordinal, frame });
    // Check the displayed frame independently of the SDK's rendering backend.
    const stage = page.locator('.canvas-box');
    const deadline = Date.now() + 5000;
    const expected = [ordinal * 45, 80 * (frame + 1), 100];
    do {
      const pixel = await page.evaluate(async png => {
        const bitmap = await createImageBitmap(new Blob([Uint8Array.from(atob(png), c => c.charCodeAt(0))]));
        const ctx = new OffscreenCanvas(1, 1).getContext('2d');
        ctx.drawImage(bitmap, -(bitmap.width >> 1), -(bitmap.height >> 1));
        bitmap.close();
        return Array.from(ctx.getImageData(0, 0, 1, 1).data);
      }, (await stage.screenshot()).toString('base64'));
      if (expected.every((value, i) => Math.abs(pixel[i] - value) < 24)) break;
      assert.ok(Date.now() < deadline, `viewer ${ordinal}: expected ${expected}, saw ${pixel}`);
    } while (true);
  }
  assert.match(await status.textContent(), /^已连接/);
  await page.getByRole('button', { name: /开启声音/ }).click();
  await page.getByRole('button', { name: /关闭声音/, pressed: true }).waitFor();
  // Each polarity must last longer than the playback buffer.
  for (const [encoded, polarity] of [[0x2a, -1], [0xaa, 1]]) {
    await page.evaluate(async value => {
      for (let count = 0; count < 50; ++count) {
        window.feed(10, 0x8a, new Uint8Array(160).fill(value));
        await new Promise(resolve => setTimeout(resolve, 20));
      }
    }, encoded);
    await page.waitForFunction(sign => window.sound.has(sign), polarity);
  }
  console.log(`viewer ${ordinal}: 2 distinct rendered colours and both decoded audio polarities on a running clock`);
}

// Synthetic 32x32 baseline JPEG, 4:2:2, grey above red. A solid colour hides chroma row errors.
async function checkJpeg422(page, codec, listening) {
  const jpeg = '/9j/4AAQSkZJRgABAQAAAQABAAD/2wBDAAQCAwMDAgQDAwMEBAQEBQkGBQUFBQsICAYJDQsNDQ0LDAwOEBQRDg8TDwwMEhgSExUWFxcXDhEZGxkWGhQWFxb/2wBDAQQEBAUFBQoGBgoWDwwPFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhb/wAARCAAgACADASEAAhEBAxEB/8QAFgABAQEAAAAAAAAAAAAAAAAAAAMH/8QAFBABAAAAAAAAAAAAAAAAAAAAAP/EABYBAQEBAAAAAAAAAAAAAAAAAAAHCP/EABQRAQAAAAAAAAAAAAAAAAAAAAD/2gAMAwEAAhEDEQA/AJgAAAAMpE7a8AAAAf/Z';
  await page.evaluate(({ data, codec }) => window.feed(11, codec, Uint8Array.from(atob(data), c => c.charCodeAt(0))), { data: jpeg, codec });
  await page.waitForFunction(expected => document.querySelector('[role=status]').textContent === '已连接' &&
    document.querySelector('.sound-toggle').getAttribute('aria-pressed') === String(expected) &&
    !document.querySelector('.sound-toggle').disabled, listening);
  const stage = page.locator('.canvas-box');
  const deadline = Date.now() + 5000;
  do {
    const ok = await page.evaluate(async png => {
      const bitmap = await createImageBitmap(new Blob([Uint8Array.from(atob(png), c => c.charCodeAt(0))]));
      const ctx = new OffscreenCanvas(1, 2).getContext('2d');
      ctx.drawImage(bitmap, 0, 0, 1, 2);
      bitmap.close();
      const [r, g, b, , red, green, blue] = ctx.getImageData(0, 0, 1, 2).data;
      return r > 90 && Math.abs(r - g) < 10 && Math.abs(r - b) < 10 && red > 155 && green < 70 && blue < 70;
    }, (await stage.screenshot()).toString('base64'));
    if (ok) return;
  } while (Date.now() < deadline);
  assert.fail(`4:2:2 JPEG (codec ${codec}) must show a grey top half and a red bottom half`);
}

(async () => {
  const browser = await chromium.launch({ args: ['--no-sandbox'] });
  try {
    const context = await browser.newContext();
    await context.addInitScript(() => {
      localStorage.setItem('token', 'browser-fixture');
      window.sound = new Set();
      // Observe actual playback with either AudioWorklet or AudioBufferSourceNode.
      const connect = AudioNode.prototype.connect;
      AudioNode.prototype.connect = function (target, ...args) {
        if (target === this.context.destination && this instanceof GainNode) {
          const analyser = this.context.createAnalyser();
          connect.call(this, analyser);
          const samples = new Float32Array(analyser.fftSize);
          const timer = setInterval(() => {
            analyser.getFloatTimeDomainData(samples);
            const mean = samples.reduce((sum, sample) => sum + sample, 0) / samples.length;
            if (this.context.state === 'running' && Math.abs(mean) > 0.05) window.sound.add(Math.sign(mean));
            if (window.sound.size === 2 || this.context.state === 'closed') clearInterval(timer);
          }, 20);
        }
        return connect.call(this, target, ...args);
      };
    });
    await routePlayer(context);
    const viewers = await Promise.all(Array.from({ length: 4 }, () => context.newPage()));
    await Promise.all(viewers.map((page, index) => viewer(page, index + 1)));
    await viewer(viewers[3], 4);
    // Check both a first-frame JPEG and a 4:2:0 to 4:2:2 transition.
    await viewers[3].reload();
    await viewers[3].waitForFunction(() => !!window.feed);
    await Promise.all([checkJpeg422(viewers[3], 65, false), checkJpeg422(viewers[2], 79, true)]);
    await Promise.all(viewers.map(page => page.evaluate(() => window.remoteClose())));
    await Promise.all(viewers.map(page => page.getByRole('button', { name: '重新连接' }).waitFor()));
    await Promise.all(viewers.slice(2).map(page => page.waitForFunction(() =>
      document.querySelector('.frozen img')?.naturalWidth === 32)));
  } finally { await browser.close(); }
})().catch(error => { console.error(error); process.exitCode = 1; });
