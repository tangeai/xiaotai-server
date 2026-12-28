const { chromium, devices, webkit } = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { app, routePlayer } = require('./player-transport.cjs');
const frame = fs.readFileSync(path.join(__dirname, 'fixtures/1280x720.h264')).toString('base64');
const evidence = path.resolve(__dirname, '../../output/playwright');
const button = (label, field, value) => ({
  visible: true,
  label,
  field,
  value,
  mode: 'click',
  stop_value: '',
  confirm_text: '',
});
const config = {
  default_collapsed: true,
  dpad: {
    visible: true,
    field: 'dpad',
    mode: 'hold',
    values: { up: 'up', down: 'down', right: 'right', left: 'left', stop: 'stop' },
  },
  center: button('重置', 'center', 'reset'),
  keys: Array.from({ length: 7 }, (_, i) => ({
    ...button('K' + (i + 1), 'k' + (i + 1), '1'),
    slot: 'k' + (i + 1),
  })),
};
config.keys[0].mode = 'hold';
config.keys[1].mode = 'confirm';
// Largest all-hit square ending at each pixel. A clipped sector's bounding
// rectangle includes both neighbouring directions and the circular hub.
function measurePanel() {
  const wheel = document.querySelector('.wheel').getBoundingClientRect();
  const squares = {};
  let prev = [];
  for (let y = Math.ceil(wheel.top); y < wheel.bottom; y++) {
    const row = [];
    for (let x = Math.ceil(wheel.left); x < wheel.right; x++) {
      const id = document.elementFromPoint(x, y)?.closest('[data-control]')?.dataset.control;
      if (!id) continue;
      const size = (p) => p?.id === id ? p.side : 0;
      const side = 1 + Math.min(size(prev[x]), size(prev[x - 1]), size(row[x - 1]));
      row[x] = { id, side };
      squares[id] = Math.max(squares[id] || 0, side);
    }
    prev = row;
  }
  const issues = [];
  const panel = document.querySelector('.hardware');
  const toolbar = document.querySelector('.player-toolbar');
  const stage = document.querySelector('.player-stage').getBoundingClientRect();
  const bar = toolbar.getBoundingClientRect();
  if (innerWidth < innerHeight ? stage.bottom > bar.top || bar.bottom > panel.getBoundingClientRect().top
    : bar.right > panel.getBoundingClientRect().left) issues.push('toolbar overlap');
  for (const el of document.querySelectorAll('.hardware,.player-toolbar,.player-toolbar button,.hardware-title button,[data-control]')) {
    const id = el.dataset.control || el.className || el.textContent;
    const r = el.getBoundingClientRect();
    if (r.bottom > innerHeight || r.right > innerWidth || r.left < 0 || r.top < 0 ||
      !el.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2))) issues.push(id + ' obscured');
    if (el.scrollHeight > el.clientHeight || el.scrollWidth > el.clientWidth)
      issues.push(id + ' clipped ' + el.clientHeight + '/' + el.scrollHeight);
    if (el.dataset.control && !id.startsWith('dpad_')) {
      const range = document.createRange();
      range.selectNodeContents(el);
      for (const line of range.getClientRects()) {
        for (const x of [line.left, line.right - 1]) {
          for (const y of [line.top, line.bottom - 1]) {
            if (document.elementFromPoint(x, y) !== el) issues.push(id + ' text outside button');
          }
        }
      }
    }
    if (el.dataset.control && (r.width < 44 || r.height < 44 || parseFloat(getComputedStyle(el).fontSize) < 13))
      issues.push(id + ' too small');
  }
  const rect = id => document.querySelector(`[data-control="${id}"]`).getBoundingClientRect();
  const size = r => [r.width, r.height];
  const keys = Array.from({ length: 7 }, (_, i) => rect('k' + (i + 1)));
  const columns = [3, 5].map(i => {
    const a = keys[i], b = keys[i + 1];
    const top = Math.min(a.top, b.top) - wheel.top;
    const bottom = wheel.bottom - Math.max(a.bottom, b.bottom);
    return { top, bottom, offset: (top - bottom) / 2, gap: b.top - a.bottom };
  });
  return { wheel: size(wheel), center: size(rect('center')), keys: keys.map(size), columns,
    squares, issues, height: document.documentElement.scrollHeight };
}

async function loadFrame(page, mini, beforeWatch) {
  await page.goto(app + '/player?device_id=one' + (mini ? '&source=miniprogram#mini_token=fixture' : ''));
  await beforeWatch?.();
  await page.waitForFunction(() => !!window.feed);
  await page.evaluate(
    (data) =>
      window.feed(
        11,
        66,
        Uint8Array.from(atob(data), (c) => c.charCodeAt(0)),
      ),
    frame,
  );
  await page.locator('.player-placeholder').waitFor({ state: 'hidden' });
}

async function checkToggle(page, expanded, language = 'zh-CN') {
  const name = language === 'en'
    ? (expanded ? 'Hide buttons' : 'Show buttons')
    : (expanded ? '隐藏按键' : '显示按键');
  const toggle = page.getByRole('button', { name, exact: true });
  assert.equal(await toggle.getAttribute('aria-expanded'), String(expanded));
  assert.equal(await page.locator('aside.hardware').count(), Number(expanded));
  assert.ok(await toggle.evaluate(el => {
    const r = el.getBoundingClientRect();
    return el.scrollWidth <= el.clientWidth && el.scrollHeight <= el.clientHeight &&
      r.left >= 0 && r.right <= innerWidth && r.top >= 0 && r.bottom <= innerHeight &&
      document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2) === el;
  }), name);
  return toggle;
}

