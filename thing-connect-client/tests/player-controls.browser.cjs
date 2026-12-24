const { chromium } = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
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
  default_collapsed: false,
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
async function run(browser, mini, guest) {
  const page = await browser.newPage({ viewport: { width: 390, height: 840 }, hasTouch: true });
  page.setDefaultTimeout(6000);
  await page.addInitScript(() => localStorage.setItem('token', 'fixture'));
  await page.route('https://res.wx.qq.com/**', (r) => r.abort());
  const effective = structuredClone(config);
  if (guest) {
    effective.dpad.visible = false;
    effective.default_collapsed = true;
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
  await page.goto(app + '/player?device_id=one' + (mini ? '&source=miniprogram#mini_token=fixture' : ''));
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
  const key = (id) => page.locator('[data-control="' + id + '"]');
  const edit = page.getByText('自定义', { exact: false });
  const cmds = () => page.evaluate(() => window.commands);
  if (guest) {
    await page.getByText('展开控制').click();
    assert.equal(await edit.count(), 0);
    assert.equal(await key('dpad_up').count(), 0);
    await key('k3').click();
    assert.equal((await cmds())[0].control, 'k3');
    await page.close();
    return;
  }
  assert.equal(await page.locator('[data-control]').count(), 12);
  for (const [width, height] of mini
    ? [
        [390, 840],
        [390, 700],
      ]
    : [
        [390, 840],
        [390, 700],
        [840, 390],
        [1440, 900],
      ]) {
    await page.setViewportSize({ width, height });
    await page.waitForTimeout(150);
    const video = await page.locator('#canvas').boundingBox();
    assert.ok(video.width > 0 && video.height > 0 && Math.abs(video.width / video.height - 16 / 9) < 0.01);
    const stage = await page.locator('.player-stage').boundingBox();
    const panel = await page.locator('.hardware').boundingBox();
    assert.ok(
      width < height
        ? stage.height >= height * 0.4 && stage.y + stage.height <= panel.y
        : stage.x + stage.width <= panel.x,
      JSON.stringify({ stage, panel }),
    );
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    assert.ok(panel.y + panel.height <= height + 1, JSON.stringify({ panel, width, height }));
    await page.screenshot({
      path: path.join(evidence, 'controls-' + (mini ? 'mini' : 'web') + width + 'x' + height + '.png'),
      fullPage: true,
    });
  }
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
  await page.getByText('收起控制').click();
  assert.equal(await key('center').count(), 0);
  await page.getByText('展开控制').click();
  await edit.click();
  await page.locator('summary').filter({ hasText: '中心键' }).click();
  await page.locator('details[open]').getByLabel('名称').fill('Test');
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
  const up = await point('dpad_up', 1),
    skill = await point('k1', 2);
  const touch = (type, ...touchPoints) => cdp.send('Input.dispatchTouchEvent', { type, touchPoints });
  await touch('touchStart', up);
  await touch('touchStart', up, skill);
  await page.waitForTimeout(320);
  await touch('touchEnd');
  for (const id of ['dpad_up', 'k1']) {
    const actions = (await cmds()).filter((c) => c.control === id).map((c) => c.action);
    assert.equal(actions[0], 'hold_start', actions);
    assert.ok(actions.includes('hold_ping'));
    assert.equal(actions.filter((a) => a === 'hold_stop').length, 1);
  }
  await touch('touchStart', up);
  await touch('touchCancel');
  assert.equal((await cmds()).at(-1).action, 'hold_stop');
  await page.evaluate(() => document.activeElement.blur());
  await page.keyboard.press('Space');
  assert.equal((await cmds()).at(-1).control, 'center');
  await page.keyboard.press('w');
  assert.equal((await cmds()).at(-1).control, 'dpad_up');
  for (const end of ['blur', 'hidden', 'confirm', 'drawer', 'collapse', 'talk', 'disconnect']) {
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
    if (end === 'collapse') await page.getByText('收起控制').click();
    if (end === 'talk') await page.getByText('按住说话').click();
    if (end === 'disconnect') await page.evaluate(() => window.remoteClose());
    assert.equal((await cmds()).at(-1).action, 'hold_stop', end);
    await page.keyboard.up('ArrowLeft');
    const n = (await cmds()).length;
    await page.waitForTimeout(280);
    assert.equal((await cmds()).length, n);
    if (end === 'collapse') await page.getByText('展开控制').click();
  }
  await page.close();
}
(async () => {
  const browser = await chromium.launch({ args: ['--no-sandbox'] });
  try {
    await run(browser, true, false);
    await run(browser, false, true);
    await run(browser, false, false);
  } finally {
    await browser.close();
  }
})();
