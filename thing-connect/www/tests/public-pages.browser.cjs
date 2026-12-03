const { chromium } = require(process.env.PLAYWRIGHT_MODULE || '../../../thing-connect-client/node_modules/playwright');
const fs = require('node:fs');
const path = require('node:path');
const http = require('node:http');
const assert = require('node:assert/strict');

const root = path.resolve(__dirname, '../..');
const output = path.join(root, '../output/playwright');
fs.mkdirSync(output, { recursive: true });

const languageScript = 'window.WebLanguageConfig={default:"zh-CN",allow_switch:true};'
  + fs.readFileSync(root + '/internal/webui/runtime.js', 'utf8')
  + ';WebI18n.addMessages(' + fs.readFileSync(root + '/internal/webui/common.json', 'utf8') + ');';
const contentTypes = { '.js': 'text/javascript', '.css': 'text/css', '.html': 'text/html', '.png': 'image/png', '.svg': 'image/svg+xml' };
const server = http.createServer((req, res) => {
  const { pathname } = new URL(req.url, 'http://localhost');
  if (pathname === '/v1/config/language.js') {
    res.setHeader('Content-Type', 'text/javascript');
    return res.end(languageScript);
  }
  const file = pathname.startsWith('/site-assets/')
    ? path.join(root, 'admin/admin-web/dist/website/assets', pathname.slice('/site-assets/'.length))
    : { '/': root + '/www/templates/index.html', '/boards': root + '/www/templates/boards.html' }[pathname];
  if (!file || !fs.existsSync(file)) {
    res.writeHead(404);
    return res.end();
  }
  res.setHeader('Content-Type', contentTypes[path.extname(file)] || 'application/octet-stream');
  res.end(fs.readFileSync(file));
});

const boardImage = '/v1/board-images/' + 'a'.repeat(64) + '.png';
const missingImage = '/v1/board-images/' + 'b'.repeat(64) + '.png';
const sampleBoard = {
  name: '小钛开发板完整型号与名称检查',
  model: 'ESP32-S3-DISPLAY-LONG-MODEL-NUMBER',
  vendor: '测试厂商',
  chip: 'ESP32-S3',
  adaptation_status: 'ready',
  summary: '用于浏览器交互验证的测试开发板。',
  detail_slug: 'sample',
  capabilities: ['AI 对话', '实时音视频', '设备对讲'],
  effect_video_url: 'https://www.bilibili.com/video/BV1qrJ166EEv/',
  web_flasher_url: 'https://example.test/flash',
  repository_url: 'https://github.com/example/sample',
  firmware_url: 'https://example.test/firmware',
  flashing_guide_url: 'https://example.test/guide',
  image_url: boardImage,
};
const featured = Array.from({ length: 4 }, (_, i) => ({
  ...sampleBoard,
  name: sampleBoard.name + ' ' + (i + 1),
  detail_slug: 'sample-' + i,
  effect_video_url: i === 0 ? sampleBoard.effect_video_url : '',
  image_url: i === 1 ? missingImage : boardImage,
}));
const releaseBase = 'https://github.com/tangeai/xiaotai-sim/releases/latest/download/';
const windowsZip = releaseBase + 'XiaoTai-Sim-Windows-x64.zip';
const macZip = releaseBase + 'XiaoTai-Sim-macOS-arm64.zip';

async function assertNoOverflow(page, description) {
  assert(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth), description);
}

async function assertStage(page, name) {
  const active = page.locator('#hero-stage .stage-slide.active');
  assert.equal(await active.count(), 1);
  assert.equal(await active.getAttribute('data-stage'), name);
  assert.equal(await active.getAttribute('aria-hidden'), 'false');
  assert.equal(await page.locator('#hero-stage [inert]').count(), 3);
}

