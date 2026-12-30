const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require('playwright');
const { defaults } = require('../player/controls.ts');
const { app, routePlayer } = require('./player-transport.cjs');

const output = path.resolve(__dirname, '../../output/playwright/player-redesign');
const runtime = fs.readFileSync(path.resolve(__dirname, '../../thing-connect/internal/webui/runtime.js'), 'utf8');
const frame = fs.readFileSync(path.join(__dirname, 'fixtures/1280x720.h264')).toString('base64');
const report = [];

// Short landscape pages and drawer fields are scrollable. Bring each item into
// the viewport before testing both axes. Include text nodes with inline parents.
function geometry() {
  const modal = document.querySelector('.control-confirm[open]') || document.querySelector('dialog[open]');
  const root = modal || document.querySelector('main');
  const issues = [];
  const rect = el => el.getBoundingClientRect();
  const within = (r, p) => r.left >= p.left - 1 && r.top >= p.top - 1 &&
    r.right <= p.right + 1 && r.bottom <= p.bottom + 1;
  const viewport = { left: 0, top: 0, right: innerWidth, bottom: innerHeight };
  const scroll = scrollY;
  const fields = modal?.querySelector('.fields');
  let checked = 0;
  for (const el of root.querySelectorAll('*')) {
    if (!el.matches('button,.connection,.control-toast,.notice') &&
        ![...el.childNodes].some(n => n.nodeType === Node.TEXT_NODE && n.textContent.trim())) continue;
    if (!el.getClientRects().length || !el.checkVisibility({ checkOpacity: true })) continue;
    const name = el.className || el.textContent.trim().slice(0, 32);
    if (!within(rect(el), viewport) || fields?.contains(el)) el.scrollIntoView({ block: 'nearest' });
    const r = rect(el);
    if (el.scrollWidth > el.clientWidth + 1 || el.scrollHeight > el.clientHeight + 1)
      issues.push([name, 'scroll', el.scrollWidth, el.clientWidth, el.scrollHeight, el.clientHeight]);
    if (!within(r, viewport) || !within(r, rect(el.parentElement))) issues.push([name, 'bounds', r.toJSON()]);
    for (const child of el.children) {
      if (child.getClientRects().length && !within(rect(child), r)) issues.push([name, child.tagName]);
    }
    checked++;
  }
  if (fields) fields.scrollTop = 0;
  const stage = root.querySelector('.player-stage');
  if (stage && getComputedStyle(stage).backgroundColor !== 'rgb(16, 25, 23)') issues.push(['stage background']);
  const left = root.querySelector('.connection');
  const right = root.querySelector('.talk-stop');
  if (left && right) {
    const a = rect(left), b = rect(right);
    if (a.right > b.left || a.top !== b.top || a.height !== 44 || b.height !== 44)
      issues.push(['pills', a.toJSON(), b.toJSON()]);
    left.scrollIntoView({ block: 'center' });
    for (const pill of [left, right]) {
      const box = rect(pill);
      for (const y of [box.top + 1, box.bottom - 1]) {
        if (!pill.contains(document.elementFromPoint(box.x + box.width / 2, y))) issues.push(['pill hit', pill.className, y]);
      }
    }
  }
  scrollTo(0, scroll);
  if (document.documentElement.scrollWidth > innerWidth) issues.push(['page']);
  return { checked, issues };
}

