import { getEventListeners } from 'node:events';
import { defaults } from '../player/controls.ts';
import test from 'node:test';
import assert from 'node:assert/strict';
import { WatchFatalError, WatchPermissionError, MediaSession, streamIds, type MediaSDK, type PlayerState } from '../player/session.ts';

function player(connect: () => Promise<void> = async () => {}, autoFrame = true, audioOnly: boolean | Record<string, unknown> = false, in_call = false, apple = false,
  options: { device?: string; snapshot?: () => Promise<{ blob: Blob }>; watch?: () => void } = {}) {
  const calls: string[] = [];
  const failures = new Set<string>();
  const mic: { detachFailure?: () => void; stopFailure?: () => void; attach?: Promise<void>; start?: Promise<void>; release?: Promise<void>; lost?: (reason?: 'permission') => void } = {};
  function record(call: string) {
    calls.push(call);
    if (failures.delete(call)) throw new Error(call);
  }
  let state: PlayerState;
  const signals: AbortSignal[] = [];
  const listeners = new Map<string, Set<(event: any) => void>>();
  const emit = (name: string, event: unknown) => {
    for (const listener of listeners.get(name) ?? []) listener(event);
  };
  const frame = () => emit('videoChannelMessage-11', { data: new Uint8Array(24).buffer });
  const sent: { field: string; value: string; action: string; req_id: string; control: string }[] = [];
  const failuresByRequest: (() => void)[] = [];
  let connection!: Connection;
  class Connection {
    constructor() {
      connection = this;
    }
    cmdChannel?: { readyState?: string; bufferedAmount?: number };
    onCommand?: (command: { commandId: number; data: ArrayBuffer | null }) => void;
    sendCommand({ data }: { data: Uint8Array }) {
      const body = JSON.parse(new TextDecoder().decode(data));
      sent.push(body);
      calls.push(body.action);
      return new Promise<void>((_, reject) => {
        failuresByRequest.push(() => reject(new Error('closed')));
      });
    }
    connect = connect;
    disconnect() {
      calls.push('disconnect');
    }
    on(name: string, fn: (event: any) => void) {
      if (!listeners.has(name)) listeners.set(name, new Set());
      listeners.get(name)!.add(fn);
    }
    off(name: string, fn: (event: any) => void) {
      listeners.get(name)?.delete(fn);
    }
    subscribeVideo() {
      calls.push('subscribe video');
      if (autoFrame) frame();
    }
    unsubscribeVideo() {
      calls.push('unsubscribe video');
    }
    subscribeAudio() {
      calls.push('subscribe audio');
    }
    unsubscribeAudio() {
      calls.push('unsubscribe audio');
    }
  }
  const output = (name: string) => ({
    attach() { record('attach ' + name); },
    detach() { record('detach ' + name); },
  });
  const sdk: MediaSDK = {
    TiRtc: { initialize() {}, async videoOutputReady() {} },
    TiRtcInitOptions: value => value,
    TiRtcConn: Connection,
    TiRtcAudioOutput: () => output('audio'),
    TiRtcVideoOutput: () => ({ ...output('video'), takeSnapshot: options.snapshot }),
    TiRtcAudioInput: class {
      setOptions() {}
      async start() { record('start mic'); await mic.start; }
      stop() { calls.push('stop mic'); }
      attach() { record('attach mic'); }
      detach() { calls.push('detach mic'); }
    },
  };
  const session = new MediaSession(options.device ?? 'device', async () => sdk, async signal => {
    signals.push(signal);
    options.watch?.();
    return { token: 'test', app_id: 'app', in_call, player_controls:{can_edit:true,has_override:false,effective:defaults}, ...(audioOnly && { profiles: { stream: audioOnly === true ? { up_video_mt: [] } : audioOnly } }) };
  }, next => { state = next; }, () => apple, () => ({
    async start(lost) {
      record('start mic');
      mic.lost = lost;
      await mic.start;
    },
    async attach() {
      record('attach mic');
      await mic.attach;
    },
    async release(detachFailure, _retryStop, stopFailure) {
      mic.stopFailure = stopFailure;
      mic.detachFailure = detachFailure;
      record('detach mic');
      record('stop mic');
      await mic.release;
    },
  }), [10, 20, 40]);
  return { mic, session, calls, failures, sent, fail:(index = -1) => failuresByRequest.at(index)!(), connection:()=>connection, signals, emit, frame, state: () => state };
}

test('disconnect releases subscriptions, stops talk and aborts the credential request', async () => {
  const p = player();
  await p.session.start();
  assert.equal(p.state().connected, true);
  p.session.toggleMute();
  await p.session.enableMicrophone();
  assert.equal(p.state().microphone, 'sending');
  p.session.close();
  p.session.close();
  assert.equal(p.signals[0].aborted, true);
  assert.deepEqual(p.calls, ['attach video', 'subscribe video', 'attach audio', 'subscribe audio',
    'start mic', 'attach mic', 'detach mic', 'stop mic', 'unsubscribe video', 'unsubscribe audio',
    'detach audio', 'detach video', 'disconnect']);
});

test('a failed connection releases resources and can be retried', async () => {
  let attempts = 0;
  const p = player(async () => { if (++attempts === 1) throw new Error('offline'); });
  await p.session.start();
  assert.equal(p.state().connecting, false);
  assert.equal(p.state().connected, false);
  assert.ok(p.calls.includes('disconnect'));
  await p.session.start();
  assert.equal(p.state().connected, true);
  p.session.close();
});

test('late connection completion after close cannot subscribe or reactivate the player', async () => {
  let onStart!: () => void;
  let finish!: () => void;
  const started = new Promise<void>(resolve => { onStart = resolve; });
  const pending = new Promise<void>(resolve => { finish = resolve; });
  const p = player(() => { onStart(); return pending; });
  const connecting = p.session.start();
  await started;
  p.session.close();
  finish();
  await connecting;
  assert.equal(p.state().connected, false);
  assert.ok(!p.calls.includes('subscribe video'));
  assert.deepEqual(streamIds({ up_audio_streamid: -1, up_video_streamid: 0, down_audio_streamid: 16 }),
    { upAudio: 10, upVideo: 0, downAudio: 14 });
});

