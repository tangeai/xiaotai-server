import type { Connection, MediaSDK } from './session.ts';

export interface TalkInput {
  start(onLoss: () => void): Promise<void>;
  attach(): Promise<void>;
  release(onDetachFailure: () => void): Promise<void>;
}

export type TalkFactory = (sdk: MediaSDK, connection: Connection, streamId: number) => TalkInput;

export const createTalkInput: TalkFactory = (sdk, connection, streamId) => {
  const input = new sdk.TiRtcAudioInput({ connection, streamId });
  return {
    async start() {
      // The bundled input owns its tracks and has no track-loss callback.
      input.setOptions({ sampleRate: 8000 });
      await input.start();
    },
    async attach() {
      await input.attach();
    },
    async release(onDetachFailure) {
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
      await Promise.all([detached, (async () => input.stop())()]);
    },
  };
};