async function checkPanelHeader(page, guest, language = 'zh-CN') {
  await checkToggle(page, true, language);
  const name = language === 'en' ? 'Hardware controls' : '硬件控制';
  const panel = page.getByRole('complementary', { name, exact: true });
  assert.equal(await panel.count(), 1);
  const title = panel.locator(':scope > .hardware-title');
  assert.equal(await title.count(), guest ? 0 : 1);
  const controls = page.locator('.player-controls');
  const last = await controls.locator('button').last().boundingBox();
  const { width, height } = page.viewportSize();
  if (guest) {
    const inset = await panel.evaluate(el => el.querySelector('.wheel-row').getBoundingClientRect().top
      - el.getBoundingClientRect().top - parseFloat(getComputedStyle(el).paddingTop));
    assert.equal(inset, 0);
    if (width < height) {
      const row = await controls.boundingBox();
      assert.ok(Math.abs(row.x + row.width - last.x - last.width) <= 1);
    }
    return;
  }
  assert.equal(await title.locator('strong').count(), 0);
  const edit = title.getByRole('button');
  assert.equal(await edit.count(), 1);
  if (language === 'zh-CN') assert.equal(await edit.textContent(), '⚙ 自定义');
  const button = await edit.boundingBox();
  const row = await title.boundingBox();
  assert.ok(Math.abs(row.x + row.width - button.x - button.width) <= 1);
  if (width < height && height <= 740) {
    assert.ok(last.x + last.width <= button.x);
    assert.ok(Math.abs(last.y + last.height / 2 - button.y - button.height / 2) <= 2);
  }
}

async function hiddenOnEntry(browser, mini, width, height, bottom, legacy) {
  const language = legacy ? 'en' : 'zh-CN';
  const page = await browser.newPage({ viewport: { width, height }, hasTouch: true });
  page.setDefaultTimeout(6000);
  try {
    const cdp = await page.context().newCDPSession(page);
    await cdp.send('Emulation.setSafeAreaInsetsOverride', { insets: { bottom } });
    await page.addInitScript(() => {
      localStorage.setItem('token', 'fixture');
      window.panelMounted = false;
      new MutationObserver(records => {
        for (const record of records) {
          for (const node of record.addedNodes) {
            if (node.matches?.('.hardware') || node.querySelector?.('.hardware')) window.panelMounted = true;
          }
        }
      }).observe(document, { childList: true, subtree: true });
    });
    await page.route('https://res.wx.qq.com/**', route => route.abort());
    const view = { can_edit: true, has_override: false, effective: config, device_default: config };
    await routePlayer(page.context(), {}, legacy ? {} : { player_controls: view }, language);
    let releaseWatch;
    const gate = new Promise(resolve => { releaseWatch = resolve; });
    await page.route('**/v1/user/device/watch', async route => {
      await gate;
      await route.fallback();
    });
    const requested = page.waitForRequest('**/v1/user/device/watch');
    await loadFrame(page, mini, async () => {
      try {
        await requested;
        await page.locator('.player-toolbar').waitFor();
        assert.equal(await page.locator('[aria-expanded]').getAttribute('aria-expanded'), 'false');
        await checkToggle(page, false, language);
      } finally {
        releaseWatch();
      }
    });
    const toggle = await checkToggle(page, false, language);
    assert.equal(await page.evaluate(() => window.panelMounted), false);
    assert.equal(await page.locator('#root').evaluate(el => getComputedStyle(el).paddingBottom), bottom + 'px');
    const body = await page.locator('.player-body').boundingBox();
    const stage = await page.locator('.player-stage').boundingBox();
    const bar = await page.locator('.player-toolbar').boundingBox();
    assert.ok(Math.abs(body.width - stage.width) < 1 && Math.abs(body.height - stage.height - bar.height) < 1);
    assert.ok(bar.y + bar.height <= height - bottom + 1);
    assert.ok(await page.locator('.player-toolbar, .player-controls, .player-toolbar button').evaluateAll(nodes =>
      nodes.every(el => el.scrollWidth <= el.clientWidth && el.scrollHeight <= el.clientHeight &&
        el.getBoundingClientRect().left >= 0 && el.getBoundingClientRect().right <= innerWidth)));
    const fitWidth = Math.min(stage.width, stage.height * 16 / 9);
    for (const selector of ['.canvas-box', '#canvas']) {
      const box = await page.locator(selector).boundingBox();
      assert.ok(box.width > 0 && box.height > 0 && Math.abs(box.width - fitWidth) < 1 &&
        Math.abs(box.width / box.height - 16 / 9) < 0.01, JSON.stringify(box));
    }
    await page.screenshot({ path: path.join(evidence, ['hidden', mini ? 'mini' : 'web', width, height, language].join('-') + '.png') });
    console.log('hidden', mini ? 'mini' : 'web', width, height, language, stage, fitWidth);
    await toggle.click();
    await checkToggle(page, true, language);
    await page.locator('[data-control=k3]').click();
    await page.waitForFunction(() => window.commands.some(c => c.control === 'k3'));
  } finally {
    await page.close();
  }
}

async function ownerPreference(browser, mini) {
  const page = await browser.newPage({ viewport: { width: 390, height: 844 } });
  try {
    await page.addInitScript(() => localStorage.setItem('token', 'fixture'));
    await page.route('https://res.wx.qq.com/**', route => route.abort());
    const view = { can_edit: true, has_override: false, effective: config, device_default: config };
    await routePlayer(page.context(), {}, { player_controls: view });
    const reenter = async () => {
      // A fragment-only navigation would keep the current mini player mounted.
      await page.goto('about:blank');
      await loadFrame(page, mini);
    };
    const writes = [];
    await page.route('**/v1/user/device/player-controls', route => {
      const input = route.request().postDataJSON();
      writes.push(input);
      view.has_override = !input.reset;
      view.effective = input.reset ? config : { ...config, default_collapsed: input.controls.default_collapsed };
      return route.fulfill({ json: { code: 200, data: view } });
    });
    await loadFrame(page, mini);
    await (await checkToggle(page, false)).click();
    const edit = page.getByText('自定义', { exact: false });
    const checkbox = page.getByLabel('默认收起');
    await edit.click();
    assert.ok(await checkbox.isChecked());
    await checkbox.uncheck();
    await page.getByText('保存', { exact: true }).click();
    await checkbox.waitFor({ state: 'hidden' });
    assert.equal(writes[0].controls.default_collapsed, false);
    await reenter();
    await checkToggle(page, true);
    await edit.click();
    assert.equal(await checkbox.isChecked(), false);
    page.once('dialog', dialog => dialog.accept());
    await page.getByText('恢复设备默认').click();
    await checkbox.waitFor({ state: 'hidden' });
    assert.deepEqual(writes[1], { device_id: 'one', reset: true });
    await reenter();
    await checkToggle(page, false);
  } finally {
    await page.close();
  }
}