test('transport alone does not report connected and a device close releases the player', async () => {
  const p = player(undefined, false);
  await p.session.start();
  assert.ok(p.calls.includes('subscribe video'));
  assert.equal(p.state().connected, false);
  assert.equal(p.state().connecting, true);
  p.emit('connectionStateChange', { state: 'disconnected' });
  assert.equal(p.state().connected, false);
  assert.equal(p.state().connecting, false);
  assert.match(p.state().message, /已结束/);
  p.session.toggleMute();
  assert.match(p.state().message, /已结束/);
  assert.equal(p.state().muted, true);
  p.frame();
  assert.equal(p.state().connected, false);
});

test('only the selected video stream makes the player ready', async () => {
  const p = player(undefined, false);
  await p.session.start();
  p.emit('videoChannelMessage-11', { data: new ArrayBuffer(12) });
  p.emit('videoChannelMessage-10', { data: new ArrayBuffer(24) });
  assert.equal(p.state().connected, false);
  p.frame();
  assert.equal(p.state().connected, true);
  assert.equal(p.state().connecting, false);
  p.emit('connectionStateChange', { state: 'failed' });
  assert.equal(p.state().connected, false);
  p.session.close();
});

test('an audio-only device uses the first audio frame and stays muted until requested', async () => {
  const p = player(undefined, false, true);
  await p.session.start();
  assert.deepEqual(p.calls, ['subscribe audio']);
  assert.equal(p.state().connected, false);
  const sendAudio = (stream: number) =>
    p.emit('audioChannelMessage', { data: Uint8Array.of(stream, ...new Uint8Array(23)).buffer });
  sendAudio(12);
  assert.equal(p.state().connected, false);
  sendAudio(10);
  assert.equal(p.state().connected, true);
  p.session.toggleMute();
  assert.deepEqual(p.calls, ['subscribe audio', 'attach audio']);
  p.session.close();
});

test('holds stop before teardown and stale replies, writes and send failures cannot cross sessions', async () => {
  const p = player();
  const hold = { ...defaults.keys[0], mode: 'hold' as const };
  await p.session.start();
  const epoch = p.state().epoch!;
  const reply = p.connection().onCommand!;
  p.session.holds.press('k1', hold, 'p1');
  p.session.close();
  assert.equal(p.connection().onCommand, undefined);
  assert.ok(p.calls.includes('hold_stop'));
  assert.ok(!p.calls.includes('disconnect'));
  p.fail();
  await p.session.start();
  assert.ok(p.calls.indexOf('hold_stop') < p.calls.indexOf('disconnect'));
  p.session.updateControls(epoch, { can_edit: true, has_override: true, effective: defaults });
  assert.equal(p.state().controls?.has_override, false);
  p.session.holds.press('k1', hold, 'p1');
  reply({
    commandId: 0x18005,
    data: new TextEncoder().encode(JSON.stringify({ ...p.sent.at(-1), active: true })).buffer,
  });
  assert.equal(p.state().active?.k1, undefined);
  p.fail();
  await Promise.resolve();
  p.session.close();
  assert.deepEqual(
    p.sent.map((c) => c.action),
    ['hold_start', 'hold_stop', 'hold_start'],
  );
});

test('in-call watch suppresses hardware controls', async () => {
  const p = player(undefined, true, false, true);
  await p.session.start();
  p.session.holds.press('k1', defaults.keys[0], 'click');
  assert.equal(p.sent.length, 0);
  p.session.close();
});

test('empty and custom streams use only the selected frame and one credential per attempt', async () => {
  for (const stream of [{}, { up_video_streamid: 5 }]) {
    const p = player(undefined, false, stream);
    await Promise.all([p.session.start(), p.session.start()]);
    assert.equal(p.signals.length, 1);
    p.emit('videoChannelMessage-' + (stream.up_video_streamid ?? 11), { data: new ArrayBuffer(24) });
    assert.equal(p.state().connected, true);
    assert.ok(!p.calls.includes('start mic'));
    p.session.close();
    assert.ok(p.calls.includes('disconnect'));
  }
});

test('explicit none allows a silent exit and manual retry without starting the microphone', async () => {
  const p = player(undefined, false, { up_video_mt: 'none' });
  await p.session.start();
  assert.deepEqual(p.calls, ['subscribe audio']);
  p.session.close();
  await p.session.start();
  assert.equal(p.signals.length, 2);
  assert.ok(!p.calls.includes('start mic'));
  p.session.close();
});

test('only a connected muted Apple session prepares once per connection, synchronously', async () => {
  const other = player();
  await other.session.start();
  other.session.prepareAudio();
  assert.deepEqual(other.calls, ['attach video', 'subscribe video']);
  other.session.close();

  const p = player(undefined, false, false, false, true);
  p.session.prepareAudio();
  await p.session.start();
  p.session.prepareAudio();
  assert.deepEqual(p.calls, ['attach video', 'subscribe video']);
  for (let i = 0; i < 2; i++) {
    if (i) await p.session.start();
    p.frame();
    assert.equal(p.state().message, '');
    p.calls.length = 0;
    p.session.prepareAudio();
    p.session.prepareAudio();
    assert.deepEqual(p.calls, ['attach audio', 'detach audio']);
    assert.equal(p.state().muted, true);
    p.session.toggleMute();
    p.session.prepareAudio();
    assert.deepEqual(p.calls.slice(2), ['attach audio', 'subscribe audio']);
    p.session.toggleMute();
    p.session.prepareAudio();
    assert.deepEqual(p.calls.slice(4), ['unsubscribe audio', 'detach audio']);
    p.session.close();
  }
});

test('preparation detaches after an exception and retries without changing an audio-only subscription', async () => {
  const p = player(undefined, false, true, false, true);
  await p.session.start();
  p.emit('audioChannelMessage', { data: Uint8Array.of(10, ...new Uint8Array(20)).buffer });
  p.failures.add('attach audio');
  p.failures.add('detach audio');
  p.session.prepareAudio();
  assert.deepEqual(p.calls, ['subscribe audio', 'attach audio', 'detach audio']);
  assert.equal(p.state().muted, true);
  p.session.prepareAudio();
  p.session.prepareAudio();
  assert.deepEqual(p.calls.slice(3), ['attach audio', 'detach audio']);
  p.session.close();
});

