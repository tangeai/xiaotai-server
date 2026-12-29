const assert = require('node:assert/strict');
const fs = require('node:fs');
const { chromium } = require('playwright');
const { app, routePlayer } = require('./player-transport.cjs');
const frame = fs.readFileSync(__dirname+'/fixtures/640x480.h264').toString('base64');
const { defaults } = require('../player/controls.ts');

async function run(browser, mini, language, mode) {
  const id = [mini?'mini':'h5',language,mode].join('-');
  const page = await browser.newPage({viewport:{width:390,height:844},hasTouch:true,deviceScaleFactor:2});
  const effective = structuredClone(defaults);
  const labels = language === 'en' ? ['L1 ON','L1 OFF'] : ['客厅照明开启','客厅照明关闭'];
  for (const [i,label] of labels.entries()) Object.assign(effective.keys[i+3],{label,field:'light',value:i?'off':'on'});
  page.setDefaultTimeout(6000);
  const cdp = await page.context().newCDPSession(page);
  const shot = async phase => {
    const { data } = await cdp.send('Page.captureScreenshot',{format:'png'});
    fs.mkdirSync('../output/talk239/viewport',{recursive:true});
    fs.writeFileSync('../output/talk239/viewport/'+id+'-'+phase+'.png',Buffer.from(data,'base64'));
  };
  try {
    await routePlayer(page.context(),{aspect_ratio:'4:3'},{player_controls:{effective,can_edit:false}},language);
    await page.addInitScript(mode=>{
      localStorage.setItem('token','fixture');
      if (mode==='missing') Object.defineProperty(Element.prototype,'requestFullscreen',{value:undefined});
      if (mode==='denied') Element.prototype.requestFullscreen=async()=>{
        window.refused=true;
        throw new DOMException('Denied','NotAllowedError');
      };
    },mode);
    await page.goto(app+'/player?device_id=one'+(mini?'&source=miniprogram#mini_token=fixture':''));
    await page.waitForFunction(()=>!!window.feed);
    await page.evaluate(data=>window.feed(11,66,Uint8Array.from(atob(data),c=>c.charCodeAt(0))),frame);
    await page.locator('.talk:enabled').waitFor();
    await page.evaluate(()=>document.fonts.ready);
    const orient = async (width,height) => {
      await cdp.send('Emulation.setDeviceMetricsOverride',{
        width,height,deviceScaleFactor:2,mobile:false,
        screenOrientation: width>height ? {type:'landscapePrimary',angle:90} : {type:'portraitPrimary',angle:0},
      });
      await page.waitForFunction(([w,h])=>innerWidth===w && innerHeight===h,[width,height]);
    };
    const button = page.locator('.resize');
    const size = async (phase,full) => {
      await page.waitForFunction(expected=>!!document.fullscreenElement===expected, mode==='native' && full);
      const metrics = await page.evaluate(()=>{
        const rect = sel=>{
          const {x,y,width,height}=document.querySelector(sel).getBoundingClientRect();
          return [x,y,width,height];
        };
        return {viewport:[innerWidth,innerHeight],stage:rect('.player-stage'),canvas:rect('#canvas'),
          native:!!document.fullscreenElement,refused:!!window.refused,restore:rect('.resize')};
      });
      console.log(JSON.stringify({id,phase,...metrics}));
      const {viewport:[width,height],canvas:[x,y,w,h],restore:[r,b,rw,rh]}=metrics;
      assert.ok(Math.abs(w/h-4/3)<0.001 && x>=-0.01 && y>=-0.01);
      if (full) {
        assert.deepEqual(metrics.stage,[0,0,width,height]);
        assert.ok(Math.abs(w-Math.min(width,height*4/3))<0.1);
        assert.ok(r+rw<=width && b+rh<=height && rw>=44 && rh>=44);
        if (mode==='denied') assert.ok(metrics.refused);
      }
      await shot(phase);
      return metrics;
    };
    const portrait=await size('portrait',false);
    await button.tap();
    await size('full',true);
    await orient(844,390);
    const rotated=await size('rotated',true);
    await button.tap();
    const landscape=await size('landscape',false);
    assert.ok(rotated.canvas[2] > landscape.canvas[2]);
    await button.tap();
    assert.deepEqual((await size('landscape-full',true)).canvas,rotated.canvas);
    await orient(390,844);
    await button.tap();
    assert.deepEqual((await size('restored',false)).canvas,portrait.canvas);
    await orient(320,568);
    await page.locator('[aria-expanded]').tap();
    await shot('opposites');
    for (const [i,label] of labels.entries()) {
      const key='k'+(i+4);
      const button=page.locator('[data-control='+key+']');
      const measured=await button.evaluate(el=>{
        const range=document.createRange();
        range.selectNodeContents(el.querySelector('span'));
        const box=el.getBoundingClientRect();
        const lines=[...range.getClientRects()];
        return {label:el.innerText,title:el.title,lines:lines.length,height:box.height,
          visible:lines.every(r=>r.left>=box.left && r.right<=box.right && r.top>=box.top && r.bottom<=box.bottom)};
      });
      assert.equal(measured.title,label);
      assert.equal(measured.label,label);
      assert.ok(measured.visible && measured.lines<=2 && measured.height===44);
      await button.tap();
      const cmd=await page.evaluate(()=>window.commands.at(-1));
      assert.deepEqual([cmd.control,cmd.action,cmd.field,cmd.value],[key,'click','light',i?'off':'on']);
      console.log(JSON.stringify({id,key,measured,command:[cmd.control,cmd.action,cmd.field,cmd.value]}));
    }
  } finally {await page.close();}
}
(async()=>{
  const browser=await chromium.launch();
  try {
    for(const mini of [false,true]) for(const language of ['zh-CN','en']) {
      for(const mode of mini?['missing','denied']:['native']) await run(browser,mini,language,mode);
    }
  } finally {await browser.close();}
})();