async function initialCanvas(browser) {
  const failures = [];
  for (const [width, height, bottom = 0, language = 'zh-CN', mini = false] of [
    [375, 560], [375, 560, 34], [320, 568, 34], [320, 568, 0, 'en'],
    [320, 560], [390, 550], [375, 520, 34, 'zh-CN', true],
  ]) {
    const page = await browser.newPage({ viewport: { width, height }, hasTouch: true });
    try {
      const cdp = await page.context().newCDPSession(page);
      await cdp.send('Emulation.setSafeAreaInsetsOverride', { insets: { bottom } });
      await page.addInitScript(() => localStorage.setItem('token', 'fixture'));
      await page.route('https://res.wx.qq.com/**', r => r.abort());
      const expanded = { ...config, default_collapsed: false };
      const view = { can_edit: true, has_override: false, effective: expanded, device_default: expanded };
      await routePlayer(page.context(), {}, { player_controls: view }, language);
      await loadFrame(page, mini);
      await checkPanelHeader(page, false, language);
      assert.equal(await page.locator('#root').evaluate(el => getComputedStyle(el).paddingBottom), bottom + 'px');
      assert.equal(await page.locator('html').getAttribute('lang'), language);
      if (width === 320 && language === 'en') {
        const sound = page.locator('.sound-toggle');
        await sound.click();
        await page.locator('.sound-toggle.listening').waitFor();
        assert.equal(await sound.innerText(), 'Listening');
        const size = await sound.evaluate(el => {
          const box = el.getBoundingClientRect();
          const icon = el.querySelector('svg').getBoundingClientRect();
          const label = el.querySelector('span').getBoundingClientRect();
          return { width: box.width, height: box.height, icon: icon.width, label: label.width,
            fits: icon.left >= box.left && label.right <= box.right && icon.right <= label.left &&
              el.scrollWidth <= el.clientWidth && el.scrollHeight <= el.clientHeight };
        });
        console.log('Listening', size);
        assert.ok(size.height >= 44 && size.icon > 0 && size.fits);
        await page.screenshot({ path: path.join(evidence, 'listening-320-568-en.png') });
        await sound.click();
      }
      const name = ['initial', mini ? 'mini' : 'web', width, height, bottom, language].join('-');
      const stage = page.locator('.player-stage');
      const png = await stage.screenshot({ path: path.join(evidence, name + '.png') });
      // The decoded H.264 fixture has a white disk in the centre, on a grey field.
      const rendered = await page.evaluate(async data => {
        const bmp = await createImageBitmap(new Blob([Uint8Array.from(atob(data), c => c.charCodeAt(0))]));
        const ctx = new OffscreenCanvas(bmp.width, bmp.height).getContext('2d');
        ctx.drawImage(bmp, 0, 0);
        const sample = x => ctx.getImageData(x * bmp.width, bmp.height / 2, 1, 1).data[0];
        return sample(0.5) > 180 && sample(0.25) > 60 && sample(0.25) < 130;
      }, png.toString('base64'));
      const sizes = await page.locator('.canvas-box,#canvas').evaluateAll(nodes =>
        nodes.map(el => { const { width, height } = el.getBoundingClientRect(); return [width, height]; }));
      await page.screenshot({ path: path.join(evidence, name + '-page.png') });
      const overflow = await page.locator('.player-layout').evaluate(el => el.scrollHeight - el.clientHeight);
      if (!bottom) assert.equal(overflow, 0, name);
      await page.locator('.player-layout').evaluate(el => { el.scrollTop = el.scrollHeight; });
      const last = await page.locator('[data-control=k3]').boundingBox();
      assert.ok(last.y + last.height <= height - bottom + 1, name);
      if (language === 'en') {
        await (await checkToggle(page, true, language)).click();
        await (await checkToggle(page, false, language)).click();
        await checkPanelHeader(page, false, language);
      }
      console.log(name, JSON.stringify(sizes), { rendered, overflow });
      if (!rendered || sizes.length !== 2 || sizes.some(([w,h]) =>
        w <= 200 || h <= 100 || Math.abs(w/h - 16/9) >= 0.01)) failures.push(name);
    } finally {
      await page.close();
    }
  }
  assert.deepEqual(failures, []);
}

