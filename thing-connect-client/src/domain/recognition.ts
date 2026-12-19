export type Pipeline = 'audio_direct' | 'audio_asr_llm' | 'image_batch_llm';

export type FormatColumn = { key: string; label: string };
export type FormatDisplay = 'headline' | 'lead' | 'tags' | 'timeline' | 'flow' | 'cards' | 'callout';
export type FormatField = FormatColumn & { type: 'text' | 'list' | 'table'; display?: FormatDisplay; columns?: FormatColumn[] };
export type FormatSpec = { title: string; mode?: 'rich_doc'; fields: FormatField[] };

export interface RichColumnCard { title: string; badge?: string; subtitle?: string; items: string[] }
export interface RichLayer { title: string; detail?: string; highlight?: boolean; arrow?: string }
export interface RichStep { num?: string; title: string; badge?: string; detail: string }
export interface RichMetricBar { label: string; value: string; percent: number; highlight?: boolean }
export interface RichTableRow { cells: string[]; badge_col?: number; badge_tone?: 'blue' | 'green' | 'amber' | 'gray' }
export interface RichKVItem { key: string; value: string }
export interface RichBlock {
  type: 'paragraph' | 'callout' | 'two_col_cards' | 'layer_diagram' | 'step_flow' | 'metric_bars' | 'badge_table' | 'kv_list' | string;
  text?: string;
  label?: string;
  note?: string;
  columns?: RichColumnCard[];
  layers?: RichLayer[];
  steps?: RichStep[];
  bars?: RichMetricBar[];
  headers?: string[];
  rows?: RichTableRow[];
  items?: RichKVItem[];
}
export interface RichCard { title?: string; intro?: string; blocks: RichBlock[]; footer?: string }
export interface RichPart { label: string; title: string; subtitle?: string; cards: RichCard[] }
export interface RichDocument { eyebrow?: string; title: string; subtitle?: string; overview?: RichCard; parts: RichPart[] }

export interface SchemeCapabilities {
  playback_enabled: boolean;
  download_audio_enabled: boolean;
  export_pdf_enabled: boolean;
  export_text_enabled: boolean;
  view_media_enabled?: boolean;
  download_media_enabled?: boolean;
}

export interface RetentionConfig {
  media_days: number;
  result_days: number;
}

export interface Scheme {
  scheme_id: string;
  scheme_version: number;
  name: string;
  description?: string;
  pipeline?: Pipeline | string;
  media_type?: string;
  owner_only?: boolean;
  output_mode: string;
  limits?: { max_file_bytes?: number; max_audio_seconds: number; format_limits?: { ogg?: number; wav?: number } };
  capabilities?: SchemeCapabilities;
  retention?: RetentionConfig;
}

export interface DeviceCapabilities {
  pipelines?: string[];
  audio_formats?: { codec: string; container: string; sample_rate_hz: number; channels: number }[];
  image_formats?: { container: string; max_file_bytes?: number; max_batch_files?: number; max_batch_bytes?: number }[];
  updated_at?: string;
}

export interface RecognitionConfig {
  policy: {
    enabled: boolean;
    allowed?: boolean;
    revision: number;
    monthly_limit: number;
    monthly_audio_seconds?: number;
    monthly_image_limit?: number;
  };
  schemes: Scheme[];
  usage: { used: number; audio_seconds?: number; image_count?: number; month?: string };
  effective_enabled?: boolean;
  capabilities?: DeviceCapabilities;
  is_owner?: boolean;
}

export const RECORD_STATUSES = ['queued', 'processing', 'succeeded', 'partial_failed', 'failed', 'unknown', 'cancelled'] as const;
export type RecordStatus = typeof RECORD_STATUSES[number];

export interface RecognitionFailure { code: number; msg: string }
export interface AlarmInfo {
  level: 'none' | 'info' | 'warning' | 'critical' | string;
  type?: string;
  reason?: string;
  confidence?: number;
}
export interface RecognitionResultData {
  summary: string;
  speech_text?: string;
  alarm: boolean | AlarmInfo;
  labels?: string[];
  details?: Record<string, unknown>;
}
export interface ASRStage { status: string; segment_count: number; diarization: boolean; error?: RecognitionFailure | null }
export interface SummaryStage {
  status: string;
  output_schema?: FormatSpec | null;
  structured_result?: Record<string, unknown> | null;
  reason?: string;
  error?: RecognitionFailure | null;
}
export interface VisionStage {
  status: string;
  batch_mode?: string;
  schema_version?: number;
  output_schema?: FormatSpec | null;
  reason?: string;
  repaired?: boolean;
  alarm_downgraded?: boolean;
  fallback_text?: string;
  error?: RecognitionFailure | null;
}

