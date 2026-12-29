import type { Connection, MediaSDK } from './session.ts';

export interface TalkInput {
  start(onLoss: (reason?: 'permission' | 'lost') => void): Promise<void>;
  attach(): Promise<void>;
  release(onDetachFailure: () => void, retryStop: boolean, onStopFailure: () => void): Promise<void>;
}

export type TalkFactory = (sdk: MediaSDK, connection: Connection, streamId: number) => TalkInput;

// PermissionStatus is independent of the SDK-owned track. A prompt alone
// may be the initial request. Only a prior grant makes its removal observable.
async function watchPermission(signal: AbortSignal, revoked: () => void) {
  try {
    const status = await navigator.permissions.query({ name: 'microphone' as PermissionName });
    if (signal.aborted) return;
    let granted = false;
    const check = () => {
      if (signal.aborted) return;
      if (status.state === 'granted') granted = true;
      else if (granted || status.state === 'denied') revoked();
    };
    status.addEventListener('change', check, { signal });
    check();
  } catch {
    // Older WebViews may not support microphone permission queries.
  }
}

// Observe only during SDK acquisition. Never replace its promise or own the stream.
function observeAudio(record: (track: MediaStreamTrack) => void) {
  try {
    const devices = navigator.mediaDevices;
    const original = devices?.getUserMedia;
    if (!original) return;
    const own = Object.hasOwn(devices, 'getUserMedia');
    function observe(this: MediaDevices, ...args: Parameters<typeof original>) {
      const result = original.apply(this, args);
      void result.then(stream => stream.getAudioTracks().forEach(record)).catch(() => {});
      return result;
    }
    devices.getUserMedia = observe;
    return () => {
      try {
        if (devices.getUserMedia !== observe) return;
        if (own) devices.getUserMedia = original;
        else Reflect.deleteProperty(devices, 'getUserMedia');
      } catch { /* The host may have locked the property during the prompt. */ }
    };
  } catch { /* Legacy or read-only WebView. */ }
}

export const createTalkInput: TalkFactory = (sdk, connection, streamId) => {
  const input = new sdk.TiRtcAudioInput({ connection, streamId });
  const controller = new AbortController();
  const { signal } = controller;
  const tracks = new Set<MediaStreamTrack>();
  const live = () => [...tracks].some(track => track.readyState === 'live');
  let poll: ReturnType<typeof setInterval> | undefined;
  let notifyLoss: ((reason: 'lost' | 'permission') => void) | undefined;
  function check() {
    if (!signal.aborted && tracks.size && !live()) {
      notifyLoss?.('lost');
      notifyLoss = undefined;
    }
  }
  async function stop(retryStop: boolean, onFailure: () => void) {
    try {
      await input.stop();
    } catch (error) {
      // A recorder cleared before close can make the next stop a no-op.
      onFailure();
      if (retryStop) {
        let timer: ReturnType<typeof setTimeout> | undefined;
        try {
          await Promise.race([input.stop(), new Promise<void>(resolve => {
            timer = setTimeout(resolve, 5000);
          })]);
        } catch { /* Keep the first failure even if cleanup also fails. */ }
        finally { clearTimeout(timer); }
      }
      throw error;
    }
    if (live()) throw new Error('Audio track still live after stop');
  }
  return {
    async start(onLoss) {
      notifyLoss = onLoss;
      void watchPermission(signal, () => {
        notifyLoss?.('permission');
        notifyLoss = undefined;
      });
      input.setOptions({ sampleRate: 8000 });
      const restore = observeAudio(track => {
        tracks.add(track);
        // Give permission changes from the same revocation priority.
        track.addEventListener('ended', () => setTimeout(check, 0), { once: true, signal });
      });
      try { await input.start(); }
      finally { restore?.(); }
    },
    async attach() {
      await input.attach();
      if (!signal.aborted && tracks.size) poll = setInterval(check, 1000);
    },
    async release(onDetachFailure, retryStop, onStopFailure) {
      controller.abort();
      clearInterval(poll);
      // The bundled SDK detaches synchronously and returns a settled promise.
      // If that acknowledgement is missing, isolate the transport before the
      // next task can send another packet. Never wait for stop to do so.
      const detached = new Promise<void>((resolve, reject) => {
        Promise.resolve(input.detach()).then(() => resolve(), reject);
        queueMicrotask(() => reject(new Error('Audio detach did not settle')));
      }).catch(error => {
        onDetachFailure();
        throw error;
      });
      // A rejected detach must not let a second release race an unresolved stop.
      const results = await Promise.allSettled([detached, stop(retryStop, onStopFailure)]);
      for (const result of results) if (result.status === 'rejected') throw result.reason;
    },
  };
};
