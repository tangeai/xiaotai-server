const { chromium } = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const http = require('node:http');
const path = require('node:path');

const root = path.resolve(__dirname, '../..');
const build = path.join(root, 'thing-connect-client/dist/h5');
const site = 'http://console.test';
const authFixture = process.env.PHONE_AUTH_FIXTURE_ORIGIN;
const fixtureRun = Date.now().toString(36);
const widths = [320, 390, 768, 1440, 1920];
const device = { device_id: 'fixture', device_name: '客厅', status: 1, online: true };
async function verifyDiscardLayout(page) {
  const dialog = page.locator('dialog.discard-confirmation:modal');
  await dialog.waitFor();
  await dialog.locator('.discard-confirmation-title[tabindex="-1"]:focus').waitFor();
  assert.equal(await dialog.evaluate(() => getComputedStyle(document.activeElement).outlineStyle), 'none');
  const layout = await dialog.evaluate(el => {
    const rect = el.getBoundingClientRect();
    const style = getComputedStyle(el);
    const actions = getComputedStyle(el.querySelector('form[method="dialog"]'));
    const buttons = Array.from(el.querySelectorAll('button'), button => {
      const { x, width, height } = button.getBoundingClientRect();
      const { borderTopWidth, backgroundColor, fontFamily, color } = getComputedStyle(button);
      return { x, width, height, borderTopWidth, backgroundColor, fontFamily, color };
    });
    return {
      x: rect.x, y: rect.y, width: rect.width, height: rect.height,
      dx: rect.x + rect.width / 2 - innerWidth / 2, dy: rect.y + rect.height / 2 - innerHeight / 2,
      marginTop: style.marginTop, borderRadius: style.borderRadius,
      display: actions.display, columnGap: actions.columnGap, buttons,
    };
  });
  assert.ok(layout.x > 0 && layout.y > 0 && Math.abs(layout.dx) <= 2 && Math.abs(layout.dy) <= 2, JSON.stringify(layout));
  assert.notEqual(layout.marginTop, '0px');
  assert.equal(layout.borderRadius, '12px');
  assert.equal(layout.display, 'flex');
  assert.equal(layout.columnGap, '12px');
  assert.equal(layout.buttons.length, 2);
  for (const button of layout.buttons) {
    assert.equal(button.borderTopWidth, '0px');
    assert.ok(button.height >= 44);
    assert.notEqual(button.backgroundColor, 'rgb(239, 239, 239)');
    assert.doesNotMatch(button.fontFamily, /^["']?Arial\b/i);
  }
  const [keep, discard] = layout.buttons;
  assert.ok(Math.abs(keep.width - discard.width) <= 1);
  assert.ok(discard.x - keep.x - keep.width >= 11);
  assert.equal(discard.color, 'rgb(173, 56, 52)');
  return dialog;
}

async function verifyContactDiscard(page) {
  const sheet = page.getByRole('dialog', { name: '添加联系人', exact: true });
  const input = sheet.locator('input');
  const close = sheet.getByRole('button', { name: '关闭', exact: true });
  for (const id of ['new-fixture', 'contact-fixture']) {
    await page.getByRole('button', { name: '＋ 添加联系人', exact: true }).click();
    await input.fill(id);
    if (id === 'contact-fixture') {
      await sheet.getByRole('button', { name: '发起申请' }).click();
      await sheet.getByText('该设备已在联系人列表中', { exact: true }).waitFor();
    }
    await close.click();
    const dialog = await verifyDiscardLayout(page);
    await page.keyboard.press('Escape');
    await dialog.waitFor({ state: 'hidden' });
    assert.equal(await input.inputValue(), id);
    await close.click();
    await dialog.getByRole('button', { name: '继续编辑' }).click();
    await dialog.waitFor({ state: 'hidden' });
    assert.equal(await input.inputValue(), id);
    await close.click();
    await dialog.getByRole('button', { name: '放弃修改', exact: true }).click();
    await sheet.waitFor({ state: 'hidden' });
  }
}

async function waitForCloseFocus(page, dialog) {
  const close = dialog.getByRole('button', { name: '关闭', exact: true });
  await close.and(page.locator(':focus')).waitFor({ timeout: 5000 });
  return close;
}

async function verifyCornerClose(page, title, open, { afterOpen, afterClose } = {}) {
  const dialog = page.getByRole('dialog', { name: title, exact: true });
  for (const method of ['Enter', 'click']) {
    await open();
    const close = await waitForCloseFocus(page, dialog);
    await afterOpen?.(dialog);
    if (method === 'Enter') await page.keyboard.press(method);
    else await close.click();
    await dialog.waitFor({ state: 'hidden' });
    await afterClose?.();
    await page.locator('body > .page').waitFor({ state: 'detached' });
  }
}

async function verifyResourceFieldFontSize(dialog) {
  const textInputs = dialog.locator('.field .input input');
  const textareas = dialog.locator('.field .textarea textarea');
  await textInputs.first().waitFor();
  await textareas.first().waitFor();
  for (const control of await textInputs.or(textareas).or(dialog.locator('.field .role-select')).all()) {
    const fontSize = await control.evaluate(el => parseFloat(getComputedStyle(el).fontSize));
    assert.ok(fontSize >= 16, 'Resource editor controls need at least 16px text, got ' + fontSize);
  }
}

async function verifyResourceFieldStyles(dialog) {
  await verifyResourceFieldFontSize(dialog);
  const styles = await dialog.locator('.field').first().evaluate(el => {
    const label = getComputedStyle(el.querySelector('.label'));
    const input = getComputedStyle(el.querySelector('.input'));
    const textarea = getComputedStyle(el.parentElement.querySelector('.textarea'));
    return [label.fontSize, label.color, label.fontWeight, input.height, input.padding, textarea.padding, getComputedStyle(el).margin, getComputedStyle(el.parentElement).paddingBlock];
  });
  assert.deepEqual(styles, ['14.56px', 'rgb(60, 69, 64)', '500', '44px', '0px 8.32px', '8.32px', '0px', '3.12px']);
}

async function verifyRoleTypeSearchStyles(dialog) {
  const search = dialog.locator('.search-bar');
  const styles = await search.evaluate(el => {
    const css = getComputedStyle(el);
    return [css.backgroundColor, css.borderWidth, css.minHeight];
  });
  assert.deepEqual(styles, ['rgb(230, 231, 236)', '0px', '37.44px']);
  assert.equal(await search.locator('input').evaluate(el => getComputedStyle(el).fontSize), '16px');
}

async function verifyRoleDialogHintStyles(dialog) {
  const hint = await dialog.locator('.muted').first().evaluate(el => {
    const { fontSize, color } = getComputedStyle(el);
    return { fontSize, color };
  });
  assert.deepEqual(hint, { fontSize: '13.52px', color: 'rgb(88, 103, 95)' });
}

async function verifyLoginLoading(page) {
  const configResponse = Promise.withResolvers();
  let loginResponse = Promise.withResolvers();
  let requests = 0;
  const configURL = site + '/v1/config/captcha';
  const loginURL = site + '/v1/user/login';
  const loadConfig = async route => {
    await configResponse.promise;
    await route.fallback();
  };
  const rejectLogin = async route => {
    requests++;
    await loginResponse.promise;
    await route.fulfill({ json: { code: 401, msg: '账号或密码凭证无效' } });
  };
  await page.route(configURL, loadConfig);
  await page.route(loginURL, rejectLogin);
  try {
    await page.goto(site + '/login');
    const submit = page.locator('.auth-submit');
    const spinner = submit.locator('.weui-loading');
    const ready = async () => {
      await submit.getByText('登录', { exact: true }).waitFor();
      await spinner.waitFor({ state: 'detached' });
      assert.ok(await submit.isEnabled());
    };
    const loading = async label => {
      await submit.getByText(label, { exact: true }).waitFor();
      await spinner.waitFor({ timeout: 5000 });
      assert.ok(await submit.isDisabled());
      const icon = await spinner.boundingBox();
      const button = await submit.boundingBox();
      assert.ok(icon.width > 0 && icon.height > 0);
      assert.ok(icon.x >= button.x && icon.x + icon.width <= button.x + button.width);
      assert.ok(icon.y >= button.y && icon.y + icon.height <= button.y + button.height);
    };
    await loading('正在加载验证…');
    configResponse.resolve();
    await ready();
    await page.locator('input[name="identifier"]').fill('fixture@example.test');
    const hiddenPassword = page.locator('input[name="password"][type="password"]');
    await hiddenPassword.fill('browser-fixture');
    const visibility = page.locator('.auth-visibility');
    await visibility.click();
    await page.locator('input[name="password"][type="text"]').waitFor();
    await visibility.click();
    await hiddenPassword.waitFor();
    await page.locator('.auth-checkbox').click();
    const idleBox = await submit.boundingBox();
    for (let attempt = 1; attempt <= 3; attempt++) {
      const request = page.waitForRequest(loginURL);
      await submit.click();
      await request;
      await loading('处理中');
      const busyBox = await submit.boundingBox();
      assert.equal(busyBox.width, idleBox.width);
      assert.equal(busyBox.height, idleBox.height);
      await submit.press('Enter');
      loginResponse.resolve();
      await page.locator('.auth-feedback').getByText('账号或密码凭证无效').waitFor();
      await ready();
      assert.equal(requests, attempt);
      loginResponse = Promise.withResolvers();
    }
  } finally {
    configResponse.resolve();
    loginResponse.resolve();
    await page.unroute(configURL, loadConfig);
    await page.unroute(loginURL, rejectLogin);
  }
}

const danger = 'rgb(200, 51, 43)';
const primary = 'rgb(7, 193, 96)';
const evidence = path.join(root, 'output/playwright/issue-164');

async function verifyNarrowConfirmation(page, color) {
  const dialog = page.locator('dialog.confirm-modal:modal');
  await dialog.waitFor();
  const geometry = await dialog.evaluate(el => {
    const buttons = [...el.querySelectorAll('.confirm-modal-button')];
    const text = [...el.querySelectorAll('.confirm-modal-title, .confirm-modal-content'), ...buttons];
    const title = el.querySelector('.confirm-modal-title');
    const sizes = text.map(node => parseFloat(getComputedStyle(node).fontSize));
    text.forEach((node, i) => { node.style.fontSize = sizes[i] * 1.6 + 'px'; });
    const box = el.getBoundingClientRect();
    const [a, b] = buttons.map(node => node.getBoundingClientRect());
    return {
      title: document.activeElement === title && title.tabIndex === -1 && getComputedStyle(title).outlineStyle === 'none',
      color: getComputedStyle(buttons[1]).backgroundColor,
      centered: Math.abs(box.left + box.right - innerWidth) <= 2 && Math.abs(box.top + box.bottom - innerHeight) <= 2,
      fits: box.left >= 0 && box.top >= 0 && box.right <= innerWidth && box.bottom <= innerHeight,
      equal: Math.abs(a.width - b.width) <= 1 && a.right <= b.left && a.top === b.top,
      targets: Math.min(a.width, b.width, a.height, b.height) >= 44,
      overflow: text.filter(n => n.scrollWidth > n.clientWidth + 1 || n.scrollHeight > n.clientHeight + 1).map(n => n.className),
    };
  });
  assert.deepEqual(geometry, { title: true, color, centered: true, fits: true, equal: true, targets: true, overflow: [] });
}

async function verifyAccessibilityScale(page, lang) {
  await page.addInitScript(language => localStorage.setItem('xiaotai.site.language', language), lang);
  const name = lang === 'en' ? 'LivingRoom12😀' : '设备名称测试一二三四五六😀';
  await page.route(site + '/v1/user/device/list', route =>
    route.fulfill({ json: { code: 200, data: [{ ...device, device_name: name }] } }));
  for (const route of ['devices', 'account', 'contacts', 'agent', 'room', 'recognition', 'history', 'bind', 'login']) {
    const query = ['contacts', 'agent', 'room', 'recognition', 'history'].includes(route) ? '?device_id=fixture' : '';
    if (route === 'login') await page.evaluate(() => localStorage.removeItem('token'));
    await page.goto(site + '/' + route + query);
    await page.locator('.page').first().waitFor();
    await page.waitForLoadState('networkidle');
    assert.equal(new URL(page.url()).pathname, '/' + route);
    assert.equal(await page.locator('html').getAttribute('lang'), lang);
    if (route === 'devices') {
      await page.locator('.device-name').filter({ hasText: name }).waitFor();
      await page.locator('.device-head .action').click();
      await page.locator('.device-more-sheet .corner-close').waitFor();
    }
    const issues = await page.evaluate(() => {
      const nodes = [...document.body.querySelectorAll('*')].filter(el => el.getClientRects().length);
      const sizes = nodes.map(el => parseFloat(getComputedStyle(el).fontSize));
      nodes.forEach((el, i) => { el.style.fontSize = sizes[i] * 1.6 + 'px'; });
      const errors = [];
      if (document.documentElement.scrollWidth > innerWidth) errors.push('page');
      const header = document.querySelector('.console-nav').getBoundingClientRect();
      if (header.bottom > document.querySelector('.page').getBoundingClientRect().top + scrollY + 1) errors.push('header overlap');
      for (const el of nodes) {
        if (!el.matches('.action,.corner-close,.device-menu-item,.device-menu-description,.device-menu-title,.device-name,.device-more-subtitle,.title,.notice,.console-nav,.console-link,.console-brand,.console-nav summary')) continue;
        const r = el.getBoundingClientRect();
        const button = el.matches('.action,.corner-close,.device-menu-item');
        if (r.left < -1 || r.right > innerWidth + 1 || (button && Math.min(r.width, r.height) < 44) ||
            (el.scrollWidth > el.clientWidth + 1 && getComputedStyle(el).textOverflow !== 'ellipsis') ||
            el.scrollHeight > el.clientHeight + 1) {
          errors.push([el.className, r.width, r.height, el.scrollWidth, el.scrollHeight]);
        }
      }
      return errors;
    });
    if (route === 'devices') await page.screenshot({ path: path.join(evidence, lang + '-scale.png') });
    assert.deepEqual(issues, [], lang + ' ' + route + ' ' + JSON.stringify(issues));
  }
}

async function verifyAccountAndRecords(page) {
  const task = { public_id: 'sample', device_id: device.device_id, pipeline: 'audio_direct', status: 'succeeded', results: [] };
  const fulfill = (route, data) => route.fulfill({ json: { code: 200, data } });
  const deletes = [];
  const history = site + '/v1/ai/device/fixture/conversations';
  await page.route(history + '?*', route => fulfill(route, { page: 1, items: [{ id: 'sample', reference: 'example' }] }));
  await page.route(history + '/sample', route => {
    assert.equal(route.request().headers()['x-conversation-reference'], 'example');
    if (route.request().method() === 'DELETE') {
      deletes.push(route.request().url());
      return fulfill(route, {});
    }
    return fulfill(route, { items: [{ role: 'assistant', content: '示例回答' }] });
  });
  await page.route(site + '/v1/recognition/records', route => fulfill(route, { items: [task] }));
  await page.route(site + '/v1/recognition/records/sample', route => fulfill(route, { task, media: [], capabilities: {} }));
  async function banner() {
    const notice = page.locator('.ai-generated-banner:visible');
    await notice.waitFor();
    assert.match(await notice.innerText(), /人工智能.*仅供参考/);
    assert.deepEqual(await notice.evaluate(el => [
      getComputedStyle(el).backgroundColor, getComputedStyle(el).borderTopColor,
      getComputedStyle(el.querySelector('.ai-generated-badge')).backgroundColor,
    ]), ['rgb(238, 245, 252)', 'rgb(207, 226, 245)', 'rgb(37, 99, 235)']);
  }
  const resets = [];
  page.on('request', req => {
    if (new URL(req.url()).pathname === '/v1/user/device/reset') resets.push(req.method());
  });
  await page.goto(site + '/devices');
  await page.locator('.device-head .action').click();
  const menu = page.locator('.device-more-sheet');
  for (const label of ['分享设备', '管理分享', '解绑设备']) await menu.getByText(label, { exact: true }).waitFor();
  const writes = [];
  await page.route(site + '/v1/user/device/name', route => {
    writes.push([route.request().method(), route.request().postDataJSON()]);
    return fulfill(route, {});
  });
  await menu.getByText('修改设备名称', { exact: true }).click();
  const sheet = page.getByRole('dialog', { name: '修改设备名称' });
  const name = '设备名称测试一二三四五六😀';
  const save = sheet.getByText('保存名称');
  await sheet.locator('input').fill(name + '!');
  await save.click();
  await sheet.getByText('请输入 1–13 个字符的设备名称').waitFor();
  assert.deepEqual(writes, []);
  await sheet.locator('input').fill(name);
  await save.click();
  await page.locator('.device-name').filter({ hasText: name }).waitFor();
  assert.deepEqual(writes, [['PUT', { device_id: device.device_id, device_name: name }]]);
  await page.locator('.device-head .action').click();
  await menu.getByText('解绑设备', { exact: true }).click();
  await verifyNarrowConfirmation(page, danger);
  await page.screenshot({ path: path.join(evidence, 'unbind.png') });
  await page.locator('.confirm-modal-cancel').click();
  await page.locator('.device-name').waitFor();
  assert.deepEqual(resets, []);

  await page.goto(site + '/history?device_id=fixture');
  await banner();
  await page.locator('.history-entry').click();
  await page.getByText('示例回答').waitFor();
  await banner();
  const remove = page.getByText('删除会话', { exact: true });
  await remove.waitFor();
  const shared = site + '/v1/ai/device/shared/conversations';
  await page.route(site + '/v1/user/device/shares', route => fulfill(route, [{ ...device, device_id: 'shared', share_id: 'grant' }]));
  await page.route(shared + '?*', route => fulfill(route, { page: 1, items: [{ id: 'sample', reference: 'guest' }] }));
  await page.route(shared + '/sample', route => {
    assert.equal(route.request().method(), 'GET');
    assert.equal(route.request().headers()['x-conversation-reference'], 'guest');
    return fulfill(route, { items: [{ role: 'assistant', content: '共享回答' }] });
  });
  await page.goto(site + '/history?device_id=shared');
  await page.locator('.history-entry').click();
  await page.getByText('共享回答').waitFor();
  assert.equal(await remove.count(), 0);
  await page.goto(site + '/history?device_id=fixture');
  await page.locator('.history-entry').click();
  await page.getByText('示例回答').waitFor();
  await remove.click();
  await page.locator('.confirm-modal-confirm').click();
  await page.getByText('会话已删除', { exact: true }).waitFor();
  assert.deepEqual(deletes, [history + '/sample']);
  await page.goto(site + '/account');
  const records = page.getByText('全部 AI 识别记录');
  await records.waitFor();
  const links = page.locator('.account-links .action');
  assert.equal(await links.count(), 4);
  const clipped = await links.evaluateAll(rows => rows.filter(row => {
    const label = row.firstElementChild;
    label.style.fontSize = parseFloat(getComputedStyle(label).fontSize) * 1.6 + 'px';
    const box = row.getBoundingClientRect(), text = label.getBoundingClientRect();
    const arrow = row.querySelector('.settings-chevron').getBoundingClientRect();
    return box.left < 0 || box.right > innerWidth || box.height < 44 || text.right > arrow.left ||
      text.top < box.top || text.bottom > box.bottom || label.scrollWidth > label.clientWidth + 1;
  }).map(row => row.textContent));
  assert.deepEqual(clipped, []);
  await records.click();
  await page.locator('.rec-card-list').waitFor();
  await banner();
  await page.locator('.rec-card-list > *').first().click();
  await page.locator('.rec-detail-header').waitFor();
  await banner();

  await page.goto(site + '/account');
  await page.getByText('fixture@example.test').waitFor();
  const logout = page.locator('.account-page .wide .action');
  await logout.click();
  const confirm = page.locator('.confirm-modal-confirm');
  await confirm.waitFor();
  await verifyNarrowConfirmation(page, primary);
  await page.screenshot({ path: path.join(evidence, 'logout.png') });
  await page.keyboard.press('Tab');
  await page.locator('.confirm-modal-cancel:focus-visible').waitFor();
  await page.keyboard.press('Escape');
  await confirm.waitFor({ state: 'detached' });
  assert.ok(await logout.evaluate(el => el === document.activeElement));
  assert.equal(await page.evaluate(() => localStorage.getItem('token')), 'fixture');
  for (const event of ['pagehide', 'popstate']) {
    await logout.click();
    await confirm.waitFor();
    await page.evaluate(type => window.dispatchEvent(new Event(type)), event);
    await confirm.waitFor({ state: 'detached' });
    assert.equal(await page.evaluate(() => localStorage.getItem('token')), 'fixture');
  }
  await logout.click();
  await confirm.click();
  await page.waitForURL(site + '/login');
  assert.ok(!await page.evaluate(() => localStorage.getItem('token')));
}

async function verify(browser, width, scenario = 'console') {
  const page = await browser.newPage({ viewport: { width, height: width === 1440 ? 900 : width === 390 ? 844 : 860 }, locale: 'zh-CN' });
  let unavailable = true;
  let deviceName = device.device_name;
  let deviceReads = 0, sharedReads = 0, contactReads = 0;
  let deletedRoles = 0, savedRoles = 0;
  let importedRole, overwrittenRole;
  const quickCopies = [];
  let importAttempts = 0, overwriteAttempts = 0, bindingWrites = 0;
  let defaultRoleAvailable = true;
  let focusFixtures = false;
  let blockedRoleDraft = false;
  const voiceError = '查询音色列表失败：AI 云服务暂不可用，请稍后重试';
  const longDefaultText = Array.from({ length: 30 }, (_, i) => `第 ${i + 1} 行默认角色内容，可以完整滚动查看。`).join('\n');
  const defaultRole = { id: 'test-default', name: '预设助手', region: 'cn01', agent_config: {
    ali_memory: { enable: true }, prompt: longDefaultText, welcome_text: longDefaultText,
    mcp_tools: ['unavailable-mcp'], device_plugins: ['default-plugin'],
  }, device_plugin_refs: [{ id: 'default-plugin', name: '默认插件' }] };
  let failDefaultExport = false;
  let requestedDefaultPlugin = 0;
  const defaultFile = JSON.stringify({ version: 1, role: { name: defaultRole.name, agent_config: defaultRole.agent_config }, resources: [] });
  const credentialPath = '/service_config/config/llm/provider_params/api_key';
  const credentialFile = JSON.stringify({ version: 1, role: { name: '备用角色' }, credential_fields: [credentialPath] });
  const credentialCopy = { id: 'credential-copy', name: '备用角色副本' };
  let credentialCopyAttempts = 0;
  let targetRole = { id: "file-target", name: "待覆盖角色", region: "sg01", agent_config: { prompt: "保存前的原始内容" } };
  const plugin = {kind:'device_plugin',id:'plugin-id-only',config:{name:'设置屏幕亮度',action:'set_brightness',description:'调节亮度',input_params:[{name:'level',type:'integer',required:true,default_value:'50'}]}};
  const fileSettings = { name: "原样导入", region: "sg01", agent_config: { prompt: "文件中的角色设定", device_plugins:[plugin.id] }, service_config: { name:"default", type:"custom-compose" } };
  const importedPluginRefs = [{ id: plugin.id, name: plugin.config.name }];
  const boundPlugins = Array.from({ length: 13 }, (_, i) => ({
    id: 'bound-plugin-' + i, name: i < 2 ? '同名插件' : i === 11 ? '设备状态查询和控制插件（包含长名称时也能完整显示）' : '设备操作 ' + (i + 1),
  }));
  const boundPluginIDs = boundPlugins.map(plugin => plugin.id);
  const pluginReads = [];
  const legacyPluginReads = [];
  const pluginGroup = page.locator('.role-resource-group').filter({ has: page.locator('.resource-disclosure').filter({hasText:'设备插件'}) });
  async function showPlugins() {
    await page.getByRole('button', { name: '扩展能力', exact: true }).click();
    await pluginGroup.locator('.resource-disclosure').click();
    await pluginGroup.locator('.role-resource-item').first().waitFor();
  }
  const roleFile = JSON.stringify({ version: 1, role: { name: '原样导入', user_params: { literal: '9007199254740993' }, agent_config:fileSettings.agent_config }, resources: [plugin] });
  let submitted;
  let registration;
  const phoneRequests = new Map();
  let phoneCaptcha = false;
  let phonePassword;
  const registrationLanguages = [];
  async function toggleLanguage(label) {
    await page.locator('.console-nav summary').click();
    await page.locator('.console-language').getByText(label, { exact: true }).click();
    const locale = label === 'English' ? 'en' : 'zh-CN';
    await page.waitForFunction(language => document.documentElement.lang === language, locale);
  }
  let assignment = { desired_state: 'left', state: 'left' };
  let failJoin = true;
  let recognitionEnabled = false;
  const schemes = ['婴儿哭声检测', '吵架异常声音检测'].map((name, index) => ({
    name, scheme_id: String(index + 1), scheme_version: 1, output_mode: 'text_audio'
  }));
  let enabledSchemes = [...schemes];
  let roleConfig = { agent_config: { device_plugins: boundPluginIDs } };
  const savedIntervals = [];
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  // Stencil catches DOM render failures and reports them through the console.
  page.on('console', message => {
    if (message.type() === 'error' && /NotFoundError/.test(message.text())) errors.push(message.text());
  });
  async function verifyAuthentication() {
    await page.clock.install();
    const digits = process.env.PHONE_AUTH_FIXTURE_NUMBER || '1990000012';
    const local = digits + widths.indexOf(width);
    const phone = '+86' + local;
    const registrationEmail = authFixture ? `registration-${width}-${fixtureRun}@example.test` : 'registration@example.test';
    async function readSMS(purpose, fallback) {
      if (!authFixture) return fallback;
      const url = new URL('/fixture/sms', authFixture);
      url.searchParams.set('phone', phone);
      url.searchParams.set('purpose', purpose);
      for (let i = 0; i < 50; i++) {
        const response = await fetch(url);
        if (response.ok) return (await response.json()).code;
        await new Promise(resolve => setTimeout(resolve, 50));
      }
      assert.fail('Go fixture did not deliver a code');
    }
    await page.goto(site + '/devices');
    await page.evaluate(() => localStorage.removeItem('token'));
    await page.goto(site + '/login');
    const identifier = page.locator('input[name="identifier"]');
    const code = page.locator('input[name="code"]');
    const focused = name => page.waitForFunction(input => document.activeElement?.getAttribute('name') === input, name);
    await identifier.waitFor();
    await focused('identifier');
    assert.equal(await page.locator('.auth-submit').count(), 1);
    const authTabs = page.locator('.auth-tabs');
    assert.equal(await authTabs.count(), 1);
    assert.equal(await authTabs.locator('.is-active').textContent(), '登录');
    const tabs = await authTabs.locator('.auth-tab').evaluateAll(buttons => buttons.map(button => button.getBoundingClientRect().height));
    assert.equal(tabs.length, 2);
    assert.ok(tabs.every(size => size >= 40) && Math.abs(tabs[0] - tabs[1]) < 1, `Auth tab heights at ${width}px: ${tabs}`);
    assert.equal(await page.locator('.auth-label').first().textContent(), '账号');
    assert.equal(await identifier.getAttribute('placeholder'), '邮箱或手机号');
    await page.evaluate(() => { window.authDocumentMarker = true; });
    await authTabs.getByText('注册', { exact: true }).click();
    await authTabs.locator('.is-active').getByText('注册', { exact: true }).waitFor();
    assert.equal(new URL(page.url()).pathname, '/login');
    assert.equal(await page.evaluate(() => window.authDocumentMarker), true);
    await authTabs.getByText('登录', { exact: true }).click();
    await authTabs.locator('.is-active').getByText('登录', { exact: true }).waitFor();
    await authTabs.getByText('注册', { exact: true }).click();
    await authTabs.locator('.is-active').getByText('注册', { exact: true }).waitFor();
    assert.equal(await page.locator('.auth-label').first().textContent(), '账号');
    assert.equal(await identifier.getAttribute('placeholder'), '邮箱或手机号');
    await focused('identifier');
    await toggleLanguage('English');
    await page.locator('input[name="identifier"][placeholder="Enter your email address"]').waitFor();
    assert.equal(await page.locator('.auth-label').first().textContent(), 'Email');
    assert.equal(await page.locator('.auth-registration-detail').count(), 0);
    await identifier.fill(phone);
    await page.locator('.auth-submit').click();
    await page.locator('.auth-feedback').getByText('Enter a valid email address.').waitFor();
    assert.equal(phoneRequests.size, 0);
    assert.equal(await code.count(), 0);
    await identifier.fill(registrationEmail);
    assert.equal(await code.count(), 0);
    assert.equal(await page.locator('input[name="password"]').count(), 0);
    await page.locator('.auth-checkbox').click();
    await page.locator('.auth-submit').click();
    await code.waitFor();
    await focused('code');
    assert.equal(new URL(page.url()).pathname, '/login');
    assert.equal(await page.evaluate(() => window.authDocumentMarker), true);
    const emailCode = authFixture
      ? (await (await fetch(new URL('/fixture/email?email=' + encodeURIComponent(registrationEmail), authFixture))).json()).code
      : '012345';
    await code.fill(emailCode);
    assert.equal(await page.locator('.auth-label').first().textContent(), 'Code');
    assert.equal(await code.getAttribute('placeholder'), '6 digits');
    await page.locator('.auth-submit').click();
    await focused('password');
    await page.locator('input[name="password"]').fill('browser-fixture');
    assert.equal(await page.evaluate(() => window.authDocumentMarker), true);
    await page.locator('input[name="confirm"]').fill('browser-fixture');
    await page.locator('.auth-submit').click();
    await page.waitForURL('**/devices');
    assert.ok(registration.registration_token);
    assert.deepEqual(registration, { email: registrationEmail, password: 'browser-fixture', registration_token: registration.registration_token });
    assert.deepEqual(registrationLanguages, ['en', 'en', 'en']);
    await page.evaluate(() => localStorage.removeItem('token'));
    await page.goto(site + '/login');
    assert.equal(await page.locator('#auth-email, #auth-phone').count(), 0);
    assert.equal(await identifier.inputValue(), registrationEmail);
    await page.locator('input[name="identifier"][placeholder="Enter your account"]').waitFor();
    await identifier.fill('fixture@example.test');
    await page.locator('input[name="password"]').fill('browser-fixture');
    await page.locator('.auth-checkbox').click();
    await page.locator('.auth-submit').click();
    await page.waitForURL('**/devices');
    assert.deepEqual(submitted, { email: 'fixture@example.test', password: 'browser-fixture' });
    phoneCaptcha = true;
    await page.evaluate(() => localStorage.removeItem('token'));
    await page.goto(site + '/register');
    await toggleLanguage('中文');
    const sendCode = page.locator('.auth-field').filter({ has: page.locator('input[name="code"]') }).locator('button, taro-button-core').first();
    await identifier.fill(local);
    await page.locator('.auth-submit').click();
    await page.locator('.auth-feedback').getByText('请先阅读并同意用户协议和隐私政策').waitFor();
    assert.equal(phoneRequests.size, 0);
    await page.locator('.auth-checkbox').click();
    await identifier.fill('+12025550123');
    await page.locator('.auth-submit').click();
    await page.locator('.auth-feedback').getByText(/mainland China|中国大陆/).waitFor();
    assert.equal(phoneRequests.size, 0);
    await identifier.fill(`0086 ${local.slice(0, 3)}-${local.slice(3, 7)}-${local.slice(7)}`);
    await page.locator('.auth-submit').click();
    await page.locator('.auth-destination').getByText(phone.slice(3, 6) + '****' + phone.slice(-4), { exact: true }).waitFor();
    assert.equal(await code.getAttribute('placeholder'), '6 位数字');
    await page.locator('.auth-feedback').getByText('验证码请求已受理，请留意短信').waitFor();
    const captcha = { provider: 'yidun', token: 'fixture-human-proof', metadata: { captcha_id: 'fixture-web-id' } };
    assert.deepEqual(phoneRequests.get('/send-code'), { phone, captcha });
    const registerCode = await readSMS('registration', '012345');
    await code.fill(registerCode === '999999' ? '888888' : '999999');
    await page.locator('.auth-submit').click();
    await page.locator('.auth-feedback').getByText(/验证码错误或已过期/).waitFor();
    assert.equal(await page.locator('input[name="password"]').count(), 0);
    await code.fill(registerCode);
    await page.locator('.auth-submit').click();
    await page.locator('input[name="password"]').fill('phone-password');
    await page.locator('input[name="confirm"]').fill('phone-password');
    await page.locator('.auth-submit').click();
    await page.waitForURL('**/devices');
    assert.deepEqual(phoneRequests.get('/register/verify-code'), { phone, code: registerCode });
    const registered = phoneRequests.get('/register');
    assert.ok(registered.registration_token);
    assert.deepEqual(registered, { phone, password: 'phone-password', registration_token: registered.registration_token });
    await page.route(site + '/v1/user/me', route => route.fulfill({ json: { code: 200, data: { email: '', phone } } }));
    await page.goto(site + '/account');
    await page.locator('.account-email').getByText(local, { exact: true }).waitFor();
    await page.unroute(site + '/v1/user/me');

    await page.evaluate(() => localStorage.removeItem('token'));
    await page.goto(site + '/login');
    assert.equal(await page.locator('#auth-email, #auth-phone').count(), 0);
    await page.locator('input[name="password"]').fill('phone-password');
    await identifier.fill(local);
    await page.locator('.auth-submit').click();
    await page.locator('.auth-feedback').getByText('请先阅读并同意用户协议和隐私政策').waitFor();
    assert.equal(phoneRequests.has('/login'), false);
    await page.locator('.auth-checkbox').click();
    await identifier.fill('+12025550123');
    await page.locator('.auth-submit').click();
    await page.locator('.auth-feedback').getByText(/mainland China|中国大陆/).waitFor();
    assert.equal(phoneRequests.has('/login'), false);
    await identifier.fill(local);
    await page.locator('.auth-submit').click();
    await page.waitForURL('**/devices');
    assert.deepEqual(phoneRequests.get('/login'), { phone, password: 'phone-password', captcha });

    await page.evaluate(() => localStorage.removeItem('token'));
    await page.goto(site + '/forgot-password');
    await focused('identifier');
    assert.equal(await page.locator('.auth-label').first().textContent(), '账号');
    assert.equal(await identifier.getAttribute('placeholder'), '请输入邮箱或手机号');
    await identifier.fill(local);
    assert.ok(await sendCode.isDisabled());
    await page.clock.fastForward(61000);
    await sendCode.click();
    await page.locator('.auth-feedback').getByText(/Code requested|留意短信/).waitFor();
    assert.deepEqual(phoneRequests.get('/password-reset/send-code'), { phone, captcha });
    const resetCode = await readSMS('password_reset', '123456');
    await code.fill(resetCode);
    await page.locator('input[name="password"]').fill('updated-password');
    await page.locator('input[name="confirm"]').fill('updated-password');
    await page.locator('.auth-submit').click();
    await page.locator('.auth-login').waitFor();
    assert.deepEqual(phoneRequests.get('/password-reset'), { phone, password: 'updated-password', code: resetCode });
    assert.equal(await identifier.inputValue(), local);
    await page.locator('input[name="password"]').fill('phone-password');
    await page.locator('.auth-checkbox').click();
    await page.locator('.auth-submit').click();
    await page.locator('.auth-feedback').getByText('账号或密码凭证无效').waitFor();
    await page.locator('input[name="password"]').fill('updated-password');
    await page.locator('.auth-submit').click();
    await page.waitForURL('**/devices');
    assert.deepEqual(phoneRequests.get('/login'), { phone, password: 'updated-password', captcha });

    await page.evaluate(() => localStorage.removeItem('token'));
    await page.goto(site + '/login');
    await toggleLanguage('English');
    await page.locator('input[name="identifier"][placeholder="Enter your account"]').waitFor();
    assert.doesNotMatch(await page.locator('.auth-panel').innerText(), /mobile|phone|手机号/i);
    await identifier.fill(phone);
    await page.locator('input[name="password"]').fill('updated-password');
    await page.locator('.auth-checkbox').click();
    await page.locator('.auth-submit').click();
    await page.waitForURL('**/devices');
    assert.deepEqual(phoneRequests.get('/login'), { phone, password: 'updated-password', captcha });

    if (!authFixture) {
      await page.clock.fastForward(61000);
      await page.evaluate(() => localStorage.removeItem('token'));
      await page.goto(site + '/register');
      await toggleLanguage('中文');
      await identifier.fill(phone);
      await page.locator('.auth-checkbox').click();
      await page.locator('.auth-submit').click();
      await code.fill('012345');
      await toggleLanguage('English');
      await page.getByText('Enter a valid email address.', { exact: true }).waitFor();
      assert.equal(await identifier.inputValue(), '');
      assert.equal(await code.count(), 0);
      await toggleLanguage('中文');
      assert.equal(await code.count(), 0);
    }
    assert.deepEqual(errors, []);
  }
  async function verifyAccountStatuses() {
    const credentials = {
      email: { registered: 'registered@example.test', missing: 'unregistered@example.test', disabled: 'disabled@example.test' },
      phone: { registered: '19900000101', missing: '19900000102', disabled: '19900000103' },
    };
    const normalized = value => value.replace(/^\+86/, '');
    await page.route(site + '/v1/user/**', async route => {
      if (route.request().method() !== 'POST') return route.fallback();
      const { email, phone, code, password } = route.request().postDataJSON();
      const identity = email || normalized(phone || '');
      const account = Object.values(credentials).find(values => Object.values(values).includes(identity));
      if (!account) return route.fallback();
      const endpoint = new URL(route.request().url()).pathname;
      const respond = (status, code, msg) => route.fulfill({ status, json: { code, msg } });
      if (endpoint.endsWith('/send-code')) return respond(200, 200, 'ok');
      if (endpoint.endsWith('/login')) {
        if (password === 'fixture-correct' && identity === account.disabled) return respond(403, 4093, '帐号已停用，请联系管理员');
        return respond(401, 4091, '账号或密码凭证无效');
      }
      if (code !== '012345') return respond(400, 40013, '验证码错误或已过期');
      if (endpoint.endsWith('/register/verify-code')) return respond(409, 4090, 'different server copy');
      if (identity === account.disabled) return respond(403, 4093, '帐号已停用，请联系管理员');
      return respond(404, 4092, 'different server copy');
    });
    const identifier = page.locator('input[name="identifier"]');
    const password = page.locator('input[name="password"]');
    const submit = page.locator('.auth-submit');
    const feedback = page.locator('.auth-feedback');
    const code = page.locator('input[name="code"]');
    const consent = page.locator('.auth-checkbox');
    await page.evaluate(() => localStorage.removeItem('token'));
    for (const values of Object.values(credentials)) {
      await page.goto(site + '/register');
      await identifier.fill(values.registered);
      await consent.click();
      await submit.click();
      await code.fill('012345');
      await submit.click();
      await feedback.getByText('该帐号已注册，请直接登录').waitFor();
      await page.getByRole('button', {name:'去登录', exact:true}).click();
      assert.equal(await identifier.inputValue(), values.registered);
      await consent.click();
      for (const [account, input, expected] of [
        [values.registered, 'wrong', '账号或密码凭证无效'],
        [values.missing, 'fixture-correct', '账号或密码凭证无效'],
        [values.disabled, 'wrong', '账号或密码凭证无效'],
        [values.disabled, 'fixture-correct', '帐号已停用，请联系管理员'],
      ]) {
        await identifier.fill(account);
        await password.fill(input);
        await submit.click();
        await feedback.getByText(expected, {exact:true}).waitFor();
      }
      for (const account of [values.disabled, values.missing]) {
        await page.goto(site + '/forgot-password');
        await identifier.fill(account);
        await page.getByRole('button', {name:'获取验证码', exact:true}).click();
        await feedback.getByText(/验证码请求已受理/).waitFor();
        assert.ok(await page.getByRole('button', {name:/稍后重发/}).isDisabled());
        await password.fill('new-password');
        await page.locator('input[name="confirm"]').fill('new-password');
        await code.fill('111111');
        await submit.click();
        await feedback.getByText('验证码错误或已过期').waitFor();
        await code.fill('012345');
        await submit.click();
        const missing = account === values.missing;
        await feedback.getByText(missing ? '该帐号尚未注册，请先注册' : '帐号已停用，请联系管理员').waitFor();
        if (missing) {
          await page.getByRole('button', {name:'去注册', exact:true}).click();
          await page.waitForURL('**/register');
          assert.equal(await identifier.inputValue(), account);
          assert.ok(await page.getByRole('button', {name:/稍后重发/}).isDisabled());
          assert.ok(!page.url().includes(account));
          assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
        }
      }
    }
  }
  try {
    await page.addInitScript(() => {
      if (!sessionStorage.getItem('initialized')) {
        localStorage.setItem('token', '{"data":"fixture"}');
        sessionStorage.setItem('initialized', '1');
      }
    });
    await page.route('https://cstaticdun.126.net/load.min.js', route => route.fulfill({ contentType: 'application/javascript', body:
      `window.initNECaptcha = (options, ready) => ready({ verify() { options.onVerify(null, { validate: 'fixture-human-proof' }); }, refresh() {} });` }));
    await page.route(site + '/**', async route => {
      const pathname = new URL(route.request().url()).pathname;
      if (pathname.startsWith('/static/console/')) return route.fulfill({ path: path.join(build, pathname.slice('/static/console/'.length)) });
      if (pathname === '/v1/config/language.js') return route.fulfill({ contentType: 'text/javascript', body:
        'window.WebLanguageConfig={default:"zh-CN",allow_switch:true};' + fs.readFileSync(path.join(root, 'thing-connect/internal/webui/runtime.js'), 'utf8') +
        'WebI18n.addMessages(' + fs.readFileSync(path.join(root, 'thing-connect/user-server/user-i18n.json'), 'utf8') + ');' });
      if (pathname.startsWith('/static/')) return route.fulfill({ path: path.join(root, 'thing-connect-client/src/assets/web', pathname.slice('/static/'.length)) });
      if (pathname.startsWith('/v1/')) {
        if (pathname.endsWith('/summaries')) return route.fulfill({ status: 404, contentType: 'text/plain', body: '404 page not found' });
        if (pathname === '/v1/user/device/list') {
          deviceReads++;
          const authorization = route.request().headers().authorization;
          assert.ok(authorization === 'Bearer fixture' || (authFixture && authorization?.startsWith('Bearer ey')));
          if (unavailable) return route.fulfill({ status: 503, json: { code: 503, msg: '设备在线状态暂不可用，请稍后刷新' } });
          return route.fulfill({ json: { code: 200, data: [width === 320 ? device : {...device, device_name:deviceName, firmware_family:"Team/Repo",firmware_version:"2.0.0",build_number:0}] } });
        }
        if (pathname === '/v1/user/device/shares') {
          sharedReads++;
          return route.fulfill({ json: { code: 200, data: [] } });
        }
        let data = { items: [] };
        if (pathname === '/v1/user/device/shares/invites') {
          data = { id: 'fixture-invite', expires_at: Math.floor(Date.now() / 1000) + 900, token: 'fixture-invite-token' };
        }
        if (pathname === '/v1/user/device/shares/manage') data = [];
        if (pathname === '/v1/call/user/contacts') {
          contactReads++;
          data = { contacts: [{ id: 1, type: 'device', source: 'manual', device_id: 'contact-fixture', device_name: '书房设备' }] };
        }
        const roomPath = '/v1/call/group/web/device/fixture';
        if (pathname === roomPath) data = assignment;
        if (pathname.startsWith(roomPath + '/')) {
          assert.equal(route.request().method(), 'POST');
          const action = pathname.slice(roomPath.length + 1);
          const body = route.request().postDataJSON();
          if (action === 'leave') {
            assert.deepEqual(body, { room_id: 'test-room', assignment_version: 7 });
            assignment = { desired_state: 'left', state: 'left' };
          } else {
            assert.ok(action === 'create' || action === 'join');
            assert.deepEqual(body, action === 'join' ? { room_code: '123456', password: '' } : { password: '' });
            if (action === 'join' && failJoin) {
              failJoin = false;
              return route.fulfill({status: 409, json: {code: 409, msg: '房间已满'}});
            }
            assignment = { room_id: 'test-room', room_code: '123456', assignment_version: 7, desired_state: 'joined', state: 'joined' };
          }
          data = assignment;
        }
        if (pathname === '/v1/config/captcha') data = phoneCaptcha ? { enabled: true, provider: 'yidun', public_config: { captcha_id: 'fixture-web-id' } } : { enabled: false, provider: 'yidun' };
        if (['/v1/user/send-code', '/v1/user/register/verify-code', '/v1/user/register'].includes(pathname)) {
          registrationLanguages.push(route.request().headers()['accept-language']);
          if (authFixture && process.env.AUTH_ONLY === '1') {
            const body = route.request().postDataJSON();
            if (pathname === '/v1/user/register') registration = body;
            const response = await fetch(new URL(pathname, authFixture), {
              method: 'POST', headers: { 'Content-Type': 'application/json', 'Accept-Language': route.request().headers()['accept-language'] }, body: JSON.stringify(body),
            });
            return route.fulfill({ status: response.status, json: await response.json() });
          }
        }
        if (pathname.startsWith('/v1/user/phone/')) {
          const action = pathname.slice('/v1/user/phone'.length);
          const body = route.request().postDataJSON();
          phoneRequests.set(action, body);
          if (authFixture) {
            const response = await fetch(new URL(pathname, authFixture), {
              method: 'POST', headers: { 'Content-Type': 'application/json', 'Accept-Language': route.request().headers()['accept-language'] }, body: JSON.stringify(body),
            });
            return route.fulfill({ status: response.status, json: await response.json() });
          }
          if (action === '/register/verify-code') {
            if (body.code !== '012345') return route.fulfill({ status: 400, json: { code: 40013, msg: '验证码错误或已过期' } });
            return route.fulfill({ json: { code: 200, data: { registration_token: 'phone-fixture-grant' } } });
          }
          if (action === '/register' || action === '/password-reset') phonePassword = body.password;
          if (action === '/login' && body.password !== phonePassword)
            return route.fulfill({ status: 401, json: { code: 4091, msg: '账号或密码凭证无效' } });
          data = { token: 'fixture' };
        }
        if (pathname === '/v1/user/login') { submitted = route.request().postDataJSON(); data = { token: 'fixture' }; }
        if (pathname === '/v1/user/register/verify-code') data = { registration_token: 'email-fixture-grant' };
        if (pathname === '/v1/user/register') { registration = route.request().postDataJSON(); data = { token: 'fixture' }; }
        if (pathname === '/v1/user/quota') data = { quota: 1 };
        if (pathname === '/v1/user/me') data = { email: 'fixture@example.test' };
        if (pathname === '/v1/recognition/types') data = schemes;
        if (pathname.endsWith('/alarm')) {
          if (route.request().method() === 'PUT') savedIntervals.push(route.request().postDataJSON().interval_seconds);
          data = { interval_seconds: savedIntervals.at(-1) ?? null };
        }
        if (pathname.includes('/conversations')) data = { items: [], page: 1, has_more: false };
        if (pathname === '/v1/ai/roles') data = { items: [{ id: 'test-role', name: '测试角色' }, { id: 'spare', name: '备用角色' }, targetRole, ...quickCopies,
          ...(credentialCopyAttempts >= 2 ? [credentialCopy] : []), ...(importedRole ? [{id:"file-copy", name:"保存后的新角色"}] : [])] };
        if (pathname === '/v1/ai/roles/default') data = defaultRoleAvailable ? defaultRole : { ...defaultRole, id: 'changed-default' };
        if (pathname === '/v1/ai/voices' && width === 390) return route.fulfill({ status: 502, json: { code: 50200, msg: voiceError } });
        if (pathname === '/v1/ai/roles/test-default/export') {
          if (failDefaultExport) return route.fulfill({ status: 502, json: { code: 50200, msg: 'MCP 工具暂不可用' } });
          data = { document: defaultFile };
        }
        if (pathname === '/v1/ai/roles/test-default/plugins/default-plugin') {
          requestedDefaultPlugin++;
          data = { name: '默认插件', action: 'default_action', description: '已授权插件说明' };
        }
        if (pathname === '/v1/ai/roles/spare/export') data = { document: credentialFile };
        if (pathname === '/v1/ai/roles/test-role/export') data = { document: roleFile };
        if (pathname.endsWith("/device/fixture/role")) {
          if (route.request().method() === "GET" && width === 390) data = { role_id: '', default_role_id: defaultRole.id };
          if (route.request().method() !== "GET") bindingWrites++;
        }
        if (pathname.endsWith("/import/preview")) {
          assert.equal(route.request().method(), "POST");
          const payload = route.request().postDataJSON();
          const removal = payload.remove_resources;
          assert.deepEqual(payload, removal
            ? { document: roleFile, credentials: {}, remove_resources: [{ kind:'mcp', id:'preset-app' }] }
            : { document: roleFile, credentials: {} });
          data = blockedRoleDraft && !removal ? {
            ...fileSettings,
            device_plugin_refs: importedPluginRefs,
            resource_issues: [{ kind:'mcp', id:'preset-app', name:'应用工具', message:'MCP 工具 preset-app 不可访问' }],
          } : { ...fileSettings, device_plugin_refs: importedPluginRefs };
        }
        if (pathname === "/v1/ai/roles/import") {
          assert.equal(route.request().method(), "POST");
          const payload = route.request().postDataJSON();
          if (payload.document === defaultFile) {
            const name = payload.edits[0].value;
            assert.deepEqual(payload, {document: defaultFile, credentials: {}, edits: [{path: ["name"], value: name}]});
            data = {id: "quick-" + quickCopies.length, name};
            quickCopies.push(data);
          } else if (payload.document === credentialFile) {
            assert.deepEqual(payload, { document: credentialFile, credentials: { [credentialPath]: 'fixture-credential' }, edits: [{ path: ['name'], value: '备用角色副本' }] });
            if (++credentialCopyAttempts === 1) {
              return route.fulfill({ status: 400, json: { code: 40000, msg: '副本创建测试失败' } });
            }
            data = credentialCopy;
          } else {
            importAttempts++;
            importedRole = payload;
            data = { id: "file-copy", name: "保存后的新角色" };
          }
        }
        if (["/v1/ai/roles/file-copy/export","/v1/ai/roles/file-target/export"].includes(pathname)) data = {document:roleFile};
        if (pathname === "/v1/ai/roles/file-copy") data = { ...fileSettings, device_plugin_refs: importedPluginRefs, id: "file-copy", name: "保存后的新角色" };
        if (pathname === "/v1/ai/roles/file-target") data = overwrittenRole ? { ...targetRole, device_plugin_refs: importedPluginRefs } : targetRole;
        if (pathname === '/v1/ai/roles/quick-0') data = { ...quickCopies[0], agent_config: { device_plugins: boundPluginIDs } };
        if (pathname.startsWith('/v1/ai/roles/quick-0/plugins/')) {
          const id = pathname.split('/').at(-1);
          assert.equal(route.request().method(), 'GET');
          legacyPluginReads.push(id);
          data = boundPlugins.find(plugin => plugin.id === id);
          assert.ok(data);
        }
        if (pathname === "/v1/ai/roles/file-target/import") {
          assert.equal(route.request().method(), "PUT");
          if (++overwriteAttempts === 1) return route.fulfill({ status: 400, json: { code: 40000, msg: "角色关联资源不可用" } });
          overwrittenRole = route.request().postDataJSON();
          targetRole = { ...fileSettings, id: "file-target", name: "保存时修改的名字" };
          data = targetRole;
        }
        if (pathname === "/v1/ai/roles/spare") {
          if (route.request().method() === "DELETE") deletedRoles++;
          data = { id: "spare", name: "备用角色", region:"sg01" };
        }

        if (pathname === '/v1/ai/roles/test-role') {
          if (route.request().method() === 'PUT') {
            savedRoles++;
            roleConfig = route.request().postDataJSON();
          }
          data = { ...roleConfig, id: 'test-role', name: '测试角色' };
          if (route.request().method() === 'GET') data.device_plugin_refs = [
            ...boundPlugins.slice(0, -1), { id: boundPluginIDs.at(-1), name: boundPluginIDs.at(-1) },
          ];
        }
        if (pathname.startsWith('/v1/ai/roles/test-role/plugins/')) {
          const id = pathname.split('/').at(-1);
          pluginReads.push(id);
          if (id === boundPluginIDs.at(-1)) return route.fulfill({ status: 403, json: { code: 40300, msg: '插件不可用' } });
          data = { name: '同名插件', action: 'same_action', description: id === boundPluginIDs[0] ? '第一项说明' : '第二项说明' };
        }
        if (pathname.endsWith('/config')) {
          if (route.request().method() === 'PUT') {
            const payload = route.request().postDataJSON();
            recognitionEnabled = payload.enabled;
            enabledSchemes = payload.schemes.map(ref => schemes.find(item => item.scheme_id === ref.scheme_id));
          }
          data = { policy: { enabled: recognitionEnabled, revision: 1, monthly_limit: 100 }, usage: { used: 8 }, schemes: recognitionEnabled ? enabledSchemes : [] };
        }
        if (focusFixtures && pathname === '/v1/ai/knowledge/indexes') data = { items: [{ id: 'kb-fixture', name: '测试知识库' }] };
        if (pathname === '/v1/ai/knowledge/indexes/kb-fixture/documents') data = { items: [], total: 0 };
        if (pathname === '/v1/ai/knowledge/indexes/kb-fixture') data = { name: '测试知识库' };
        if (focusFixtures && pathname === '/v1/ai/mcp/app-tools') data = { items: [{ id: 'tool-fixture', name: '测试自建工具' }] };
        if (pathname === '/v1/ai/mcp/app-tools/tool-fixture') data = { config: { name: '测试自建工具' } };
        if (focusFixtures && pathname === '/v1/ai/plugins') data = { items: [{ id: 'plugin-fixture', name: '测试自建插件' }] };
        if (pathname === '/v1/ai/plugins/plugin-fixture') data = { name: '测试自建插件', action: 'fixture_action' };
        if (pathname.endsWith('/mcp/tools')) data = { items: [{ id: 'map', name: '地图' }, { id: 'music', name: '音乐' }, { id: 'news', name: '新闻' }] };
        if (pathname.endsWith('/mcp/tools/map')) data = { id: 'map', name: '地图', description: '地图工具详情' };
        if (pathname === '/v1/config/navigation') data = { links: [{ enabled: true, name: '帮助', url: 'https://example.test/help' }] };
        return route.fulfill({ json: { code: 200, data } });
      }
      return route.fulfill({ path: path.join(build, 'index.html') });
    });
    if (scenario === 'auth' || process.env.AUTH_ONLY === '1') return await verifyAuthentication();
    if (scenario.startsWith('scale-')) {
      unavailable = false;
      await verifyAccessibilityScale(page, scenario.slice(6));
      assert.deepEqual(errors, []);
      return;
    }
    if (scenario === 'records') {
      unavailable = false;
      await verifyAccountAndRecords(page);
      assert.deepEqual(errors, []);
      return;
    }
    await page.goto(site + '/devices');
    await page.getByText('设备在线状态暂不可用，请稍后刷新').waitFor();
    assert.equal(await page.locator('.device-count').count(), 0);
    assert.equal(await page.getByText('添加第一台设备，开始使用小钛').count(), 0);
    unavailable = false;
    await page.locator('taro-button-core').filter({ hasText: '重新加载设备' }).click();
    await page.getByText('客厅', { exact: true }).waitFor();
    const typography = node => {
      const { fontSize, fontWeight, lineHeight } = getComputedStyle(node);
      return { fontSize, fontWeight, lineHeight };
    };
    const deviceTitleStyle = await page.locator('.device-list-heading .title').evaluate(typography);
    const addDeviceStyle = await page.locator('.device-list-tools .primary').evaluate(typography);
    const deviceNameStyle = await page.locator('.devices-page .device-name').first().evaluate(typography);
    const assertTouchTarget = async selector => {
      const box = await page.locator(selector).first().boundingBox();
      assert.ok(box && box.width >= 44 && box.height >= 44, selector);
    };
    if (width < 800) {
      await assertTouchTarget('.device-head > .action');
      await assertTouchTarget('.device-list-tools > .action');
    }
    assert.equal(await page.locator('.device-count').innerText(), '（1 台）');
    assert.equal(await page.evaluate(() => localStorage.getItem('token')), 'fixture');
    const states = page.locator('.device-list-grid>.card').first();
    await states.locator('.action').filter({hasText:'AI 识别'}).locator('.device-status-dot.off').waitFor();
    await states.locator('.action').filter({hasText:'联系人'}).locator('.device-status-dot.on').waitFor();
    assert.equal(contactReads, 0);
    recognitionEnabled = true;
    await page.locator('.devices-page .action').filter({ hasText: /^刷新$/ }).click();
    await states.locator('.action').filter({hasText:'AI 识别'}).locator('.device-status-dot.on').waitFor();
    const openCallGuide = () => states.locator('.device-primary-actions .action').filter({ hasText: '微信通话' }).click();
    await openCallGuide();
    const guide = page.getByRole('dialog', {name:'在微信中通话'});
    await guide.waitFor();
    await guide.locator('img').evaluate(image => image.decode());
    await page.keyboard.press('Escape');
    await guide.waitFor({state:'hidden'});
    if (width === 390) await verifyCornerClose(page, '在微信中通话', openCallGuide);
    const readsBeforeLeaving = deviceReads;
    for (const [route, label, menu] of [
      ['/bind', '添加设备'], ['/agent', 'AI 角色'], ['/recognition', 'AI 识别'],
      ['/contacts', '联系人'], ['/room', '多人对讲', true], ['/history', 'AI 对话记录', true],
    ]) {
      if (menu) await states.locator('.device-head .action').click();
      await page.evaluate(() => {
        const previous = new Set(document.querySelectorAll('.taro_page'));
        window.nextPageFrame = new Promise(resolve => {
          const observer = new MutationObserver(() => {
            const container = [...document.querySelectorAll('.taro_page')].find(el => !previous.has(el) && el.querySelector('.page'));
            if (!container) return;
            observer.disconnect();
            requestAnimationFrame(() => resolve(container.getBoundingClientRect().left));
          });
          observer.observe(document.body, {childList:true, subtree:true});
        });
      });
      const link = route === '/bind' ? page.getByRole('button', {name:label, exact:true})
        : page.locator(menu ? '.device-menu-item' : '.device-feature-links .action').filter({hasText:label});
      await link.click();
      await page.waitForURL(url => url.pathname === route);
      await page.waitForFunction(() => window.nextPageFrame.then(x => Math.abs(x) < 1), null, {timeout:3000});
      await page.goBack();
      await page.getByText('客厅', { exact:true }).waitFor();
      assert.equal(deviceReads, readsBeforeLeaving, route + ' back should restore the device list');
    }
    const sharedReadsBeforeBack = sharedReads;
    await page.goto(site + '/account');
    await page.goBack();
    await page.getByText('客厅', { exact: true }).waitFor();
    assert.equal(deviceReads, readsBeforeLeaving, 'Back should restore the device list');
    assert.equal(sharedReads, sharedReadsBeforeBack, 'Back should also restore the shared-device list');
    assert.equal(await page.locator('.devices-page .notice').count(), 0, 'Restoring the list should be silent');
    const openMore = () => states.locator('.device-head .action').click();
    const openDeviceSheet = title => async () => {
      await openMore();
      await page.locator('.device-menu-item').filter({ hasText: title }).click();
    };
    if (width === 390) {
      for (const [mode, title] of [['invite', '分享设备'], ['manage', '管理分享']]) {
        await verifyCornerClose(page, title, () => page.goto(site + '/device-sharing?device_id=fixture&mode=' + mode),
          { afterClose: () => page.waitForURL('**/devices') });
      }
      await verifyCornerClose(page, '更多操作', openMore);
      for (const title of ['设备信息', '修改设备名称', '分享设备', '管理分享']) {
        await verifyCornerClose(page, title, openDeviceSheet(title));
      }
      deviceName = '';
      await page.reload();
      const setName = page.getByRole('button', { name: '设置设备名称：fixture' });
      await verifyCornerClose(page, '设置设备名称', () => setName.click());
      deviceName = device.device_name;
      await page.reload();
    }
    await openDeviceSheet('设备信息')();
    for (const [label, value] of [['固件来源','Team/Repo'], ['固件版本','2.0.0'], ['固件构建号','0']]) {
      const row = page.locator('.device-info-row').filter({has:page.getByText(label,{exact:true})});
      assert.equal(await row.locator(':scope > *').last().innerText(), width === 320 ? '' : value);
    }
    await page.locator('.sheet').getByRole('button', {name:'关闭', exact:true}).click();
    if (width === 1440 || width === 390) {
      const trigger = states.locator('.device-head .action');
      await trigger.click();
      await page.locator('.device-menu-item').filter({hasText:'修改设备名称'}).click();
      const sheet = page.getByRole('dialog', {name:'修改设备名称'});
      const input = sheet.locator('input');
      await input.fill('未保存的设备名');
      await input.and(page.locator(':focus')).waitFor();
      await page.keyboard.press('Escape');
      await verifyDiscardLayout(page);
      const confirmation = page.getByRole('dialog', {name:'放弃修改？'});
      await confirmation.getByRole('button', {name:'继续编辑'}).click();
      assert.equal(await input.inputValue(), '未保存的设备名');
      await sheet.getByRole('button', {name:'关闭'}).click();
      await confirmation.getByRole('button', {name:'放弃修改',exact:true}).click();
      await sheet.waitFor({state:'hidden'});
      assert.ok(await trigger.evaluate(el => el === document.activeElement));
    }
    await page.locator('.device-feature-links taro-button-core').filter({ hasText: 'AI 角色' }).click();
    await page.waitForURL(url => url.pathname === '/agent' && url.searchParams.get('device_id') === 'fixture');
    await page.reload();
    assert.deepEqual(await page.locator('.library-hero .title').evaluate(typography), deviceTitleStyle);
    assert.deepEqual(await page.locator('.library-create').evaluate(typography), addDeviceStyle);
    assert.deepEqual(await page.locator('.library-identity .role-name').first().evaluate(typography), deviceNameStyle);
    assert.equal((await page.locator('.web-search-input').evaluate(typography)).fontSize, '16px');
    if (width < 800) await assertTouchTarget('.library-create');
    if (width === 390) {
      const roleExport = page.getByRole('button', { name: '导出角色配置 · 预设助手' });
      await page.getByText(voiceError, { exact: true }).waitFor();
      await roleExport.click();
      const download = page.waitForEvent('download');
      await page.locator('.confirm-modal-confirm').click();
      const file = await download;
      assert.equal(file.suggestedFilename(), 'ai-role-test-default.json');
      assert.equal(fs.readFileSync(await file.path(), 'utf8'), defaultFile);
      await page.locator('.settings-link').filter({ hasText: '预设助手' }).click();
      const toast = page.getByText('默认角色不可编辑', { exact: true }).filter({ visible: true });
      const readonlyWrites = [];
      const recordWrite = r => { if (r.method() !== 'GET' && new URL(r.url()).pathname.startsWith('/v1/ai/')) readonlyWrites.push(r.url()); };
      page.on('request', recordWrite);
      const name = page.locator('.role-identity input').first();
      await page.getByRole('button', { name: '智能体名称 · 预设助手' }).click();
      await toast.waitFor();
      assert.equal(await toast.count(), 1);
      assert.equal(await name.inputValue(), defaultRole.name);
      await toast.waitFor({ state: 'hidden' });
      async function scrollReadonlyText(panel) {
        await panel.scrollIntoViewIfNeeded();
        assert.equal(await panel.locator('textarea, input').count(), 0);
        assert.equal(await panel.innerText(), longDefaultText);
        const host = await panel.boundingBox();
        const x = Math.floor(host.x + host.width / 2);
        const y = Math.floor(host.y + host.height - 12);
        const session = await page.context().newCDPSession(page);
        try {
          await session.send('Emulation.setTouchEmulationEnabled', { enabled: true });
          await session.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ x, y }] });
          for (let i = 1; i <= 6; i++) {
            await session.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [{ x, y: y - i * 10 }] });
          }
          await session.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
          await page.waitForFunction(el => [el, ...el.querySelectorAll('*')].some(node => node.scrollTop > 0), await panel.elementHandle());
        } finally {
          await session.send('Emulation.setTouchEmulationEnabled', { enabled: false });
          await session.detach();
        }
        await panel.click();
        await toast.waitFor();
        await toast.waitFor({ state: 'hidden' });
      }
      await scrollReadonlyText(page.locator('.role-readonly-text'));
      await page.getByRole('button', { name: '模型与记忆', exact: true }).click();
      const memory = page.getByRole('button', { name: '长期记忆 · 已开启' });
      const memorySwitch = page.locator('.role-toggle input[type=checkbox]');
      await memorySwitch.waitFor();
      assert.ok(await memorySwitch.isChecked());
      await memory.click();
      await toast.waitFor();
      assert.equal(await toast.count(), 1);
      assert.ok(await memorySwitch.isChecked());
      assert.equal(await page.getByRole('button', { name: /^(保存角色|删除角色|导入角色配置)$/ }).count(), 0);
      await toast.waitFor({ state: 'hidden' });
      await page.getByRole('button', { name: '扩展能力', exact: true }).click();
      await scrollReadonlyText(page.locator('.role-readonly-text'));
      failDefaultExport = true;
      await page.locator('.resource-disclosure').filter({ hasText: '设备插件' }).click();
      assert.equal(requestedDefaultPlugin, 0);
      await page.getByRole('button', { name: '查看插件配置 · 默认插件' }).click();
      await page.getByText('已授权插件说明', { exact: true }).waitFor();
      assert.equal(requestedDefaultPlugin, 1);
      await page.getByRole('dialog', { name: '默认插件' }).getByRole('button', { name: '关闭' }).click();
      failDefaultExport = false;
      await page.getByRole('button', { name: '返回角色列表' }).click();
      page.off('request', recordWrite);
      assert.deepEqual(readonlyWrites, []);
      defaultRoleAvailable = false;
      await page.reload();
      await page.getByText('重试加载', { exact: true }).waitFor();
      assert.equal(await roleExport.count(), 0);
      defaultRoleAvailable = true;
      await page.getByText('重试加载', { exact: true }).click();
      await roleExport.waitFor();
      const bindingsBeforeCopies = bindingWrites;
      const duplicate = page.getByRole("button", {name: "创建副本 · 预设助手", exact:true});
      // Hold both network phases to verify that controls cannot be activated behind the modal.
      const dialog = page.getByRole('dialog', {name:'正在创建副本…'});
      let releaseExport, releaseImport;
      const exportGate = new Promise(resolve => { releaseExport = resolve; });
      const importGate = new Promise(resolve => { releaseImport = resolve; });
      const exp = '**/v1/ai/roles/test-default/export', imp = '**/v1/ai/roles/import';
      const pauseExport = async route => { await exportGate; await route.fallback(); };
      const failImport = async route => {
        await importGate;
        await route.fulfill({ status: 400, json: {code:40000, msg:'副本创建测试失败'} });
      };
      await page.route(exp, pauseExport);
      await page.route(imp, failImport);
      const nav = await page.locator('.console-nav a[href="/devices"]').first().boundingBox();
      const trigger = await duplicate.boundingBox();
      const startingURL = page.url();
      let importWrites = 0;
      const countCreate = r => { if (new URL(r.url()).pathname === '/v1/ai/roles/import' && r.method() === 'POST') importWrites++; };
      page.on('request', countCreate);
      await duplicate.click();
      await dialog.waitFor();
      await page.mouse.click(trigger.x+trigger.width/2, trigger.y+trigger.height/2);
      await page.mouse.click(nav.x+nav.width/2, nav.y+nav.height/2);
      await page.keyboard.press('Tab');
      await page.keyboard.press('Escape');
      assert.equal(page.url(), startingURL);
      assert.ok(await dialog.isVisible());
      assert.equal(await page.evaluate(() => document.querySelector('dialog:modal') !== null), true);
      const outline = await dialog.evaluate(el => {
        el.focus();
        const style = getComputedStyle(el);
        return [style.outlineStyle, style.borderTopWidth];
      });
      assert.deepEqual(outline, ['none','0px']);
      const send = page.waitForRequest(r => new URL(r.url()).pathname === '/v1/ai/roles/import');
      releaseExport();
      await send;
      assert.ok(await dialog.isVisible());
      assert.equal(await page.evaluate(() => window.dispatchEvent(new Event('beforeunload', {cancelable:true}))), false);
      releaseImport();
      await page.getByText('副本创建测试失败', {exact:true}).waitFor();
      await dialog.waitFor({state:'hidden'});
      assert.equal(importWrites,1);
      await page.unroute(exp, pauseExport);
      await page.unroute(imp, failImport);
      for (const name of ["预设助手副本", "预设助手副本2"]) {
        await duplicate.click();
        await page.getByText("已创建「" + name + "」", {exact:true}).waitFor();
        await dialog.waitFor({state:'hidden'});
        await page.getByRole("button", {name, exact:true}).waitFor();
      }
      assert.equal(importWrites,3);
      page.off('request',countCreate);
      assert.equal(await page.evaluate(() => window.dispatchEvent(new Event('beforeunload', {cancelable:true}))), true);
      assert.equal(quickCopies.length, 2);
      await page.getByRole('button', { name: '预设助手副本', exact: true }).click();
      assert.deepEqual(legacyPluginReads, []);
      await showPlugins();
      assert.match(await pluginGroup.locator('.resource-disclosure').innerText(), /已选\s*13/);
      await pluginGroup.getByText(boundPlugins.at(-1).name, { exact: true }).waitFor();
      assert.deepEqual(await pluginGroup.locator('.role-tool-name').allTextContents(), boundPlugins.map(plugin => plugin.name));
      assert.deepEqual([...legacyPluginReads].sort(), [...boundPluginIDs].sort());
      await page.getByRole('button', { name: '返回角色列表' }).click();

      const openCopyCredentials = () => page.getByRole('button', { name: '创建副本 · 备用角色', exact: true }).click();
      await verifyCornerClose(page, '创建副本', openCopyCredentials);
      await openCopyCredentials();
      const credentialsSheet = page.locator('.sheet').filter({ hasText: '请填写副本使用的服务凭据。' });
      const submitCopy = credentialsSheet.getByRole('button', { name: '创建副本', exact: true });
      const keyInput = credentialsSheet.locator('input[type="password"]');
      await keyInput.waitFor();
      assert.ok(await submitCopy.isDisabled());
      assert.equal(credentialCopyAttempts, 0);
      await keyInput.fill('fixture-credential');
      await submitCopy.click();
      await credentialsSheet.getByText('副本创建测试失败', { exact: true }).waitFor();
      assert.equal(await keyInput.inputValue(), 'fixture-credential');
      await submitCopy.click();
      await credentialsSheet.waitFor({ state: 'hidden' });
      await page.getByText('已创建「备用角色副本」', { exact: true }).waitFor();
      assert.equal(credentialCopyAttempts, 2);
      assert.equal(bindingWrites, bindingsBeforeCopies);

      const loseResponse = async route => {
        const payload = route.request().postDataJSON();
        assert.deepEqual(payload, { document: defaultFile, credentials: {}, edits: [{ path: ['name'], value: '预设助手副本3' }] });
        quickCopies.push({ id: 'quick-lost', name: '预设助手副本3' });
        await route.abort('timedout');
      };
      await page.route(imp, loseResponse);
      page.on('request', countCreate);
      await duplicate.click();
      const unconfirmed = page.getByText('未能确认是否已创建「预设助手副本3」', { exact: true });
      await unconfirmed.waitFor();
      await dialog.waitFor({ state: 'hidden' });
      assert.ok(await duplicate.isDisabled());
      await page.reload();
      await unconfirmed.waitFor();
      await duplicate.waitFor();
      assert.ok(await duplicate.isDisabled());
      await page.getByRole('button', { name: '核对角色列表', exact: true }).click();
      await page.getByText('列表中有同名角色，请打开详情核对。', { exact: true }).waitFor();
      await page.getByRole('button', { name: '预设助手副本3', exact: true }).waitFor();
      assert.equal(importWrites, 4);
      assert.equal(bindingWrites, bindingsBeforeCopies);
      assert.equal(quickCopies.length, 3);
      await page.getByRole('button', { name: '已核对，继续', exact: true }).click();
      await page.locator('.confirm-modal-confirm').click();
      await unconfirmed.waitFor({ state: 'hidden' });
      assert.equal(await duplicate.isDisabled(), false);
      await page.unroute(imp, loseResponse);

      const forbiddenExport = async route => route.fulfill({ status: 403, json: { code: 40300, msg: '无权导出此角色' } });
      await page.route(exp, forbiddenExport);
      await duplicate.click();
      await page.getByText('无权导出此角色', { exact: true }).waitFor();
      await dialog.waitFor({ state: 'hidden' });
      assert.equal(importWrites, 4);
      await page.unroute(exp, forbiddenExport);

      const gatewayError = async route => {
        assert.deepEqual(route.request().postDataJSON(), { document: credentialFile, credentials: { [credentialPath]: 'fixture-credential' }, edits: [{ path: ['name'], value: '备用角色副本2' }] });
        await route.fulfill({ status: 502, json: { code: 50200, msg: '云端未确认角色创建结果' } });
      };
      await page.route(imp, gatewayError);
      const duplicateCustom = page.getByRole('button', { name: '创建副本 · 备用角色', exact: true });
      await duplicateCustom.click();
      await keyInput.waitFor();
      assert.equal(await keyInput.inputValue(), '');
      await keyInput.fill('fixture-credential');
      await submitCopy.click();
      const uncertainCustom = page.getByText('未能确认是否已创建「备用角色副本2」', { exact: true });
      await uncertainCustom.waitFor();
      await credentialsSheet.waitFor({ state: 'hidden' });
      await dialog.waitFor({ state: 'hidden' });
      assert.ok(await duplicateCustom.isDisabled());
      await page.getByRole('button', { name: '核对角色列表', exact: true }).click();
      await page.getByText('列表中暂未找到同名角色，请联系管理员核对创建结果。', { exact: true }).waitFor();
      assert.ok(await duplicateCustom.isDisabled());
      assert.equal(importWrites, 5);
      await page.unroute(imp, gatewayError);
      page.off('request', countCreate);
    }
    assert.equal(await page.getByRole("button", {name:/删除角色/}).count(),0);
    await page.getByRole('button', { name: '备用角色', exact: true }).click();
    const spareName = page.locator(".role-identity input").first();
    await spareName.fill("未保存的备用名称");
    const deleteSpare = page.getByRole("button", { name: "删除角色", exact:true });
    await deleteSpare.click();
    await page.getByText(/确定删除“备用角色”？删除后不能恢复。/).waitFor();
    await page.getByText(/未保存的修改也会丢弃/).waitFor();
    await verifyNarrowConfirmation(page, danger);
    await page.locator(".confirm-modal-cancel").click();
    assert.equal(deletedRoles, 0);
    assert.equal(await spareName.inputValue(),"未保存的备用名称");
    await deleteSpare.click();
    await page.locator(".confirm-modal-confirm").click();
    await deleteSpare.waitFor({ state: "hidden" });
    await page.getByText("备用角色",{exact:true}).waitFor({state:"hidden"});
    assert.equal(deletedRoles, 1);
    const exportCurrent = page.getByRole("button", { name: "导出角色配置 · 测试角色" });
    const selectSource = () => page.locator(".settings-link").filter({ hasText: "测试角色" }).click();
    const returnToRoles = () => page.getByRole("button", { name:"返回角色列表" }).click();
    assert.equal(await page.getByRole("button", { name: "从文件导入" }).count(), 0);
    const roleRow = page.locator(".role-list .settings-row").filter({ has: page.getByText("测试角色", { exact:true }) });
    for (const control of await roleRow.locator(".role-row-actions [role=button]").all()) {
      const metrics = await control.evaluate(button => {
        const box = button.getBoundingClientRect();
        const range = document.createRange();
        range.selectNodeContents(button);
        const text = range.getBoundingClientRect();
        return { w:box.width,h:box.height,dx:Math.abs(text.left+text.right-box.left-box.right)/2,dy:Math.abs(text.top+text.bottom-box.top-box.bottom)/2 };
      });
      assert.ok(metrics.w >= 44 && metrics.h >= 44 && metrics.dx <= 2 && metrics.dy <= 2, JSON.stringify(metrics));
    }
    if ([320, 390, 1440].includes(width)) {
      await roleRow.getByRole("button", { name: "切换到测试角色" }).click();
      await page.locator(".confirm-modal-confirm").click();
      await roleRow.getByText("✓ 使用中").waitFor();
      const previousBindings = bindingWrites;
      await exportCurrent.click();
      const downloaded = page.waitForEvent("download");
      await page.locator(".confirm-modal-confirm").click();
      const file = await downloaded;
      assert.equal(file.suggestedFilename(), "ai-role-test-role.json");
      assert.equal(fs.readFileSync(await file.path(), "utf8"), roleFile);
      await selectSource();
      assert.equal(await page.getByRole("button",{name:"删除角色",exact:true}).count(),0);
      await page.getByText("当前设备正在使用这个角色，切换到其他角色后才能删除。",{exact:true}).waitFor();
      await returnToRoles();
      const create = width === 1440;
      const openTarget = () => create ? page.getByRole("button", {name:"＋ 创建角色"}).click()
        : page.locator(".settings-link").filter({hasText:"待覆盖角色"}).click();
      await openTarget();
      const startImport = page.locator(".role-file-actions").getByRole("button", {name:create ? "从文件导入" : "导入角色配置"});
      const panel = page.getByRole("dialog", { name: "导入角色配置" });
      const preview = panel.getByRole("button", { name:"导入到草稿", exact:true });
      const nameField = page.locator(".role-identity input").first();
      const prompt = page.locator(".role-form textarea").first();
      const input = panel.locator("input[type=file]");
      const fillFromFile = async () => {
        await startImport.click();
        await input.setInputFiles({name:"role.json",mimeType:"application/json",buffer:Buffer.from(roleFile)});
        await panel.getByText("文件角色：原样导入", {exact:true}).waitFor();
        await preview.click();
        await panel.waitFor({state:"hidden"});
        await page.getByText("已导入到草稿，点击「保存」后生效。", {exact:true}).waitFor();
        assert.equal(await prompt.inputValue(), "文件中的角色设定");
        assert.equal(await nameField.inputValue(), "原样导入副本");
        await page.getByRole('button',{name:'扩展能力'}).click();
        await page.locator('.resource-disclosure').filter({hasText:'设备插件'}).click();
        const openPlugin = () => page.getByRole('button', { name: '查看插件配置 · 设置屏幕亮度' }).click();
        await openPlugin();
        const configPanel = page.locator('.sheet').filter({has:page.getByText('set_brightness',{exact:true})});
        await configPanel.getByText('set_brightness',{exact:true}).waitFor();
        await configPanel.getByText('默认值 · 50',{exact:true}).waitFor();
        const closePlugin = configPanel.getByRole('button', { name: '关闭', exact: true });
        await closePlugin.and(page.locator(':focus')).waitFor();
        await page.keyboard.press('Enter');
        await configPanel.waitFor({ state: 'hidden' });
        await openPlugin();
        const reopenedClose = await waitForCloseFocus(page, configPanel);
        await reopenedClose.click();
        await configPanel.waitFor({ state: 'hidden' });
        await page.getByRole('button',{name:'角色',exact:true}).click();
      };
      await verifyCornerClose(page, '导入角色配置', () => startImport.click(),
        width === 390 ? { afterOpen: verifyRoleDialogHintStyles } : undefined);
      await startImport.click();
      await panel.getByText(create ? "导入会填充新角色的草稿，点击「保存」后创建角色。" : "导入会覆盖当前编辑的角色配置，点击「保存」后生效。", {exact:true}).waitFor();
      assert.ok(await preview.isDisabled());
      assert.ok(await panel.evaluate(el => el.scrollWidth <= el.clientWidth));
      const closeImport = panel.getByRole('button', { name: '关闭', exact: true });
      assert.deepEqual(await closeImport.evaluate(el => {
        const { width, height } = el.getBoundingClientRect();
        const { backgroundColor, borderTopWidth, boxShadow } = getComputedStyle(el);
        return { width, height, backgroundColor, borderTopWidth, boxShadow };
      }), { width: 44, height: 44, backgroundColor: 'rgba(0, 0, 0, 0)', borderTopWidth: '0px', boxShadow: 'none' });
      await waitForCloseFocus(page, panel);
      await page.keyboard.press('Space');
      await panel.waitFor({ state: 'hidden' });
      await startImport.click();
      await input.setInputFiles({name:"bad.json",mimeType:"application/json",buffer:Buffer.from("{")});
      await panel.getByText("请选择有效的角色 JSON 配置文件", {exact:true}).waitFor();
      assert.ok(await preview.isDisabled());
      await closeImport.click();
      await panel.waitFor({state:"hidden"});
      assert.equal(await nameField.inputValue(),create ? "" : "待覆盖角色");
      if (width === 390) {
        blockedRoleDraft = true;
        await startImport.click();
        await input.setInputFiles({name:"role.json",mimeType:"application/json",buffer:Buffer.from(roleFile)});
        await preview.click();
        await panel.waitFor({state:"hidden"});
        await page.getByText('有 1 项关联资源不可用', {exact:true}).waitFor();
        assert.equal(await page.getByText('MCP 工具 preset-app 不可访问', {exact:true}).count(), 0);
        assert.equal(await prompt.inputValue(), "文件中的角色设定");
        assert.ok(await page.getByRole('button', {name:'保存角色'}).isDisabled());
        await nameField.fill('保留这次草稿的名字');
        await page.getByRole('button',{name:'查看并处理资源'}).click();
        await page.getByText('MCP 工具 preset-app 不可访问', {exact:true}).waitFor();
        await page.locator('.role-resource-issue taro-checkbox-core').click();
        await page.getByRole('button',{name:'从草稿移除关联'}).click();
        await page.locator('.confirm-modal-confirm').click();
        await page.getByText('有 1 项关联资源不可用', {exact:true}).waitFor({state:'hidden'});
        assert.equal(await nameField.inputValue(), '保留这次草稿的名字');
        assert.ok(await page.getByRole('button', {name:'保存角色'}).isEnabled());
        await page.getByRole('button', {name:'保存角色'}).click();
        await page.getByText('保存会替换现有角色的配置及关联资源，并影响正在使用它的设备。', {exact:true}).waitFor();
        await page.locator('.confirm-modal-cancel').click();
        assert.equal(importAttempts + overwriteAttempts, 0);
        blockedRoleDraft = false;
      }
      await fillFromFile();
      assert.equal(importAttempts+overwriteAttempts,0);
      const persisted = await page.evaluate(async () => (await (await fetch("/v1/ai/roles/file-target")).json()).data);
      assert.equal(persisted.agent_config.prompt,"保存前的原始内容");
      await returnToRoles();
      await page.locator(".confirm-modal-confirm").click();
      await openTarget();
      assert.equal(await nameField.inputValue(),create ? "" : "待覆盖角色");
      await fillFromFile();
      await nameField.fill(create ? "保存后的新角色" : "保存时修改的名字");
      const save = page.getByRole("button", {name:"保存角色"});
      await save.click();
      if (!create) {
        await page.getByText("角色关联资源不可用", {exact:true}).waitFor();
        assert.equal(await nameField.inputValue(),"保存时修改的名字");
        await save.click();
      }
      await nameField.waitFor();
      await page.getByText("已导入到草稿，点击「保存」后生效。", {exact:true}).waitFor({state:"hidden"});
      assert.deepEqual(create ? importedRole : overwrittenRole, {
        document:roleFile, credentials:{}, edits:[{path:["name"],value:create?"保存后的新角色":"保存时修改的名字"}],
      });
      await showPlugins();
      await pluginGroup.getByText(plugin.config.name, { exact: true }).waitFor();
      assert.equal(await pluginGroup.getByText(plugin.id, { exact: true }).count(), 0);
      assert.equal(bindingWrites,previousBindings);
      await returnToRoles();
      await roleRow.getByText("✓ 使用中").waitFor();
    }
    await selectSource();
    const saveRole = page.getByRole('button', { name: '保存角色' });
    await saveRole.waitFor();
    assert.deepEqual(await page.locator('.role-toolbar-title').evaluate(typography), deviceTitleStyle);
    const roleNameInput = page.locator('.role-identity input').first();
    assert.ok(await roleNameInput.evaluate(node => parseFloat(getComputedStyle(node).fontSize) >= 16));
    for (const control of await page.locator('.role-nav-button, .role-editor-page > .tabs .action').all()) {
      assert.ok((await control.boundingBox()).height >= 44);
    }
    assert.equal(await saveRole.isDisabled(), true);
    const saveBounds = await saveRole.boundingBox();
    await page.mouse.click(saveBounds.x + saveBounds.width / 2, saveBounds.y + saveBounds.height / 2);
    await saveRole.evaluate(button => button.click());
    await saveRole.press('Enter');
    await saveRole.press('Space');
    assert.equal(savedRoles, 0);
    assert.equal(await page.locator('.role-toolbar-buttons button,.role-toolbar-buttons taro-button-core').count(), 1);
    await page.locator('.tabs taro-button-core').filter({ hasText: '扩展能力' }).click();
    await page.getByText('设备插件', { exact: true }).waitFor();
    const tools = page.locator('.resource-disclosure').filter({ hasText: 'MCP 工具' });
    assert.equal(await page.locator('.role-tool-link').count(), 0);
    await tools.click();
    const rows = page.locator('.role-tool-list .role-resource-item');
    const toolNames = ['地图', '音乐', '新闻'];
    for (const [index, checked] of [[2, true], [1, true], [2, false]]) {
      await rows.filter({ hasText: toolNames[index] }).getByRole('checkbox').click();
      assert.deepEqual(await rows.locator('.role-tool-name').allTextContents(), toolNames);
      assert.equal(await rows.nth(index).getByRole('checkbox').isChecked(), checked);
    }
    const savedTools = page.waitForRequest(req => req.method() === 'PUT' && req.url().endsWith('/v1/ai/roles/test-role'));
    await saveRole.click();
    const savedRolePayload = (await savedTools).postDataJSON();
    assert.deepEqual(savedRolePayload.agent_config.mcp_tools, ['music']);
    assert.deepEqual(savedRolePayload.agent_config.device_plugins, boundPluginIDs);
    assert.equal(savedRolePayload.device_plugin_refs, undefined);
    await page.reload();
    await page.locator('.settings-link').filter({ hasText: '测试角色' }).click();
    await page.locator('.tabs taro-button-core').filter({ hasText: '扩展能力' }).click();
    await tools.click();
    await rows.filter({ hasText: '新闻' }).getByRole('checkbox').waitFor();
    assert.deepEqual(await rows.locator('input').evaluateAll(items => items.map(item => item.checked)), [false, true, false]);
    const openMap = () => page.locator('.role-tool-link').filter({ hasText: '地图' }).click();
    await verifyCornerClose(page, '地图', openMap,
      width === 390 ? { afterOpen: verifyRoleDialogHintStyles } : undefined);
    await openMap();
    await page.getByText('地图工具详情', { exact: true }).waitFor();
    await page.locator('.sheet').getByRole('button', {name:'关闭', exact:true}).click();
    await page.getByText('地图工具详情', { exact: true }).waitFor({ state: 'hidden' });
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    await page.locator('.resource-disclosure').filter({ hasText: '设备插件' }).click();
    assert.match(await pluginGroup.locator('.resource-disclosure').innerText(), /已选\s*13/);
    const pluginRows = pluginGroup.locator('.role-resource-item');
    assert.deepEqual(await pluginRows.locator('.role-tool-name').allTextContents(), [
      ...boundPlugins.slice(0, -1).map(plugin => plugin.name), '插件名称暂不可用',
    ]);
    assert.ok(await pluginRows.nth(11).locator('.role-tool-name').evaluate(node => node.scrollWidth <= node.clientWidth));
    for (let i = 0; i < boundPluginIDs.length; i++) {
      assert.ok(await pluginRows.nth(i).getByRole('checkbox').isChecked());
    }
    const sameNames = pluginGroup.getByRole('button', { name: '查看插件配置 · 同名插件', exact: true });
    for (const [index, description] of ['第一项说明', '第二项说明'].entries()) {
      await sameNames.nth(index).click();
      await page.getByText(description, { exact: true }).waitFor();
      await page.getByRole('dialog', { name: '同名插件' }).getByRole('button', { name: '关闭' }).click();
    }
    assert.deepEqual(pluginReads, [boundPluginIDs.at(-1), ...boundPluginIDs.slice(0, 2)]);
    const openPluginEditor = () => page.getByRole('button', { name: '新建设备插件' }).click();
    await verifyCornerClose(page, '新建设备插件', openPluginEditor,
      width === 320 ? { afterOpen: verifyResourceFieldFontSize } : undefined);
    await openPluginEditor();
    for (const add of await page.locator('.sheet').getByText('添加参数', {exact:true}).all()) await add.click();
    const params = page.locator('.sheet .role-param-card');
    assert.equal(await params.count(), 2);
    for (const card of await params.all()) {
      const controls = card.locator('.input,.textarea');
      assert.equal(await controls.count(), 5);
      for (const field of await controls.all()) {
        assert.ok(await field.evaluate(el => {
          const css = getComputedStyle(el);
          return css.borderStyle === 'solid' && parseFloat(css.borderWidth) >= 1 &&
            css.backgroundColor !== getComputedStyle(el.closest('.role-param-card')).backgroundColor;
        }), 'Empty parameter controls need a visible boundary');
      }
      const input = card.locator('input').first();
      await input.fill('sample');
      assert.equal(await input.inputValue(), 'sample');
    }
    await page.locator('.sheet').getByRole('button', {name:'关闭', exact:true}).click();
    await page.getByRole('dialog', {name:'放弃修改？'}).getByRole('button', {name:'放弃修改',exact:true}).click();
    await pluginRows.nth(1).getByRole('checkbox').click();
    assert.match(await pluginGroup.locator('.resource-disclosure').innerText(), /已选\s*12/);
    assert.deepEqual(pluginReads, [boundPluginIDs.at(-1), ...boundPluginIDs.slice(0, 2)]);
    const savedWithoutSecondPlugin = page.waitForRequest(req => req.method() === 'PUT' && req.url().endsWith('/v1/ai/roles/test-role'));
    await saveRole.click();
    assert.deepEqual((await savedWithoutSecondPlugin).postDataJSON().agent_config.device_plugins,
      boundPluginIDs.filter(id => id !== boundPluginIDs[1]));
    await page.getByText('角色已保存', { exact: true }).waitFor();
    if (width === 390) {
      focusFixtures = true;
      await page.reload();
      await page.locator('.settings-link').filter({ hasText: '测试角色' }).click();
      await verifyCornerClose(page, '选择角色类型', () => page.locator('button.role-select, taro-button-core.role-select').click(),
        { afterOpen: verifyRoleTypeSearchStyles });
      await page.getByRole('button', { name: '扩展能力', exact: true }).click();
      for (const [title, resource] of [
        ['知识库', '测试知识库'], ['MCP 工具', '测试自建工具'], ['设备插件', '测试自建插件'],
      ]) {
        await page.locator('.resource-disclosure').filter({ hasText: title }).click();
        const row = page.locator('.role-resource-item').filter({ hasText: resource });
        await verifyCornerClose(page, '新建' + title, () => page.getByRole('button', { name: '新建' + title, exact: true }).click(),
          { afterOpen: verifyResourceFieldStyles });
        await verifyCornerClose(page, '编辑' + title, async () => {
          if (title === 'MCP 工具') {
            await row.getByRole('button', { name: '管理工具 ' + resource }).click();
            await page.locator('.taro__actionSheet').getByText('编辑工具', { exact: true }).click();
          } else {
            await row.getByRole('button', { name: '编辑', exact: true }).click();
          }
        }, { afterOpen: verifyResourceFieldStyles });
        if (title === '知识库') {
          const toggle = row.locator('taro-switch-core');
          await toggle.click();
          const files = page.locator('.knowledge-files');
          const refresh = files.locator('button').filter({ hasText: '刷新文件列表' });
          assert.deepEqual(await refresh.evaluate(el => {
            const { padding, margin, borderTopWidth, borderRadius, backgroundColor, cursor, appearance, fontFamily } = getComputedStyle(el);
            return [padding, margin, borderTopWidth, borderRadius, backgroundColor, cursor, appearance, fontFamily === getComputedStyle(el.parentElement).fontFamily];
          }), ['6px 10px', '4px', '1px', '6px', 'rgb(255, 255, 255)', 'pointer', 'none', true]);
          assert.equal(await files.locator('input[type=file]').evaluate(el => getComputedStyle(el).maxWidth), '100%');
          await toggle.click();
          await files.waitFor({ state: 'hidden' });
        }
      }
    }
    const brand = await page.locator('.console-brand').boundingBox();
    const menu = await page.locator('.console-nav summary').boundingBox();
    assert.ok(brand && menu && brand.x + brand.width <= menu.x && menu.x + menu.width <= width);
    await page.locator('.console-nav summary').focus();
    await page.keyboard.press('Enter');
    await page.getByRole('link', { name: /帮助/ }).waitFor();
    for (const route of ['/contacts', '/recognition', '/room', '/history', '/bind', '/account', '/legal?kind=terms']) {
      await page.goto(site + route + (route.includes('?') ? '&' : '?') + 'device_id=fixture');
      await page.locator('.page').waitFor();
      if (['/contacts', '/recognition', '/room', '/history'].includes(route)) {
        assert.deepEqual(await page.locator('.device-page-heading .title').evaluate(typography), deviceTitleStyle, route);
      }
      if (route === '/contacts') {
        if (width === 1440 || width === 390) await verifyContactDiscard(page);
        assert.equal((await page.locator('.web-search-input').evaluate(typography)).fontSize, '16px');
        if (width === 390) {
          await verifyCornerClose(page, '添加联系人', () => page.getByRole('button', { name: '＋ 添加联系人', exact: true }).click());
          await verifyCornerClose(page, '书房设备', () => page.locator('.settings-row').filter({ hasText: '书房设备' }).click());
        }
      }
      if (route === '/room' && width === 390) {
        const formAction = label => page.locator('.room-page .wide .action').filter({ hasText: label });
        await formAction('创建房间').click();
        await page.getByText('123456', {exact:true}).waitFor();
        await formAction('退出房间').click();
        await page.locator('.confirm-modal-confirm').click();
        await page.locator('.room-page .tabs .action').filter({hasText:'加入房间'}).click();
        await formAction('加入房间').click();
        await page.getByText('请输入 6 位房间号', {exact:true}).waitFor();
        await page.locator('.room-page .field input').first().fill('123456');
        await formAction('加入房间').click();
        await page.getByText('房间已满', {exact:true}).waitFor();
        await formAction('加入房间').click();
        await formAction('退出房间').waitFor();
      }
      if (route === '/bind') {
        const cells = page.locator('.code-cells');
        const group = await cells.boundingBox(), card = await page.locator('.bind-page .card').boundingBox();
        assert.ok(group && card && Math.abs(group.x + group.width / 2 - card.x - card.width / 2) <= 1);
        await page.locator('.code-input input').and(page.locator(':focus')).waitFor();
        await page.locator('.code-input').click();
        await cells.locator('.code-cell').first().locator('.code-cell-caret').waitFor();
        const bind = page.getByRole('button', { name:'绑定设备', exact:true });
        assert.equal(await bind.isDisabled(), true);
        await page.keyboard.type('123456');
        assert.equal(await bind.isDisabled(), false);
        assert.equal((await cells.locator('.code-cell').allTextContents()).join(''), '123456');
        await page.keyboard.press('Backspace');
        assert.equal((await cells.locator('.code-cell').allTextContents()).join(''), '12345');
        await cells.locator('.code-cell').last().locator('.code-cell-caret').waitFor();
        await page.getByText(/如何获取绑定码/).click();
        await page.getByText('给已安装小钛固件的设备通电。').waitFor();
      }
      if (route === '/contacts') {
        const bar = page.locator('.web-search');
        const input = bar.getByRole('textbox');
        const bounds = await bar.boundingBox();
        assert.ok(bounds);
        const x = bounds.x + bounds.width * 0.75, y = bounds.y + bounds.height / 2;
        // The native input must fill the field even after Taro transforms the CSS.
        assert.ok(await input.evaluate((el, point) => el === document.elementFromPoint(...point), [x, y]));
        await page.mouse.click(x, y);
        assert.equal(await input.evaluate(el => getComputedStyle(el).outlineStyle), 'none');
        assert.notEqual(await bar.evaluate(el => getComputedStyle(el).boxShadow), 'none');
        await page.keyboard.type('abc');
        await page.mouse.click(x, y);
        await page.keyboard.type('d');
        assert.equal(await input.inputValue(), 'abcd');
        await bar.getByRole('button').click();
        assert.equal(await input.inputValue(), '');
      }
      if (route === '/recognition') {
        await page.getByText('请在微信小程序中授权接收此设备的异常提醒。').waitFor();
        const header = page.locator('.scheme-header');
        const count = header.locator('.scheme-count');
        const usage = page.locator('.recognition-usage-value');
        assert.equal(await count.innerText(), '已开 2');
        assert.equal(await usage.innerText(), '8 / 100 次');
        const sort = header.getByRole('button', { name: '排序' });
        await sort.waitFor();
        for (const label of ['.reminder-heading', '.scheme-count']) {
          const lines = await header.locator(label).evaluate(el => {
            const range = document.createRange();
            range.selectNodeContents(el);
            return new Set(Array.from(range.getClientRects(), rect => Math.round(rect.top))).size;
          });
          assert.equal(lines, 1, width + ' wrapped ' + label);
        }
        assert.ok((await sort.boundingBox()).width < (await header.boundingBox()).width / 3);
        await sort.click();
        await header.getByRole('button', { name: '完成' }).click();
        const switches = page.locator('.scheme-row').getByRole('checkbox');
        for (const [index, checked] of [[0, [false, true]], [1, [false, false]], [1, [false, true]], [0, [true, true]]]) {
          const response = page.waitForResponse(r => r.request().method() === 'PUT' && r.url().endsWith('/config'));
          await switches.nth(index).click();
          await response;
          const enabledCount = checked.filter(Boolean).length;
          await count.filter({ hasText: new RegExp(`^已开 ${enabledCount}$`) }).waitFor();
          await sort.waitFor({ state: enabledCount > 1 ? 'visible' : 'hidden' });
          assert.deepEqual(await switches.evaluateAll(items => items.map(item => item.checked)), checked);
          assert.equal(await usage.innerText(), '8 / 100 次');
          assert.match(await page.locator('.scheme-row').first().innerText(), /婴儿哭声检测/);
        }
        assert.deepEqual(enabledSchemes.map(item => item.scheme_id), ['2', '1']);
        await sort.click();
        assert.match(await page.locator('.scheme-row').first().innerText(), /吵架异常声音检测/);
        await header.getByRole('button', { name: '完成' }).click();
        const input = page.locator('.reminder-seconds-input input');
        assert.equal(await input.inputValue(), '60');
        for (const value of ['59', '86401']) {
          await input.fill(value);
          await input.blur();
          await page.getByText('请输入 60 至 86400 的整数秒').waitFor();
        }
        assert.deepEqual(savedIntervals, []);
        for (const label of ['5 分钟', '10 分钟', '1 分钟']) {
          await page.getByText(label, { exact: true }).click();
          await page.getByText('已保存', {exact:true}).waitFor();
        }
        await input.fill('86400');
        await input.blur();
        await page.getByText('已保存', {exact:true}).waitFor();
        assert.deepEqual(savedIntervals, [300, 600, 60, 86400]);
      }
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, width + ' ' + route);
    }
    await page.goto(site + '/forgot-password');
    await page.getByText('返回设备列表', { exact: true }).click();
    await page.waitForURL('**/devices');
    await page.evaluate(() => localStorage.removeItem('token'));
    await page.goto(site + '/forgot-password');
    await page.getByText('返回登录', { exact: true }).click();
    await page.waitForURL('**/login');
    await page.goto(site + '/register');
    const registrationAccount = page.locator('input[name="identifier"]');
    const code = page.locator('input[name="code"]');
    await registrationAccount.fill('registration@example.test');
    await page.locator('.auth-checkbox').click();
    await page.locator('.auth-submit').click();
    await code.fill('012345');
    assert.equal(await code.inputValue(), '012345');
    const codeBox = await code.boundingBox();
    const sendBox = await page.locator('.auth-field .auth-inline-button').first().boundingBox();
    assert.ok(codeBox && sendBox && codeBox.width >= 80 && codeBox.x + codeBox.width <= sendBox.x + 1);
    await page.locator('.auth-submit').click();
    await page.locator('input[name="password"]').fill('browser-fixture');
    await page.locator('input[name="confirm"]').fill('browser-fixture');
    await page.locator('.auth-submit').click();
    await page.waitForURL('**/devices');
    assert.equal(registration.registration_token, 'email-fixture-grant');
    if (width === 390) await verifyAccountStatuses();
    await page.evaluate(() => localStorage.removeItem('token'));
    if (width === 390) await verifyLoginLoading(page);
    await page.goto(site + '/agent?device_id=fixture');
    await page.waitForURL('**/login');
    const emailInput = page.locator('input[name="identifier"]');
    await emailInput.focus();
    assert.equal(await emailInput.evaluate(el => getComputedStyle(el).outlineStyle), 'none');
    const field = page.locator('.auth-field .auth-input');
    const emailBox = await field.first().boundingBox();
    const passwordBox = await field.nth(1).boundingBox();
    const eye = await page.locator('.auth-visibility').boundingBox();
    assert.ok(emailBox && passwordBox && eye && Math.abs(emailBox.width - passwordBox.width) < 1);
    assert.ok(eye.x >= passwordBox.x && eye.x + eye.width <= passwordBox.x + passwordBox.width);
    await emailInput.fill('fixture@example.test');
    await page.locator('input[name="password"]').fill('browser-fixture');
    await page.locator('.console-nav summary').click();
    const languageButton = page.getByRole('button', { name: 'English' });
    const languageBox = await languageButton.boundingBox();
    const helpBox = await page.locator('.console-nav details a').first().boundingBox();
    assert.ok(languageBox && helpBox && languageBox.height === helpBox.height && languageBox.x === helpBox.x);
    await languageButton.click();
    assert.equal(await emailInput.inputValue(), 'fixture@example.test');
    assert.equal(await page.locator('.console-nav details').getAttribute('open'), null);
    await page.locator('.auth-checkbox').click();
    const login = page.locator('.auth-submit');
    if (width < 768) await login.focus();
    else await page.locator('input[name="password"]').focus();
    await page.keyboard.press('Enter');
    await page.waitForURL(url => url.pathname === '/agent' && url.searchParams.get('device_id') === 'fixture');
    if (width === 390) {
      for (const route of ['/room?device_id=fixture', '/bind']) {
        await page.goto(site + route);
        const content = page.locator('.page');
        await content.locator('.action').first().waitFor();
        // Device names are user data, independent of the interface language.
        assert.doesNotMatch((await content.innerText()).replaceAll(device.device_name, ''), /\p{Script=Han}/u);
      }
    }
    assert.equal(submitted.email, 'fixture@example.test');
    if (width === 320 || width === 390) {
      const guestDevice = { device_id: 'guest-device', device_name: '客厅共享设备', status: 1, online: true, share_id: 'guest-share' };
      const summaryPath = '/v1/ai/device/guest-device/role/summary';
      const ownerRequests = [];
      let roleName = '设备助手';
      let failure = false;
      await page.route('**/v1/user/device/list', route => route.fulfill({json: {code: 200, data: []}}));
      await page.route('**/v1/user/device/shares', route => route.fulfill({json: {code: 200, data: [guestDevice]}}));
      await page.route('**' + summaryPath, route => {
        if (failure) return route.fulfill({status: 403, json: {code: 40300, msg: '设备分享访问已失效'}});
        return route.fulfill({json: {code: 200, data: {role_name: roleName}}});
      });
      await page.goto(site + '/devices');
      await page.locator('.device-list-tools').getByRole('button', {name: /^(刷新|Refresh)$/}).click();
      const sharedCard = page.locator('.device-share-card').filter({hasText: guestDevice.device_name});
      await sharedCard.waitFor();
      await sharedCard.locator('.device-head .action').click();
      const guestMenu = page.locator('.device-more-sheet');
      await guestMenu.locator('.device-menu-danger').waitFor();
      assert.equal(await guestMenu.locator('.device-menu-sharing').count(), 0);
      assert.match(await guestMenu.locator('.device-menu-danger').innerText(), /退出分享|Leave shar/i);
      assert.doesNotMatch(await guestMenu.innerText(), /分享设备|管理分享|解绑|Share device|Manage shar|Unbind/i);
      await page.keyboard.press('Escape');
      await guestMenu.waitFor({ state: 'hidden' });
      await page.route('**/player?device_id=guest-device', route => route.fulfill({contentType: 'text/html', body: '<main>Player</main>'}));
      await sharedCard.getByRole('button', {name: /实时查看|Live view/i}).click();
      await page.waitForURL(site + '/player?device_id=guest-device');
      await page.goto(site + '/devices');
      await sharedCard.waitFor();
      page.on('request', req => {
        const pathname = new URL(req.url()).pathname;
        if (pathname.startsWith('/v1/ai/') && (pathname !== summaryPath || req.method() !== 'GET')) ownerRequests.push(pathname);
      });
      await sharedCard.getByRole('button', {name: /^(AI roles|AI 角色)/i}).click();
      await page.waitForURL(url => url.pathname === '/agent' && url.searchParams.get('device_id') === guestDevice.device_id);
      const list = page.locator('.shared-role-library');
      const active = list.locator('.library-current');
      await active.getByText('设备助手', {exact:true}).waitFor();
      assert.equal(await page.locator('.library-create,.library-command,.library-identity[role=button]').count(), 0);
      assert.equal(await list.getByRole('button').count(), 0);
      assert.equal(await list.locator('.library-row').count(), 1);
      failure = true;
      await page.reload();
      await page.getByText('设备分享访问已失效', {exact:true}).waitFor();
      assert.equal(await list.count(), 0);
      failure = false;
      roleName = '';
      await page.getByRole('button', {name: /^(重试加载|Retry)$/}).click();
      await list.getByText(/^(当前角色暂不可用|This role is currently unavailable\.)$/).waitFor();
      assert.equal(await list.getByRole('button').count(), 0);
      assert.equal(await active.count(), 0);
      assert.ok(await list.evaluate(el => el.scrollWidth <= el.clientWidth));
      assert.deepEqual(ownerRequests, []);
    }
    assert.deepEqual(errors, []);
  } finally { await page.close(); }
}
async function verifyBindEntry(browser, origin, signIn, submissions) {
  const entry = origin + '/bind/qr/open';
  const id = 'TIRZ00000001';
  const probe = await browser.newPage();
  try {
    const head = await probe.request.head(entry);
    assert.equal(head.status(), 204);
    assert.equal(head.headers()['x-thingconnect-bind-qr'], '1');
    for (const [query, suffix] of [['', ''], ['?code=123456', '?code=123456'], ['?device_id=' + id, '?device_id=' + id], ['?code=bad', '']]) {
      const redirect = await probe.request.get(entry + query, { maxRedirects: 0 });
      assert.equal(redirect.status(), 302);
      assert.equal(redirect.headers().location, '/bind' + suffix);
    }
  } finally { await probe.close(); }

  for (const [flow, failure] of [['login'], ['register'], ['reset'], ['reset', 'setItem'], ['reset', 'getItem']]) {
    const page = await browser.newPage({ locale: 'zh-CN' });
    try {
      if (failure) await page.addInitScript(method => {
        const original = Storage.prototype[method];
        Storage.prototype[method] = function(key, ...args) {
          if (this === sessionStorage && key === 'console.return-page') throw new DOMException('Denied', method === 'getItem' ? 'SecurityError' : 'QuotaExceededError');
          return original.call(this, key, ...args);
        };
      }, failure);
      const suffix = flow === 'login' ? '?code=123456' : '?device_id=' + id;
      const query = failure ? '?' + new URLSearchParams({ next: '/bind' + suffix }) : '';
      await page.goto(entry + suffix);
      await page.waitForURL(origin + '/login' + query);
      const input = name => page.locator('input[name=' + name + ']');
      const submit = () => page.locator('.auth-submit').click();
      const click = name => page.getByRole('button', { name, exact: true }).click();
      if (flow === 'login') await signIn(page);
      else {
        if (flow === 'reset') {
          await click('忘记密码？');
          await page.waitForURL(origin + '/forgot-password' + query);
          await input('identifier').fill('missing@example.test');
          await input('password').fill('fixture-password');
          await input('confirm').fill('fixture-password');
          await input('code').fill('012345');
          await submit();
          await click('去注册');
          await page.waitForURL(origin + '/register' + query);
        } else await click('注册');
        await input('identifier').fill('register@example.test');
        await page.locator('.auth-checkbox').click();
        await submit();
        await input('code').fill('012345');
        await submit();
        await input('password').fill('fixture-password');
        await input('confirm').fill('fixture-password');
        await submit();
      }
      await page.waitForURL(origin + '/bind');
      assert.equal(await page.locator('.bind-page input').inputValue(), flow === 'login' ? '123456' : id);
      if (flow === 'login') {
        for (const invalid of ['code=bad', 'code=123456&code=654321', 'device_id=sn_' + id, 'code=bad&scan_device_id=DEV_001', 'code=%31%32%33%34%35%36']) {
          await page.goto(origin + '/bind?' + invalid + '#code=123456');
          await page.waitForURL(origin + '/bind');
          assert.equal(await page.locator('.bind-code-field input').inputValue(), '');
        }
        await page.goto(origin + '/bind?scan_device_id=dev_001');
        await page.waitForURL(origin + '/bind');
        assert.equal(await page.locator('.bind-page input').inputValue(), 'DEV_001');
      }
    } finally { await page.close(); }
  }
  for (const next of ['//evil.example', '/\\evil.example', '/login', '/bind?code=123456\n']) {
    const page = await browser.newPage({ locale: 'zh-CN' });
    try {
      await page.goto(origin + '/login?' + new URLSearchParams({ next }));
      await signIn(page);
      await page.waitForURL(origin + '/devices');
    } finally { await page.close(); }
  }
  assert.deepEqual(submissions, []);
  console.log('H5 bind entry passed login, registration, reset, storage failures and manual confirmation checks');
}

