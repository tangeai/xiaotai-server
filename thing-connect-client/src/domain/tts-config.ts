import type { ComponentConfig, Voice } from './roles.ts';

export function voiceProvider(model?: string) {
  if (model === 'seed-tts-2.0') return 've-seed-tts-2';
  if (model === 'cosyvoice-v3' || model === 'cosyvoice-v3-flash') return 'ali-tts';
}
// Catalog IDs can be shared across providers. Only an explicit provider or a
// known stored model establishes which settings can survive a voice change.
export function effectiveVoiceProvider(provider?: string, model?: string) {
  return provider || voiceProvider(model);
}
export function supportedVoiceModel(model: string): boolean {
  return !!voiceProvider(model);
}
export function voiceConflict(provider: string | undefined, model: string | undefined): boolean {
  const expected = model && voiceProvider(model);
  return !!provider && !!expected && provider !== expected;
}
export function seedTTS(tts?: ComponentConfig): boolean {
  return effectiveVoiceProvider(tts?.provider, tts?.provider_params?.model) === 've-seed-tts-2';
}
// Keep absent overrides absent. Only the slider displays a default, so resolving
// a legacy voice from the catalog never mutates the draft or its dirty baseline.
export function voiceSettings(tts?: ComponentConfig) {
  const params = tts?.provider_params;
  return seedTTS(tts)
    ? { voice: params?.audio?.voice_type || '', rate: params?.audio?.speech_rate, pitch: params?.audio?.pitch_rate }
    : { voice: params?.voice || '', rate: params?.rate, pitch: params?.pitch };
}
// Keep provider-specific fields on same-provider edits; never carry credentials
// or model options into another provider's configuration.
export function configureVoice(old: ComponentConfig | undefined, voice: Voice, rate?: number, pitch?: number): ComponentConfig {
  const provider = voiceProvider(voice.model);
  if (!provider) throw new Error('当前音色模型暂不支持，请重新选择音色');
  const previousProvider = effectiveVoiceProvider(old?.provider, old?.provider_params?.model);
  const same = !previousProvider || previousProvider === provider;
  const previous = same ? old?.provider_params : undefined;
  if (provider === 've-seed-tts-2') {
    if ((rate !== undefined && (!Number.isInteger(rate) || rate < -50 || rate > 100)) ||
        (pitch !== undefined && (!Number.isInteger(pitch) || pitch < -12 || pitch > 12))) throw new Error('语速应为 -50 至 100、音调应为 -12 至 12 的整数');
    return { ...(same ? old : {}), provider, provider_params: { ...previous, model: voice.model, audio: { ...previous?.audio, voice_type: voice.id,
      ...(rate !== undefined ? { speech_rate: rate } : {}), ...(pitch !== undefined ? { pitch_rate: pitch } : {}) } } };
  }
  if ((rate !== undefined && (!Number.isFinite(rate) || rate < 0.5 || rate > 2)) ||
      (pitch !== undefined && (!Number.isFinite(pitch) || pitch < 0.5 || pitch > 2))) throw new Error('语速和音调应为 0.5 至 2');
  return { ...(same ? old : {}), provider, provider_params: { ...previous, model: voice.model, voice: voice.id,
    ...(rate !== undefined ? { rate } : {}), ...(pitch !== undefined ? { pitch } : {}) } };
}

// UI levels use the provider's native units; opening an older role only selects
// the nearest displayed level and never rewrites its saved numeric settings.
export function speechLevelValues(model: string, setting: 'rate' | 'pitch'): readonly [number, number, number] {
  if (model === 'seed-tts-2.0') return setting === 'rate' ? [-20, 0, 20] : [-2, 0, 2];
  return [0.8, 1, 1.2];
}
export function speechLevelValue(levels: readonly number[], position: number): number | undefined {
  if (!Number.isFinite(position)) return;
  return levels[Math.max(0, Math.min(levels.length - 1, Math.round(position)))];
}
export function speechLevelIndex(value: number | undefined, levels: readonly number[]): number {
  if (value === undefined) return 1;
  return levels.reduce((closest, next, index) => Math.abs(next - value) < Math.abs(levels[closest] - value) ? index : closest, 1);
}
