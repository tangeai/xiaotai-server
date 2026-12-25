import assert from 'node:assert/strict';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import { loadSource } from './helpers/load-source.ts';

function harness() {
  const storage = new Map<string, string>([['token', 'account-A']]);
  const calls: any[] = [], redirects: any[] = [], pending: { resolve(value: unknown): void; reject(error: unknown): void }[] = [];
  const taro = { getStorageSync: (key: string) => storage.get(key) || '', setStorageSync: (key: string, value: string) => { storage.set(key, value); }, removeStorageSync: (key: string) => { storage.delete(key); },
    request: (options: unknown) => { calls.push(options); return new Promise((resolve, reject) => pending.push({ resolve, reject })); },
    reLaunch: (options: unknown) => { redirects.push(options); return new Promise(() => {}); } };
  const api = loadSource(fileURLToPath(new URL('../src/services/api.ts', import.meta.url)), { '@tarojs/taro': { __esModule: true, default: taro } }, { API_ORIGIN: 'https://fixture.invalid' });
  return { api, calls, redirects, pending, session: () => storage.get('token') || '', storage, taro };
}
test('公共接口不发送 JWT，业务接口发送当前 JWT，所有请求有超时', async () => {
  const h = harness(); const publicRequest = h.api.request('/v1/config/captcha');
  assert.equal(h.calls[0].header.Authorization, undefined); assert.equal(h.calls[0].timeout, 15000);
  h.pending[0].resolve({ statusCode: 200, data: { code: 200, data: { enabled: false } } }); await publicRequest;
  const protectedRequest = h.api.request('/v1/user/me');
  assert.equal(h.calls[1].header.Authorization, 'Bearer account-A');
  h.pending[1].resolve({ statusCode: 200, data: { code: 200, data: {} } }); await protectedRequest;
});
test('旧账号响应不能回写新账号；旧 401 不能踢出新账号', async () => {
  const h = harness(); const staleSuccess = h.api.request('/v1/user/me'); const stale401 = h.api.request('/v1/user/device/list');
  h.api.signIn('account-B');
  h.pending[0].resolve({ statusCode: 200, data: { code: 200, data: { email: 'old@example.invalid' } } });
  await assert.rejects(staleSuccess, (e: any) => e.code === -2);
  h.pending[1].resolve({ statusCode: 401, data: { code: 401, msg: '登录已过期' } });
  await assert.rejects(stale401); assert.equal(h.session(), 'account-B'); assert.equal(h.redirects.length, 0);
});
test('手机号认证接口使用公开请求，密码错误不会清除已有会话', async () => {
  const h = harness();
  const tried = h.api.request('/v1/user/phone/login', 'POST', { phone: '+8619900000123' });
  assert.equal(h.calls[0].header.Authorization, undefined);
  h.pending[0].resolve({ statusCode: 401, data: { code: 4091, msg: '账号或密码凭证无效' } });
  await assert.rejects(tried, (error: any) => error.code === 4091);
  assert.equal(h.session(), 'account-A');
  assert.equal(h.redirects.length, 0);
});
test('并发 JWT 过期只跳转一次，业务权限拒绝不清除登录', async () => {
  const h = harness(); const denied = h.api.request('/v1/user/me');
  h.pending[0].resolve({ statusCode: 403, data: { code: 40300, msg: '无权访问' } });
  await assert.rejects(denied); assert.equal(h.session(), 'account-A');
  const first = h.api.request('/v1/user/me'), second = h.api.request('/v1/user/device/list');
  for (const p of h.pending.slice(1)) p.resolve({ statusCode: 401, data: { code: 401, msg: '登录已过期' } });
  await Promise.all([assert.rejects(first), assert.rejects(second)]);
  assert.equal(h.redirects.length, 1); assert.equal(h.session(), '');
});
test('HTTP 200 的业务冲突保持失败，且不会自动重试写入', async () => {
  const h = harness(); const result = h.api.request('/v1/call/group/web/device/test/join', 'POST', { room_code: '001234' });
  h.pending[0].resolve({ statusCode: 200, data: { code: 40923, msg: '已在其他房间' } });
  await assert.rejects(result, (e: any) => e.code === 40923); assert.equal(h.calls.length, 1);
});

