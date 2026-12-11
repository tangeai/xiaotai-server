const { chromium } = require(process.env.PLAYWRIGHT_MODULE || '../../../thing-connect-client/node_modules/playwright');
const fs = require('fs'), path = require('path'), http = require('http'), assert = require('assert/strict');
const root = path.resolve(__dirname, '../..');
const {execFileSync} = require('child_process');
const pages=JSON.parse(execFileSync(process.env.GO || 'go',['run','./www/tests/fixtures/public-pages'],{cwd:root,env:process.env,encoding:'utf8'}));
const han = /[\u3400-\u9fff]/;
const server = http.createServer((req, res) => {
 const url = new URL(req.url, 'http://localhost');
 if (url.pathname === '/v1/config/language.js') {
  res.setHeader('Content-Type', 'text/javascript');
  return res.end('window.WebLanguageConfig={default:"auto",allow_switch:true};'+fs.readFileSync(root+'/internal/webui/runtime.js','utf8')+';WebI18n.addMessages('+fs.readFileSync(root+'/internal/webui/common.json','utf8')+');');
 }
 if(pages[url.pathname]) {res.setHeader('Content-Type','text/html');return res.end(pages[url.pathname]);}
 const file = url.pathname.startsWith('/static/legal/') ? path.join(root, '../thing-connect-client/src/legal', path.basename(url.pathname)) : url.pathname.startsWith('/site-assets/') ? root+'/admin/admin-web/dist/website/assets/'+url.pathname.slice('/site-assets/'.length) : url.pathname.startsWith('/static/') ? root+'/../thing-connect-client/src/assets/web/'+url.pathname.slice('/static/'.length) : null;
 if (!file || !fs.existsSync(file)) { res.writeHead(404); return res.end(); }
 res.setHeader('Content-Type',file.endsWith('.js')?'text/javascript':file.endsWith('.css')?'text/css':file.endsWith('.json')?'application/json':'text/html');res.end(fs.readFileSync(file));
});
(async () => {
 await new Promise(resolve=>server.listen(0,'127.0.0.1',resolve));
 const browser = await chromium.launch({headless:true,executablePath:process.env.PLAYWRIGHT_CHROMIUM || undefined,args:['--no-sandbox']});
 try {
  const context=await browser.newContext({locale:'fr-FR'}), page=await context.newPage(), errors=[];
  page.on('pageerror',error=>errors.push(error.message));
  async function english(label) {
   const leftovers=await page.evaluate(()=>{
    const han=/[\u3400-\u9fff]/, found=[];
    const walker=document.createTreeWalker(document.body,NodeFilter.SHOW_TEXT);
    while(walker.nextNode()) {const n=walker.currentNode,p=n.parentElement;if(p.closest('script,style,[data-language-toggle],[data-site-language-toggle],.ant-dropdown-hidden')||!p.getClientRects().length)continue; if(han.test(n.textContent))found.push(n.textContent.trim());}
    for(const e of document.querySelectorAll('input[placeholder],textarea[placeholder]'))if(e.getClientRects().length&&han.test(e.placeholder))found.push(e.placeholder);
    return [...new Set(found)];
   });
   assert.deepEqual(leftovers,[],label+' untranslated UI');
   assert.equal(await page.locator('html').getAttribute('lang'),'en',label);
  }
  const base='http://127.0.0.1:'+server.address().port;
  const noScriptPage = await browser.newPage({ javaScriptEnabled: false });
  try {
   const homepage = await noScriptPage.goto(base + '/');
   assert.equal(homepage.status(), 200);
   assert.equal(await noScriptPage.locator('#hero-dl-btn').getAttribute('href'),
    'https://icam-media-cloud-user-public.oss-cn-shenzhen.aliyuncs.com/xiaotai/sim/XiaoTai-Sim-Windows-x64.zip');
   for (const name of ['terms', 'privacy']) {
    const response = await noScriptPage.goto(base + '/static/legal/' + name + '.html');
    assert.equal(response.status(), 200);
    assert.match(await noScriptPage.locator('main h1').innerText(), /小钛/);
    assert.match(await noScriptPage.locator('main .meta').innerText(), /文本更新日期/);
    assert.ok(await noScriptPage.locator('main h2#s1').isVisible());
   }
  } finally {
   await noScriptPage.close();
  }
  await page.goto(base+'/boards');
  await english('French browser uses English');
  async function changeSystemLanguage(locale) {
    await page.evaluate(value => {
      Object.defineProperty(navigator, 'language', {configurable:true, value});
      window.dispatchEvent(new Event('languagechange'));
    }, locale);
  }
  await changeSystemLanguage('zh-Hant-TW');
  assert.equal(await page.locator('html').getAttribute('lang'), 'zh-CN');
  assert.equal(await page.locator('[data-site-language-toggle]').first().innerText(), 'English');
  await changeSystemLanguage('ja-JP');
  await english('Japanese browser uses English');
  await page.locator('[data-site-language-toggle]').first().click();
  await changeSystemLanguage('de-DE');
  assert.equal(await page.locator('html').getAttribute('lang'), 'zh-CN');
  await page.reload();
  assert.equal(await page.locator('html').getAttribute('lang'), 'zh-CN');
  await page.locator('[data-site-language-toggle]').first().click();
  for(const url of ['/','/boards','/getting-started','/faq','/guides/simulator','/guides/wechat-voip','/guides/linux-device','/boards/demo','/static/legal/terms.html#service','/static/legal/privacy.html']) {
   await page.goto(base+url);await page.waitForTimeout(250);await english(url);
   if(url.includes('/legal/'))assert(page.url().includes('.en.html'),'legal page follows English preference');
   if (pages[url]) {
    assert.deepEqual(await page.locator('.site-header #nav-links a:not([hidden])').evaluateAll(links => links.map(link => link.getAttribute('href'))), [
     'https://community.tangeai.cn', 'https://github.com/tangeai/xiaotai', '/login', '/register',
    ], url + ' public navigation');
    assert.deepEqual(await page.locator('.site-footer .footer-links a').evaluateAll(links => links.map(link => link.getAttribute('href'))), [
     '/getting-started', '/faq', 'https://docs.tange.ai/products/tirtc/', 'https://community.tangeai.cn',
    ], url + ' public footer');
   }
   if (url === '/boards') {
    const adaptation = page.getByRole('link', { name: /Suggest a board on GitHub/ });
    assert.equal(await adaptation.getAttribute('href'), 'https://github.com/tangeai/xiaotai/discussions/42');
    assert.equal(await page.locator('main nav a[href="/getting-started"], main nav a[href="/faq"]').count(), 0);
    await page.locator('[data-open-qr="support"]').click();
    assert(await page.getByRole('dialog', { name: 'Business and technical enquiries' }).isVisible());
    await page.keyboard.press('Escape');
   }
   if (url === '/') {
    await page.locator('#tab-sim').click();
    const screenshot = page.locator('.stage-sim-image');
    const simulatorCaption = page.locator('#stage-sim .stage-caption');
    assert.equal(await simulatorCaption.innerText(), 'Try real-time AI audio and video on your computer without a development board.');
    assert.match(await screenshot.getAttribute('src'), /simulator-desktop-en\.png/);
    assert(await screenshot.evaluate(image => image.decode().then(() => image.naturalWidth > 0)));
    await page.getByRole('button', { name: /Enlarge screenshot/ }).click();
    const preview = page.getByRole('dialog', { name: 'Xiaotai desktop simulator window' });
    await english('home with the simulator preview open');
    assert.match(await preview.locator('img').getAttribute('src'), /simulator-desktop-en\.png/);
    assert.equal(await page.locator('.netdisk-download').count(), 0);
    await page.evaluate(() => WebI18n.setLanguage('zh-CN'));
    assert.equal(await simulatorCaption.innerText(), '不用开发板，在电脑上体验AI实时音视频。');
    const chinesePreview = page.getByRole('dialog', { name: '小钛桌面模拟器界面' });
    assert.match(await chinesePreview.locator('img').getAttribute('src'), /simulator-desktop\.png/);
    assert.equal(await page.locator('.netdisk-download').count(), 0);
    await page.evaluate(() => WebI18n.setLanguage('en'));
    await page.keyboard.press('Escape');
    for (const [platform, releaseName] of [['win', 'Windows-x64'], ['mac', 'macOS-arm64']]) {
      await page.locator(`[data-os="${platform}"]`).click();
      if (await page.locator('#source-drawer').isHidden()) await page.locator('#toggle-source').click();
      await page.locator('#drawer-alt').click();
      await page.locator('#open-sim-preview').click();
      const href = `https://icam-media-cloud-user-public.oss-cn-shenzhen.aliyuncs.com/xiaotai/sim/XiaoTai-Sim-${releaseName}.zip`;
      for (const language of ['zh-CN', 'en']) {
        await page.evaluate(language => WebI18n.setLanguage(language), language);
        assert.equal(await page.locator('#hero-dl-btn').getAttribute('href'), href);
        assert.equal(await page.locator('#sim-preview[open] #sim-preview-download').getAttribute('href'), href);
        assert((await page.locator('#drawer-code').textContent()).includes(`"${href}"`));
      }
      await page.keyboard.press('Escape');
    }
    await page.route('https://player.bilibili.com/**', route => route.fulfill({ body: 'Video player fixture' }));
    await page.locator('[data-os="linux"]').click();
    await page.locator('#drawer-alt').click();
    assert.equal(await page.locator('#drawer-alt').innerText(), 'Linux C reference implementation');
    await page.locator('#tab-video').click();
    const frame = page.locator('#stage-video-frame iframe');
    assert.equal(await frame.getAttribute('title'), 'Xiaotai feature demo');
    assert.match(await page.locator('meta[name="description"]').getAttribute('content'), /^Download the Xiaotai/);
    await english('home with the source drawer and video open');
    await page.evaluate(() => WebI18n.setLanguage('zh-CN'));
    assert.equal(await frame.getAttribute('title'), '探鸽 · 小钛功能演示');
    assert.match(await screenshot.getAttribute('src'), /simulator-desktop\.png/);
    assert(await screenshot.evaluate(image => image.decode().then(() => image.naturalWidth > 0)));
    assert.equal(await page.locator('#drawer-alt').innerText(), 'Linux C 参考实现');
    assert.equal(await page.locator('.binding-guide a').innerText(), '进入控制台');
    await page.keyboard.press('Escape');
    await page.locator('[data-open-qr="miniprogram"]').click();
    const dialog = page.locator('#qr-miniprogram');
    assert.equal(await dialog.locator('strong').innerText(), '在微信里体验小钛');
    await page.evaluate(() => WebI18n.setLanguage('en'));
    assert.equal(await dialog.locator('strong').innerText(), 'Try Xiaotai on WeChat');
    assert.equal(await dialog.locator('img').getAttribute('alt'), 'WeChat mini-program QR code');
    await english('home with the QR dialog open');
    await page.keyboard.press('Escape');
    const docsURL = 'https://github.com/tangeai/xiaotai-sim/blob/main/README.en.md';
    const helpLink = page.getByRole('link', { name: 'Simulator won’t open?' });
    assert.equal(await helpLink.getAttribute('href'), docsURL);
    assert(await page.locator('#open-help').isHidden());
    await context.route(docsURL, route => route.fulfill({ body: 'English simulator documentation fixture' }));
    const [docs] = await Promise.all([page.waitForEvent('popup'), helpLink.click()]);
    await docs.waitForURL(docsURL);
    await docs.close();
    assert(await page.locator('#help-modal').isHidden());
    await page.evaluate(() => WebI18n.setLanguage('zh-CN'));
    assert(await page.locator('.sim-help-doc').isHidden());
    await page.locator('#open-help').click();
    await page.locator('[data-help-tab="mac"]').click();
    assert.match(await page.locator('#help-macos').innerText(), /Apple 芯片/);
    await page.keyboard.press('Escape');
    await page.evaluate(() => WebI18n.setLanguage('en'));
   }
   if(pages[url.split('#')[0]] && url!=='/' && url!=='/boards') {
    await page.evaluate(()=>WebI18n.setLanguage('zh-CN'));
    assert.equal(await page.locator('html').getAttribute('lang'),'zh-CN');
    if(url==='/getting-started')assert.match(await page.title(), /^设备音视频与 AI 接入指南/);
    if(url==='/faq')assert.match(await page.title(), /^设备接入常见问题/);
    if(url==='/boards/demo')assert.equal(await page.locator('.board-video-play').getAttribute('aria-label'),'播放演示视频 · Fixture board');
    await page.evaluate(()=>WebI18n.setLanguage('en'));await english(url+' after switching back');
    if(url==='/boards/demo')assert.equal(await page.locator('.board-video-play').getAttribute('aria-label'),'Play demo video · Fixture board');
    if(url==='/getting-started')assert.equal(await page.locator('.hero-actions a').first().getAttribute('href'), '/#routes');
    if(url==='/faq')assert.equal(await page.locator('#hardware-required .faq-answer a').getAttribute('href'), '/#routes');
    for(const width of [320,390,1440]) {
     await page.setViewportSize({width,height:900});
     assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),url+' English overflow at '+width);
     assert(await page.locator('[data-site-language-toggle]').isVisible(),url+' language switch at '+width);
    }
    await page.setViewportSize({width:390,height:844});
    await page.evaluate(() => localStorage.setItem('token', 'fixture-session'));
    await page.reload();
    const menu = page.locator('.menu-button');
    await menu.click();
    assert(await page.locator('[data-auth-user][href="/devices"]').isVisible());
    assert.equal(await page.locator('[data-auth-guest]:visible').count(), 0);
    await page.keyboard.press('Escape');
    assert.equal(await menu.getAttribute('aria-expanded'), 'false');
    await page.evaluate(() => localStorage.removeItem('token'));
    await page.setViewportSize({width:1440,height:900});
   }
   console.log('PASS English '+url);
  }
  await page.evaluate(()=>WebI18n.setLanguage('zh-CN'));
  await page.waitForURL('**/privacy.html');
  assert.equal(await page.locator('html').getAttribute('lang'),'zh-CN');
  assert(han.test(await page.locator('h1').innerText()));
  await page.evaluate(()=>WebI18n.setLanguage('en'));
  await page.waitForURL('**/privacy.en.html');
  assert.deepEqual(errors,[]);
 } finally {await browser.close();await new Promise(resolve=>server.close(resolve));}
})().catch(error=>{console.error(error);process.exitCode=1;server.close();});
