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
    const cleared = page.waitForFunction(() => !document.querySelector('#on-air,.talk-stop') &&
      window.inputCalls.includes('detach') && window.inputCalls.includes('stop') &&
      !document.querySelector('.talk').disabled && performance.now(), null, {timeout:3000});
    await page.waitForTimeout(500);
    const early = await state('loss+500ms');
    assert.ok((await (await cleared).jsonValue()) - at.time <= 3000);
    await page.waitForTimeout(Math.max(0,3000-(await page.evaluate(()=>performance.now())-at.time)));
    const late = await state('loss+3000ms');
    log('automatic',{at,tail:late.count-at.count,badgeCleared:!late.badge,
      detach:late.calls.includes('detach'),stop:late.calls.includes('stop'),notice:late.hint});
    assert.equal(late.track,'ended');
    assert.equal(late.count,early.count);
    assert.equal(late.events,Number(reason==='ended'));
    assert.equal(late.badge,false);
    assert.deepEqual(late.calls.slice(-2),['detach','stop']);
    assert.equal(late.hint,'对讲中断，请检查麦克风后重试');
    await shot('interrupted');
    await open();
    await sample('manual-restart');
    await shot('recovered');
    await stopped();
    return;
  }
  await stopped(async()=>{
    await page.evaluate(reason=>{
      if (reason==='disconnect') window.remoteClose();
      if (reason==='beforeunload') window.dispatchEvent(new Event('beforeunload'));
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
  const reasons = process.env.PLAYER_LONG==='1' ? ['long'] : ['hidden','beforeunload','pagehide','disconnect','ended','silent-loss'];
  for (const reason of reasons)
    await Promise.all([false,true].map(mini=>withMic(mini,reason,ctx=>run(reason,ctx))));
})();
