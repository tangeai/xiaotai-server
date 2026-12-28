import { defaults } from '../player/controls.ts';
import test from 'node:test';
import assert from 'node:assert/strict';
import { MediaSession, streamIds, type MediaSDK, type PlayerState } from '../player/session.ts';

function player(connect: () => Promise<void> = async () => {}, autoFrame = true, audioOnly: boolean | Record<string, unknown> = false, in_call = false, apple = false) {
  const calls: string[] = [];
  const failures = new Set<string>();
  const mic: { open?: Promise<void>; start?: Promise<void>; attach?: Promise<void> } = {};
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
      attach() { record('attach mic'); return mic.attach; }
      detach() { calls.push('detach mic'); }
    },
  };
  const session = new MediaSession('device', async () => sdk, async signal => {
    signals.push(signal);
    return { token: 'test', app_id: 'app', in_call, player_controls:{can_edit:true,has_override:false,effective:defaults}, ...(audioOnly && { profiles: { stream: audioOnly === true ? { up_video_mt: [] } : audioOnly } }) };
  }, next => { state = next; }, () => apple, async () => {
    record('probe mic');
    await mic.open;
    record('release probe');
  });
  return { mic, session, calls, failures, sent, fail:()=>fail(), connection:()=>connection, signals, emit, frame, state: () => state };
}

