const {withMic} = require('./player-audio-marker.cjs');
const {app} = require('./player-transport.cjs');
const assert = require('node:assert/strict');

async function run(grant,{page,cdp,talk,open,sample,stopped,shot,log}) {
  const {targetInfo} = await cdp.send('Target.getTargetInfo');
  const set = setting => cdp.send('Browser.setPermission',{
    permission:{name:'microphone'},setting,origin:app,browserContextId:targetInfo.browserContextId,
  });
  const inspect = async phase => {
    const s = await page.evaluate(async()=>({
      time:performance.now(),permission:(await navigator.permissions.query({name:'microphone'})).state,
      calls:window.inputCalls,packets:window.total,history:window.historyLog,
      badge:!!document.querySelector('#on-air'),locked:document.querySelector('.talk').disabled,
      warning:document.querySelector('.mic-recovery')?.innerText,
      exit:!!document.querySelector('.mic-recovery button'),hint:document.querySelector('#talk-hint')?.innerText,
    }));
    log(phase,s);
    assert.equal(s.packets,0);
    assert.ok(!s.badge && !s.calls.includes('attach'));
    return s;
  };
  await set('prompt');
  await page.evaluate(()=>{
    window.historyLog=[];
    window.holdStart = start => new Promise((resolve,reject)=>{
      window.historyLog.push(['held',performance.now()]);
      window.finishStart=()=>start().then(()=>{
        window.historyLog.push(['resolved',performance.now()]);
        resolve();
      },error=>{
        window.historyLog.push(['rejected',performance.now()]);
        reject(error);
      });
    });
  });
  await talk.tap();
  await page.locator('.consent .primary').tap();
  await page.waitForFunction(()=>!!window.finishStart);
  await set('denied');
  await page.locator('.mic-recovery').waitFor();
  const cancelled=await inspect('cancelled');
  assert.equal(cancelled.permission,'denied');
  assert.ok(cancelled.locked && cancelled.exit);
  assert.match(cancelled.warning,/已取消对讲/);
  if (grant) {
    await set('granted');
    const held=await inspect('granted-but-pending');
    assert.equal(held.permission,'granted');
    assert.ok(held.locked && held.exit);
    assert.match(held.warning,/已取消对讲/);
  }
  await page.evaluate(()=>window.finishStart());
  await talk.waitFor();
  if (grant) await page.locator('#talk-hint').waitFor({state:'detached'});
  const done=await inspect('settled');
  assert.equal(done.permission,grant?'granted':'denied');
  assert.equal(done.locked,false);
  assert.equal(done.warning,undefined);
  assert.equal(done.history.at(-1)[0],grant?'resolved':'rejected');
  assert.deepEqual(done.calls,['setOptions','start','detach','stop','detach','stop']);
  if (grant) assert.equal(done.hint,undefined);
  else {
    assert.match(done.hint,/麦克风权限被拒绝/);
    await set('granted');
  }
  await page.waitForTimeout(800);
  const restored=await inspect('restored');
  assert.equal(restored.permission,'granted');
  assert.equal(restored.hint,undefined);
  assert.deepEqual(restored.calls,done.calls);
  await page.evaluate(()=>{delete window.holdStart});
  await open(true);
  try {
    await sample('manual');
    await shot('manual');
  } finally { await stopped(); }
}

(async()=>{
  for(const grant of [false,true]) for(const mini of [false,true]) {
    try {
      await withMic(mini,grant?'late-success':'late-rejection',ctx=>run(grant,ctx),{manualPermission:true});
    } catch(error) {
      console.error(grant,mini,error);
      process.exitCode=1;
    }
  }
})();