export interface RecognitionItem {
  item_id: string;
  order: number;
  scheme_id: string;
  scheme_version: number;
  schema_version?: number;
  name: string;
  pipeline?: Pipeline | string;
  output_mode: string;
  status: string;
  overall_status?: string;
  result?: RecognitionResultData | null;
  error?: RecognitionFailure | null;
  asr?: ASRStage | null;
  summary_stage?: SummaryStage | null;
  vision_stage?: VisionStage | null;
  speech?: { status: string; url?: string; format?: string; error?: RecognitionFailure | null };
}

export interface RecognitionTask {
  cursor?: number;
  public_id: string;
  request_id: string;
  device_id: string;
  pipeline?: Pipeline | string;
  primary_scheme_id?: string;
  media_type?: string;
  media_count?: number;
  file_bytes?: number;
  duration_ms?: number;
  result_expires_at?: string | null;
  question?: string;
  trigger?: string;
  status: RecordStatus | string;
  status_revision?: number;
  results: RecognitionItem[];
  error?: RecognitionFailure | null;
  created_at: string;
}

export interface MediaView {
  media_id: number;
  role: 'source' | 'tts_audio' | string;
  item_id?: string;
  seq: number;
  media_type: string;
  container: string;
  codec?: string;
  mime_type: string;
  file_bytes: number;
  duration_ms?: number;
  width?: number;
  height?: number;
  expires_at?: string | null;
  available: boolean;
}

export interface MediaURLResult {
  url: string;
  expires_at: string;
  filename: string;
  mime_type: string;
}

export interface TranscriptSegment {
  seq: number;
  speaker_id: number | null;
  start_ms: number;
  end_ms: number;
  content: string;
}

export interface RecordDetail {
  task: RecognitionTask;
  media: MediaView[];
  capabilities: SchemeCapabilities;
}

export interface RecordBatch<T> {
  items: T[];
  next_cursor: number | null;
}

export interface RecordFilters {
  device: string;
  pipeline: '' | Pipeline;
  status: '' | RecordStatus;
  duration: number;
  start: string;
  end: string;
}

export const INITIAL_RECORD_FILTERS: RecordFilters = {
  device: '',
  pipeline: '',
  status: '',
  duration: 0,
  start: '',
  end: '',
};

export const DURATION_FILTER_OPTIONS = ['全部时长', '不足 1 分钟', '1 至 5 分钟', '5 至 30 分钟', '30 分钟以上'];

const DURATION_RANGES: [number, number?][] = [
  [0, 59999],
  [60000, 300000],
  [300001, 1800000],
  [1800001],
];

export function effectivePipeline(value?: { pipeline?: string } | string): Pipeline {
  const raw = typeof value === 'string' ? value : value?.pipeline;
  if (raw === 'audio_asr_llm') return 'audio_asr_llm';
  if (raw === 'image_batch_llm') return 'image_batch_llm';
  return 'audio_direct';
}

export function parseAlarmInfo(alarm?: boolean | AlarmInfo | null): AlarmInfo | null {
  if (!alarm || typeof alarm !== 'object') return null;
  return alarm;
}

export function isAlarmActive(alarm?: boolean | AlarmInfo | null): boolean {
  if (typeof alarm === 'boolean') return alarm;
  const info = parseAlarmInfo(alarm);
  return Boolean(info && (info.level === 'warning' || info.level === 'critical'));
}

export function alarmLevelLabel(level?: string): string {
  switch (level) {
    case 'critical':
      return '严重警告';
    case 'warning':
      return '警告';
    case 'info':
      return '提示';
    default:
      return '无警告';
  }
}

export function triggerLabel(trigger?: string): string {
  switch (trigger) {
    case 'voice':
      return '语音唤起';
    case 'scheduled':
      return '定时触发';
    case 'motion':
      return '移动侦测';
    default:
      return '手动触发';
  }
}

export function recognitionPayload(enabled: boolean, selected: Scheme[], revision: number) {
  if (selected.length > 8) throw new Error('最多选择 8 个识别类型');
  if (enabled && !selected.length) throw new Error('请至少选择一个识别类型');
  if (new Set(selected.map(s => s.scheme_id)).size !== selected.length) throw new Error('识别类型不能重复');
  return { enabled, schemes: selected.map(({ scheme_id, scheme_version }) => ({ scheme_id, scheme_version })), expected_revision: revision };
}

