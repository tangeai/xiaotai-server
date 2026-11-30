// Run against the production bundle with synthetic Admin responses.
const { chromium } = require('../../../user-server/user-web/node_modules/playwright');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const http = require('node:http');
const path = require('node:path');
const fixture = require('./page-fixture.cjs');

const dist = path.join(__dirname, '../dist');
const server = http.createServer((req, res) => {
  const pathname = new URL(req.url, 'http://localhost').pathname;
  const file = pathname.startsWith('/admin/assets/') ? path.join(dist, pathname.slice(7)) : path.join(dist, 'index.html');
  res.setHeader('Content-Type', file.endsWith('.js') ? 'text/javascript' : file.endsWith('.css') ? 'text/css' : 'text/html');
  fs.createReadStream(file).on('error', () => res.writeHead(404).end()).pipe(res);
});

(async () => {
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
  const browser = await chromium.launch({headless:true, args:['--no-sandbox']});
  try {
    const page = await browser.newPage();
    await fixture(page, ['/ota']);
    for (const width of [1440, 390]) {
      await page.setViewportSize({width, height:900});
      await page.goto('http://127.0.0.1:'+server.address().port+'/admin/ota');
      await page.getByText('OTA-S3', {exact:true}).first().waitFor();
      await page.getByRole('button',{name:'新建固件'}).click();
      const dialog = page.getByRole('dialog');
      await dialog.getByText('HTTPS 下载地址',{exact:true}).waitFor();
      const bounds = await dialog.boundingBox();
      assert(bounds.width <= width);
      await dialog.getByRole('button',{name:/取\s*消/}).click();
      await page.getByRole('tab',{name:'设备状态'}).click();
      await page.getByText('OTA-DEVICE',{exact:true}).waitFor();
      await page.getByRole('button',{name:'通知检查更新'}).click();
      await dialog.getByLabel('操作理由').fill('灰度验收');
      await dialog.getByRole('button',{name:/确\s*认/}).click();
      await dialog.waitFor({state:'hidden'});
      assert(await page.evaluate(()=>window.__adminRequests.some(r=>r.path.endsWith('/OTA-DEVICE/notify-check')&&JSON.parse(r.body).reason==='灰度验收')));
    }
    await page.setViewportSize({width:1440,height:900});
    await page.getByRole('tab',{name:'固件管理'}).click();
    let fails=true;
    const queries=[];
    await page.route('**/v1/admin/ota/releases?**',async route=>{
      queries.push(new URL(route.request().url()).searchParams);
      if(fails) return route.fulfill({status:500,json:{code:50000,msg:'固件查询失败'}});
      return route.fallback();
    });
    await page.getByRole('tabpanel',{name:'固件管理'}).getByPlaceholder('开发板型号').fill('OTA-S3');
    await page.getByRole('button',{name:/查\s*询/}).click();
    await page.getByText('固件查询失败',{exact:true}).first().waitFor();
    fails=false;
    await page.getByRole('button',{name:/查\s*询/}).click();
    await page.getByText('OTA-S3',{exact:true}).first().waitFor();
    assert.deepEqual(queries.map(q=>q.get('board_model')),['OTA-S3','OTA-S3']);
    await page.locator('.ant-pagination-item-2').click();
    await page.waitForLoadState('networkidle');
    await page.getByRole('button',{name:'刷新',exact:true}).click();
    await page.waitForLoadState('networkidle');
    assert.equal(queries.at(-1).get('page'),'2');
    await page.getByRole('button',{name:/重\s*置/}).click();
    await page.waitForLoadState('networkidle');
    assert.equal(queries.at(-1).get('page'),'1');
    assert.equal(queries.at(-1).has('board_model'),false);
    console.log('PASS OTA desktop/mobile, retry, pagination, reset and notification');
  } finally {
    await browser.close(); server.close();
  }
})().catch(error=>{console.error(error);server.close();process.exitCode=1});