async function verifyShareEntry(browser) {
  const submissions = [];
  const invitation = 'A'.repeat(43);
  const claims = [];
  let claimResponse = { status: 200, json: { code: 200, data: { share_id: 'example' } } };
  let pendingClaim;
  const server = http.createServer(async (request, response) => {
    try {
      const url = new URL(request.url, 'http://localhost');
      const { pathname } = url;
      response.setHeader('Referrer-Policy', 'no-referrer');
      assert.ok(!request.url.includes(invitation), 'share credentials must stay out of request URLs');
      if (pathname === '/bind/qr/open') {
        if (request.method === 'HEAD') return response.writeHead(204, { 'X-ThingConnect-Bind-QR': '1' }).end();
        const query = ['?code=123456', '?device_id=TIRZ00000001'].includes(url.search) ? url.search : '';
        return response.writeHead(302, { Location: '/bind' + query }).end();
      }
      if (pathname.startsWith('/v1/user/device/bind')) submissions.push(pathname);
      if (pathname === '/device-share/qr/open') {
        if (request.method === 'HEAD') return response.writeHead(204, { 'X-ThingConnect-Share-QR': '1' }).end();
        return response.writeHead(302, { Location: '/device-share' }).end();
      }
      const reply = (data, status = 200) =>
        response.writeHead(status, { 'Content-Type': 'application/json' }).end(JSON.stringify(data));
      if (pathname === '/v1/user/device/shares/claim') {
        assert.equal(request.method, 'POST');
        assert.equal(request.headers.referer, undefined);
        let body = '';
        for await (const chunk of request) body += chunk;
        claims.push([request.headers.authorization, JSON.parse(body).token]);
        if (pendingClaim) await pendingClaim;
        if (request.headers.authorization === 'Bearer expired') return reply({ code: 401, msg: '请重新登录' }, 401);
        return reply(claimResponse.json, claimResponse.status);
      }
      const ok = data => reply({ code: 200, data });
      if (pathname === '/v1/config/captcha') return ok({ enabled: false });
      if (pathname === '/v1/user/password-reset') return reply({ code: 4092 }, 404);
      if (pathname === '/v1/user/login') return ok({ token: 'signed-in' });
      if (pathname === '/v1/user/register/verify-code') return ok({ registration_token: 'registration-grant' });
      if (pathname === '/v1/user/register') return ok({ token: 'registered' });
      if (pathname.startsWith('/v1/')) return ok([]);
      if (pathname.startsWith('/static/')) {
        const base = pathname.startsWith('/static/console/') ? build : path.join(root, 'thing-connect-client/src/assets/web');
        const asset = path.join(base, pathname.slice(base === build ? '/static/console/'.length : '/static/'.length));
        const types = { '.js': 'text/javascript', '.css': 'text/css', '.svg': 'image/svg+xml' };
        if (!fs.existsSync(asset)) return response.writeHead(404).end();
        return response.writeHead(200, { 'Content-Type': types[path.extname(asset)] || 'application/octet-stream' }).end(fs.readFileSync(asset));
      }
      return response.writeHead(200, { 'Content-Type': 'text/html' }).end(fs.readFileSync(path.join(build, 'index.html')));
    } catch (error) {
      response.writeHead(500).end();
      process.stderr.write(String(error) + '\n');
    }
  });
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
  const origin = 'http://127.0.0.1:' + server.address().port;
  const newLink = origin + '/device-share/qr/open#' + invitation;
  const oldLink = origin + '/device-share#' + invitation;
  const page = await browser.newPage({ locale: 'zh-CN' });
  async function waitForLogin(page) {
    await page.waitForURL(url => url.pathname === '/login');
    assert.ok(!page.url().includes(invitation));
  }
  async function signIn(page) {
    await page.locator('input[name=identifier]').fill('guest@example.test');
    await page.locator('input[name=password]').fill('fixture-password');
    await page.locator('.auth-checkbox').click();
    await page.locator('.auth-submit').click();
  }
  try {
    await verifyBindEntry(browser, origin, signIn, submissions);
    assert.equal((await page.request.head(newLink)).status(), 204);
    assert.equal(claims.length, 0);
    await page.goto(newLink);
    await waitForLogin(page);
    assert.equal(claims.length, 0);
    assert.ok(!page.url().includes(invitation));
    await page.reload();
    await signIn(page);
    await page.waitForURL('**/devices');
    assert.deepEqual(claims, [['Bearer signed-in', invitation]]);

    await page.goto(oldLink);
    await page.waitForURL('**/devices');
    assert.deepEqual(claims.at(-1), ['Bearer signed-in', invitation]);

    await page.evaluate(() => localStorage.removeItem('token'));
    await page.goto(newLink);
    await waitForLogin(page);
    await page.getByRole('button', { name: '注册', exact: true }).click();
    await page.locator('input[name=identifier]').fill('new-guest@example.test');
    await page.locator('.auth-checkbox').click();
    await page.locator('.auth-submit').click();
    await page.locator('input[name=code]').fill('012345');
    await page.locator('.auth-submit').click();
    await page.locator('input[name=password]').fill('fixture-password');
    await page.locator('input[name=confirm]').fill('fixture-password');
    await page.locator('.auth-submit').click();
    await page.waitForURL('**/devices');
    assert.deepEqual(claims.at(-1), ['Bearer registered', invitation]);

    let finishClaim;
    pendingClaim = new Promise(resolve => { finishClaim = resolve; });
    const sent = page.waitForRequest('**/v1/user/device/shares/claim');
    await page.goto(newLink);
    await sent;
    await page.evaluate(() => localStorage.setItem('token', 'different-account'));
    finishClaim();
    pendingClaim = null;
    await page.locator('.share-claim-card').getByText(/账号已切换/).waitFor();
    assert.equal(claims.length, 4);
    assert.deepEqual(claims.at(-1), ['Bearer registered', invitation]);
    await page.reload();
    await page.getByText('分享二维码无效，请重新扫码').waitFor();
    assert.equal(claims.length, 4);

    await page.addInitScript(() => {
      if (location.pathname === '/login' && sessionStorage.getItem('fixture-authenticated-elsewhere')) {
        sessionStorage.removeItem('fixture-authenticated-elsewhere');
        localStorage.setItem('token', 'connected-from-another-tab');
      }
    });
    await page.evaluate(() => {
      localStorage.removeItem('token');
      sessionStorage.setItem('fixture-authenticated-elsewhere', '1');
    });
    await page.goto(newLink);
    await page.waitForURL('**/devices');
    assert.equal(claims.length, 5);
    assert.deepEqual(claims.at(-1), ['Bearer connected-from-another-tab', invitation]);

    claimResponse = { status: 404, json: { code: 40401, msg: '邀请已失效' } };
    await page.addInitScript(() => {
      if (location.pathname === '/device-share') Object.defineProperty(document, 'prerendering', { value: true, configurable: true });
    });
    await page.goto(origin + '/devices');
    await page.goto(oldLink);
    await page.locator('.share-claim-card').waitFor();
    assert.equal(claims.length, 5);
    await page.evaluate(() => {
      Object.defineProperty(document, 'prerendering', { value: false });
      document.dispatchEvent(new Event('prerenderingchange'));
    });
    await page.getByText('二维码已过期、被领取或取消，请向设备主人索取新码。').waitFor();
    assert.equal(claims.length, 6);
    assert.deepEqual(claims.at(-1), ['Bearer connected-from-another-tab', invitation]);
    assert.equal(new URL(page.url()).hash, '');
    claimResponse = { status: 200, json: { code: 200, data: { share_id: 'example' } } };

    for (const { session, storage } of [
      { session: 'expired', storage: 'normal' },
      { session: '', storage: 'write' },
      { session: 'expired', storage: 'write' },
      { session: '', storage: 'read-after-navigation' },
    ]) {
      const auth = await browser.newPage({ locale: 'zh-CN' });
      try {
        await auth.addInitScript(({ session, storage }) => {
          if (session && !localStorage.getItem('token') && location.pathname === '/device-share' && location.hash) {
            localStorage.setItem('token', session);
          }
          if (storage === 'write') {
            const save = Storage.prototype.setItem;
            Storage.prototype.setItem = function (key, value) {
              if (this === sessionStorage && key === 'console.return-page') throw new DOMException('Storage full', 'QuotaExceededError');
              return save.call(this, key, value);
            };
          }
          if (storage === 'read-after-navigation' && location.pathname === '/login') {
            const read = Storage.prototype.getItem;
            Storage.prototype.getItem = function (key) {
              if (this === sessionStorage && key === 'console.return-page') throw new DOMException('Storage unavailable', 'SecurityError');
              return read.call(this, key);
            };
          }
        }, { session, storage });
        const firstClaim = claims.length;
        await auth.goto(newLink);
        await waitForLogin(auth);
        assert.equal(new URL(auth.url()).searchParams.get('expired'), session ? '1' : null);
        await signIn(auth);
        if (storage === 'normal') {
          await auth.waitForURL('**/devices');
          assert.deepEqual(claims.slice(firstClaim), [['Bearer expired', invitation], ['Bearer signed-in', invitation]]);
        } else {
          await auth.getByText('请重新扫描分享二维码领取设备。').waitFor();
          assert.deepEqual(claims.slice(firstClaim), session ? [['Bearer expired', invitation]] : []);
          assert.ok(!auth.url().includes(invitation));
          await auth.goto(oldLink);
          await auth.waitForURL('**/devices');
          assert.deepEqual(claims.at(-1), ['Bearer signed-in', invitation]);
        }
      } finally { await auth.close(); }
    }
    console.log('H5 share entry: both QR routes, login, registration, expired JWT, storage write/read failure and rescan, account switch, prerender and expired invite');
  } finally { await page.close(); server.close(); }
}

