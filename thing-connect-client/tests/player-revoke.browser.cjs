const assert = require('node:assert/strict');
const {withMic} = require('./player-audio-marker.cjs');
const {app} = require('./player-transport.cjs');

async function revoke({page,cdp,open,sample,state,shot,stopped,log}, language) {
  const permission = async (phase,expected) => {
    const status = await page.evaluate(async()=>({
      origin:location.origin, permission:(await navigator.permissions.query({name:'microphone'})).state,
      disabled:document.querySelector('.talk').disabled,
    }));
    log(phase,status);
    assert.equal(status.permission,expected);
  };
  const {targetInfo} = await cdp.send('Target.getTargetInfo');
  const set = setting => cdp.send('Browser.setPermission',{
    permission:{name:'microphone'},setting,origin:app,browserContextId:targetInfo.browserContextId,
  });
  await page.bringToFront();
  await open();
  await sample('stable');
  await permission('granted','granted');
  await set('denied');
  await permission('revoked','denied');
  await page.waitForTimeout(500);
  const early = await state('early');
  await page.waitForTimeout(2500);
  const late = await state('automatic');
  await shot('automatic');
  assert.equal(late.count,early.count);
  assert.equal(late.track,'ended');
  assert.equal(late.badge,false);
  assert.deepEqual(late.calls.slice(-2),['detach','stop']);
  assert.match(late.hint,language==='en'?/Allow microphone access/:/麦克风权限/);
  await set('granted');
  await permission('restored','granted');
  await page.waitForTimeout(800);
  const restored = await state('no-auto-open');
  assert.equal(restored.hint,'');
  assert.equal(restored.count,late.count);
  assert.deepEqual(restored.calls,late.calls);
  await open();
  await sample('manual-reopen');
  await shot('reopened');
  await stopped();
}

(async()=>{
  for (const mini of [false,true]) {
    const language = mini?'en':'zh-CN';
    await withMic(mini,'revoke',ctx=>revoke(ctx,language),{manualPermission:true,language});
  }
})();
