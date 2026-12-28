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

async function recovery(browser, mini, outcome) {
  const nativePending = outcome.startsWith('native');
  const page = await browser.newPage(devices['Pixel 7']);
  page.setDefaultTimeout(10000);
  const entry = mini ? 'mini' : 'h5';
  const path = '/player?device_id=one' + (mini ? '&source=miniprogram#mini_token=native' : '');
  const errors = [];
  page.on('pageerror', (error) => errors.push(error.message));
  await page.clock.install();
  await page.context().route('**/*', (route) => route.abort());
  await routePlayer(page.context(), { up_video_mt: [] });
  // The native list and bridge are simulated. Reopening creates a new document
  // and supplies a fresh mini-program fragment, unlike location.reload().
  await page.route(app + '/devices', (route) =>
    route.fulfill({
      contentType: 'text/html',
      body: '<meta charset="utf-8"><a href="' + path + '">实时查看</a>',
    }),
  );
  await page.addInitScript(
    ({ mini, outcome }) => {
      if (mini)
        window.wx = {
          miniProgram: {
            navigateBack() {
              sessionStorage.bridge = 'back';
              location.replace('/devices');
            },
          },
        };
      localStorage.setItem('token', 'fixture');
      window.packets = [];
      window.tracks = [];
      const capture = navigator.mediaDevices.getUserMedia.bind(navigator.mediaDevices);
      navigator.mediaDevices.getUserMedia = async (options) => {
        sessionStorage.wrapped = Number(sessionStorage.wrapped || 0) + 1;
        if (sessionStorage.wrapped === '1' && !outcome.startsWith('native')) {
          if (outcome.startsWith('never')) return new Promise(() => {});
          await new Promise((resolve) => {
            window.settle = resolve;
          });
          if (outcome === 'deny') throw new DOMException('fixture', 'NotAllowedError');
        }
        sessionStorage.native = Number(sessionStorage.native || 0) + 1;
        const stream = await capture(options).finally(() => {
          sessionStorage.settled = Number(sessionStorage.settled || 0) + 1;
        });
        window.tracks.push(...stream.getTracks());
        return stream;
      };
    },
    { mini, outcome },
  );
  const enable = page.getByText('开启对讲', { exact: true });
  const alert = page.getByRole('alert');
  const frame = async () => {
    await page.waitForFunction(() => !!window.feed);
    await page.evaluate(() => window.feed(10, 2, new Uint8Array(320)));
    await page.locator('.sound-toggle:enabled').waitFor();
  };
  const verify = async (label, wrapped, native, tracks, packets = 0) => {
    const state = await page.evaluate(() => ({
      wrapped: Number(sessionStorage.wrapped || 0),
      native: Number(sessionStorage.native || 0),
      tracks: window.tracks.map((t) => t.readyState),
      packets: window.packets.length,
    }));
    console.log(
      entry,
      outcome,
      label,
      JSON.stringify(state),
      await page.locator('.player-toolbar').innerText(),
    );
    assert.deepEqual(state, { wrapped, native, tracks, packets });
  };
  const blocked = async () => {
    await alert.waitFor();
    assert.match(await alert.innerText(), /返回设备列表重新进入/);
    assert.equal(await enable.isDisabled(), true);
    await enable.tap({ force: true });
  };
  await page.goto(app + path);
  await frame();
  await enable.tap();
  await page.waitForFunction(() => sessionStorage.wrapped === '1');
  if (outcome.endsWith('-cancel')) {
    await page.getByText('取消申请').tap();
    await blocked();
    await verify('cancelled', 1, Number(nativePending), []);
  } else if (!outcome.endsWith('-disconnect')) {
    await page.clock.fastForward(31000);
    await blocked();
    assert.match(await alert.innerText(), /申请已超时/);
    await verify('timeout', 1, Number(nativePending), []);
  }
  if (outcome !== 'never') {
    await page.evaluate(() => {
      window.feed = undefined;
      window.remoteClose();
    });
    await page.getByText('重新连接', { exact: true }).tap();
    await frame();
    await blocked();
  }
  await page.clock.fastForward(61000);
  await blocked();
  await page.locator('[aria-expanded]').tap();
  await page.locator('[data-control=k3]').press('Enter');
  assert.equal(await page.evaluate(() => window.commands.at(-1).control), 'k3');
  await verify('past deadline', 1, Number(nativePending), []);
  if (nativePending) {
    assert.equal(await page.evaluate(() => sessionStorage.getItem('settled')), null);
    console.log(entry, outcome, 'native still unsettled');
  }
  await page.screenshot({ path: '../output/playwright/' + entry + '-recovery-' + outcome + '.png' });
  if (nativePending || outcome.startsWith('never')) {
    await alert.getByRole('button', { name: '返回设备列表' }).tap();
    await page.waitForURL(app + '/devices');
    if (mini) assert.equal(await page.evaluate(() => sessionStorage.bridge), 'back');
    if (nativePending) await page.context().grantPermissions(['microphone'], { origin: app });
    await page.getByText('实时查看').tap();
    await frame();
    await verify('reopened', 1, Number(nativePending), []);
  } else {
    await page.evaluate(() => window.settle());
    await alert.waitFor({ state: 'detached' });
    assert.equal(await page.getByRole('status').textContent(), '已连接 · 静音');
    await verify('settled', 1, outcome === 'grant' ? 1 : 0, outcome === 'grant' ? ['ended'] : []);
  }
  assert.equal(await enable.isEnabled(), true);
  await enable.tap();
  await page.getByText('按住说话').waitFor();
  await page.clock.fastForward(31000);
  const old = outcome === 'grant' ? ['ended'] : [];
  await verify('manual retry', 2, old.length + 1 + Number(nativePending), [...old, 'live']);
  await page.getByText('按住说话').focus();
  await page.keyboard.down('Space');
  await page.waitForFunction(() => window.packets.length >= 4);
  await page.keyboard.up('Space');
  const released = await page.evaluate(() => window.packets.length);
  await page.waitForTimeout(400);
  await page.locator('.mic-close').tap();
  await verify('closed', 2, old.length + 1 + Number(nativePending), [...old, 'ended'], released);
  assert.deepEqual(errors, []);
  await page.close();
}