async function testLayouts(page, base) {
  for (const width of [320, 390, 768, 1024, 1100, 1200, 1280, 1366, 1440, 1920]) {
    await page.setViewportSize({ width, height: 900 });
    for (const url of ['/', '/boards']) {
      await page.goto(base + url);
      const card = page.locator(url === '/' ? '.catalog-card' : '.featured-card').first();
      await card.waitFor();
      for (const language of ['zh-CN', 'en']) {
        if (await page.locator('html').getAttribute('lang') !== language)
          await page.locator('[data-site-language-toggle]').click();
        await assertNoOverflow(page, url + ' overflow at ' + width + ' ' + language);
        if (url === '/') {
          const links = page.locator('#nav-links a:not([hidden])');
          assert.deepEqual(await links.evaluateAll(items => items.map(link => link.getAttribute('href'))),
            ['https://community.tangeai.cn', 'https://github.com/tangeai/xiaotai', '/login', '/register']);
          assert.equal(await links.locator('svg[aria-hidden="true"]').count(), 4);
          const languageButton = page.locator('[data-site-language-toggle]');
          assert(await languageButton.evaluate(button => getComputedStyle(button, '::before').maskImage !== 'none'));
          if (width > 1080) assert(await links.last().isVisible());
          if (width === 320) {
            assert(await page.locator('#site-name').evaluate(brand => brand.scrollWidth <= brand.clientWidth));
          }
        }
        if (width <= 768) {
          const menu = page.locator('.menu-button');
          const box = await menu.boundingBox();
          assert(box.width >= 43.99 && box.height >= 43.99);
          await menu.click();
          if (url === '/') {
            assert.equal(await page.locator('#nav-links a:visible').count(), 4);
            await assertNoOverflow(page, 'homepage mobile menu overflow at ' + width + ' ' + language);
          }
          await page.keyboard.press('Escape');
          assert.equal(await menu.getAttribute('aria-expanded'), 'false');
          assert(await menu.evaluate(el => el === document.activeElement));
          await menu.click();
          await page.mouse.click(2, 850);
          assert.equal(await menu.getAttribute('aria-expanded'), 'false');
        }
        assert.deepEqual(await card.locator('.catalog-actions a').evaluateAll(links => links.map(a => a.href)), [
          sampleBoard.web_flasher_url, sampleBoard.flashing_guide_url, sampleBoard.firmware_url, sampleBoard.repository_url,
        ]);

        if (width === 390) {
          await card.locator('.board-video-play').click();
          const player = new URL(await page.locator('.board-video-dialog iframe').getAttribute('src'));
          assert.equal(player.searchParams.get('bvid'), 'BV1qrJ166EEv');
          await page.keyboard.press('Escape');
          await page.locator('.board-video-dialog').waitFor({ state: 'detached' });
        }
        if (url === '/') {
          assert.equal(await page.locator('.catalog-card').count(), 3);
          assert.equal(await page.locator('.catalog-card .board-status,.catalog-card .board-capabilities').count(), 0);
          assert.equal(await card.locator('h3 a').getAttribute('href'), '/boards/sample-0');
          assert.equal(await page.locator('.chip-tags span').count(), 16);
          assert.equal(await page.locator('.proto-bar').count(), 0);
          const github = page.locator('.hero-github');
          assert.equal(await github.getAttribute('href'), 'https://github.com/tangeai/xiaotai');
          assert.equal(await github.getAttribute('aria-label'), language === 'zh-CN'
            ? '在 GitHub 查看 xiaotai 仓库'
            : 'View the xiaotai repository on GitHub');
          assert(await github.locator('svg use').evaluate(mark => mark.getBBox().width > 0));
          const title = await page.locator('#hero-title-line').boundingBox();
          const icon = await github.boundingBox();
          const accent = await page.locator('#hero-accent-line').boundingBox();
          assert(icon.y >= title.y + title.height && icon.y + icon.height <= accent.y);
          assert.equal(await page.locator('.mobile-previews').isVisible(), width <= 680);
          if (width === 390) {
            await page.locator('.product-art').filter({ hasNot: page.locator('.board-video-play') }).last().click();
            assert.equal(await page.locator('.board-video-dialog').count(), 0);
          }
          if (language === 'zh-CN' && [320, 390, 1440].includes(width)) {
            await page.evaluate(() => scrollTo(0, 0));
            await page.screenshot({ path: path.join(output, 'home-full-' + width + '.png'), fullPage: true });
          }
        } else {
          assert.match(await page.locator('.board-capabilities').innerText(), /实时音视频/);
          await card.locator('.detail').click();
          await page.getByRole('dialog', { name: sampleBoard.name }).waitFor();
          assert.equal(await card.locator('h2 a').getAttribute('href'), '/boards/sample');
          assert.equal(await page.locator('#detail-page').getAttribute('href'), '/boards/sample');
          assert(await page.locator('#detail-guide').isVisible());
          assert(await page.locator('#detail-buy').isHidden());
          const box = await page.locator('#detail-dialog').boundingBox();
          assert(box.x >= 0 && box.x + box.width <= width);
          await page.keyboard.press('Escape');
          assert(await page.locator('#detail-dialog').isHidden());
        }
      }
    }
  }
}