test('successful click without preparation and talk start clear transient errors', async () => {
  const p = player(undefined, true, false, false, true);
  await p.session.start();
  p.failures.add('attach audio');
  p.session.toggleMute();
  assert.equal(p.state().message, '声音暂不可用，请重试');
  assert.equal(p.state().muted, true);
  p.session.toggleMute();
  assert.equal(p.state().message, '');
  p.session.toggleMute();
  p.calls.length = 0;
  p.session.prepareAudio();
  assert.deepEqual(p.calls, []);
  p.failures.add('start mic');
  await p.session.enableMicrophone();
  assert.match(p.state().microphoneNotice!, /重试/);
  await p.session.enableMicrophone();
  assert.equal(p.state().microphoneNotice, undefined);
  assert.equal(p.state().microphone, 'sending');
  p.session.close();
});

test('start and attach enable local talk, controls remain independent', async () => {
  const p = player();
  await p.session.start();
  const opening = p.session.enableMicrophone();
  assert.equal(p.state().microphone, 'starting');
  await p.session.enableMicrophone();
  await opening;
  assert.equal(p.calls.filter(c => c === 'start mic').length, 1);
  const stale = p.mic.lost!;
  assert.equal(p.state().microphone, 'sending');
  p.session.holds.press('center', defaults.center, 'test');
  assert.equal(p.sent.at(-1)?.control, 'center');
  assert.equal(p.state().microphone, 'sending');
  await p.session.disableMicrophone();
  assert.equal(p.state().microphone, 'off');
  await p.session.enableMicrophone();
  stale();
  assert.equal(p.state().microphone, 'sending');
  p.mic.lost!();
  assert.equal(p.state().microphone, 'releasing');
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(p.state().microphone, 'off');
  assert.match(p.state().microphoneNotice!, /中断/);
  p.session.close();
});

test('release in progress excludes duplicate starts and reconnect cannot re-enable talk', async () => {
  const p = player();
  await p.session.start();
  await p.session.enableMicrophone();
  let stop!: () => void;
  p.mic.release = new Promise(resolve => { stop = resolve; });
  const pending = p.session.disableMicrophone();
  await p.session.start();
  await p.session.enableMicrophone();
  assert.equal(p.state().microphone, 'releasing');
  assert.equal(p.calls.filter(c => c === 'start mic').length, 1);
  stop();
  await pending;
  assert.equal(p.state().microphone, 'off');
  p.session.close();
});

test('known failure types are actionable and retryable', async () => {
  for (const [error, expected] of [
    ['用户拒绝了录音权限', /权限/], ['此浏览器不支持录音', /不支持/],
    ['无法录音：NotReadableError', /被占用/], ['open被取消', /重试/], ['AbortError', /重试/],
  ] as const) {
    const p = player();
    await p.session.start();
    p.mic.start = Promise.reject(error);
    await p.session.enableMicrophone();
    assert.match(p.state().microphoneNotice!, expected);
    assert.equal(p.state().connected, true);
    assert.equal(p.state().microphone, 'off');
    p.mic.start = undefined;
    await p.session.enableMicrophone();
    assert.equal(p.state().microphoneNotice, undefined);
    assert.equal(p.state().microphone, 'sending');
    p.session.close();
  }
});

for (const end of ['timeout', 'cancel', 'disconnect', 'revoked']) {
  test(end + ' during start prevents duplicate requests across reconnect and releases late results', async t => {
    t.mock.timers.enable({ apis: ['setTimeout'] });
    for (const denied of [false, true]) {
      const p = player();
      await p.session.start();
      let settle!: () => void;
      p.mic.start = new Promise((resolve, reject) => {
        settle = denied ? () => reject(new Error('NotAllowedError')) : resolve;
      });
      const pending = p.session.enableMicrophone();
      t.mock.timers.tick(29_999);
      assert.equal(p.state().microphone, 'starting');
      const stale = p.mic.lost!;
      if (end === 'revoked') stale('permission');
      else if (end === 'disconnect') p.session.close();
      else if (end === 'cancel') p.session.disableMicrophone();
      else t.mock.timers.tick(1);
      assert.equal(p.state().microphone, 'releasing');
      assert.equal(p.state().microphoneRecovery, end === 'timeout' ? 'timeout' : 'cancelled');
      assert.equal(p.calls.filter(c => c === 'stop mic').length, 1);
      await p.session.start();
      t.mock.timers.tick(90_000);
      assert.equal(p.state().microphoneRecovery, end === 'timeout' ? 'timeout' : 'cancelled');
      await p.session.enableMicrophone();
      assert.equal(p.calls.filter(c => c === 'start mic').length, 1);
      p.failures.add('attach audio');
      p.session.toggleMute();
      const message = p.state().message;
      settle();
      await pending;
      assert.equal(p.state().message, message);
      assert.ok(!p.calls.includes('attach mic'));
      assert.equal(p.state().microphoneRecovery, undefined);
      assert.equal(p.state().microphone, 'off');
      assert.equal(p.calls.filter(c => c === 'stop mic').length, 2);
      assert.equal(p.state().microphoneNotice, undefined);
      p.mic.start = undefined;
      await p.session.enableMicrophone();
      stale('permission');
      assert.equal(p.state().microphone, 'sending');
      p.session.close();
    }
  });
}

test('attach failure requests cleanup and allows an explicit retry', async () => {
  const p = player();
  p.failures.add('attach mic');
  await p.session.start();
  await p.session.enableMicrophone();
  assert.equal(p.state().microphone, 'off');
  assert.match(p.state().microphoneNotice!, /重试/);
  assert.deepEqual(p.calls.slice(-4), ['start mic', 'attach mic', 'detach mic', 'stop mic']);
  await p.session.enableMicrophone();
  assert.equal(p.state().microphone, 'sending');
  p.session.close();
});