async function check(browser, width, height, language, mini, preset) {
  const id = [width + 'x' + height, language, mini ? 'mini' : 'h5', preset].join('-');
  const page = await browser.newPage({ viewport: { width, height }, hasTouch: true });
  page.setDefaultTimeout(7000);
  const loc = selector => page.locator(selector);
  const tap = selector => loc(selector).tap();
  const shot = async phase => {
    await page.evaluate(async () => { await document.fonts.ready; await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))); });
    const result = await page.evaluate(geometry);
    const file = id + '-' + phase + '.png';
    await page.screenshot({ path: path.join(output, file) });
    assert.deepEqual(result.issues, [], file + ' ' + JSON.stringify(result.issues));
    assert.ok(result.checked > 0);
    report.push({ file, ...result });
  };
  const effective = structuredClone(defaults);
  const wide = preset === 'wide';
  if (preset !== 'normal') {
    effective.center.label = wide ? 'WWWW' : '一键回中';
    for (const key of effective.keys) key.label = wide ? 'WWWWWW' : '客厅照明开启';
  }
  const device_name = wide ? 'W'.repeat(13) : preset === 'long' ? '一二三四五六七八九十客厅头' : 'Living Room';
  const data = { device_name, player_controls: { effective, device_default: defaults, can_edit: true } };
  const url = app + '/player?device_id=one' + (mini ? '&source=miniprogram&lang=' + language + '#mini_token=fixture' : '');
  const feed = async () => {
    await page.waitForFunction(() => !!window.feed);
    await page.evaluate(f => window.feed(11, 66, Uint8Array.from(atob(f), c => c.charCodeAt(0))), frame);
    await loc('.talk:enabled').waitFor();
  };
  try {
    await routePlayer(page.context(), { aspect_ratio: '16:9' }, data, language);
    await page.route('**/v1/config/language.js', route => route.fulfill({
      contentType: 'text/javascript', body: 'window.WebLanguageConfig=' +
        JSON.stringify({ default: language, allow_switch: true }) + ';' + runtime,
    }));
    await page.addInitScript(() => {
      localStorage.token = 'fixture';
      window.packets = [];
      window.testAudioInput = {
        setOptions() {}, start() {}, attach() {}, detach() {},
        stop() { if (window.failRelease) throw Error('fixture'); },
      };
    });
    await page.goto(url);
    await page.waitForFunction(() => !!window.feed);
    assert.equal(await loc('header .language').count(), mini ? 0 : 1);
    assert.equal(await loc('.player-stage .language').count(), 0);
    assert.ok(await loc('.resize').isDisabled());
    await shot('connecting');
    await feed();
    await shot('live');
    await tap('.fold');
    await loc('.hardware-card').waitFor();
    const stage = await loc('.player-stage').boundingBox();
    if (width === 320) {
      assert.ok(stage.height >= 114);
      assert.ok(await loc('.main-keys').evaluate(el => el.getBoundingClientRect().bottom <= innerHeight));
    }
    if (width >= 960) {
      const side = await loc('.side').boundingBox();
      const box = await loc('.canvas-box').boundingBox();
      assert.ok(side.width >= 304 && side.x >= stage.x + stage.width);
      assert.ok(Math.abs(box.width - stage.width) < 1 && Math.abs(box.height - stage.height) < 1);
    }
    await shot('expanded');
    if (preset === 'normal') {
      await tap('[data-control=k1]');
      await page.evaluate(() => window.receipt({ ...window.commands.at(-1), ok: true }));
      await loc('.control-toast[role=status][tabindex="0"]').waitFor();
      await page.evaluate(() => scrollTo(0, 0));
      await shot('receipt');
    }
    await tap('.sound-toggle');
    await tap('.talk');
    await shot('consent');
    await tap('.consent .primary');
    await loc('#on-air').waitFor();
    await shot('talk');
    await tap('.hardware-card .hardware-title button');
    await loc('.drawer[open]').waitFor();
    assert.equal(await loc('.drawer small span').getAttribute('title'), device_name);
    assert.doesNotMatch((await loc('summary').allTextContents()).join(' '), /dpad|K1 · K1/);
    await shot('drawer');
    await page.keyboard.press('Escape');
    await page.evaluate(() => scrollTo(0, 0));
    if (width === 844) {
      await tap('.resize');
      await loc('.large .talk').waitFor();
      assert.equal(await loc('.language').count(), 0);
      assert.equal(await loc('.connection span').getAttribute('title'), device_name);
      await shot('hud');
      await tap('.sound-toggle');
      assert.equal(await loc('.sound-toggle').getAttribute('aria-pressed'), 'false');
      await tap('.talk');
      await loc('.talk-stop').waitFor({ state: 'detached' });
      await loc('.player-stage').tap();
      await loc('[data-hud=false]').waitFor();
      await loc('.player-stage').tap();
      await loc('[data-hud=true]').waitFor();
      await tap('.talk');
      await loc('#on-air').waitFor();
    }
    if (wide) {
      await page.evaluate(() => { window.failRelease = true; });
      await tap('.player-stage .talk-stop');
      await loc('.notice.mic-recovery[role=alert]').waitFor();
      await loc('.large').waitFor({ state: 'detached' });
      assert.equal(await loc('#talk-hint,.large').count(), 0);
      assert.equal(await loc('.talk').innerText(), language === 'en' ? 'Locked' : '对讲已锁');
      assert.ok(await loc('.resize').isDisabled());
      await shot('locked');
      await page.evaluate(() => scrollTo(0, document.body.scrollHeight));
      assert.ok(await loc('.notice').evaluate(el => Math.abs(el.getBoundingClientRect().top -
        (document.querySelector('header')?.getBoundingClientRect().bottom || 0)) < 1));
      await shot('sticky');
    } else {
      await page.evaluate(() => { window.remoteClose(); window.feed = undefined; });
      await page.waitForFunction(() => document.querySelector('.frozen img')?.naturalWidth > 0);
      assert.equal(await loc('.frozen').evaluate(el => getComputedStyle(el).filter), 'blur(8px)');
      assert.ok(await loc('.resize').isDisabled());
      assert.equal(await loc('.sound-toggle').getAttribute('aria-pressed'), 'false');
      assert.equal(await loc('.talk-stop,[data-control]:enabled').count(), 0);
      assert.equal(await loc('.large').count(), Number(width === 844));
      await shot('retry');
      if (preset === 'normal') {
        await page.evaluate(() => window.dispatchEvent(new Event('pagehide')));
        await loc('.large').waitFor({ state: 'detached' });
        await loc('.frozen').waitFor({ state: 'detached' });
        await shot('offline');
        await page.route('**/v1/user/device/watch', route => route.fulfill({ json: { code: 40300 } }));
        await tap('.player-placeholder button');
        await loc('[data-phase=fatal]').waitFor();
        assert.equal(await loc('.player-placeholder button').innerText(), language === 'en' ? 'Back to devices' : '返回设备列表');
        await shot('forbidden');
      } else {
        data.in_call = true;
        await tap('.player-placeholder button');
        await feed();
        assert.equal(await loc('.frozen,.talk-stop,.listening').count(), 0);
        if (width === 844) {
          await loc('.large .resize:enabled').waitFor();
          await tap('.resize');
        }
        await loc('.busy-note').waitFor();
        assert.equal(await loc('[data-control]:enabled').count(), 0);
        await shot('in-call');
      }
    }
    console.log('DOM OK', id);
  } finally { await page.close(); }
}