test('disconnect releases subscriptions, stops talk and aborts the credential request', async () => {
  const p = player();
  await p.session.start();
  assert.equal(p.state().connected, true);
  p.session.toggleMute();
  await p.session.enableMicrophone();
  await p.session.startTalk();
  assert.equal(p.state().microphone, 'sending');
  p.session.close();
  p.session.close();
  assert.equal(p.signals[0].aborted, true);
  assert.deepEqual(p.calls, ['attach video', 'subscribe video', 'attach audio', 'subscribe audio',
    'probe mic', 'release probe', 'start mic', 'attach mic', 'detach mic', 'stop mic', 'unsubscribe video', 'unsubscribe audio',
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
  p.failures.add('probe mic');
  await p.session.enableMicrophone();
  assert.equal(p.state().message, '无法开启对讲，请检查麦克风后重试');
  await p.session.enableMicrophone();
  const talk = p.session.startTalk();
  assert.equal(p.state().message, '');
  await talk;
  assert.equal(p.state().microphone, 'sending');
  p.session.close();
});

test('one probe, capture only during each press, no attach across a grant or after release', async () => {
  const p = player();
  await p.session.start();
  let grant!: () => void;
  p.mic.open = new Promise(resolve => { grant = resolve; });
  const opening = p.session.enableMicrophone();
  await p.session.enableMicrophone();
  await p.session.startTalk();
  p.session.stopTalk();
  assert.equal(p.state().microphone, 'requesting');
  grant();
  await opening;
  assert.equal(p.state().microphone, 'ready');
  assert.equal(p.state().message, '');
  assert.deepEqual(p.calls.filter(c => c.endsWith('mic')), ['probe mic']);
  for (let i = 0; i < 2; i++) {
    await p.session.startTalk();
    p.session.stopTalk();
    assert.equal(p.state().microphone, 'ready');
  }
  assert.deepEqual(p.calls.filter(c => c.endsWith('mic')),
    ['probe mic', 'start mic', 'attach mic', 'detach mic', 'stop mic', 'start mic', 'attach mic', 'detach mic', 'stop mic']);
  p.session.disableMicrophone();
  assert.equal(p.calls.at(-1), 'stop mic');
  p.session.close();
});

test('cancelled grants cannot revive or replace a reconnected session', async () => {
  for (const denied of [false, true]) {
    const p = player();
    await p.session.start();
    let settle!: () => void;
    p.mic.open = new Promise((resolve, reject) => {
      settle = denied ? () => reject(new Error('open被取消')) : resolve;
    });
    const pending = p.session.enableMicrophone();
    p.emit('connectionStateChange', { state: 'disconnected' });
    assert.equal(p.calls.filter(c => c === 'release probe').length, 0);
    await p.session.start();
    settle();
    await new Promise<void>(resolve => setImmediate(resolve));
    await pending;
    assert.equal(p.state().microphone, 'off');
    assert.equal(p.state().message, '');
    assert.ok(!p.calls.includes('attach mic'));
    assert.equal(p.calls.filter(c => c === 'release probe').length, denied ? 0 : 1);
    p.mic.open = undefined;
    await p.session.enableMicrophone();
    assert.equal(p.state().microphone, 'ready');
    p.session.close();
  }
});

test('late attach completion cannot restart sending or interrupt a new press', async () => {
  const p = player();
  await p.session.start();
  await p.session.enableMicrophone();
  let attach!: () => void;
  p.mic.attach = new Promise(resolve => { attach = resolve; });
  const pending = p.session.startTalk();
  await pending;
  p.session.stopTalk();
  assert.equal(p.calls.at(-1), 'stop mic');
  attach();
  await new Promise(resolve => setImmediate(resolve));
  assert.deepEqual(p.calls.slice(-2), ['stop mic', 'detach mic']);
  let fail!: () => void;
  p.mic.attach = new Promise((_, reject) => { fail = reject; });
  const old = p.session.startTalk();
  await old;
  p.session.stopTalk();
  p.mic.attach = undefined;
  await p.session.startTalk();
  fail();
  await old;
  assert.equal(p.state().microphone, 'sending');
  assert.equal(p.state().message, '');
  p.session.close();
});

test('only known cancellation is silent, failure is actionable and retryable', async () => {
  for (const [error, expected] of [
    ['用户拒绝了录音权限', /权限/], ['此浏览器不支持录音', /不支持/],
    ['无法录音：NotReadableError', /被占用/], ['open被取消', /重试/], ['AbortError', /重试/],
  ] as const) {
    const p = player();
    await p.session.start();
    p.mic.open = Promise.reject(error);
    await p.session.enableMicrophone();
    assert.match(p.state().message, expected);
    assert.equal(p.state().connected, true);
    assert.equal(p.state().microphone, 'off');
    p.mic.open = undefined;
    await p.session.enableMicrophone();
    assert.equal(p.state().message, '');
    assert.equal(p.state().microphone, 'ready');
    p.session.close();
  }
});

test('a hung permission probe has a bounded UI wait without unlocking Recorder on timeout or reconnect', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  for (const end of ['timeout', 'cancel', 'disconnect']) {
    const p = player();
    await p.session.start();
    p.mic.open = new Promise(() => {});
    const waiting = p.session.enableMicrophone();
    t.mock.timers.tick(29_999);
    assert.equal(p.state().microphone, 'requesting');
    if (end === 'cancel') p.session.disableMicrophone();
    if (end === 'disconnect') p.session.close();
    t.mock.timers.tick(1);
    await waiting;
    assert.equal(p.state().microphoneRecovery, end === 'timeout' ? 'timeout' : 'cancelled');
    assert.equal(p.state().microphone, 'off');
    p.session.disableMicrophone();
    await p.session.start();
    t.mock.timers.tick(90_000);
    assert.equal(p.state().connected, true);
    assert.equal(p.state().microphoneRecovery, end === 'timeout' ? 'timeout' : 'cancelled');
    await p.session.enableMicrophone();
    await p.session.enableMicrophone();
    await p.session.startTalk();
    p.session.holds.press('center', defaults.center, 'test');
    assert.equal(p.sent.at(-1)?.control, 'center');
    assert.deepEqual(p.calls.filter(c => c.endsWith('mic')), ['probe mic']);
    p.session.close();
  }
});

test('only probe settlement enables another manual open, stale outcomes leave the new session alone', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  for (const end of ['timeout', 'cancel', 'disconnect']) {
    for (const denied of [false, true]) {
      const p = player();
      await p.session.start();
      let settle!: () => void;
      p.mic.open = new Promise((resolve, reject) => {
        settle = denied ? () => reject(new Error('NotAllowedError')) : resolve;
      });
      const waiting = p.session.enableMicrophone();
      t.mock.timers.tick(100);
      if (end === 'cancel') p.session.disableMicrophone();
      if (end === 'disconnect') p.session.close();
      if (end === 'timeout') t.mock.timers.tick(29_900);
      await waiting;
      await p.session.start();
      await p.session.enableMicrophone();
      assert.equal(p.calls.filter(c => c === 'probe mic').length, 1);
      p.failures.add('attach audio');
      p.session.toggleMute();
      const message = p.state().message;
      assert.ok(message);
      settle();
      await new Promise<void>(resolve => setImmediate(resolve));
      assert.equal(p.state().message, message);
      assert.equal(p.state().microphoneRecovery, undefined);
      assert.equal(p.state().microphone, 'off');
      assert.equal(p.calls.filter(c => c === 'release probe').length, denied ? 0 : 1);
      p.mic.open = undefined;
      await p.session.enableMicrophone();
      t.mock.timers.tick(90_000);
      assert.equal(p.state().microphone, 'ready');
      assert.equal(p.calls.filter(c => c === 'probe mic').length, 2);
      assert.equal(p.calls.filter(c => c === 'release probe').length, denied ? 1 : 2);
      assert.ok(!p.calls.includes('attach mic'));
      p.session.close();
    }
  }
});

test('release or timeout during SDK start never attaches and serializes across reconnect', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  for (const end of ['release', 'timeout', 'disconnect']) {
    for (const deny of [false, true]) {
      const p = player();
      await p.session.start();
      await p.session.enableMicrophone();
      let settle!: () => void;
      p.mic.start = new Promise((resolve, reject) => {
        settle = deny ? () => reject(new Error('NotAllowedError')) : resolve;
      });
      const pending = p.session.startTalk();
      if (end === 'release') p.session.stopTalk();
      if (end === 'disconnect') await p.session.start();
      if (end === 'timeout') t.mock.timers.tick(30_000);
      await p.session.enableMicrophone();
      await p.session.startTalk();
      assert.equal(p.calls.filter(c => c === 'start mic').length, 1);
      assert.equal(p.calls.at(-1) === 'stop mic' || end === 'disconnect', true);
      settle();
      await pending;
      await new Promise(resolve => setImmediate(resolve));
      assert.ok(!p.calls.includes('attach mic'));
      assert.equal(p.state().message, '');
      assert.equal(p.state().microphoneRecovery, undefined);
      p.mic.start = undefined;
      await p.session.enableMicrophone();
      await p.session.startTalk();
      assert.equal(p.state().microphone, 'sending');
      p.session.close();
    }
  }
});