// Keep a previous document alive to deliver an old result after re-entry.
// A held native success and a simulated denial are distinct from an unresolved
// native permission prompt (covered by the headed run).
async function lateAfterReentry(browser, mini, denied) {
  const context = await browser.newContext(devices['Pixel 7']);
  await context.route('**/*', (route) => route.abort());
  await routePlayer(context, { up_video_mt: [] });
  const open = async (old) => {
    const page = await context.newPage();
    page.setDefaultTimeout(10000);
    await page.addInitScript(
      ({ old, denied }) => {
        localStorage.setItem('token', 'fixture');
        window.packets = [];
        window.tracks = [];
        window.wrapped = window.native = 0;
        const capture = navigator.mediaDevices.getUserMedia.bind(navigator.mediaDevices);
        navigator.mediaDevices.getUserMedia = async (options) => {
          ++window.wrapped;
          if (old && denied) {
            await new Promise((resolve) => {
              window.deliver = resolve;
            });
            throw new DOMException('fixture', 'NotAllowedError');
          }
          ++window.native;
          const stream = await capture(options);
          window.tracks.push(...stream.getTracks());
          if (old)
            await new Promise((resolve) => {
              window.deliver = resolve;
            });
          return stream;
        };
      },
      { old, denied },
    );
    await page.goto(app + '/player?device_id=one' + (mini ? '&source=miniprogram#mini_token=native' : ''));
    await page.waitForFunction(() => !!window.feed);
    await page.evaluate(() => window.feed(10, 2, new Uint8Array(320)));
    await page.locator('.sound-toggle:enabled').waitFor();
    return page;
  };
  const read = (page) =>
    page.evaluate(() => [
      window.wrapped,
      window.native,
      window.tracks.map((t) => t.readyState),
      window.packets.length,
    ]);
  const old = await open(true);
  await old.getByText('开启对讲').tap();
  await old.waitForFunction(() => !!window.deliver);
  await old.getByText('取消申请').tap();
  await old.evaluate(() => window.dispatchEvent(new Event('pagehide')));
  const next = await open(false);
  assert.deepEqual(await read(next), [0, 0, [], 0]);
  await next.getByText('开启对讲').tap();
  const talk = next.getByText('按住说话');
  await talk.waitFor();
  await old.evaluate(() => window.deliver());
  await old.getByRole('alert').waitFor({ state: 'detached' });
  assert.deepEqual(await read(old), denied ? [1, 0, [], 0] : [1, 1, ['ended'], 0]);
  assert.deepEqual(await read(next), [1, 1, ['live'], 0]);
  assert.equal(await next.getByRole('status').textContent(), '已连接 · 静音');
  await talk.focus();
  await next.keyboard.down('Space');
  await next.waitForFunction(() => window.packets.length >= 4);
  await next.keyboard.up('Space');
  const released = await read(next);
  await next.waitForTimeout(400);
  assert.deepEqual(await read(next), released);
  console.log(
    mini ? 'mini' : 'h5',
    denied ? 'late simulated denial' : 'late native result',
    await read(old),
    'new released',
    released,
  );
  await next.locator('.mic-close').tap();
  assert.deepEqual(await read(next), [1, 1, ['ended'], released[3]]);
  await context.close();
}

(async () => {
  // Chromium's headless shell rejects unattended prompts. Run explicitly with
  // xvfb-run -a env PLAYER_NATIVE_PROMPT=1 node tests/player-mic.browser.cjs
  if (process.env.PLAYER_NATIVE_PROMPT === '1') {
    const headed = await chromium.launch({ headless: false, args: ['--use-fake-device-for-media-stream'] });
    try {
      for (const mini of [false, true]) {
        for (const outcome of ['native', 'native-cancel', 'native-disconnect'])
          await recovery(headed, mini, outcome);
      }
    } finally {
      await headed.close();
    }
    return;
  }
  const browser = await chromium.launch({
    args: ['--use-fake-device-for-media-stream', '--use-fake-ui-for-media-stream'],
  });
  try {
    for (const mini of [false, true]) {
      for (const outcome of ['never', 'never-cancel', 'never-disconnect', 'grant', 'deny'])
        await recovery(browser, mini, outcome);
      for (const denied of [false, true]) await lateAfterReentry(browser, mini, denied);
      await check(browser, mini);
    }
  } finally {
    await browser.close();
  }
})();
