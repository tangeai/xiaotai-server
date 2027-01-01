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
  const expected404 = [],
    native404 = [];
  const optional = (url) =>
    url === base + '/admin/geo/china.json' || url === base + '/admin/geo/meta.json';
  page.on('console', (m) => {
    if (m.type() !== 'error') return;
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
    if (r.status() === 404 && optional(r.url())) expected404.push(r.url());
    else if (r.status() >= 400) errors.push(r.url());
  });
  page.on('requestfailed', (r) => errors.push(r.url()));
  page.on('request', (r) => {
    if (!r.url().startsWith(base)) errors.push(r.url());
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
      const original = CanvasRenderingContext2D.prototype.fillText;
      CanvasRenderingContext2D.prototype.fillText = function (text, ...args) {
        if (this.canvas.closest('[aria-label="省份热力与重点城市"]')) window.drawn.add(text);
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
    assert.equal(await page.locator('.ov-usage button').count(), 5);
    assert.ok((await page.locator('.ov canvas').count()) >= 3);
    assert.equal(await page.getByText('最近管理操作').count(), 0);
    assert.match(geo().at(-1), /scope=all/);
    const fallback = page.getByText(/admin-server\/geo\/china.json/);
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
    for (const next of ['invalid', 'partial', 'no-meta', 'ready']) {
      mode = next;
      await Promise.all([
        page.waitForResponse((r) => r.url() === base + '/admin/geo/china.json'),
        refresh.click(),
      ]);
      await refresh.evaluate((el) => el.blur());
      await page.waitForFunction(() => !document.querySelector('[aria-label="刷新"]').disabled);
      if (next === 'invalid' || next === 'partial') await fallback.waitFor();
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
    for (const name of ['AI对讲', 'VOIP功能', 'AI识别', '设备互呼', '多人对讲']) {
      const button = page.locator('.ov-usage button').filter({ hasText: name });
      await button.click();
      await page.locator('[aria-label="' + name + '周柱图"] canvas').waitFor();
      await button.click();
      await page.locator('[aria-label="五项周趋势"] canvas').waitFor();
    }
    await click('周明细表');
    await page.locator('.ov-usage + .ov-scroll table').waitFor();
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
    for (const row of rows) assert.equal(row.length, 13);
    assert.equal(
      rows[0].join(','),
      '自然周,开始日期,结束日期,新增用户量,当周新增绑定,当周解绑,累计绑定设备量,AI对讲(次),VOIP功能(次),AI识别(次),设备互呼(次),多人对讲(房),开发板型号分布',
    );
    assert.ok(rows[1][12].startsWith('\'=TEST,"引号"\n换行'));
    await page.getByRole('button', { name: /重\s*置/ }).click();
    await ready();
    await page.getByText(/运维监控与最近操作/).click();
    await page.getByText('最近管理操作').waitFor();
    await page.getByText('node-01-service').first().click();
    await page.getByText('程序版本').first().waitFor();
    await shot('operations');
    await page.getByText(/运维监控与最近操作/).click();
    await page.route('**/v1/admin/overview/**', async (route) => {
      const kind = new URL(route.request().url()).pathname.split('/').pop();
      const data = structuredClone(fixture[kind]);
      if (kind === 'summary') {
        data.online_known = false;
        data.weekly_net = -3;
      }
      if (kind === 'weekly') {
        data.weeks = [];
        data.usage_since = null;
      }
      if (kind === 'geo')
        for (const d of Object.values(data)) {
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
      await route.fulfill({ json: { code: 200, msg: 'ok', data } });
    });
    const before = requests.length;
    await page.getByRole('button', { name: '刷新', exact: true }).click();
    await ready();
    assert.equal(requests.slice(before).filter((x) => x.includes('refresh=1')).length, 3);
    await page.getByText('在线状态同步中').waitFor();
    await page.getByText(/未配置可用 IP 库/).waitFor();
    await page.getByText(/暂无计数记录/).waitFor();
    assert.equal(await page.locator('.ov-metrics section:last-child em').count(), 0);
    await page.locator('.ov-negative').filter({ hasText: '本周净增 -3' }).waitFor();
    await shot('fallback');
    console.log(
      'Expected missing resources',
      expected404,
      'Chromium native HTTP diagnostics',
      native404,
    );
    assert.deepEqual(expected404, [base + '/admin/geo/china.json', base + '/admin/geo/meta.json']);
    assert.deepEqual(errors, []);
    console.log('PASS overview interactions, CSP, CSV, fallback, desktop/mobile', geo());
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
