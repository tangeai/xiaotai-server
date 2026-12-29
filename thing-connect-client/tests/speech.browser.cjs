const { chromium, webkit } = require('playwright');
const assert = require('node:assert/strict');
const path = require('node:path');
const build = path.resolve(__dirname, '../dist/h5');

async function verify(engine, mobile) {
  const browser = await engine.launch();
  try {
    const page = await browser.newPage({ hasTouch: mobile, isMobile: mobile, viewport: { width: mobile ? 390 : 1100, height: 840 } });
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
      if (p === '/v1/ai/role-types') data = { items: voices.map(voice => ({
        id: voice.model, name: '类型', voice_id: voice.id, voice_model: voice.model,
        prompt: '设定', revision: 1, sort_order: 0,
      })) };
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
        // Use the independent scale, so a browser-default 129px input cannot pass.
        const row = await scale.boundingBox();
        const centers = await scale.locator('.speech-choice').evaluateAll(nodes => nodes.map(node => {
          const rect = node.getBoundingClientRect();
          return rect.x + rect.width / 2;
        }));
        assert.ok(Math.abs(b.x - row.x) < 1 && Math.abs(b.width - row.width) < 1 && b.height >= 44);
        assert.equal(await slider.evaluate(e => getComputedStyle(e).touchAction), 'pan-y');
        assert.equal(await slider.evaluate(e => getComputedStyle(e).accentColor), 'rgb(8, 117, 68)');
        assert.ok(centers[0] < row.x + 32 && centers[2] > row.x + row.width - 32);
        assert.ok(Math.abs(centers[1] - row.x - row.width / 2) < 2);
        const y = b.y + b.height / 2, x = i => centers[i];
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
          const previous = k ? page.locator('.role-speech-scale').first().locator('.speech-choice').last()
            : page.locator('.role-speech-heading');
          await previous.focus();
          // macOS WebKit uses Option+Tab to include sliders in keyboard navigation.
          await page.keyboard.press(engine === webkit && process.platform === 'darwin' ? 'Alt+Tab' : 'Tab');
          assert.ok(await slider.evaluate(e => document.activeElement === e && getComputedStyle(e).outlineStyle === 'solid'
            && parseFloat(getComputedStyle(e).outlineWidth) >= 3));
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
          await page.mouse.move(row.x + row.width + 20, y, { steps: 10 });
          await page.mouse.up();
          await slider.dispatchEvent('click', { clientX: x(0), clientY: y });
          await check(2);
        }
        if (mobile && engine === webkit) {
          await page.mouse.move(x(1), y);
          await page.mouse.down();
          await page.mouse.move(x(2), y, { steps: 10 });
          await page.mouse.up();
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
      async function saveAndReopen() {
        // Wait for the React draft to enable Save before timing the network.
        await page.locator('.role-nav-save[aria-disabled="false"]').waitFor();
        const [put] = await Promise.all([
          page.waitForResponse(r => detail(r) && r.request().method() === 'PUT'),
          save.click(),
        ]);
        await page.getByText('角色已保存').first().waitFor();
        const [get] = await Promise.all([
          page.waitForResponse(r => detail(r) && r.request().method() === 'GET'),
          open(),
        ]);
        return [put.request().postDataJSON().service_config.config, (await get.json()).data.service_config.config];
      }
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
        const control = page.locator('input.role-speech-slider:enabled').nth(k);
        await control.scrollIntoViewIfNeeded();
        await control.focus();
        assert.equal(await control.inputValue(), '1');
        await page.keyboard.press('ArrowRight');
        assert.equal(await control.inputValue(), '2');
        const before = writes;
        for (const config of await saveAndReopen()) {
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
        assert.equal(writes, before + 1);
      }
      for (const k of [0, 1]) {
        for (const voice of catalog) await verifySingleEdit(voice, k);
        for (const value of [0, 1]) await verifySingleEdit(catalog[0], k, value);
      }
      // Seed model/audio without a provider must read exactly like explicit Seed.
      // Both 13 and 20 display Fast. Editing pitch must keep the raw 13.
      async function verifyStoredVoice(provider, rate, pitch, k, standard = false) {
        const seed = provider !== 'ali-tts';
        const model = seed ? 'seed-tts-2.0' : 'cosyvoice-v3';
        const parameters = (r, p) => seed
          ? { model, audio: { voice_type: 'v', speech_rate: r, pitch_rate: p } }
          : { model, voice: 'v', rate: r, pitch: p };
        role = structuredClone(legacy);
        if (!standard) delete role.user_params;
        voices = standard ? [catalog[0]] : [];
        role.service_config.config.tts = { provider, provider_params: parameters(rate, pitch) };
        await open();
        async function checkLabels(expected) {
          assert.deepEqual(await sliders.evaluateAll(nodes => nodes.map(n => n.getAttribute('aria-valuetext'))), expected);
          assert.deepEqual(await page.locator('.speech-choice.selected').allInnerTexts(), expected);
        }
        const initial = rate === 0 ? ['标准', '标准'] : ['快', '低'];
        await checkLabels(initial);
        const before = writes;
        await page.locator('.speech-choice.selected').nth(k).click();
        assert.equal(await save.getAttribute('aria-disabled'), 'true');
        assert.equal(writes, before);
        const index = standard ? 1 : (k || rate === 0 ? 2 : 0);
        await page.locator('.role-speech-scale').nth(k).locator('.speech-choice').nth(index).click();
        const rates = seed ? [-20, 0, 20] : [0.8, 1, 1.2];
        const pitches = seed ? [-2, 0, 2] : [0.8, 1, 1.2];
        const expected = parameters(k ? rate : rates[index], k ? pitches[index] : pitch);
        for (const config of await saveAndReopen()) assert.deepEqual(config.tts.provider_params, expected);
        initial[k] = (k ? ['低', '标准', '高'] : ['慢', '标准', '快'])[index];
        await checkLabels(initial);
        for (const selected of await page.locator('.speech-choice.selected').all()) await selected.click();
        assert.equal(await save.getAttribute('aria-disabled'), 'true');
        assert.equal(writes, before + 1);
      }
      for (const k of [0, 1]) {
        await verifyStoredVoice(undefined, 13, -2, k, true);
        await verifyStoredVoice(undefined, 13, -2, k);
        await verifyStoredVoice(undefined, 0, 0, k);
        await verifyStoredVoice('ve-seed-tts-2', 13, -2, k, true);
        await verifyStoredVoice('ali-tts', 1.15, 0.8, k);
      }
      // Reapplying the identical template must not materialize a provider or
      // quantize a legacy override, even on an eventual unrelated save.
      async function verifySameVoice(overrides) {
        const model = 'seed-tts-2.0';
        const tts = { provider_params: { model, audio: { voice_type: 'v', volume: 70, ...overrides } } };
        role = structuredClone(legacy);
        role.service_config.config.tts = tts;
        role.agent_config = { prompt: '设定' };
        role.user_params = { voice: 'v', role_type_id: model, role_type_revision: 1, role_type_custom: false };
        voices = [catalog[0]];
        await open();
        const before = writes;
        await page.locator('.role-form .role-select').first().click();
        await page.locator('.role-type-name').click();
        await page.locator('.role-type-name').waitFor({ state: 'hidden' });
        assert.equal(await save.getAttribute('aria-disabled'), 'true');
        assert.equal(writes, before);
        const rate = page.locator('.role-speech-scale').first().locator('.speech-choice');
        const original = overrides.speech_rate === 13 ? 2 : 1;
        await rate.nth(original === 2 ? 1 : 2).click();
        assert.equal(await save.getAttribute('aria-disabled'), 'false');
        await rate.nth(original).click();
        assert.equal(await save.getAttribute('aria-disabled'), 'true');
        assert.equal(writes, before);
        await page.locator('.role-form input:not([type=range])').first().fill('仅改名');
        for (const config of await saveAndReopen()) assert.deepEqual(config.tts, tts);
        assert.equal(writes, before + 1);
        assert.equal(await sliders.first().inputValue(), String(original));
        assert.equal(await save.getAttribute('aria-disabled'), 'true');
      }
      await verifySameVoice({ speech_rate: 13, pitch_rate: -2 });
      await verifySameVoice({ speech_rate: 0, pitch_rate: 0 });
      await verifySameVoice({});
      async function verifyEngineSwitch(fromSeed, explicit, unknownModel) {
        const ali = { id: 'ali-v', name: 'Ali', model: 'cosyvoice-v3' };
        const unidentified = unknownModel !== undefined;
        const seed = { id: unidentified ? 'next' : 'v', name: 'Seed', model: 'seed-tts-2.0' };
        const source = fromSeed ? seed : ali, destination = fromSeed ? ali : seed;
        voices = [source, destination];
        role = structuredClone(legacy);
        role.user_params.voice = source.id;
        if (unidentified) {
          voices = [destination];
          role.user_params.voice = 'legacy-v';
        }
        const original = unidentified ? {
          extension: 'old-component',
          provider_params: {
            ...(unknownModel ? { model: unknownModel } : {}),
            voice: 'legacy-v', volume: 64, extension: 'old-params', api_key: 'synthetic-marker-151',
            audio: { voice_type: 'v', speech_rate: 13, pitch_rate: -2, volume: 70, extension: 'old-audio' },
          },
        } : {
          ...(explicit ? { provider: fromSeed ? 've-seed-tts-2' : 'ali-tts' } : {}),
          provider_params: fromSeed
            ? { model: seed.model, audio: { voice_type: seed.id, volume: 70, speech_rate: 13, pitch_rate: -2 } }
            : { model: ali.model, voice: ali.id, volume: 60, rate: 0.8, pitch: 1.15, language_hints: ['zh'] },
        };
        role.service_config.config.tts = original;
        await open();
        const before = writes;
        if (unidentified) {
          assert.ok(await sliders.first().isDisabled());
          assert.ok(await sliders.last().isDisabled());
        }
        const picker = page.locator('.role-form .role-select').first();
        await picker.click();
        await page.getByRole('dialog', { name: '选择角色类型' }).getByRole('button', { name: '关闭' }).click();
        assert.equal(await save.getAttribute('aria-disabled'), 'true');
        assert.equal(writes, before);
        await page.locator('.role-form input:not([type=range])').first().fill('取消后改名');
        for (const config of await saveAndReopen()) {
          assert.deepEqual(config.tts, original);
          assert.deepEqual(config.asr, legacy.service_config.config.asr);
        }
        assert.equal(writes, before + 1);
        await picker.click();
        await page.locator('.role-type-name').filter({ hasText: destination.name }).click();
        const expected = fromSeed
          ? { provider: 'ali-tts', provider_params: { model: ali.model, voice: ali.id, rate: 1, pitch: 1 } }
          : { provider: 've-seed-tts-2', provider_params: { model: seed.model,
            audio: { voice_type: seed.id, speech_rate: 0, pitch_rate: 0 } } };
        for (const config of await saveAndReopen()) {
          assert.deepEqual(config.tts, expected);
          assert.deepEqual(config.asr, legacy.service_config.config.asr);
        }
        assert.deepEqual(await sliders.evaluateAll(nodes => nodes.map(n => n.getAttribute('aria-valuetext'))), ['标准', '标准']);
        assert.equal(writes, before + 2);
      }
      for (const explicit of [false, true]) for (const fromSeed of [false, true]) {
        await verifyEngineSwitch(fromSeed, explicit);
      }
      for (const model of ['legacy-x', '']) for (const toAli of [false, true]) {
        await verifyEngineSwitch(toAli, false, model);
      }
      // A catalog match is not permission to discard an explicit provider.
      const model = 'seed-tts-2.0';
      const conflict = { provider: 'ali-tts', provider_params: { model, voice: 'v', rate: 1, pitch: 1, volume: 70 } };
      role = structuredClone(legacy);
      delete role.user_params;
      role.service_config.config.tts = conflict;
      voices = [catalog[0]];
      await open();
      const hint = page.getByText(/语音引擎与音色模型不匹配/);
      await hint.waitFor();
      for (const control of await sliders.all()) assert.ok(await control.isDisabled());
      for (const choice of await page.locator('.speech-choice').all()) assert.ok(await choice.isDisabled());
      assert.equal(await save.getAttribute('aria-disabled'), 'true');
      await page.locator('.role-form input:not([type=range])').first().fill('改名保留配置');
      for (const config of await saveAndReopen()) {
        assert.deepEqual(config.tts, conflict);
        assert.deepEqual(config.asr, legacy.service_config.config.asr);
      }
      assert.equal(role.name, '改名保留配置');
      await hint.waitFor();
      await page.locator('.role-form .role-select').first().click();
      await page.locator('.role-type-name').click();
      await hint.waitFor({ state: 'detached' });
      await page.locator('.role-speech-scale').first().locator('.speech-choice').last().click();
      for (const config of await saveAndReopen()) {
        assert.deepEqual(config.tts, { provider: 've-seed-tts-2', provider_params: {
          model, audio: { voice_type: 'v', speech_rate: 20, pitch_rate: 0 },
        } });
        assert.deepEqual(config.asr, legacy.service_config.config.asr);
      }
      assert.equal(await sliders.first().getAttribute('aria-valuetext'), '快');
      assert.equal(await sliders.last().getAttribute('aria-valuetext'), '标准');
    }
    console.log(engine.name(), mobile ? 'touch' : 'desktop', 'passed');
  } finally { await browser.close(); }
}
(async () => {
  for (const engine of [chromium, webkit]) for (const mobile of [false, true]) await verify(engine, mobile);
})().catch(e => { console.error(e); process.exitCode=1; });