async function run(browser, mini, guest, labels = '') {
  const page = await browser.newPage({ viewport: { width: 390, height: 840 }, hasTouch: true });
  page.setDefaultTimeout(6000);
  await page.addInitScript(() => localStorage.setItem('token', 'fixture'));
  await page.route('https://res.wx.qq.com/**', (r) => r.abort());
  const effective = structuredClone(config);
  if (labels) {
    effective.center.label = labels === 'wide' ? 'W'.repeat(4) : '一键回中';
    for (const b of effective.keys) b.label = labels === 'wide' ? 'W'.repeat(6) : '远程控制测试';
  }
  if (guest) {
    effective.dpad.visible = false;
  }
  const view = { can_edit: !guest, has_override: false, effective, device_default: config };
  await routePlayer(page.context(), {}, { player_controls: view });
  const writes = [];
  await page.route('**/v1/user/device/player-controls', (route) => {
    assert.equal(route.request().method(), 'PUT');
    const input = route.request().postDataJSON();
    writes.push(input);
    const effective = structuredClone(config);
    if (input.controls) effective.center.label = input.controls.center.label;
    return route.fulfill({ json: { code: 200, data: { ...view, effective } } });
  });
  await loadFrame(page, mini);
  await (await checkToggle(page, false)).click();
  const key = (id) => page.locator('[data-control="' + id + '"]');
  const edit = page.getByText('自定义', { exact: false });
  const cmds = () => page.evaluate(() => window.commands);
  if (guest) {
    for (const [width, height] of [[390, 844], [390, 700], [320, 568], [568, 320]]) {
      await page.setViewportSize({ width, height });
      await checkPanelHeader(page, true);
      await page.screenshot({ path: path.join(evidence, `guest-${width}x${height}.png`) });
    }
    assert.equal(await edit.count(), 0);
    assert.equal(await key('dpad_up').count(), 0);
    await key('k3').click();
    assert.equal((await cmds())[0].control, 'k3');
    await page.close();
    return;
  }
  assert.equal(await page.locator('[data-control]').count(), 12);
  const sizes = [
    [320, 568], [360, 640], [390, 840], [390, 844], [390, 700], [568, 320],
    [667, 375], [740, 360], [840, 390], [1440, 900],
  ];
  for (const [width, height] of sizes) {
    await page.setViewportSize({ width, height });
    await page.evaluate(() => document.fonts.ready);
    const name = 'controls-' + (mini ? 'mini' : 'web') + width + 'x' + height + (labels ? '-' + labels : '');
    await checkPanelHeader(page, false);
    const metrics = await page.evaluate(measurePanel);
    await page.screenshot({ path: path.join(evidence, name + '.png'), fullPage: true });
    const video = await page.locator('#canvas').boundingBox();
    const stage = await page.locator('.player-stage').boundingBox();
    const panel = await page.locator('.hardware').boundingBox();
    console.log(name, panel.y + panel.height, JSON.stringify(metrics));
    assert.ok(video.width > 0 && video.height > 0 && Math.abs(video.width / video.height - 16 / 9) < 0.01);
    assert.deepEqual(metrics.issues, [], name);
    assert.ok(metrics.height <= height, name);
    assert.deepEqual(metrics.wheel, [182, 182], name);
    assert.deepEqual(metrics.center, [84, 84], name);
    for (const { top, bottom, offset, gap } of metrics.columns) {
      assert.ok(top > 0 && bottom > 0 && Math.abs(offset) <= 2 && gap > 0, name);
    }
    const minimum = width > 850 && height > 500 ? 48 : 44;
    for (const [, h] of metrics.keys) {
      assert.ok(h >= minimum && h <= 52, name + ' key height ' + h);
      if (!labels) assert.ok(metrics.keys.slice(0, 3).every(([, base]) => Math.abs(h - base) <= 4), name);
    }
    for (const id of ['center', 'dpad_up', 'dpad_down', 'dpad_left', 'dpad_right'])
      assert.ok(metrics.squares[id] >= 44, name + ' ' + id);
    for (const b of [effective.center, ...effective.keys])
      assert.equal(await key(b.slot || 'center').textContent(), b.label);
    assert.ok(
      width < height
        ? stage.height >= height * 0.4 && stage.y + stage.height <= panel.y
        : stage.x + stage.width <= panel.x,
      JSON.stringify({ stage, panel }),
    );
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    assert.ok(panel.y + panel.height <= height + 1, JSON.stringify({ panel, width, height }));
    await page.getByText('隐藏按键').click();
    assert.equal(await key('center').count(), 0);
    await (await checkToggle(page, false)).click();
    assert.equal(await page.locator('[data-control]').count(), 12);
  }
  if (labels) {
    await page.close();
    return;
  }
  await page.evaluate(() => document.activeElement.blur());
  if (mini) {
    await page.keyboard.down('KeyW');
    await page.evaluate(() => window.dispatchEvent(new Event('pagehide')));
    assert.deepEqual(
      (await cmds()).map((c) => c.action),
      ['hold_start', 'hold_stop'],
    );
    await page.close();
    return;
  }
  await key('k3').click();
  const [first] = await cmds();
  assert.equal(first.action, 'click');
  await page.evaluate((c) => window.receipt({ ...c, ok: true, message: 'fixture', active: true }), first);
  await page.locator('.control-toast').waitFor();
  assert.equal(await key('k3').getAttribute('aria-pressed'), 'true');
  await key('k2').click();
  assert.equal((await cmds()).length, 1);
  await page.getByText('确定', { exact: true }).click();
  assert.equal((await cmds()).at(-1).control, 'k2');
  await page.getByText('隐藏按键').click();
  assert.equal(await key('center').count(), 0);
  await page.getByText('显示按键').click();
  await edit.click();
  await page.locator('summary').filter({ hasText: '中心键' }).click();
  const centerName = page.locator('details[open]').getByLabel('名称');
  assert.equal(await centerName.getAttribute('maxlength'), '4');
  await centerName.fill('🔔🔔🔔');
  assert.equal(await centerName.inputValue(), '🔔🔔');
  await centerName.fill('    ');
  await page.getByText('保存', { exact: true }).click();
  assert.match(await page.getByRole('alert').textContent(), /中心键名称限 1～4 字，K 键名称限 1～6 字/);
  assert.equal(writes.length, 0);
  await centerName.fill('Test');
  const k1 = page.locator('details').filter({ has: page.locator('summary', { hasText: 'K1' }) });
  await k1.locator('summary').click();
  const keyName = k1.getByLabel('名称');
  assert.equal(await keyName.getAttribute('maxlength'), '6');
  await keyName.fill('远程控制测试长');
  assert.equal(await keyName.inputValue(), '远程控制测试');
  await page.getByText('保存', { exact: true }).click();
  await page.getByText('Test', { exact: true }).waitFor();
  await edit.click();
  page.once('dialog', (dialog) => dialog.accept());
  await page.getByText('恢复设备默认').click();
  await page.getByText('重置', { exact: true }).waitFor();
  assert.deepEqual(writes[1], { device_id: 'one', reset: true });
  const cdp = await page.context().newCDPSession(page);
  const point = async (id, n) => {
    const r = await key(id).boundingBox();
    return { x: r.x + r.width / 2, y: r.y + r.height / 2, id: n };
  };
  await page.setViewportSize({ width: 390, height: 700 });
  const up = await point('dpad_up', 1),
    skill = await point('k1', 2);
  const touch = (type, ...touchPoints) => cdp.send('Input.dispatchTouchEvent', { type, touchPoints });
  await touch('touchStart', up);
  await touch('touchStart', up, skill);
  await page.waitForFunction(() => ['dpad_up', 'k1'].every(id =>
    window.commands.some(c => c.control === id && c.action === 'hold_ping')));
  await touch('touchEnd', up);
  const released = (await cmds()).length;
  assert.equal((await cmds()).at(-1).control, 'dpad_up');
  assert.equal((await cmds()).at(-1).action, 'hold_stop');
  await page.waitForFunction(n => window.commands.slice(n).some(c =>
    c.control === 'k1' && c.action === 'hold_ping'), released);
  await touch('touchEnd');
  assert.ok((await cmds()).slice(released).every(c => c.control === 'k1'));
  for (const id of ['dpad_up', 'k1']) {
    const actions = (await cmds()).filter((c) => c.control === id).map((c) => c.action);
    assert.equal(actions[0], 'hold_start', actions);
    assert.ok(actions.includes('hold_ping'));
    assert.equal(actions.filter((a) => a === 'hold_stop').length, 1);
  }
  // Releasing one source must leave the other heartbeat running.
  await page.keyboard.down('ArrowLeft');
  await touch('touchStart', skill);
  await page.waitForFunction(() => window.commands.at(-1).control === 'k1');
  await page.keyboard.up('ArrowLeft');
  const stopped = (await cmds()).length;
  await page.waitForFunction(n => window.commands.slice(n).some(c =>
    c.control === 'k1' && c.action === 'hold_ping'), stopped);
  await touch('touchEnd');
  assert.equal((await cmds()).at(-1).action, 'hold_stop');
  assert.ok((await cmds()).slice(stopped).every(c => c.control === 'k1'));
  await touch('touchStart', up);
  await touch('touchCancel');
  assert.equal((await cmds()).at(-1).action, 'hold_stop');
  await page.evaluate(() => document.activeElement.blur());
  await page.keyboard.press('Space');
  assert.equal((await cmds()).at(-1).control, 'center');
  await page.keyboard.press('w');
  assert.equal((await cmds()).at(-1).control, 'dpad_up');
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.clock.install();
  for (const end of ['blur', 'hidden', 'confirm', 'drawer', 'collapse', 'talk', 'disconnect']) {
    if (end === 'talk') await enableTalk(page);
    await page.keyboard.down('ArrowLeft');
    assert.equal((await cmds()).at(-1).action, 'hold_start');
    if (end === 'blur') await page.evaluate(() => window.dispatchEvent(new Event('blur')));
    if (end === 'hidden') {
      await page.evaluate(() => {
        Object.defineProperty(document, 'hidden', { configurable: true, value: true });
        document.dispatchEvent(new Event('visibilitychange'));
        delete document.hidden;
      });
    }
    if (end === 'confirm' || end === 'drawer') {
      await (end === 'confirm' ? key('k2') : edit).click();
      await page.locator('dialog[open]').waitFor();
      await page.keyboard.press('Escape');
      await page.locator('dialog').waitFor({ state: 'detached' });
    }
    if (end === 'collapse') await page.getByText('隐藏按键').click();
    if (end === 'talk') await page.getByText('按住说话').click();
    if (end === 'disconnect') await page.evaluate(() => window.remoteClose());
    assert.equal((await cmds()).at(-1).action, 'hold_stop', end);
    await page.keyboard.up('ArrowLeft');
    const n = (await cmds()).length;
    // Cross the next heartbeat deadline using the browser clock.
    await page.clock.fastForward(280);
    assert.equal((await cmds()).length, n);
    if (end === 'collapse') await page.getByText('显示按键').click();
  }
  await page.close();
}
async function enableTalk(page) {
  await page.evaluate(() => {
    navigator.mediaDevices.getUserMedia = async () => {
      const track = { kind: 'audio', readyState: 'live', stop() { this.readyState = 'ended'; } };
      return { getTracks: () => [track] };
    };
  });
  await page.getByText('开启对讲').click();
  await page.getByText('按住说话').waitFor();
}

