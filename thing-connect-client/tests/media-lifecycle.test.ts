import assert from 'node:assert/strict';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import { loadSource } from './helpers/load-source.ts';
import { ApiError, errorText } from '../src/domain/http.ts';

type NativeOperation = 'authorize' | 'read-authorizations' | 'login';
const flush = () => new Promise<void>(resolve => setImmediate(resolve));

function harness(platform = 'ios') {
  let event: (value: object) => void = () => {}, count = 0;
  const requests: { path: string; body: any }[] = [], navigations: string[] = [], options: any[] = [];
  const ui: any[] = [];
  let settingsOpened = 0;
  const timers = new Map<number, () => void>();
  let timerID = 0, enterOptions: object | undefined, onloadOptions: object | undefined;
  let callGate: Promise<void> | undefined;
  let dialFailure: { error: unknown } | undefined;
  let nativeGate: { operation: NativeOperation; resume?: () => void } | undefined;
  let session = 'fixture-session';
  let failNavigation = false, failHangup = false, failCancel = false;
  const hangups: string[] = [], toasts: string[] = [];
  function completeNative(operation: NativeOperation, done: () => void) {
    if (nativeGate?.operation === operation) nativeGate.resume = done;
    else done();
  }
  const plugin = {
    CALL_PAGE_PATH: 'plugin://voip/call',
    callDevice: async (value: unknown) => {
      options.push(value);
      if (callGate) await callGate;
      if (dialFailure) throw dialFailure.error;
      return { roomId: 'room-' + ++count };
    },
    forceHangUpVoip(room: string) { hangups.push(room); if (failHangup) throw new Error('hangup failed'); event({ eventName: 'cancelVoip', roomId: room }); },
    setUIConfig(config: object) { ui.push(config); },
    getPluginEnterOptions: () => enterOptions,
    getPluginOnloadOptions: () => onloadOptions,
    onVoipEvent(fn: typeof event) { event = fn; },
  };
  const api = loadSource(fileURLToPath(new URL('../src/platform/media.weapp.ts', import.meta.url)), {
    '@tarojs/taro': { __esModule: true, default: {
      getDeviceInfo: () => ({ platform }), getAccountInfoSync: () => ({ miniProgram: { appId: 'fixture-app' } }),
      login: () => new Promise(resolve => completeNative('login', () => resolve({ code: 'fixture-code' }))),
      navigateTo: async ({ url }: { url: string }) => { if (failNavigation) throw new Error('navigation failed'); navigations.push(url); }, showToast({ title }: { title: string }) { toasts.push(title); }, openSetting: async () => { settingsOpened++; },
    } },
    '../services/api': { ApiError, token: () => session, request: async (path: string, _method: string, body: unknown) => {
      requests.push({ path, body });
      if (failCancel && path.endsWith('/cancel')) throw new Error('cancel failed');
      if (path.endsWith('/wechat-mini-login')) return { wx_user_openid: 'fixture-openid' };
      if (path.endsWith('/sn-ticket')) return { sn_ticket: 'fixture-ticket', device_name: '测试设备' };
      if (path.endsWith('/shared-call-ticket')) return { call_id: 'fixture-call-ticket', wx_open_id: 'fixture-openid' };
      return {};
    } },
  }, {
    requirePlugin: () => ({ default: plugin }),
    wx: {
      getDeviceVoIPList({ success }: { success(value: { list: { sn: string; status: number }[] }): void }) {
        completeNative('read-authorizations', () => success({ list: [{ sn: 'fixture-device', status: 1 }] }));
      },
      requestDeviceVoIP({ success }: { success(): void }) { completeNative('authorize', success); },
      getStorageSync() {}, getWindowInfo: () => ({ screenWidth: 360, screenHeight: 780 }),
    },
    WX_MODEL_ID: 'fixture-model',
    setTimeout: (callback: () => void) => { timers.set(++timerID, callback); return timerID; },
    clearTimeout: (id: number) => timers.delete(id),
  });
  api.initializeMedia();
  return {
    api, requests, navigations, options, hangups, toasts, ui,
    settingsOpened: () => settingsOpened,
    failHangup: () => { failHangup = true; }, failCancel: () => { failCancel = true; },
    emit: (value: object) => event(value), failNavigation: () => { failNavigation = true; },
    setEnter: (value: object) => { enterOptions = value; },
    setOnload: (value: object) => { onloadOptions = value; },
    setSession: (value: string) => { session = value; },
    failDial: (error: unknown) => { dialFailure = { error }; },
    restoreDial: () => { dialFailure = undefined; },
    holdCall: () => { let release!: () => void; callGate = new Promise(resolve => { release = resolve; }); return release; },
    holdNative(operation: NativeOperation) {
      const gate: NonNullable<typeof nativeGate> = { operation };
      nativeGate = gate;
      return () => {
        assert.ok(gate.resume, '原生操作已进入等待状态');
        nativeGate = undefined;
        gate.resume();
      };
    },
    flushTimers: () => { for (const [id, callback] of timers) { timers.delete(id); callback(); } },
  };
}
const device = { device_id: 'fixture-device', device_name: '测试设备', online: true, status: 1, profiles: { stream: { up_video_mt: ['h264'] }, voip: { no_video: true } } };
const auth = { state: 'authorized', serverSynced: true };
const videoDevice = { ...device, profiles: { voip: { up_video_mt: 'h264', camera_rotation: 90, object_fit: 'contain' } } };
const incoming = (roomId: string, callerId: string, camera_rotation: number, object_fit: string) =>
  ({ query: { roomId, callerId, isCaller: false, camera_rotation, object_fit } });