async function testHero(page, base) {
  await page.setViewportSize({ width: 1366, height: 768 });
  await page.goto(base + '/');
  await page.locator('.catalog-card').first().waitFor();
  for (const language of ['zh-CN', 'en']) {
    await page.evaluate(value => SiteI18n.setLanguage(value), language);
    const bottom = await page.locator('#rtc-strip').evaluate(el => el.getBoundingClientRect().bottom);
    assert.equal(await page.locator('.steps-line').count(), 0);
    assert(bottom <= 768, `the feature strip ends at ${bottom}px in the 768px first screen (${language})`);
  }

  const download = page.locator('#hero-dl-btn');
  const board = page.locator('[data-hover-preview="boards"]');
  const video = page.locator('#btn-hero-video');
  const player = page.locator('#stage-video-frame iframe');
  const initialHeight = (await page.locator('#hero-stage').boundingBox()).height;
  const assertFixedHeight = async () => assert.equal((await page.locator('#hero-stage').boundingBox()).height, initialHeight);
  await assertStage(page, 'default');
  await download.hover();
  await page.mouse.move(10, 10);
  await page.waitForTimeout(220);
  await assertStage(page, 'default');
  await download.hover();
  await page.locator('[data-stage="sim"].active').waitFor();
  await assertStage(page, 'sim');
  await assertFixedHeight();
  assert(await page.locator('.stage-sim-image').evaluate(img => img.decode().then(() => img.naturalWidth > 0)));
  await board.hover();
  await page.locator('[data-stage="boards"].active').waitFor();
  await assertStage(page, 'boards');
  await assertFixedHeight();
  assert.deepEqual(await page.locator('#stage-boards strong').allTextContents(), featured.slice(0, 3).map(b => b.name));
  assert.deepEqual(await page.locator('#stage-boards img').evaluateAll(images => images.filter(i => i.complete && i.naturalWidth).map(i => i.getAttribute('src'))), [boardImage, boardImage]);
  assert(await page.locator('.stage-board-tile').nth(1).locator('.board-image-fallback').isVisible());

  await page.mouse.move(10, 10);
  await assertStage(page, 'default');
  await page.keyboard.press('Tab');
  await download.focus();
  await page.locator('[data-stage="sim"].active').waitFor();
  await assertStage(page, 'sim');
  await page.keyboard.press('Tab');
  assert(await board.evaluate(el => el === document.activeElement));
  await page.locator('[data-stage="boards"].active').waitFor();
  await assertStage(page, 'boards');
  await page.keyboard.press('Tab');
  await assertStage(page, 'default');

  for (const close of [
    () => page.keyboard.press('Escape'),
    () => page.locator('#close-stage-video').click(),
    () => video.click(),
  ]) {
    await video.click();
    await assertStage(page, 'video');
    assert((await page.locator('#hero-stage').boundingBox()).height > initialHeight);
    assert.equal(await video.getAttribute('aria-expanded'), 'true');
    const playerURL = new URL(await player.getAttribute('src'));
    assert.equal(playerURL.origin, 'https://player.bilibili.com');
    assert.equal(playerURL.searchParams.get('bvid'), 'BV1uGbZ6HE2i');
    assert.equal(playerURL.searchParams.get('autoplay'), '1');
    await download.hover();
    await assertStage(page, 'video');
    await close();
    await assertStage(page, 'default');
    assert.equal(await video.getAttribute('aria-expanded'), 'false');
    assert.equal(await player.count(), 0);
  }

  await page.locator('[data-cap="live"]').click();
  assert.equal(await page.locator('[data-cap="live"]').getAttribute('aria-pressed'), 'true');
  assert.equal(await page.locator('#rtc-icon-stage .anim-live').count(), 1);
  assert.equal(await page.locator('.anim-live').evaluate(el => getComputedStyle(el, '::after').animationName), 'none');
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await page.clock.install();
  await page.reload();
  await page.mouse.move(10, 10);
  await page.clock.runFor(3800);
  assert.equal(await page.locator('[data-cap="wechat"]').getAttribute('aria-pressed'), 'true');
  await page.locator('#rtc-strip').hover();
  await page.clock.runFor(7600);
  assert.equal(await page.locator('[data-cap="wechat"]').getAttribute('aria-pressed'), 'true');
  await page.locator('[data-cap="intercom"]').click();
  await page.mouse.move(10, 10);
  await page.clock.runFor(7600);
  assert.equal(await page.locator('[data-cap="intercom"]').getAttribute('aria-pressed'), 'true');
  await page.emulateMedia({ reducedMotion: 'reduce' });
}

