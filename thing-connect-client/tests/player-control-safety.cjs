const assert = require('node:assert/strict');
const path = require('node:path');
const fs = require('node:fs');
const { app, routePlayer } = require('./player-transport.cjs');
const { defaults } = require('../player/controls.ts');

const output = path.resolve(__dirname, '../../output/playwright/issue-161');
const green = 'rgb(8, 122, 65)';

async function check(browser, width, height, language) {
  const engine = browser.browserType().name();
  const name = [engine, language, width + 'x' + height].join('-');
  const page = await browser.newPage({ hasTouch: true, viewport: { width, height } });
  page.setDefaultTimeout(6000);
  const effective = structuredClone(defaults);
  effective.default_collapsed = false;
  effective.center.mode = effective.keys[0].mode = 'hold';
  effective.keys[1].mode = 'confirm';
  const loc = selector => page.locator(selector);
  const shot = phase => page.screenshot({ path: path.join(output, name + '-' + phase + '.png') });
  async function modal(phase, selector, title) {
    const dialog = loc(selector);
    // Include the delayed compatibility mouse events after the opening touch.
    await page.waitForTimeout(350);
    await dialog.locator(title + ':focus').waitFor();
    await shot(phase);
    const result = await dialog.evaluate(el => {
      const buttons = [...el.lastElementChild.querySelectorAll('button')];
      const [a, b] = buttons.map(button => button.getBoundingClientRect());
      const overflow = [...el.querySelectorAll('p, strong, button, summary, label')].filter(node =>
        node.scrollWidth > node.clientWidth + 1 || node.scrollHeight > node.clientHeight + 1 ||
        node.getBoundingClientRect().right > innerWidth + 1 || node.getBoundingClientRect().left < -1);
      return {
        outline: getComputedStyle(document.activeElement).outlineStyle,
        equal: Math.abs(a.width - b.width) < 1 && Math.abs(b.left - a.right - 10) < 1,
        colors: [getComputedStyle(buttons[0]).color, getComputedStyle(buttons[1]).backgroundColor, getComputedStyle(buttons[1]).color],
        overflow: overflow.map(node => node.textContent),
      };
    });
    assert.deepEqual(result, { outline: 'none', equal: true, colors: ['rgb(20, 44, 41)', green, 'rgb(255, 255, 255)'], overflow: [] });
    // macOS WebKit uses Option+Tab to include buttons in keyboard navigation.
    await page.keyboard.press(engine === 'webkit' && process.platform === 'darwin' ? 'Alt+Tab' : 'Tab');
    assert.deepEqual(await dialog.evaluate(el => {
      const target = document.activeElement, css = getComputedStyle(target);
      return [el.contains(target), target.tagName, css.outlineStyle, css.outlineColor];
    }), [true, 'BUTTON', 'solid', green]);
    await shot(phase + '-tab');
  }
  const escape = async selector => {
    await page.keyboard.press('Escape');
    await loc(selector).waitFor({ state: 'hidden' });
  };
  try {
    await page.addInitScript(() => { localStorage.token = 'fixture'; });
    await routePlayer(page.context(), { up_video_mt: [] }, { player_controls: { can_edit: true, effective } }, language);
    await page.goto(app + '/player?device_id=one');
    await page.waitForFunction(() => !!window.feed);
    await page.evaluate(() => window.feed(10, 2, new Uint8Array(320)));
    await loc('.talk:enabled').tap();
    await modal('talk', '.consent[open]', '#consent-title');
    await escape('.consent[open]');
    await loc('[data-control=k2]').tap();
    await modal('key', '.control-confirm', '#question');
    await escape('.control-confirm');
    await loc('.hardware-card .hardware-title button').tap();
    await modal('drawer', '.drawer', 'strong');
    await loc('.drawer .hardware-title:last-child button:first-child').tap();
    await modal('reset', '.control-confirm', '#reset-question');
    await escape('.control-confirm');
    assert.equal(await loc('.drawer[open]').count(), 1);
    await escape('.drawer');
    if (width === 390) await safety(page, language, shot, engine);
    console.log(name, 'four touch titles, button geometry, Tab and Escape passed');
  } finally {
    await page.close();
  }
}