const incomingA = incoming('room-A', 'device-A', 90, 'contain');
const incomingB = incoming('room-B', 'device-B', 270, 'fill');

test('管理已授权设备时打开微信设置，当前账号查不到记录也不重新上报授权', async () => {
  for (const target of [device, { ...device, share_id: 16 }]) {
    const h = harness();
    await h.api.performMedia('authorize', target, { state: 'authorized', serverSynced: false });
    assert.equal(h.settingsOpened(), 1);
    assert.deepEqual(h.requests, []);
  }
});

test('切换账号后迟到的微信授权不能用新账号登录或上报，重新发起可以授权', async () => {
  const h = harness();
  const release = h.holdNative('authorize');
  const authorization = { state: 'missing', serverSynced: false };
  const attempt = h.api.performMedia('authorize', device, authorization);
  await flush();
  h.setSession('another-fixture-session');
  release();
  await assert.rejects(attempt, /登录状态已变更/);
  assert.deepEqual(h.requests.map(request => request.path), ['/v1/voip/user/sn-ticket']);
  await h.api.performMedia('authorize', device, authorization);
  assert.equal(h.requests.at(-1)?.path, '/v1/voip/user/report-auth');
});

for (const operation of ['read-authorizations', 'login'] as const) {
  test('外呼期间切换账号，迟到的微信回调不能继续登录或建房：' + operation, async () => {
    const h = harness();
    const release = h.holdNative(operation);
    const authorization = operation === 'read-authorizations' ? { state: 'unknown', serverSynced: false } : auth;
    const attempt = h.api.performMedia('wechat-voice', device, authorization);
    await flush();
    h.setSession('another-fixture-session');
    release();
    await assert.rejects(attempt, /登录状态已变更/);
    assert.deepEqual(h.requests, []);
    assert.deepEqual(h.options, []);
    await h.api.performMedia('wechat-voice', device, auth);
    assert.equal(h.navigations.length, 1);
  });
}

test('外呼建房和通话期间，应用前台与通话页回调都不能应用别的来电', async () => {
  const h = harness();
  const release = h.holdCall();
  const call = h.api.performMedia('wechat-video', videoDevice, auth);
  while (h.options.length === 0) await Promise.resolve();
  h.setEnter(incomingB);
  h.api.refreshIncomingMedia();
  release();
  await call;
  h.setOnload(incomingB);
  h.emit({ eventName: 'callPageOnShow', roomId: 'room-1', isCaller: true });
  h.flushTimers();
  assert.equal(h.ui.length, 1);
  assert.equal(h.ui[0].listenerUI.cameraRotation, 90);
  assert.equal(h.ui[0].listenerUI.objectFit, 'contain');
});

