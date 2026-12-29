// Positive acceptance must run against dist/player, never an injected input.

const { chromium } = require('playwright');
const assert = require('node:assert/strict');
const { app, routePlayer } = require('./player-transport.cjs');

async function check(browser, mini) {
  const page = await browser.newPage({ viewport: {width:390,height:844}, hasTouch:true });
  page.setDefaultTimeout(6000);
  try {
    await routePlayer(page.context(), { up_video_mt: [] });
    await page.addInitScript(() => {
      localStorage.setItem('token','fixture');
      window.packets = [];
      window.tracks = [];
      const capture = navigator.mediaDevices.getUserMedia.bind(navigator.mediaDevices);
      navigator.mediaDevices.getUserMedia = async options => {
        const stream = await capture(options);
        window.tracks.push(...stream.getAudioTracks());
        return stream;
      };
    });
    await page.goto(app+'/player?device_id=one'+(mini?'&source=miniprogram#mini_token=fixture':''));
    await page.waitForFunction(() => !!window.feed);
    await page.evaluate(() => window.feed(10,2,new Uint8Array(320)));
    const button = page.locator('.talk:enabled');
    await button.tap();
    await page.locator('.consent .primary').tap();
    await page.locator('#on-air').waitFor();
    const state = () => page.evaluate(() => ({
      packets:window.packets.length, valid:window.packets.filter(([,id,n])=>id===14 && n>12).length,
      tracks:window.tracks.map(t=>t.readyState), on:!!document.querySelector('#on-air'),
      calls:window.inputCalls || [], hint:document.querySelector('#talk-hint')?.innerText,
    }));
    await page.waitForTimeout(1500);
    const first = await state();
    await page.mouse.move(0,0);
    await page.locator('[aria-expanded]').tap();
    await page.locator('[data-control=k1]').tap();
    assert.equal(await page.evaluate(()=>window.commands.at(-1).control),'k1');
    await page.waitForTimeout(1000);
    const during = await state();
    await button.tap();
    const stop = await state();
    await page.waitForTimeout(1500);
    const after = await state();
    console.log(JSON.stringify({mini,first,during,stop,after}));
    assert.ok(first.valid > 0 && during.valid > first.valid, 'Expected sustained stream 14 audio packets');
    assert.equal(during.packets, during.valid);
    assert.ok(first.on && during.on);
    assert.deepEqual(during.tracks,['live']);
    assert.ok(stop.packets > 0 && after.packets === stop.packets, 'Expected an active stream to stop');
    assert.equal(after.on,false);
    assert.deepEqual(after.tracks,['ended']);
    assert.deepEqual(after.calls,['setOptions','start','attach','detach','stop']);
    await button.tap();
    await page.waitForFunction(n=>window.packets.length>n+5,after.packets);
    const reopened = await state();
    assert.ok(reopened.valid>after.valid+5 && reopened.on);
    await button.tap();
    const secondStop = await state();
    await page.waitForTimeout(600);
    const final = await state();
    console.log(JSON.stringify({mini,reopened,secondStop,final}));
    assert.equal(final.packets,secondStop.packets);
    assert.deepEqual(final.tracks,['ended','ended']);
    assert.equal(final.on,false);
  } finally { await page.close(); }
}

(async () => {
  const browser = await chromium.launch({args:['--use-fake-device-for-media-stream','--use-fake-ui-for-media-stream']});
  try {
    const outcomes = await Promise.allSettled([false,true].map(mini=>check(browser, mini)));
    const errors = outcomes.filter(o=>o.status==='rejected').map(o=>o.reason);
    if (errors.length) throw new AggregateError(errors,'Ordinary player talk acceptance failed');
  } finally { await browser.close(); }
})();
