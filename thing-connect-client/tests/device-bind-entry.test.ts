import assert from 'node:assert/strict';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import { parseWeChatBindQR, parseBindQueryString } from '../src/domain/device-bind.ts';
import { loadSource } from './helpers/load-source.ts';

const origin = 'https://xiaotai.chat';
const link = origin + '/bind/qr/open';
const q = encodeURIComponent(link + '?code=012345');
const source = (name: string) => fileURLToPath(new URL('../src/' + name, import.meta.url));
const code = { kind: 'code', code: '012345' };

test('WeChat decodes q once and matches the complete origin and path', () => {
  assert.deepEqual(parseWeChatBindQR(q, origin + '/'), code);
  assert.deepEqual(parseWeChatBindQR(encodeURIComponent(origin + '/bind?device_id=tirz00000001#code=123456'), origin),
    { kind: 'device', deviceId: 'TIRZ00000001' });
  for (const bad of [encodeURIComponent(q), '%zz', link.replace('https:', 'http:'), link.replace('.chat', '.chat.evil'),
    link.replace('xiaotai', 'user@xiaotai'), link.replace('.chat', '.chat:444'), link + '/', link + 'other']) {
    assert.equal(parseWeChatBindQR(bad, origin), null);
  }
  for (const raw of ['code&code=012345', 'code=bad&device_id=TIRZ00000001', 'device_id=TIRZ00000001&device_id',
    'code=%30%31%32%33%34%35', 'code=１２３４５６', 'code=012345&' + 'x'.repeat(2040), 'code=012345&' + '字'.repeat(700)]) {
    assert.deepEqual(parseBindQueryString(raw), { kind: 'blank' });
  }
  assert.deepEqual(parseBindQueryString('note=code=1&code=012345'), code);
});

test('pending entries exclude each other, expire and are consumed once', async () => {
  const app: Record<string, any> = {};
  let now = 1000000;
  const urls: string[] = [];
  let result = link + '?code=012345';
  const state = loadSource(source('platform/share-scan.ts'), {
    '@tarojs/taro': { getApp: () => app, scanCode: async () => ({ result }),
      navigateTo: async ({ url }: { url: string }) => { urls.push(url); } },
  }, { Date: { now: () => now }, SHARE_WEB_ORIGIN: origin });
  state.setScannedShare('invite');
  state.setPendingBind(code);
  assert.equal(state.activeScannedShare(), false);
  now += 600000;
  assert.equal(state.peekPendingBind(), code);
  now++;
  assert.equal(state.peekPendingBind(), null);
  assert.equal(app.pendingDeviceBind, undefined);
  state.setPendingBind(code);
  now -= 60001;
  assert.equal(state.consumePendingBind(), null);
  state.setPendingBind(code);
  state.setScannedShare('invite');
  assert.equal(state.peekPendingBind(), null);
  state.setPendingBind(code);
  assert.equal(state.consumePendingBind(), code);
  assert.equal(state.consumePendingBind(), null);
  await state.scanDeviceShare();
  result = link + '?device_id=tirz00000001';
  await state.scanDeviceShare();
  result = link + '?code=bad';
  await state.scanDeviceShare();
  result = 'https://other.example/bind/qr/open?device_id=TIRZ00000001';
  await assert.rejects(state.scanDeviceShare(), { code: -1, message: '请扫描分享二维码、绑定二维码或设备二维码' });
  assert.deepEqual(urls, ['/pages/bind/index?code=012345', '/pages/bind/index?device_id=TIRZ00000001', '/pages/bind/index']);
});

function launch(signedIn: boolean, app: Record<string, any> = {}) {
  const routes: string[] = [], calls: string[] = [];
  let load!: (options: Record<string, string>) => void, show!: () => void, unload!: () => void;
  let position = 0;
  const hooks: any[] = [];
  const jsx = (type: string, props: any) => ({ type, props });
  const navigate = async ({ url }: { url: string }) => { routes.push(url); };
  const { default: Bind } = loadSource(source('pages/bind/index.tsx'), {
    '@tarojs/taro': { __esModule: true, default: {
      getApp: () => app, navigateTo: navigate, switchTab: navigate, getCurrentPages: () => [{}], showToast() {},
      scanCode: async () => ({ result: link + '?code=012345' }),
    }, useLoad: (fn: typeof load) => { load = fn; }, useDidShow: (fn: typeof show) => { show = fn; },
    useUnload: (fn: typeof unload) => { unload = fn; } },
    '@tarojs/components': {}, 'react/jsx-runtime': { jsx, jsxs: jsx },
    react: { useEffect() {}, useRef(current: unknown) { return hooks[position++] ??= { current }; },
      useState(value: unknown) {
        const index = position++;
        return [hooks[index] ??= value, (next: unknown) => { hooks[index] = next; }];
      } },
    '../../components/ui': { Action: 'Action', Field: 'Field' }, '../../components/code-input': { CodeInput: 'CodeInput' },
    '../../platform/translate': { tr: (s: string) => s, usePageLanguage() {} },
    '../../services/api': { token: () => signedIn, request: async (path: string) => { calls.push(path); }, errorText: String },
    '../../services/device-events': { devicesChanged() {} },
  }, { SHARE_WEB_ORIGIN: origin });
  function render() {
    position = 0;
    const nodes: any[] = [];
    function visit(node: any) {
      if (Array.isArray(node)) node.forEach(visit);
      else if (node?.props) { nodes.push(node); visit(node.props.children); }
    }
    visit(Bind());
    return nodes;
  }
  render();
  return { app, routes, calls, load, show, unload, render, signIn() { signedIn = true; } };
}