test('来电补设置绑定原房间，其他房间结束不会取消它，结束后旧参数不会重开', () => {
  const h = harness();
  h.setOnload(incomingA);
  h.emit({ eventName: 'callPageOnShow', roomId: 'room-A', isCaller: false });
  h.emit({ eventName: 'endVoip', roomId: 'room-B' });
  h.setOnload(incomingB);
  h.flushTimers();
  assert.deepEqual(h.ui.map(config => config.callerUI.cameraRotation), [90, 90]);
  assert(h.ui.every(config => config.callerUI.objectFit === 'contain'));
  h.emit({ eventName: 'endVoip', roomId: 'room-A', isCaller: false });
  h.setEnter(incomingA);
  h.api.refreshIncomingMedia();
  assert.equal(h.ui.length, 2);
  h.setEnter(incomingB);
  h.api.refreshIncomingMedia();
  assert.equal(h.ui.length, 2);
  h.setEnter(incoming('room-C', 'device-B', 270, 'fill'));
  h.api.refreshIncomingMedia();
  assert.equal(h.ui.at(-1).callerUI.cameraRotation, 270);
  assert.equal(h.ui.at(-1).callerUI.objectFit, 'fill');
});

test('微信用 groupId 打开来电页时，应用服务端透传的设备画面旋转', () => {
  const h = harness();
  const query = { groupId: 'room-A', callerId: 'device-A', isCaller: '0', aspect_ratio: '0.75\\u0026camera_rotation=270' };
  h.setEnter({ query });
  h.api.refreshIncomingMedia();
  assert.equal(h.ui.at(-1)?.callerUI.cameraRotation, 270, '小程序显示时应用旋转');

  h.setOnload({ ...query, aspect_ratio: '0.75\\u0026camera_rotation=90' });
  h.emit({ eventName: 'callPageOnShow' });
  h.flushTimers();
  assert.deepEqual(h.ui.map(config => config.callerUI.cameraRotation), [270, 90, 90]);
  assert(h.ui.every(config => config.listenerUI.cameraRotation === 0));

  h.emit({ eventName: 'endVoip', groupId: 'room-A' });
  h.api.refreshIncomingMedia();
  assert.equal(h.ui.length, 3);
});

test('建房结果返回前收到结束事件，迟到的建房结果不会恢复已结束通话', async () => {
  const h = harness();
  const release = h.holdCall();
  const call = h.api.performMedia('wechat-video', videoDevice, auth);
  while (h.options.length === 0) await Promise.resolve();
  h.emit({ eventName: 'endVoip', roomId: 'room-1' });
  release();
  await assert.rejects(call, /通话已结束/);
  assert.equal(h.navigations.length, 0);
  await h.api.performMedia('wechat-video', videoDevice, auth);
  assert.equal(h.navigations.length, 1);
});

for (const [outcome, message] of [
  ['挂断成功', /登录状态已变更，请重试/],
  ['插件挂断失败', /登录状态已变更，结束旧通话未完全确认/],
] as const) {
  test(`切换账号后丢弃迟到的建房结果并释放本地状态：${outcome}`, async () => {
    const h = harness();
    const release = h.holdCall();
    const call = h.api.performMedia('wechat-video', videoDevice, auth);
    while (h.options.length === 0) await Promise.resolve();
    h.setSession('another-fixture-session');
    if (outcome === '插件挂断失败') h.failHangup();
    release();
    await assert.rejects(call, message);
    assert.deepEqual(h.navigations, []);
    assert.deepEqual(h.hangups, ['room-1']);
    assert(!h.requests.some(request => request.path.endsWith('/cancel')));
    await h.api.performMedia('wechat-video', videoDevice, auth);
    assert.equal(h.navigations.length, 1);
    h.emit({ eventName: 'endVoip', roomId: 'room-1' });
    await assert.rejects(h.api.performMedia('wechat-video', videoDevice, auth), /已有通话正在进行/);
  });
}