async function safety(page, language, shot, engine) {
  const key = id => page.locator('[data-control=' + id + ']');
  const drain = () => page.evaluate(() => window.commands.splice(0).map(c => [c.control, c.action]));
  const kb = page.keyboard;
  const ping = () => page.waitForFunction(() => window.commands.at(-1)?.action === 'hold_ping');
  const fail = index => page.evaluate(i => window.receipt({ ...window.commands.at(i), ok: false, message: 'hold not active' }), index);
  const held = async (id, value) => {
    await page.locator('[data-control=' + id + '][data-held=' + value + ']').waitFor();
    assert.equal(await key(id).evaluate(node => getComputedStyle(node).backgroundColor), value ? green : 'rgb(242, 245, 243)');
  };
  const toast = page.locator('.control-toast');
  await kb.press('ArrowUp');
  await fail(-1);
  assert.equal(await toast.count(), 0);
  await drain();
  await kb.down('ArrowUp');
  await ping();
  await fail(-1);
  await held('dpad_up', false);
  await toast.waitFor();
  assert.equal(await toast.textContent(), language === 'en'
    ? 'Control stopped automatically. Release and press again.' : '操作已自动停止，请松手后重按');
  await shot('interrupted');
  await drain();
  await page.waitForTimeout(480);
  await kb.up('ArrowUp');
  assert.deepEqual(await drain(), []);
  await kb.down('ArrowUp');
  await kb.down('ArrowRight');
  await kb.up('ArrowUp');
  await held('dpad_right', true);
  await ping();
  await kb.up('ArrowRight');
  const steps = (await drain()).filter(([, a]) => a !== 'hold_ping');
  assert.deepEqual(steps, [['dpad_up', 'hold_start'], ['dpad_right', 'hold_start'], ['dpad_right', 'hold_stop']]);

  const r = await page.locator('.wheel').boundingBox();
  const x = r.x + r.width / 2, y = r.y + r.height / 2;
  const cdp = engine === 'chromium' && await page.context().newCDPSession(page);
  const touch = (type, x, y) => cdp.send('Input.dispatchTouchEvent', { type, touchPoints: x ? [{ x, y, id: 1 }] : [] });
  if (cdp) await touch('touchStart', x, y - 40);
  else { await page.mouse.move(x, y - 40); await page.mouse.down(); }
  await held('dpad_up', true);
  for (const [dx, dy] of [[40, -40], [52, 0]]) {
    if (cdp) await touch('touchMove', x + dx, y + dy);
    else await page.mouse.move(x + dx, y + dy);
  }
  await held('dpad_right', true);
  await shot('slide');
  await ping();
  if (cdp) await touch('touchMove', x, y);
  else await page.mouse.move(x, y);
  await held('dpad_right', false);
  if (cdp) await touch('touchEnd');
  else await page.mouse.up();
  const slide = await drain();
  assert.deepEqual(slide.filter(([, a]) => a !== 'hold_ping'), steps);
  console.log(engine, language, 'slide', slide);
  for (const id of ['center', 'k1']) {
    await key(id).focus();
    for (const modifier of ['Meta', 'Alt', 'Control']) await kb.press(modifier + '+Enter');
    await key(id).dispatchEvent('keydown', { code: 'Space', isComposing: true });
    assert.deepEqual(await drain(), []);
    await kb.down('Space');
    await held(id, true);
    await shot(id);
    if (id === 'center') await kb.press('Meta');
    else await page.evaluate(() => window.dispatchEvent(new Event('scroll')));
    await kb.up('Space');
    assert.equal(await key(id).getAttribute('data-held'), 'false');
    assert.deepEqual((await drain()).filter(([, a]) => a !== 'hold_ping'), [[id, 'hold_start'], [id, 'hold_stop']]);
  }
  await kb.down('ArrowLeft');
  await ping();
  await page.evaluate(() => window.receipt({ ...window.commands[0], ok: false, message: '限位' }));
  await held('dpad_left', false);
  await kb.up('ArrowLeft');
  assert.equal(await toast.textContent(), '限位');
  assert.ok((await drain()).every(([, action]) => action !== 'hold_stop'));
  await page.mouse.move(x, y - 40);
  await page.mouse.down();
  await page.mouse.move(x, y - 81);
  await held('dpad_up', false);
  await page.mouse.up();
  assert.deepEqual((await drain()).filter(([, a]) => a !== 'hold_ping'), [['dpad_up', 'hold_start'], ['dpad_up', 'hold_stop']]);
  // TC-SRV-CTRL-006. Synthetic pointers have no browser capture.
  const pointer = (id, type, pointerId, dx, dy) => key(id).dispatchEvent(type, {
    pointerType: 'touch', pointerId, button: 0, clientX: x + dx, clientY: y + dy,
  });
  const release = (pointerId, type = 'pointerup') => page.evaluate(
    ([id, event]) => window.dispatchEvent(new PointerEvent(event, { pointerId: id })), [pointerId, type]);
  async function takeover() {
    await pointer('dpad_up', 'pointerdown', 41, 0, -40);
    await pointer('dpad_right', 'pointerdown', 42, 40, 0);
    await held('dpad_right', true);
  }
  const transitions = async () => (await drain()).filter(([, action]) => action !== 'hold_ping');
  const starts = [['dpad_up', 'hold_start'], ['dpad_right', 'hold_start']];
  for (const event of ['pointercancel', 'pointerup']) {
    await takeover();
    await pointer('dpad_left', 'pointermove', 41, -40, 0);
    await release(42, event);
    assert.deepEqual(await transitions(), [...starts, ['dpad_right', 'hold_stop']]);
    await held('dpad_right', false);
    await held('dpad_up', false);
    await pointer('dpad_up', 'pointermove', 41, 0, -40);
    await page.waitForTimeout(260);
    await pointer('dpad_down', 'pointermove', 41, 0, 40);
    await release(41);
    assert.deepEqual(await drain(), []);
  }
  await takeover();
  await release(41);
  assert.deepEqual(await transitions(), starts);
  await held('dpad_right', true);
  await ping();
  await release(42);
  assert.deepEqual(await transitions(), [['dpad_right', 'hold_stop']]);

  await key('k1').dispatchEvent('pointerdown', { button: 0, pointerId: 45 });
  await takeover();
  await release(42, 'pointercancel');
  await release(41);
  assert.deepEqual(await transitions(), [['k1', 'hold_start'], ...starts, ['dpad_right', 'hold_stop']]);
  await held('k1', true);
  await ping();
  assert.ok((await drain()).every(([id, action]) => id === 'k1' && action === 'hold_ping'));
  await release(45);
  assert.deepEqual(await transitions(), [['k1', 'hold_stop']]);
  await key('k1').dispatchEvent('pointerdown', { button: 0, pointerId: 51 });
  await held('k1', true);
  await key('k1').dispatchEvent('pointerout', { pointerId: 51 });
  await held('k1', false);
  await drain();
  await page.evaluate(() => { window.rejectControl = true; });
  await kb.down('ArrowUp');
  await page.waitForTimeout(450);
  await kb.up('ArrowUp');
  assert.deepEqual(await drain(), [['dpad_up', 'hold_start']]);
  assert.equal(await toast.textContent(), language === 'en'
    ? 'Control stopped automatically. Release and press again.' : '操作已自动停止，请松手后重按');
}

