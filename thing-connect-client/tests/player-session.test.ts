import { getEventListeners } from 'node:events';
import { defaults } from '../player/controls.ts';
import test from 'node:test';
import assert from 'node:assert/strict';
import { MediaSession, streamIds, type MediaSDK, type PlayerState } from '../player/session.ts';

function player(connect: () => Promise<void> = async () => {}, autoFrame = true, audioOnly: boolean | Record<string, unknown> = false, in_call = false, apple = false) {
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
  const sent: { action: string; req_id: string; control: string }[] = [];
  let fail!: () => void;
  let connection!: Connection;
  class Connection {
    constructor() {
      connection = this;
    }
    onCommand?: (command: { commandId: number; data: ArrayBuffer | null }) => void;
    sendCommand({ data }: { data: Uint8Array }) {
      const body = JSON.parse(new TextDecoder().decode(data));
      sent.push(body);
      calls.push(body.action);
      return new Promise<void>((_, reject) => {
        fail = () => reject(new Error('closed'));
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
    TiRtcVideoOutput: () => output('video'),
    TiRtcAudioInput: class {
      setOptions() {}
      async start() { record('start mic'); await mic.start; }
      stop() { calls.push('stop mic'); }
      attach() { record('attach mic'); }
      detach() { calls.push('detach mic'); }
    },
  };
  const session = new MediaSession('device', async () => sdk, async signal => {
    signals.push(signal);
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
  }));
  return { mic, session, calls, failures, sent, fail:()=>fail(), connection:()=>connection, signals, emit, frame, state: () => state };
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
  assert.ok(p.calls.indexOf('hold_stop') < p.calls.indexOf('disconnect'));
  p.fail();
  await p.session.start();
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
    ['hold_start', 'hold_stop', 'hold_start', 'hold_stop'],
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