test('同一房间的设备或方向不匹配，或者配置缺少房间标识时不应用画面', () => {
  const h = harness();
  h.setEnter(incomingA);
  h.api.refreshIncomingMedia();
  const event = { eventName: 'callPageOnShow', roomId: 'room-A', deviceId: 'device-A', isCaller: false };
  for (const options of [
    incoming('room-A', 'device-B', 270, 'fill'),
    { query: { ...incomingA.query, groupId: 'room-B', camera_rotation: 270 } },
    { query: { ...incomingA.query, isCaller: true, camera_rotation: 270 } },
    { query: { callerId: 'device-A', isCaller: false, camera_rotation: 270 } },
  ]) {
    h.setOnload(options);
    h.emit(event);
    h.flushTimers();
  }
  h.emit({ eventName: 'endVoip', roomId: 'room-A', deviceId: 'device-B', isCaller: false });
  h.setEnter(incomingB);
  h.api.refreshIncomingMedia();
  assert.deepEqual(h.ui.map(config => config.callerUI.cameraRotation), [90]);
});
test('模拟器通话明确拦截且不创建呼叫；实时播放仍能打开', async () => {
  const h = harness('devtools');
  await assert.rejects(h.api.performMedia('wechat-voice', device, auth), /手机微信/);
  assert.equal(h.requests.length, 0); assert.equal(h.options.length, 0);
  await h.api.performMedia('playback', device, auth);
  assert.match(h.navigations[0], /pages\/playback/);
});
test('微信回调的 payload 携带建房时选择的语音或视频类型', async () => {
  for (const roomType of ['voice', 'video'] as const) {
    const { api, options } = harness();
    const voip = { no_video: true, up_video_mt: 'h264', down_video_mt: 'mjpeg' };
    await api.performMedia(roomType === 'voice' ? 'wechat-voice' : 'wechat-video', { ...device, profiles: { ...device.profiles, voip } }, auth);
    assert.equal(options[0].roomType, roomType);
    assert.equal(JSON.parse(options[0].payload).room_type, roomType);
    assert.equal(options[0].enableCallerCamera, roomType === 'video');
    assert.equal(options[0].enableListenerCamera, roomType === 'video');
  }
});
test('访客呼叫以本人微信签发票据，挂断提交对应应用和房间', async () => {
  const h = harness();
  await h.api.performMedia('wechat-video', { ...videoDevice, share_id: 'fixture-share' }, auth);
  const ticket = h.requests.find(request => request.path.endsWith('/shared-call-ticket'));
  assert.deepEqual({ ...ticket?.body }, { device_id: 'fixture-device', wx_app_id: 'fixture-app' });
  const { id, from, to, device_share_call, room_type } = JSON.parse(h.options[0].payload);
  assert.deepEqual({ id, from, to, device_share_call, room_type }, {
    id: 'fixture-call-ticket', from: 'fixture-openid', to: 'fixture-device', device_share_call: true, room_type: 'video',
  });
  h.emit({ eventName: 'hangUpVoip', roomId: 'room-1' });
  const cancel = h.requests.find(request => request.path.endsWith('/cancel'));
  assert.deepEqual({ ...cancel?.body }, { device_id: 'fixture-device', wx_room_id: 'room-1', wx_app_id: 'fixture-app' });
});
test('拨号插件失败展示安全微信错误，释放拨号状态并允许重试', async () => {
  const h = harness();
  h.failDial(Object.assign(new Error('raw private details'), { errCode: 1005, errMsg: 'private-openid', cause: 'private-room' }));
  await assert.rejects(h.api.performMedia('wechat-voice', device, auth), error => {
    assert(error instanceof ApiError);
    assert.equal(error.code, 1005);
    assert.equal(errorText(error), '已有通话正在进行，请结束后重试（微信错误码 1005）');
    return true;
  });
  for (const error of [{ errCode: 'private-id', errMsg: 'private-details' }, { errCode: 982421 }, undefined]) {
    h.failDial(error);
    await assert.rejects(h.api.performMedia('wechat-voice', { ...device, share_id: 'fixture-share' }, auth), failure => {
      assert(failure instanceof ApiError);
      assert.equal(failure.code, -1);
      assert.equal(errorText(failure), '微信通话发起失败，请重试');
      return true;
    });
  }
  assert.deepEqual(h.navigations, []);
  h.restoreDial();
  await h.api.performMedia('wechat-voice', device, auth);
  assert.equal(h.navigations.length, 1);
});
test('旧房间回调不结束新会话，正确挂断释放后可以再呼叫', async () => {
  const h = harness(); await h.api.performMedia('wechat-voice', device, auth);
  assert.equal(h.options[0].roomType, 'voice');
  h.emit({ eventName: 'hangUpVoip', roomId: 'old-room' });
  await assert.rejects(h.api.performMedia('wechat-voice', device, auth), /已有通话/);
  h.emit({ eventName: 'hangUpVoip', roomId: 'room-1' });
  await h.api.performMedia('wechat-voice', device, auth);
  const cancel = h.requests.filter(r => r.path.endsWith('/cancel'));
  assert.equal(cancel.length, 1); assert.equal(cancel[0].body.wx_room_id, 'room-1'); assert.equal(h.options.length, 2);
  h.emit({ eventName: 'finishVoip', roomId: 'room-2' });
});
test('通话页打开失败发送取消，不遗留本地通话锁', async () => {
  const h = harness(); h.failNavigation();
  await assert.rejects(h.api.performMedia('wechat-voice', device, auth), /通话页面打开失败/);
  await assert.rejects(h.api.performMedia('wechat-voice', device, auth), /通话页面打开失败/);
  assert.equal(h.options.length, 2); assert.equal(h.requests.filter(r => r.path.endsWith('/cancel')).length, 2);
});
test('连续一百轮呼叫和结束无锁残留，同一时刻重复点击只创建一间房', async () => {
  const h = harness();
  for (let i = 1; i <= 100; i++) {
    const results = await Promise.allSettled([
      h.api.performMedia('wechat-voice', device, auth),
      h.api.performMedia('wechat-voice', device, auth),
    ]);
    assert.equal(results.filter(r => r.status === 'fulfilled').length, 1);
    assert.equal(h.options.length, i);
    h.emit({ eventName: 'hangUpVoip', roomId: 'room-' + i });
  }
  assert.equal(h.requests.filter(r => r.path.endsWith('/cancel')).length, 100);
});