test('cancel does not loop, reLaunch preserves prefill, cold start binds only on confirmation', async () => {
  const first = launch(false);
  first.load({ q });
  first.show();
  first.show();
  assert.deepEqual(first.routes, ['/pages/login/index?device_bind=1']);
  assert.ok(first.render().some(node => node.props.children === '请先登录'));
  first.unload();
  assert.ok(first.app.pendingDeviceBind);
  const page = launch(true, first.app);
  page.load({});
  page.show();
  assert.equal(page.app.pendingDeviceBind, undefined);
  assert.equal(page.render().find(node => node.type === 'CodeInput').props.value, '012345');
  assert.deepEqual(page.calls, []);
  page.render().find(node => node.type === 'Action' && node.props.children === '绑定设备').props.onClick();
  await new Promise(resolve => setImmediate(resolve));
  assert.deepEqual(page.calls, ['/v1/user/device/bind']);
  assert.deepEqual(page.routes, ['/pages/devices/index']);
});

test('direct and resumed IDs are editable and a second scan can select the code tab', async () => {
  for (const signedIn of [true, false]) {
    const page = launch(signedIn);
    page.load({ q: encodeURIComponent(link + '?device_id=tirz00000001') });
    page.signIn();
    page.show();
    assert.equal(page.render().find(node => node.type === 'Field').props.value, 'TIRZ00000001');
    page.render().find(node => node.props.children === '扫码识别').props.onClick();
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(page.render().find(node => node.type === 'CodeInput').props.value, '012345');
    assert.deepEqual(page.calls, []);
  }
});

test('browser login prefers stored protected pages and only accepts a sanitized bind fallback', () => {
  const location = { origin, search: '?next=' + encodeURIComponent('/bind?code=012345&tracking=1#ignored') };
  const sessionStorage = new Map<string, string>();
  const { afterBrowserLogin, browserAuthQuery, sanitizeBrowserReturnTarget } = loadSource(source('platform/console-session.ts'), {}, {
    URL, URLSearchParams, location,
    sessionStorage: {
      getItem: (key: string) => sessionStorage.get(key),
      removeItem: (key: string) => sessionStorage.delete(key),
    },
  });
  for (const unsafe of ['//other.test', '/\\other.test', '/login', '/bind\n', 'https://other.test/bind', '/bind?' + 'x'.repeat(251)]) {
    assert.equal(sanitizeBrowserReturnTarget(unsafe), '');
  }
  assert.equal(sanitizeBrowserReturnTarget('/bind?device_id=tirz00000001&x=1'), '/bind?device_id=TIRZ00000001');
  assert.equal(sanitizeBrowserReturnTarget('/bind?code&scan_device_id=DEV_001'), '/bind');
  assert.equal(sanitizeBrowserReturnTarget('/bind?scan_device_id=dev_001'), '/bind?scan_device_id=DEV_001');
  assert.equal(sanitizeBrowserReturnTarget('/bind?scan_device_id=x&scan_device_id=y'), '/bind');
  assert.equal(new URLSearchParams(browserAuthQuery()).get('next'), '/bind?code=012345');
  sessionStorage.set('console.return-page', '/agent?device_id=fixture');
  assert.equal(afterBrowserLogin(), '/agent?device_id=fixture');
  assert.equal(sessionStorage.size, 0);
  assert.equal(afterBrowserLogin(), '/bind?code=012345');
  location.search = '?next=' + encodeURIComponent('/device-share#' + 'A'.repeat(43));
  assert.equal(browserAuthQuery(), '');
  assert.equal(afterBrowserLogin(), '/devices');
  location.origin = 'invalid';
  assert.equal(sanitizeBrowserReturnTarget('/bind'), '');
});
