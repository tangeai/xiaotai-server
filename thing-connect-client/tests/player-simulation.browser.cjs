const { chromium } = require('playwright');
const { app, routePlayer } = require('./player-transport.cjs');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const frame = fs.readFileSync(path.join(__dirname, 'fixtures/640x480.h264')).toString('base64');
const dir = path.resolve(__dirname, '../../output/freeze239');

async function simulate() {
  const { build } = await import('vite');
  await build({
    configFile: path.resolve(__dirname, '../player/vite.config.mjs'),
    build: { outDir: path.resolve(__dirname, '../dist/player-simulation') },
    plugins: [{
      name: 'test-only-talk-input',
      enforce: 'pre',
      resolveId(id) { if (id === './talk-input.ts') return '\0test-talk'; },
      load(id) {
        if (id !== '\0test-talk') return;
        return `export class UnverifiedTalk extends Error {}
          export function createTalkInput() {
            return { async start(loss) { window.lose = loss; }, async release() { window.stops = (window.stops || 0) + 1; } };
          }`;
      },
      transformIndexHtml(html) {
        return html.replace('</head>', '<style>body::after{content:"测试模拟 · SIMULATION";position:fixed;left:50%;top:17%;transform:translateX(-50%);background:#9f2424;color:white;font:bold 14px system-ui;padding:6px 12px;white-space:nowrap;pointer-events:none;z-index:10}</style></head>');
      },
    }],
  });
}

