const { chromium } = require('../../../../thing-connect-client/node_modules/playwright');
const assert = require('node:assert/strict'),
  fs = require('node:fs'),
  path = require('node:path'),
  http = require('node:http');
const installFixture = require('./page-fixture.cjs');
const fixture = require('./overview-fixture.cjs');
const output = path.resolve(__dirname, '../../../../output/playwright/', 'admin-overview');
fs.mkdirSync(output, { recursive: true });
const atlas = require('./abstract-geo.cjs')();
const cityPoints = Object.values(require('../src/pages/overview/cities.json')).flatMap(Object.keys);
assert.equal(cityPoints.length, 348);
let mode = 'missing';
const server = http.createServer((req, res) => {
  const url = new URL(req.url, 'http://localhost');
  if (url.pathname.startsWith('/admin/geo/')) {
    const meta = url.pathname === '/admin/geo/meta.json';
    if (
      req.method !== 'GET' ||
      (!meta && url.pathname !== '/admin/geo/china.json') ||
      mode === 'missing' ||
      (meta && mode === 'no-meta')
    )
      return res.writeHead(404).end();
    res.setHeader('Content-Type', 'application/json; charset=utf-8');
    res.setHeader('Cache-Control', 'no-cache');
    if (meta)
      return res.end(
        JSON.stringify({ source: '原创合成矩形 <测试>', approval: '仅验证元数据展示' }),
      );
    if (mode === 'city' || mode === 'oversize') {
      const text = JSON.stringify(require('./abstract-geo.cjs').city());
      const bytes = 20 * 1024 * 1024 + Number(mode === 'oversize');
      res.setHeader('Content-Encoding', 'gzip');
      return res.end(
        require('node:zlib').gzipSync(text + ' '.repeat(bytes - Buffer.byteLength(text))),
      );
    }
    if (mode === 'invalid') return res.end('{');
    return res.end(
      JSON.stringify(mode === 'partial' ? { ...atlas, features: atlas.features.slice(1) } : atlas),
    );
  }
  const name = url.pathname.startsWith('/admin/assets/') ? url.pathname.slice(7) : 'index.html';
  const file = path.resolve(path.join(__dirname, '../dist'), name);
  if (!fs.existsSync(file)) {
    res.writeHead(404).end();
    return;
  }
  res.setHeader(
    'Content-Security-Policy',
    "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; connect-src 'self'; img-src 'self' data:; object-src 'none'",
  );
  res.setHeader(
    'Content-Type',
    name.endsWith('.js')
      ? 'text/javascript'
      : name.endsWith('.css')
        ? 'text/css'
        : name.endsWith('.png')
          ? 'image/png'
          : 'text/html',
  );
  res.end(fs.readFileSync(file));
});
function parse(text) {
  const rows = [];
  let row = [],
    cell = '',
    quoted = false;
  for (let i = 0; i < text.length; i++) {
    const ch = text[i];
    if (ch === '"') {
      if (quoted && text[i + 1] === '"') {
        cell += '"';
        i++;
      } else quoted = !quoted;
    } else if (!quoted && ch === ',') {
      row.push(cell);
      cell = '';
    } else if (!quoted && ch === '\r') {
      assert.equal(text[++i], '\n');
      rows.push([...row, cell]);
      row = [];
      cell = '';
    } else cell += ch;
  }
  assert.equal(quoted, false);
  return [...rows, [...row, cell]];
}
(async () => {
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  const base = 'http://127.0.0.1:' + server.address().port;
  const browser = await chromium.launch({ headless: true, args: ['--no-sandbox'] });
  const page = await browser.newPage({ viewport: { width: 1440, height: 960 } });
  page.setDefaultTimeout(8000);
  const errors = [],
    requests = [];
  let limiting = false;
  const expected404 = [],
    native404 = [];
  const optional = (url) =>
    url === base + '/admin/geo/china.json' || url === base + '/admin/geo/meta.json';
  page.on('console', (m) => {
    if (m.type() !== 'error') return;
    if (limiting && m.location().url.includes('/overview/') && m.text().includes('429')) return;
    if (
      optional(m.location().url) &&
      m.text().startsWith('Failed to load resource:') &&
      m.text().includes('404')
    )
      native404.push(m.location().url);
    else errors.push(m.text());
  });
  page.on('pageerror', (e) => errors.push(e.message));
  page.on('response', (r) => {
    if (limiting && r.status() === 429 && r.url().includes('/overview/')) return;
    if (r.status() === 404 && optional(r.url())) expected404.push(r.url());
    else if (r.status() >= 400) errors.push(r.url());
  });
  const oversizeRequests = new Set();
  const cancellations = [];
  page.on('requestfailed', (r) => {
    const reason = r.failure()?.errorText;
    if (oversizeRequests.has(r) && reason === 'net::ERR_ABORTED') cancellations.push(reason);
    else errors.push([r.url(), reason]);
  });
  page.on('request', (r) => {
    if (!r.url().startsWith(base)) errors.push(r.url());
    if (mode === 'oversize' && r.url() === base + '/admin/geo/china.json') oversizeRequests.add(r);
    requests.push(r.url());
  });
  const click = (t) => page.getByText(t, { exact: true }).first().click();
  const shot = (name) =>
    page.screenshot({
      path: path.join(output, name + '.png'),
      fullPage: true,
      animations: 'disabled',
    });
  const ready = () => page.waitForLoadState('networkidle');
  const geo = () => requests.filter((r) => r.includes('/overview/geo'));
  async function checkWidth() {
    const bad = await page.evaluate(() =>
      [
        ...document.querySelectorAll(
          '.ov, .ov-panel, .ov-panel header, .ov-line, .ov .ant-btn, .ov .ant-segmented-item-label, .ov-part, .ov .ant-page-header-heading, .ov .ant-picker',
        ),
      ]
        .filter((n) => n.clientWidth && n.scrollWidth > n.clientWidth + 2)
        .map((n) => [n.className, n.clientWidth, n.scrollWidth, n.innerText.slice(0, 60)]),
    );
    assert.deepEqual(bad, []);
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  }
  try {
    await page.clock.setFixedTime(new Date('2027-01-31T08:15:00Z'));
    await page.addInitScript(() => {
      window.drawn = new Set();
      window.trend = new Set();
      const clear = CanvasRenderingContext2D.prototype.clearRect;
      CanvasRenderingContext2D.prototype.clearRect = function (...args) {
        if (window.shenzhenLayer === this.canvas) window.shenzhenLayer = null;
        return clear.apply(this, args);
      };
      const original = CanvasRenderingContext2D.prototype.fillText;
      CanvasRenderingContext2D.prototype.fillText = function (text, ...args) {
        if (this.canvas.closest('[aria-label$="热力与重点城市"]')) window.drawn.add(text);
        if (this.canvas.closest('[aria-label$="热力与重点城市"]') && text === '深圳市')
          window.shenzhenLayer = this.canvas;
        if (this.canvas.closest('[aria-label="功能使用设备周趋势"]')) window.trend.add(text);
        return original.call(this, text, ...args);
      };
    });
    await installFixture(page);
    await page.goto(base + '/admin/users');
    await ready();
    assert.ok(!requests.some((x) => x.includes('/echarts-')));
    await page.goto(base + '/admin/overview');
    await ready();
    assert.equal(await page.locator('.ov-metrics section').count(), 3);
    const cards = page.locator('.ov-usage button strong');
    assert.deepEqual(await cards.allTextContents(), [
      '520',
      '250',
      '920',
      '280',
      '230',
      '310',
      '0',
    ]);
    const activity = page.locator('.ov-activity strong');
    assert.deepEqual(await activity.allTextContents(), [
      '3,123',
      '7,123',
      '2,345',
      '5,678',
      '1,234',
      '4,321',
    ]);
    await page.getByText('有效共享关系 387').waitFor();
    await page.getByText(/AI识别覆盖全历史/).waitFor();
    await page.getByText(/自 2027-01-04 起统计，启用前未知/).waitFor();
    assert.ok((await page.locator('.ov canvas').count()) >= 3);
    assert.equal(await page.getByText('最近管理操作').count(), 0);
    assert.match(geo().at(-1), /scope=all/);
    assert.ok(requests.some((url) => url.endsWith('/services/status?include_metrics=0')));
    const fallback = page.getByText(/未检测到可用底图/);
    await fallback.waitFor();
    assert.deepEqual(expected404, [base + '/admin/geo/china.json']);
    const search = page.getByPlaceholder('搜索城市或省份');
    await search.fill('深圳');
    await page.getByRole('button', { name: /深圳市/ }).click();
    await page
      .getByText(/设备\/用户 0.50/)
      .first()
      .waitFor();
    await page.getByText('港澳台 240').waitFor();
    await shot('missing');
    await search.fill('');
    const refresh = page.getByRole('button', { name: '刷新', exact: true });
    for (const next of ['invalid', 'partial', 'oversize', 'no-meta', 'ready']) {
      mode = next;
      fixture.geo.external_data.geo.available = true;
      await Promise.all([
        page.waitForResponse((r) => r.url() === base + '/admin/geo/china.json'),
        refresh.click(),
      ]);
      await refresh.evaluate((el) => el.blur());
      await page.waitForFunction(() => !document.querySelector('[aria-label="刷新"]').disabled);
      if (next === 'invalid' || next === 'partial' || next === 'oversize')
        await page.getByText(/底图格式无效或加载失败/).waitFor();
      else {
        await page.locator('.ov-geo canvas').first().waitFor();
        assert.equal(await page.locator('.ov-geo small').count(), next === 'ready' ? 1 : 0);
      }
    }
    await page.getByText('原创合成矩形 <测试> · 仅验证元数据展示', { exact: true }).waitFor();
    assert.deepEqual(expected404, [base + '/admin/geo/china.json', base + '/admin/geo/meta.json']);
    const calls = requests.filter(optional).length;
    await Promise.all([
      page.waitForResponse((r) =>
        r.url().includes('/overview/weekly?start_date=2027-01-01&end_date=2027-01-31'),
      ),
      click('本月'),
    ]);
    await page.locator('.ov-usage button').first().waitFor();
    await page.locator('.ov-geo canvas').first().waitFor();
    await page.waitForFunction(() => !document.querySelector('[aria-label="刷新"]').disabled);
    await ready();
    await page.getByText('2027-01-01 至 2027-01-31', { exact: true }).first().waitFor();
    await page.locator('.ov-scroll tbody tr').first().waitFor();
    await shot('desktop');
    await checkWidth();
    await page.setViewportSize({ width: 390, height: 844 });
    await ready();
    await page.waitForFunction(
      () =>
        document.documentElement.scrollWidth === 390 &&
        [...document.querySelectorAll('.ov canvas')].every((c) => c.clientWidth <= 390),
    );
    await shot('mobile');
    await checkWidth();
    await page.setViewportSize({ width: 1440, height: 960 });
    await page.waitForFunction(() => document.querySelector('.ov-metrics').clientWidth > 900);
    await click('开发板放量');
    await page.locator('[aria-label="开发板放量"] canvas').waitFor();
    await page
      .getByRole('button', { name: /展开全部/ })
      .first()
      .click();
    await page.getByText('未上报', { exact: true }).first().waitFor();
    await click('用户与绑定增长');
    fixture.weekly.features.unshift({
      ...fixture.weekly.features[0],
      key: 'custom_feature',
      label: '自定义测试',
      since: '2027-01-11',
    });
    fixture.weekly.device_usage_totals.custom_feature = 9;
    fixture.weekly.weeks.forEach((w, i) => {
      w.device_usage.custom_feature = [null, null, 0, 7, 6][i];
    });
    await click('本月');
    await page.locator('.ov-usage button').filter({ hasText: '自定义测试' }).waitFor();
    assert.equal(await cards.first().innerText(), '9');
    const trend = page.getByRole('img', { name: '功能使用设备周趋势' });
    await trend.hover({ position: { x: 110, y: 125 } });
    await page.waitForFunction(() => window.trend.has('—') && window.trend.has('自定义测试(台)'));
    for (const { label: name } of fixture.weekly.features) {
      const button = page.locator('.ov-usage button').filter({ hasText: name });
      await button.click();
      await page.locator('[aria-label="' + name + '周柱图"] canvas').waitFor();
      await button.click();
      await page.locator('[aria-label="功能使用设备周趋势"] canvas').waitFor();
    }
    await click('周明细表');
    const details = page.locator('.ov-details');
    await details.locator('table').waitFor();
    assert.deepEqual(
      (await details.locator('th').allTextContents()).slice(3),
      fixture.weekly.features.map((f) => f.label + '(' + f.unit + ')'),
    );
    assert.deepEqual(
      (await details.locator('tbody tr').first().locator('td').allTextContents()).slice(1),
      ['—', '—', '—', '—', '—', '300', '—', '—', '—', '—'],
    );
    assert.deepEqual(
      (await details.locator('tbody tr').nth(2).locator('td').allTextContents()).slice(1, 5),
      ['6,400', '5,030', '0', '200'],
    );
    await shot('details');
    await page.setViewportSize({ width: 390, height: 844 });
    await page.waitForFunction(
      () =>
        document.querySelector('.ov').clientWidth > 300 &&
        [...document.querySelectorAll('.ov canvas')].every((c) => c.clientWidth <= 390),
    );
    await checkWidth();
    await shot('details-mobile');
    await page.setViewportSize({ width: 1440, height: 960 });
    await page.waitForFunction(() => document.querySelector('.ov-metrics').clientWidth > 900);
    await click('周趋势图');
    for (const name of ['芯片型号', '开发板占比', '固件版本']) {
      await click(name);
      await page.locator('[aria-label="' + name + '"] canvas').waitFor();
    }
    const count = geo().length;
    await click('设备城市分布');
    {
      const map = page.getByRole('img', { name: '省份热力与重点城市' });
      // First column in the synthetic 6-column grid, rows 4 and 3 from the bottom.
      const box = await map.boundingBox();
      for (const [offset, name, counts] of [
        [-28, '广东省', '用户 5200 · 设备 2600 · 设备/用户 0.50'],
        [28, '福建省', '用户 0 · 设备 0 · 设备/用户 —'],
      ]) {
        await page.evaluate(() => window.drawn.clear());
        await map.hover({ position: { x: box.width / 2 - 160, y: box.height / 2 + offset } });
        await page
          .waitForFunction(
            ([name, counts]) =>
              window.drawn.has(name) &&
              counts.split(' · ').every((value) => window.drawn.has(value)),
            [name, counts],
          )
          .catch(async (e) => {
            console.log(await page.evaluate(() => [...window.drawn]));
            throw e;
          });
      }
      await page.evaluate(() => window.drawn.clear());
    }
    await page.getByPlaceholder('搜索城市或省份').fill('深圳');
    await page.getByRole('button', { name: /深圳市/ }).click();
    await page
      .getByText(/用户 3600 · 设备 1800 · 设备\/用户 0.50/)
      .first()
      .waitFor();
    {
      await page.waitForFunction(() =>
        [...window.drawn].some((text) => text.includes('设备/用户 0.50')),
      );
      await page.locator('.ov-geo').screenshot({ path: path.join(output, 'abstract-canvas.png') });
    }
    await shot('city');
    await click('用户城市分布');
    assert.equal(geo().length, count);
    assert.equal(requests.filter(optional).length, calls);
    await click('联动所选时段');
    await ready();
    assert.match(geo().at(-1), /scope=range&start_date=/);
    for (const name of ['本月', '上月', '近 4 周', '近 8 周']) {
      await click(name);
      await ready();
    }
    const inputs = page.locator('.ov-filter .ant-picker input');
    await inputs.first().click();
    for (const day of ['2027-01-01', '2027-01-31'])
      await page
        .locator('.ant-picker-cell-in-view[title="' + day + '"]')
        .first()
        .click();
    await page.getByRole('button', { name: /查\s*询/ }).click();
    await ready();
    assert.match(geo().at(-1), /start_date=2027-01-01&end_date=2027-01-31/);
    await page.getByText('截断', { exact: true }).first().waitFor();
    const first = await page.locator('.ov-scroll tbody tr').first().innerText();
    assert.match(first, /2026-W53/);
    assert.match(first, /2027-01-01 至 2027-01-03/);
    const repeated = geo().length;
    await Promise.all([
      page.waitForResponse((r) => r.url().includes('/overview/geo') && r.status() === 200),
      page.getByRole('button', { name: /查\s*询/ }).click(),
    ]);
    await page.locator('.ov-scroll tbody tr').first().waitFor();
    assert.equal(geo().length, repeated + 1);
    const download = page.waitForEvent('download');
    await click('导出周报 CSV');
    const bytes = fs.readFileSync(await (await download).path());
    assert.deepEqual([...bytes.slice(0, 3)], [239, 187, 191]);
    const rows = parse(bytes.slice(3).toString());
    assert.equal(rows.length, 6);
    const header = [
      '自然周',
      '开始日期',
      '结束日期',
      '新增用户量',
      '当周新增绑定',
      '当周解绑',
      '累计绑定设备量',
      '活跃设备 WAU(台)',
      '活跃用户 WAU(人)',
      ...fixture.weekly.features.map((f) => f.label + '(' + f.unit + ')'),
      '开发板型号分布',
    ];
    for (const row of rows) assert.equal(row.length, header.length);
    assert.deepEqual(rows[0], header);
    assert.deepEqual(rows[1].slice(7, -1), ['—', '—', '—', '—', '—', '300', '—', '—', '—', '—']);
    assert.deepEqual(rows[3].slice(7, 11), ['6400', '5030', '0', '200']);
    assert.ok(rows[1].at(-1).startsWith('\'=TEST,"引号"\n换行'));
    await page.getByRole('button', { name: /重\s*置$/ }).click();
    await ready();
    await page.getByText(/运维监控与最近操作/).click();
    await page.getByText('最近管理操作').waitFor();
    await page.getByText('node-01-service').first().click();
    await page.getByText('程序版本').first().waitFor();
    await shot('operations');
    await page.getByText(/运维监控与最近操作/).click();
    mode = 'city';
    await refresh.click();
    const cityMap = page.getByRole('img', { name: '城市热力与重点城市' });
    await cityMap.waitFor();
    await ready();
    await cityMap.scrollIntoViewIfNeeded();
    const box = await cityMap.boundingBox();
    const scale = (0.96 * Math.min(box.width, box.height)) / 35;
    const position = (x, y) => ({
      x: box.width / 2 + (x - 113.5) * scale,
      y: box.height / 2 - ((y - 26.5) * scale) / 0.75,
    });
    // Inspect actual strokes on the rendered layers. Count distinct horizontal bands.
    async function pixels() {
      return cityMap.evaluate((el) => {
        const rows = new Set();
        let filled = 0;
        for (const canvas of el.querySelectorAll('canvas')) {
          const { width, height } = canvas;
          const rgba = canvas.getContext('2d').getImageData(0, 0, width, height).data;
          for (let i = 0; i < rgba.length; i += 4) {
            const [r, g, b, a] = [rgba[i], rgba[i + 1], rgba[i + 2], rgba[i + 3]];
            if (r === 105 && g === 83 && b === 142 && a > 240) rows.add(Math.floor(i / 4 / width));
            if (r === 66 && g === 136 && b === 235 && a > 240) filled++;
          }
        }
        return { bands: [...rows].filter((y) => !rows.has(y - 1)), filled };
      });
    }
    const baseline = await pixels();
    console.log('synthetic city map', baseline);
    assert.equal(baseline.bands.length, 2);
    assert.ok(baseline.filled > 50);
    await cityMap.hover({ position: position(96.8, 15.5) });
    await page.waitForFunction(() => window.shenzhenLayer?.isConnected);
    await page.evaluate(() => window.drawn.clear());
    await cityMap.hover({ position: position(111, 37) });
    await page.waitForFunction(() => !window.shenzhenLayer?.isConnected, undefined, {
      timeout: 4000,
    });
    for (const [x, y, name, u, d] of [
      [96.8, 15.5, '深圳市', 3600, 1800],
      [121.45806, 31.22222, '上海市', 2800, 1400],
    ]) {
      await page.evaluate(() => window.drawn.clear());
      await cityMap.hover({ position: position(x, y) });
      await page.waitForFunction(
        ([n, u, d]) =>
          [n, '用户 ' + u, '设备 ' + d, '设备/用户 0.50'].every((t) => window.drawn.has(t)),
        [name, u, d],
      );
    }
    await click('设备城市分布');
    await search.fill('深圳');
    await page.getByRole('button', { name: /深圳市/ }).click();
    await page.waitForFunction(() => window.drawn.has('深圳市'));
    await page.locator('.ov-geo').screenshot({ path: path.join(output, 'city-canvas.png') });
    await cityMap.scrollIntoViewIfNeeded();
    await cityMap.hover();
    await page.mouse.wheel(0, -120);
    await page.waitForTimeout(350);
    const zoomed = await pixels();
    assert.notDeepEqual(zoomed.bands, baseline.bands);
    const center = await cityMap.boundingBox();
    await page.mouse.down();
    await page.mouse.move(center.x + center.width / 2 + 35, center.y + center.height / 2 + 40, {
      steps: 8,
    });
    await page.mouse.up();
    await page.waitForTimeout(300);
    assert.notDeepEqual((await pixels()).bands, zoomed.bands);
    await click('重置视图');
    await cityMap.locator('canvas').first().waitFor();
    await page.waitForTimeout(350);
    assert.deepEqual((await pixels()).bands, baseline.bands);
    await page.setViewportSize({ width: 390, height: 844 });
    await page.waitForTimeout(400);
    await checkWidth();
    await page.locator('.ov-geo').screenshot({ path: path.join(output, 'city-mobile.png') });
    await page.setViewportSize({ width: 1440, height: 960 });
    await page.route('**/v1/admin/overview/**', async (route) => {
      const kind = new URL(route.request().url()).pathname.split('/').pop();
      const data = structuredClone(fixture[kind]);
      if (kind === 'summary') {
        data.online_known = false;
        data.weekly_net = -3;
        for (const key in data.activity) data.activity[key] = null;
      }
      if (kind === 'weekly') {
        data.weeks = [];
        data.device_usage_totals = { ai_talk: null, ai_recognition: 0 };
      }
      if (kind === 'geo')
        for (const key of ['users', 'devices']) {
          const d = data[key];
          d.provinces = [];
          d.cities = [];
          d.overseas = [];
          d.coverage = {
            domestic: 0,
            hmt: 0,
            overseas: 0,
            unknown_ip: d.total,
            ipdb_available: false,
          };
        }
      await route.fulfill({
        headers: { 'X-Overview-Cache': 'cooldown' },
        json: { code: 200, msg: 'ok', data },
      });
    });
    const before = requests.length;
    await page.getByRole('button', { name: '刷新', exact: true }).click();
    await ready();
    assert.equal(requests.slice(before).filter((x) => x.includes('refresh=1')).length, 3);
    await page.getByText('在线状态同步中').waitFor();
    await page.getByText(/未配置可用 IP 库/).waitFor();
    await page.getByText('暂无使用记录').waitFor();
    assert.deepEqual(await activity.allTextContents(), Array(6).fill('—'));
    assert.deepEqual(await cards.allTextContents(), ['—', '—', '—', '0', '—', '—', '—', '—']);
    assert.equal(await page.locator('.ov-metrics section:last-child em').count(), 0);
    await page.locator('.ov-negative').filter({ hasText: '本周净增 -3' }).waitFor();
    await shot('fallback');
    await refresh.click();
    await ready();
    assert.equal(await page.locator('.ov-metrics section').count(), 3);
    assert.equal(await page.getByText(/不可用，请刷新重试/).count(), 0);
    limiting = true;
    const limit = (route) =>
      route.fulfill({ status: 429, json: { code: 429, msg: '刷新过于频繁，请稍后重试' } });
    await page.route('**/v1/admin/overview/**', limit);
    await Promise.all([page.waitForResponse((r) => r.status() === 429), refresh.click()]);
    await ready();
    assert.equal(await page.locator('.ov-metrics section').count(), 3);
    assert.equal(await page.getByText(/不可用，请刷新重试/).count(), 0);
    assert.deepEqual(await activity.allTextContents(), Array(6).fill('—'));
    assert.deepEqual(await cards.allTextContents(), ['—', '—', '—', '0', '—', '—', '—', '—']);
    await page.getByText(/未配置可用 IP 库/).waitFor();
    await page.unroute('**/v1/admin/overview/**', limit);
    limiting = false;
    const alerts = page.locator('.admin-error-feedback .ant-alert');
    await alerts.first().waitFor();
    while (await alerts.count()) {
      const last = alerts.last();
      const count = await alerts.count();
      await last.locator('.ant-alert-close-icon').click();
      await alerts.nth(count - 1).waitFor({ state: 'hidden' });
    }
    await refresh.click();
    await ready();
    assert.equal(await page.locator('.ov-metrics section').count(), 3);
    console.log(
      'Expected missing resources',
      expected404,
      'Chromium native HTTP diagnostics',
      native404,
    );
    assert.deepEqual(expected404, [base + '/admin/geo/china.json', base + '/admin/geo/meta.json']);
    console.log('Intentional reader cancellation beyond 20 MiB', cancellations);
    assert.equal(oversizeRequests.size, 1);
    assert.ok(cancellations.length <= 1);
    assert.deepEqual(errors, []);
    console.log(
      'PASS overview interactions, CSP, CSV, fallback, desktop/mobile',
      cityPoints.length,
      'city points, 7 + custom device features, DAU/WAU, cooldown, 429',
      geo(),
    );
  } catch (e) {
    console.log(
      errors,
      requests.slice(-8),
      await page
        .locator('.ov')
        .innerText({ timeout: 1000 })
        .catch(() => ''),
    );
    await shot('failure');
    throw e;
  } finally {
    await browser.close();
    server.close();
  }
})().catch((e) => {
  console.error(e);
  server.close();
  process.exitCode = 1;
});
