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
    async connect(options){window.connectedWith=options}
    disconnect(){window.released=true}
    subscribeVideo(){
      window.sendVideo = () => this.listeners.get('videoChannelMessage-11')?.({data:new ArrayBuffer(24)});
      window.disconnectDevice = () => this.listeners.get('connectionStateChange')?.({state:'disconnected'});
    }
    unsubscribeVideo(){}
    async sendCommand(){window.sentCommand=true}
  }
  export const TiRtcVideoOutput=()=>({attach(){},detach(){}});
  export const TiRtcAudioOutput=TiRtcVideoOutput;
  export class TiRtcAudioInput{setOptions(){} start(){window.mic=true} stop(){window.mic=false} attach(){} detach(){}}
`;
async function check(browser, embedded, expiry, revokeOnRetry = false) {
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
        if (revokeOnRetry && requests.length > 1) return route.fulfill({status:403,json:{code:40300,msg:"fixture"}});
        const data={token:'rtc',app_id:'app',device_name:'客厅',profiles:{voip:{up_video_mt:'none',up_video_streamid:4}}};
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
      await page.waitForFunction(()=>window.sendVideo);
      assert.deepEqual(await page.evaluate(()=>window.connectedWith),{deviceId:"one",token:"rtc"});
      assert.equal(await page.evaluate(()=>window.sentCommand),undefined);
      assert.equal(await talk.isDisabled(),true);
      assert.doesNotMatch(await page.getByRole('status').textContent(),/^已连接/);
      assert.equal(requests.length,1);
      assert.equal(await page.evaluate(()=>window.mic),undefined);
      if (revokeOnRetry) {
        await page.evaluate(()=>window.disconnectDevice());
        await page.evaluate(()=>{window.connectedWith=undefined});
        await page.getByRole('button',{name:'重新连接'}).waitFor();
        await page.evaluate(()=>window.sendVideo());
        assert.equal(await talk.isDisabled(),true);
        await page.getByRole("button",{name:"重新连接"}).click();
        await page.getByText("当前账号无权查看该设备",{exact:true}).waitFor();
        assert.equal(requests.length,2);
        assert.equal(await page.evaluate(()=>window.connectedWith),undefined);
        return;
      }
      await page.evaluate(()=>window.sendVideo());
      await talk.focus();
      await page.waitForFunction(()=>document.querySelector('.player-controls button')?.disabled===false);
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
    if (!expiry) {
      await page.evaluate(()=>window.dispatchEvent(new Event('pagehide')));
      assert.equal(await page.evaluate(()=>window.released),true);
      assert.equal(requests.length,1);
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
