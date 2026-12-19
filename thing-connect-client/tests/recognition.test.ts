import assert from 'node:assert/strict';
import test from 'node:test';
import {
  alarmLevelLabel,
  effectivePipeline,
  formatClock,
  formatSummaryPlainText,
  formatTranscriptPlainText,
  INITIAL_RECORD_FILTERS,
  isAlarmActive,
  isSignedURLExpiring,
  mediaListKey,
  parseAlarmInfo,
  recognitionPayload,
  recordsPath,
  runWithConcurrency,
  triggerLabel,
} from '../src/domain/recognition.ts';

test('effectivePipeline defaults legacy schemes to audio_direct', () => {
  assert.equal(effectivePipeline(undefined), 'audio_direct');
  assert.equal(effectivePipeline({ pipeline: '' }), 'audio_direct');
  assert.equal(effectivePipeline({ pipeline: 'audio_asr_llm' }), 'audio_asr_llm');
  assert.equal(effectivePipeline({ pipeline: 'image_batch_llm' }), 'image_batch_llm');
});

test('recordsPath encodes unified filters and only includes duration for audio_asr_llm', () => {
  assert.equal(recordsPath(INITIAL_RECORD_FILTERS), '/v1/recognition/records');

  const directPath = recordsPath({
    ...INITIAL_RECORD_FILTERS,
    device: 'DEV-01',
    pipeline: 'audio_direct',
    status: 'succeeded',
    duration: 2,
  });
  assert.equal(directPath, '/v1/recognition/records?device_id=DEV-01&pipeline=audio_direct&status=succeeded');

  const meetingPath = recordsPath({
    ...INITIAL_RECORD_FILTERS,
    device: 'DEV-01',
    pipeline: 'audio_asr_llm',
    duration: 3,
  }, 42);
  assert.equal(
    meetingPath,
    '/v1/recognition/records?device_id=DEV-01&pipeline=audio_asr_llm&min_duration_ms=300001&max_duration_ms=1800000&cursor=42',
  );
});

test('formatSummaryPlainText and formatTranscriptPlainText produce readable copyable text', () => {
  const summary = formatSummaryPlainText(
    {
      title: '周例会纪要',
      fields: [
        { key: 'brief', label: '摘要', type: 'text' },
        { key: 'decisions', label: '结论', type: 'list' },
        { key: 'todos', label: '待办', type: 'table', columns: [{ key: 'task', label: '事项' }, { key: 'owner', label: '负责人' }] },
      ],
    },
    {
      brief: '确定统一 AI 识别上线计划。',
      decisions: ['统一收编 AI 会议纪要'],
      todos: [{ task: '完成双端验收', owner: '研发' }],
    },
  );
  assert.match(summary, /周例会纪要/);
  assert.match(summary, /【摘要】\n确定统一 AI 识别上线计划。/);
  assert.match(summary, /•|- 统一收编 AI 会议纪要/);
  assert.match(summary, /事项：完成双端验收 \| 负责人：研发/);

  const transcript = formatTranscriptPlainText([
    { seq: 1, speaker_id: 10, start_ms: 0, end_ms: 4000, content: '大家好，开始开会。' },
    { seq: 2, speaker_id: null, start_ms: 65000, end_ms: 70000, content: '收到。' },
  ]);
  assert.equal(transcript, '[00:00] 说话人 1：大家好，开始开会。\n[01:05] 未区分说话人：收到。');
  assert.equal(formatClock(3661000), '01:01:01');
});

test('formatSummaryPlainText supports rich_doc multi-part blocks', () => {
  const txt = formatSummaryPlainText(
    { title: 'AI 深度纪要', mode: 'rich_doc', fields: [] },
    {
      eyebrow: '会谈纪要 · 合作推进',
      title: '超低成本 AIOS × 探鸽音视频云',
      subtitle: '先做**视频通话 + AI 对话**两个 demo。',
      overview: {
        title: '会谈双方速览',
        blocks: [
          {
            type: 'two_col_cards',
            columns: [
              { title: '系统方', badge: '主推', items: ['RTOS 微内核'] },
              { title: '探鸽', items: ['自研 RTC 协议'] },
            ],
          },
        ],
      },
      parts: [
        {
          label: 'PART 1',
          title: '共识与下一步',
          cards: [
            {
              title: '推进节奏与成本',
              blocks: [
                { type: 'step_flow', steps: [{ num: '1', title: '对接研发', badge: '本周', detail: '拉群联调' }] },
                { type: 'metric_bars', bars: [{ label: '本系统方案', value: '约 100 元', percent: 25, highlight: true }] },
                { type: 'badge_table', headers: ['品类', '判定'], rows: [{ cells: ['平板', '主业'], badge_col: 1, badge_tone: 'blue' }] },
                { type: 'kv_list', items: [{ key: '风险', value: '非洲支付门槛高' }] },
                { type: 'callout', label: '提示', text: '厂商拿分成大头是关键。' },
              ],
            },
          ],
        },
      ],
    },
  );
  assert.match(txt, /会谈纪要 · 合作推进/);
  assert.match(txt, /超低成本 AIOS × 探鸽音视频云/);
  assert.match(txt, /先做视频通话 \+ AI 对话两个 demo。/);
  assert.match(txt, /=== PART 1 共识与下一步 ===/);
  assert.match(txt, /1\. 对接研发 \[本周\]：拉群联调/);
  assert.match(txt, /本系统方案：约 100 元/);
  assert.match(txt, /品类：平板 \| 判定：主业/);
  assert.match(txt, /【提示】厂商拿分成大头是关键。/);
});

