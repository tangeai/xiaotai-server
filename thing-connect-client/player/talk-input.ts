import type { Connection, MediaSDK } from './session.ts';

export interface TalkInput {
  start(onLoss: (reason?: 'permission') => void): Promise<void>;
  attach(): Promise<void>;
  release(onDetachFailure: () => void, retryStop: boolean): Promise<void>;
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

export const createTalkInput: TalkFactory = (sdk, connection, streamId) => {
  const input = new sdk.TiRtcAudioInput({ connection, streamId });
  const permission = new AbortController();
  async function stop(retryStop: boolean) {
    try {
      await input.stop();
    } catch (error) {
      // Do not race a pending close. After rejection, make one independent
      // best-effort attempt on this input only, retaining the original lock.
      if (retryStop) {
        try { void Promise.resolve(input.stop()).catch(() => {}); } catch { /* still locked */ }
      }
      throw error;
    }
  }
  return {
    async start(onLoss) {
      void watchPermission(permission.signal, () => onLoss('permission'));
      input.setOptions({ sampleRate: 8000 });
      await input.start();
    },
    async attach() {
      await input.attach();
    },
    async release(onDetachFailure, retryStop) {
      permission.abort();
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
      const results = await Promise.allSettled([detached, stop(retryStop)]);
      for (const result of results) if (result.status === 'rejected') throw result.reason;
    },
  };
};