async function disabledGestures(browser, mini) {
  const page = await browser.newPage({ viewport: { width: 390, height: 700 }, hasTouch: true });
  page.setDefaultTimeout(5000);
  await page.addInitScript(() => localStorage.setItem('token', 'fixture'));
  await page.context().route('**/*', route => route.abort());
  const view = { can_edit: true, has_override: false, effective: config, device_default: config };
  await routePlayer(page.context(), {}, { player_controls: view });
  await loadFrame(page, mini);
  await (await checkToggle(page, false)).click();
  const key = id => page.locator('[data-control="' + id + '"]');
  await enableTalk(page);
  const talk = page.getByText('按住说话');
  const commands = () => page.evaluate(() => window.commands);
  const dialog = page.locator('dialog[open]');
  await page.clock.install();
  const failures = [];
  const checkTalking = async (id, stage) => {
    const state = await page.evaluate(() => ({
      focused: document.activeElement.matches('.player-controls .talking'),
      talking: !!document.querySelector('.talking[aria-pressed=true]'),
      disabled: document.querySelectorAll('[data-control]:disabled').length,
      lit: document.querySelectorAll('[data-control]:enabled:active,[data-control][aria-pressed=true]').length,
      commands: window.commands.length,
      dialog: !!document.querySelector('dialog[open]'),
    }));
    if (!state.focused || !state.talking || state.disabled !== 12 || state.lit || state.commands || state.dialog)
      failures.push([id, stage, state]);
  };
  for (const id of ['k4', 'k5', 'dpad_up', 'dpad_right', 'dpad_down', 'dpad_left',
    'center', 'k6', 'k7', 'k1', 'k2', 'k3']) {
    await talk.focus();
    await page.keyboard.down('Space');
    await page.getByText('按住中').waitFor();
    assert.equal(await page.locator('[data-control]:disabled').count(), 12);
    const r = await key(id).boundingBox();
    await page.mouse.move(r.x + r.width / 2, r.y + r.height / 2);
    const n = (await commands()).length;
    await page.mouse.down();
    const hold = id.startsWith('dpad_') ? config.dpad.mode === 'hold'
      : config.keys.find(k => k.slot === id)?.mode === 'hold';
    if (hold) {
      await checkTalking(id, 'down');
      await page.waitForTimeout(320);
      await checkTalking(id, 'held');
    } else {
      await talk.waitFor();
      assert.equal(await key(id).isEnabled(), true);
    }
    await page.clock.fastForward(280);
    await page.mouse.up();
    if (hold) await checkTalking(id, 'up');
    await page.keyboard.up('Space');
    await talk.waitFor();
    assert.equal(await page.locator('[data-control]:enabled').count(), 12);
    if (hold) {
      await page.mouse.down();
      await page.mouse.up();
      await page.clock.fastForward(280);
      const actions = await page.evaluate(() => window.commands.splice(0).map(c => [c.control, c.action]));
      assert.deepEqual(actions, [[id, 'hold_start'], [id, 'hold_stop']]);
    }
    if (await dialog.count()) {
      failures.push(id + ' dialog');
      await page.keyboard.press('Escape');
    }
    for (const c of (await commands()).slice(n)) failures.push([id, c.control, c.action, c.value]);
  }
  await page.clock.fastForward(280);
  assert.deepEqual(failures, []);
  assert.deepEqual(await commands(), []);

  const cdp = await page.context().newCDPSession(page);
  const touch = (type, ...touchPoints) => cdp.send('Input.dispatchTouchEvent', { type, touchPoints });
  const point = async (button, id) => {
    const r = await button.boundingBox();
    return { x: r.x + r.width / 2, y: r.y + r.height / 2, id };
  };
  await talk.focus();
  await page.keyboard.down('Space');
  await page.getByText('按住中').waitFor();
  await page.keyboard.press('Tab');
  await talk.waitFor();
  assert.equal(await page.getByRole('button', { name: /静音中/ }).evaluate(el => el === document.activeElement), true);
  await page.keyboard.up('Space');
  assert.equal(await page.locator('[data-control]:enabled').count(), 12);

  await talk.focus();
  await page.keyboard.down('Space');
  await page.getByText('按住中').waitFor();
  await page.evaluate(() => window.dispatchEvent(new Event('blur')));
  await talk.waitFor();
  await page.keyboard.up('Space');
  assert.equal(await page.locator('[data-control]:enabled').count(), 12);

  const mic = await point(talk, 1);
  const skill = await point(key('k1'), 2);
  await touch('touchStart', mic);
  await page.getByText('按住中').waitFor();
  await touch('touchStart', mic, skill);
  await page.clock.fastForward(280);
  assert.equal(await page.locator('[data-control]:disabled').count(), 12);
  await touch('touchEnd');
  await talk.waitFor();
  await page.clock.fastForward(280);
  assert.deepEqual(await commands(), []);

  const k4 = await point(key('k4'), 1);
  await touch('touchStart', k4);
  await touch('touchCancel');
  await page.mouse.click(k4.x, k4.y);
  await page.touchscreen.tap(k4.x, k4.y);
  await key('k3').press('Enter');
  await key('k4').press('Space');
  await key('center').evaluate(el => el.click());
  await key('k2').press('Enter');
  await dialog.getByText('确定', { exact: true }).click();
  assert.deepEqual((await commands()).map(c => c.control), ['k4', 'k4', 'k3', 'k4', 'center', 'k2']);

  await page.mouse.move(k4.x, k4.y);
  await page.mouse.down();
  await page.evaluate(() => window.remoteClose());
  await page.getByRole('button', { name: '重新连接' }).waitFor();
  await page.mouse.up();
  await page.clock.fastForward(280);
  assert.equal((await commands()).length, 6);
  assert.equal(await dialog.count(), 0);
  console.log('disabled gestures', mini ? 'mini' : 'web', '12 keys, touch, activation, disconnect passed');
  await page.close();
}