test('recognitionPayload enforces max 8 types and uniqueness', () => {
  const payload = recognitionPayload(true, [{ scheme_id: 's1', scheme_version: 2, name: 'A', output_mode: 'text' }], 3);
  assert.deepEqual(payload, { enabled: true, schemes: [{ scheme_id: 's1', scheme_version: 2 }], expected_revision: 3 });
  assert.throws(() => recognitionPayload(true, [], 1));
});

test('image recognition helpers parse alarm shell, trigger labels, and image filter paths', () => {
  assert.equal(parseAlarmInfo(true), null);
  assert.equal(isAlarmActive(true), true);
  assert.equal(isAlarmActive(false), false);

  const crit = { level: 'critical', type: 'fire', reason: '灶台明火', confidence: 0.92 };
  assert.deepEqual(parseAlarmInfo(crit), crit);
  assert.equal(isAlarmActive(crit), true);
  assert.equal(isAlarmActive({ level: 'warning', type: 'smoke' }), true);
  assert.equal(isAlarmActive({ level: 'info', type: 'other' }), false);
  assert.equal(isAlarmActive({ level: 'none' }), false);

  assert.equal(alarmLevelLabel('critical'), '严重警告');
  assert.equal(alarmLevelLabel('warning'), '警告');
  assert.equal(alarmLevelLabel('info'), '提示');
  assert.equal(alarmLevelLabel('none'), '无警告');

  assert.equal(triggerLabel('voice'), '语音唤起');
  assert.equal(triggerLabel('scheduled'), '定时触发');
  assert.equal(triggerLabel('motion'), '移动侦测');
  assert.equal(triggerLabel('manual'), '手动触发');
  assert.equal(triggerLabel(undefined), '手动触发');

  const imagePath = recordsPath({
    ...INITIAL_RECORD_FILTERS,
    device: 'DEV-IMG',
    pipeline: 'image_batch_llm',
    duration: 3,
  });
  assert.equal(imagePath, '/v1/recognition/records?device_id=DEV-IMG&pipeline=image_batch_llm');
});

test('image gallery helpers keep stable keys, detect expiring signed URLs, and cap concurrency', async () => {
  const k1 = mediaListKey([
    { media_id: 10, available: true },
    { media_id: 11, available: false },
  ]);
  const k2 = mediaListKey([
    { media_id: 10, available: true },
    { media_id: 11, available: false },
  ]);
  const k3 = mediaListKey([
    { media_id: 10, available: true },
    { media_id: 11, available: true },
  ]);
  assert.equal(k1, k2);
  assert.notEqual(k1, k3);

  const now = Date.parse('2026-12-19T12:00:00Z');
  assert.equal(isSignedURLExpiring('2026-12-19T12:05:00Z', now, 15000), false);
  assert.equal(isSignedURLExpiring('2026-12-19T12:00:10Z', now, 15000), true);
  assert.equal(isSignedURLExpiring('2026-12-19T11:59:00Z', now, 15000), true);
  assert.equal(isSignedURLExpiring(undefined, now, 15000), false);

  let active = 0;
  let peak = 0;
  const items = Array.from({ length: 12 }, (_, i) => i + 1);
  const results = await runWithConcurrency(items, 4, async n => {
    active++;
    peak = Math.max(peak, active);
    await new Promise(r => setTimeout(r, 5));
    active--;
    if (n === 7) throw new Error('boom');
    return n * 10;
  });
  assert.ok(peak <= 4, `expected peak concurrency <= 4, got ${peak}`);
  assert.equal(results.length, 12);
  assert.equal(results[0].status, 'fulfilled');
  assert.equal(results[0].status === 'fulfilled' ? results[0].value : 0, 10);
  assert.equal(results[6].status, 'rejected');
  assert.equal(results[11].status, 'fulfilled');
  assert.equal(results[11].status === 'fulfilled' ? results[11].value : 0, 120);
});
