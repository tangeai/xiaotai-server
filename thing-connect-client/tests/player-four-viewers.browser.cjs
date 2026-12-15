const { chromium } = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');

const root = path.resolve(__dirname, '..');
const app = 'https://player.test';
// Run the shipping decoder, renderer and Web Audio output. The fixture replaces
// credentials and transport only, so it can deliberately omit frames on denial.
const transportFixture = `
  import * as sdk from './shipping-tirtc.es.min.js';
  export * from './shipping-tirtc.es.min.js';
  export function TiRtcConn() {
    const connection = new sdk.TiRtcConn();
    const channel = () => ({ readyState: 'open', send() {} });
    const cmdChannel = channel(), audioChannel = channel(), videoChannel = channel();
    connection.connect = async () => {
      connection.cmdChannel = cmdChannel;
      connection.audioChannel = audioChannel;
      connection.mountDataChannelsMessage({
        cmdChannel, audioChannel, videoChannel,
        cardRecordingAudioChannel: {}, cardRecordingVideoChannel: {},
      });
      connection.peerConnectionManager = { disconnect() {} };
      window.feed = (stream, codec, payload) => {
        const packet = new Uint8Array(12 + payload.length);
        packet.set([stream, codec, codec === 65 ? 1 : 0, 0]);
        const header = new DataView(packet.buffer);
        header.setUint32(4, performance.now());
        header.setUint32(8, payload.length);
        packet.set(payload, 12);
        (stream === 11 ? videoChannel : audioChannel).onmessage({ data: packet.buffer });
      };
      window.remoteClose = () => connection.emit('connectionStateChange', { state: 'disconnected' });
    };
    return connection;
  }
`;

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
    await page.evaluate(({ ordinal, frame }) => {
      const canvas = document.createElement('canvas');
      canvas.width = 32; canvas.height = 24;
      const context = canvas.getContext('2d');
      context.fillStyle = `rgb(${ordinal * 45}, ${80 * (frame + 1)}, 100)`;
      context.fillRect(0, 0, 32, 24);
      window.feed(11, 65, Uint8Array.from(atob(canvas.toDataURL('image/jpeg').split(',')[1]), c => c.charCodeAt(0)));
    }, { ordinal, frame });
    await page.waitForFunction(expected => window.rendered >= expected, frame + 1);
  }
  assert.match(await status.textContent(), /^已连接/);
  await page.getByRole('button', { name: '开启声音' }).click();
  for (const [encoded, polarity] of [[0x2a, -1], [0xaa, 1]]) {
    await page.evaluate(async value => {
      for (let count = 0; count < 10; ++count) {
        window.feed(10, 0x8a, new Uint8Array(160).fill(value));
        await new Promise(resolve => setTimeout(resolve, 20));
      }
    }, encoded);
    await page.waitForFunction(sign => window.sound.some(block => block.sign === sign && block.state === 'running'), polarity);
  }
  console.log(`viewer ${ordinal}: 2 rendered video frames and both decoded audio polarities on a running clock`);
}

// Synthetic 32x32 baseline JPEG, 4:2:2, grey above red. A solid colour hides chroma row errors.
async function checkJpeg422(page, codec) {
  const jpeg = '/9j/4AAQSkZJRgABAQAAAQABAAD/2wBDAAQCAwMDAgQDAwMEBAQEBQkGBQUFBQsICAYJDQsNDQ0LDAwOEBQRDg8TDwwMEhgSExUWFxcXDhEZGxkWGhQWFxb/2wBDAQQEBAUFBQoGBgoWDwwPFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhb/wAARCAAgACADASEAAhEBAxEB/8QAFgABAQEAAAAAAAAAAAAAAAAAAAMH/8QAFBABAAAAAAAAAAAAAAAAAAAAAP/EABYBAQEBAAAAAAAAAAAAAAAAAAAHCP/EABQRAQAAAAAAAAAAAAAAAAAAAAD/2gAMAwEAAhEDEQA/AJgAAAAMpE7a8AAAAf/Z';
  await page.evaluate(({ data, codec }) => window.feed(11, codec, Uint8Array.from(atob(data), c => c.charCodeAt(0))), { data: jpeg, codec });
  await page.waitForFunction(() => document.querySelector('[role=status]').textContent.startsWith('已连接'));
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
      window.sound = [];
      window.rendered = 0;
      const Worker = window.Worker;
      window.Worker = class extends Worker {
        constructor(...args) {
          super(...args);
          this.addEventListener('message', event => {
            if (event.data?.cmd === 'render-video-frame') ++window.rendered;
          });
        }
      };
      const start = AudioBufferSourceNode.prototype.start;
      AudioBufferSourceNode.prototype.start = function (...args) {
        if (this.buffer?.sampleRate === 8000) {
          const audio = this.buffer.getChannelData(0);
          window.sound.push({ sign: Math.sign(audio.reduce((sum, sample) => sum + sample, 0)), state: this.context.state });
        }
        return start.apply(this, args);
      };
    });
    await context.route(app + '/**', route => {
      const url = new URL(route.request().url());
      switch (url.pathname) {
        case '/v1/config/language.js': return route.fulfill({ contentType: 'text/javascript', body:
          'window.WebLanguageConfig={default:"zh-CN"};' +
          fs.readFileSync(path.join(root, '../thing-connect/internal/webui/runtime.js'), 'utf8') });
        case '/v1/user/device/watch': return route.fulfill({ json: { code: 200, data: { app_id: 'app', token: 'rtc' } } });
        case '/static/js/mini-program-page.js': return route.fulfill({ path: path.join(root, 'src/assets/web/js/mini-program-page.js') });
        case '/static/js/tirtc.es.min.js': return route.fulfill({ contentType: 'text/javascript', body: transportFixture });
        case '/static/js/shipping-tirtc.es.min.js': return route.fulfill({ path: path.join(root, 'player/sdk/tirtc.es.min.js') });
        case '/static/js/librender.wasm': return route.fulfill({ path: path.join(root, 'player/sdk/librender.wasm') });
        case '/static/js/plugin.wasm': return route.fulfill({ path: path.join(root, 'player/sdk/plugin.wasm') });
        case '/player': return route.fulfill({ path: path.join(root, 'dist/player/index.html') });
        default:
          if (url.pathname.startsWith('/static/player/')) return route.fulfill({
            path: path.join(root, 'dist/player', url.pathname.slice('/static/player/'.length)),
          });
          return route.abort();
      }
    });
    const viewers = await Promise.all(Array.from({ length: 4 }, () => context.newPage()));
    await Promise.all(viewers.map((page, index) => viewer(page, index + 1)));
    await viewer(viewers[3], 4);
    // Check both a first-frame JPEG and a 4:2:0 to 4:2:2 transition.
    await viewers[3].reload();
    await viewers[3].waitForFunction(() => !!window.feed);
    await Promise.all([checkJpeg422(viewers[3], 65), checkJpeg422(viewers[2], 79)]);
    await Promise.all(viewers.map(page => page.evaluate(() => window.remoteClose())));
    await Promise.all(viewers.map(page => page.getByRole('button', { name: '重新连接' }).waitFor()));
  } finally { await browser.close(); }
})().catch(error => { console.error(error); process.exitCode = 1; });