async function hardwareInput(browser, mini, mode) {
  const page = await browser.newPage({ ...devices['iPhone 13'], viewport: { width: 390, height: 664 } });
  page.setDefaultTimeout(6000);
  const engine = browser.browserType().name();
  try {
    await page.addInitScript(() => localStorage.setItem('token', 'fixture'));
    await page.context().route('**/*', route => route.abort());
    const effective = structuredClone(config);
    effective.default_collapsed = false;
    effective.dpad.mode = mode;
    await routePlayer(page.context(), {}, {
      player_controls: { can_edit: true, effective, device_default: config },
    });
    await loadFrame(page, mini);
    const ids = await page.locator('[data-control]').evaluateAll(nodes => nodes.map(el => el.dataset.control));
    assert.equal(ids.length, 12);
    const key = id => page.locator('[data-control=' + id + ']');
    const dialog = page.locator('dialog[open]');
    const hold = id => id === 'k1' || (mode === 'hold' && id.startsWith('dpad_'));
    const drain = () => page.evaluate(() => window.commands.splice(0).map(c => [c.control, c.action]));
    const point = async (el, id) => {
      const r = await el.boundingBox();
      return { x: r.x + r.width / 2, y: r.y + r.height / 2, id };
    };
    if (mode === 'hold') {
      const shot = name => page.locator('.wheel').screenshot({
        path: path.join(evidence, [engine, mini ? 'mini' : 'web', name].join('-') + '.png'),
      });
      // Chromium touch can lose :active before the first ping. WebKit only exposes taps.
      const cdp = engine === 'chromium' ? await page.context().newCDPSession(page) : null;
      for (const id of ids.filter(id => id.startsWith('dpad_'))) {
        const el = key(id);
        const p = await point(el, 1);
        if (cdp) await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [p] });
        else {
          await page.mouse.move(p.x, p.y);
          await page.mouse.down();
        }
        await page.waitForFunction(() => window.commands.at(-1)?.action === 'hold_ping');
        assert.deepEqual(await el.evaluate(node => {
          const css = getComputedStyle(node);
          return [css.webkitTapHighlightColor, css.backgroundColor, css.clipPath.startsWith('polygon(')];
        }), ['rgba(0, 0, 0, 0)', 'rgb(7, 133, 71)', true]);
        await shot(id);
        if (cdp) await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
        else await page.mouse.up();
        await page.waitForTimeout(320);
        const packets = await drain();
        assert.deepEqual(packets[0], [id, 'hold_start']);
        assert.deepEqual(packets.at(-1), [id, 'hold_stop']);
        assert.ok(packets.slice(1, -1).every(([key, action]) => key === id && action === 'hold_ping'));
        assert.notEqual(await el.evaluate(node => getComputedStyle(node).backgroundColor), 'rgb(7, 133, 71)');
      }
      await shot('dpad-released');
      await page.keyboard.press('Tab');
      await key('dpad_up').focus();
      assert.ok(await key('dpad_up').evaluate(node =>
        node.matches(':focus-visible') && getComputedStyle(node, '::after').outlineStyle === 'solid'));
      await shot('dpad-focus');
    }
    for (const input of ['touch', 'mouse', 'Enter', 'Space']) {
      const activate = async el => {
        if (input === 'touch') return el.tap();
        if (input === 'mouse') return el.click();
        await el.press(input);
      };
      for (const id of ids) {
        await activate(key(id));
        if (id === 'k2') {
          await dialog.waitFor();
          assert.deepEqual(await drain(), []);
          await activate(dialog.getByText('取消', { exact: true }));
          await dialog.waitFor({ state: 'detached' });
          assert.deepEqual(await drain(), []);
          await activate(key(id));
          await dialog.waitFor();
          assert.deepEqual(await drain(), []);
          await activate(dialog.locator('.primary'));
          await dialog.waitFor({ state: 'detached' });
        }
        assert.deepEqual(await drain(), hold(id)
          ? [[id, 'hold_start'], [id, 'hold_stop']] : [[id, 'click']], [engine, mini, mode, input, id].join('/'));
      }
    }

    const k3 = await point(key('k3'), 2);
    for (let i = 0; i < 3; i++) await page.touchscreen.tap(k3.x, k3.y);
    await page.waitForTimeout(350);
    // Inject delayed compatibility clicks independently of the browser's real taps.
    await key('k3').evaluate(el => {
      for (const pointerId of [1, 0, -1])
        el.dispatchEvent(new PointerEvent('click', { bubbles: true, detail: 1, pointerType: 'mouse', pointerId }));
      el.dispatchEvent(new MouseEvent('click', { bubbles: true, detail: 1 }));
    });
    assert.deepEqual(await drain(), Array(3).fill(['k3', 'click']));

    await enableTalk(page);
    const talk = page.locator('.player-controls button').first();
    const startTalk = async () => {
      await talk.focus();
      await page.keyboard.down('Space');
      await page.locator('.talking').waitFor();
      assert.equal(await page.locator('[data-control]:disabled').count(), 12);
    };
    for (const id of ids) {
      const p = await point(key(id), 1);
      await startTalk();
      await page.mouse.move(p.x, p.y);
      await page.mouse.down();
      if (hold(id)) assert.ok(await talk.evaluate(el => el === document.activeElement && el.matches('.talking')));
      await page.keyboard.up('Space');
      assert.ok(await key(id).isEnabled());
      await page.mouse.up();
      assert.equal(await dialog.count(), 0);
      assert.deepEqual(await drain(), [], id);
      await startTalk();
      // WebKit exposes tap only. Simulate losing focus between real touch down and release.
      await page.evaluate(() => {
        window.enabledOnRelease = false;
        window.addEventListener('pointerdown', () => document.activeElement.blur(), { once: true });
        window.addEventListener('pointerup', e => {
          window.enabledOnRelease = e.target.matches('[data-control]:enabled');
        }, { once: true, capture: true });
      });
      await page.touchscreen.tap(p.x, p.y);
      assert.ok(await page.evaluate(() => window.enabledOnRelease), id);
      await page.keyboard.up('Space');
      assert.ok(await key(id).isEnabled());
      assert.equal(await dialog.count(), 0);
      assert.deepEqual(await drain(), [], id);
    }
    // An unrelated pointer cannot consume a valid start, even on the same button.
    await key('k3').evaluate(el => {
      const r = el.getBoundingClientRect();
      const send = (type, pointerId) => el.dispatchEvent(new PointerEvent(type, {
        pointerType: 'touch', pointerId, bubbles: true, clientX: r.x + 10, clientY: r.y + 10,
      }));
      send('pointerdown', 45);
      send('pointerup', 46);
      send('pointercancel', 45);
      send('pointerup', 45);
    });
    assert.deepEqual(await drain(), []);
    if (engine === 'chromium') {
      for (const selector of ['.player-body', '.hardware']) {
        await startTalk();
        await page.locator(selector).click({ position: { x: 20, y: 3 } });
        await page.locator('.talking').waitFor({ state: 'detached' });
        await page.keyboard.up('Space');
        assert.deepEqual(await drain(), []);
      }
      const cdp = await page.context().newCDPSession(page);
      const touch = (type, ...touchPoints) => cdp.send('Input.dispatchTouchEvent', { type, touchPoints });
      for (const id of ids) {
        const p = await point(key(id), 1);
        await startTalk();
        await touch('touchStart', p);
        if (hold(id)) assert.ok(await talk.evaluate(el => el === document.activeElement && el.matches('.talking')));
        await page.keyboard.up('Space');
        assert.ok(await key(id).isEnabled());
        await touch('touchEnd');
        assert.equal(await dialog.count(), 0);
        assert.deepEqual(await drain(), [], id);
      }
      const mic = await point(talk, 1);
      for (const id of ids) {
        const p = await point(key(id), 2);
        await touch('touchStart', mic);
        await page.locator('.talking').waitFor();
        assert.ok(await key(id).isDisabled());
        await touch('touchStart', mic, p);
        await touch('touchEnd', mic);
        assert.ok(await key(id).isEnabled());
        await touch('touchEnd');
        assert.equal(await dialog.count(), 0);
        assert.deepEqual(await drain(), [], id);
      }
      const k1 = await point(key('k1'), 1);
      await touch('touchStart', k1);
      await touch('touchStart', k1, k3);
      await touch('touchEnd', k3);
      await page.waitForFunction(() => window.commands.at(-1)?.action === 'hold_ping');
      await touch('touchEnd');
      const packets = await drain();
      assert.deepEqual(packets.filter(([, a]) => a !== 'hold_ping'),
        [['k1', 'hold_start'], ['k3', 'click'], ['k1', 'hold_stop']]);
      for (const p of [k1, k3]) {
        await touch('touchStart', p);
        await touch('touchMove', { ...p, x: 10, y: 10 });
        await page.waitForTimeout(300);
        assert.deepEqual(await drain(), p === k1 ? [['k1', 'hold_start'], ['k1', 'hold_stop']] : []);
        await touch('touchEnd');
        assert.deepEqual(await drain(), []);
      }
    }
    console.log(engine, mini ? 'mini' : 'web', mode, '12 controls, touch/mouse/keyboard, disabled gestures passed');
  } finally {
    await page.close();
  }
}

