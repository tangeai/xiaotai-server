import assert from 'node:assert/strict';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import { ApiError } from '../src/domain/http.ts';
import { loadSource } from './helpers/load-source.ts';

const tick = () => new Promise<void>(resolve => setImmediate(resolve));
const jsx = (type: unknown, props: any) => ({ type, props });
const common = {
  'react/jsx-runtime': { jsx, jsxs: jsx },
  '@tarojs/components': { Input: 'input', Text: 'text', View: 'view', Switch: 'switch', Button: 'button' },
  '../../components/ui': { Action: 'action', Notice: 'notice', DevicePageHeading: 'heading' },
};
function nodes(value: any): any[] {
  if (!value || typeof value !== 'object') return [];
  if (Array.isArray(value)) return value.flatMap(nodes);
  return [value, ...nodes(value.props?.children)];
}

function recognition(guest: boolean, restricted: boolean) {
  const device = { device_id: 'example', share_id: guest ? '42' : undefined };
  const scheme = (pipeline: string, name: string, owner_only = false) =>
    ({ pipeline, scheme_id: name, scheme_version: 1, name, owner_only });
  const sound = scheme('audio_direct', '声音');
  const image = scheme('image_batch_llm', '图片', restricted);
  const meeting = scheme('audio_asr_llm', '会议', restricted);
  const catalog = [sound, image, meeting, scheme('audio_direct', '仅主人', true)];
  const config = { policy: { enabled: true, revision: 7, monthly_limit: 100 }, usage: { used: 1, audio_seconds: 80 }, schemes: [sound] };
  const writes: any[] = [];
  const page = loadSource(fileURLToPath(new URL('../src/pages/recognition/index.tsx', import.meta.url)), {
    ...common,
    react: { useState: () => [false, () => {}] },
    '@tarojs/taro': {},
    '../../components/recognition-reminders': { RecognitionReminders: 'reminders' },
    '../../components/recognition-types': { RecognitionTypes: 'types' },
    '../../components/recognition-ui.css': {},
    '../../hooks/device-workspace': { useDeviceWorkspace: (_: unknown, shared: boolean) => {
      assert.equal(shared, true);
      return { device, value: { config, catalog }, run: (fn: () => Promise<void>) => fn(), commit() {} };
    } },
    '../../services/device-events': { devicesChanged() {} },
    '../../services/api': { request: async (path: string, method: string, body: any) => {
      assert.equal(path, '/v1/recognition/devices/example/config');
      assert.equal(method, 'PUT');
      writes.push(body);
      return config;
    } },
  });
  const tree = nodes(page.default());
  const switches = tree.filter(n => n.type === 'switch').map(n => n.props);
  return { tree, switches, writes };
}

test('访客能启用可分享的会议和识图，保留其他选择和配置版本', async () => {
  const { tree, switches, writes } = recognition(true, false);
  assert.equal(tree.find(n => n.type === 'reminders').props.shared, true);
  assert.ok(tree.some(n => n.props.children === '会议录音累计时长'));
  assert.equal(tree.find(n => n.type === 'types').props.catalog.length, 1);
  assert.deepEqual(switches.map(s => s.ariaLabel), ['会议', '图片']);
  for (const s of switches) s.onChange({ detail: { value: true } });
  await tick();
  assert.deepEqual(writes.map(w => Array.from(w.schemes, (s: any) => s.scheme_id)), [['声音', '会议'], ['声音', '图片']]);
  assert.ok(writes.every(w => w.expected_revision === 7 && w.enabled));
});

test('旧服务标为仅主人时，访客没有会议和识图开关，主人仍可管理', () => {
  const guest = recognition(true, true);
  assert.equal(guest.switches.length, 0);
  assert.ok(!guest.tree.some(n => n.props.children === '会议录音累计时长'));
  const owner = recognition(false, true);
  assert.equal(owner.switches.length, 2);
  assert.equal(owner.tree.find(n => n.type === 'reminders').props.shared, false);
});

