const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require('playwright');
const { defaults } = require('../player/controls.ts');
const { app, routePlayer } = require('./player-transport.cjs');
const frame = fs.readFileSync(path.join(__dirname,'fixtures/640x480.h264')).toString('base64');
const out = path.resolve(__dirname,'../../output/playwright/player-256');
const runtime = fs.readFileSync(path.resolve(__dirname,'../../thing-connect/internal/webui/runtime.js'),'utf8');

async function check(browser, mini, width, language) {
  const height = width === 390 ? 844 : 568;
  const id = [mini ? 'mini' : 'h5',language,width].join('-');
  const page = await browser.newPage({ viewport:{width,height}, hasTouch:true });
  page.setDefaultTimeout(7000);
  const loc = s => page.locator(s);
  const tap = s => loc(s).tap();
  const shot = phase => page.screenshot({
    path:path.join(out,id+'-'+phase+'.png'),
    style:`.player-stage::after,dialog[open]::after{content:"仿真 · SIMULATION";position:absolute;left:50%;top:26%;transform:translateX(-50%);padding:2px 8px;font:600 12px/18px system-ui;white-space:nowrap;background:#922826;color:white;pointer-events:none;z-index:9}
    dialog.consent[open]::after{display:none}
    dialog.drawer[open]::after{top:64px;left:auto;right:12px;transform:none;font-size:10px;padding:1px 4px}`
  });
  const inspect = async selector => {
    const button = loc(selector+' .talk-stop');
    const css = await button.evaluate(el=>{
      const style=getComputedStyle(el);
      if (el.scrollWidth > el.clientWidth || el.parentElement.scrollWidth > el.parentElement.clientWidth) throw Error("Clipped microphone controls");
      return [style.color, style.backgroundColor, getComputedStyle(el.querySelector('svg')).stroke];
    });
    assert.deepEqual(css,['rgb(255, 255, 255)','rgb(8, 122, 65)','rgb(255, 255, 255)']);
    const image = await button.screenshot();
    const ink = await page.evaluate(async data=>{
      const bitmap = await createImageBitmap(new Blob([Uint8Array.from(atob(data),c=>c.charCodeAt(0))]));
      const {width, height} = bitmap;
      const ctx = new OffscreenCanvas(width,height).getContext('2d');
      ctx.drawImage(bitmap,0,0);
      const pixels = ctx.getImageData(0,0,width,height).data;
      const counts = [0,0,0];
      for(let y=10;y<height-10;y++) for(let x=10;x<width-10;x++){
        const i = (y*width+x)*4;
        if(pixels[i]>190 && pixels[i+1]>190 && pixels[i+2]>190)
          counts[x<26?0:x<width-45?1:2]++;
      }
      return counts;
    },image.toString('base64'));
    console.log(id,selector,css,ink);
    assert.ok(ink.every(n=>n>10));
  };
  const feed = async () => {
    await page.waitForFunction(()=>!!window.feed);
    await page.evaluate(data=>window.feed(11,66,Uint8Array.from(atob(data),c=>c.charCodeAt(0))),frame);
    await loc('.talk:enabled').waitFor();
  };
  const config = structuredClone(defaults);
  config.center.label = '重置位置';
  config.keys[4].label = '开启声音';
  config.keys[4].mode = 'confirm';
  const view = {can_edit:true,has_override:true,effective:config,device_default:defaults};
  try {
    await page.addInitScript(()=>{
      localStorage.setItem('token','fixture');
      window.tracks = [];
      window.packets = [];
      const get = navigator.mediaDevices.getUserMedia.bind(navigator.mediaDevices);
      navigator.mediaDevices.getUserMedia = async options=>{
        if (window.delay) await new Promise(resolve=>{window.grant=resolve;});
        const stream = await get(options);
        window.tracks.push(...stream.getTracks());
        return stream;
      };
    });
    await routePlayer(page.context(),{aspect_ratio:'4:3'},{device_name:'s3',player_controls:view},'zh-CN',process.env.PLAYER_BUILD || 'player');
    const site = mini ? (language==='en'?'zh-CN':'en') : language;
    await page.route('**/v1/config/language.js',route=>route.fulfill({contentType:'text/javascript',
      body:'window.WebLanguageConfig='+JSON.stringify({default:site,allow_switch:true})+';'+runtime}));
    await page.goto(app+'/player?device_id=one'+(mini?'&source=miniprogram&lang='+language+'#mini_token=fixture':''));
    await feed();
    assert.equal(await loc('html').getAttribute('lang'),language);
    assert.equal(await loc('header,.language').count(),mini?0:2);
    await shot('collapsed');
    await tap('[aria-expanded]');
    await shot('expanded');
    await tap('.talk');
    assert.equal(await page.evaluate(()=>document.activeElement.id),'consent-title');
    await shot('consent');
    await tap('.consent .primary');
    const active = () => page.waitForFunction(()=>window.packets.length>=4 && document.querySelector('#on-air'));
    await active();
    await inspect('.player-stage');
    await shot('active');
    await tap('.resize');
    await loc('.large .player-stage').waitFor();
    await shot('large');
    await tap('.player-stage .talk-stop');
    await loc('.talk-stop').waitFor({state:'detached'});
    await tap('.resize');
    await loc('.talk:enabled').waitFor();
    await tap('.talk');
    await active();
    await tap('.hardware-card > .hardware-title button');
    await inspect('.drawer');
    await shot('drawer');
    await tap('.drawer details:nth-of-type(2) summary');
    const input = loc('.drawer details:nth-of-type(2) input[maxlength]');
    await input.fill('编辑保留');
    await tap('.drawer .talk-stop');
    await page.waitForFunction(()=>window.tracks.length===2 && window.tracks.every(t=>t.readyState==='ended'));
    assert.equal(await input.inputValue(),'编辑保留');
    await shot('edited');
    await page.keyboard.press('Escape');
    for (const selector of ['.player-stage','.drawer']) {
      await page.evaluate(()=>{window.delay=true; window.grant=null;});
      await tap('.talk');
      await page.waitForFunction(()=>!!window.grant);
      if (selector==='.drawer') await tap('.hardware-card > .hardware-title button');
      await inspect(selector);
      await shot(selector==='.drawer'?'drawer-pending':'pending');
      const packets = await page.evaluate(()=>window.packets.length);
      await tap(selector+' .talk-stop');
      await page.evaluate(()=>window.grant());
      await page.waitForFunction(()=>!document.querySelector('.talk').disabled);
      assert.equal(await page.evaluate(()=>window.packets.length),packets);
      assert.ok(await page.evaluate(()=>window.tracks.every(t=>t.readyState==='ended')));
      if (selector==='.drawer') await page.keyboard.press('Escape');
    }
    await page.evaluate(()=>{window.feed=undefined; window.remoteClose();});
    await loc('.player-placeholder button').waitFor();
    await shot('offline');
    assert.equal(await loc('.center').innerText(),'重置位置');
    assert.equal(await loc('[data-control]:enabled').count(),0);
    view.can_edit=false;
    await tap('.player-placeholder button');
    await feed();
    assert.equal(await loc('.hardware-title button,.talk-stop').count(),0);
    console.log(id,await page.evaluate(()=>({calls:window.inputCalls,tracks:window.tracks.map(t=>t.readyState),packets:window.packets.length})));
  } finally { await page.close(); }
}

(async()=>{
  const browser = await chromium.launch({args:['--use-fake-device-for-media-stream','--use-fake-ui-for-media-stream']});
  try {
    for (const [width,lang] of [[390,'zh-CN'],[320,'en'],[320,'zh-CN'],[390,'en']])
      for (const mini of [false,true]) await check(browser,mini,width,lang);
  } finally { await browser.close(); }
})();
