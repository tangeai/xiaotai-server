import assert from 'node:assert/strict';
import { test } from 'node:test';
import { typeVoicePatch } from '../src/domain/role-types.ts';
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

test('late voice resolution leaves edits intact and never turns an absent field into a number', async () => {
  const role = { id: 'r', name: '旧角色', user_params: { voice: 'v' } };
  const draft = draftOf(role);
  const catalog = Promise.resolve([{ id: 'v', name: '音色', model: 'seed-tts-2.0' }]);
  assert.equal(editableVoice(role, draft, []), undefined);
  draft.name = '保留输入';
  draft.prompt = '已编辑内容';
  const voices = await catalog;
  assert.equal(editableVoice(role, draft, voices)?.model, 'seed-tts-2.0');
  assert.deepEqual(draft, { ...draftOf(role), name: '保留输入', prompt: '已编辑内容' });
  assert.equal(rolePayload(role, draft, voices).service_config?.config?.tts, undefined);
  assert.equal(speechLevelIndex(draft.pitch, [-2, 0, 2]), 1);
  const saved = rolePayload(role, { ...draft, rate: 20 }, voices);
  assert.equal(saved.name, draft.name);
  assert.equal(saved.agent_config?.prompt, draft.prompt);
  assert.deepEqual(saved.service_config?.config?.tts?.provider_params?.audio, { voice_type: 'v', speech_rate: 20 });
  assert.equal(draftOf(saved).pitch, undefined);
});

test('single-field edits preserve explicit Seed zero, non-level values and absent overrides', () => {
  for (const value of [undefined, 0, 1]) {
    for (const rateOnly of [true, false]) {
      const other = rateOnly ? 'pitch_rate' : 'speech_rate';
      const audio = { voice_type: 'v', volume: 70, ...(value === undefined ? {} : { [other]: value }) };
      const tts = { provider: 've-seed-tts-2', provider_params: { model: 'seed-tts-2.0', audio } };
      const role = { id: 'r', name: '角色', service_config: { name: 'default', config: { tts } } };
      const change = rateOnly ? { rate: 20 } : { pitch: -2 };
      const saved = rolePayload(role, { ...draftOf(role), ...change }, []);
      assert.deepEqual(saved.service_config?.config?.tts?.provider_params?.audio,
        { ...audio, ...(rateOnly ? { speech_rate: 20 } : { pitch_rate: -2 }) });
      assert.equal(draftOf(saved)[rateOnly ? 'pitch' : 'rate'], value);
    }
  }
});

test('Seed model with no provider preserves raw audio overrides without guessing other providers', () => {
  const model = 'seed-tts-2.0';
  const params = { model, audio: { voice_type: 'v', speech_rate: 13, pitch_rate: -2 } };
  const role = { id: 'r', name: '角色', service_config: { name: 'default', type: 'custom-compose', config: { tts: { provider_params: params } } } };
  const draft = draftOf(role);
  assert.deepEqual([draft.voice, draft.rate, draft.pitch], ['v', 13, -2]);
  assert.equal(speechLevelIndex(draft.rate, speechLevelValues(model, 'rate')), 2);
  assert.deepEqual(rolePayload(role, draft, []).service_config, role.service_config);
  const saved = rolePayload(role, { ...draft, pitch: 2 }, []);
  assert.deepEqual(saved.service_config?.config?.tts?.provider_params?.audio, { ...params.audio, pitch_rate: 2 });
  const other = { ...role, service_config: { config: { tts: { provider: 'custom', provider_params: params } } } };
  assert.equal(editableVoice(other, draftOf(other), []), undefined);
});

test('an explicit provider conflict requires a new voice selection even with a unique catalog match', () => {
  for (const [provider, model] of [['ali-tts', 'seed-tts-2.0'], ['ve-seed-tts-2', 'cosyvoice-v3']]) {
    const params = provider === 'ali-tts' ? { model, voice: 'v', rate: 1, pitch: 1, volume: 70 }
      : { model, audio: { voice_type: 'v', speech_rate: 0, pitch_rate: 0, volume: 70 } };
    const config = { tts: { provider, provider_params: params }, asr: { provider: 'custom' } };
    const role = { id: 'r', name: '角色', service_config: { name: 'default', type: 'custom-compose', config } };
    const draft = draftOf(role);
    const voices = [{ id: 'v', model, name: '音色' }];
    for (const catalog of [voices, []]) {
      assert.equal(editableVoice(role, draft, catalog), undefined);
      const renamed = rolePayload(role, { ...draft, name: '改名' }, catalog);
      assert.deepEqual(renamed.service_config, role.service_config);
      assert.equal(renamed.user_params?.voice, undefined);
      assert.throws(() => rolePayload(role, { ...draft, rate: 20 }, catalog), /音色/);
    }
    const type = { id: 'type', name: '类型', voice_id: 'v', voice_model: model, prompt: '', sort_order: 0, revision: 1 };
    const selected = { ...draft, ...typeVoicePatch(draft, type) };
    assert.equal(editableVoice(role, selected, voices)?.model, model);
    const repaired = rolePayload(role, selected, voices);
    assert.equal(repaired.service_config?.config?.tts?.provider, model === 'seed-tts-2.0' ? 've-seed-tts-2' : 'ali-tts');
    assert.deepEqual(repaired.service_config?.config?.asr, config.asr);
  }
});

