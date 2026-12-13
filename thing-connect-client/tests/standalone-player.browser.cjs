const {chromium} = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const assert = require('node:assert/strict');
const path = require('node:path');
const root = path.resolve(__dirname, '..');
const app = 'https://player.test';
const sdk = `
  export const TiRtc={initialize(){},async videoOutputReady(){}};
  export const TiRtcInitOptions=x=>x;
  export class TiRtcConn {
    listeners=new Map();
    on(name, listener){ this.listeners.set(name, listener); }
    off(name, listener){ if (this.listeners.get(name) === listener) this.listeners.delete(name); }
    async connect(){}
    disconnect(){}
    subscribeVideo(){
      window.subscribeAfterAdmission = window.watchAdmitted === true;
      window.sendVideo = () => this.listeners.get('videoChannelMessage-11')?.({data:new ArrayBuffer(24)});
      window.disconnectDevice = () => this.listeners.get('connectionStateChange')?.({state:'disconnected'});
    }
    unsubscribeVideo(){}
    sendCommand({commandId,data}){
      window.watchCommand={commandId,body:JSON.parse(new TextDecoder().decode(data))};
      return new Promise(() => {
        window.ackWatch = () => {
          window.watchAdmitted = true;
          this.onCommand({commandId:0x18001,data:new TextEncoder().encode('{"ok":true}').buffer});
        };
      });
    }
  }
  export const TiRtcVideoOutput=()=>({attach(){},detach(){}});
  export const TiRtcAudioOutput=TiRtcVideoOutput;
  export class TiRtcAudioInput{setOptions(){} start(){window.mic=true} stop(){window.mic=false} attach(){} detach(){}}
`;
async function check(browser, embedded, expiry, denied = false) {
  const page = await browser.newPage({viewport:{width:embedded?390:1440,height:840}});
  try {
    const requests = [], errors = [];
    page.on('pageerror', e => errors.push(e.message));
    await page.addInitScript(() => localStorage.setItem('token','{"data":"browser"}'));
    let ready;
    const bridgeReady = new Promise(resolve => {ready=resolve});
    await page.route('https://res.wx.qq.com/**', async route => {
      if (expiry === 'early') await bridgeReady;
      await route.fulfill({contentType:'text/javascript',body:`window.wx={miniProgram:{
        reLaunch({url}){(window.logins??=[]).push(url)},navigateBack(){window.wentBack=true}
      }}`});
    });
    await page.route(app+'/**', async route => {
      const url = new URL(route.request().url());
      assert.equal(url.searchParams.has('mini_token'),false);
      if(url.pathname==='/v1/config/language.js')return route.fulfill({contentType:'text/javascript',body:'window.WebLanguageConfig={default:"zh-CN",allow_switch:true};'+require('node:fs').readFileSync(path.join(root,'../thing-connect/internal/webui/runtime.js'),'utf8')});
      if(url.pathname.startsWith('/v1/user/')){
        requests.push(route.request().headers().authorization);
        if(expiry==='late') await page.waitForFunction(()=>!!window.wx?.miniProgram);
        if(expiry)return route.fulfill({status:401,body:'unauthorized'});
        assert.equal(url.pathname,'/v1/user/device/watch');
        assert.equal(route.request().method(),'POST');
        assert.deepEqual(route.request().postDataJSON(),{device_id:'one'});
        const data={token:'rtc',app_id:'app',device_name:'客厅',...(embedded?{watch_grant:'fixture-grant'}:{})};
        return route.fulfill({json:{code:200,data}});
      }
      if(url.pathname==='/static/js/tirtc.es.min.js')return route.fulfill({contentType:'text/javascript',body:sdk});
      if(url.pathname==='/static/js/mini-program-page.js') return route.fulfill({path:path.join(root,'src/assets/web/js/mini-program-page.js')});
      const file=url.pathname==='/player'?'index.html':url.pathname.startsWith('/static/player/')?url.pathname.slice('/static/player/'.length):null;
      if(!file)return route.abort();
      return route.fulfill({path:path.join(root,'dist/player',file)});
    });
    await page.goto(app+'/player?device_id=one'+(embedded?'&source=miniprogram#mini_token=native':''),{waitUntil:'domcontentloaded'});
    if(expiry){
      await page.locator('#mini-session-expired').waitFor();
      ready();
      await page.waitForFunction(()=>window.logins?.length===1);
      assert.deepEqual(await page.evaluate(()=>window.logins),['/pages/login/index?expired=1']);
    } else {
      const talk=page.getByRole('button',{name:'按住说话'});
      if (embedded) {
        await page.waitForFunction(()=>window.ackWatch);
        assert.deepEqual(await page.evaluate(()=>window.watchCommand),{commandId:0x18000,body:{watch_grant:'fixture-grant'}});
        assert.equal(await talk.isDisabled(),true);
        await page.evaluate(()=>window.ackWatch());
      }
      await page.waitForFunction(()=>window.sendVideo);
      assert.equal(await talk.isDisabled(),true);
      assert.doesNotMatch(await page.getByRole('status').textContent(),/^已连接/);
      if (denied) {
        await page.evaluate(()=>window.disconnectDevice());
        await page.getByRole('button',{name:'重新连接'}).waitFor();
        await page.evaluate(()=>window.sendVideo());
        assert.equal(await talk.isDisabled(),true);
        return;
      }
      await page.evaluate(()=>window.sendVideo());
      await talk.focus();
      await page.waitForFunction(()=>document.querySelector('.player-controls button')?.disabled===false);
      if (embedded) assert.equal(await page.evaluate(()=>window.subscribeAfterAdmission),true);
      await talk.press('Space',{delay:100});
      assert.equal(await page.evaluate(()=>window.mic),false);
      if(embedded){
        assert.equal(await page.locator('header').count(),0);
        assert.equal(await page.getByRole('button',{name:/返回设备列表/}).count(),0);
        await page.getByRole('button',{name:'English'}).click();
        await page.locator('.player-heading').getByRole('button',{name:'简体中文'}).waitFor();
      }else{
        assert.equal(await page.getByRole('button',{name:/返回设备列表/}).count(),1);
      }
    }
    assert.equal(new URL(page.url()).hash,'');
    assert.equal(await page.evaluate(()=>localStorage.getItem('token')),embedded?'{"data":"browser"}':'browser');
    assert.ok(requests.length && requests.every(v=>v==='Bearer '+(embedded?'native':'browser')));
    assert.deepEqual(errors,[]);
  } finally {await page.close();}
}
(async()=>{
 const browser=await chromium.launch({executablePath:process.env.PLAYWRIGHT_CHROMIUM || undefined,args:['--no-sandbox']});
 try {await check(browser,false,false);await check(browser,false,false,true);await check(browser,true,false);await check(browser,true,'early');await check(browser,true,'late');}
 finally {await browser.close();}
})().catch(e=>{console.error(e);process.exitCode=1});