async function testDownloadsAndDialogs(browser, base) {
  for (const [os, platform, expected] of [
    ['Windows', 'Win32', windowsZip],
    ['macOS', 'MacIntel', macZip],
    ['Linux', 'Linux x86_64', 'https://github.com/tangeai/xiaotai-sim#快速开始'],
  ]) {
    const context = await browser.newContext({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true, reducedMotion: 'reduce' });
    try {
      await context.addInitScript(value => {
        Object.defineProperty(navigator, 'platform', { get: () => value });
        Object.defineProperty(navigator, 'userAgentData', { get: () => undefined });
        Object.defineProperty(navigator, 'clipboard', { value: { writeText: async text => { window.copiedCommand = text; } } });
      }, platform);
      const page = await context.newPage();
      await page.route('https://player.bilibili.com/**', route => route.fulfill({ body: 'Video player fixture' }));
      await page.goto(base + '/');
      const download = page.locator('#hero-dl-btn');
      assert.equal(decodeURI(await download.getAttribute('href')), expected);
      assert.match(await download.innerText(), new RegExp(os));
      await page.locator('#open-help').click();
      const help = page.getByRole('dialog', { name: '模拟器打不开怎么办' });
      const helpTab = help.getByRole('button', { name: os === 'macOS' ? 'macOS' : 'Windows' });
      assert.equal(await helpTab.getAttribute('aria-pressed'), 'true');
      await help.getByRole('button', { name: 'macOS' }).click();
      assert.match(await help.locator('#help-macos').innerText(), /xattr -dr/);
      await assertNoOverflow(page, '390px help dialog overflows');
      await page.keyboard.press('Escape');
      assert(await help.isHidden());
      await download.focus();
      await assertStage(page, 'default');
      const sourceToggle = page.locator('#toggle-source');
      const source = page.locator('#source-drawer');
      if (os === 'Linux') assert(await source.isVisible());
      else {
        assert(await source.isHidden());
        await sourceToggle.click();
      }
      assert.equal(await sourceToggle.getAttribute('aria-expanded'), 'true');
      assert.match(await page.locator('#drawer-code').innerText(), /git clone/);
      await page.locator('#drawer-alt').click();
      assert.match(await page.locator('#drawer-code').innerText(), os === 'Linux' ? /make WERROR=1/ : /releases\/latest\/download/);
      await page.locator('#copy-drawer-code').click();
      await page.waitForFunction(() => window.copiedCommand === document.querySelector('#drawer-code').textContent);
      assert.match(await page.locator('#copy-status').innerText(), /已复制/);
      await assertNoOverflow(page, os + ' drawer overflows on mobile');

      await page.locator('[data-os="mac"]').click();
      assert.equal(await download.getAttribute('href'), macZip);
      await page.locator('[data-os="linux"]').click();
      assert(await source.isVisible());
      await page.goto(base + '/#simulator');
      assert(await source.isVisible());
      await page.setViewportSize({ width: 320, height: 844 });
      await page.locator('#btn-hero-video').click();
      await assertStage(page, 'video');
      await assertNoOverflow(page, '320px video overflows');
      await page.locator('#close-stage-video').click();
      await assertStage(page, 'default');
      await page.locator('[data-open-qr="miniprogram"]').click();
      let dialog = page.getByRole('dialog', { name: '在微信里体验小钛' });
      assert(await dialog.isVisible());
      assert.equal(await dialog.locator('img').getAttribute('src'), '/site-assets/images/wx-xiaotai.png?v=2');
      assert(await dialog.locator('img').evaluate(img => img.decode().then(() => img.naturalWidth > 0)));
      await assertNoOverflow(page, '320px mini-program dialog overflows');
      await page.keyboard.press('Escape');
      assert(await dialog.isHidden());
      await page.locator('[data-open-qr="support"]').click();
      dialog = page.getByRole('dialog', { name: '商务合作与技术咨询' });
      assert.equal(await dialog.locator('img').getAttribute('src'), '/site-assets/images/wecom-support.png');
      assert(await dialog.locator('img').evaluate(img => img.decode().then(() => img.naturalWidth > 0)));
      assert.equal(await dialog.getByRole('link', { name: 'openapi@tange.ai' }).getAttribute('href'), 'mailto:openapi@tange.ai');
      await assertNoOverflow(page, '320px support dialog overflows');
      await dialog.getByRole('button', { name: '关闭' }).click();
      assert(await dialog.isHidden());
    } finally {
      await context.close();
    }
  }

  const phone = await browser.newPage({
    viewport: { width: 390, height: 844 },
    isMobile: true,
    hasTouch: true,
    userAgent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148 Safari/604.1',
  });
  try {
    await phone.route('**/v1/boards', route => route.fulfill({ json: { code: 200, data: { boards: featured } } }));
    await phone.route('**' + boardImage, route => route.fulfill({ path: root + '/www/assets/images/simulator-desktop.png' }));
    await phone.goto(base + '/');
    assert.equal(await phone.locator('#hero-dl-btn').getAttribute('href'), windowsZip);
    assert.match(await phone.locator('#os-hint').innerText(), /请在电脑上打开本页/);
    assert(await phone.locator('.mobile-sim-image').evaluate(img => img.decode().then(() => img.naturalWidth > 0)));
    assert.equal(await phone.locator('#mobile-boards .product-art').count(), 3);
    await assertNoOverflow(phone, 'iPhone thumbnails overflow');
  } finally {
    await phone.close();
  }
}

