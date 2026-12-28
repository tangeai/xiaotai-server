import type { Connection, MediaSDK } from './session.ts';

export interface TalkInput {
  // Both observations must belong to this input and this start attempt.
  start(onLoss: () => void): Promise<{ capturedSamples: number; sentAudioBytes: number }>;
  // Idempotent. Resolve only after track termination and local send shutdown.
  release(): Promise<void>;
}

export type TalkFactory = (sdk: MediaSDK, connection: Connection, streamId: number) => TalkInput;
export class UnverifiedTalk extends Error {}

// The bundled TiRtcAudioInput exposes intent only. No supported adapter can
// supply the observations above or notify loss without an ended event.
export const createTalkInput: TalkFactory | undefined = undefined;