test('a cancelled attach cannot enable the next connection', async () => {
  const p = player();
  await p.session.start();
  let settle!: () => void;
  p.mic.attach = new Promise(resolve => { settle = resolve; });
  const pending = p.session.enableMicrophone();
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(p.calls.at(-1), 'attach mic');
  assert.equal(p.state().microphone, 'starting');
  await p.session.start();
  await p.session.enableMicrophone();
  assert.equal(p.state().microphone, 'releasing');
  settle();
  await pending;
  assert.equal(p.state().microphone, 'off');
  assert.equal(p.calls.filter(c => c === 'start mic').length, 1);
  assert.equal(p.calls.filter(c => c === 'stop mic').length, 2);
  p.session.close();
});

test('release timeout stays locked across reconnect and only verified release unlocks', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const p = player();
  await p.session.start();
  await p.session.enableMicrophone();
  let release!: () => void;
  p.mic.release = new Promise(resolve => { release = resolve; });
  const pending = p.session.disableMicrophone();
  t.mock.timers.tick(5000);
  assert.equal(p.state().microphoneRecovery, 'pending');
  await p.session.start();
  await p.session.enableMicrophone();
  assert.equal(p.state().microphoneRecovery, 'pending');
  assert.equal(p.calls.filter(c => c === 'start mic').length, 1);
  release();
  await pending;
  assert.equal(p.state().microphone, 'off');
  assert.equal(p.state().microphoneRecovery, undefined);
  p.session.close();
});

test('failed cancellation cannot be unlocked by a late grant, denial or successful second release', async () => {
  for (const denied of [false, true]) {
    const p = player();
    await p.session.start();
    let settle!: () => void;
    p.mic.start = new Promise((resolve, reject) => { settle = denied ? () => reject(Error('denied')) : resolve; });
    const opening = p.session.enableMicrophone();
    p.failures.add('stop mic');
    p.session.disableMicrophone();
    await p.session.start();
    assert.equal(p.state().microphoneRecovery, 'failed');
    settle();
    await opening;
    await p.session.enableMicrophone();
    assert.equal(p.calls.filter(c => c === 'start mic').length, 1);
    assert.equal(p.calls.filter(c => c === 'stop mic').length, 2);
    assert.equal(p.state().microphoneRecovery, 'failed');
    assert.equal(p.state().microphone, 'releasing');
    p.session.close();
  }
});

test('a detach failure from an old connection cannot close its replacement', async () => {
  const p = player();
  await p.session.start();
  await p.session.enableMicrophone();
  let reject!: () => void;
  p.mic.release = new Promise((_, fail) => { reject = () => fail(Error('failed')); });
  const pending = p.session.disableMicrophone();
  const stale = p.mic.detachFailure!;
  await p.session.start();
  stale();
  reject();
  await pending;
  assert.equal(p.state().connected, true);
  assert.equal(p.state().microphoneRecovery, 'failed');
  assert.equal(p.calls.filter(c => c === 'disconnect').length, 1);
  await p.session.enableMicrophone();
  assert.equal(p.calls.filter(c => c === 'start mic').length, 1);
  p.session.close();
});

test('late acquisition waits for the cancellation release and cleans up once more', async () => {
  for (const rejectFirst of [false,true]) {
    const p = player();
    await p.session.start();
    let grant!: () => void;
    let settle!: () => void;
    p.mic.start = new Promise(resolve => { grant = resolve; });
    p.mic.release = new Promise((resolve,reject) => {
      settle = rejectFirst ? () => reject(Error('stop failed')) : resolve;
    });
    const opening = p.session.enableMicrophone();
    p.session.disableMicrophone();
    await p.session.start();
    grant();
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(p.calls.filter(x=>x==='stop mic').length,1);
    assert.equal(p.state().microphone,'releasing');
    p.mic.release = undefined;
    settle();
    await opening;
    assert.equal(p.calls.filter(x=>x==='stop mic').length,2);
    assert.equal(p.state().connected,true);
    assert.equal(p.state().microphone,rejectFirst?'releasing':'off');
    assert.equal(p.state().microphoneRecovery,rejectFirst?'failed':undefined);
    assert.ok(!p.calls.includes('attach mic'));
    p.session.close();
  }
});

test('only a current, settled microphone denial follows permission recovery', async t => {
  const previous = Object.getOwnPropertyDescriptor(navigator, 'permissions');
  t.after(() => {
    if (previous) Object.defineProperty(navigator, 'permissions', previous);
    else Reflect.deleteProperty(navigator, 'permissions');
  });
  class Permission extends EventTarget {
    state: PermissionState = 'denied';
    update(state: PermissionState) {
      this.state = state;
      this.dispatchEvent(new Event('change'));
    }
  }
  const status = new Permission();
  let query = async () => status;
  Object.defineProperty(navigator, 'permissions', { configurable: true, value: {
    query: () => query(),
  }});
  const tick = () => new Promise(resolve => setImmediate(resolve));
  const p = player();
  await p.session.start();
  const deny = async (reason='NotAllowedError') => {
    p.mic.start = Promise.reject(Error(reason));
    await p.session.enableMicrophone();
    await tick();
  };
  await deny();
  const denial = p.state().microphoneNotice;
  assert.match(denial!, /麦克风权限/);
  status.update('prompt');
  assert.equal(p.state().microphoneNotice,denial);
  p.failures.add('attach audio');
  await p.session.toggleMute();
  const message = p.state().message;
  assert.ok(message);
  const calls = [...p.calls];
  status.update('granted');
  assert.equal(p.state().microphoneNotice,undefined);
  assert.equal(p.state().message,message);
  assert.deepEqual(p.calls,calls);
  assert.equal(getEventListeners(status,'change').length,0);

  await deny('NotReadableError');
  assert.match(p.state().microphoneNotice!,/不可用/);
  query = async () => {throw Error('permission query unavailable')};
  await deny();
  assert.equal(p.state().microphoneNotice,denial);

  for (const reconnect of [false, true]) {
    let resolveOld!: (v:Permission) => void;
    query = () => new Promise(resolve => { resolveOld=resolve; });
    await deny();
    if (reconnect) await p.session.start();
    const current = new Permission();
    query = async () => current;
    await deny();
    resolveOld(status);
    await tick();
    assert.equal(p.state().microphoneNotice,denial);
    assert.equal(getEventListeners(status,'change').length,0);
    const oldListener = getEventListeners(current,'change')[0];
    if (reconnect) await p.session.start();
    query = async () => new Permission();
    await deny();
    assert.equal(getEventListeners(current,'change').length,0);
    current.update('granted');
    oldListener();
    assert.equal(p.state().microphoneNotice,denial);
  }
  status.update('denied');
  query = async () => status;
  await deny();
  p.session.close();
  assert.equal(getEventListeners(status,'change').length,0);
  status.update('granted');
  assert.equal(p.state().microphoneNotice,denial);

  await p.session.start();
  let fail!: () => void;
  p.mic.release = new Promise((_,reject) => { fail=()=>reject(Error('stop failed')); });
  p.mic.start = Promise.reject(Error('NotAllowedError'));
  const pending = p.session.enableMicrophone();
  await tick();
  status.update('granted');
  assert.equal(p.state().microphone,'releasing');
  fail();
  await pending;
  status.update('granted');
  assert.equal(p.state().microphoneRecovery,'failed');
  assert.equal(p.state().microphone,'releasing');
  p.session.close();
});

