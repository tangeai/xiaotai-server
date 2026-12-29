import assert from 'node:assert/strict';
import test, { type TestContext } from 'node:test';
import { createTalkInput } from '../player/talk-input.ts';
import type { Connection, MediaSDK } from '../player/session.ts';

function fixture(t: TestContext, stop: () => unknown = () => {}, start?: () => Promise<void>) {
  const track = Object.assign(new EventTarget(), { readyState: 'live' });
  const promise = Promise.resolve({ getAudioTracks: () => [track] });
  const devices = {
    getUserMedia() {
      assert.equal(this, devices);
      return promise;
    },
  };
  const original = devices.getUserMedia;
  const previous = Object.getOwnPropertyDescriptor(navigator, 'mediaDevices');
  Object.defineProperty(navigator, 'mediaDevices', { configurable: true, value: devices });
  t.after(() => {
    if (previous) Object.defineProperty(navigator, 'mediaDevices', previous);
    else Reflect.deleteProperty(navigator, 'mediaDevices');
  });
  const sdk = { TiRtcAudioInput: class {
    setOptions() {}
    async start() {
      if (start) return start();
      const result = devices.getUserMedia();
      assert.equal(result, promise);
      await result;
    }
    attach() {}
    detach() {}
    stop = stop;
  } } as unknown as MediaSDK;
  const input = createTalkInput(sdk, {} as Connection, 14);
  const losses: string[] = [];
  const failures: string[] = [];
  return {
    devices, original, track, losses, failures,
    async open() {
      await input.start(reason => losses.push(reason!));
      await input.attach();
    },
    close: () => input.release(() => assert.fail('detach'), true, () => failures.push('locked')),
  };
}

for (const delayed of [false, true]) {
  test('serial stop failures preserve first error, delayed=' + delayed, async t => {
    t.mock.timers.enable({ apis: ['setTimeout'] });
    const error = Error('first');
    let calls = 0;
    let reject!: (reason: Error) => void;
    const f = fixture(t, () => {
      if (++calls === 2) throw Error('retry');
      if (!delayed) throw error;
      return new Promise((_, fail) => { reject = fail; });
    });
    const closing = f.close();
    if (delayed) {
      t.mock.timers.tick(6000);
      assert.equal(calls, 1);
      reject(error);
    }
    await assert.rejects(closing, e => e === error);
    assert.deepEqual(f.failures, ['locked']);
    assert.equal(calls, 2);
  });
}

test('a no-op or hanging retry cannot unlock capture', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  for (const hang of [false, true]) {
    let calls = 0;
    const f = fixture(t, () => {
      if (++calls === 1) throw Error('close');
      if (hang) return new Promise(() => {});
    });
    const closing = f.close();
    assert.deepEqual(f.failures, ['locked']);
    t.mock.timers.tick(5000);
    await assert.rejects(closing, /close/);
    assert.equal(calls, 2);
  }
});

test('successful SDK stop cannot conceal a live track', async t => {
  const f = fixture(t);
  await f.open();
  assert.equal(f.devices.getUserMedia, f.original);
  await assert.rejects(f.close(), /Audio track still live after stop/);
});

for (const mode of ['ended', 'silent', 'manual']) {
  test('capture loss and cleanup: ' + mode, async t => {
    t.mock.timers.enable({ apis: ['setTimeout', 'setInterval'] });
    const f = fixture(t);
    await f.open();
    f.track.readyState = 'ended';
    if (mode === 'manual') await f.close();
    if (mode !== 'silent') f.track.dispatchEvent(new Event('ended'));
    t.mock.timers.tick(mode === 'silent' ? 1000 : 1);
    assert.deepEqual(f.losses, mode === 'manual' ? [] : ['lost']);
    if (mode !== 'manual') await f.close();
    t.mock.timers.tick(2000);
    assert.ok(f.losses.length <= 1);
  });
}

test('read-only mediaDevices is usable and another wrapper survives failed start', async t => {
  const f = fixture(t);
  Object.freeze(f.devices);
  await f.open();
  await f.close();
  const replacement = () => Promise.resolve({ getAudioTracks: () => [] });
  const error = Error('denied');
  const g = fixture(t, undefined, async () => {
    navigator.mediaDevices.getUserMedia = replacement as unknown as MediaDevices['getUserMedia'];
    throw error;
  });
  await assert.rejects(g.open(), e => e === error);
  assert.equal(g.devices.getUserMedia, replacement);
});

test('permission revocation takes priority when ended is delivered first', async t => {
  t.mock.timers.enable({ apis: ['setTimeout', 'setInterval'] });
  const status = Object.assign(new EventTarget(), { state: 'granted' });
  const previous = Object.getOwnPropertyDescriptor(navigator, 'permissions');
  Object.defineProperty(navigator, 'permissions', { configurable: true, value: { query: async () => status } });
  t.after(() => {
    if (previous) Object.defineProperty(navigator, 'permissions', previous);
    else Reflect.deleteProperty(navigator, 'permissions');
  });
  const f = fixture(t);
  await f.open();
  f.track.readyState = 'ended';
  f.track.dispatchEvent(new Event('ended'));
  status.state = 'denied';
  status.dispatchEvent(new Event('change'));
  t.mock.timers.tick(1500);
  assert.deepEqual(f.losses, ['permission']);
  await f.close();
});
