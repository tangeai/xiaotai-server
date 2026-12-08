const { chromium } = require(process.env.PLAYWRIGHT_MODULE || '../../../thing-connect-client/node_modules/playwright');
const fs = require('node:fs');
const path = require('node:path');
const http = require('node:http');
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');

const root = path.resolve(__dirname, '../..');
const pages = JSON.parse(execFileSync(process.env.GO || 'go', ['run', './www/tests/fixtures/public-pages'], {
  cwd: root,
  encoding: 'utf8',
}));
const bootstrap = /<script id="site-brand-data"[^>]*>.*?<\/script><script id="public-catalog-data"[^>]*>.*?<\/script>/s;
const output = path.join(root, '../output/playwright');
fs.mkdirSync(output, { recursive: true });

const languageScript = 'window.WebLanguageConfig={default:"zh-CN",allow_switch:true};'
  + fs.readFileSync(root + '/internal/webui/runtime.js', 'utf8')
  + ';WebI18n.addMessages(' + fs.readFileSync(root + '/internal/webui/common.json', 'utf8') + ');';
const contentTypes = { '.js': 'text/javascript', '.css': 'text/css', '.html': 'text/html', '.png': 'image/png', '.svg': 'image/svg+xml' };
const nginx = fs.readFileSync(root + '/deploy/nginx/thing-connect.nginx.conf', 'utf8');
const homePolicy = nginx.match(/location = \/ \{[^}]*add_header Content-Security-Policy "([^"]+)"/)[1];
const videoURL = 'https://www.bilibili.com/video/BV1JpsP63EhY/';
const mobilePlayerURL = 'https://www.bilibili.com/blackboard/webplayer/mbplayer.html';
const server = http.createServer((req, res) => {
  const { pathname } = new URL(req.url, 'http://localhost');
  if (pathname === '/v1/config/language.js') {
    res.setHeader('Content-Type', 'text/javascript');
    return res.end(languageScript);
  }
  if (pathname === '/' || pathname === '/boards') {
    res.setHeader('Content-Type', 'text/html');
    if (pathname === '/') res.setHeader('Content-Security-Policy', homePolicy);
    // Use the published shell while the individual scenarios control catalog responses.
    return res.end(pages[pathname].replace(bootstrap, '<!-- public:bootstrap -->'));
  }
  if (pathname === '/boards/demo') {
    res.setHeader('Content-Type', 'text/html');
    return res.end(pages[pathname]);
  }
  const file = pathname.startsWith('/site-assets/')
    ? path.join(root, 'admin/admin-web/dist/website/assets', pathname.slice('/site-assets/'.length))
    : null;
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
  detail_slug: 'demo',
  capabilities: ['AI 对话', '实时音视频', '设备对讲'],
  effect_video_url: 'https://www.bilibili.com/video/BV1qrJ166EEv/',
  web_flasher_url: 'https://example.test/flash',
  repository_url: 'https://github.com/example/sample',
  firmware_url: 'https://example.test/firmware',
  flashing_guide_url: 'https://example.test/guide',
  image_url: boardImage,
};
const featured = Array.from({ length: 7 }, (_, i) => ({
  ...sampleBoard,
  name: sampleBoard.name + ' ' + (i + 1),
  detail_slug: i === 2 ? '' : 'sample-' + i,
  effect_video_url: i === 0 ? sampleBoard.effect_video_url : '',
  image_url: i === 1 ? missingImage : boardImage,
}));
const releaseBase = 'https://github.com/tangeai/xiaotai-sim/releases/latest/download/';
const windowsZip = releaseBase + 'XiaoTai-Sim-Windows-x64.zip';
const macZip = releaseBase + 'XiaoTai-Sim-macOS-arm64.zip';
const netdiskURL = 'https://pan.baidu.com/s/1U9H9IMiZuwt0r3oAG86dbA?pwd=2026';

async function assertNoOverflow(page, description) {
  assert(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth), description);
}