test('receipt focus pauses expiry, replacements and new sessions get their own lifetime', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const p = player();
  const receive = (message: string) => {
    p.session.holds.press('k1', defaults.keys[0], 'click');
    const data = new TextEncoder().encode(JSON.stringify({ ...p.sent.at(-1), message })).buffer;
    p.connection().onCommand?.({ commandId: 0x18005, data });
  };
  await p.session.start();
  receive('first');
  t.mock.timers.tick(2400);
  receive('second');
  t.mock.timers.tick(100);
  assert.equal(p.state().toast?.message, 'second');
  p.session.setReadingReceipt(true);
  t.mock.timers.tick(13000);
  assert.equal(p.state().toast?.message, 'second');
  const long = 'W'.repeat(160);
  receive(long);
  t.mock.timers.tick(13000);
  assert.equal(p.state().toast?.message, long);
  p.session.setReadingReceipt(false);
  t.mock.timers.tick(11999);
  assert.equal(p.state().toast?.message, long);
  t.mock.timers.tick(1);
  assert.equal(p.state().toast, undefined);
  receive(long);
  t.mock.timers.tick(12000);
  assert.equal(p.state().toast, undefined);
  receive('reading');
  p.session.setReadingReceipt(true);
  await p.session.start();
  receive('reconnected');
  t.mock.timers.tick(2499);
  assert.equal(p.state().toast?.message, 'reconnected');
  t.mock.timers.tick(1);
  assert.equal(p.state().toast, undefined);
  p.session.close();
});

test('late acquisition gets its own release deadline after a settled cancellation', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const p = player();
  await p.session.start();
  let grant!: () => void;
  p.mic.start = new Promise(resolve => { grant = resolve; });
  const opening = p.session.enableMicrophone();
  p.session.disableMicrophone();
  await new Promise(resolve => setImmediate(resolve));
  t.mock.timers.tick(6000);
  assert.equal(p.state().microphoneRecovery, 'cancelled');
  let finish!: () => void;
  p.mic.release = new Promise(resolve => { finish = resolve; });
  grant();
  await new Promise(resolve => setImmediate(resolve));
  t.mock.timers.tick(4999);
  assert.equal(p.state().microphoneRecovery, 'cancelled');
  t.mock.timers.tick(1);
  assert.equal(p.state().microphoneRecovery, 'pending');
  finish();
  await opening;
  assert.equal(p.state().microphoneRecovery, undefined);
  p.session.close();
});

test('first stop rejection immediately locks across a pending retry and reconnect', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const p = player();
  await p.session.start();
  await p.session.enableMicrophone();
  let reject!: (error: Error) => void;
  p.mic.release = new Promise((_, fail) => { reject = fail; });
  const closing = p.session.disableMicrophone();
  p.mic.stopFailure!();
  assert.equal(p.state().microphoneRecovery, 'failed');
  t.mock.timers.tick(5000);
  assert.equal(p.state().microphoneRecovery, 'failed');
  await p.session.start();
  reject(Error('first stop'));
  await closing;
  await p.session.enableMicrophone();
  assert.equal(p.state().microphoneRecovery, 'failed');
  assert.equal(p.calls.filter(c => c === 'start mic').length, 1);
  p.session.close();
});

const settleRetry = () => new Promise<void>(resolve => setImmediate(resolve));

test('only a live transport gets three retries, preserving a single freeze until exhaustion', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const revoke = t.mock.method(URL, 'revokeObjectURL');
  const p = player(undefined, false, false, false, false, {
    async snapshot() {
      assert.ok(!p.calls.includes('detach video'));
      return { blob: new Blob(['fixture']) };
    },
  });
  await p.session.start();
  p.frame();
  p.session.toggleMute();
  await p.session.enableMicrophone();
  p.emit('connectionStateChange', { state: 'failed' });
  await settleRetry();
  const url = p.state().frozen?.url;
  assert.ok(url);
  assert.equal(p.state().muted, true);
  assert.equal(p.state().microphone, 'off');
  assert.ok(p.state().offlineLayout);
  let count = 1;
  for (const delay of [10, 20, 40]) {
    assert.equal(p.state().reconnecting, true);
    assert.equal(p.state().frozen?.url, url);
    t.mock.timers.tick(delay - 1);
    assert.equal(p.signals.length, count);
    t.mock.timers.tick(1);
    await settleRetry();
    assert.equal(p.signals.length, ++count);
    assert.ok(p.state().offlineLayout);
    assert.equal(p.state().controls, undefined);
    assert.equal(p.state().muted, true);
    p.emit('connectionStateChange', { state: 'closed' });
  }
  t.mock.timers.tick(100000);
  assert.equal(p.signals.length, 4);
  assert.equal(p.state().reconnecting, false);
  assert.equal(p.state().frozen, undefined);
  assert.deepEqual(revoke.mock.calls.map(c => c.arguments), [[url]]);
  assert.equal(p.calls.filter(c => c === 'start mic').length, 1);
});