export function moveScheme(items: Scheme[], index: number, offset: number) {
  const target = index + offset;
  if (index < 0 || index >= items.length || target < 0 || target >= items.length) return items;
  const result = [...items]; const [item] = result.splice(index, 1); result.splice(target, 0, item); return result;
}

const pad = (n: number) => String(n).padStart(2, '0');

export function formatClock(ms: number) {
  const total = Math.max(0, Math.floor((ms || 0) / 1000));
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  return h > 0 ? `${pad(h)}:${pad(m)}:${pad(s)}` : `${pad(m)}:${pad(s)}`;
}

export function formatDurationLabel(ms?: number) {
  if (!ms || ms <= 0) return '0 秒';
  const total = Math.round(ms / 1000);
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  if (h > 0) return `${h} 小时 ${m} 分 ${s} 秒`;
  if (m > 0) return `${m} 分 ${s} 秒`;
  return `${s} 秒`;
}

export function formatBytes(bytes?: number) {
  if (!bytes || bytes <= 0) return '';
  if (bytes >= 1048576) return `${(bytes / 1048576).toFixed(1)} MB`;
  if (bytes >= 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${bytes} B`;
}

// Stable key for image media list so parent array re-creation does not re-fetch URLs.
export function mediaListKey(items: Pick<MediaView, 'media_id' | 'available'>[]): string {
  return items.map(m => `${m.media_id}:${m.available ? 1 : 0}`).join(',');
}

// Returns true when a signed URL is missing or within skewMs (default 15s) of expiry.
export function isSignedURLExpiring(expiresAt?: string, nowMs = Date.now(), skewMs = 15000): boolean {
  if (!expiresAt) return false;
  const expMs = Date.parse(expiresAt);
  if (!Number.isFinite(expMs)) return false;
  return expMs - nowMs <= skewMs;
}

// Executes async tasks with bounded concurrency while preserving input order.
export async function runWithConcurrency<T, R>(
  items: T[],
  limit: number,
  worker: (item: T) => Promise<R>,
): Promise<PromiseSettledResult<R>[]> {
  const results = new Array<PromiseSettledResult<R>>(items.length);
  const concurrency = Math.max(1, Math.min(limit, items.length || 1));
  let cursor = 0;
  async function runner() {
    while (cursor < items.length) {
      const idx = cursor++;
      try {
        const value = await worker(items[idx]);
        results[idx] = { status: 'fulfilled', value };
      } catch (reason) {
        results[idx] = { status: 'rejected', reason };
      }
    }
  }
  await Promise.all(Array.from({ length: concurrency }, () => runner()));
  return results;
}

function calendar(d: Date) {
  return [d.getFullYear(), pad(d.getMonth() + 1), pad(d.getDate())].join('-');
}

export function formatTimestamp(value?: string | number) {
  if (!value) return '—';
  const d = typeof value === 'number' ? new Date(value * 1000) : new Date(value);
  if (Number.isNaN(d.getTime())) return String(value);
  return `${calendar(d)} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

function dateBoundary(value: string, nextDay: boolean) {
  const [year, month, day] = value.split('-').map(Number);
  const d = new Date(year, month - 1, day + Number(nextDay));
  const offset = -d.getTimezoneOffset();
  const minutes = Math.abs(offset);
  return `${calendar(d)}T${pad(d.getHours())}:${pad(d.getMinutes())}:00${offset < 0 ? '-' : '+'}${pad(Math.floor(minutes / 60))}:${pad(minutes % 60)}`;
}

export function recordsPath(f: RecordFilters, cursor?: number) {
  const params: Record<string, string> = {};
  if (f.device) params.device_id = f.device;
  if (f.pipeline) params.pipeline = f.pipeline;
  if (f.status) params.status = f.status;
  if (f.pipeline === 'audio_asr_llm' && f.duration > 0) {
    const range = DURATION_RANGES[f.duration - 1];
    if (range) {
      params.min_duration_ms = String(range[0]);
      if (range[1] !== undefined) params.max_duration_ms = String(range[1]);
    }
  }
  if (f.start) params.start_time = dateBoundary(f.start, false);
  if (f.end) params.end_time = dateBoundary(f.end, true);
  if (cursor != null && cursor > 0) params.cursor = String(cursor);
  // WeChat may lack the browser URLSearchParams API.
  const query = typeof URLSearchParams === 'undefined'
    ? Object.entries(params).map(([k, v]) => `${k}=${encodeURIComponent(v)}`).join('&')
    : new URLSearchParams(params).toString();
  return '/v1/recognition/records' + (query ? `?${query}` : '');
}

function cleanBold(value: unknown): string {
  return typeof value === 'string' && value.trim() ? value.trim().replace(/\*\*/g, '') : '—';
}

function formatRichCardPlainText(card: RichCard, lines: string[]) {
  if (card.title) lines.push('', `[${cleanBold(card.title)}]`);
  if (card.intro) lines.push(cleanBold(card.intro));
  for (const blk of card.blocks || []) {
    if (blk.type === 'paragraph' && blk.text) lines.push(cleanBold(blk.text));
    else if (blk.type === 'callout' && blk.text) lines.push(`【${blk.label || '提示'}】${cleanBold(blk.text)}`);
    else if (blk.type === 'two_col_cards') {
      for (const col of blk.columns || []) {
        lines.push(`${col.title}${col.badge ? `（${col.badge}）` : ''}：`);
        for (const it of col.items || []) lines.push(`- ${cleanBold(it)}`);
      }
    } else if (blk.type === 'layer_diagram') {
      const layers = blk.layers || [];
      layers.forEach((l, i) => {
        lines.push(`${cleanBold(l.title)}${l.detail ? `：${cleanBold(l.detail)}` : ''}`);
        if (i < layers.length - 1) lines.push(l.arrow ? `  ↓ ${l.arrow}` : '  ↓');
      });
      if (blk.note) lines.push(cleanBold(blk.note));
    } else if (blk.type === 'step_flow') {
      for (const st of blk.steps || []) {
        lines.push(`${st.num || '•'}. ${cleanBold(st.title)}${st.badge ? ` [${st.badge}]` : ''}：${cleanBold(st.detail)}`);
      }
    } else if (blk.type === 'metric_bars') {
      for (const bar of blk.bars || []) lines.push(`- ${bar.label}：${bar.value}`);
      if (blk.note) lines.push(cleanBold(blk.note));
    } else if (blk.type === 'badge_table') {
      const headers = blk.headers || [];
      for (const row of blk.rows || []) {
        const cols = (row.cells || []).map((c, i) => (headers[i] ? `${headers[i]}：${cleanBold(c)}` : cleanBold(c)));
        lines.push(`- ${cols.join(' | ')}`);
      }
    } else if (blk.type === 'kv_list') {
      for (const it of blk.items || []) lines.push(`- ${cleanBold(it.key)}：${cleanBold(it.value)}`);
    }
  }
  if (card.footer) lines.push(cleanBold(card.footer));
}

export function formatSummaryPlainText(schema: FormatSpec, result: Record<string, unknown>): string {
  if (schema.mode === 'rich_doc') {
    const doc = result as unknown as RichDocument;
    const lines: string[] = [];
    if (doc.eyebrow) lines.push(cleanBold(doc.eyebrow));
    lines.push(cleanBold(doc.title || schema.title || 'AI 深度纪要'));
    if (doc.subtitle) lines.push(cleanBold(doc.subtitle));
    if (doc.overview) formatRichCardPlainText(doc.overview, lines);
    for (const part of doc.parts || []) {
      lines.push('', `=== ${part.label} ${part.title} ===`);
      if (part.subtitle) lines.push(cleanBold(part.subtitle));
      for (const card of part.cards || []) formatRichCardPlainText(card, lines);
    }
    return lines.join('\n');
  }
  const lines: string[] = [schema.title || '会议纪要'];
  for (const field of schema.fields) {
    lines.push('', `【${field.label}】`);
    const content = result[field.key];
    if (field.type === 'text') {
      lines.push(cleanBold(content));
    } else if (field.type === 'list') {
      if (Array.isArray(content) && content.length) {
        for (const item of content) lines.push(`- ${cleanBold(item)}`);
      } else {
        lines.push('—');
      }
    } else if (field.type === 'table') {
      if (Array.isArray(content) && content.length && field.columns?.length) {
        for (const row of content) {
          const obj = (row && typeof row === 'object' ? row : {}) as Record<string, unknown>;
          const cols = field.columns.map(col => `${col.label}：${cleanBold(obj[col.key])}`);
          lines.push(`- ${cols.join(' | ')}`);
        }
      } else {
        lines.push('—');
      }
    }
  }
  return lines.join('\n');
}

export function formatTranscriptPlainText(segments: TranscriptSegment[]): string {
  const speakers = new Map<number, number>();
  return segments.map(seg => {
    let speaker = '未区分说话人';
    if (seg.speaker_id != null) {
      if (!speakers.has(seg.speaker_id)) speakers.set(seg.speaker_id, speakers.size + 1);
      speaker = `说话人 ${speakers.get(seg.speaker_id)}`;
    }
    return `[${formatClock(seg.start_ms)}] ${speaker}：${seg.content}`;
  }).join('\n');
}