async function check(browser, mini, language, width, height, simulated) {
  const page = await browser.newPage({ viewport: {width,height}, hasTouch:true, deviceScaleFactor:2 });
  page.setDefaultTimeout(6000);
  const id = [mini ? 'mini' : 'h5', language, width+'x'+height].join('-');
  const shot = state => page.screenshot({path:path.join(dir,id+'-'+state+'.png')});
  try {
    await page.addInitScript(() => {
      localStorage.setItem('token','fixture');
      window.packets = [];
      window.probes = 0;
      window.tracks = [];
      const capture = navigator.mediaDevices.getUserMedia.bind(navigator.mediaDevices);
      navigator.mediaDevices.getUserMedia = async options => {
        ++window.probes;
        await new Promise(resolve => { window.grant = resolve; });
        const stream = await capture(options);
        window.tracks.push(...stream.getTracks());
        return stream;
      };
    });
    await routePlayer(page.context(), {aspect_ratio:'4:3'}, {device_name:'Camera 01'}, language, simulated ? 'player-simulation' : 'player');
    await page.goto(app+'/player?device_id=one'+(mini?'&source=miniprogram#mini_token=fixture':''));
    await page.waitForFunction(()=>!!window.feed);
    await page.evaluate(data=>window.feed(11,66,Uint8Array.from(atob(data),c=>c.charCodeAt(0))),frame);
    const talk = page.locator('.talk');
    await page.locator('.talk:enabled').waitFor();
    await page.evaluate(()=>document.fonts.ready);
    const coords = () => page.evaluate(() => {
      const result = { scrollY };
      for (const node of document.querySelectorAll('.player-controls button,[data-control]')) {
        const {x,y,width,height} = node.getBoundingClientRect();
        result[node.dataset.control || node.className || 'remote'] = [x,y,width,height];
      }
      return result;
    });
    const probes = () => page.evaluate(() => window.probes);
    const styles = {};
    const snapshots = {};
    const counts = {};
    const record = async name => {
      snapshots[name] = await coords();
      counts[name] = await probes();
      styles[name] = await page.locator('.player-controls button').evaluateAll(buttons => buttons.map(button => {
        const css = getComputedStyle(button);
        return {
          label: button.innerText, color: css.color, background: css.backgroundColor,
          active: button.matches('[aria-pressed=true],[aria-expanded=true]'),
          fits: button.scrollWidth <= button.clientWidth && button.scrollHeight <= button.clientHeight &&
            css.whiteSpace === 'nowrap' && button.clientHeight === 44 && button.parentElement.clientHeight === 58,
        };
      }));
      const en = language === 'en';
      assert.equal(styles[name][2].label, name === 'collapsed' ? (en ? 'Show keys' : '展开遥控') : (en ? 'Hide keys' : '收起遥控'));
      if (name === 'starting') assert.equal(styles[name][1].label, en ? 'Starting…' : '开启中…');
      if (name === 'talk') {
        const badge = page.locator('#on-air');
        assert.equal(await badge.textContent(), en ? 'Talk on' : '对讲中');
        assert.ok(await badge.evaluate(el => el.clientHeight <= 32 && el.clientWidth >= el.scrollWidth));
      } else assert.equal(await page.locator('#on-air').count(), 0);
      for (const b of styles[name]) {
        assert.ok(b.fits, JSON.stringify(b));
        assert.equal(b.color, b.active ? 'rgb(33, 99, 66)' : 'rgb(25, 25, 25)');
        assert.equal(b.background, b.active ? 'rgb(235, 245, 239)' : 'rgb(242, 242, 242)');
      }
      if (name !== 'collapsed') assert.deepEqual(snapshots[name], snapshots.expanded);
      await shot(name + (simulated ? '-simulated' : ''));
    };
    await record('collapsed');
    await page.locator('[aria-expanded]').tap();
    await record('expanded');
    assert.equal(Object.keys(snapshots.expanded).length,16);
    for (const key in snapshots.collapsed) assert.deepEqual(snapshots.expanded[key],snapshots.collapsed[key]);
    const box = snapshots.expanded;
    for (const [i,key] of ['sound-toggle','talk','remote'].entries()) {
      const bottom = box['k'+(i+1)];
      assert.ok(Math.abs(box[key][0]-bottom[0]) < 0.1 && Math.abs(box[key][2]-bottom[2]) < 0.1);
      assert.equal(bottom[3],44);
    }
    assert.equal(box.dpad_up[2],160);
    assert.ok(Math.abs(box.k4[0] - (width-box.k6[0]-box.k6[2])) < 0.1);
    await talk.tap();
    await page.locator('.consent[open]').waitFor();
    await record('consent');
    await page.locator('.consent button').first().tap();
    await record('cancelled');
    await page.waitForTimeout(600);
    await record('cancelled-600ms');
    assert.ok(Object.values(counts).every(n => n === 0));
    await talk.tap();
    await page.locator('.consent .primary').tap();
    if (!simulated) {
      await page.waitForFunction(()=>!!window.grant);
      await record('starting');
      assert.equal(counts.starting,1);
      await page.evaluate(()=>window.grant());
      await page.locator('#talk-hint[data-phase=off]').waitFor();
      await record('unverified');
      const actual = await page.evaluate(()=>({calls:window.inputCalls,tracks:window.tracks.map(t=>t.readyState),packets:window.packets.length}));
      assert.deepEqual(actual,{calls:['setOptions','start','detach','stop'],tracks:['ended'],packets:0});
      console.log(id, JSON.stringify(actual));
    } else {
      await page.locator('#on-air').waitFor();
      await record('talk');
      await page.mouse.move(0,0);
      await page.locator('[data-control=k1]').tap();
      assert.equal(await page.evaluate(()=>window.commands.at(-1).control), 'k1');
      await page.locator('#on-air').waitFor();
      await talk.tap();
      assert.equal(await page.locator('#on-air').count(),0);
      assert.equal(await page.evaluate(()=>window.stops),1);
      await record('stopped');
      for (const reason of ['loss','hidden','disconnect']) {
        await talk.press('Space');
        await page.locator('#on-air').waitFor();
        await page.evaluate(reason => {
          if (reason === 'loss') window.lose();
          if (reason === 'disconnect') window.remoteClose();
          if (reason === 'hidden') {
            Object.defineProperty(document,'hidden',{configurable:true,value:true});
            document.dispatchEvent(new Event('visibilitychange'));
            delete document.hidden;
            document.dispatchEvent(new Event('visibilitychange'));
          }
        },reason);
        await page.locator('#on-air').waitFor({state:'detached'});
      }
      assert.equal(await page.evaluate(()=>window.stops),4);
    }
    fs.writeFileSync(path.join(dir,id+(simulated?'-simulated':'')+'.json'),JSON.stringify({counts,snapshots,styles},null,2));
  } finally { await page.close(); }
}
(async()=>{
  await simulate();
  const browser = await chromium.launch({args:['--use-fake-device-for-media-stream','--use-fake-ui-for-media-stream']});
  try {
    for (const mini of [false,true]) for (const language of ['zh-CN','en'])
      for (const [width,height] of [[390,844],[320,568]]) for (const mock of [false,true])
        await check(browser,mini,language,width,height,mock);
  } finally { await browser.close(); }
})();
