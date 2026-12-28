import assert from 'node:assert/strict';
import { test } from 'node:test';
import { draftOf, editableVoice, rolePayload, type Role } from '../src/domain/roles.ts';
import { speechLevelIndex, speechLevelValue, speechLevelValues } from '../src/domain/tts-config.ts';

for (const model of ['cosyvoice-v3', 'cosyvoice-v3-flash', 'seed-tts-2.0']) {
  test(model + ' preserves independent settings and unrelated fields across all level pairs', () => {
    const seed = model === 'seed-tts-2.0';
    const rates = seed ? [-20, 0, 20] : [0.8, 1, 1.2];
    const pitches = seed ? [-2, 0, 2] : [0.8, 1, 1.2];
    const tts = seed
      ? { provider: 've-seed-tts-2', provider_params: { model, audio: { voice_type: 'v', speech_rate: 9, pitch_rate: -1, volume: 70 } } }
      : { provider: 'ali-tts', provider_params: { model, voice: 'v', rate: 0.91, pitch: 1.15, volume: 70 } };
    const role = { id: 'r', name: '角色', service_config: { name: 'default', type: 'custom-compose', config: { tts, extra: 42 } } };
    const initial = draftOf(role);
    assert.equal(editableVoice(role, initial, [])?.model, model);
    assert.deepEqual(rolePayload(role, { ...initial, name: '改名' }, []).service_config, role.service_config);
    assert.equal(draftOf(rolePayload(role, { ...initial, rate: rates[0] }, [])).pitch, initial.pitch);
    assert.equal(draftOf(rolePayload(role, { ...initial, pitch: pitches[2] }, [])).rate, initial.rate);
    assert.deepEqual(speechLevelValues(model, 'rate'), rates);
    assert.deepEqual(speechLevelValues(model, 'pitch'), pitches);
    for (const rate of rates) for (const pitch of pitches) {
      const saved = rolePayload(role, { ...initial, rate, pitch }, []);
      const config = saved.service_config?.config;
      const params = config?.tts?.provider_params;
      assert.equal(config?.extra, 42);
      assert.equal(seed ? params?.audio?.volume : params?.volume, 70);
      const reopened = draftOf(saved);
      assert.deepEqual([reopened.rate, reopened.pitch], [rate, pitch]);
    }
  });
}

test('slider events snap to the nearest level and clamp beyond both ends', () => {
  const levels = speechLevelValues('seed-tts-2.0', 'rate');
  for (const [position, expected] of [[-10, -20], [0.49, -20], [0.5, 0], [1.49, 0], [1.5, 20], [100, 20]]) {
    assert.equal(speechLevelValue(levels, position), expected);
  }
  assert.equal(speechLevelValue(levels, NaN), undefined);
  assert.deepEqual([-100, -11, -9, 9, 11, 100].map(x => speechLevelIndex(x, levels)), [0, 0, 1, 1, 2, 2]);
});

test('missing, ambiguous and unsupported voices cannot silently discard speech edits or block renaming', () => {
  const base: Role = { id: 'r', name: '角色', service_config: { name: 'base', type: 'custom-compose', config: { future: 1 } } };
  const draft = draftOf(base);
  assert.equal(editableVoice(base, draft, []), undefined);
  assert.throws(() => rolePayload(base, { ...draft, pitch: 1.2 }, []), /角色类型/);
  assert.deepEqual(rolePayload(base, { ...draft, name: '改名' }, []).service_config, base.service_config);
  const legacy = { id: 'r', name: '角色', user_params: { voice: 'v' } };
  const old = draftOf(legacy);
  const voice = { id: 'v', name: '声音', model: 'cosyvoice-v3' };
  assert.equal(editableVoice(legacy, old, [voice]), voice);
  assert.equal(editableVoice(legacy, old, [voice, { ...voice, model: 'seed-tts-2.0' }]), undefined);
  assert.equal(editableVoice(legacy, old, [{ ...voice, model: 'unknown' }]), undefined);
  assert.equal(rolePayload(legacy, { ...old, name: '改名' }, []).name, '改名');
});