async function verifySummaryFallback(browser) {
  const devices = Array.from({ length: 51 }, (_, i) => ({ ...device, device_id: 'dev' + i, device_name: '设备' + i }));
  for (const domain of ['recognition', 'ai']) {
    for (const contentType of ['text/html', 'application/json', 'text/plain; charset=utf-8']) {
      const page = await browser.newPage();
      const calls = [];
      const legacy = contentType.startsWith('text/plain');
      try {
        await page.addInitScript(() => localStorage.setItem('token', 'fixture'));
        await page.route('**/*', async route => {
          const url = new URL(route.request().url()), p = url.pathname;
          if (url.origin !== site) return route.abort();
          if (p.startsWith('/static/console/')) return route.fulfill({ path: path.join(build, p.slice('/static/console/'.length)) });
          if (p === '/v1/config/language.js') return route.fulfill({ contentType: 'text/javascript', body:
            'window.WebLanguageConfig={default:"zh-CN",allow_switch:true};' + fs.readFileSync(path.join(root, 'thing-connect/internal/webui/runtime.js'), 'utf8') });
          if (!p.startsWith('/v1/')) return route.fulfill({ path: path.join(build, 'index.html') });
          if (!p.startsWith('/v1/config/')) calls.push(p);
          let data = { links: [] };
          if (p === '/v1/user/device/list') data = devices;
          if (p === '/v1/user/device/shares') data = [];
          if (p.endsWith('/summaries')) {
            if (p.startsWith('/v1/' + domain + '/')) return route.fulfill({ status: 404, contentType, body: '404 page not found' });
            data = route.request().postDataJSON().devices.map(({ device_id }) =>
              p.includes('/ai/') ? { device_id, role_name: '角色' } : { device_id, enabled: true });
          } else if (p.endsWith('/config')) data = { policy: { enabled: true } };
          else if (p.endsWith('/role')) data = { role_id: '', default_role_id: '' };
          return route.fulfill({ json: { code: 200, data } });
        });
        await page.goto(site + '/devices');
        await page.waitForLoadState('networkidle');
        const single = calls.filter(p => p.endsWith('/config') || p.endsWith('/role'));
        console.log(domain, contentType, calls.length, single.length);
        assert.equal(await page.locator('.device-name').count(), 51);
        assert.equal(single.length, legacy ? 51 : 0);
        assert.equal(calls.length, legacy ? 56 : 6);
        assert.equal(await page.locator('.device-status-dot.unknown').count(), legacy ? 0 : 51);
        assert.equal(await page.locator('.device-status-dot.on').count(), legacy && domain === 'recognition' ? 153 : 102);
      } finally { await page.close(); }
    }
  }
}

(async () => {
  const browser = await chromium.launch({ executablePath: process.env.PLAYWRIGHT_CHROMIUM || undefined, args: ['--no-sandbox'] });
  try {
    if (!process.env.SHARE_ONLY && !process.env.AUTH_ONLY) {
      await verify(browser, 320, 'auth');
      await verify(browser, 320, 'records');
      for (const lang of ['zh-CN', 'en']) await verify(browser, 320, 'scale-' + lang);
      await verifySummaryFallback(browser);
    }
    if (process.env.SHARE_ONLY !== '1') for (const width of widths) await verify(browser, width);
    if (process.env.AUTH_ONLY !== '1') await verifyShareEntry(browser);
    if (process.env.AUTH_ONLY === '1') console.log('H5 auth: email registration and login, phone code and registration, password login, SMS reset, old password rejected, new password accepted');
  } finally { await browser.close(); }
})().catch(error => { console.error(error); process.exitCode = 1; });
