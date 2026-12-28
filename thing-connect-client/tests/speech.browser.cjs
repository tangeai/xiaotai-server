const { chromium, webkit } = require('playwright');
const assert = require('node:assert/strict');
const path = require('node:path');
const build = path.resolve(__dirname, '../dist/h5');

async function verify(engine, mobile) {
  const browser = await engine.launch();
  try {
    const page = await browser.newPage({ hasTouch: mobile, isMobile: mobile, viewport: { width: mobile ? 390 : 1280, height: 844 } });
    page.setDefaultTimeout(15000);
    await page.addInitScript(() => localStorage.setItem('token', '{"data":"fixture"}'));
    let role = { id: 'r', name: '测试角色', service_config: { name: 'default', type: 'custom-compose', config: {} } };
    let fail = false, voices = [], writes = 0;
    await page.route('**/*', async route => {
      const request = route.request(), p = new URL(request.url()).pathname;
      if (p.startsWith('/static/console/')) return route.fulfill({ path: path.join(build, p.slice('/static/console/'.length)) });
      if (p === '/v1/config/language.js') return route.fulfill({ contentType: 'text/javascript', body: '' });
      if (!p.startsWith('/v1/')) return route.fulfill({ path: path.join(build, 'index.html') });
      let data = { items: [] };
      if (p === '/v1/ai/voices') data = { items: voices };
      if (p === '/v1/user/device/list') data = [{ device_id: 'fixture', device_name: '客厅', status: 1 }];
      if (p === '/v1/user/device/shares') data = [];
      if (p === '/v1/ai/roles') data = { items: [{ id: 'r', name: role.name }] };
      if (p === '/v1/ai/roles/default') data = { id: 'preset', name: '预设助手' };
      if (p.endsWith('/fixture/role')) data = { role_id: 'r', default_role_id: 'preset' };
      if (p === '/v1/ai/roles/r') {
        if (request.method() === 'PUT') {
          if (fail) return route.fulfill({ json: { code: 50000, msg: '保存失败，请重试' } });
          writes++;
          role = { ...request.postDataJSON(), id: 'r' };
          return route.fulfill({ json: { code: 200, data: { id: role.id } } });
        }
        data = role;
      }
      return route.fulfill({ json: { code: 200, data } });
    });
    async function open(name = role.name) {
      await page.goto('http://console.test/agent?device_id=fixture');
      await page.getByText(name, { exact: true }).last().click();
      await page.locator('.role-speech-heading').click();
    }
    const sliders = page.getByRole('slider');
    const save = page.locator('.role-nav-save');
    await open();
    assert.ok(await sliders.first().isDisabled());
    await page.getByText(/请先选择带有支持音色/).waitFor();
    await page.locator('.role-form input:not([type=range])').first().fill('测试改名');
    await save.click();
    await page.getByText('角色已保存').first().waitFor();
    assert.equal(role.name, '测试改名');
    await open('预设助手');
    await page.getByText('默认角色不可编辑').waitFor();
    assert.equal(await save.count(), 0);
    role.service_config.type = 'coze';
    await open();
    await page.getByText('当前服务不支持编辑语音设置。').waitFor();
    assert.ok(await sliders.first().isDisabled());
    role.service_config.type = 'custom-compose';
    for (const seed of [false, true]) {
      const config = role.service_config.config;
      config.asr = { provider: 'custom' };
      config.tts = seed
        ? { provider: 've-seed-tts-2', provider_params: { model: 'seed-tts-2.0', audio: { voice_type: 'v', volume: 70, speech_rate: 0, pitch_rate: 0 } } }
        : { provider: 'ali-tts', provider_params: { model: 'cosyvoice-v3', voice: 'v', volume: 70, rate: 1, pitch: 1 } };
      await open();
      for (const [k, label] of ['语速', '语调'].entries()) {
        const slider = page.getByRole('slider',{name: label});
        const scale = page.locator('.role-speech-scale').nth(k);
        const labels = k ? ['低', '标准', '高'] : ['慢', '标准', '快'];
        const check = async i => {
          assert.equal(await slider.inputValue(), String(i));
          assert.equal(await slider.getAttribute('aria-valuetext'), labels[i]);
          assert.equal(await scale.locator('.selected').innerText(), labels[i]);
          assert.equal(await save.getAttribute('aria-disabled'), String(!k && i === 1));
        };
        await slider.evaluate(e => e.scrollIntoView({block: 'center'}));
        const b = await slider.boundingBox();
        const y = b.y + b.height/2, x = i => b.x + b.width * [0.12, 0.5, 0.88][i];
        if (mobile && engine === chromium) {
          const cdp = await page.context().newCDPSession(page);
          const touch = (type, x) => cdp.send('Input.dispatchTouchEvent', {
            type, touchPoints: x === undefined ? [] : [{ x, y }],
          });
          await touch('touchStart', x(1));
          await touch('touchMove', x(0));
          await touch('touchCancel');
          await touch('touchStart', x(0));
          await touch('touchMove', x(1));
          await touch('touchMove', x(2));
          await touch('touchEnd');
          await check(2);
          await cdp.detach();
        }
        if (!mobile) {
          if (!k) {
            await page.locator('.role-speech-heading').focus();
            await page.keyboard.press('Tab');
            assert.ok(await slider.evaluate(e => document.activeElement === e && getComputedStyle(e).outlineStyle !== 'none'));
          }
          await slider.press('ArrowLeft'); await check(0);
          await slider.press('ArrowLeft'); await check(0);
          await slider.press('ArrowRight'); await check(1);
          await slider.press('ArrowUp'); await check(2);
          await slider.press('ArrowDown'); await check(1);
          const choices = scale.locator('.speech-choice');
          for (const [i, key] of [[0, 'Enter'], [2, 'Space'], [1, 'Enter']]) {
            await choices.nth(i).press(key);
            await check(i);
            assert.deepEqual(await choices.evaluateAll(nodes => nodes.map(n => n.getAttribute('aria-pressed'))),
              [0, 1, 2].map(j => String(i === j)));
          }
          await page.mouse.move(x(1), y);
          await page.mouse.down();
          await page.mouse.move(b.x+b.width+20, y,{steps: 10});
          await page.mouse.up();
          await slider.dispatchEvent('click', { clientX: x(0), clientY: y });
          await check(2);
        }
        for (const i of [0, 1, 2]) {
          if (mobile) await page.touchscreen.tap(x(i), y);
          else await page.mouse.click(x(i), y);
          await check(i);
        }
        for (const i of [1, 2, 0]) {
          const button = scale.locator('.speech-choice').nth(i);
          if (mobile) await button.tap(); else await button.click();
          await check(i);
        }
        if (!k) await scale.locator('.speech-choice').last().click();
      }
      fail = true;
      await save.click();
      await page.getByText('保存失败，请重试').waitFor();
      await page.getByText('保存失败，修改已保留，请重试').waitFor();
      assert.equal(await sliders.first().inputValue(), '2');
      assert.equal(await sliders.last().inputValue(), '0');
      fail = false;
      await save.click();
      await page.getByText('角色已保存').first().waitFor();
      const saved = role.service_config.config;
      assert.deepEqual(saved.asr, config.asr);
      const params = saved.tts.provider_params;
      if (seed) assert.deepEqual(params.audio,{ voice_type: 'v', volume: 70, speech_rate: 20, pitch_rate:-2 });
      else assert.deepEqual(params,{ model: 'cosyvoice-v3', voice: 'v', volume: 70, rate: 1.2, pitch: 0.8 });
      await open();
      assert.equal(await sliders.first().inputValue(), '2');
      assert.equal(await sliders.last().inputValue(), '0');
      assert.equal(await save.getAttribute('aria-disabled'), 'true');
    }
    if (!mobile) {
      // A legacy role carries only the voice ID. A unique catalog match supplies
      // units, never a numeric override for the untouched control.
      const legacy = { id: 'r', name: '旧角色', user_params: { voice: 'v' },
        service_config: { name: 'default', type: 'custom-compose', config: { asr: { provider: 'custom' } } } };
      const catalog = ['seed-tts-2.0', 'cosyvoice-v3'].map(model => ({ id: 'v', name: model, model }));
      voices = catalog;
      role = legacy;
      await open();
      assert.ok(await sliders.first().isDisabled());
      const detail = response => new URL(response.url()).pathname === '/v1/ai/roles/r';
      async function verifySingleEdit(voice, k, untouched) {
        const seed = voice.model === 'seed-tts-2.0';
        role = structuredClone(legacy);
        voices = [voice];
        const other = k ? 'speech_rate' : 'pitch_rate';
        const audio = { voice_type: 'v' };
        if (untouched !== undefined) {
          audio[other] = untouched;
          role.service_config.config.tts = { provider: 've-seed-tts-2', provider_params: { model: voice.model, audio } };
        }
        await open();
        await page.locator('input.role-speech-slider:enabled').nth(k).waitFor();
        await sliders.nth(k).press('ArrowRight');
        const put = page.waitForResponse(r => detail(r) && r.request().method() === 'PUT');
        await save.click();
        const submitted = (await put).request().postDataJSON().service_config.config;
        await page.getByText('角色已保存').first().waitFor();
        const before = writes;
        const get = page.waitForResponse(r => detail(r) && r.request().method() === 'GET');
        await open();
        const fetched = (await (await get).json()).data.service_config.config;
        for (const config of [submitted, fetched]) {
          assert.deepEqual(config.asr, legacy.service_config.config.asr);
          const params = config.tts.provider_params;
          assert.deepEqual(params, seed
            ? { model: voice.model, audio: { ...audio, [k ? 'pitch_rate' : 'speech_rate']: k ? 2 : 20 } }
            : { model: voice.model, voice: 'v', [k ? 'pitch' : 'rate']: 1.2 });
        }
        assert.equal(await sliders.nth(k).inputValue(), '2');
        assert.equal(await sliders.nth(1 - k).inputValue(), '1');
        for (const selected of await page.locator('.speech-choice.selected').all()) await selected.click();
        assert.equal(await save.getAttribute('aria-disabled'), 'true');
        assert.equal(writes, before);
      }
      for (const k of [0, 1]) {
        for (const voice of catalog) await verifySingleEdit(voice, k);
        for (const value of [0, 1]) await verifySingleEdit(catalog[0], k, value);
      }
    }
    console.log(engine.name(), mobile ? 'touch' : 'desktop', 'passed');
  } finally { await browser.close(); }
}
(async () => {
  for (const engine of [chromium, webkit]) for (const mobile of [false, true]) await verify(engine, mobile);
})().catch(e => { console.error(e); process.exitCode=1; });
