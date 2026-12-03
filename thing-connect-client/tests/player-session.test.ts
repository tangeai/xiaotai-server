import test from 'node:test';
import assert from 'node:assert/strict';
import { MediaSession, streamIds, type MediaSDK, type PlayerState } from '../player/session.ts';

function player(connect: () => Promise<void> = async () => {}) {
  const calls: string[] = [];
  let state: PlayerState;
  const signals: AbortSignal[] = [];
  class Connection {
    connect = connect;
    disconnect() { calls.push('disconnect'); }
    subscribeVideo() { calls.push('subscribe video'); }
    unsubscribeVideo() { calls.push('unsubscribe video'); }
    subscribeAudio() { calls.push('subscribe audio'); }
    unsubscribeAudio() { calls.push('unsubscribe audio'); }
  }
  const output = (name: string) => ({
    attach() { calls.push('attach ' + name); },
    detach() { calls.push('detach ' + name); },
  });
  const sdk: MediaSDK = {
    TiRtc: { initialize() {}, async videoOutputReady() {} },
    TiRtcInitOptions: value => value,
    TiRtcConn: Connection,
    TiRtcAudioOutput: () => output('audio'),
    TiRtcVideoOutput: () => output('video'),
    TiRtcAudioInput: class {
      setOptions() {}
      async start() { calls.push('start mic'); }
      stop() { calls.push('stop mic'); }
      attach() { calls.push('attach mic'); }
      detach() { calls.push('detach mic'); }
    },
  };
  const session = new MediaSession('device', async () => sdk, async signal => {
    signals.push(signal);
    return { token: 'test', app_id: 'app' };
  }, next => { state = next; });
  return { session, calls, signals, state: () => state };
}

test('disconnect releases subscriptions, stops talk and aborts the credential request', async () => {
  const p = player();
  await p.session.start();
  assert.equal(p.state().connected, true);
  p.session.toggleMute();
  await p.session.startTalk();
  assert.equal(p.state().talking, true);
  p.session.close();
  p.session.close();
  assert.equal(p.signals[0].aborted, true);
  assert.deepEqual(p.calls, ['attach video', 'subscribe video', 'attach audio', 'subscribe audio',
    'start mic', 'attach mic', 'stop mic', 'unsubscribe video', 'unsubscribe audio',
    'detach audio', 'detach video', 'detach mic', 'disconnect']);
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