async function overlappingConfirm(browser, mini, width, height, id) {
  const page = await browser.newPage({ ...devices['iPhone 13'], deviceScaleFactor: 1, viewport: { width, height } });
  page.setDefaultTimeout(5000);
  try {
    const effective = structuredClone(config);
    effective.default_collapsed = false;
    effective.dpad.visible = id !== 'k2';
    if (width === 640) {
      effective.center.visible = false;
      for (const k of effective.keys.slice(3)) k.visible = false;
    }
    (id === 'center' ? effective.center : effective.keys.find(k => k.slot === id)).mode = 'confirm';
    await page.addInitScript(() => localStorage.setItem('token', 'fixture'));
    await page.context().route('**/*', route => route.abort());
    await routePlayer(page.context(), {}, {
      player_controls: { can_edit: width !== 568 || id !== 'k2', effective, device_default: config },
    });
    if (width === 640 || (mini && id === 'k4')) await page.route('**/v1/config/language.js', route => route.fulfill({
      contentType: 'text/javascript',
      body: 'window.WebLanguageConfig={default:"zh-CN",allow_switch:true};' +
        fs.readFileSync(path.join(__dirname, '../../thing-connect/internal/webui/runtime.js'), 'utf8'),
    }));
    await loadFrame(page, mini);
    const key = page.locator('[data-control=' + id + ']');
    const dialog = page.locator('dialog[open]');
    const ok = dialog.locator('.primary');
    const cancel = dialog.getByText('取消', { exact: true });
    const commands = () => page.evaluate(() => window.commands.map(c => [c.control, c.action]));
    const r = await key.boundingBox();
    const checkOpen = async () => {
      await page.waitForTimeout(350);
      assert.deepEqual(await commands(), []);
      assert.equal(await dialog.count(), 1);
    };
    if (width === 640) {
      await page.touchscreen.tap(472, mini ? 215 : 220);
      await checkOpen();
    } else {
      await key.click();
    }
    // On narrow landscape displays K4 covers Cancel instead of Confirm.
    const overlapping = width === 400 ? cancel : ok;
    const b = await overlapping.boundingBox();
    const x = Math.round((Math.max(r.x, b.x) + Math.min(r.x + r.width, b.x + b.width)) / 2);
    const y = Math.round((Math.max(r.y, b.y) + Math.min(r.y + r.height, b.y + b.height)) / 2);
    const hit = (el, x, y) => el.evaluate((node, [x, y]) => document.elementFromPoint(x, y) === node, [x, y]);
    console.log('overlap', browser.browserType().name(), mini, width, id, x, y);
    assert.ok(await hit(overlapping, x, y));
    await cancel.tap();
    await dialog.waitFor({ state: 'detached' });
    if (width === 640) {
      await page.touchscreen.tap(x, y);
      await checkOpen();
      const pointer = (el, type, pointerId, outside = false) => el.evaluate((node, args) => {
        const box = node.getBoundingClientRect();
        node.dispatchEvent(new PointerEvent(args.type, {
          bubbles: true, pointerId: args.pointerId, pointerType: 'touch',
          clientX: args.outside ? 0 : box.x + 15, clientY: box.y + 15,
        }));
      }, { type, pointerId, outside });
      for (const [a, b] of [[ok, cancel], [cancel, ok]]) {
        await pointer(a, 'pointerdown', 31);
        await pointer(b, 'pointerup', 31);
        await pointer(a, 'pointerdown', 32);
        await pointer(a, 'pointermove', 32, true);
        await pointer(a, 'pointerup', 32);
        await pointer(a, 'pointerdown', 33);
        await pointer(a, 'pointerup', 34);
        await pointer(a, 'pointercancel', 33);
        await pointer(a, 'pointerup', 33);
      }
      await pointer(ok, 'pointerdown', 35);
      await cancel.press('Space');
      await dialog.waitFor({ state: 'detached' });
      await page.mouse.click(x, y);
      await pointer(ok, 'pointerup', 35);
      await checkOpen();
      await cancel.evaluate(node => node.click());
      await dialog.waitFor({ state: 'detached' });
    }
    for (const accept of [false, true]) {
      assert.ok(await hit(key, x, y));
      await page.touchscreen.tap(x, y);
      await checkOpen();
      for (const el of [ok, cancel]) await el.evaluate(node => {
        node.dispatchEvent(new MouseEvent('click', { bubbles: true, detail: 1 }));
        for (const pointerId of [1, 2, 0, -1])
          node.dispatchEvent(new PointerEvent('click', { bubbles: true, detail: 1, pointerId }));
      });
      assert.deepEqual(await commands(), []);
      assert.equal(await dialog.count(), 1);
      await (accept ? ok : cancel).tap();
      await dialog.waitFor({ state: 'detached' });
      assert.deepEqual(await commands(), accept ? [[id, 'click']] : []);
    }
  } finally {
    await page.close();
  }
}