module.exports = async browser => {
  fs.mkdirSync(output, { recursive: true });
  for (const input of ['key', 'slide']) for (const drain of [true, false]) await busySwitch(browser, input, drain);
  for (const language of ['zh-CN', 'en']) {
    await latePing(browser, language);
    for (const [w, h] of [[320, 568], [390, 844], [1280, 800]]) await check(browser, w, h, language);
  }
};

async function openTimedPanel(page, language) {
  await page.addInitScript(() => { localStorage.token = 'fixture'; });
  await routePlayer(page.context(), { up_video_mt: [] }, {
    player_controls: { effective: { ...defaults, default_collapsed: false } },
  }, language);
  await page.goto(app + '/player?device_id=one');
  await page.waitForFunction(() => !!window.feed);
  await page.evaluate(() => window.feed(10, 2, new Uint8Array(320)));
  await page.locator('[data-control=dpad_up]:enabled').waitFor();
  await page.clock.install({ time: 100000 });
  await page.clock.pauseAt(101000);
}

async function latePing(browser, language) {
  const page = await browser.newPage({ viewport: { width: 390, height: 844 } });
  const engine = browser.browserType().name();
  try {
    await openTimedPanel(page, language);
    await page.evaluate(() => {
      const start = Date.now();
      window.timeline = [];
      window.notices = [];
      const log = (action, seq) => window.timeline.push([Date.now() - start, action, seq]);
      window.commands.push = function (command) {
        log(command.action, command.seq);
        if (command.action === 'hold_ping') setTimeout(() => {
          log('failure', command.seq);
          window.receipt({ ...command, ok: false, message: 'hold not active' });
        }, 310);
        return Array.prototype.push.call(this, command);
      };
      new MutationObserver(() => {
        const toast = document.querySelector('.control-toast');
        if (toast && toast !== window.lastToast) window.notices.push([Date.now() - start, toast.textContent]);
        window.lastToast = toast;
      }).observe(document.body, { childList: true, subtree: true });
    });
    const held = () => page.locator('[data-control=dpad_up]').getAttribute('data-held');
    await page.keyboard.down('ArrowUp');
    await page.clock.runFor(509);
    assert.equal(await held(), 'true');
    await page.clock.runFor(1);
    await page.locator('[data-control=dpad_up][data-held=false]').waitFor();
    const first = await held();
    await page.clock.runFor(860);
    const beforeRelease = await held();
    await page.keyboard.up('ArrowUp');
    await page.clock.runFor(500);
    const trace = await page.evaluate(() => ({ timeline: window.timeline, notices: window.notices }));
    const evidence = JSON.stringify({ engine, language, first, beforeRelease, ...trace });
    console.log('late-ping', evidence);
    fs.writeFileSync(path.join(output, engine + '-' + language + '-late-ping.json'), evidence);
    assert.equal(first, 'false');
    assert.equal(beforeRelease, 'false');
    assert.deepEqual(trace.timeline, [[0, 'hold_start', 1], [200, 'hold_ping', 2], [400, 'hold_ping', 3],
      [510, 'failure', 2], [710, 'failure', 3]]);
    assert.deepEqual(trace.notices, [[510, language === 'en'
      ? 'Control stopped automatically. Release and press again.' : '操作已自动停止，请松手后重按']]);
  } finally {
    await page.close();
  }
}

