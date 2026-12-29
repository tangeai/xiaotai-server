const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require('playwright');
const { fixture } = require('./player-input-fixture.cjs');
const { app, routePlayer } = require('./player-transport.cjs');

const output = path.resolve(__dirname, '../../output/talk239/watermark');
const frame = fs.readFileSync(path.join(__dirname, 'fixtures/640x480.h264')).toString('base64');

// Decode the actual composited PNG, including the fullscreen top layer.
// Require a single red rectangle with bright glyphs across both languages.
async function inspect(page, data) {
  return page.evaluate(async png => {
    const bytes = Uint8Array.from(atob(png), c => c.charCodeAt(0));
    const image = await createImageBitmap(new Blob([bytes], {type:'image/png'}));
    const {width, height} = image;
    const ctx = new OffscreenCanvas(width, height).getContext('2d');
    ctx.drawImage(image, 0, 0);
    image.close();
    const pixels = ctx.getImageData(0, 0, width, height).data;
    let left = width, right = -1, top = height, bottom = -1, red = 0;
    for (let i = 0; i < pixels.length; i += 4) {
      if (pixels[i] !== 159 || pixels[i+1] !== 36 || pixels[i+2] !== 36) continue;
      const x = i/4 % width, y = Math.floor(i/4 / width);
      left = Math.min(left, x);
      right = Math.max(right, x);
      top = Math.min(top, y);
      bottom = Math.max(bottom, y);
      red++;
    }
    let green = 0, badgeInk = 0;
    const badge = document.querySelector('#on-air')?.getBoundingClientRect().toJSON();
    if (badge) {
      for (let y=Math.ceil(badge.top); y<badge.bottom; y++) for (let x=Math.ceil(badge.left); x<badge.right; x++) {
        const i = (y*width+x)*4;
        if (pixels[i]===8 && pixels[i+1]===122 && pixels[i+2]===65) green++;
        if (x>badge.left+30 && pixels[i]>210 && pixels[i+1]>210 && pixels[i+2]>210) badgeInk++;
      }
    }
    if (!red) return {width,height,red,green,badgeInk,badge};
    const ink = [0,0,0];
    for (let y=top; y<=bottom; y++) for (let x=left; x<=right; x++) {
      const i = (y*width+x)*4;
      if (pixels[i]>220 && pixels[i+1]>220 && pixels[i+2]>220)
        ink[Math.floor(3*(x-left)/(right-left+1))]++;
    }
    const collisions = [...document.querySelectorAll('button,.connection,#on-air,#talk-hint')].some(el => {
      const r = el.getBoundingClientRect();
      return r.left<=right && r.right>left && r.top<=bottom && r.bottom>top;
    });
    return {width,height,red,green,badgeInk,badge,ink,left,top,w:right-left+1,h:bottom-top+1,collisions};
  }, data);
}