// Exercise real watch classification and life-cycle events with the browser clock.
// Only transport and the user-facing device list are fixtures.
async function lifecycle(browser) {
  const page = await browser.newPage({ viewport: { width: 320, height: 568 } });
  page.setDefaultTimeout(5000);
  let requests = 0;
  let response;
  try {
    await page.clock.install();
    await page.addInitScript(() => { localStorage.token = 'fixture'; });
    await routePlayer(page.context(), { up_video_mt: [] }, {}, 'en');
    await page.route(app + '/devices', route => route.fulfill({ body: 'Devices', contentType: 'text/html' }));
    await page.route('**/v1/user/device/watch', route => {
      requests++;
      return response ? route.fulfill(response) : route.fallback();
    });
    const open = async () => {
      requests = 0;
      await page.goto(app + '/player?device_id=one');
    };
    const ready = async () => {
      await page.waitForFunction(() => !!window.feed);
      await page.evaluate(() => window.feed(10, 2, new Uint8Array(320)));
      await page.locator('.talk:enabled').waitFor();
    };
    const drop = async () => {
      await page.evaluate(() => { window.remoteClose(); window.feed = undefined; });
      await page.locator('.player-placeholder button').waitFor();
    };
    const fatal = page.locator('[data-phase=fatal] .player-placeholder button');
    await page.goto(app + '/player');
    await fatal.waitFor();
    assert.equal(requests, 0);
    for (const code of [40000, 40400, 4040, 404, 40300]) {
      response = code === 404 ? { status: 404, body: 'missing' } : { json: { code } };
      await open();
      await fatal.waitFor();
      assert.equal(await fatal.innerText(), 'Back to devices');
      await page.clock.fastForward(9000);
      assert.equal(requests, 1);
    }
    await fatal.click();
    await page.waitForURL(app + '/devices');
    response = { status: 503, body: 'unavailable' };
    await open();
    await page.getByRole('button', { name: 'Reconnect' }).waitFor();
    await page.clock.fastForward(9000);
    assert.equal(requests, 1);
    response = undefined;
    await open();
    await page.waitForFunction(() => !!window.feed);
    await page.clock.fastForward(21000);
    await page.getByText(/No live media/).waitFor();
    assert.equal(requests, 1);
    await open();
    await ready();
    await page.locator('.resize').click();
    await page.locator('.large .player-stage').waitFor();
    await drop();
    for (const delay of [1000, 2000, 4000]) {
      await page.clock.fastForward(delay);
      await page.waitForFunction(() => !!window.feed);
      await drop();
    }
    await page.locator('.large').waitFor({ state: 'detached' });
    await page.clock.fastForward(10000);
    assert.equal(requests, 4);
    for (const reason of ['hidden', 'pagehide', 'beforeunload', 'account']) {
      await open();
      await ready();
      await drop();
      await page.evaluate(reason => {
        if (reason === 'hidden') {
          Object.defineProperty(document, 'hidden', { value: true });
          document.dispatchEvent(new Event('visibilitychange'));
        } else if (reason === 'account') {
          localStorage.token = 'next';
          window.dispatchEvent(new StorageEvent('storage', { key: 'token' }));
        } else window.dispatchEvent(new Event(reason));
      }, reason);
      if (reason === 'account') await page.waitForURL(app + '/devices');
      await page.clock.fastForward(10000);
      assert.equal(requests, 1, reason);
    }
    console.log('Watch status, 1/2/4s backoff, exhaustion, background, leave and account change OK');
  } finally { await page.close(); }
}

(async () => {
  const browser = await chromium.launch();
  try {
    await lifecycle(browser);
    for (const [width, height] of [[320, 568], [844, 390], [390, 844], [1280, 800]])
      for (const language of ['en', 'zh-CN']) for (const mini of [false, true])
        for (const preset of ['wide', 'normal', 'long']) await check(browser, width, height, language, mini, preset);
    fs.writeFileSync(path.join(output, 'metrics.json'), JSON.stringify(report, null, 2));
    console.log(report.length, 'screenshots,', report.reduce((sum, item) => sum + item.checked, 0), 'geometry checks');
  } finally { await browser.close(); }
})();