async function busySwitch(browser, input, drain) {
  const page = await browser.newPage({ viewport: { width: 390, height: 844 } });
  const engine = browser.browserType().name();
  try {
    await openTimedPanel(page, 'zh-CN');
    const box = await page.locator('.wheel').boundingBox();
    const x = box.x + box.width / 2, y = box.y + box.height / 2;
    if (input === 'key') await page.keyboard.down('ArrowUp');
    else {
      await page.mouse.move(x, y - 50);
      await page.mouse.down();
    }
    await page.clock.runFor(230);
    await page.evaluate(() => { window.commandChannel.bufferedAmount = 65537; });
    if (input === 'key') await page.keyboard.down('ArrowRight');
    else await page.mouse.move(x + 50, y);
    const snapshot = () => page.evaluate(() => ({
      events: window.commands.map(c => [c.ts - window.commands[0].ts, c.control, c.action]),
      held: [...document.querySelectorAll('[data-held=true]')].map(el => el.dataset.control),
      toast: document.querySelector('.control-toast')?.textContent,
    }));
    await page.locator('.control-toast').waitFor();
    const switched = await snapshot();
    if (drain) await page.evaluate(() => { window.commandChannel.bufferedAmount = 0; });
    await page.clock.runFor(420);
    if (input === 'key') {
      await page.keyboard.up('ArrowRight');
      await page.keyboard.up('ArrowUp');
    } else {
      await page.mouse.move(x, y - 50);
      await page.mouse.up();
    }
    await page.clock.runFor(650);
    const released = await snapshot();
    const evidence = JSON.stringify({ engine, input, drain, switched, released });
    console.log('busy-switch', evidence);
    fs.writeFileSync(path.join(output, [engine, input, drain ? 'drain' : 'full'].join('-') + '.json'), evidence);
    assert.deepEqual(switched.events, [[0, 'dpad_up', 'hold_start'], [200, 'dpad_up', 'hold_ping'], [230, 'dpad_up', 'hold_stop']]);
    assert.deepEqual(switched.held, []);
    assert.equal(switched.toast, '控制通道繁忙，请稍后重试');
    assert.deepEqual(released, switched);
  } finally {
    await page.close();
  }
}
