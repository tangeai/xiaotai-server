const { chromium, devices } = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const assert = require('node:assert/strict');
const { app, routePlayer } = require('./player-transport.cjs');

const build = process.env.PLAYER_NATIVE_PROMPT === '1' ? 'player-native' : 'player-recovery';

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
  await routePlayer(page.context(), { up_video_mt: [] }, {}, 'zh-CN', build);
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
  const enable = page.locator('.talk');
  const alert = page.locator('.mic-recovery[role=alert]');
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
    assert.match(await alert.innerText(), /返回设备列表重新进入|请处理授权弹窗|尚未确认麦克风释放/);
    assert.equal(await enable.isDisabled(), true);
    await enable.tap({ force: true });
  };
  await page.goto(app + path);
  await frame();
  await enable.tap();
  await page.locator('.consent .primary').tap();
  await page.waitForFunction(() => sessionStorage.wrapped === '1');
  if (outcome.endsWith('-cancel')) {
    await enable.tap();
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
  await page.screenshot({ path: '../output/talk239/recovery/' + entry + '-recovery-' + outcome + '.png' });
  if (nativePending || outcome.startsWith('never')) {
    await alert.getByRole('button', { name: '退出' }).tap();
    await page.waitForURL(app + '/devices');
    if (mini) assert.equal(await page.evaluate(() => sessionStorage.bridge), 'back');
    if (nativePending) await page.context().grantPermissions(['microphone'], { origin: app });
    await page.getByText('实时查看').tap();
    await frame();
    await verify('reopened', 1, Number(nativePending), []);
  } else {
    await page.evaluate(() => window.settle());
    await alert.waitFor({ state: 'detached' });
    assert.equal(await page.getByRole('status').textContent(), '已连接');
    await verify('settled', 1, outcome === 'grant' ? 1 : 0, outcome === 'grant' ? ['ended'] : []);
  }
  assert.equal(await enable.isEnabled(), true);
  await enable.tap();
  await page.locator('.consent .primary').tap();
  await page.locator('#talk-hint[data-phase=off]').waitFor();
  await page.clock.fastForward(31000);
  const old = outcome === 'grant' ? ['ended'] : [];
  await verify('manual retry', 2, old.length + 1 + Number(nativePending), [...old, 'ended']);
  assert.equal(await page.evaluate(() => window.inputCalls.includes('attach')), false);
  assert.deepEqual(errors, []);
  await page.close();
}

// Keep a previous document alive to deliver an old result after re-entry.
// A held native success and a simulated denial are distinct from an unresolved
// native permission prompt (covered by the headed run).
async function lateAfterReentry(browser, mini, denied) {
  const context = await browser.newContext(devices['Pixel 7']);
  await context.route('**/*', (route) => route.abort());
  await routePlayer(context, { up_video_mt: [] }, {}, 'zh-CN', build);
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
  await old.locator('.talk').tap();
  await old.locator('.consent .primary').tap();
  await old.waitForFunction(() => !!window.deliver);
  await old.locator('.talk').tap();
  await old.evaluate(() => window.dispatchEvent(new Event('pagehide')));
  const next = await open(false);
  assert.deepEqual(await read(next), [0, 0, [], 0]);
  await next.locator('.talk').tap();
  await next.locator('.consent .primary').tap();
  await next.locator('#talk-hint[data-phase=off]').waitFor();
  await old.evaluate(() => window.deliver());
  await old.locator('.mic-recovery[role=alert]').waitFor({ state: 'detached' });
  assert.deepEqual(await read(old), denied ? [1, 0, [], 0] : [1, 1, ['ended'], 0]);
  assert.deepEqual(await read(next), [1, 1, ['ended'], 0]);
  assert.equal(await next.getByRole('status').textContent(), '已连接');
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
  await next.locator('.talk').press('Space');
  await next.locator('#talk-hint[data-phase=off]').waitFor();
  assert.deepEqual(await read(next), [2, 2, ['ended', 'ended'], released[3]]);
  await context.close();
}

(async () => {
  await require('./player-input-fixture.cjs').fixture(build);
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
    }
  } finally {
    await browser.close();
  }
})();
