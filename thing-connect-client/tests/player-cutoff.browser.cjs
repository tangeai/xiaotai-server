const assert = require('node:assert/strict');
const {withMic} = require('./player-audio-marker.cjs');

async function check(mode,{page,open,sample,state,shot,log,talk}) {
  await open();
  await sample('live');
  await page.evaluate(mode=>{
    window.sendTimes = [];
    document.querySelector('.talk').addEventListener('click',()=>{
      window.cut = {time:performance.now(),count:window.total};
      window.sendTimes = [];
    },{capture:true,once:true});
    if (mode!=='normal') window.holdStop = stop=>{
      if (mode==='retry' && window.cleanup) return stop();
      window.cleanup = stop;
      if (mode==='sync') throw Error('stop');
      if (mode==='reject') return Promise.reject(Error('stop'));
      return new Promise((_,reject)=>{window.rejectStop=()=>reject(Error('stop'));});
    };
    if (!['normal','stop'].includes(mode)) window.failDetach = ()=>{
      if (mode==='sync') throw Error('detach');
      if (mode==='hung') return new Promise((_,reject)=>{window.lateDetach=()=>reject(Error('late detach'));});
      return Promise.reject(Error('detach'));
    };
  },mode);
  await talk.tap();
  const inspect = async phase=>{
    const s = await state(phase);
    const data = await page.evaluate(()=>({
      cut:window.cut,sendTimes:window.sendTimes,locked:document.querySelector('.talk').disabled,
      warning:document.querySelector('.mic-recovery')?.innerText,
      connected:document.querySelector('.connection').dataset.connected,
    }));
    log(phase+'-transport',data);
    return {...s,...data};
  };
  const immediate = await inspect('click');
  await page.waitForTimeout(1500);
  const held = await inspect('after1500');
  await shot('after1500');
  assert.equal(held.count,held.cut.count,'audio sent after close click');
  const initial = ['setOptions','start','attach','detach','stop'];
  const retried = [...initial,'stop'];
  assert.deepEqual(held.calls,['reject','sync'].includes(mode)?retried:initial);
  assert.equal(held.badge,false);
  if (mode==='normal') {
    assert.equal(held.track,'ended');
    assert.equal(held.connected,'true');
    assert.equal(held.locked,false);
    return;
  }
  assert.ok(immediate.locked && held.locked);
  assert.equal(held.track,'live');
  if (mode==='stop') {
    assert.equal(held.connected,'true');
    await page.locator('.mic-recovery').waitFor();
  } else {
    assert.equal(held.connected,'false');
    await page.evaluate(()=>{window.feed=undefined;});
    await page.getByText('重新连接',{exact:true}).tap();
    await page.waitForFunction(()=>!!window.feed);
    await page.evaluate(()=>window.feed(10,2,new Uint8Array(320)));
    await page.locator('.sound-toggle:enabled').waitFor();
  }
  await inspect('before-rejection');
  await page.evaluate(()=>{window.lateDetach?.();window.rejectStop?.();});
  await page.locator('.mic-recovery').getByText(/释放失败/).waitFor();
  await page.locator('.talk').tap({force:true});
  await page.locator('.talk').press('Enter');
  await page.waitForTimeout(1000);
  const after = await inspect('locked');
  assert.equal(after.connected,'true');
  assert.equal(after.count,held.cut.count);
  assert.deepEqual(after.sendTimes,[]);
  assert.equal(after.locked,true);
  assert.equal(after.track,mode==='retry'?'ended':'live');
  assert.deepEqual(after.calls,retried);
  assert.equal(after.calls.filter(c=>c==='start').length,1);
  await shot('locked');
  if (mode!=='retry') await page.evaluate(()=>window.cleanup());
  assert.equal((await state('fixture-cleanup')).track,'ended');
}

(async()=>{
  for (const mode of ['both','stop','reject','sync','hung','retry','normal']) {
    const runs = await Promise.allSettled([false,true].map(mini=>withMic(mini,mode,ctx=>check(mode,ctx))));
    for (const result of runs) if (result.status==='rejected') {
      console.error(mode,result.reason);
      process.exitCode=1;
    }
  }
})();
