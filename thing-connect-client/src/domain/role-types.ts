import { effectiveVoiceProvider, supportedVoiceModel, voiceProvider } from './tts-config.ts';
import type { RoleDraft, Voice } from './roles.ts';
export interface RoleType { id: string; name: string; voice_id: string; voice_model: string; match_kind?: string; prompt: string; sort_order: number; revision: number }
export function availableRoleTypes(items: RoleType[], voices: Voice[]) {
  return items.filter(item => voices.some(voice => voice.id === item.voice_id && voice.model === item.voice_model && supportedVoiceModel(voice.model)));
}
export function typeVoiceLabel(type: RoleType, voice?: Voice): string {
  return (type.match_kind === 'substitute' ? '替代音色' : '类型音色') + ' · ' + (voice?.name || type.voice_id);
}
export function typeVoicePatch(draft: RoleDraft, type: RoleType): Partial<RoleDraft> {
  const provider = voiceProvider(type.voice_model);
  const sameEngine = effectiveVoiceProvider(draft.voiceProvider, draft.voiceModel) === provider;
  // A matching legacy pair can omit its provider. Reapplying it is a no-op,
  // while choosing the same pair with a conflicting provider repairs it.
  if (sameEngine && draft.voiceModel === type.voice_model && draft.voice === type.voice_id) return {};
  const standard = provider === 've-seed-tts-2' ? 0 : 1;
  return { voice: type.voice_id, voiceModel: type.voice_model, voiceProvider: provider,
    ...(!sameEngine ? { rate: standard, pitch: standard } : {}) };
}
// A template is copied into a draft once. Catalog refreshes never reapply it.
export function roleTypePatch(draft: RoleDraft, next: RoleType, previous: RoleType | undefined, keepPrompt: boolean): Partial<RoleDraft> {
  return { typeId: next.id, typeRevision: next.revision, customPrompt: keepPrompt, ...typeVoicePatch(draft, next), prompt: keepPrompt ? draft.prompt : next.prompt,
    ...(!draft.name.trim() || draft.name === previous?.name ? { name: next.name } : {}) };
}

// Legacy roles are matched only when both voice and prompt agree. Shared voices
// cannot identify a type, and catalog refreshes must not rewrite saved prompts.
export function selectedRoleType(draft: RoleDraft, items: RoleType[]): RoleType | undefined {
  if (draft.typeId) return items.find(item => item.id === draft.typeId);
  const matches = items.filter(item => item.voice_id === draft.voice && (!draft.voiceModel || item.voice_model === draft.voiceModel) && item.prompt === draft.prompt);
  return matches.length === 1 ? matches[0] : undefined;
}