(async () => {
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
  const base = 'http://127.0.0.1:' + server.address().port;
  const browser = await chromium.launch({ headless: true, executablePath: process.env.PLAYWRIGHT_CHROMIUM || undefined, args: ['--no-sandbox'] });
  try {
    const page = await browser.newPage({ reducedMotion: 'reduce' });
    const errors = [];
    const catalogRequests = [];
    let state = 'ready';
    page.on('pageerror', error => errors.push(error.message));
    await page.route('**/v1/config/site', route => route.fulfill({ json: { code: 200, data: { name: '自定义站点', name_en: 'Custom site' } } }));
    let loadingGate;
    await page.route('**/v1/boards', async route => {
      catalogRequests.push(route.request().url());
      if (state === 'loading') await loadingGate;
      const home = new URL(route.request().headers().referer || base).pathname === '/';
      const boards = state === 'empty' ? [] : home ? featured : [sampleBoard];
      return route.fulfill({ json: state === 'error' ? { code: 50000, msg: '目录加载失败' } : { code: 200, data: { boards } } });
    });
    await page.route('**' + boardImage, route => route.fulfill({ path: root + '/www/assets/images/simulator-desktop.png' }));
    await page.route('https://player.bilibili.com/**', route => route.fulfill({ contentType: 'text/html', body: 'Video player fixture' }));
    await page.addInitScript(() => {
      Object.defineProperty(navigator, 'platform', { get: () => 'Win32' });
      Object.defineProperty(navigator, 'userAgentData', { get: () => undefined });
    });

    await testLayouts(page, base);
    await testHero(page, base);
    await testDownloadsAndDialogs(browser, base);
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(base + '/');
    await page.evaluate(() => localStorage.setItem('token', 'browser-test-token'));
    await page.reload();
    assert(await page.locator('#nav-links [data-auth-user]').isVisible());
    assert.equal(await page.locator('#nav-links [data-auth-guest]:visible').count(), 0);
    await page.evaluate(() => localStorage.removeItem('token'));
    await page.goto(base + '/#routes');
    assert(await page.locator('#routes').isVisible());
    await page.goto(base + '/#boards');
    await page.waitForFunction(() => document.querySelector('#boards').getBoundingClientRect().top < innerHeight / 2);

    const requestCount = catalogRequests.length;
    await page.route(base + '/', async route => {
      const response = await route.fetch();
      const body = (await response.text()).replace('<!-- public:bootstrap -->',
        '<script id="site-brand-data" type="application/json">{"name":"服务端站点","name_en":"SSR site","revision":7}</script>'
        + '<script id="public-catalog-data" type="application/json">{"status":"ready","boards":[{"name":"SSR board","detail_slug":"ssr-board","chip":"TEST"}]}</script>');
      await route.fulfill({ response, body });
    });
    await page.goto(base + '/');
    await page.locator('.catalog-card').first().waitFor();
    assert.equal(await page.locator('.catalog-card h3').innerText(), 'SSR board');
    assert.equal(await page.locator('.catalog-card h3 a').getAttribute('href'), '/boards/ssr-board');
    assert.equal(await page.locator('#stage-boards strong').textContent(), 'SSR board');
    assert.match(await page.locator('.brand [data-i18n="site.brand"]').innerText(), /SSR site|服务端站点/);
    assert.equal(catalogRequests.length, requestCount);
    await page.unroute(base + '/');

    let completeLoading;
    loadingGate = new Promise(resolve => { completeLoading = resolve; });
    state = 'loading';
    await page.goto(base + '/');
    assert.equal(await page.locator('#home-boards').getAttribute('aria-busy'), 'true');
    assert.match(await page.locator('#home-board-state').innerText(), /Loading boards|正在加载开发板/);
    state = 'ready';
    completeLoading();
    await page.locator('.catalog-card').first().waitFor();
    state = 'empty';
    await page.goto(base + '/');
    await page.locator('#home-board-state').waitFor();
    await page.waitForFunction(() => document.querySelector('#home-boards').getAttribute('aria-busy') === 'false');
    assert.match(await page.locator('#home-board-state').innerText(), /No boards|暂无已上架开发板/);
    assert(await page.locator('#home-board-retry').isHidden());
    state = 'error';
    await page.goto(base + '/');
    await page.locator('#home-board-retry').waitFor();
    state = 'ready';
    await page.locator('#home-board-retry').click();
    await page.locator('.catalog-card').first().waitFor();
    state = 'error';
    await page.goto(base + '/boards');
    await page.locator('#catalog-error').waitFor();
    state = 'ready';
    await page.locator('#retry').click();
    await page.locator('.featured-card').waitFor();
    assert(await page.locator('#catalog-error').isHidden());
    await page.goto(base + '/boards#sample');
    await page.getByRole('dialog').waitFor();
    await page.keyboard.press('Escape');
    await page.waitForURL(base + '/boards');

    for (const url of ['/', '/boards']) {
      await page.setViewportSize({ width: 320, height: 900 });
      await page.goto(base + url);
      await page.evaluate(() => SiteI18n.setBrand({ name: '名称'.repeat(20), name_en: 'Long brand '.repeat(3) }));
      await assertNoOverflow(page, 'long configured brand overflows on ' + url);
    }
    assert.deepEqual(errors, []);
    console.log('PASS public pages: responsive layout, bilingual controls, stage previews and video, download drawer, QR dialogs, RTC rotation, catalog hydration and retry');
  } finally {
    await browser.close();
    await new Promise(resolve => server.close(resolve));
  }
})().catch(error => {
  console.error(error);
  server.close();
  process.exitCode = 1;
});
