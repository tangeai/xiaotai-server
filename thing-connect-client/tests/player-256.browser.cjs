const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require('playwright');
const { defaults } = require('../player/controls.ts');
const { app, routePlayer } = require('./player-transport.cjs');
const frame = fs.readFileSync(path.join(__dirname,'fixtures/640x480.h264')).toString('base64');
const out = path.resolve(__dirname,'../../output/256');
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
    dialog.drawer[open]::after{top:auto;bottom:80px}`
  });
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
        const stream = await get(options);
        window.tracks.push(...stream.getTracks());
        return stream;
      };
    });
    await routePlayer(page.context(),{aspect_ratio:'4:3'},{device_name:'s3',player_controls:view});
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
    await tap('.hardware > .hardware-title button');
    await shot('drawer');
    await tap('.drawer details:nth-of-type(2) summary');
    const input = loc('.drawer details:nth-of-type(2) input[maxlength]');
    await input.fill('编辑保留');
    await tap('.drawer .talk-stop');
    await page.waitForFunction(()=>window.tracks.length===2 && window.tracks.every(t=>t.readyState==='ended'));
    assert.equal(await input.inputValue(),'编辑保留');
    await shot('edited');
    await page.keyboard.press('Escape');
    await page.evaluate(()=>{window.feed=undefined; window.remoteClose();});
    await loc('.notice button').waitFor();
    await shot('offline');
    assert.equal(await loc('.center').innerText(),'重置位置');
    assert.equal(await loc('[data-control]:enabled').count(),0);
    view.can_edit=false;
    await tap('.notice button');
    await feed();
    assert.equal(await loc('.hardware-title,.talk-stop').count(),0);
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