test('成功登录记住账号，退出仍保留；失败的登录请求不覆盖已记住的账号', async () => {
  const h = harness();
  assert.equal(h.api.rememberedAccount(), '');
  h.api.signIn('fixture-token', ' first@example.invalid ');
  assert.equal(h.api.rememberedAccount(), 'first@example.invalid');
  h.api.signOut();
  assert.equal(h.session(), '');
  assert.equal(h.api.rememberedAccount(), 'first@example.invalid');
  assert.equal(h.api.hasSuccessfulLogin(), true);
  const failed = h.api.request('/v1/user/login', 'POST', { email: 'wrong@example.invalid', password: 'fixture-only' });
  h.pending[0].resolve({ statusCode: 401, data: { code: 401, msg: '账号或密码错误' } });
  await assert.rejects(failed);
  assert.equal(h.api.rememberedAccount(), 'first@example.invalid');
  h.api.signIn('next-token', '19900000123');
  assert.equal(h.api.rememberedAccount(), '19900000123');
  assert.deepEqual([...h.storage.keys()].sort(), ['has-successful-login', 'last-successful-login-account', 'token']);
});

test('账号缓存读取失败时使用空值，写入失败不影响成功登录', () => {
  const h = harness();
  h.taro.getStorageSync = () => { throw new Error('storage unavailable'); };
  assert.equal(h.api.rememberedAccount(), '');
  const set = h.taro.setStorageSync;
  h.taro.setStorageSync = (key: string, value: string) => {
    if (key === 'last-successful-login-account') throw new Error('storage full');
    set(key, value);
  };
  assert.doesNotThrow(() => h.api.signIn('new-session', 'test@example.invalid'));
  assert.equal(h.session(), 'new-session');
});

for (const endpoint of ['bind', 'bind-by-id']) test(`${endpoint} 限流时保留登录并显示重试提示`, async () => {
  const h = harness();
  const pending = h.api.request('/v1/user/device/' + endpoint, 'POST', {});
  h.pending[0].resolve({ statusCode: 429, data: { code: 429, msg: '请求过于频繁，请稍后重试' } });
  await assert.rejects(pending, (e: any) => e.code === 429 && h.api.errorText(e) === '请求过于频繁，请稍后重试');
  assert.equal(h.session(), 'account-A');
  assert.equal(h.redirects.length, 0);
  assert.equal(h.calls.length, 1);
});

for (const path of ['/v1/ai/device-roles/summaries', '/v1/recognition/devices/summaries']) {
  test('小程序仅对 Gin 原始纯文本 404 降级 ' + path, async () => {
    const h = harness();
    const raw = '404 page not found';
    const plain = { 'Content-Type': 'text/plain; charset=utf-8' };
    const cases: [number, unknown, Record<string, string> | undefined, boolean][] = [
      [404, raw, plain, true],
      [404, raw, { 'cOnTent-TyPe': '  TeXt/PLain  ; charset=UTF-8; x=y' }, true],
      [404, raw, { 'content-type': 'text/plain' }, true],
      [404, raw, undefined, false], [404, raw, {}, false],
      ...['text/html', 'application/json', 'text/plainx', 'text/plain, text/html'].map(
        type => [404, raw, { 'Content-Type': type }, false] as [number, string, Record<string,string>, boolean]),
      [404, JSON.stringify(raw), plain, false], [404, raw + '\n', plain, false],
      [404, '{"code":40400}', plain, false], [404, { code: 40400 }, plain, false],
      [403, raw, plain, false], [502, raw, plain, false], [401, raw, plain, false],
    ];
    for (const [statusCode, data, header, missing] of cases) {
      const op = h.api.request(path, 'POST', {});
      assert.equal(h.calls.at(-1).dataType, 'text');
      h.pending.shift()!.resolve({ statusCode, data, header });
      await assert.rejects(op, e => (e instanceof h.api.MissingRoute) === missing, JSON.stringify(header));
    }
  });
}