test('a new first frame clears the freeze and resets the retry budget, late snapshots stay discarded', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  let resolve!: (frame: { blob: Blob }) => void;
  const p = player(undefined, true, false, false, false, {
    snapshot: () => new Promise(done => { resolve = done; }),
  });
  await p.session.start();
  for (const late of [false, true]) {
    p.emit('connectionStateChange', { state: 'disconnected' });
    if (!late) resolve({ blob: new Blob(['first']) });
    await settleRetry();
    assert.equal(!!p.state().frozen, !late);
    t.mock.timers.tick(10);
    await settleRetry();
    if (late) resolve({ blob: new Blob(['old']) });
    await settleRetry();
    assert.ok(p.state().connected);
    assert.equal(p.state().frozen, undefined);
  }
  p.session.toggleMute();
  p.session.close();
  assert.equal(p.state().muted, true);
});

test('manual retry, close, background and fatal watch cancel the whole retry chain', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  for (const mode of ['manual', 'close', 'background', '401', '40300', '404', 'missing', 'initial', 'hidden', 'detach', 'starting', 'pending']) {
    let calls = 0;
    const p = player(undefined, mode !== 'initial', false, false, false, {
      device: mode === 'missing' ? '' : 'device',
      watch() {
        if (++calls === 1) return;
        if (mode === '401') throw new WatchFatalError('请重新登录');
        if (mode === '40300') throw new WatchPermissionError();
        if (mode === '404') throw new WatchFatalError();
      },
    });
    await p.session.start();
    if (mode === 'starting') {
      p.mic.start = new Promise(() => {});
      void p.session.enableMicrophone();
    }
    if (mode === 'pending' || mode === 'detach') {
      await p.session.enableMicrophone();
      p.mic.release = new Promise(() => {});
      void p.session.disableMicrophone();
      if (mode === 'pending') t.mock.timers.tick(5000);
      else p.mic.detachFailure!();
    }
    if (mode === 'hidden') Object.defineProperty(globalThis, 'document', { configurable: true, value: { hidden: true } });
    try { p.emit('connectionStateChange', { state: 'closed' }); }
    finally { if (mode === 'hidden') Reflect.deleteProperty(globalThis, 'document'); }
    if (mode === 'manual') await p.session.start();
    if (mode === 'close') p.session.close();
    if (mode === 'background') p.session.background();
    for (const delay of [10, 20, 40, 100000]) {
      t.mock.timers.tick(delay);
      await settleRetry();
    }
    const fatal = ['401', '40300', '404', 'missing'].includes(mode);
    assert.equal(!!p.state().fatal, fatal, mode);
    assert.equal(calls, mode === 'missing' ? 0 : mode === 'manual' || fatal ? 2 : 1, mode);
    assert.equal(!!p.state().reconnecting, false, mode);
    p.session.close();
  }
});

test('a late microphone stop failure cancels a pending retry and discards the frozen frame', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const p = player(undefined, true, false, false, false, {
    snapshot: async () => ({ blob: new Blob(['fixture']) }),
  });
  await p.session.start();
  await p.session.enableMicrophone();
  p.mic.release = new Promise(() => {});
  p.emit('connectionStateChange', { state: 'disconnected' });
  await settleRetry();
  assert.ok(p.state().frozen);
  p.mic.stopFailure!();
  assert.equal(p.state().microphoneRecovery, 'failed');
  assert.equal(p.state().reconnecting, false);
  assert.equal(p.state().frozen, undefined);
  t.mock.timers.tick(10000);
  assert.equal(p.signals.length, 1);
  assert.equal(p.calls.filter(c => c === 'stop mic').length, 1);
});

const heldKey = { ...defaults.keys[0], mode: 'hold' as const };
const interrupted = '操作已自动停止，请松手后重按';
function rejectControl(p: ReturnType<typeof player>, index: number, message = '', code?: number) {
  replyControl(p, index, { ok: false, active: true, message, code });
}
function replyControl(p: ReturnType<typeof player>, index: number, fields: object) {
  const body = { ...p.sent.at(index), ...fields };
  p.connection().onCommand!({ commandId: 0x18005, data: new TextEncoder().encode(JSON.stringify(body)).buffer });
}

test('slow start and latest ping failures stop only their own key once', async t => {
  t.mock.timers.enable({ apis: ['setInterval', 'setTimeout'] });
  for (const [index, message, expected] of [
    [0, '限位', '限位'], [4, 'HOLD  not active', interrupted], [4, 'watchdog timeout', interrupted], [4, '', interrupted],
  ] as const) {
    const p = player();
    await p.session.start();
    const h = p.session.holds;
    h.press('k1', heldKey, 'p1');
    h.press('center', heldKey, 'p2');
    t.mock.timers.tick(200);
    t.mock.timers.tick(200);
    // A settled ping is stale. Merely sending another ping does not settle it.
    replyControl(p, 2, { active: true });
    rejectControl(p, 2, 'stale');
    assert.equal(p.state().toast, undefined);
    rejectControl(p, index, message);
    assert.equal(h.isHeld('k1'), false);
    assert.equal(h.isHeld('center'), true);
    assert.equal(p.state().active?.k1, false);
    rejectControl(p, 0, 'duplicate');
    rejectControl(p, 4, 'duplicate');
    h.release('p1');
    t.mock.timers.tick(600);
    assert.equal(p.state().toast?.message, expected);
    assert.deepEqual(p.sent.filter(c => c.control === 'k1').map(c => c.action), ['hold_start', 'hold_ping', 'hold_ping']);
    p.session.close(true);
  }
});

test('stop keeps explicit business feedback, suppresses terminal states, empty replies and send failures', async () => {
  const p = player();
  await p.session.start();
  for (const [message, code] of [['hold not active'], [''], ['firmware diagnostic', 4001], ['3333']] as const) {
    p.session.holds.press('k1', heldKey, 'p1');
    p.session.holds.release('p1');
    rejectControl(p, -2, 'stale');
    rejectControl(p, -1, message, code);
    assert.equal(p.state().toast?.message, message === '3333' ? message : undefined);
  }
  p.session.holds.press('k1', heldKey, 'p1');
  p.session.holds.release('p1');
  p.fail();
  await Promise.resolve();
  assert.equal(p.state().toast?.message, '3333');
  p.session.close();
});