async function hardwareMatrix(engine) {
  const browser = await engine.launch();
  try {
    for (const mini of [false, true]) {
      for (const [width, height, id] of [
        [640, 360, 'k2'], [568, 320, 'k2'], [568, 320, 'center'], [844, 390, 'k4'], [400, 320, 'k4'],
      ]) await overlappingConfirm(browser, mini, width, height, id);
      for (const mode of ['hold', 'click']) await hardwareInput(browser, mini, mode);
    }
  } finally {
    await browser.close();
  }
}

(async () => {
  await hardwareMatrix(webkit);
  await hardwareMatrix(chromium);
  const browser = await chromium.launch({ args: ['--no-sandbox'] });
  try {
    for (const mini of [false, true]) {
      for (const [width, height, bottom = 0] of [[390, 844], [390, 700], [320, 568, 34], [568, 320], [1440, 900]]) {
        for (const legacy of [false, true]) await hiddenOnEntry(browser, mini, width, height, bottom, legacy);
      }
      await ownerPreference(browser, mini);
    }
    await disabledGestures(browser, false);
    await disabledGestures(browser, true);
    await initialCanvas(browser);
    for (const labels of ['long', 'wide']) {
      await run(browser, false, false, labels);
      await run(browser, true, false, labels);
    }
    await run(browser, true, false);
    await run(browser, false, true);
    await run(browser, false, false);
  } finally {
    await browser.close();
  }
})();
