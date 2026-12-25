const { chromium } = require('playwright');
const assert = require('node:assert/strict');
const path = require('node:path');
const fs = require('node:fs');
const root = path.resolve(__dirname, '../dist/h5');
const rounds = Number(process.env.ROUNDS || 5);
const delay = 25;
const p95 = (values) => values.sort((a, b) => a - b)[Math.ceil(0.95 * values.length) - 1];

async function sample(browser, n, guests, distinct) {
  const devices = Array.from({ length: n }, (_, i) => ({
    device_id: 'dev' + i,
    device_name: '设备' + i,
    status: 1,
    online: true,
    ...(i >= n - guests ? { share_id: String(i + 1) } : {}),
  }));
  const page = await browser.newPage();
  const calls = [];
  page.on('pageerror', console.error);
  const role = (id) => (distinct ? 'R' + id : 'default');
  await page.addInitScript((token) => localStorage.setItem('token', token), process.env.DASHBOARD_TOKEN);
  await page.route('**/*', async (route) => {
    const url = new URL(route.request().url()),
      p = url.pathname;
    if (url.hostname !== 'console.test') return route.abort();
    if (p === '/v1/config/language.js')
      return route.fulfill({
        contentType: 'text/javascript',
        body:
          'window.WebLanguageConfig={default:"zh-CN",allow_switch:true};' +
          fs.readFileSync(path.join(__dirname, '../../thing-connect/internal/webui/runtime.js'), 'utf8'),
      });
    if (p.startsWith('/v1/config/')) return route.fulfill({ json: { code: 200, data: { links: [] } } });
    if (!p.startsWith('/v1/')) {
      const file = path.join(root, p.replace('/static/console/', '/'));
      return route.fulfill({
        path: fs.existsSync(file) && fs.statSync(file).isFile() ? file : path.join(root, 'index.html'),
      });
    }
    calls.push(p);
    const server = p === '/v1/user/device/list' ? process.env.LIST_URL : process.env.CARD_URL;
    await new Promise((resolve) => setTimeout(resolve, delay));
    const response = await route.fetch({ url: server + p, maxRedirects: 0 });
    return route.fulfill({ response });
  });
  try {
    await page.goto('http://console.test/devices', { waitUntil: 'commit' });
    const result = await page.evaluate(async (n) => {
      let list;
      while (performance.now() < 8000) {
        await new Promise(requestAnimationFrame);
        const cards = [...document.querySelectorAll('.card')].filter((c) => c.querySelector('.device-name'));
        if (cards.length !== n) continue;
        list ??= Math.round(performance.now());
        if (
          cards.every(
            (c) => c.querySelector('.dashboard-role-name') && c.querySelectorAll('.device-status-dot.on').length === 3,
          )
        )
          return {
            list,
            full: Math.round(performance.now()),
            rows: cards.map((c) => [
              c.querySelector('.device-name').textContent,
              c.querySelector('.dashboard-role-name').textContent,
              c.classList.contains('device-share-card'),
            ]),
          };
      }
      throw Error(document.body.innerText.slice(0, 400));
    }, n);
    assert.deepEqual(
      result.rows.sort(),
      devices.map((d) => [d.device_name, '角色：' + role(d.device_id), !!d.share_id]).sort(),
    );
    return { ...result, count: calls.length };
  } catch (e) {
    console.error(calls);
    throw e;
  } finally {
    await page.close();
  }
}
(async () => {
  assert.ok(Number.isInteger(rounds) && rounds > 0);
  for (const origin of [process.env.LIST_URL, process.env.CARD_URL]) {
    assert.match(origin, /^http:\/\/127\.0\.0\.1:\d+$/);
  }
  const browser = await chromium.launch();
  try {
    const n = Number(process.argv[2]),
      s = Number(process.argv[3]),
      distinct = process.argv[4] === 'true';
    const samples = [];
    for (let i = 0; i < rounds; i++) samples.push(await sample(browser, n, s, distinct));
    const expected = process.env.DASHBOARD_BASELINE ? 2 + 2 * n + (distinct ? n - s : Number(n > s)) : 4;
    assert.ok(
      samples.every((sample) => sample.count === expected),
      'unexpected business request count',
    );
    console.log(
      n,
      s,
      distinct,
      rounds,
      [...new Set(samples.map((x) => x.count))],
      p95(samples.map((x) => x.list)),
      p95(samples.map((x) => x.full)),
    );
  } finally {
    await browser.close();
  }
})();
