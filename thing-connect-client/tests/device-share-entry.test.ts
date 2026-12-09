import assert from 'node:assert/strict';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import { loadSource } from './helpers/load-source.ts';

const origin = 'https://xiaotai.chat';
const invitation = 'A'.repeat(43);
const link = origin + '/device-share/qr/open#' + invitation;
const source = (name: string) => fileURLToPath(new URL('../src/' + name, import.meta.url));
const settle = () => new Promise<void>(resolve => setImmediate(resolve));

test('管理分享优先使用领取状态，旧接口仍识别邮箱授权', () => {
  const { isClaimedShare } = loadSource(source('domain/device-sharing.ts'), {});
  const invite = { id: '1', expires_at: 1733702400 };
  assert.equal(isClaimedShare({ ...invite, claimed: true }), true, 'phone-only guest');
  assert.equal(isClaimedShare({ ...invite, claimed: true, recipient_email: 'guest@example.test' }), true);
  assert.equal(isClaimedShare({ ...invite, claimed: false, recipient_email: 'guest@example.test' }), false, 'explicit state wins');
  assert.equal(isClaimedShare({ ...invite, recipient_email: 'guest@example.test' }), true, 'older server');
  assert.equal(isClaimedShare(invite), false);
});

test('微信 q 仅解码一次，新旧二维码只接受指定来源和完整凭证', () => {
  const { shareLink, tokenFromShareLink, tokenFromWeChatShare } = loadSource(source('domain/device-sharing.ts'), {});
  assert.equal(shareLink(origin + '/', invitation, true), link);
  assert.equal(shareLink(origin, invitation, false), origin + '/device-share#' + invitation);
  for (const code of [link, origin + '/device-share#' + invitation]) {
    assert.equal(tokenFromShareLink(code, origin), invitation);
    assert.equal(tokenFromWeChatShare(encodeURIComponent(code), origin), invitation);
  }
  for (const invalid of [
    link.replace('https:', 'http:'),
    link.replace('xiaotai.chat', 'xiaotai.chat.example.test'),
    link.replace('xiaotai.chat', 'someone@xiaotai.chat'),
    link.replace('/open', '/other'),
    link.replace('/open', '/open?track=1'),
    link.replace('#', '?token='),
    link.split('#')[0],
    link.slice(0, -1) + 'B',
  ]) {
    assert.equal(tokenFromWeChatShare(encodeURIComponent(invalid), origin), '');
  }
  assert.equal(tokenFromWeChatShare(encodeURIComponent(encodeURIComponent(link)), origin), '');
  assert.equal(tokenFromWeChatShare('%E0%A4%A', origin), '');
});

test('只有目标站点明确确认新入口时才选择新二维码地址', async () => {
  const results = [
    { statusCode: 404, header: {} },
    { statusCode: 200, header: {} },
    { statusCode: 204, header: {} },
    { statusCode: 204, header: { 'x-thingconnect-share-qr': '1' } },
    new Error('unreachable'),
  ];
  const { supportsOrdinaryShareLink } = loadSource(source('platform/share-scan.ts'), {
    '@tarojs/taro': { __esModule: true, default: { async request(options: Record<string, unknown>) {
      assert.deepEqual({ ...options }, { url: origin + '/device-share/qr/open', method: 'HEAD', timeout: 2000 });
      const result = results.shift();
      if (result instanceof Error) throw result;
      return result;
    } } },
  });
  assert.deepEqual(await Promise.all(Array.from({ length: 5 }, () => supportsOrdinaryShareLink(origin + '/'))),
    [false, false, false, true, false]);
});

function launch(session: string) {
  const app: { pendingDeviceShare?: string } = {};
  const routes: string[] = [];
  const claims: { account: string; invitation: string }[] = [];
  let load!: (options: { q?: string }) => void;
  let resume!: () => void;
  let unload!: () => void;
  let finish!: () => void;
  function state<T>(initial: T): [T, (value: T) => void] { return [initial, () => {}]; }
  const ui = (type: unknown, props: unknown) => ({ type, props });
  const { default: DeviceShare } = loadSource(source('pages/device-share/index.tsx'), {
    '@tarojs/taro': {
      __esModule: true, default: {
        getApp: () => app,
        navigateTo: async ({ url }: { url: string }) => { routes.push(url); },
        switchTab: async ({ url }: { url: string }) => { routes.push(url); },
      },
      useLoad: (fn: typeof load) => { load = fn; },
      useDidShow: (fn: typeof resume) => { resume = fn; },
      useUnload: (fn: typeof unload) => { unload = fn; },
    },
    '@tarojs/components': {},
    react: { useRef: (current: unknown) => ({ current }), useState: state, useEffect() {} },
    'react/jsx-runtime': { jsx: ui, jsxs: ui },
    '../../components/ui': {},
    '../../platform/device-dashboard': { forgetDeviceDashboard() {} },
    '../../platform/translate': { tr: (text: string) => text, usePageLanguage() {} },
    '../../services/device-events': { devicesChanged() {} },
    '../../services/api': {
      token: () => session,
      ApiError: Error,
      errorText: String,
      request: (endpoint: string, method: string, body: { token: string }) => {
        assert.equal(endpoint, '/v1/user/device/shares/claim');
        assert.equal(method, 'POST');
        claims.push({ account: session, invitation: body.token });
        return new Promise<void>(resolve => { finish = resolve; });
      },
    },
  }, { SHARE_WEB_ORIGIN: origin });
  DeviceShare();
  return {
    app, routes, claims, load, resume, unload,
    authenticate: (account: string) => { session = account; },
    completeClaim: async () => { finish(); await settle(); },
  };
}

test('外部扫码使用当前会话领取且重复显示只提交一次', async () => {
  const page = launch('already-authenticated');
  page.load({ q: encodeURIComponent(link) });
  page.resume();
  page.resume();
  assert.deepEqual(page.claims, [{ account: 'already-authenticated', invitation }]);
  await page.completeClaim();
  assert.deepEqual(page.routes, ['/pages/devices/index']);
  assert.equal(page.app.pendingDeviceShare, undefined);
});

test('外部扫码先进入认证，领取使用登录或注册后的会话', async () => {
  const page = launch('');
  page.load({ q: encodeURIComponent(link) });
  page.resume();
  await settle();
  assert.deepEqual(page.routes, ['/pages/login/index?device_share=1']);
  assert.equal(page.claims.length, 0);
  page.resume();
  assert.equal(page.claims.length, 0);
  page.authenticate('newly-authenticated');
  page.resume();
  assert.deepEqual(page.claims, [{ account: 'newly-authenticated', invitation }]);
  await page.completeClaim();
  assert.equal(page.routes.at(-1), '/pages/devices/index');
});

test('无效外部二维码不能使用先前邀请，退出页面清理有效邀请', () => {
  const page = launch('authenticated');
  page.app.pendingDeviceShare = invitation;
  page.load({ q: '%E0%A4%A' });
  page.resume();
  assert.equal(page.claims.length, 0);
  page.load({ q: encodeURIComponent(link) });
  page.unload();
  assert.equal(page.app.pendingDeviceShare, undefined);
});