for (const eventName of ['busy', 'timeout']) {
  test(eventName + ' 释放当前房间，重复和旧事件不影响下一通', async () => {
    const h = harness(); await h.api.performMedia('wechat-voice', device, auth);
    h.emit({ eventName, roomId: 'room-1' });
    assert.equal(h.toasts.length, 1);
    h.emit({ eventName, roomId: 'room-1' });
    h.emit({ eventName: 'endVoip', roomId: 'room-1' });
    assert.equal(h.toasts.length, 1);
    await h.api.performMedia('wechat-voice', device, auth);
    h.emit({ eventName, roomId: 'room-1' });
    await assert.rejects(h.api.performMedia('wechat-voice', device, auth), /已有通话/);
    h.emit({ eventName: 'endVoip', roomId: 'room-2' });
  });
}
for (const failure of ['none', 'plugin', 'server']) {
  test('跳转失败独立清理插件和服务端：' + failure, async () => {
    const h = harness(); h.failNavigation();
    if (failure === 'plugin') h.failHangup();
    if (failure === 'server') h.failCancel();
    await assert.rejects(h.api.performMedia('wechat-voice', device, auth), /通话页面打开失败/);
    assert.deepEqual(h.hangups, ['room-1']);
    assert.equal(h.requests.filter(r => r.path.endsWith('/cancel')).length, 1);
    await assert.rejects(h.api.performMedia('wechat-voice', device, auth), /通话页面打开失败/);
    assert.equal(h.options.length, 2);
  });
}

test('小程序直接打开未上报媒体能力的分享设备播放器', async () => {
  const h = harness();
  await h.api.performMedia('playback', { ...device, share_id: '17', profiles: undefined }, auth);
  assert.deepEqual(h.navigations, ['/pages/playback/index?device_id=fixture-device']);
  assert.equal(h.requests.length, 0);
});

test('主人点击实时查看时忽略通话能力，不请求授权或创建通话', async () => {
  const h = harness();
  await h.api.performMedia('playback', { ...device, profiles: { voip: { up_video_mt: 'none' } } }, auth);
  assert.deepEqual(h.navigations, ['/pages/playback/index?device_id=fixture-device']);
  assert.deepEqual(h.requests, []);
  assert.deepEqual(h.options, []);
});

test('空列表跳过微信读取，随后授权和呼叫各自登录', async () => {
  const h = harness();
  await h.api.refreshAuthorizations([]);
  assert.equal(h.requests.length, 0);
  await h.api.performMedia('authorize', device, { state: 'missing', serverSynced: false });
  assert.equal(h.requests.filter(r => r.path.endsWith('/wechat-mini-login')).length, 1);
  await h.api.performMedia('wechat-voice', device, auth);
  assert.equal(h.requests.filter(r => r.path.endsWith('/wechat-mini-login')).length, 2);
});
