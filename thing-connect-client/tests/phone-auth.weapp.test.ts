import assert from 'node:assert/strict';
import fs from 'node:fs';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import vm from 'node:vm';
import { loadSource } from './helpers/load-source.ts';

type Element = { type: unknown; props: Record<string, any> };
const source = (path: string) => fileURLToPath(new URL('../src/' + path, import.meta.url));
const jsx = (type: unknown, props: Record<string, any>) => ({ type, props });
const runtime = { jsx, jsxs: jsx };
const phone = process.env.WEAPP_PHONE_FIXTURE_NUMBER || '+8619900000125';
const fixtureOrigin = process.env.PHONE_AUTH_FIXTURE_ORIGIN;
const config = { enabled: true, provider: 'yidun', public_config: { mini_program_captcha_id: 'fixture-mini-id' } };

test('小程序页面请求短信、注册、密码登录、找回并用新密码登录', async () => {
  const sessions = new Map<string, string>();
  const calls: { path: string; body: any; status: number; language?: string }[] = [];
  const departures: string[] = [];
  const app: { pendingDeviceShare?: string; pendingDeviceBind?: unknown } = {};
  let previousRoute = '';
  let password = '';
  let now = Date.now();
  let accountStatus: 'registered' | 'missing' | 'disabled' | undefined;
  class FixtureDate extends Date {
    static now() { return now; }
  }
  let hooks: any[] = [];
  let position = 0;
  let onLoad: (options: any) => void = () => {};
  let onShow: () => void = () => {};
  let appLanguage = 'zh_CN';
  let challenges = 0;
  let miniWrapper: any;
  const taro = {
    getApp: () => app,
    getAppBaseInfo: () => ({ language: appLanguage }),
    getStorageSync: (key: string) => sessions.get(key) || '',
    setStorageSync: (key: string, value: string) => sessions.set(key, value),
    removeStorageSync: (key: string) => sessions.delete(key),
    getCurrentPages: () => [{ route: previousRoute }, { selectComponent: () => miniWrapper }],
    navigateBack: async () => { departures.push('back'); },
    setNavigationBarTitle() {},
    redirectTo: async ({ url }: { url: string }) => { departures.push(url); },
    navigateTo: async ({ url }: { url: string }) => { departures.push(url); },
    reLaunch: async (options: { url: string }) => { departures.push(options.url); },
    request: async (options: { url: string; data: any; method: string; header: Record<string, string> }) => {
      const path = new URL(options.url).pathname;
      if (path === '/v1/config/captcha') return { statusCode: 200, data: { code: 200, data: config } };
      const body = options.data;
      const language = options.header['Accept-Language'];
      let status = 200;
      let result: any = { code: 200, data: { token: 'mock-session' } };
      if (accountStatus) {
        if (path.endsWith('/send-code')) result = { code: 200 };
        else if (path.endsWith('/login')) {
          if (accountStatus === 'disabled' && body.password === 'correct-password') {
            status = 403; result = { code: 4093, msg: '帐号已停用，请联系管理员' };
          } else {
            status = 401; result = { code: 4091, msg: '账号或密码凭证无效' };
          }
        } else if (body.code !== '012345') {
          status = 400; result = { code: 40013, msg: '验证码错误或已过期' };
        } else if (path.endsWith('/register/verify-code')) {
          status = 409; result = { code: 4090, msg: 'duplicate from server' };
        } else if (accountStatus === 'disabled') {
          status = 403; result = { code: 4093, msg: '帐号已停用，请联系管理员' };
        } else {
          status = 404; result = { code: 4092, msg: 'missing from server' };
        }
      } else if (path === '/v1/user/login') {
        assert.equal(body.email, 'legacy@example.test');
        assert.equal(body.password, 'legacy-password');
      } else if (!fixtureOrigin && body.email === 'english@example.test') {
        assert.equal(language, 'en-GB');
        if (path.endsWith('/verify-code')) {
          assert.equal(body.code, '012345');
          result = { code: 200, data: { registration_token: 'verified-email' } };
        }
        if (path.endsWith('/register')) assert.equal(body.registration_token, 'verified-email');
      } else if (fixtureOrigin) {
        const response = await fetch(new URL(path, fixtureOrigin), {
          method: options.method, headers: options.header, body: JSON.stringify(body),
        });
        status = response.status; result = await response.json();
      } else if (path.endsWith('/verify-code')) {
        if (body.code === '012345') result = { code: 200, data: { registration_token: 'verified-phone' } };
        else { status = 400; result = { code: 40013, msg: '验证码错误或已过期' }; }
      } else if (path.endsWith('/register') || path.endsWith('/password-reset')) {
        if (path.endsWith('/register')) assert.equal(body.registration_token, 'verified-phone');
        else assert.equal(body.code, '123456');
        password = body.password;
      } else if (path.endsWith('/login') && body.password !== password) {
        status = 401; result = { code: 4091, msg: '账号或密码凭证无效' };
      }
      calls.push({ path, body, status, language });
      return { statusCode: status, data: result };
    },
  };

  const openedGenerations: number[] = [];
  const openedMethods: string[] = [];
  let widget: ReturnType<typeof newWidget>;
  let widgetReady = false;
  function newWidget(generation: number) {
    const slider = generation % 2 === 1;
    let sliderOpened = false;
    function open(method: 'verify' | 'popup') {
      openedGenerations.push(generation);
      openedMethods.push(method);
      if (slider && method === 'verify') {
        queueMicrotask(() => miniWrapper.onError({
          currentTarget: { dataset: { generation } },
          detail: { errMsg: 'verify can only be invoked in intellisense mode' },
        }));
        return;
      }
      if (!slider && method === 'popup') return;
      sliderOpened = slider;
      challenges++;
      queueMicrotask(() => {
        const currentTarget = { dataset: { generation } };
        if (slider) miniWrapper.onVerify({ currentTarget, detail: [new Error('滑块位置有误'), ''] });
        miniWrapper.onVerify({ currentTarget, detail: [null, { validate: 'fixture-human-proof' }] });
      });
    }
    return {
      getCaptchaType: () => slider ? (sliderOpened ? 'jigsaw' : '') : (widgetReady ? 'intellisense' : ''),
      verify: () => open('verify'),
      popup: () => open('popup'),
      reset() { sliderOpened = false; },
    };
  }
  widget = newWidget(0);
  let native: any;
  const bridge: { current?: { verify(): Promise<unknown> } } = {};
  let definition: any;
  vm.runInNewContext(fs.readFileSync(source('native/captcha/index.js'), 'utf8'), {
    Component: (value: unknown) => { definition = value; }, setTimeout, clearTimeout,
  });
  miniWrapper = {
    ...definition.methods,
    data: { ...definition.data },
    selectComponent: () => widget,
    setData(data: typeof definition.data, callback: () => void) {
      Object.assign(this.data, data);
      if (data.mounted) {
        widgetReady = false;
        widget = newWidget(data.generation);
        const event = { currentTarget: { dataset: { generation: data.generation } } };
        this.onInit(event);
        // The third challenge relies on the bridge timeout and same-instance fallback.
        if (data.generation !== 3) queueMicrotask(() => {
          widgetReady = true;
          this.onReady(event);
        });
      }
      callback();
    },
    triggerEvent(event: string, detail: unknown) {
      const handler = 'on' + event[0].toUpperCase() + event.slice(1);
      native.props[handler]({ detail });
    },
  };
  definition.lifetimes.created.call(miniWrapper);
  definition.observers.captchaId.call(miniWrapper, 'fixture-mini-id');
  const { Captcha } = loadSource(source('platform/captcha.weapp.tsx'), {
    '@tarojs/taro': { __esModule: true, default: taro },
    react: { forwardRef: (fn: unknown) => fn, useLayoutEffect() {}, useRef: () => ({ current: undefined }),
      useImperativeHandle: (ref: typeof bridge, factory: () => typeof bridge.current) => { ref.current = factory(); } },
    'react/jsx-runtime': runtime,
  });
  native = Captcha({ config }, bridge);

  const components = { View: 'View', Text: 'Text', Input: 'Input', Checkbox: 'Checkbox', Image: 'Image' };
  const { AuthPage } = loadSource(source('pages/login/index.tsx'), {
    '@tarojs/taro': { __esModule: true, default: taro, useLoad: (fn: typeof onLoad) => { onLoad = fn; },
      useDidShow: (fn: typeof onShow) => { onShow = fn; } },
    '@tarojs/components': components,
    '../../platform/console-session': {},
    '../../platform/button': { Button: 'Button' }, '../../components/ui': { Notice: 'Notice' }, '../../platform/captcha': { Captcha: 'Captcha' },
    '../../assets/auth/eye.png': '', '../../assets/auth/eye-off.png': '', '../../generated/auth-logo.json': '',
    '../../domain/locale': { apiMessage: (text: string) => text },
    react: {
      useEffect() {},
      useRef(initial: unknown) { const slot = position++; return hooks[slot] ??= { current: initial }; },
      useState(initial: unknown) {
        const slot = position++;
        if (!(slot in hooks)) hooks[slot] = typeof initial === 'function' ? initial() : initial;
        return [hooks[slot], (next: any) => { hooks[slot] = typeof next === 'function' ? next(hooks[slot]) : next; }];
      },
    },
    'react/jsx-runtime': runtime,
  }, { API_ORIGIN: fixtureOrigin || 'https://fixture.invalid', Date: FixtureDate });

  function* elements(node: unknown): Iterable<Element> {
    if (Array.isArray(node)) {
      for (const item of node) yield* elements(item);
    } else if (node && typeof node === 'object' && 'props' in node) {
      const element = node as Element;
      yield element;
      yield* elements(element.props.children);
    }
  }
  function screen() {
    position = 0;
    const view = [...elements(AuthPage())];
    const captcha = view.find(node => node.type === 'Captcha');
    if (captcha) captcha.props.ref.current = bridge.current;
    return view;
  }
  function get(selector: (node: Element) => boolean) {
    const node = screen().find(selector);
    assert.ok(node, 'mini-program control was not rendered');
    return node.props;
  }
  function input(name: string, value: string) { get(node => node.props.name === name).onInput({ detail: { value } }); }
  function button(className: string) { get(node => node.type === 'Button' && node.props.className === className).onClick(); }
  function consent() { get(node => node.type === 'Checkbox').onClick(); }
  async function until(condition: () => boolean) {
    for (let i = 0; i < 150; i++) {
      if (condition()) return;
      await new Promise(resolve => setTimeout(resolve, 20));
    }
    assert.fail('mini-program action did not finish');
  }
  async function open(options: Record<string, string>) {
    sessions.delete('token'); hooks = [];
    screen(); onLoad(options);
    await until(() => screen().some(node => node.type === 'Captcha'));
  }
  async function sms(purpose: string, fallback: string) {
    if (!fixtureOrigin) return fallback;
    const url = new URL('/fixture/sms', fixtureOrigin);
    url.searchParams.set('phone', phone);
    url.searchParams.set('purpose', purpose);
    for (let i = 0; i < 100; i++) {
      const result = await fetch(url);
      if (result.ok) return (await result.json()).code as string;
      await new Promise(resolve => setTimeout(resolve, 20));
    }
    assert.fail('Go fixture did not deliver a mini-program code');
  }

  const expectedProof = { provider: 'yidun', token: 'fixture-human-proof', metadata: { captcha_id: 'fixture-mini-id' } };
  await open({});
  assert.ok(screen().some(node => node.props.className === 'page auth-page auth-register'));
  assert.equal(get(node => node.props.name === 'identifier').focus, true);
  consent();
  assert.ok(screen().every(node => node.props.name !== 'password' && node.props.name !== 'code'));
  input('identifier', '+12025550123');
  button('auth-submit');
  assert.ok(screen().some(node => node.props.children === '请输入中国大陆手机号，其他地区请使用邮箱'));
  assert.equal(calls.length, 0);
  input('identifier', '0086 ' + phone.slice(3));
  miniWrapper.onError({ currentTarget: { dataset: { generation: 0 } }, detail: { message: 'fixture init error' } });
  assert.equal(challenges, 0);
  button('auth-submit');
  await until(() => calls.length === 1);
  assert.deepEqual(openedGenerations, [1]);
  assert.deepEqual(openedMethods, ['popup']);
  assert.deepEqual(JSON.parse(JSON.stringify(calls[0].body)), { phone, captcha: expectedProof });
  await until(() => screen().some(node => node.props.children === '验证码请求已受理，请留意短信'));
  assert.equal(get(node => node.props.className === 'auth-destination').children, phone.slice(3, 6) + '****' + phone.slice(-4));
  assert.equal(get(node => node.props.name === 'code').placeholder, '6 位数字');
  assert.equal(get(node => node.props.name === 'code').focus, true);
  const registerCode = await sms('registration', '012345');
  input('code', registerCode === '111111' ? '222222' : '111111');
  button('auth-submit');
  await until(() => screen().some(node => node.props.children === '验证码错误或已过期'));
  assert.ok(screen().every(node => node.props.name !== 'password'));
  input('code', registerCode);
  button('auth-submit');
  await until(() => screen().some(node => node.props.name === 'password'));
  assert.equal(get(node => node.props.name === 'password').focus, true);
  input('password', 'weapp-password'); input('confirm', 'weapp-password');
  button('auth-submit');
  await until(() => departures.length === 1);

  appLanguage = 'en_GB';
  await open({});
  assert.ok(screen().some(node => node.props.className === 'page auth-page auth-login'));
  assert.equal(get(node => node.props.name === 'identifier').value, phone.slice(3));
  assert.ok(screen().every(node => !['auth-email', 'auth-phone'].includes(node.props.id)));
  assert.equal(get(node => node.props.name === 'identifier').placeholder, 'Enter your account');
  consent(); input('identifier', '+12025550123'); input('password', 'weapp-password');
  button('auth-submit');
  assert.ok(screen().some(node => node.props.children === 'Enter a valid account.'));
  assert.equal(calls.length, 4);
  input('identifier', phone);
  button('auth-submit');
  await until(() => departures.length === 2);
  assert.deepEqual(openedMethods, ['popup', 'verify']);

  await open({ mode: 'reset', channel: 'phone' });
  assert.ok(screen().some(node => node.props.children === 'Reset password'));
  appLanguage = 'zh_CN';
  await open({ mode: 'reset', channel: 'phone' });
  assert.equal(get(node => node.props.className === 'auth-inline-button').disabled, true);
  now += 61000;
  input('identifier', phone); button('auth-inline-button');
  await until(() => calls.length === 6 && !get(node => node.props.className === 'auth-submit').disabled);
  assert.deepEqual(openedMethods.slice(2), ['verify', 'popup']);
  assert.deepEqual(openedGenerations.slice(2), [3, 3]);
  assert.deepEqual(JSON.parse(JSON.stringify(calls[5].body)), { phone, captcha: expectedProof });
  input('code', await sms('password_reset', '123456'));
  input('password', 'weapp-new-password'); input('confirm', 'weapp-new-password');
  button('auth-submit');
  await until(() => screen()[0].props.className === 'page auth-page auth-login');
  assert.equal(get(node => node.props.name === 'identifier').value, phone.slice(3));
  const beforeRejectedLogin = challenges;
  consent(); input('password', 'weapp-password'); button('auth-submit');
  await until(() => screen().some(node => node.props.children === '账号或密码凭证无效'));
  assert.equal(challenges, beforeRejectedLogin + 1);
  input('password', 'weapp-new-password'); button('auth-submit');
  await until(() => departures.length === 3);
  assert.equal(challenges, beforeRejectedLogin + 2);
  assert.ok(openedGenerations.at(-1)! > openedGenerations.at(-2)!, '401 后用新插件实例完成二次验证');
  assert.deepEqual(calls.map(call => [call.path.split('/phone')[1], call.status]), [
    ['/send-code', 200], ['/register/verify-code', 400], ['/register/verify-code', 200], ['/register', 200], ['/login', 200], ['/password-reset/send-code', 200],
    ['/password-reset', 200], ['/login', 401], ['/login', 200],
  ]);
  await open({});
  consent(); input('identifier', 'legacy@example.test'); input('password', 'legacy-password');
  button('auth-submit');
  await until(() => departures.length === 4);
  assert.equal(calls.at(-1)?.path, '/v1/user/login');
  assert.deepEqual(JSON.parse(JSON.stringify(calls.at(-1)?.body)), {
    email: 'legacy@example.test', password: 'legacy-password', captcha: expectedProof,
  });
  await open({});
  assert.equal(get(node => node.props.name === 'identifier').value, 'legacy@example.test');

  app.pendingDeviceShare = 'test-share-token';
  await open({ device_share: '1' });
  get(node => node.type === 'Button' && node.props.className === 'auth-tab' && node.props.children?.[0] === '注册').onClick();
  assert.equal(get(node => node.props.name === 'identifier').placeholder, '邮箱或手机号');
  assert.equal(get(node => node.props.name === 'identifier').nativeProps['aria-label'], '账号');
  input('identifier', phone);
  screen();
  appLanguage = 'en_GB'; onShow();
  assert.equal(get(node => node.props.name === 'identifier').value, '');
  assert.equal(get(node => node.props.name === 'identifier').placeholder, 'Enter your email address');
  assert.ok(screen().some(node => node.props.className === 'auth-label' && node.props.children === 'Email'));
  const priorProofs = challenges;
  const priorCalls = calls.length;
  consent(); input('identifier', phone); button('auth-submit');
  assert.ok(screen().some(node => node.props.children === 'Enter a valid email address.'));
  assert.equal(challenges, priorProofs);
  assert.equal(calls.length, priorCalls);
  assert.ok(screen().every(node => node.props.name !== 'code'));
  input('identifier', 'english@example.test'); button('auth-submit');
  await until(() => screen().some(node => node.props.className === 'auth-label' && node.props.children === 'Code'));
  assert.equal(get(node => node.props.name === 'code').placeholder, '6 digits');
  const emailCode = fixtureOrigin
    ? (await (await fetch(new URL('/fixture/email?email=english%40example.test', fixtureOrigin))).json()).code
    : '012345';
  input('code', emailCode); button('auth-submit');
  await until(() => screen().some(node => node.props.name === 'password'));
  input('password', 'email-password'); input('confirm', 'email-password'); button('auth-submit');
  await until(() => departures.length === 5);
  assert.equal(departures.at(-1), '/pages/device-share/index');
  delete app.pendingDeviceShare;
  assert.deepEqual(calls.slice(priorCalls).map(call => [call.path, call.language]), [
    ['/v1/user/send-code', 'en-GB'], ['/v1/user/register/verify-code', 'en-GB'], ['/v1/user/register', 'en-GB'],
  ]);
  await open({});
  assert.ok(screen().some(node => node.props.className === 'page auth-page auth-login'));
  assert.equal(get(node => node.props.name === 'identifier').value, 'english@example.test');

  sessions.clear();
  sessions.set('last-successful-login-email', 'legacy@example.test');
  await open({});
  assert.ok(screen().some(node => node.props.className === 'page auth-page auth-login'));
  assert.equal(get(node => node.props.name === 'identifier').value, 'legacy@example.test');

  sessions.clear();
  await open({ tab: 'login' });
  assert.ok(screen().some(node => node.props.className === 'page auth-page auth-login'));
  assert.equal(screen().some(node => String(node.props.children).includes('Scan device invite')), false);

  sessions.clear();
  appLanguage = 'zh_CN';
  await open({ tab: 'login' });
  assert.equal(screen().some(node => String(node.props.children).includes('扫码领取设备')), false);
  app.pendingDeviceShare = 'test-share-token';
  await open({ device_share: '1' });
  assert.ok(screen().some(node => node.props.className === 'page auth-page auth-login'));
  consent(); input('identifier', 'legacy@example.test'); input('password', 'legacy-password');
  button('auth-submit');
  await until(() => departures.length === 6);
  assert.equal(departures.at(-1), '/pages/device-share/index');
  assert.equal(app.pendingDeviceShare, 'test-share-token');

  if (fixtureOrigin) return;
  delete app.pendingDeviceShare;
  const see = (copy: string) => until(() => screen().some(node => node.props.children === copy));
  const follow = (copy: string) => get(node => node.type === 'Button' && node.props.children === copy).onClick();
  for (const identity of ['registered@example.test', '19900000101']) {
    accountStatus = 'registered';
    await open({ tab: 'register' });
    input('identifier', identity); consent(); button('auth-submit');
    await see('验证账号');
    input('code', '012345'); button('auth-submit');
    await see('该帐号已注册，请直接登录');
    follow('去登录');
    assert.equal(get(node => node.props.name === 'identifier').value, identity);
    consent(); input('password', 'wrong-password'); button('auth-submit');
    await see('账号或密码凭证无效');
  }
  for (const identity of ['unregistered@example.test', '19900000102']) {
    accountStatus = 'missing';
    await open({ tab: 'login' });
    input('identifier', identity); consent(); input('password', 'correct-password'); button('auth-submit');
    await see('账号或密码凭证无效');
    follow('忘记密码？');
    assert.equal(departures.at(-1), '/pages/forgot-password/index');
    await open({ mode: 'reset' });
    assert.equal(get(node => node.props.name === 'identifier').value, identity);
    button('auth-inline-button');
    await see(identity.includes('@') ? '验证码请求已受理，请留意邮箱' : '验证码请求已受理，请留意短信');
    input('password', 'new-password'); input('confirm', 'new-password');
    input('code', '111111'); button('auth-submit');
    await see('验证码错误或已过期');
    input('code', '012345'); button('auth-submit');
    await see('该帐号尚未注册，请先注册');
    follow('去注册');
    assert.equal(departures.at(-1), '/pages/register/index');
    await open({ tab: 'register' });
    assert.equal(get(node => node.props.name === 'identifier').value, identity);
    assert.ok(get(node => node.props.className === 'auth-submit').disabled);
  }
  for (const identity of ['disabled@example.test', '19900000103']) {
    accountStatus = 'disabled';
    await open({ tab: 'login' });
    input('identifier', identity); consent(); input('password', 'wrong-password'); button('auth-submit');
    await see('账号或密码凭证无效');
    input('password', 'correct-password'); button('auth-submit');
    await see('帐号已停用，请联系管理员');
    await open({ mode: 'reset' });
    input('identifier', identity); button('auth-inline-button');
    await see(identity.includes('@') ? '验证码请求已受理，请留意邮箱' : '验证码请求已受理，请留意短信');
    input('password', 'new-password'); input('confirm', 'new-password');
    input('code', '012345'); button('auth-submit');
    await see('帐号已停用，请联系管理员');
  }

  accountStatus = undefined;
  const bind = { device_bind: '1' };
  app.pendingDeviceBind = { prefill: { kind: 'code', code: '001234' }, createdAt: now };
  previousRoute = 'pages/bind/index';
  await open(bind);
  consent(); input('identifier', 'legacy@example.test'); input('password', 'legacy-password');
  button('auth-submit');
  await until(() => departures.at(-1) === 'back');
  previousRoute = 'pages/forgot-password/index';
  for (const identity of ['bind@example.test', '19900000109', 'reset-bind@example.test']) {
    if (identity.startsWith('reset')) {
      accountStatus = 'missing';
      await open(bind);
      input('identifier', identity); follow('忘记密码？');
      assert.equal(departures.at(-1), '/pages/forgot-password/index?device_bind=1');
      await open({ ...bind, mode: 'reset' });
      input('password', 'reset-password'); input('confirm', 'reset-password');
      input('code', '012345'); button('auth-submit');
      await see('该帐号尚未注册，请先注册');
      follow('去注册');
      assert.equal(departures.at(-1), '/pages/register/index?device_bind=1');
      accountStatus = undefined;
    }
    const before = departures.length;
    await open({ ...bind, tab: 'register' });
    input('identifier', identity); consent(); button('auth-submit');
    await see('验证账号');
    input('code', '012345'); button('auth-submit');
    await see('设置密码');
    input('password', 'bind-password'); input('confirm', 'bind-password'); button('auth-submit');
    await until(() => departures.length > before);
    assert.equal(departures.at(-1), '/pages/bind/index');
  }
});
