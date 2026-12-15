export type Pipeline = 'audio_direct' | 'audio_asr_llm' | 'image_batch_llm';

export type FormatColumn = { key: string; label: string };
export type FormatDisplay = 'headline' | 'lead' | 'tags' | 'timeline' | 'flow' | 'cards' | 'callout';
export type FormatField = FormatColumn & { type: 'text' | 'list' | 'table'; display?: FormatDisplay; columns?: FormatColumn[] };
export type FormatSpec = { title: string; fields: FormatField[] };

export interface SchemeCapabilities {
  playback_enabled: boolean;
  download_audio_enabled: boolean;
  export_pdf_enabled: boolean;
  export_text_enabled: boolean;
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
  updated_at?: string;
}

export interface RecognitionConfig {
  policy: { enabled: boolean; allowed?: boolean; revision: number; monthly_limit: number; monthly_audio_seconds?: number };
  schemes: Scheme[];
  usage: { used: number; audio_seconds?: number; month?: string };
  effective_enabled?: boolean;
  capabilities?: DeviceCapabilities;
  is_owner?: boolean;
}

export const RECORD_STATUSES = ['queued', 'processing', 'succeeded', 'partial_failed', 'failed', 'unknown', 'cancelled'] as const;
export type RecordStatus = typeof RECORD_STATUSES[number];

export interface RecognitionFailure { code: number; msg: string }
export interface RecognitionResultData { summary: string; alarm: boolean; labels?: string[]; details?: Record<string, unknown> }
export interface ASRStage { status: string; segment_count: number; diarization: boolean; error?: RecognitionFailure | null }
export interface SummaryStage {
  status: string;
  output_schema?: FormatSpec | null;
  structured_result?: Record<string, unknown> | null;
  reason?: string;
  error?: RecognitionFailure | null;
}

export interface RecognitionItem {
  item_id: string;
  order: number;
  scheme_id: string;
  scheme_version: number;
  name: string;
  pipeline?: Pipeline | string;
  output_mode: string;
  status: string;
  overall_status?: string;
  result?: RecognitionResultData | null;
  error?: RecognitionFailure | null;
  asr?: ASRStage | null;
  summary_stage?: SummaryStage | null;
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

export function formatSummaryPlainText(schema: FormatSpec, result: Record<string, unknown>): string {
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
