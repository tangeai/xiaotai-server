import type { Connection, MediaSDK } from './session.ts';

export interface TalkInput {
  start(onLoss: () => void): Promise<void>;
  attach(): Promise<void>;
  release(): Promise<void>;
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
    async release() {
      // Issue both immediately even if one throws or never settles. stop()
      // returns the SDK close promise, not an independent track observation.
      await Promise.all([
        (async () => input.detach())(),
        (async () => input.stop())(),
      ]);
    },
  };
};