async function assertStage(page, name) {
  const active = page.locator('#hero-stage .stage-slide.active');
  assert.equal(await active.count(), 1);
  assert.equal(await active.getAttribute('data-stage'), name);
  assert.equal(await active.getAttribute('aria-hidden'), 'false');
  assert.equal(await page.locator('#hero-stage [inert]').count(), 2);
  assert.equal(await page.locator('[role="tab"][aria-selected="true"]').getAttribute('data-stage-tab'), name);
}

async function testLayouts(page, base) {
  for (const width of [320, 390, 768, 1024, 1100, 1200, 1280, 1366, 1440, 1920]) {
    await page.setViewportSize({ width, height: 900 });
    for (const url of ['/', '/boards']) {
      await page.goto(base + url);
      const card = page.locator('.featured-card').first();
      if (url === '/boards') await card.waitFor();
      for (const language of ['zh-CN', 'en']) {
        if (await page.locator('html').getAttribute('lang') !== language)
          await page.locator('[data-site-language-toggle]').click();
        await assertNoOverflow(page, url + ' overflow at ' + width + ' ' + language);
        if (url === '/') {
          const links = page.locator('#nav-links .nav-item:not([hidden])');
          assert.deepEqual(await links.evaluateAll(items => items.map(link => link.getAttribute('href'))),
            ['https://community.tangeai.cn', 'https://github.com/tangeai/xiaotai', '/login', '/register']);
          assert.equal(await links.locator('svg[aria-hidden="true"]').count(), 4);
          const languageButton = page.locator('[data-site-language-toggle]');
          assert(await languageButton.evaluate(button => getComputedStyle(button, '::before').maskImage !== 'none'));
          assert.equal(await page.locator('.site-header a[href="/getting-started"]').count(), 0);
          assert(await page.locator('.site-footer a[href="/getting-started"]').isVisible());
          const signup = page.locator('.mobile-signup-link');
          assert.equal(await signup.isVisible(), width <= 768);
          assert.equal(await page.locator('.mobile-demo-link').isVisible(), width <= 768);
          if (width <= 768) {
            assert.equal(await signup.getAttribute('href'), '/register');
            assert.match(await signup.innerText(), language === 'en' ? /Try it now/ : /立即体验/);
            const header = await page.locator('.site-header').boundingBox();
            const target = await signup.boundingBox();
            assert(target.height >= 44 && target.y >= header.y + header.height);
            assert(await page.locator('.board-cta-mobile').isVisible());
            assert.equal(await page.locator('#hero-dl-btn').evaluate(link => getComputedStyle(link).backgroundColor), 'rgba(0, 0, 0, 0)');
          }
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
        if (url === '/') {
          assert.equal(await page.locator('#home-boards, .hero-github, .proto-bar').count(), 0);
          const chips = page.locator('.chip-list');
          assert.equal(await chips.getByRole('listitem').count(), 16);
          assert.equal(await chips.locator('a, button, [tabindex]').count(), 0);
          const title = await page.locator('#hero-title').boundingBox();
          const visual = await page.locator('#boards').boundingBox();
          assert(width > 860 ? title.x + title.width < visual.x : title.y + title.height < visual.y);
          if (language === 'zh-CN' && [320, 390, 1440].includes(width)) {
            await page.evaluate(() => scrollTo({ top: 0, behavior: 'instant' }));
            await page.screenshot({ path: path.join(output, 'home-full-' + width + '.png'), fullPage: true });
          }
        } else {
          assert.deepEqual(await card.locator('.catalog-actions a').evaluateAll(links => links.map(a => a.href)), [
            sampleBoard.web_flasher_url, sampleBoard.repository_url,
          ]);
          assert.match(await page.locator('.board-capabilities').innerText(), /实时音视频/);
          assert.equal(await card.locator('h2 a').getAttribute('href'), '/boards/demo');
          assert.equal(await card.locator('a.board-photo').getAttribute('href'), '/boards/demo');
          assert.equal(await page.locator('#detail-dialog').count(), 0);
          assert(await page.locator('.footer-links a').first().evaluate(link => {
            const style = getComputedStyle(link);
            return style.color === getComputedStyle(link.parentElement).color && style.textDecorationLine === 'none';
          }));
        }
      }
    }
  }
}

async function testHero(page, base) {
  await page.setViewportSize({ width: 1366, height: 768 });
  await page.goto(base + '/');
  const title = page.locator('#hero-title');
  const guide = page.locator('.hero-copy .binding-guide');
  assert.equal(await page.locator('#rtc-strip, .steps-line').count(), 0);
  for (const language of ['zh-CN', 'en']) {
    await page.evaluate(value => SiteI18n.setLanguage(value), language);
    for (const selector of ['.kicker', '#hero-title', '.hero-sub', '.hero-cta', '.binding-guide', '.cta-meta', '#boards']) {
      const box = await page.locator(selector).boundingBox();
      assert(box && box.y >= 0 && box.y + box.height <= 768, `${selector} must fit the first screen (${language})`);
    }
    const project = page.locator('.kicker').getByRole('link', {
      name: language === 'zh-CN' ? 'GitHub 源码' : 'Source on GitHub',
    });
    assert.equal(await project.getAttribute('href'), 'https://github.com/tangeai/xiaotai');
    const previewTabs = page.getByRole('tablist', { name: language === 'zh-CN' ? '预览内容' : 'Preview content' });
    assert.deepEqual(await previewTabs.getByRole('tab').evaluateAll(tabs => tabs.map(tab => tab.id)),
      ['tab-boards', 'tab-sim', 'tab-video']);
    const actions = await page.locator('.hero-cta').boundingBox();
    const hint = page.locator('#os-hint');
    assert((await hint.boundingBox()).y >= actions.y + actions.height);
    assert((await guide.boundingBox()).y > (await hint.boundingBox()).y);
    assert.equal(await page.locator('#hero-dl-btn').getAttribute('aria-describedby'), 'os-hint');
    const picker = page.getByRole('group', { name: language === 'zh-CN' ? '选择系统' : 'Choose your OS' });
    assert.deepEqual(await picker.getByRole('button').allTextContents(), ['Windows', 'macOS', 'Linux']);
    const netdisk = page.locator('.download-help .netdisk-download');
    assert.equal(await netdisk.getAttribute('href'), netdiskURL);
    assert.equal(await netdisk.isVisible(), language === 'zh-CN');
    assert.deepEqual(await title.locator('span').allTextContents(), language === 'zh-CN'
      ? ['给你的硬件接入', 'AI 对话与实时音视频']
      : ['Add AI conversations', 'and live AV to your hardware']);
    assert((await guide.boundingBox()).y >= actions.y + actions.height);
    assert.equal(await guide.locator('a').getAttribute('href'), '/devices');
    assert.equal(await guide.innerText(), language === 'zh-CN'
      ? '启动模拟器或烧录开发板后，进入控制台输入 6 位绑定码。'
      : 'After launching the simulator or flashing a board, open the console and enter the 6-digit binding code.');
  }

  const download = page.locator('#hero-dl-btn');
  const board = page.locator('[data-hover-preview="boards"]');
  const boardTab = page.locator('#tab-boards');
  const simTab = page.locator('#tab-sim');
  const video = page.locator('#tab-video');
  const player = page.locator('#stage-video-frame iframe');
  const titleBox = await title.boundingBox();
  const titleText = await title.innerText();
  await assertStage(page, 'boards');
  await simTab.click();
  const screenshot = page.locator('.stage-sim-image');
  assert(await screenshot.evaluate(img => img.decode().then(() => img.naturalWidth > 0)));
  const screenshotWidth = (await screenshot.boundingBox()).width;
  await screenshot.click();
  const preview = page.getByRole('dialog', { name: 'Xiaotai desktop simulator window' });
  const enlarged = preview.locator('img');
  assert(await enlarged.evaluate(img => img.decode().then(() => img.naturalWidth > 0)));
  assert((await enlarged.boundingBox()).width > screenshotWidth);
  assert.equal(await enlarged.getAttribute('src'), await screenshot.evaluate(img => img.src));
  assert.equal(await preview.locator('#sim-preview-download').getAttribute('href'), windowsZip);
  assert(await preview.locator('.netdisk-download').isHidden());
  await page.keyboard.press('Escape');
  assert(await preview.isHidden());
  assert(await page.locator('#open-sim-preview').evaluate(el => el === document.activeElement));
  await assertStage(page, 'sim');
  assert.equal(await board.getAttribute('href'), '/boards');
  await board.hover();
  await page.mouse.move(10, 10);
  await page.waitForTimeout(220);
  await assertStage(page, 'sim');
  await board.hover();
  await assertStage(page, 'sim');
  await page.locator('[data-stage="boards"].active').waitFor();
  await assertStage(page, 'boards');
  await page.waitForFunction(() => document.querySelector('#stage-boards').getAttribute('aria-busy') === 'false');
  assert.deepEqual(await page.locator('#stage-boards strong').allTextContents(), featured.map(b => b.name));
  assert.equal(await page.locator('#stage-boards img').first().getAttribute('src'), boardImage);
  assert(await page.locator('.stage-board-tile').nth(1).locator('.board-image-fallback').isVisible());
  assert.deepEqual(await page.locator('.stage-board-tile').evaluateAll(tiles => tiles.map(tile => tile.getAttribute('href'))),
    featured.map(board => board.detail_slug ? '/boards/' + board.detail_slug : '/boards'));
  assert.equal(await page.locator('#stage-boards-panel .stage-caption a').getAttribute('href'), '/boards');
  const previous = page.getByRole('button', { name: 'Previous boards' });
  const next = page.getByRole('button', { name: 'Next boards' });
  assert(await previous.isDisabled());
  await next.click();
  await page.waitForFunction(() => {
    const rail = document.querySelector('#stage-boards');
    return Math.abs(rail.children[3].getBoundingClientRect().left - rail.getBoundingClientRect().left) < 2;
  });
  await next.click();
  await page.waitForFunction(() => document.querySelector('#stage-board-next').disabled);
  assert(await page.locator('.stage-board-tile').last().evaluate(tile =>
    tile.getBoundingClientRect().right <= tile.parentElement.getBoundingClientRect().right + 1));
  await previous.click();
  await page.waitForFunction(() => !document.querySelector('#stage-board-next').disabled);

  await download.hover();
  await page.locator('[data-stage="sim"].active').waitFor();
  await page.mouse.move(10, 10);
  await simTab.focus();
  await page.keyboard.press('ArrowLeft');
  assert(await boardTab.evaluate(el => el === document.activeElement));
  await page.keyboard.press('Enter');
  await assertStage(page, 'boards');
  await simTab.click();
  await assertStage(page, 'sim');

  await boardTab.hover();
  await page.mouse.move(10, 10);
  await page.waitForTimeout(220);
  await assertStage(page, 'sim');
  await boardTab.hover();
  await page.locator('[data-stage="boards"].active').waitFor();
  await assertStage(page, 'boards');
  await simTab.hover();
  await page.locator('[data-stage="sim"].active').waitFor();
  await assertStage(page, 'sim');
  await video.hover();
  const play = page.getByRole('button', { name: 'Play demo video' });
  await play.waitFor();
  await assertStage(page, 'video');
  assert.equal(await player.count(), 0);
  await play.click();
  assert.equal(await player.count(), 1);
  await boardTab.hover();
  await page.locator('[data-stage="boards"].active').waitFor();
  await assertStage(page, 'boards');
  assert.equal(await player.count(), 0);

  for (const [close, expected] of [
    [() => page.keyboard.press('Escape'), 'sim'],
    [() => page.locator('#close-stage-video').click(), 'sim'],
    [() => video.click(), 'sim'],
    [() => boardTab.click(), 'boards'],
  ]) {
    await video.click();
    await assertStage(page, 'video');
    const playerURL = new URL(await player.getAttribute('src'));
    assert.equal(playerURL.origin, 'https://player.bilibili.com');
    assert.equal(playerURL.searchParams.get('bvid'), 'BV1JpsP63EhY');
    assert.equal(playerURL.searchParams.get('autoplay'), '1');
    await board.hover();
    await page.waitForTimeout(220);
    await assertStage(page, 'video');
    assert.deepEqual(await title.boundingBox(), titleBox);
    assert.equal(await title.innerText(), titleText);
    await close();
    await assertStage(page, expected);
    assert.equal(await player.count(), 0);
  }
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
      await page.locator('#tab-sim').tap();
      await page.locator('#open-sim-preview').tap();
      const preview = page.getByRole('dialog', { name: '小钛桌面模拟器界面' });
      const previewDownload = preview.locator('#sim-preview-download');
      assert.equal(decodeURI(await previewDownload.getAttribute('href')), expected);
      assert.equal(await previewDownload.innerText(), await download.locator('#hero-dl-label').innerText());
      assert.equal(await preview.getByRole('link', { name: '网盘下载' }).getAttribute('href'), netdiskURL);
      await preview.getByRole('button', { name: '关闭' }).tap();
      assert(await preview.isHidden());
      await page.locator('#open-help').click();
      const help = page.getByRole('dialog', { name: '模拟器打不开怎么办' });
      assert.doesNotMatch(await help.innerText(), /SHA-256/);
      const helpTab = help.getByRole('button', { name: os === 'macOS' ? 'macOS' : 'Windows' });
      assert.equal(await helpTab.getAttribute('aria-pressed'), 'true');
      await help.getByRole('button', { name: 'macOS' }).click();
      assert.match(await help.locator('#help-macos').innerText(), /xattr -dr/);
      await assertNoOverflow(page, '390px help dialog overflows');
      await page.keyboard.press('Escape');
      assert(await help.isHidden());
      await download.focus();
      await assertStage(page, 'sim');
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
      assert(await source.isVisible());
      await page.locator('#drawer-code').click();
      assert(await source.isVisible());
      await page.mouse.click(2, 90);
      assert(await source.isHidden());
      assert.equal(await sourceToggle.innerText(), '命令行运行 ▾');
      await sourceToggle.click();
      assert(await source.isVisible());
      await page.keyboard.press('Escape');
      assert(await source.isHidden());
      assert(await sourceToggle.evaluate(button => button === document.activeElement));
      await page.locator('[data-os="linux"]').click();
      assert(await source.isVisible());
      await page.goto(base + '/#simulator');
      assert(await source.isVisible());
      await page.setViewportSize({ width: 320, height: 844 });
      await page.locator('#tab-video').click();
      await assertStage(page, 'video');
      await assertNoOverflow(page, '320px video overflows');
      await page.locator('#close-stage-video').click();
      await assertStage(page, 'sim');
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
    await phone.locator('#tab-sim').tap();
    assert.equal(await phone.locator('#hero-dl-btn').getAttribute('href'), windowsZip);
    assert.match(await phone.locator('#os-hint').innerText(), /请在电脑上打开本页/);
    assert(await phone.locator('.stage-sim-image').evaluate(img => img.decode().then(() => img.naturalWidth > 0)));
    for (const width of [320, 390]) {
      await phone.setViewportSize({ width, height: 844 });
      await phone.locator('#open-sim-preview').tap();
      const preview = phone.locator('#sim-preview');
      assert(await preview.locator('#sim-preview-mobile-hint').isVisible());
      const box = await preview.boundingBox();
      assert(box.x >= 0 && box.x + box.width <= width);
      await assertNoOverflow(phone, `${width}px simulator dialog overflows`);
      await preview.getByRole('button', { name: '关闭' }).tap();
    }
    await phone.locator('#tab-boards').tap();
    await assertStage(phone, 'boards');
    await phone.locator('.stage-board-tile').first().waitFor();
    assert.equal(await phone.locator('.stage-board-tile').count(), featured.length);
    const rail = await phone.locator('#stage-boards').boundingBox();
    const touch = await phone.context().newCDPSession(phone);
    const x = rail.x + rail.width * .85;
    const y = rail.y + rail.height / 2;
    await touch.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ x, y }] });
    for (const fraction of [.15, .3, .45, .6, .75]) {
      await touch.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [{ x: x - rail.width * fraction, y }] });
    }
    await touch.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
    await phone.waitForFunction(() => document.querySelector('#stage-boards').scrollLeft > 0);
    await assertNoOverflow(phone, 'iPhone board preview overflows');
  } finally {
    await phone.close();
  }
}

