const {chromium} = require('playwright');
const {app,routePlayer} = require('./player-transport.cjs');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const dir = '../output/cross239';
fs.mkdirSync(dir,{recursive:true});

async function run(browser,mini,mode) {
  const page = await browser.newPage({viewport:{width:390,height:844},hasTouch:true});
  page.setDefaultTimeout(8000);
  try {
    const cdp = await page.context().newCDPSession(page);
    const {targetInfo} = await cdp.send('Target.getTargetInfo');
    const set = setting => cdp.send('Browser.setPermission',{
      permission:{name:'microphone'},setting,origin:app,browserContextId:targetInfo.browserContextId,
    });
    await routePlayer(page.context(),{up_video_mt:[]});
    await page.addInitScript(mode=>{
      localStorage.token='fixture';
      window.packets=[];
      window.holdStart=start=>new Promise((resolve,reject)=>{
        window.deliver=()=>start().then(resolve,reject);
      });
      if(mode==='notice') {
        window.observeOutput=key=>{
          if(key==='attach') throw Error('speaker unavailable');
        };
        // An unsettled permission prompt alone does not start the release watchdog.
        // Hold the actual first stop acknowledgement through the next connection.
        window.holdStop=async stop=>{
          window.holdStop=undefined;
          await stop();
          await new Promise(resolve=>{ window.ack=resolve; });
        };
      }
      if(mode==='failed') {
        window.failDetach=()=>Promise.reject(Error('detach'));
        window.holdStop=stop=>{
          window.cleanup=stop;
          return Promise.reject(Error('stop'));
        };
      }
    },mode);
    const feed=async()=>{
      await page.waitForFunction(()=>!!window.feed);
      await page.evaluate(()=>window.feed(10,2,new Uint8Array(320)));
      await page.locator('.sound-toggle:enabled').waitFor();
    };
    const sample=async phase=>{
      const data=await page.evaluate(async()=>({
        permission:(await navigator.permissions.query({name:'microphone'})).state,
        time:performance.now(),connected:document.querySelector('.connection').dataset.connected,
        hint:document.querySelector('#talk-hint')?.innerText,
        message:document.querySelector('.audio-error')?.innerText,
        locked:document.querySelector('.talk').disabled,exit:!!document.querySelector('.mic-recovery button'),
        warning:document.querySelector('.mic-recovery')?.innerText,
        calls:window.inputCalls,packets:window.packets.length,badge:!!document.querySelector('#on-air'),
      }));
      console.log(JSON.stringify({mini,mode,phase,...data}));
      await page.screenshot({path:dir+'/'+(mini?'mini':'h5')+'-'+mode+'-'+phase+'.png'});
      return data;
    };
    await page.goto(app+'/player?device_id=one'+(mini?'&source=miniprogram#mini_token=fixture':''));
    await page.bringToFront();
    await feed();
    await set('prompt');
    await page.locator('.talk').tap();
    await page.locator('.consent .primary').tap();
    await page.waitForFunction(()=>!!window.deliver);
    await set('denied');
    await page.locator('.mic-recovery').waitFor();
    await sample('denied');
    await page.evaluate(failed=>{
      window.feed=undefined;
      if(!failed) window.remoteClose();
    },mode==='failed');
    await page.getByText('重新连接',{exact:true}).tap();
    await feed();
    await set('granted');
    if(mode==='notice') {
      await page.locator('.mic-recovery').getByText(/尚未确认/).waitFor();
      await page.locator('.sound-toggle').tap();
      await page.locator('.audio-error').waitFor();
    } else await page.waitForTimeout(400);
    const before=await sample('pending');
    assert.ok(before.locked && before.exit);
    if(mode==='notice') {
      assert.match(before.message,/声音暂不可用/);
      assert.match(before.warning,/尚未确认/);
    }
    await page.evaluate(()=>{ window.ack?.(); window.deliver(); });
    await page.waitForTimeout(1100);
    const late=await sample('settled');
    if(mode==='failed') await page.evaluate(()=>window.cleanup());
    assert.equal(late.permission,'granted');
    assert.equal(late.connected,'true');
    assert.equal(late.packets,0);
    assert.equal(late.badge,false);
    assert.deepEqual(late.calls,['setOptions','start','detach','stop','detach','stop']);
    assert.equal(late.message,before.message);
    assert.equal(late.locked,mode==='failed');
    if(mode==='failed') {
      assert.ok(late.exit);
      assert.match(late.warning,/释放失败/);
    } else {
      assert.equal(late.warning,undefined);
      assert.equal(late.hint,undefined);
    }
  } finally {await page.close();}
}

(async()=>{
  const browser=await chromium.launch({headless:false,args:[
    '--disable-gpu','--disable-dev-shm-usage','--use-fake-device-for-media-stream',
  ]});
  try {
    for(const mode of ['clear','notice','failed']) for(const mini of [false,true]) {
      try {await run(browser,mini,mode)}
      catch(error) {console.error(mode,mini,error);process.exitCode=1}
    }
  } finally {await browser.close()}
})();