function fixture() {
  let cursor = 0, mount = () => {};
  const state: unknown[] = [];
  const react = {
    useState(initial: unknown) {
      const i = cursor++;
      if (i >= state.length) state[i] = initial;
      return [state[i], (value: unknown) => { state[i] = value; }];
    },
    useEffect(fn: () => void) { mount = fn; },
    useRef(current: unknown) { const i = cursor++; if (i >= state.length) state[i] = { current }; return state[i]; },
  };
  return { react, mount: () => mount(), render: (fn: () => any) => { cursor = 0; return nodes(fn()); } };
}

function reminders(platform: string, deny?: 'GET' | 'PUT') {
  const hooks = fixture();
  let account = 'guest';
  const methods: string[] = [];
  const component = loadSource(fileURLToPath(new URL('../src/components/recognition-reminders.tsx', import.meta.url)), {
    ...common, react: hooks.react,
    './alarm-subscription': { DeviceAlarm: 'device-alarm' },
    './ui': { Action: 'button', Notice: 'notice' },
    '../services/api': { token: () => account, ApiError, errorText: String,
      request: async (path: string, method = 'GET') => {
        assert.equal(path, '/v1/push/user/preferences/device%2Fa/alarm');
        methods.push(method);
        if (method === deny) throw new ApiError(40300, '无权访问此设备');
        return { interval_seconds: 90 };
      } },
  }, { process: { env: { TARO_ENV: platform } } });
  const render = () => hooks.render(() => component.RecognitionReminders({ device: 'device/a', enabled: true, shared: true }));
  assert.equal(render().some(n => n.type === 'device-alarm'), false);
  hooks.mount();
  return { methods, render, changeAccount: () => { account = 'next'; } };
}

for (const platform of ['weapp', 'h5']) {
  test(platform + ' 访客先读取本人提醒偏好，授权只在小程序内展示，切换账号不提交旧编辑', async () => {
    const { render, methods, changeAccount } = reminders(platform);
    await tick();
    assert.equal(render().some(n => n.type === 'device-alarm'), platform === 'weapp');
    const field = render().find(n => n.type === 'input').props;
    assert.equal(field.value, '90');
    field.onInput({ detail: { value: '120' } });
    changeAccount();
    field.onBlur();
    assert.deepEqual(methods, ['GET']);
    assert.equal(render().length, 0);
  });
}

test('旧服务拒绝访问时不准备访客订阅会话', async () => {
  const { render, methods } = reminders('weapp', 'GET');
  await tick();
  assert.deepEqual(methods, ['GET']);
  assert.equal(render().length, 0);
});

test('访客保存提醒间隔时被撤销分享，停止后续写入并收起授权', async () => {
  const { render, methods } = reminders('weapp', 'PUT');
  await tick();
  const field = render().find(n => n.type === 'input').props;
  field.onInput({ detail: { value: '120' } });
  field.onBlur();
  field.onInput({ detail: { value: '180' } });
  await tick();
  assert.deepEqual(methods, ['GET', 'PUT']);
  assert.equal(render().length, 0);
});

test('通知详情回查收到的分享，并保留进入同一设备的设置入口', async () => {
  const hooks = fixture();
  const navigation: string[] = [];
  let enter = () => {};
  const page = loadSource(fileURLToPath(new URL('../src/pages/notifications/index.tsx', import.meta.url)), {
    ...common, react: hooks.react,
    '@tarojs/taro': { __esModule: true, useLoad: (fn: (opt: any) => void) => { enter = () => fn({ ref: 'demo' }); },
      default: { navigateTo: ({ url }: { url: string }) => { navigation.push(url); } } },
    '../../services/device-directory': { readDevices: async () => [] },
    '../../services/api': { token: () => 'guest', ApiError, errorText: String,
      request: async (path: string) => {
        if (path === '/v1/push/user/references/demo') return { device_id: 'device/a' };
        assert.equal(path, '/v1/user/device/shares');
        return [{ device_id: 'device/a', device_name: '共享设备', status: 1, share_id: '42' }];
      } },
  });
  hooks.render(page.default); enter(); await tick();
  const tree = hooks.render(page.default);
  assert.ok(tree.some(n => n.props.children === '共享设备'));
  tree.find(n => n.props.children === '调整提醒设置').props.onClick();
  assert.deepEqual(navigation, ['/pages/recognition/index?device_id=device%2Fa']);
});
