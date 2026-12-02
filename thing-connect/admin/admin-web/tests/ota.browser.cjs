// Run against the production bundle with synthetic Admin responses.
const { chromium } = require('../../../../thing-connect-client/node_modules/playwright');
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
      await dialog.getByText('固件下载地址',{exact:true}).waitFor();
      assert.equal(await dialog.getByLabel('硬件修订',{exact:true}).isVisible(),false);
      const source=await dialog.getByText('填写链接',{exact:true}).boundingBox();
      const board=await dialog.getByLabel('开发板型号',{exact:true}).boundingBox();
      assert(source.y < board.y);
      const advanced=dialog.getByRole('button',{name:/更多选项/});
      await advanced.click();
      await dialog.getByLabel('最低当前版本').fill('1.0.0');
      await advanced.click();
      const bounds = await dialog.boundingBox();
      assert(bounds.width <= width);
      await dialog.getByRole('button',{name:/取\s*消/}).click();
      await page.getByRole('button',{name:'发布状态'}).first().click();
      for(const value of ['目标固件','默认','OTA-S3','esp32s3','1.2.0','全部']) await dialog.getByText(value,{exact:true}).waitFor();
      await dialog.getByRole('button',{name:/取\s*消/}).click();
      await page.getByRole('tab',{name:'设备状态'}).click();
      await page.getByText('OTA-DEVICE',{exact:true}).waitFor();
      await page.getByRole('button',{name:'通知检查更新'}).click();
      await dialog.getByLabel('操作理由').fill('灰度验收');
      await dialog.getByRole('button',{name:/确\s*认/}).click();
      await dialog.waitFor({state:'hidden'});
      assert(await page.evaluate(()=>window.__adminRequests.some(r=>r.path.endsWith('/OTA-DEVICE/notify-check')&&JSON.parse(r.body).reason==='灰度验收')));
    }
    const longURL = 'https://cdn.example.test/xiaotai/firmware/'+'x'.repeat(96)+'.bin';
    const reader = await browser.newPage();
    await fixture(reader, ['/ota']);
    await reader.route('**/v1/admin/ota/upload-capability', route => route.fulfill({json:{code:200,data:{can_write:false,can_publish:false}}}));
    await reader.route('**/v1/admin/ota/releases?**', route => route.fulfill({json:{code:200,data:{items:[{id:'released',publish_status:'published',board_model:'OTA-S3',chip_model:'esp32s3',firmware_family:'team/repo',firmware_version:'2.0.0',build_number:110,download_url:longURL,file_size:1234,sha256:'a'.repeat(64),changelog:'修复重连'}],total:1}}}));
    const writes=[];
    reader.on('request',req=>{if(req.url().includes('/ota/') && req.method()!=='GET')writes.push(req.url());});
    for (const width of [1440,390]) {
      await reader.setViewportSize({width,height:900});
      await reader.goto('http://127.0.0.1:'+server.address().port+'/admin/ota');
      await reader.getByRole('button',{name:'查看详情'}).click();
      const details=reader.getByRole('dialog',{name:'固件详情'});
      for (const value of ['全量发布','2.0.0','110','team/repo','1234',longURL,'a'.repeat(64),'修复重连'])
        await details.getByText(value,{exact:true}).waitFor();
      const bounds = await details.getByText(longURL,{exact:true}).evaluate(value => {
        // Compare the same animation frame. The dialog scales during entry.
        const cell = value.closest('td').getBoundingClientRect();
        const body = value.closest('.ant-modal-body');
        const modal = value.closest('[role="dialog"]').getBoundingClientRect();
        return { left: cell.left - modal.left, right: modal.right - cell.right,
          widthRatio: cell.width / modal.width, scrollWidth: body.scrollWidth, clientWidth: body.clientWidth };
      });
      const layout = JSON.stringify({viewport:width, ...bounds});
      assert(bounds.widthRatio >= 0.8, 'download URL should have a full row: ' + layout);
      assert(bounds.left >= 0 && bounds.right >= 0 && bounds.scrollWidth <= bounds.clientWidth,
        'download URL overflow: ' + layout);
      assert.equal(await details.locator('input,textarea,select').count(),0);
      assert.equal(await details.getByRole('button').count(),1);
      await details.getByRole('button').click();
      await details.waitFor({state:'hidden'});
      assert(await reader.getByRole('button',{name:/编\s*辑/}).isDisabled());
    }
    assert.deepEqual(writes,[]);
    await reader.close();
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
    await page.route('**/v1/admin/ota/upload-capability',route=>route.fulfill({json:{code:200,data:{enabled:true,can_write:true,can_publish:true,max_file_bytes:1048576}}}));
    await page.reload();
    const dialog = page.getByRole('dialog');
    const grants=[], posts=[], releases=[];
    await page.route('**/v1/admin/ota/files/authorize',route=>{
      grants.push(route.request().postDataJSON());
      return route.fulfill({json:{code:200,data:{action:'https://bucket.example.test/',fields:{key:'test/file.bin'},download_url:'https://cdn.example.test/file.bin'}}});
    });
    let failUpload=true;
    await page.route('https://bucket.example.test/',route=>{
      posts.push(route.request());
      return route.fulfill({status:failUpload ? 403 : 204,headers:{'Access-Control-Allow-Origin':'*'}});
    });
    await page.route('**/v1/admin/ota/releases',route=>{
      releases.push(route.request().postDataJSON().release);
      return route.fulfill({json:{code:200,data:{}}});
    });
    async function openDraft() {
      await page.getByRole('button',{name:'新建固件'}).click();
      assert.equal(await dialog.getByLabel('构建号',{exact:true}).inputValue(),'1');
      for(const [label,value] of [['操作理由','直传验收'],['开发板型号','demo'],['芯片型号','demo'],['固件版本','1.2.3'],['构建号','112']])
        await dialog.getByLabel(label,{exact:true}).fill(value);
    }
    await openDraft();
    await dialog.locator('input[type=file]').setInputFiles({name:'upgrade.bin',mimeType:'application/octet-stream',buffer:Buffer.from('abc')});
    await dialog.getByLabel('固件来源标识（可选）').fill('team/repo');
    await dialog.getByText('填写链接',{exact:true}).click();
    await dialog.getByLabel('固件下载地址').fill('http://existing.example.test/upgrade.bin');
    await dialog.getByLabel('固件字节数').fill('3');
    const digest='ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad';
    await dialog.getByLabel('SHA-256').fill(digest);
    await dialog.getByRole('button',{name:'保存草稿'}).click();
    await dialog.waitFor({state:'hidden'});
    assert.equal(grants.length,0);
    assert.equal(posts.length,0);
    assert.equal(releases[0].firmware_version,'1.2.3');
    assert.equal(releases[0].build_number,112);
    assert.equal(Object.hasOwn(releases[0],'version'),false);
    assert.equal(releases[0].firmware_family,'team/repo');
    assert.equal(releases[0].download_url,'http://existing.example.test/upgrade.bin');
    await openDraft();
    await dialog.locator('input[type=file]').setInputFiles({name:'upgrade.bin',mimeType:'application/octet-stream',buffer:Buffer.from('abc')});
    await dialog.getByRole('button',{name:'保存草稿'}).click();
    await page.getByText(/对象存储拒绝上传/).first().waitFor();
    assert.equal(releases.length,1);
    failUpload=false;
    await dialog.getByRole('button',{name:'保存草稿'}).click();
    await dialog.waitFor({state:'hidden'});
    assert.equal(grants[1].sha256,digest);
    assert.equal(posts[1].headers().authorization,undefined);
    assert.match(posts[1].postDataBuffer().toString(),/name="file"; filename="upgrade.bin"[\s\S]*abc/);
    assert.equal(releases[1].download_url,'https://cdn.example.test/file.bin');
    assert.equal(releases[1].sha256,digest);
    assert.equal(releases[1].file_size,3);
    console.log('PASS OTA desktop/mobile, retry, pagination, reset and notification');
  } finally {
    await browser.close(); server.close();
  }
})().catch(error=>{console.error(error);server.close();process.exitCode=1});
