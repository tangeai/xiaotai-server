const { chromium } = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { app, routePlayer } = require('./player-transport.cjs');

const wide = [1440, 600], tall = [390, 700];
const cases = [
  ['1280x720', wide],
  ['1280x720', wide, '16:9', 'cover'],
  ['1280x720', tall, '16:9', 'cover'],
  ['640x480', wide, '4:3', 'contain'],
  ['640x480', wide, '4:3', 'cover'],
  ['720x1280', tall, '9:16', 'contain'],
  ['720x1280', tall, '9:16', 'cover'],
  ['1280x720', tall, '16:9', 'contain', 90],
  ['1280x720', tall, '16:9', 'cover', 90],
  ['1280x720', tall, '16:9', 'cover', 270],
];

// Read the composited screenshot, including CSS scaling and cropping.
// The fixture has a white disk on mid-grey, distinct from the dark stage.
async function measure(png) {
  const bitmap = await createImageBitmap(new Blob([Uint8Array.from(atob(png), c => c.charCodeAt(0))]));
  const { width, height } = bitmap;
  const ctx = new OffscreenCanvas(width, height).getContext('2d');
  ctx.drawImage(bitmap, 0, 0);
  bitmap.close();
  const pixels = ctx.getImageData(0, 0, width, height).data;
  let left = width, right = -1, top = height, bottom = -1;
  for (let y = 0; y < height; y++) {
    for (let x = 0; x < width; x++) {
      if (pixels[(y * width + x) * 4] < 180) continue;
      left = Math.min(left, x);
      right = Math.max(right, x);
      top = Math.min(top, y);
      bottom = Math.max(bottom, y);
    }
  }
  const covered = [0, width - 1, width * (height - 1), width * height - 1].every(i =>
    pixels.slice(i * 4, i * 4 + 3).every(channel => channel > 60 && channel < 130));
  const w = right - left + 1, h = bottom - top + 1;
  return { w, h, ratio: w / h, covered, dx: left + right + 1 - width, dy: top + bottom + 1 - height };
}

async function check(browser, [size, [width, height], aspect_ratio, object_fit, camera_rotation = 0]) {
  const page = await browser.newPage({ viewport: { width, height: height + 300 } });
  try {
    await page.addInitScript(() => localStorage.setItem('token', 'browser-fixture'));
    await routePlayer(page.context(), { aspect_ratio, object_fit, camera_rotation });
    await page.goto(app + '/player?device_id=one');
    await page.waitForFunction(() => !!window.feed);
    // Set the available stage size without overriding its layout or its children.
    await page.addStyleTag({ content: `
      header, .player-heading { display:none }
      .player-layout { max-width:none; padding:0 }
      .player-card { flex:none; border-radius:0 }
      .player-stage { flex:0 0 ${height}px }
    ` });
    const stage = page.locator('.player-stage');
    const toolbar = page.locator('.player-toolbar');
    const bounds = await stage.boundingBox();
    assert.equal(bounds.width, width);
    assert.equal(bounds.height, height);
    const before = await toolbar.boundingBox();
    const frame = fs.readFileSync(path.join(__dirname, 'fixtures', size + '.h264'));
    await page.evaluate(data => window.feed(11, 66, Uint8Array.from(atob(data), c => c.charCodeAt(0))), frame.toString('base64'));
    await page.locator('.player-placeholder').waitFor({ state: 'hidden', timeout: 5000 });
    const name = [size, width, object_fit || 'default', camera_rotation].join('-');
    const png = await stage.screenshot({ path: path.resolve(__dirname, '../../output/playwright', name + '.png') });
    const pixels = await page.evaluate(measure, png.toString('base64'));
    const box = page.locator('.canvas-box');
    const rect = await box.boundingBox();
    const buffer = await page.locator('#canvas').evaluate(c => [c.width, c.height]);
    console.log('H264', name, buffer.join('x'), rect.width, rect.height, JSON.stringify(pixels));
    assert.ok(pixels.w > 0 && pixels.ratio >= 0.95 && pixels.ratio <= 1.05);
    assert.equal(await box.getAttribute('data-fit'), object_fit || 'contain');
    assert.deepEqual(await toolbar.boundingBox(), before);
    if (object_fit === 'cover') {
      assert.ok(pixels.covered && Math.abs(pixels.dx) <= 4 && Math.abs(pixels.dy) <= 4);
      const [w, h] = size.split('x').map(Number);
      const ratio = camera_rotation ? h / w : w / h;
      assert.ok(Math.abs(rect.width - Math.max(width, height * ratio)) < 0.1);
      assert.ok(Math.abs(rect.height - Math.max(height, width / ratio)) < 0.1);
    }
  } finally { await page.close(); }
}

async function mobileLayout(browser, embedded) {
  const page = await browser.newPage();
  try {
    await page.addInitScript(() => localStorage.setItem('token', 'browser-fixture'));
    await page.route('https://res.wx.qq.com/**', route => route.abort());
    await routePlayer(page.context(), { object_fit: 'cover' });
    await page.goto(app + '/player?device_id=one' + (embedded ? '&source=miniprogram#mini_token=fixture' : ''));
    await page.waitForFunction(() => !!window.feed);
    assert.equal(await page.locator('header').count(), embedded ? 0 : 1);
    for (const [width, height] of [[390, 840], [840, 390]]) {
      await page.setViewportSize({ width, height });
      const stage = await page.locator('.player-stage').boundingBox();
      const toolbar = await page.locator('.player-toolbar').boundingBox();
      const label = await page.locator('.player-placeholder').boundingBox();
      const x = stage.x + stage.width / 2, y = stage.y + stage.height / 2;
      assert.ok(Math.abs(label.x + label.width / 2 - x) < 1 && Math.abs(label.y + label.height / 2 - y) < 1);
      assert.ok(await page.evaluate(([x, y]) => document.elementFromPoint(x, y).matches('.player-placeholder'), [x, y]));
      assert.ok(toolbar.x + toolbar.width <= width && toolbar.y + toolbar.height <= height);
      assert.ok(width > height ? toolbar.x >= stage.x + stage.width : toolbar.y >= stage.y + stage.height);
      const box = page.locator('.canvas-box');
      await box.evaluate(node => node.dataset.fit = 'fill');
      assert.deepEqual(await page.locator('.player-toolbar').boundingBox(), toolbar);
      await box.evaluate(node => node.dataset.fit = 'cover');
    }
  } finally { await page.close(); }
}

(async () => {
  const browser = await chromium.launch({ args: ['--no-sandbox'] });
  try {
    for (const embedded of [false, true]) await mobileLayout(browser, embedded);
    for (const scenario of cases) await check(browser, scenario);
  } finally { await browser.close(); }
})();