async function run(browser, mini, language, width, height, mode, build) {
  const simulated = build !== 'player';
  const active = build === 'wm-active';
  const id = [mini?'mini':'h5',language,width+'x'+height,mode,build].join('-');
  const page = await browser.newPage({viewport:{width,height},hasTouch:true});
  const cdp = await page.context().newCDPSession(page);
  page.setDefaultTimeout(6000);
  const toggle = page.locator('.resize');
  const talk = page.locator('.talk');
  const rotate = async (w,h) => {
    await cdp.send('Emulation.setDeviceMetricsOverride',{
      width:w,height:h,deviceScaleFactor:1,mobile:false,
      screenOrientation:w>h ? {type:'landscapePrimary',angle:90} : {type:'portraitPrimary',angle:0},
    });
    await page.waitForFunction(([w,h])=>innerWidth===w && innerHeight===h,[w,h]);
  };
  const shot = async (phase, full) => {
    const native = full && mode==='native';
    await page.waitForFunction(({native,full})=>
      !!document.fullscreenElement===native && !!document.querySelector('.large')===full,{native,full});
    const state = await page.evaluate(()=>{
      const stage = document.querySelector('.player-stage');
      const style = getComputedStyle(stage,'::after');
      const r = document.querySelector('.resize').getBoundingClientRect();
      return {
        dpr:devicePixelRatio, native:document.fullscreenElement===stage, denied:!!window.refused,
        missing:typeof stage.requestFullscreen!=='function',
        label:style.content, pointer:style.pointerEvents,
        hit:!!document.elementFromPoint(r.x+r.width/2,r.y+r.height/2)?.closest('.resize'),
        badge:document.querySelector('#on-air')?.innerText || '',
        mock:typeof window.lose==='function',
      };
    });
    const viewport = await page.evaluate(()=>({width:innerWidth,height:innerHeight}));
    const {data} = await cdp.send('Page.captureScreenshot',{format:'png',clip:{x:0,y:0,...viewport,scale:1},captureBeyondViewport:true});
    const file = id+'-'+phase+'.png';
    fs.writeFileSync(path.join(output,file),Buffer.from(data,'base64'));
    const pixels = await inspect(page,data);
    let fonts = [];
    if (active && pixels.badge) {
      const {root} = await cdp.send('DOM.getDocument');
      const {nodeId} = await cdp.send('DOM.querySelector',{nodeId:root.nodeId,selector:'#on-air'});
      fonts = (await cdp.send('CSS.getPlatformFontsForNode',{nodeId})).fonts;
    }
    const diagnostic = JSON.stringify({file,...state,pixels,fonts});
    fs.writeFileSync(path.join(output,file+'.json'),diagnostic);
    console.log(diagnostic);
    const landscape = ['rotated','landscape','again'].includes(phase);
    assert.deepEqual([pixels.width,pixels.height],landscape ? [height,width] : [width,height]);
    assert.equal(state.native,native);
    assert.equal(state.missing,mode==='missing');
    if (full) assert.equal(state.denied,mode==='denied');
    assert.equal(state.hit,true);
    assert.equal(state.badge,active ? (language==='en'?'Talk on':'对讲中') : '');
    assert.equal(state.mock,active);
    if (active) assert.ok(pixels.green>800 && pixels.badgeInk>25, 'Missing green badge or lettering: '+file);
    if (simulated) {
      assert.ok(pixels.red>2500 && pixels.ink.every(n=>n>35), 'Missing visible simulation watermark: '+file);
      assert.equal(pixels.collisions,false);
      assert.deepEqual([pixels.w,pixels.h],[196,24]);
      assert.equal(state.pointer,'none');
      assert.match(state.label,/测试模拟 · SIMULATION/);
    } else {
      assert.equal(pixels.red,0);
      assert.equal(state.label,'none');
    }
  };
  try {
    if (active) {
      await cdp.send('DOM.enable');
      await cdp.send('CSS.enable');
    }
    const device_name = language==='en'?'Living room · Camera 01234567890123456789':'客厅 · 摄像头 01234567890123456789';
    await routePlayer(page.context(),{aspect_ratio:'4:3'},{device_name},language,build);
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
    if (active) {
      await talk.tap();
      await page.locator('.consent .primary').tap();
      await page.locator('#on-air').waitFor();
    }
    await rotate(width,height);
    await shot('entry',false);
    await toggle.tap();
    await shot('large',true);
    await rotate(height,width);
    await shot('rotated',true);
    await toggle.tap();
    await shot('landscape',false);
    await toggle.tap();
    await shot('again',true);
    await rotate(width,height);
    await shot('portrait',true);
    await toggle.tap();
    await shot('restored',false);
    if (active) {
      await talk.tap();
      await page.locator('#on-air').waitFor({state:'detached'});
      assert.equal(await page.evaluate(()=>window.stops),1);
    } else if (!simulated) {
      await talk.tap();
      await page.locator('.consent[open]').waitFor();
      await page.locator('.consent button').first().tap();
      assert.equal(await page.locator('.consent[open],#on-air').count(),0);
    }
    await page.locator('[aria-expanded]').tap();
    await page.locator('[data-control=k1]').tap();
    assert.equal(await page.evaluate(()=>window.commands.at(-1).control),'k1');
  } finally { await page.close(); }
}

(async()=>{
  fs.mkdirSync(output,{recursive:true});
  await fixture('wm-recorder');
  await fixture('wm-active',true);
  // Keep glyph coverage comparable across composited layers and native fullscreen.
  const browser=await chromium.launch({args:['--disable-lcd-text']});
  try {
    for (const mode of ['native','denied','missing'])
      for (const mini of [false,true]) for (const language of ['zh-CN','en'])
        for (const [w,h] of [[320,568],[390,844]])
          for (const build of ['wm-recorder','wm-active','player'])
            await run(browser,mini,language,w,h,mode,build);
  } finally { await browser.close(); }
})();
