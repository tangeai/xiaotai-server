import type { Connection, MediaSDK } from './session.ts';

// Completion requires both capture and local transmission. A loss of either
// must invalidate this attempt, including when the browser emits no ended event.
export interface TalkInput {
  start(onLoss: () => void): Promise<void>;
  release(): Promise<void>;
}

export class UnverifiedTalk extends Error {}

export function createTalkInput(sdk: MediaSDK, connection: Connection, streamId: number): TalkInput {
  const input = new sdk.TiRtcAudioInput({ connection, streamId });
  return {
    async start() {
      input.setOptions({ sampleRate: 8000 });
      await input.start();
      // This SDK exposes neither a capture callback nor a local send receipt.
      // Never attach an unobservable continuous stream.
      throw new UnverifiedTalk();
    },
    async release() {
      // Issue both calls immediately even if detach fails or never settles.
      const results = await Promise.allSettled([
        (async () => input.detach())(),
        (async () => input.stop())(),
      ]);
      if (results.some(result => result.status === 'rejected')) throw new UnverifiedTalk();
    },
  };
}