async function testMobileVideoRedirect(browser, base) {
  const phone = await browser.newPage({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true, reducedMotion: 'reduce' });
  try {
    await phone.route('https://player.bilibili.com/**', route => route.fulfill({
      contentType: 'text/html',
      body: `<meta http-equiv="refresh" content="0;url=${mobilePlayerURL}">`,
    }));
    await phone.route(mobilePlayerURL, route => route.fulfill({ contentType: 'text/html', body: '<p>Mobile player fixture</p>' }));
    await phone.goto(base + '/');
    await phone.locator('.mobile-demo-link').tap();
    await phone.frameLocator('#stage-video-frame iframe').getByText('Mobile player fixture').waitFor({ timeout: 5000 });
    const fallback = phone.locator('#stage-video-link');
    assert(await fallback.isVisible());
    assert.equal(await fallback.getAttribute('href'), videoURL);
    await phone.locator('#close-stage-video').tap();
    assert.equal(await phone.locator('#stage-video-frame iframe').count(), 0);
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
      const boards = state === 'empty' ? [] : home ? featured : [
        state === 'slugless' ? { ...sampleBoard, detail_slug: '' } : sampleBoard,
      ];
      return route.fulfill({ json: state === 'error' ? { code: 50000, msg: '目录加载失败' } : { code: 200, data: { boards } } });
    });
    await page.route('**' + boardImage, route => route.fulfill({ path: root + '/www/assets/images/simulator-desktop.png' }));
    await page.route('https://player.bilibili.com/**', route => route.fulfill({ contentType: 'text/html', body: 'Video player fixture' }));
    await page.addInitScript(() => {
      Object.defineProperty(navigator, 'platform', { get: () => 'Win32' });
      Object.defineProperty(navigator, 'userAgentData', { get: () => undefined });
    });

    await testMobileVideoRedirect(browser, base);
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

    await assertStage(page, 'boards');

    const requestCount = catalogRequests.length;
    await page.route(base + '/', async route => {
      const response = await route.fetch();
      const body = (await response.text()).replace('<!-- public:bootstrap -->',
        '<script id="site-brand-data" type="application/json">{"name":"服务端站点","name_en":"SSR site","revision":7}</script>'
        + '<script id="public-catalog-data" type="application/json">{"status":"ready","boards":[{"name":"SSR board","detail_slug":"ssr-board","chip":"TEST"}]}</script>');
      await route.fulfill({ response, body });
    });
    await page.goto(base + '/');
    await page.locator('#tab-boards').click();
    assert.equal(await page.locator('#stage-boards strong').innerText(), 'SSR board');
    assert.equal(await page.locator('.stage-board-tile').getAttribute('href'), '/boards/ssr-board');
    assert.match(await page.locator('.brand [data-i18n="site.brand"]').innerText(), /SSR site|服务端站点/);
    assert.equal(catalogRequests.length, requestCount);
    await page.unroute(base + '/');

    let completeLoading;
    loadingGate = new Promise(resolve => { completeLoading = resolve; });
    state = 'loading';
    await page.goto(base + '/?catalog-test=1#boards');
    assert.equal(await page.locator('#stage-boards').getAttribute('aria-busy'), 'true');
    assert.match(await page.locator('#stage-board-state').innerText(), /Loading boards|正在加载开发板/);
    state = 'ready';
    completeLoading();
    await page.locator('.stage-board-tile').first().waitFor();
    for (const [catalogState, message] of [
      ['empty', /No boards|暂无已上架开发板/],
      ['error', /Could not load the board preview|开发板预览加载失败/],
    ]) {
      state = catalogState;
      await page.reload();
      await assertStage(page, 'boards');
      await page.waitForFunction(() => document.querySelector('#stage-boards').getAttribute('aria-busy') === 'false');
      assert.match(await page.locator('#stage-board-state').innerText(), message);
      assert.equal(await page.locator('#stage-boards-panel .stage-caption a').getAttribute('href'), '/boards');
    }
    await page.goto(base + '/boards');
    await page.locator('#catalog-error').waitFor();
    state = 'ready';
    await page.locator('#retry').click();
    await page.locator('.featured-card').waitFor();
    assert(await page.locator('#catalog-error').isHidden());
    await page.locator('.featured-card a.board-photo').click();
    await page.waitForURL(base + '/boards/demo');
    assert.deepEqual(await page.locator('.product-actions a').evaluateAll(links => links.map(a => a.href)), [
      'https://example.test/demo/flash', 'https://example.test/demo/source', 'https://example.test/demo/shop',
    ]);
    assert(await page.locator('#merchant-note').isVisible());
    const blockEmbeddedPlayer = route => route.abort();
    await page.route('https://player.bilibili.com/**', blockEmbeddedPlayer);
    await page.locator('.board-video-play').click();
    const demoPlayer = new URL(await page.locator('.board-video-dialog iframe').getAttribute('src'));
    assert.equal(demoPlayer.searchParams.get('bvid'), 'BV1qrJ166EEv');
    const detailVideoURL = 'https://www.bilibili.com/video/BV1qrJ166EEv/';
    const detailVideoLink = page.locator('.board-video-dialog a');
    assert.equal(await detailVideoLink.getAttribute('href', { timeout: 2000 }), detailVideoURL);
    await page.context().route(detailVideoURL, route => route.fulfill({ body: 'Bilibili video page fixture' }));
    const [videoPage] = await Promise.all([page.waitForEvent('popup'), detailVideoLink.click()]);
    await videoPage.waitForURL(detailVideoURL);
    await videoPage.close();
    await page.keyboard.press('Escape');
    await page.locator('.board-video-dialog').waitFor({ state: 'detached' });
    await page.unroute('https://player.bilibili.com/**', blockEmbeddedPlayer);
    await page.goto(base + '/boards');
    await page.locator('.featured-card h2 a').click();
    await page.waitForURL(base + '/boards/demo');
    await page.goto(base + '/boards#demo');
    await page.waitForURL(base + '/boards/demo');
    state = 'slugless';
    await page.goto(base + '/boards');
    await page.locator('.featured-card').waitFor();
    assert.equal(await page.locator('.featured-card h2 a, .featured-card a.board-photo').count(), 0);
    assert.equal(await page.locator('#detail-dialog').count(), 0);
    assert.equal(page.url(), base + '/boards');
    state = 'ready';

    for (const url of ['/', '/boards']) {
      await page.setViewportSize({ width: 320, height: 900 });
      await page.goto(base + url);
      await page.evaluate(() => SiteI18n.setBrand({ name: '名称'.repeat(20), name_en: 'Long brand '.repeat(3) }));
      await assertNoOverflow(page, 'long configured brand overflows on ' + url);
    }
    assert.deepEqual(errors, []);
    console.log('PASS public pages: responsive layout, bilingual controls, stage previews and video, download drawer, QR dialogs, binding guidance, catalog hydration and retry');
  } finally {
    await browser.close();
    await new Promise(resolve => server.close(resolve));
  }
})().catch(error => {
  console.error(error);
  server.close();
  process.exitCode = 1;
});
