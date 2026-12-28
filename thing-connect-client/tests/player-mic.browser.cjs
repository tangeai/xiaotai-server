const { chromium, devices } = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const assert = require('node:assert/strict');
const { app, routePlayer } = require('./player-transport.cjs');

async function check(browser, mini) {
  const page = await browser.newPage(devices['Pixel 7']);
  page.setDefaultTimeout(10000);
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.context().route('**/*', (route) => route.abort());
  await routePlayer(page.context(), { up_video_mt: [] });
  await page.addInitScript(() => {
    localStorage.setItem('token', 'fixture');
    window.packets = [];
    window.tracks = [];
    window.requests = 0;
    for (const type of ['keyup', 'blur', 'pointercancel']) {
      window.addEventListener(type, () => {
        window.release = { type, packets: window.packets.length, ms: Math.round(performance.now()) };
      });
    }
    const media = navigator.mediaDevices;
    const capture = media.getUserMedia.bind(media);
    media.getUserMedia = async (options) => {
      window.requests++;
      if (window.rejectName) throw new DOMException('fixture', window.rejectName);
      if (window.delay)
        await new Promise((resolve) => {
          window.grant = resolve;
        });
      const stream = await capture(options);
      window.tracks.push(...stream.getTracks());
      return stream;
    };
  });
  await page.goto(app + '/player?device_id=one' + (mini ? '&source=miniprogram#mini_token=native' : ''));
  const entry = mini ? 'mini' : 'h5';
  const shot = (name) => page.screenshot({ path: '../output/playwright/' + entry + '-' + name + '.png' });
  const enable = page.getByText('开启对讲', { exact: true });
  const talk = page.getByText('按住说话');
  const frame = async () => {
    await page.waitForFunction(() => !!window.feed);
    await page.evaluate(() => window.feed(10, 2, new Uint8Array(320)));
    await page.locator('.sound-toggle:enabled').waitFor();
  };
  const snapshot = async (label) => {
    const data = await page.evaluate(() => ({
      ms: Math.round(performance.now()),
      requests: window.requests,
      tracks: window.tracks.map((t) => t.readyState),
      packets: window.packets.length,
      last: window.packets.at(-1),
    }));
    console.log(entry, label, JSON.stringify(data));
    return data;
  };
  await frame();
  assert.equal((await snapshot('watch')).requests, 0);
  await page.locator('.sound-toggle').tap();
  assert.equal((await snapshot('listen')).requests, 0);
  await page.locator('[aria-expanded]').tap();
  const cdp = await page.context().newCDPSession(page);
  const touch = (type, ...touchPoints) => cdp.send('Input.dispatchTouchEvent', { type, touchPoints });
  for (const direction of ['up', 'right', 'down', 'left']) {
    const id = 'dpad_' + direction;
    const key = page.locator('[data-control=' + id + ']');
    const r = await key.boundingBox();
    const point = { x: r.x + r.width / 2, y: r.y + r.height / 2, id: 1 };
    await touch('touchStart', point);
    await page.waitForFunction(() => window.commands.at(-1)?.action === 'hold_ping');
    assert.deepEqual(
      await key.evaluate((el) => {
        const css = getComputedStyle(el);
        return [css.webkitTapHighlightColor, css.backgroundColor];
      }),
      ['rgba(0, 0, 0, 0)', 'rgb(7, 133, 71)'],
    );
    await shot(direction);
    await touch('touchEnd');
    const actions = await page.evaluate(() => window.commands.splice(0).map((c) => [c.control, c.action]));
    console.log(entry, id, actions);
    assert.deepEqual(
      actions.filter(([, a]) => a !== 'hold_ping'),
      [
        [id, 'hold_start'],
        [id, 'hold_stop'],
      ],
    );
    await page.waitForFunction(
      (id) =>
        getComputedStyle(document.querySelector('[data-control=' + id + ']')).backgroundColor !==
        'rgb(7, 133, 71)',
      id,
      { timeout: 1000 },
    );
    assert.notEqual(await key.evaluate((el) => getComputedStyle(el).backgroundColor), 'rgb(7, 133, 71)');
  }
  await shot('released');
  await page.keyboard.press('Tab');
  const direction = page.locator('[data-control=dpad_up]');
  await direction.focus();
  assert.equal(
    await direction.evaluate(
      (el) => el.matches(':focus-visible') && getComputedStyle(el, '::after').outlineStyle === 'solid',
    ),
    true,
  );
  await shot('focus');
  assert.equal((await snapshot('controls')).requests, 0);
  await page.evaluate(() => {
    window.delay = true;
  });
  await enable.tap();
  await page.waitForFunction(() => !!window.grant);
  const request = page.getByText('申请麦克风中…');
  assert.equal(await request.isDisabled(), true);
  // A press that began while permission was pending must never become a hold.
  const box = await request.boundingBox();
  await touch('touchStart', { x: box.x + 10, y: box.y + 10, id: 1 });
  await page.evaluate(() => {
    window.dispatchEvent(new Event('blur'));
    window.grant();
    window.delay = false;
  });
  await talk.waitFor();
  await page.getByText('麦克风占用中 · 关闭对讲').waitFor();
  await page.waitForTimeout(300);
  assert.equal(await page.evaluate(() => window.packets.length), 0);
  await touch('touchEnd');
  await shot('ready');
  await page.waitForTimeout(350);
  const ready = await snapshot('ready');
  assert.deepEqual([ready.requests, ready.tracks, ready.packets], [1, ['live'], 0]);
  for (const end of ['keyup', 'blur', 'cancel']) {
    const count = await page.evaluate(() => window.packets.length);
    if (end === 'cancel') {
      const r = await talk.boundingBox();
      await touch('touchStart', { x: r.x + 10, y: r.y + 10, id: 1 });
    } else {
      await talk.focus();
      await page.keyboard.down('Space');
    }
    await page.waitForFunction((n) => window.packets.length >= n + 4, count);
    await snapshot('sending');
    if (end === 'keyup') await page.keyboard.up('Space');
    if (end === 'blur') {
      await page.evaluate(() => window.dispatchEvent(new Event('blur')));
    }
    if (end === 'cancel') await touch('touchCancel');
    await talk.waitFor();
    const stopped = await snapshot(end);
    const release = await page.evaluate(() => window.release);
    console.log(entry, 'release', release);
    assert.equal(release.packets, stopped.packets);
    if (end === 'blur') await page.keyboard.up('Space');
    await page.waitForTimeout(400);
    const idle = await snapshot('idle');
    assert.deepEqual([idle.requests, idle.tracks, idle.packets], [1, ['live'], stopped.packets]);
  }
  assert.ok(await page.evaluate(() => window.packets.every(([, id, size]) => id === 14 && size > 12)));
  const ended = () => page.waitForFunction(() => window.tracks.every((t) => t.readyState === 'ended'));
  await page.locator('.mic-close').tap();
  await ended();
  const closed = await snapshot('closed');
  await page.evaluate(() => {
    window.rejectName = 'NotAllowedError';
  });
  await enable.tap();
  await page.getByText(/权限被拒绝/).waitFor();
  assert.equal((await snapshot('denied')).requests, 2);
  await page.locator('[data-control=k3]').press('Enter');
  assert.equal(await page.evaluate(() => window.commands.at(-1).control), 'k3');
  await page.evaluate(() => {
    window.rejectName = '';
  });
  await enable.focus();
  await page.keyboard.down('Enter');
  await talk.waitFor();
  await talk.focus();
  await page.keyboard.down('Enter');
  await page.waitForTimeout(300);
  await page.keyboard.up('Enter');
  assert.equal(await page.evaluate(() => window.packets.length), closed.packets);
  await talk.waitFor();
  await talk.focus();
  await page.keyboard.down('Space');
  await page.locator('.talking').waitFor();
  await page.evaluate(() => {
    Object.defineProperty(document, 'hidden', { configurable: true, value: true });
    document.dispatchEvent(new Event('visibilitychange'));
    delete document.hidden;
    document.dispatchEvent(new Event('visibilitychange'));
  });
  await ended();
  await page.keyboard.up('Space');
  await enable.waitFor();
  const foreground = await snapshot('foreground');
  assert.equal(foreground.requests, 3);
  await page.evaluate(() => {
    window.delay = true;
    window.grant = undefined;
  });
  await enable.tap();
  await page.waitForFunction(() => !!window.grant);
  await page.evaluate(() => {
    window.feed = undefined;
    window.remoteClose();
  });
  await page.getByText('重新连接', { exact: true }).click();
  await frame();
  await page.evaluate(() => {
    window.grant();
    window.delay = false;
  });
  await page.waitForFunction(() => window.tracks.length === 3);
  await ended();
  await enable.waitFor();
  const late = await snapshot('late');
  assert.equal(late.requests, 4);
  assert.equal(late.packets, foreground.packets);
  assert.equal(await page.getByRole('status').textContent(), '收听中');
  await enable.tap();
  await talk.waitFor();
  await page.evaluate(() => {
    window.feed = undefined;
    window.remoteClose();
  });
  await ended();
  await page.getByText('重新连接', { exact: true }).click();
  await frame();
  assert.equal((await snapshot('reconnected')).requests, 5);
  await page.evaluate(() => {
    window.delay = true;
    window.grant = undefined;
  });
  await enable.tap();
  await page.waitForFunction(() => !!window.grant);
  await page.evaluate(() => {
    window.dispatchEvent(new Event('pagehide'));
    window.grant();
  });
  await page.waitForFunction(() => window.tracks.length === 5);
  await ended();
  const left = await snapshot('pagehide');
  assert.equal(left.requests, 6);
  assert.equal(left.packets, foreground.packets);
  assert.deepEqual(errors, []);
  await page.close();
}
(async () => {
  const browser = await chromium.launch({
    args: ['--use-fake-device-for-media-stream', '--use-fake-ui-for-media-stream'],
  });
  try {
    for (const mini of [false, true]) await check(browser, mini);
  } finally {
    await browser.close();
  }
})();
