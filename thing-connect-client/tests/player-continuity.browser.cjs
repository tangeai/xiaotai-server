// Ordinary bundle only. Keep packet observations constant-size during long runs.
const assert = require('node:assert/strict');
const { chromium } = require('playwright');
const { app, routePlayer } = require('./player-transport.cjs');

async function run(browser, mini, reason) {
  const page = await browser.newPage({ viewport:{width:390,height:844}, hasTouch:true });
  const cdp = await page.context().newCDPSession(page);
  page.setDefaultTimeout(9000);
  try {
    await routePlayer(page.context(), {up_video_mt:[]});
    await page.addInitScript(()=>{
      localStorage.setItem('token','fixture');
      window.stats = {valid:0,invalid:0,requests:0,events:0};
      window.packets = {push([time,id,size]) {
        if (id===14 && size>12) window.stats.valid++;
        else window.stats.invalid++;
        window.stats.last = time;
      }};
      const capture = navigator.mediaDevices.getUserMedia.bind(navigator.mediaDevices);
      navigator.mediaDevices.getUserMedia = async options=>{
        window.stats.requests++;
        const stream = await capture(options);
        window.track = stream.getAudioTracks()[0];
        window.track.addEventListener('ended',()=>window.stats.events++);
        return stream;
      };
    });
    await page.goto(app+'/player?device_id=one'+(mini?'&source=miniprogram#mini_token=fixture':''));
    await page.waitForFunction(()=>!!window.feed);
    await page.evaluate(()=>window.feed(10,2,new Uint8Array(320)));
    const talk = page.locator('.talk');
    await talk.tap();
    await page.locator('.consent .primary').tap();
    await page.waitForFunction(()=>window.stats.valid>=5);
    const sample = async phase=>{
      await cdp.send('HeapProfiler.collectGarbage');
      const {backingStorageSize} = await cdp.send('Runtime.getHeapUsage');
      const data = await page.evaluate(()=>({
        ...window.stats, now:performance.now(), track:window.track.readyState, calls:window.inputCalls,
        on:!!document.querySelector('#on-air'),
      }));
      console.log(JSON.stringify({mini,reason,phase,backingStorageSize,...data}));
      assert.equal(data.invalid,0);
      assert.equal(data.requests,1);
      return data;
    };
    let before = await sample('started');
    if (reason==='long') {
      for (let i=1; i<=12; i++) {
        await page.waitForTimeout(15000);
        const current = await sample(i*15+'s');
        assert.ok(current.valid > before.valid && current.now-current.last < 1500);
        assert.equal(current.track,'live');
        before = current;
      }
    }
    if (reason==='ended' || reason==='silent-loss') {
      await page.evaluate(signal=>{
        window.track.stop();
        if (signal) window.track.dispatchEvent(new Event('ended'));
      },reason==='ended');
      await page.waitForTimeout(500);
      const loss = await sample('lost');
      await page.waitForTimeout(2000);
      const later = await sample('lost+2s');
      assert.equal(later.track,'ended');
      assert.equal(later.valid,loss.valid);
      assert.equal(later.events,Number(reason==='ended'));
      // Record the SDK visibility gap, then request cleanup explicitly if needed.
      if (later.on) await talk.tap();
    } else if (reason==='long') await talk.tap();
    else await page.evaluate(reason=>{
      if (reason==='disconnect') window.remoteClose();
      if (reason==='pagehide') window.dispatchEvent(new Event('pagehide'));
      if (reason==='hidden') {
        Object.defineProperty(document,'hidden',{configurable:true,value:true});
        document.dispatchEvent(new Event('visibilitychange'));
      }
    },reason);
    const stop = await sample('stop');
    if (reason==='hidden') await page.evaluate(()=>{
      delete document.hidden;
      document.dispatchEvent(new Event('visibilitychange'));
    });
    await page.waitForTimeout(1500);
    const after = await sample('stop+1.5s');
    assert.ok(stop.valid>=5 && stop.valid===after.valid);
    assert.equal(after.track,'ended');
    assert.equal(after.on,false);
    assert.deepEqual(after.calls,['setOptions','start','attach','detach','stop']);
  } finally { await page.close(); }
}
(async()=>{
  const browser=await chromium.launch({args:['--use-fake-device-for-media-stream','--use-fake-ui-for-media-stream']});
  try {
    const reasons = process.env.PLAYER_LONG==='1' ? ['long'] : ['hidden','pagehide','disconnect','ended','silent-loss'];
    for (const reason of reasons) await Promise.all([false,true].map(mini=>run(browser,mini,reason)));
  } finally { await browser.close(); }
})();
