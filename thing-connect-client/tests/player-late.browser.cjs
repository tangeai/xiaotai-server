const {chromium} = require('playwright');
const {app,routePlayer} = require('./player-transport.cjs');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const dir = '../output/late239';
fs.mkdirSync(dir,{recursive:true});

async function run(browser,mini,mode) {
  const p = await browser.newPage({hasTouch:true,viewport:{width:390,height:844}});
  p.setDefaultTimeout(9000);
  try {
    const cdp = await p.context().newCDPSession(p);
    await routePlayer(p.context(),{up_video_mt:[]});
    await p.addInitScript(mode=>{
      localStorage.token='fixture';
      window.packets=[];
      window.activeStops=window.peak=window.stops=0;
      window.historyLog=[];
      const record = event => historyLog.push([event,performance.now()]);
      window.holdStart = start => new Promise((resolve,reject)=>{
        record('start held');
        window.grant=()=>start().then(()=>{
          record('start resolved');
          window.opened=true;
          resolve();
        },reject);
      });
      window.holdStop = async stop => {
        const i=++window.stops;
        record('stop '+i);
        window.peak=Math.max(peak,++window.activeStops);
        window.clean=stop;
        try {
          if(i===1 && mode!=='early') await new Promise((resolve,reject)=>{
            window.settle=()=>mode==='resolve'?resolve():reject(Error('first'));
          });
          if(i>1 && mode==='fail') throw Error('retry');
          await stop();
          record('resolved '+i);
        } catch(e) {
          record('rejected '+i);
          throw e;
        } finally {window.activeStops--;}
      };
    },mode);
    const feed=async()=>{
      await p.waitForFunction(()=>!!window.feed);
      await p.evaluate(()=>window.feed(10,2,new Uint8Array(320)));
      await p.locator('.sound-toggle:enabled').waitFor();
    };
    const state=async phase=>{
      const s=await p.evaluate(()=>({
        calls:window.inputCalls,history:historyLog,peak,activeStops,stops,packets:packets.length,
        track:window.old?.readyState,connected:document.querySelector('.connection').dataset.connected,
        locked:document.querySelector('.talk').disabled,exit:!!document.querySelector('.mic-recovery button'),
        warning:document.querySelector('.mic-recovery')?.innerText,
      }));
      console.log(JSON.stringify({mini,mode,phase,...s}));
      return s;
    };
    await p.goto(app+'/player?device_id=one'+(mini?'&source=miniprogram#mini_token=fixture':''));
    await feed();
    await p.locator('.talk').tap();
    await p.locator('.consent .primary').tap();
    await p.waitForFunction(()=>!!window.grant);
    await p.locator('.talk').tap();
    await state('cancel');
    await p.evaluate(()=>{window.feed=undefined;window.remoteClose()});
    await p.getByText('重新连接',{exact:true}).tap();
    await feed();
    await p.evaluate(()=>window.grant());
    await p.waitForTimeout(400);
    const {result}=await cdp.send('Runtime.evaluate',{expression:'MediaStream.prototype'});
    const {objects}=await cdp.send('Runtime.queryObjects',{prototypeObjectId:result.objectId});
    await cdp.send('Runtime.callFunctionOn',{objectId:objects.objectId,
      functionDeclaration:'function(){window.old=this.flatMap(s=>s.getAudioTracks())[0]}'});
    const late=await state('late');
    if(mode==='resolve') {
      await p.waitForTimeout(5100);
      const pending=await state('pending');
      assert.ok(pending.exit && pending.locked && /尚未确认/.test(pending.warning));
    }
    if(mode!=='early') await p.evaluate(()=>window.settle());
    await p.waitForTimeout(400);
    const end=await state('settled');
    await p.screenshot({path:dir+'/'+(mini?'mini':'h5')+'-'+mode+'.png'});
    if(end.track==='live') await p.evaluate(()=>window.clean());
    assert.equal(end.peak,1);
    assert.equal(end.stops,2);
    assert.equal(end.packets,0);
    assert.equal(end.connected,'true');
    assert.equal(end.calls.filter(k=>k==='start').length,1);
    assert.ok(!end.calls.includes('attach'));
    if(mode!=='early') {
      assert.equal(late.track,'live');
      assert.equal(late.stops,1);
    }
    assert.equal(end.locked,mode==='fail'||mode==='retry');
    if(end.locked) assert.ok(end.exit && /释放失败/.test(end.warning));
    assert.equal(end.track,mode==='fail'?'live':'ended');
    await p.locator('.sound-toggle:enabled').tap();
    await p.locator('[aria-expanded]').tap();
    await p.locator('[data-control=k1]').tap();
    await p.waitForFunction(()=>window.commands.some(c=>c.control==='k1'));
    assert.equal((await state('new-connection-control')).packets,0);
  } finally {await p.close();}
}

(async()=>{
  const browser=await chromium.launch({args:['--use-fake-device-for-media-stream','--use-fake-ui-for-media-stream']});
  try {
    for(const mode of ['retry','fail','early','resolve']) for(const mini of [false,true]) {
      try {await run(browser,mini,mode)} catch(e){console.error(mode,mini,e);process.exitCode=1}
    }
  } finally {await browser.close()}
})();
