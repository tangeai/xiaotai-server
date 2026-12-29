const { chromium } = require('playwright');
const assert = require('node:assert/strict');
const { app, routePlayer } = require('./player-transport.cjs');
const { fixture } = require('./player-input-fixture.cjs');

async function check(browser, mini, language) {
  const page = await browser.newPage({viewport:{width:390,height:844},hasTouch:true});
  const id = (mini ? 'mini-' : 'h5-') + language;
  const en = language === 'en';
  const shot = phase => page.screenshot({path:'../output/talk239/release/'+id+'-'+phase+'.png',fullPage:true});
  page.setDefaultTimeout(9000);
  try {
    await routePlayer(page.context(), {up_video_mt:[]}, {}, language, 'player-release');
    await page.route(app+'/devices', route=>route.fulfill({contentType:'text/html',body:'List'}));
    await page.addInitScript(mini => {
      if (mini) window.wx = {miniProgram:{navigateBack(){ location.replace('/devices'); }}};
      localStorage.setItem('token','fixture');
      window.packets = [];
      window.requests = window.framesRead = window.nonSilent = 0;
      window.holdStop = stop => new Promise((_,reject) => {
        window.cleanup = stop;
        window.rejectStop = () => reject(new Error('fixture'));
      });
      const capture = navigator.mediaDevices.getUserMedia.bind(navigator.mediaDevices);
      navigator.mediaDevices.getUserMedia = async options => {
        ++window.requests;
        const stream = await capture(options);
        window.old = stream.getAudioTracks()[0];
        const context = window.monitor = new AudioContext();
        const processor = context.createScriptProcessor(1024,1,1);
        processor.onaudioprocess = event => {
          window.framesRead += event.inputBuffer.length;
          if (event.inputBuffer.getChannelData(0).some(v=>v!==0)) window.nonSilent++;
        };
        context.createMediaStreamSource(stream).connect(processor).connect(context.destination);
        await context.resume();
        return stream;
      };
    }, mini);
    const sample = async phase => {
      const data = await page.evaluate(()=>({
        requests:window.requests,starts:window.inputCalls.filter(k=>k==='start').length,
        calls:window.inputCalls,track:window.old.readyState,frames:window.framesRead,nonSilent:window.nonSilent,
        packets:window.packets.length,locked:document.querySelector('.talk').disabled,
        warning:document.querySelector('.mic-recovery')?.innerText,
        on:!!document.querySelector('#on-air'),
      }));
      console.log(JSON.stringify({id,phase,...data}));
      assert.deepEqual([data.requests,data.starts,data.track,data.packets,data.locked,data.on],[1,1,'live',0,true,false]);
      return data;
    };
    const connect = async () => {
      await page.waitForFunction(()=>!!window.feed);
      await page.evaluate(()=>window.feed(10,2,new Uint8Array(320)));
      await page.locator('.sound-toggle:enabled').waitFor();
    };
    await page.goto(app+'/player?device_id=one'+(mini?'&source=miniprogram#mini_token=fixture':''));
    await connect();
    const talk = page.locator('.talk');
    await talk.tap();
    await page.locator('.consent .primary').tap();
    await page.waitForFunction(()=>!!window.rejectStop);
    const held = await sample('held');
    const disconnect = async () => {
      await page.evaluate(()=>{window.feed=undefined;window.remoteClose();});
      await page.locator('.notice:not(.mic-recovery) button').waitFor();
    };
    const reconnect = async () => {
      await page.locator('.notice:not(.mic-recovery) button').tap();
      await connect();
      assert.equal(await page.locator('.notice:not(.mic-recovery)').count(),0);
    };
    await disconnect();
    await reconnect();
    const warning = page.locator('.mic-recovery');
    await warning.getByText(en?/unconfirmed/:/尚未确认/).waitFor();
    await shot('pending');
    const retry = async () => {
      await talk.tap({force:true});
      await talk.press('Enter');
      await talk.press('Space');
      assert.equal(await talk.isDisabled(),true);
      assert.equal(await page.locator('.consent[open]').count(),0);
    };
    await retry();
    const pending = await sample('reconnected-pending');
    assert.ok(pending.nonSilent > held.nonSilent);
    await page.evaluate(()=>window.rejectStop());
    await warning.getByText(en?/locked/:/释放失败/).waitFor();
    await retry();
    await page.waitForTimeout(600);
    const failed = await sample('rejected');
    assert.ok(failed.frames > pending.frames && failed.nonSilent > pending.nonSilent);
    await disconnect();
    await shot('disconnected');
    assert.equal((await sample('disconnected')).warning,failed.warning);
    await reconnect();
    await retry();
    await shot('locked');
    assert.equal((await sample('locked')).warning,failed.warning);
    await page.evaluate(async()=>{await window.cleanup();await window.monitor.close();});
    assert.equal(await page.evaluate(()=>window.old.readyState),'ended');
    assert.equal(await talk.isDisabled(),true);
    await warning.getByRole('button').tap();
    await page.waitForURL(app+'/devices');
  } finally { await page.close(); }
}

(async()=>{
  await fixture('player-release');
  const browser = await chromium.launch({args:['--use-fake-device-for-media-stream','--use-fake-ui-for-media-stream']});
  try {
    for (const language of ['zh-CN','en']) for (const mini of [false,true]) await check(browser,mini,language);
  } finally { await browser.close(); }
})();
