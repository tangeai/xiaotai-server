const assert = require('node:assert/strict');
const {withMic} = require('./player-audio-marker.cjs');

async function run(reason,{page,open,sample,state,stopped,shot,cdp,log,talk}) {
  await open();
  if (reason==='long') {
    const memory = async phase=>{
      await cdp.send('HeapProfiler.collectGarbage');
      const {backingStorageSize} = await cdp.send('Runtime.getHeapUsage');
      log(phase,{backingStorageSize,...await state(phase+'-state')});
    };
    await memory('initial');
    for (let i=1; i<=12; i++) {
      await sample('segment-'+i,15000);
      await memory('memory-'+i);
    }
    await stopped();
    await memory('released');
    return;
  }
  await sample('stable');
  if (reason==='ended' || reason==='silent-loss') {
    const at = await page.evaluate(signal=>{
      const before = {time:performance.now(),count:window.total};
      window.observed.stop();
      if (signal) window.observed.dispatchEvent(new Event('ended'));
      return before;
    },reason==='ended');
    await page.waitForTimeout(500);
    const early = await state('loss+500ms');
    await page.waitForTimeout(2500);
    const late = await state('loss+3000ms');
    log('automatic',{at,tail:late.count-at.count,badgeCleared:!late.badge,
      detach:late.calls.includes('detach'),stop:late.calls.includes('stop'),notice:late.hint});
    assert.equal(late.track,'ended');
    assert.equal(late.count,early.count);
    assert.equal(late.events,Number(reason==='ended'));
    await shot('before-manual');
    if (late.badge) {
      log('manual-close-required',{});
      await stopped();
    }
    await open();
    await sample('manual-restart');
    await shot('recovered');
    await stopped();
    return;
  }
  await stopped(async()=>{
    await page.evaluate(reason=>{
      if (reason==='disconnect') window.remoteClose();
      if (reason==='pagehide') window.dispatchEvent(new Event('pagehide'));
      if (reason==='hidden') {
        Object.defineProperty(document,'hidden',{configurable:true,value:true});
        document.dispatchEvent(new Event('visibilitychange'));
      }
    },reason);
    if (reason==='hidden') await page.evaluate(()=>{
      delete document.hidden;
      document.dispatchEvent(new Event('visibilitychange'));
    });
  });
}

(async()=>{
  const reasons = process.env.PLAYER_LONG==='1' ? ['long'] : ['hidden','pagehide','disconnect','ended','silent-loss'];
  for (const reason of reasons)
    await Promise.all([false,true].map(mini=>withMic(mini,reason,ctx=>run(reason,ctx))));
})();