test('channel thresholds keep the last transmitted request, allow stop and reject new work', async t => {
  t.mock.timers.enable({ apis: ['setInterval', 'setTimeout'] });
  const p = player();
  await p.session.start();
  const h = p.session.holds;
  const channel = p.connection().cmdChannel = { readyState: 'open', bufferedAmount: 65536 };
  h.press('k1', heldKey, 'p1');
  channel.bufferedAmount = 16384;
  t.mock.timers.tick(200);
  channel.bufferedAmount++;
  t.mock.timers.tick(200);
  assert.equal(p.sent.length, 2);
  rejectControl(p, 1, 'expired', 4001);
  assert.equal(p.state().toast?.message, interrupted);
  h.press('k1', heldKey, 'p1');
  channel.bufferedAmount = 65537;
  h.press('center', heldKey, 'p2');
  h.press('k3', defaults.keys[2], 'click');
  h.release('p1');
  assert.equal(p.state().toast?.message, '控制通道繁忙，请稍后重试');
  assert.equal(h.hasActive(), false);
  assert.deepEqual(p.sent.map(c => c.action), ['hold_start', 'hold_ping', 'hold_start', 'hold_stop']);
  channel.bufferedAmount = 0;
  h.press('k1', heldKey, 'p1');
  channel.readyState = 'closing';
  t.mock.timers.tick(200);
  h.press('k1', heldKey, 'p1');
  assert.equal(h.hasActive(), false);
  assert.equal(p.sent.length, 5);
  p.session.close();
});

test('sync and async transport failures never send an orphan stop or interrupt another press', async t => {
  t.mock.timers.enable({ apis: ['setInterval', 'setTimeout'] });
  const p = player();
  await p.session.start();
  const h = p.session.holds;
  h.press('k1', heldKey, 'p1');
  p.fail();
  h.release('p1');
  h.press('k1', heldKey, 'p1');
  await Promise.resolve();
  assert.equal(h.isHeld('k1'), true);
  assert.equal(p.state().toast, undefined);
  t.mock.timers.tick(200);
  p.fail();
  await Promise.resolve();
  assert.equal(h.hasActive(), false);
  assert.equal(p.state().toast?.message, interrupted);
  const connection = p.connection();
  connection.sendCommand = () => { throw Error('closed'); };
  h.press('center', heldKey, 'p2');
  assert.equal(h.hasActive(), false);
  assert.deepEqual(p.sent.map(c => c.action), ['hold_start', 'hold_stop', 'hold_start', 'hold_ping']);
  p.session.close();
});

test('only normal close with active holds yields 40ms and immediate close flushes once', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  for (const mode of ['normal', 'flush', 'immediate', 'reconnect']) {
    const p = player();
    await p.session.start();
    p.session.holds.press('k1', heldKey, 'p1');
    if (mode === 'reconnect') p.emit('connectionStateChange', { state: 'failed' });
    else p.session.close(mode === 'immediate');
    assert.equal(p.connection().onCommand, undefined);
    assert.ok(p.calls.includes('detach video'));
    assert.ok(p.calls.includes('hold_stop'));
    if (mode === 'normal' || mode === 'flush') {
      t.mock.timers.tick(39);
      assert.ok(!p.calls.includes('disconnect'));
      if (mode === 'normal') t.mock.timers.tick(1);
      else p.session.close(true);
    }
    assert.ok(p.calls.indexOf('hold_stop') < p.calls.indexOf('disconnect'));
    p.session.close(true);
    t.mock.timers.tick(40);
    assert.equal(p.calls.filter(c => c === 'disconnect').length, 1);
  }
});

test('310ms ping failures stop at 510ms once even while a newer ping is outstanding', async t => {
  t.mock.timers.enable({ apis: ['setTimeout', 'setInterval'] });
  const p = player();
  await p.session.start();
  const connection = p.connection();
  const send = connection.sendCommand.bind(connection);
  connection.sendCommand = options => {
    const result = send(options);
    const index = p.sent.length - 1;
    if (p.sent[index].action === 'hold_ping')
      setTimeout(() => rejectControl(p, index, 'hold not active'), 310);
    return result;
  };
  p.session.holds.press('k1', heldKey, 'p1');
  for (const step of [200, 200, 109]) t.mock.timers.tick(step);
  assert.equal(p.session.holds.isHeld('k1'), true);
  t.mock.timers.tick(1);
  assert.equal(p.session.holds.isHeld('k1'), false);
  const notice = p.state().toast;
  assert.equal(notice?.message, interrupted);
  t.mock.timers.tick(860);
  p.session.holds.release('p1');
  t.mock.timers.tick(500);
  assert.equal(p.state().toast, notice);
  assert.deepEqual(p.sent.map(c => c.action), ['hold_start', 'hold_ping', 'hold_ping']);
  p.session.close();
});

test('newer success fences stale state but never masks live start or ping failure', async t => {
  t.mock.timers.enable({ apis: ['setInterval', 'setTimeout'] });
  for (const failure of [0, 1]) {
    const p = player();
    await p.session.start();
    p.session.holds.press('k1', heldKey, 'p1');
    for (let i = 0; i < 3; i++) t.mock.timers.tick(200);
    replyControl(p, 3, { ok: true, active: true, message: 'new' });
    replyControl(p, 2, { ok: true, active: false, message: 'old' });
    assert.equal(p.state().active?.k1, true);
    assert.equal(p.state().toast?.message, 'new');
    rejectControl(p, failure, 'hold not active');
    assert.equal(p.session.holds.hasActive(), false);
    assert.equal(p.state().toast?.message, interrupted);
    assert.equal(p.state().active?.k1, false);
    p.session.close();
  }
});

test('bounded window evicts oldest pings only and preserves unacknowledged start', async t => {
  t.mock.timers.enable({ apis: ['setInterval', 'setTimeout'] });
  for (const failure of [0, 70]) {
    const p = player();
    await p.session.start();
    p.session.holds.press('k1', heldKey, 'p1');
    for (let i = 0; i < 100; i++) t.mock.timers.tick(200);
    for (let i = 1; i < 70; i++) rejectControl(p, i);
    assert.equal(p.state().toast, undefined);
    assert.equal(p.session.holds.hasActive(), true);
    rejectControl(p, failure);
    assert.equal(p.session.holds.hasActive(), false);
    p.session.close();
  }
});