test('reselecting the same Seed model on a providerless role retains its raw values', () => {
  const model = 'seed-tts-2.0';
  const type = { id: 'type', name: '类型', voice_id: 'v', voice_model: model, prompt: '', sort_order: 0, revision: 1 };
  const draft = { ...draftOf({}), voice: 'v', voiceModel: model, rate: 13, pitch: -2 };
  for (const settings of [{ rate: 13, pitch: -2 }, { rate: 0, pitch: 0 }, { rate: undefined, pitch: undefined }]) {
    const original = { ...draft, ...settings };
    assert.deepEqual({ ...original, ...typeVoicePatch(original, type) }, original);
  }
});

test('only a compatible provider keeps its parameters when the user chooses another voice', () => {
  const seed = 'seed-tts-2.0', ali = 'cosyvoice-v3';
  const type = (model: string, id: string) => ({
    id: model, name: '类型', voice_id: id, voice_model: model, prompt: '', sort_order: 0, revision: 1,
  });
  for (const fromSeed of [true, false]) for (const explicit of [true, false]) {
    const model = fromSeed ? seed : ali;
    const params = fromSeed
      ? { model, audio: { voice_type: 'v', speech_rate: 13, pitch_rate: -2, volume: 70 } }
      : { model, voice: 'v', pitch: 1.15, volume: 60, language_hints: ['zh'] };
    const tts = {
      ...(explicit ? { provider: fromSeed ? 've-seed-tts-2' : 'ali-tts' } : {}),
      extension: 'source', provider_params: { ...params, custom: true },
    };
    const config = { tts, asr: { provider: 'custom' }, llm: { provider: 'custom' } };
    const role = { id: 'r', name: '角色', service_config: { type: 'custom-compose', name: 'default', config } };
    const draft = draftOf(role);
    function select(next: string, id: string) {
      const selected = { ...draft, ...typeVoicePatch(draft, type(next, id)) };
      const saved = rolePayload(role, selected, [{ id, name: '音色', model: next }]);
      assert.deepEqual(saved.service_config?.config?.asr, config.asr);
      assert.deepEqual(saved.service_config?.config?.llm, config.llm);
      return saved.service_config?.config?.tts;
    }
    assert.deepEqual(select(fromSeed ? ali : seed, 'v'), fromSeed
      ? { provider: 'ali-tts', provider_params: { model: ali, voice: 'v', rate: 1, pitch: 1 } }
      : { provider: 've-seed-tts-2', provider_params: { model: seed, audio: { voice_type: 'v', speech_rate: 0, pitch_rate: 0 } } });
    const compatible = select(fromSeed ? seed : 'cosyvoice-v3-flash', 'next');
    assert.equal(compatible?.extension, 'source');
    assert.equal(compatible?.provider_params?.custom, true);
    if (fromSeed) assert.deepEqual(compatible?.provider_params?.audio,
      { voice_type: 'next', speech_rate: 13, pitch_rate: -2, volume: 70 });
    else assert.deepEqual(compatible?.provider_params,
      { model: 'cosyvoice-v3-flash', voice: 'next', pitch: 1.15, volume: 60, language_hints: ['zh'], custom: true });
    assert.deepEqual(rolePayload(role, { ...draft, name: '改名' }, []).service_config, role.service_config);
  }
});

test('an unidentified source requires explicit selection and never supplies target parameters', () => {
  for (const originalModel of ['legacy-x', undefined]) for (const model of ['seed-tts-2.0', 'cosyvoice-v3']) {
    const tts = { extension: 'source', provider_params: {
      ...(originalModel ? { model: originalModel } : {}), api_key: 'synthetic-marker-151', audio: { speech_rate: 13 },
    } };
    const role = { id: 'r', name: '角色', user_params: { voice: 'v' },
      service_config: { name: 'default', type: 'custom-compose', config: { tts, asr: { custom: true } } } };
    const draft = draftOf(role);
    const voices = [{ id: 'v', model, name: '音色' }];
    assert.equal(editableVoice(role, draft, voices), undefined);
    assert.deepEqual(rolePayload(role, { ...draft, name: '只改名' }, voices).service_config, role.service_config);
    const type = { id: 'type', name: '类型', voice_id: 'v', voice_model: model, prompt: '', sort_order: 0, revision: 1 };
    const selected = { ...draft, ...typeVoicePatch(draft, type) };
    const saved = rolePayload(role, selected, voices);
    assert.deepEqual(saved.service_config?.config?.tts, model === 'seed-tts-2.0'
      ? { provider: 've-seed-tts-2', provider_params: { model, audio: { voice_type: 'v', speech_rate: 0, pitch_rate: 0 } } }
      : { provider: 'ali-tts', provider_params: { model, voice: 'v', rate: 1, pitch: 1 } });
    assert.deepEqual(saved.service_config?.config?.asr, { custom: true });
  }
});
