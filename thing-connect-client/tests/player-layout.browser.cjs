const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const { app, routePlayer } = require('./player-transport.cjs');
const evidence = path.resolve(__dirname, '../../output/talk239');
const frame = fs.readFileSync(path.join(__dirname, 'fixtures/640x480.h264')).toString('base64');

async function check(browser, mini, language, width, height, fault) {
  const page = await browser.newPage({ viewport: { width, height }, hasTouch: true });
  page.setDefaultTimeout(6000);
  const id = [mini ? 'mini' : 'h5', language, width + 'x' + height].join('-');
  const shot = state => page.screenshot({ path: path.join(evidence, fault ? 'recorder' : 'regular', id + '-' + state + '.png') });
  const actions = page.locator('.player-controls button');
  const row = () => actions.evaluateAll(nodes => nodes.map(el => {
    const { x, y, width, height } = el.getBoundingClientRect();
    return { x, y, width, height };
  }));
  const en = language === 'en';
  const toggle = page.locator('[aria-expanded]');
  const talk = page.locator('.talk');
  const checkMic = async sending => {
    const paths = locator => locator.locator('svg path').evaluateAll(nodes => nodes.map(node => node.outerHTML));
    const mic = await paths(talk);
    assert.equal(mic.length, sending ? 1 : 2);
    if (sending) assert.deepEqual(mic, await paths(page.locator('#on-air')));
    else assert.equal(mic[1], (await paths(actions.first()))[1]);
  };
  const drain = () => page.evaluate(() => window.commands.splice(0).map(
    ({control, action, field, value}) => [control, action, field, value]));
  try {
    await page.addInitScript(() => {
      localStorage.setItem('token', 'fixture');
      window.packets = [];
      window.tracks = [];
      window.probes = 0;
      const get = navigator.mediaDevices.getUserMedia.bind(navigator.mediaDevices);
      navigator.mediaDevices.getUserMedia = async options => {
        window.probes++;
        if (window.reject) throw new DOMException('denied', 'NotAllowedError');
        if (window.delay) await new Promise(resolve => { window.grant = resolve; });
        const stream = await get(options);
        window.tracks.push(...stream.getTracks());
        return stream;
      };
    });
    await routePlayer(page.context(), { aspect_ratio: '4:3' }, {
      device_name: en ? 'Living room · Camera 01234567890123456789' : '客厅 · 摄像头 01234567890123456789',
    }, language, fault ? 'player-layout-fault' : 'player');
    await page.goto(app + '/player?device_id=one' + (mini ? '&source=miniprogram#mini_token=fixture' : ''));
    await page.waitForFunction(() => !!window.feed);
    await shot('waiting');
    await page.evaluate(data => window.feed(11, 66, Uint8Array.from(atob(data), c => c.charCodeAt(0))), frame);
    await page.evaluate(() => document.fonts.ready);
    await page.locator('.talk:enabled').waitFor();
    assert.deepEqual(await actions.allTextContents(), en ? ['Unmute', 'Start talk', 'Show buttons'] : ['开启声音', '开启对讲', '显示按键']);
    assert.equal(await page.getByRole('status').textContent(), en ? 'Connected' : '已连接');
    await checkMic(false);
    const collapsed = await row();
    const stage = await page.locator('.player-stage').boundingBox();
    assert.ok(collapsed.every((b, i) => b.width >= 44 && b.height >= 44 &&
      b.y === collapsed[0].y && b.y >= stage.y + stage.height && (!i || b.x >= collapsed[i-1].x + collapsed[i-1].width)));
    await shot('collapsed');
    const resize = page.locator('.resize');
    await resize.tap();
    assert.ok((await page.locator('.player-stage').boundingBox()).height > stage.height);
    await shot('large');
    await resize.tap();
    await toggle.tap();
    const expanded = await row();
    assert.deepEqual(expanded, collapsed);
    await shot('expanded');
    const positions = await page.locator('[data-control]').evaluateAll(nodes => Object.fromEntries(nodes.map(el => {
      const r = el.getBoundingClientRect();
      return [el.dataset.control, [r.x + r.width / 2, r.y + r.height / 2]];
    })));
    const { k1,k2,k3,k4,k5,k6,k7,center,dpad_up,dpad_down,dpad_left,dpad_right } = positions;
    assert.ok(k4[0] === k5[0] && k6[0] === k7[0] && k4[1] < k5[1] && k6[1] < k7[1]);
    assert.ok(k4[0] < dpad_left[0] && dpad_left[0] < center[0] && center[0] < dpad_right[0] && dpad_right[0] < k6[0]);
    assert.ok(dpad_up[1] < center[1] && center[1] < dpad_down[1] && dpad_down[1] < k1[1]);
    assert.ok(k1[1] === k2[1] && k2[1] === k3[1] && k1[0] < k2[0] && k2[0] < k3[0] && k1[1] < height);
    assert.ok(dpad_up[1] > expanded[0].y + expanded[0].height);
    const mapping = {};
    for (const [key, point] of Object.entries(positions)) {
      await page.touchscreen.tap(...point);
      const direction = key.startsWith('dpad_');
      mapping[key] = await drain();
      assert.deepEqual(mapping[key], direction
        ? [[key, 'hold_start', 'dpad', key.slice(5)], [key, 'hold_stop', 'dpad', 'stop']]
        : [[key, 'click', key, key === 'center' ? 'reset' : '1']]);
    }
    await page.keyboard.down('ArrowLeft');
    await page.waitForFunction(() => window.commands.at(-1)?.action === 'hold_ping');
    await toggle.tap();
    const stop = await drain();
    assert.deepEqual(stop.map(c => c[1]).filter(a => a !== 'hold_ping'), ['hold_start', 'hold_stop']);
    assert.deepEqual(stop.at(-1), ['dpad_left', 'hold_stop', 'dpad', 'stop']);
    await page.waitForTimeout(550);
    await toggle.tap();
    await page.waitForTimeout(550);
    await page.keyboard.up('ArrowLeft');
    const afterReopen = await drain();
    assert.deepEqual(afterReopen, []);
    assert.deepEqual(await row(), collapsed);
    await toggle.tap();
    assert.equal(await page.evaluate(() => window.probes), 0);
    await actions.first().tap();
    assert.equal(await actions.first().getAttribute('aria-pressed'), 'true');
    await shot('speaker');
    await actions.first().tap();
    assert.equal(await page.evaluate(() => window.probes), 0);
    if (!fault) {
      await toggle.tap();
      const coords = () => page.locator('.player-controls button,[data-control]').evaluateAll(nodes => nodes.map(el => {
        const {x,y,width,height} = el.getBoundingClientRect();
        return [x,y,width,height];
      }));
      const before = await coords();
      assert.equal(before.length, 15);
      await talk.tap();
      await page.locator('.consent[open]').waitFor();
      await shot('consent');
      await page.locator('.consent button').first().tap();
      await page.waitForTimeout(600);
      assert.equal(await page.evaluate(() => window.probes),0);
      await talk.press('Enter');
      await page.locator('.consent .primary').tap();
      await page.waitForFunction(()=>window.packets.length>=5);
      assert.equal(await page.locator('#on-air').innerText(),en?'Talk on':'对讲中');
      await checkMic(true);
      assert.deepEqual(await coords(),before);
      await shot('active');
      await page.locator('[data-control=k1]').tap();
      await page.waitForFunction(n=>window.packets.length>n+4,await page.evaluate(()=>window.packets.length));
      await talk.tap();
      await page.locator('.talk:enabled').waitFor();
      const stopped = await page.evaluate(()=>window.packets.length);
      await page.waitForTimeout(600);
      const actual = await page.evaluate(()=>({requests:window.probes,calls:window.inputCalls,packets:window.packets.length,tracks:window.tracks.map(t=>t.readyState)}));
      assert.deepEqual(actual,{requests:1,calls:['setOptions','start','attach','detach','stop'],packets:stopped,tracks:['ended']});
      await checkMic(false);
      assert.deepEqual(await coords(),before);
      console.log(id,'ordinary',JSON.stringify({actual,before,after:await coords()}));
      await shot('stopped');
    } else {
      await page.evaluate(() => { window.delay = true; });
      await talk.tap();
      await page.locator('.consent .primary').tap();
      await page.waitForFunction(() => !!window.grant);
      assert.equal(await talk.locator('span').textContent(), en ? 'Starting…' : '开启中…');
      await shot('starting');
      assert.deepEqual(await row(), collapsed);
      await talk.tap();
      assert.equal(await talk.locator('span').textContent(), en ? 'Stopping…' : '关闭中…');
      await shot('stopping');
      assert.deepEqual(await row(), collapsed);
      await page.evaluate(() => { window.delay = false; window.grant(); });
      await page.locator('.talk:enabled').waitFor();
      const inspect = () => page.evaluate(() => ({
        calls:window.inputCalls, probes:window.probes, tracks:window.tracks.map(t => t.readyState), packets:window.packets.length,
      }));
      await page.waitForTimeout(500);
      const late = await inspect();
      console.log(id,'late',JSON.stringify(late));
      assert.deepEqual(late.tracks, ['ended']);
      assert.equal(late.packets, 0);
      await page.evaluate(() => { window.reject = true; });
      await talk.tap();
      await page.locator('#talk-hint').filter({hasText:en ? /Allow microphone/ : /权限被拒绝/}).waitFor();
      await shot('denied');
      await page.evaluate(() => { window.reject = false; });
      await talk.press('Enter');
      await page.locator('#talk-hint').filter({hasText:en ? /Cannot start talkback/ : /无法开启对讲/}).waitFor();
      await shot('attach-failed');
      assert.deepEqual(await row(), collapsed);
      const result = await inspect();
      console.log(id,'attach-failed',JSON.stringify(result));
      assert.deepEqual(result.tracks, ['ended','ended']);
      assert.equal(result.packets, 0);
      assert.equal(result.probes, 3);
      assert.ok(!result.calls.includes('attach'));
    }
    await page.evaluate(() => window.remoteClose());
    const reconnect = page.getByRole('button', {name:en ? 'Reconnect' : '重新连接'});
    await reconnect.waitFor();
    await shot('disconnect');
    await page.evaluate(() => { window.feed = undefined; });
    await reconnect.tap();
    await page.waitForFunction(() => !!window.feed);
    await page.evaluate(data => window.feed(11, 66, Uint8Array.from(atob(data), c => c.charCodeAt(0))), frame);
    await page.locator('.sound-toggle:enabled').waitFor();
    assert.equal(await page.locator('.notice,#talk-hint,#on-air').count(), 0);
    await shot('reconnected');
    console.log(JSON.stringify({id, fault, collapsed, expanded, positions, mapping, stop, afterReopen}));
  } finally { await page.close(); }
}

(async () => {
  await require('./player-input-fixture.cjs').fixture('player-layout-fault');
  const browser = await chromium.launch({args:['--use-fake-device-for-media-stream','--use-fake-ui-for-media-stream']});
  try {
    for (const fault of [false, true]) for (const mini of [false, true]) for (const language of ['zh-CN', 'en']) {
      await check(browser, mini, language, 320, 568, fault);
      await check(browser, mini, language, 390, 844, fault);
    }
  } finally { await browser.close(); }
})();