test('old pings and transport failures cannot cross re-press, direction return, config or session', async t => {
  t.mock.timers.enable({ apis: ['setInterval', 'setTimeout'] });
  for (const mode of ['repress', 'turn', 'config', 'restart']) {
    const p = player();
    await p.session.start();
    const h = p.session.holds;
    h.press('dpad_up', heldKey, 'p1');
    t.mock.timers.tick(200);
    if (mode === 'repress') h.release('p1');
    if (mode === 'turn') h.press('dpad_right', heldKey, 'p1');
    if (mode === 'config') p.session.updateControls(p.state().epoch!, p.state().controls!);
    if (mode === 'restart') await p.session.start();
    h.press('dpad_up', heldKey, 'p1');
    h.press('k1', heldKey, 'p2');
    rejectControl(p, 1);
    p.fail(0);
    await Promise.resolve();
    assert.equal(p.state().toast, undefined);
    assert.equal(h.isHeld('dpad_up'), true);
    t.mock.timers.tick(200);
    const ping = p.sent.length - 2;
    assert.equal(p.sent[ping].control, 'dpad_up');
    t.mock.timers.tick(200);
    p.fail(ping);
    await Promise.resolve();
    assert.equal(h.isHeld('dpad_up'), false);
    assert.equal(h.isHeld('k1'), true);
    assert.equal(p.state().toast?.message, interrupted);
    p.session.close(true);
  }
});

test('blocked direction changes stop only the previous direction immediately, even if pressure drains', async t => {
  t.mock.timers.enable({ apis: ['setInterval', 'setTimeout'] });
  for (const slide of [false, true]) for (const drain of [false, true]) {
    const p = player();
    await p.session.start();
    const h = p.session.holds;
    const channel = p.connection().cmdChannel = { readyState: 'open', bufferedAmount: 0 };
    h.press('k1', heldKey, 'p2');
    h.press('dpad_up', { ...heldKey, field: 'move', value: 'up', stop_value: 'brake' }, 'p1');
    t.mock.timers.tick(230);
    channel.bufferedAmount = 65537;
    h.press('dpad_right', heldKey, slide ? 'p1' : 'ArrowRight');
    const commands = () => p.sent.filter(c => c.control !== 'k1').map(c => [c.control, c.action]);
    const expected = [['dpad_up', 'hold_start'], ['dpad_up', 'hold_ping'], ['dpad_up', 'hold_stop']];
    assert.deepEqual(commands(), expected);
    assert.equal(p.sent.at(-1)?.field, 'move');
    assert.equal(p.sent.at(-1)?.value, 'brake');
    assert.equal(p.state().toast?.message, '控制通道繁忙，请稍后重试');
    assert.equal(h.isSteering('p1'), false);
    assert.equal(h.isSteering('ArrowRight'), false);
    assert.equal(h.isHeld('dpad_right'), false);
    assert.equal(h.isHeld('dpad_up'), false);
    if (drain) channel.bufferedAmount = 0;
    t.mock.timers.tick(420);
    h.release('ArrowRight');
    h.release('p1');
    channel.bufferedAmount = 0;
    t.mock.timers.tick(650);
    assert.deepEqual(commands(), expected);
    assert.equal(h.isHeld('k1'), true);
    assert.equal(p.sent.at(-1)?.control, 'k1');
    p.session.close(true);
  }
});

test('direction handoff handles closed channel, send rejection and stale rejection after return', async t => {
  t.mock.timers.enable({ apis: ['setInterval', 'setTimeout'] });
  for (const mode of ['closed', 'throw', 'reject', 'stale']) {
    const p = player();
    await p.session.start();
    const h = p.session.holds;
    const conn = p.connection();
    h.press('dpad_up', heldKey, 'p1');
    t.mock.timers.tick(200);
    if (mode === 'closed') conn.cmdChannel = { readyState: 'closed' };
    if (mode === 'throw') {
      const send = conn.sendCommand.bind(conn);
      conn.sendCommand = options => {
        if (JSON.parse(new TextDecoder().decode(options.data)).action === 'hold_start') throw Error('busy');
        return send(options);
      };
    }
    h.press('dpad_right', heldKey, 'p1');
    if (mode === 'stale') h.press('dpad_up', heldKey, 'p1');
    if (mode === 'reject' || mode === 'stale') p.fail(2);
    await Promise.resolve();
    const stops = p.sent.filter(c => c.action === 'hold_stop').map(c => c.control);
    assert.deepEqual(stops, mode === 'closed' || mode === 'stale' ? [] : ['dpad_up']);
    assert.equal(h.hasActive(), mode === 'stale');
    assert.equal(p.state().toast?.message, mode === 'stale' ? undefined : '控制通道繁忙，请稍后重试');
    p.session.close(true);
  }
});

test('a mismatched control cannot consume another key’s heartbeat failure', async t => {
  t.mock.timers.enable({ apis: ['setInterval', 'setTimeout'] });
  const p = player();
  await p.session.start();
  const h = p.session.holds;
  h.press('k1', heldKey, 'p1');
  h.press('k7', heldKey, 'p2');
  t.mock.timers.tick(199);
  assert.deepEqual(p.sent.map(c => c.action), ['hold_start', 'hold_start']);
  t.mock.timers.tick(1);
  assert.deepEqual(p.sent.slice(2).map(c => [c.control, c.action]), [['k1', 'hold_ping'], ['k7', 'hold_ping']]);
  assert.notEqual(p.sent[2].req_id, p.sent[3].req_id);
  replyControl(p, 2, { control: 'k7', ok: false, message: 'hold not active' });
  assert.equal(p.state().toast, undefined);
  assert.ok(h.isHeld('k1') && h.isHeld('k7'));
  rejectControl(p, 2, 'hold not active');
  assert.equal(p.state().toast?.message, interrupted);
  assert.equal(h.isHeld('k1'), false);
  t.mock.timers.tick(200);
  h.release('p1');
  h.release('p2');
  t.mock.timers.tick(400);
  assert.deepEqual(p.sent.slice(4).map(c => [c.control, c.action]), [['k7', 'hold_ping'], ['k7', 'hold_stop']]);
  p.session.close(true);
});
