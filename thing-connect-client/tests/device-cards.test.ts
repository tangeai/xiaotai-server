import assert from 'node:assert/strict';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import { loadSource } from './helpers/load-source.ts';

class MissingRoute extends Error {}
const rows = [{ device_id: 'a' }, { device_id: 'b', share_id: '7' }];
function harness(request: (path: string, method?: string, data?: any) => Promise<unknown>) {
  return loadSource(fileURLToPath(new URL('../src/services/device-card-states.ts', import.meta.url)), {
    './api': { request, MissingRoute },
  }).cardReader;
}

test('同一代仅合并相同在途请求，换账号、撤权重领或刷新后丢弃旧结果', async () => {
  const pending: ((value: unknown) => void)[] = [];
  const create = harness(() => new Promise(resolve => pending.push(resolve)));
  let account = 'A', generation = 1;
  const old = create(() => account === 'A' && generation === 1);
  const stale = [old(rows, assert.fail), old(rows, assert.fail), old([{ ...rows[1], share_id: '8' }], assert.fail)];
  assert.equal(pending.length, 4);
  account = 'B'; generation++;
  const fresh = create(() => true);
  const seen: any[] = [];
  const latest = fresh(rows, (_: any, state: any) => seen.push(state));
  assert.equal(pending.length, 6);
  pending.forEach(done => done([{ device_id: 'a', role_name: 'R', enabled: false }]));
  await Promise.all([...stale, latest]);
  assert.equal(seen.length, 4);
  assert.equal(seen[2].recognition, false);
  assert.equal(seen[2].roleName, 'R');
  assert.equal(seen[3].recognition, undefined);
});

test('只按缺失域回退，访客只取名称，超时与业务错误不放大请求', async () => {
  for (const failure of [new MissingRoute(), new Error('timeout'), { code: 40300 }, { code: 40400 }]) {
    const calls: string[] = [];
    const create = harness(async path => {
      calls.push(path);
      if (path.includes('recognition')) return [{ device_id: 'a', enabled: true }];
      if (path.endsWith('/summaries')) throw failure;
      if (path.endsWith('/role')) return { default_role_id: 'default' };
      if (path.endsWith('/summary')) return { role_name: 'guest' };
      return { name: 'owner' };
    });
    const state = new Map();
    const read = create(() => true);
    await read(rows, (row: any, value: any) => state.set(row.device_id, value));
    const legacy = failure instanceof MissingRoute;
    assert.equal(calls.length, legacy ? 5 : 2);
    assert.equal(state.get('a').recognition, true);
    assert.equal(state.get('b').recognition, undefined);
    assert.equal(state.get('b').roleName, legacy ? 'guest' : undefined);
    assert.equal(state.get('a').hasRole, legacy ? true : undefined);
    await read(rows, () => {});
    assert.equal(calls.filter(p => p.includes('recognition')).length, 2);
  }
});

test('独立分块，识别失败后重试，单路失败不影响角色', async () => {
  const sizes: number[] = [];
  const read = harness(async (path, _, data) => {
    sizes.push(data.devices.length);
    if (path.includes('recognition')) throw Error('timeout');
    return data.devices.map((d: any) => ({ ...d, role_name: 'R' }));
  })(() => true);
  const batch = Array.from({ length: 51 }, (_, i) => ({ device_id: String(i) }));
  const seen = new Set();
  for (let i = 0; i < 2; i++) await read(batch, (d: any, state: any) => {
    assert.equal(state.recognition, undefined);
    if (state.roleName === 'R') seen.add(d.device_id);
  });
  assert.equal(seen.size, 51);
  assert.deepEqual(sizes, [50, 50, 1, 1, 50, 50, 1, 1]);
});

test('小程序 51 台设备遇到非路由错误时按域保留未知，不发起单读', async () => {
  const devices = Array.from({ length: 51 }, (_, i) => ({ device_id: String(i) }));
  const raw = '404 page not found';
  const plain = { 'Content-Type': 'text/plain' };
  const failures = [
    { data: raw }, { data: raw, header: { 'Content-Type': 'text/html' } },
    { data: raw, header: { 'Content-Type': 'application/json' } },
    { data: raw, header: { 'content-type': 'text/plain-invalid' } },
    { data: JSON.stringify(raw), header: plain }, { data: raw + '\n', header: plain },
    { data: '{"code":40400}', header: plain }, { statusCode: 403, data: raw, header: plain },
    new Error('timeout'),
  ];
  for (const domain of ['ai', 'recognition']) {
    for (const failure of failures) {
      const calls: string[] = [];
      const taro = {
        getStorageSync: () => 'fixture',
        async request({ url, data, dataType }: any) {
          calls.push(url);
          assert.equal(dataType, 'text');
          if (url.includes('/' + domain + '/')) {
            if (failure instanceof Error) throw failure;
            return { statusCode: 404, ...failure };
          }
          const rows = data.devices.map(({ device_id }: any) =>
            domain === 'ai' ? { device_id, enabled: true } : { device_id, role_name: 'R' });
          return { statusCode: 200, data: JSON.stringify({ code: 200, data: rows }) };
        },
      };
      const { cardReader } = loadSource(fileURLToPath(new URL('../src/services/device-card-states.ts', import.meta.url)), {
        '@tarojs/taro': { __esModule: true, default: taro },
      }, { API_ORIGIN: 'https://fixture.invalid' });
      const states = new Map();
      await cardReader(() => true)(devices, (d: any, state: any) => states.set(d.device_id, state));
      assert.equal(calls.length, 4);
      assert.ok(calls.every(path => path.endsWith('/summaries')));
      assert.equal(states.size, 51);
      for (const state of states.values()) {
        assert.equal(state.hasRole, domain === 'ai' ? undefined : true);
        assert.equal(state.recognition, domain === 'recognition' ? undefined : true);
      }
    }
  }
});
