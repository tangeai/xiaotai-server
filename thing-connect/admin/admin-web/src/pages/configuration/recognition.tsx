import {
  PlusOutlined,
  EditOutlined,
  StopOutlined,
  CheckCircleOutlined,
  SearchOutlined,
  ReloadOutlined,
  SaveOutlined,
  EyeOutlined,
  LeftOutlined,
  RightOutlined,
  UndoOutlined,
} from '@ant-design/icons';
import { useEffect, useRef, useState } from 'react';
import {
  Alert,
  Button,
  Card,
  Checkbox,
  Collapse,
  Descriptions,
  Divider,
  Drawer,
  Empty,
  App as AntApp,
  Form,
  Image,
  Input,
  InputNumber,
  Radio,
  Select,
  Space,
  Switch,
  Table,
  Tabs,
  Tag,
  Typography,
} from 'antd';
import { api, json } from '../../api';
import { reportError } from '../../error-feedback';
import {
  formatTime,
  localPagination,
  RefreshButton,
  pageTitle,
  useLoad,
} from '../../shared/admin-ui';
import { ConfigPage } from './config-page';

type Pipeline = 'audio_direct' | 'audio_asr_llm' | 'image_batch_llm';

type FormatColumn = { key: string; label: string };
type FormatDisplay = 'headline' | 'lead' | 'tags' | 'timeline' | 'flow' | 'cards' | 'callout';
type FormatField = FormatColumn & {
  type: 'text' | 'list' | 'table';
  display?: FormatDisplay;
  columns?: FormatColumn[];
};
type FormatSpec = { title: string; mode?: 'rich_doc'; fields: FormatField[] };

type Scheme = {
  scheme_id: string;
  scheme_version: number;
  revision: number;
  name: string;
  description: string;
  pipeline?: Pipeline | string;
  media_type: string;
  owner_only?: boolean;
  output_schema_mode?: string;
  model: string;
  prompt?: string;
  output_mode: string;
  voice: string;
  limits: {
    max_file_bytes: number;
    max_audio_seconds: number;
    format_limits?: { ogg?: number; wav?: number };
    max_batch_files?: number;
    max_batch_bytes?: number;
  };
  asr?: { model: string; diarization_enabled: boolean };
  summary?: {
    enabled: boolean;
    model: string;
    prompt?: string;
    output_schema: FormatSpec;
    max_input_bytes: number;
  };
  capabilities?: {
    playback_enabled?: boolean;
    download_audio_enabled?: boolean;
    export_pdf_enabled?: boolean;
    export_text_enabled?: boolean;
    view_media_enabled?: boolean;
    download_media_enabled?: boolean;
  };
  retention?: { media_days: number; result_days: number };
  vision?: {
    batch_mode?: string;
    max_output_tokens?: number;
    output_schema: FormatSpec;
    schema_version?: number;
    fallback_on_invalid?: boolean;
    critical_min_confidence?: number;
    url_ttl_seconds?: number;
    formats?: string[];
  };
  enabled: boolean;
};

type DeviceState = {
  policy: {
    enabled: boolean;
    allowed: boolean;
    monthly_limit: number;
    monthly_audio_seconds?: number;
    monthly_image_limit?: number;
    revision: number;
    schemes: { scheme_id: string; scheme_version: number }[];
  };
  schemes: Scheme[];
  usage: {
    used: number;
    month: string;
    audio_seconds?: number;
    image_count?: number;
    input_tokens: number;
    output_tokens: number;
    unknown_calls: number;
    tts_characters: number;
    asr_calls?: number;
    summary_calls?: number;
    vision_calls?: number;
  };
  capabilities?: {
    pipelines?: string[];
    audio_formats?: {
      codec: string;
      container: string;
      sample_rate_hz: number;
      channels: number;
    }[];
    image_formats?: {
      container: string;
      max_file_bytes?: number;
      max_batch_files?: number;
      max_batch_bytes?: number;
    }[];
    updated_at?: string;
  };
};

type AlarmInfo = {
  level: 'none' | 'info' | 'warning' | 'critical' | string;
  type?: string;
  reason?: string;
  confidence?: number;
};

type VisionStage = {
  status: string;
  batch_mode?: string;
  schema_version?: number;
  output_schema?: FormatSpec;
  reason?: string;
  repaired?: boolean;
  alarm_downgraded?: boolean;
  fallback_text?: string;
  error?: { msg?: string } | null;
};

type RecognitionItem = {
  item_id: string;
  scheme_id: string;
  scheme_version?: number;
  schema_version?: number;
  name?: string;
  pipeline?: string;
  status: string;
  overall_status?: string;
  result?: {
    summary?: string;
    speech_text?: string;
    alarm?: boolean | AlarmInfo;
    labels?: string[];
    details?: Record<string, unknown>;
  } | null;
  error?: { code?: number; msg?: string } | null;
  asr?: { status: string; segment_count: number; diarization: boolean; error?: { msg?: string } };
  summary_stage?: { status: string; reason?: string; error?: { msg?: string } };
  vision_stage?: VisionStage;
};

type MediaView = {
  media_id: number;
  role: string;
  seq: number;
  media_type: string;
  container: string;
  mime_type: string;
  file_bytes: number;
  width?: number;
  height?: number;
  expires_at?: string | null;
  available: boolean;
};

type CallRow = {
  item_id: string;
  stage: string;
  status: string;
  usage?: {
    model?: string;
    input_tokens?: number | null;
    output_tokens?: number | null;
    total_tokens?: number | null;
    characters?: number | null;
    audio_seconds?: number | null;
    provider_request_id?: string;
  } | null;
  started_at?: string;
  finished_at?: string;
};

type AdminRecord = {
  id: number;
  public_id: string;
  device_id: string;
  user_id: number;
  pipeline: string;
  primary_scheme_id: string;
  media_type: string;
  media_count: number;
  file_bytes: number;
  duration_ms: number;
  status: string;
  owner_only: boolean;
  task: {
    public_id?: string;
    request_id: string;
    device_id: string;
    status: string;
    question?: string;
    trigger?: string;
    created_at?: string;
    results: RecognitionItem[];
  };
  calls: CallRow[];
  media?: MediaView[];
};

type RecordPage = {
  items: AdminRecord[];
  next_cursor: number | null;
};

type RecordFilters = {
  device_id: string;
  user_id: string;
  pipeline: string;
  scheme_id: string;
  status: string;
};

const MIB = 1048576;

const DEFAULT_MEETING_PROMPT =
  '按会议纪要整理已明确的要点、结论和行动项，保留原意。负责人和截止时间未提及时留空，不推测。';

const DEFAULT_MEETING_SCHEMA: FormatSpec = {
  title: '会议纪要',
  fields: [
    { key: 'brief', label: '摘要', type: 'text' },
    { key: 'decisions', label: '结论', type: 'list' },
    {
      key: 'todos',
      label: '待办',
      type: 'table',
      columns: [
        { key: 'task', label: '事项' },
        { key: 'owner', label: '负责人' },
        { key: 'due', label: '截止时间' },
      ],
    },
  ],
};

const RICH_BRIEF_PROMPT = [
  '你是一位顶级咨询顾问兼深度编辑。请将录音对话整理为高信息密度、结构清晰、可视化呈现的「AI 深度纪要」。',
  '核心原则：',
  '1. 严格忠于录音事实，绝不编造未提及的数据、人名或结论；保留所有关键数字（价格、成本、时长、容量、比例、日期、出货量等）。',
  '2. 角色与术语纠偏：根据上下文推断说话人身份（如“系统方”“探鸽方”“产品负责人”），严禁输出 speaker_id:0 等内部编号；对 ASR 同音错字（如品牌名、芯片型号、技术缩写）结合上下文统一纠正。',
  '3. 倒金字塔结构：首页给出直击核心的大标题、2～3 句高层导语和「速览卡片」（如会谈双方速览/核心结论）；PART 1 优先呈现「共识与下一步 / 核心结论与行动」，后续 PART 按主题逻辑展开（短语音 1 个 PART 即可，长会谈自动拆为 2～4 个 PART）。',
  '4. 善用可视化组件：双方/方案对比优先用 two_col_cards，架构/流程/调用链用 layer_diagram，时间节奏/落地步骤用 step_flow，成本/体积/份额对比用 metric_bars，品类/竞品判定矩阵用 badge_table，风险/细则用 kv_list，高一层商业或技术洞察用 callout。',
].join('\n');

const RICH_BRIEF_SCHEMA: FormatSpec = {
  title: 'AI 深度纪要',
  mode: 'rich_doc',
  fields: [],
};

const IMAGE_PRESETS: Record<
  'general' | 'wiki' | 'scene',
  { name: string; description: string; prompt: string; schema: FormatSpec }
> = {
  general: {
    name: '通用看图',
    description:
      '回答你对图片的提问；没有提问时描述画面，并同时留意火、烟、有人摔倒等需要提醒的情况',
    prompt:
      '你是智能设备的视觉助手。请结合全部图片回答用户的问题；用户没有提问时，用简洁的中文描述画面里有什么。无论用户是否提问，都要主动检查画面中是否出现火焰、烟雾、有人摔倒或倒地等需要提醒的危险迹象：发现时在 alarm 中使用 warning 或 critical，写明 type 和判断依据；没有危险迹象时 alarm.level 填 none。回答要直接、准确、口语化，不确定的地方明确说明。',
    schema: {
      title: '看图回答',
      fields: [
        { key: 'answer', label: '回答', type: 'text', display: 'lead' },
        { key: 'points', label: '要点', type: 'list' },
      ],
    },
  },
  wiki: {
    name: '识物百科',
    description: '识别图中的物品、植物、动物等，给出名称、类别、可信度、百科解释和注意事项',
    prompt:
      '你是识物百科助手。请识别图片中最主要的物体，给出它的名称、类别、识别可信度、通俗的百科解释、关键知识点和使用或接触时的注意事项。可信度要如实反映把握程度并说明依据；看不清或无法确定时直接说明，不要编造。仅当物体本身存在明显危险（例如有毒植物、危险物品）时才在 alarm 中给出 warning，否则 alarm.level 填 none。',
    schema: {
      title: '识物百科',
      fields: [
        { key: 'name', label: '名称', type: 'text', display: 'headline' },
        { key: 'category', label: '类别', type: 'text' },
        { key: 'confidence', label: '可信度', type: 'text' },
        { key: 'encyclopedia', label: '百科解释', type: 'text', display: 'lead' },
        { key: 'key_points', label: '关键知识点', type: 'list' },
        { key: 'notes', label: '注意事项', type: 'list' },
      ],
    },
  },
  scene: {
    name: '场景描述',
    description: '描述画面里有什么、正在发生什么、是什么样的地方，并提示发现和警告',
    prompt:
      '你是场景描述助手。请结合全部图片，说明画面里有什么、正在发生什么、这是什么样的地方（只能写推测并标明“推测”）、有什么值得注意的发现，以及需要提醒的警告。拍摄时间和设备信息以系统上下文为准，不要自行猜测。发现火焰、烟雾、有人摔倒或其他危险迹象时，在 alarm 中给出 warning 或 critical 并写明依据，同时在 warnings 中用一句话说明；没有警告时 warnings 为空数组、alarm.level 填 none。',
    schema: {
      title: '场景描述',
      fields: [
        { key: 'items', label: '有什么', type: 'list', display: 'tags' },
        { key: 'happening', label: '正在发生什么', type: 'text', display: 'lead' },
        { key: 'place', label: '什么样的地方（推测）', type: 'text' },
        { key: 'findings', label: '发现了什么', type: 'list' },
        { key: 'warnings', label: '警告', type: 'list' },
      ],
    },
  },
};

const IMAGE_RICH_DOC_SCHEMA: FormatSpec = {
  title: 'AI 识图简报',
  mode: 'rich_doc',
  fields: [],
};

const PIPELINE_META: Record<string, { label: string; color: string }> = {
  audio_direct: { label: '声音检测', color: 'blue' },
  audio_asr_llm: { label: 'AI 会议纪要', color: 'purple' },
  image_batch_llm: { label: 'AI 识图', color: 'cyan' },
};

const STAGE_LABELS: Record<string, string> = {
  analysis: '音频分析',
  tts: '语音合成',
  asr: '文件转写（ASR）',
  summary: '会议总结（LLM）',
  vision: '多图分析（VL）',
  vision_repair: '格式纠错（LLM）',
};

const TRIGGER_LABELS: Record<string, string> = {
  manual: '手动触发',
  voice: '语音唤起',
  scheduled: '定时触发',
  motion: '移动侦测',
};

const ALARM_LEVEL_META: Record<string, { label: string; color: string }> = {
  none: { label: '无警告', color: 'default' },
  info: { label: '提示', color: 'processing' },
  warning: { label: '警告', color: 'warning' },
  critical: { label: '严重警告', color: 'error' },
};

const parseAlarmInfo = (alarm?: boolean | AlarmInfo): AlarmInfo | null => {
  if (!alarm || typeof alarm !== 'object') return null;
  return alarm;
};

const STATUS_OPTIONS = [
  { value: 'queued', label: '待执行' },
  { value: 'processing', label: '处理中' },
  { value: 'succeeded', label: '成功' },
  { value: 'partial_failed', label: '部分失败' },
  { value: 'failed', label: '失败' },
  { value: 'unknown', label: '结果待确认' },
  { value: 'cancelled', label: '已取消' },
];

const STAGE_STATUS_LABELS: Record<string, string> = {
  fallback: '已降级',
  skipped: '已跳过',
};

const recognitionStatus = (value: string) =>
  STATUS_OPTIONS.find((item) => item.value === value)?.label ||
  STAGE_STATUS_LABELS[value] ||
  value ||
  '未知状态';

const statusColor = (value: string) =>
  ({
    succeeded: 'success',
    partial_failed: 'warning',
    fallback: 'warning',
    processing: 'processing',
    queued: 'default',
    failed: 'error',
    unknown: 'warning',
    cancelled: 'default',
  })[value] || 'default';

const outputs: Record<string, string> = { text: '文字', audio: '语音', text_audio: '文字＋语音' };

const effectivePipeline = (s: Pick<Scheme, 'pipeline'>): Pipeline =>
  s.pipeline === 'audio_asr_llm'
    ? 'audio_asr_llm'
    : s.pipeline === 'image_batch_llm'
      ? 'image_batch_llm'
      : 'audio_direct';

const effectiveRetention = (s: Scheme) =>
  s.retention ||
  (effectivePipeline(s) === 'audio_asr_llm' || effectivePipeline(s) === 'image_batch_llm'
    ? { media_days: 30, result_days: 90 }
    : { media_days: 0, result_days: 0 });

const formatRetention = (s: Scheme) => {
  const ret = effectiveRetention(s);
  const mediaLabel = effectivePipeline(s) === 'image_batch_llm' ? '原图' : '原声';
  const media =
    ret.media_days === 0 ? `${mediaLabel} 0天即删` : `${mediaLabel} ${ret.media_days}天`;
  const result = ret.result_days === 0 ? '结果 长期保留' : `结果 ${ret.result_days}天`;
  return `${media} / ${result}`;
};

const formatDuration = (ms?: number) => {
  if (!ms || ms <= 0) return '—';
  const totalSec = Math.round(ms / 1000);
  const h = Math.floor(totalSec / 3600);
  const m = Math.floor((totalSec % 3600) / 60);
  const s = totalSec % 60;
  if (h > 0) return `${h}时${m}分${s}秒`;
  if (m > 0) return `${m}分${s}秒`;
  return `${s}秒`;
};

const formatSeconds = (sec?: number) => {
  const n = sec ?? 0;
  return `${n} 秒（约 ${Math.round((n / 60) * 10) / 10} 分钟）`;
};

const formatBytes = (bytes?: number) => {
  if (!bytes || bytes <= 0) return '—';
  if (bytes >= MIB) return `${(bytes / MIB).toFixed(2)} MiB`;
  if (bytes >= 1024) return `${(bytes / 1024).toFixed(1)} KiB`;
  return `${bytes} B`;
};

const buildTemplateScheme = (pipeline: Pipeline): Scheme => {
  if (pipeline === 'image_batch_llm') {
    const preset = IMAGE_PRESETS.general;
    return {
      scheme_id: '',
      scheme_version: 0,
      revision: 0,
      name: preset.name,
      description: preset.description,
      pipeline: 'image_batch_llm',
      media_type: 'image',
      owner_only: true,
      output_schema_mode: 'standard_alert',
      model: 'qwen3-vl-plus',
      prompt: preset.prompt,
      output_mode: 'text',
      voice: '',
      limits: {
        max_file_bytes: 4 * MIB,
        max_audio_seconds: 0,
        max_batch_files: 9,
        max_batch_bytes: 24 * MIB,
      },
      capabilities: {
        view_media_enabled: true,
        download_media_enabled: true,
      },
      retention: { media_days: 30, result_days: 90 },
      vision: {
        batch_mode: 'single_request',
        max_output_tokens: 4096,
        output_schema: preset.schema,
        schema_version: 1,
        fallback_on_invalid: false,
        critical_min_confidence: 0.8,
        url_ttl_seconds: 300,
        formats: ['jpeg', 'png', 'webp'],
      },
      enabled: false,
    };
  }
  return pipeline === 'audio_asr_llm'
    ? {
        scheme_id: '',
        scheme_version: 0,
        revision: 0,
        name: 'AI 会议纪要',
        description: '长录音异步转写并生成结构化会议纪要',
        pipeline: 'audio_asr_llm',
        media_type: 'audio',
        owner_only: true,
        output_schema_mode: 'structured_doc',
        model: '',
        prompt: '',
        output_mode: 'text',
        voice: '',
        limits: {
          max_file_bytes: 24 * MIB,
          max_audio_seconds: 0,
          format_limits: { ogg: 8 * MIB, wav: 24 * MIB },
        },
        asr: { model: 'qwen-audio-3.1-asr-flash-filetrans', diarization_enabled: true },
        summary: {
          enabled: true,
          model: 'qwen-plus',
          prompt: RICH_BRIEF_PROMPT,
          output_schema: RICH_BRIEF_SCHEMA,
          max_input_bytes: 262144,
        },
        capabilities: {
          playback_enabled: true,
          download_audio_enabled: true,
          export_pdf_enabled: true,
          export_text_enabled: true,
        },
        retention: { media_days: 30, result_days: 90 },
        enabled: false,
      }
    : {
        scheme_id: '',
        scheme_version: 0,
        revision: 0,
        name: '',
        description: '',
        pipeline: 'audio_direct',
        media_type: 'audio',
        owner_only: false,
        output_schema_mode: 'standard_alert',
        model: 'qwen3-omni-flash',
        prompt: '',
        output_mode: 'text_audio',
        voice: 'Cherry',
        limits: { max_file_bytes: 5 * MIB, max_audio_seconds: 15 },
        retention: { media_days: 0, result_days: 0 },
        enabled: false,
      };
};

const schemeToFormValues = (v: Scheme) => {
  const pipeline = effectivePipeline(v);
  const retention = effectiveRetention(v);
  const caps = v.capabilities || {
    playback_enabled: pipeline === 'audio_asr_llm',
    download_audio_enabled: pipeline === 'audio_asr_llm',
    export_pdf_enabled: pipeline === 'audio_asr_llm',
    export_text_enabled: pipeline === 'audio_asr_llm',
    view_media_enabled: pipeline === 'image_batch_llm' && retention.media_days > 0,
    download_media_enabled: pipeline === 'image_batch_llm' && retention.media_days > 0,
  };
  return {
    pipeline,
    name: v.name,
    description: v.description || '',
    owner_only: Boolean(v.owner_only),
    model: v.model || (pipeline === 'image_batch_llm' ? 'qwen3-vl-plus' : 'qwen3-omni-flash'),
    prompt: v.prompt || '',
    outputs: v.output_mode === 'text_audio' ? ['text', 'audio'] : [v.output_mode || 'text'],
    voice: v.voice || 'Cherry',
    file_mib: Math.max(1, Math.round((v.limits?.max_file_bytes || 5 * MIB) / MIB)),
    seconds: v.limits?.max_audio_seconds || 15,
    meeting_max_mib: Math.max(1, Math.round((v.limits?.max_file_bytes || 24 * MIB) / MIB)),
    ogg_max_mib: Math.round((v.limits?.format_limits?.ogg ?? 8 * MIB) / MIB),
    wav_max_mib: Math.round((v.limits?.format_limits?.wav ?? 24 * MIB) / MIB),
    image_max_batch_files: v.limits?.max_batch_files || 9,
    image_max_file_mib: Math.max(1, Math.round((v.limits?.max_file_bytes || 4 * MIB) / MIB)),
    image_max_batch_mib: Math.max(1, Math.round((v.limits?.max_batch_bytes || 24 * MIB) / MIB)),
    image_formats: v.vision?.formats?.length ? v.vision.formats : ['jpeg', 'png', 'webp'],
    vision_max_output_tokens: v.vision?.max_output_tokens || 4096,
    vision_url_ttl_seconds: v.vision?.url_ttl_seconds || 300,
    vision_critical_min_confidence: v.vision?.critical_min_confidence ?? 0.8,
    vision_fallback_on_invalid: Boolean(v.vision?.fallback_on_invalid),
    vision_schema_json: JSON.stringify(
      v.vision?.output_schema?.mode === 'rich_doc' || v.vision?.output_schema?.fields?.length
        ? v.vision.output_schema
        : IMAGE_PRESETS.general.schema,
      null,
      2,
    ),
    view_media_enabled: caps.view_media_enabled ?? retention.media_days > 0,
    download_media_enabled: caps.download_media_enabled ?? retention.media_days > 0,
    asr_model: v.asr?.model || 'qwen-audio-3.1-asr-flash-filetrans',
    diarization_enabled: v.asr?.diarization_enabled ?? true,
    summary_enabled: v.summary?.enabled ?? true,
    summary_model: v.summary?.model || 'qwen-plus',
    summary_prompt: v.summary?.prompt ?? RICH_BRIEF_PROMPT,
    summary_max_input_bytes: v.summary?.max_input_bytes ?? 262144,
    summary_schema_json: JSON.stringify(
      v.summary?.output_schema?.mode === 'rich_doc' || v.summary?.output_schema?.fields?.length
        ? v.summary.output_schema
        : RICH_BRIEF_SCHEMA,
      null,
      2,
    ),
    playback_enabled: Boolean(caps.playback_enabled),
    download_audio_enabled: Boolean(caps.download_audio_enabled),
    export_pdf_enabled: Boolean(caps.export_pdf_enabled),
    export_text_enabled: Boolean(caps.export_text_enabled),
    media_days: retention.media_days,
    result_days: retention.result_days,
    reason: '',
  };
};

const emptyRecordFilters: RecordFilters = {
  device_id: '',
  user_id: '',
  pipeline: '',
  scheme_id: '',
  status: '',
};

const renderCallUsage = (u: CallRow['usage']) => {
  if (!u) return '—';
  const parts: string[] = [];
  if (u.input_tokens != null || u.output_tokens != null) {
    parts.push(`Token ${u.input_tokens ?? 0} / ${u.output_tokens ?? 0}`);
  }
  if (u.characters != null) parts.push(`字符 ${u.characters}`);
  if (u.audio_seconds != null) parts.push(`音频 ${u.audio_seconds}秒`);
  return parts.join('；') || '—';
};

export function RecognitionPage({ mode = 'business' }: { mode?: 'business' | 'configuration' }) {
  const { message, modal } = AntApp.useApp();
  const [access] = useLoad<{ permissions: string[] }>(() => api('/permissions'));
  const can = (permission: string) =>
    !!access?.permissions.some((p) => p === '*' || p === permission);
  const canReadTypes = can('recognition.read');
  const canReadMedia = can('recognition.media.read');
  const canEditDevice = can('device.recognition.write');
  const [data, typesLoading, reload] = useLoad<Scheme[]>(
    () =>
      mode === 'configuration' && canReadTypes
        ? api<Scheme[]>('/recognition/schemes')
        : Promise.resolve([]),
    [mode, canReadTypes],
  );
  const [edit, setEdit] = useState<Scheme>();
  const [form] = Form.useForm();
  const [busy, setBusy] = useState(false);

  // Business Tab 1: Device quota & usage
  const [device, setDevice] = useState('');
  const [loadedDevice, setLoadedDevice] = useState('');
  const [deviceLoading, setDeviceLoading] = useState(false);
  const [state, setState] = useState<DeviceState>();
  const deviceRequest = useRef(0);

  // Business Tab 2: Unified recognition records with server-side filters & cursor pagination
  const [filters, setFilters] = useState<RecordFilters>(emptyRecordFilters);
  const [appliedFilters, setAppliedFilters] = useState<RecordFilters>(emptyRecordFilters);
  const [cursorStack, setCursorStack] = useState<number[]>([0]);
  const [nextCursor, setNextCursor] = useState<number | null>(null);
  const [records, setRecords] = useState<AdminRecord[]>([]);
  const [recordsLoading, setRecordsLoading] = useState(false);
  const [recordsLoaded, setRecordsLoaded] = useState(false);
  const [selected, setSelected] = useState<AdminRecord>();
  const [mediaUrls, setMediaUrls] = useState<Record<number, string>>({});
  const [mediaUrlsLoading, setMediaUrlsLoading] = useState(false);
  const [mediaUrlError, setMediaUrlError] = useState('');
  const [mediaRefreshTick, setMediaRefreshTick] = useState(0);
  const mediaRetried = useRef<Record<number, boolean>>({});
  const [reprocessingId, setReprocessingId] = useState<number | null>(null);
  const recordRequest = useRef(0);

  useEffect(() => {
    setMediaUrls({});
    setMediaUrlError('');
    mediaRetried.current = {};
    if (
      !selected ||
      selected.owner_only ||
      selected.pipeline !== 'image_batch_llm' ||
      !canReadMedia
    ) {
      setMediaUrlsLoading(false);
      return;
    }
    const available = (selected.media || []).filter((m) => m.available);
    if (!available.length) {
      setMediaUrlsLoading(false);
      return;
    }
    let cancelled = false;
    setMediaUrlsLoading(true);
    void Promise.allSettled(
      available.map(async (m) => {
        const res = await api<{ url: string }>(
          `/recognition/requests/${selected.id}/media/${m.media_id}/url`,
        );
        return [m.media_id, res.url] as const;
      }),
    ).then((results) => {
      if (cancelled) return;
      const next: Record<number, string> = {};
      let failed = 0;
      for (const r of results) {
        if (r.status === 'fulfilled') next[r.value[0]] = r.value[1];
        else failed++;
      }
      setMediaUrls(next);
      if (failed > 0) setMediaUrlError(`有 ${failed} 张图片暂无法加载预览链接，可点击刷新重试`);
      setMediaUrlsLoading(false);
    });
    return () => {
      cancelled = true;
    };
  }, [selected, canReadMedia, mediaRefreshTick]);

  const refreshAdminMediaURL = async (mediaID: number) => {
    if (!selected || !canReadMedia || mediaRetried.current[mediaID]) return;
    mediaRetried.current[mediaID] = true;
    try {
      const res = await api<{ url: string }>(
        `/recognition/requests/${selected.id}/media/${mediaID}/url`,
      );
      setMediaUrls((prev) => ({ ...prev, [mediaID]: res.url }));
      setMediaUrlError('');
    } catch {
      setMediaUrlError('图片预览链接可能已过期，请点击「刷新预览」重试');
    }
  };

  const watchedPipeline = (Form.useWatch('pipeline', form) ||
    (edit ? effectivePipeline(edit) : 'audio_direct')) as Pipeline;
  const watchedOwnerOnly = Form.useWatch('owner_only', form);
  const watchedOutputs = (Form.useWatch('outputs', form) || ['text', 'audio']) as string[];
  const watchedSummaryEnabled = Form.useWatch('summary_enabled', form) ?? true;

  const changeDevice = (value: string) => {
    deviceRequest.current++;
    setDevice(value);
    setState(undefined);
    setLoadedDevice('');
    setDeviceLoading(false);
  };

  const open = (s?: Scheme, template: Pipeline = 'audio_direct') => {
    const v = s ? { ...s, pipeline: effectivePipeline(s) } : buildTemplateScheme(template);
    setEdit(v);
    form.setFieldsValue(schemeToFormValues(v));
  };

  const applyTemplate = (pipeline: Pipeline) => {
    const tpl = buildTemplateScheme(pipeline);
    setEdit(tpl);
    form.setFieldsValue(schemeToFormValues(tpl));
  };

  const mutate = async (scheme: Scheme, action: string, reason: string) => {
    setBusy(true);
    try {
      await api(
        '/recognition/schemes',
        json('POST', { scheme, action, expected_revision: scheme.revision, reason }),
      );
      message.success(
        action === 'save' ? '已保存并生效' : action === 'publish' ? '识别类型已发布' : '状态已更新',
      );
      setEdit(undefined);
      await reload();
    } catch (e) {
      reportError(e);
    } finally {
      setBusy(false);
    }
  };

  const loadDevice = async () => {
    const id = device.trim(),
      request = ++deviceRequest.current;
    if (!id) return;
    setState(undefined);
    setLoadedDevice('');
    setDeviceLoading(true);
    try {
      const result = await api<DeviceState>(`/devices/${encodeURIComponent(id)}/recognition`);
      if (request === deviceRequest.current) {
        setState(result);
        setLoadedDevice(id);
      }
    } catch (e) {
      if (request === deviceRequest.current) reportError(e);
    } finally {
      if (request === deviceRequest.current) setDeviceLoading(false);
    }
  };

  const fetchRecords = async (nextFilters: RecordFilters, stack: number[]) => {
    const userRaw = nextFilters.user_id.trim();
    if (userRaw && (!/^\d+$/.test(userRaw) || Number(userRaw) <= 0)) {
      message.error('用户 ID 须为正整数');
      return;
    }
    const cursor = stack[stack.length - 1] || 0;
    const request = ++recordRequest.current;
    setRecordsLoading(true);
    try {
      const params = new URLSearchParams();
      if (nextFilters.device_id.trim()) params.set('device_id', nextFilters.device_id.trim());
      if (userRaw) params.set('user_id', userRaw);
      if (nextFilters.pipeline) params.set('pipeline', nextFilters.pipeline);
      if (nextFilters.scheme_id.trim()) params.set('scheme_id', nextFilters.scheme_id.trim());
      if (nextFilters.status) params.set('status', nextFilters.status);
      if (cursor > 0) params.set('cursor', String(cursor));
      const query = params.toString();
      const result = await api<RecordPage>(`/recognition/requests${query ? `?${query}` : ''}`);
      if (request === recordRequest.current) {
        setAppliedFilters(nextFilters);
        setCursorStack(stack);
        setRecords(result.items || []);
        setNextCursor(result.next_cursor ?? null);
        setRecordsLoaded(true);
      }
    } catch (e) {
      if (request === recordRequest.current) reportError(e);
    } finally {
      if (request === recordRequest.current) setRecordsLoading(false);
    }
  };

  const resetRecords = () => {
    setFilters(emptyRecordFilters);
    void fetchRecords(emptyRecordFilters, [0]);
  };

  const canReprocess = (v: AdminRecord) =>
    can('recognition.write') &&
    v.pipeline !== 'image_batch_llm' &&
    ['succeeded', 'partial_failed', 'failed', 'unknown', 'cancelled'].includes(v.status);

  const triggerReprocess = (v: AdminRecord) => {
    modal.confirm({
      title: '确认重新识别该记录？',
      content:
        '将按该识别类型当前最新保存的提示词与输出模板重新执行识别/总结，并用新结果替换原结果（AI 会议纪要已有逐字稿时优先仅重跑总结，不消耗设备月度配额）。',
      okText: '确认重新识别',
      cancelText: '取消',
      onOk: async () => {
        setReprocessingId(v.id);
        try {
          const updated = await api<AdminRecord>(
            `/recognition/requests/${v.id}/reprocess`,
            json('POST', { reason: '管理后台触发重新识别' }),
          );
          message.success('已提交重新识别，请稍后刷新查看最新结果');
          setRecords((prev) =>
            prev.map((row) =>
              row.id === updated.id ? { ...row, ...updated, calls: row.calls } : row,
            ),
          );
          setSelected((prev) =>
            prev && prev.id === updated.id ? { ...prev, ...updated, calls: prev.calls } : prev,
          );
        } catch (e) {
          reportError(e);
        } finally {
          setReprocessingId(null);
        }
      },
    });
  };

  const currentPage = cursorStack.length;

  return (
    <>
      {pageTitle(
        'AI识别',
        mode === 'configuration'
          ? '统一识别类型（声音检测 / AI 会议纪要 / AI 识图）、版本发布与模型/存储服务配置'
          : '统一管理设备识别额度、多流水线识别记录与模型调用账本',
      )}
      <Tabs
        items={[
          {
            key: 'types',
            label: '识别类型',
            children: (
              <Card
                title="识别类型"
                extra={
                  <Space wrap>
                    <RefreshButton loading={typesLoading} onClick={reload} />
                    <Button
                      icon={<PlusOutlined />}
                      type="primary"
                      disabled={!can('recognition.write')}
                      onClick={() => open(undefined, 'audio_direct')}
                    >
                      新增类型
                    </Button>
                  </Space>
                }
              >
                <Typography.Paragraph type="secondary">
                  统一管理声音检测、AI 会议纪要与 AI
                  识图识别类型，保存后立即生成新版本并生效；列表显示最近 200 个类型。
                </Typography.Paragraph>
                <Alert
                  type="warning"
                  showIcon
                  style={{ marginBottom: 16 }}
                  message="安全提示：AI 识图及警告结果由多模态模型生成、仅供参考，该功能不能替代烟雾报警器等专业安防设备。"
                />
                <Table
                  pagination={localPagination}
                  rowKey="scheme_id"
                  dataSource={data || []}
                  loading={typesLoading}
                  scroll={{ x: 1120 }}
                  columns={[
                    {
                      title: '名称',
                      render: (_, s: Scheme) => (
                        <>
                          <b>{s.name}</b>
                          {s.owner_only && (
                            <>
                              {' '}
                              <Tag color="gold">主绑可见</Tag>
                            </>
                          )}
                          {s.description && (
                            <>
                              <br />
                              <Typography.Text type="secondary">{s.description}</Typography.Text>
                            </>
                          )}
                        </>
                      ),
                    },
                    {
                      title: '场景 / 流水线',
                      render: (_, s: Scheme) => {
                        const p = effectivePipeline(s);
                        const meta = PIPELINE_META[p] || { label: p, color: 'default' };
                        return <Tag color={meta.color}>{meta.label}</Tag>;
                      },
                    },
                    {
                      title: '模型与能力',
                      render: (_, s: Scheme) => {
                        const p = effectivePipeline(s);
                        if (p === 'audio_asr_llm') {
                          return (
                            <>
                              <div>ASR：{s.asr?.model || '—'}</div>
                              <Typography.Text type="secondary">
                                {s.summary?.enabled
                                  ? `总结：${s.summary.model}`
                                  : '仅转写（未开启总结）'}
                                {s.asr?.diarization_enabled ? ' · 说话人分离' : ''}
                              </Typography.Text>
                            </>
                          );
                        }
                        if (p === 'image_batch_llm') {
                          const maxFiles = s.limits?.max_batch_files || 9;
                          const maxFileMiB = Math.round(
                            (s.limits?.max_file_bytes || 4 * MIB) / MIB,
                          );
                          const maxBatchMiB = Math.round(
                            (s.limits?.max_batch_bytes || 24 * MIB) / MIB,
                          );
                          return (
                            <>
                              <div>{s.model || '—'}</div>
                              <Typography.Text type="secondary">
                                最多 {maxFiles} 张 · 单图 ≤{maxFileMiB}MiB · 批次 ≤{maxBatchMiB}MiB
                                {s.vision?.schema_version
                                  ? ` · schema v${s.vision.schema_version}`
                                  : ''}
                              </Typography.Text>
                            </>
                          );
                        }
                        return (
                          <>
                            <div>{s.model || '—'}</div>
                            <Typography.Text type="secondary">
                              返回：{outputs[s.output_mode] || s.output_mode}
                            </Typography.Text>
                          </>
                        );
                      },
                    },
                    {
                      title: '留存策略',
                      render: (_, s: Scheme) => formatRetention(s),
                    },
                    {
                      title: '状态',
                      render: (_, s: Scheme) => (
                        <Tag
                          color={!s.scheme_version ? 'default' : s.enabled ? 'success' : 'warning'}
                        >
                          {!s.scheme_version ? '草稿' : s.enabled ? '已发布' : '已停用'}
                        </Tag>
                      ),
                    },
                    {
                      title: '版本',
                      render: (_, s: Scheme) => (s.scheme_version ? `v${s.scheme_version}` : '—'),
                    },
                    {
                      title: '操作',
                      render: (_, s: Scheme) => (
                        <Space wrap>
                          <Button icon={<EditOutlined />} type="link" onClick={() => open(s)}>
                            编辑
                          </Button>
                          <Button
                            icon={s.enabled ? <StopOutlined /> : <CheckCircleOutlined />}
                            type="link"
                            disabled={!s.scheme_version || busy || !can('recognition.write')}
                            onClick={() =>
                              mutate(
                                { ...s, enabled: !s.enabled },
                                'status',
                                s.enabled ? '停用识别类型' : '恢复识别类型',
                              )
                            }
                          >
                            {s.enabled ? '停用' : '启用'}
                          </Button>
                        </Space>
                      ),
                    },
                  ]}
                />
              </Card>
            ),
          },
          {
            key: 'device',
            label: '设备用量与上限',
            children: (
              <Card>
                <Form layout="inline" className="toolbar" onFinish={() => void loadDevice()}>
                  <Form.Item label="设备 ID">
                    <Input
                      placeholder="设备 ID"
                      value={device}
                      onChange={(e) => changeDevice(e.target.value)}
                      allowClear
                    />
                  </Form.Item>
                  <Space wrap>
                    <Button
                      icon={<SearchOutlined />}
                      type="primary"
                      htmlType="submit"
                      disabled={!device.trim() || deviceLoading}
                      loading={deviceLoading}
                    >
                      查询
                    </Button>
                    <Button
                      icon={<ReloadOutlined />}
                      disabled={deviceLoading}
                      onClick={() => changeDevice('')}
                    >
                      重置
                    </Button>
                  </Space>
                </Form>
                {!state && !deviceLoading && (
                  <Empty description="输入设备 ID 并查询，查看该设备的月次数、会议录音秒数、识图张数用量与额度上限" />
                )}
                {state && (
                  <>
                    <Descriptions
                      bordered
                      size="small"
                      column={{ xs: 1, sm: 2, lg: 3 }}
                      style={{ marginBottom: 16 }}
                      items={[
                        { key: 'month', label: '统计月份（UTC）', children: state.usage.month },
                        {
                          key: 'used',
                          label: '本月已用次数 / 上限',
                          children: `${state.usage.used} / ${state.policy.monthly_limit} 次`,
                        },
                        {
                          key: 'audio',
                          label: '本月会议录音秒数 / 上限',
                          children: `${formatSeconds(state.usage.audio_seconds)} / ${formatSeconds(state.policy.monthly_audio_seconds ?? 36000)}`,
                        },
                        {
                          key: 'images',
                          label: '本月识图张数 / 上限',
                          children: `${state.usage.image_count ?? 0} / ${state.policy.monthly_image_limit ?? 300} 张`,
                        },
                        {
                          key: 'tokens',
                          label: '分析/总结/识图 Token（输入 / 输出）',
                          children: `${state.usage.input_tokens} / ${state.usage.output_tokens}`,
                        },
                        {
                          key: 'stages',
                          label: '阶段调用（ASR / 总结 / 识图 / TTS）',
                          children: `ASR ${state.usage.asr_calls ?? 0} 次 · 总结 ${state.usage.summary_calls ?? 0} 次 · 识图 ${state.usage.vision_calls ?? 0} 次 · TTS ${state.usage.tts_characters} 字符`,
                        },
                        {
                          key: 'unknown',
                          label: '结果待确认调用',
                          children: `${state.usage.unknown_calls} 次`,
                        },
                        {
                          key: 'selection',
                          label: '用户开关与已选类型',
                          span: 2,
                          children: `${state.policy.enabled ? '已开启' : '已关闭'}；${state.schemes.map((s) => s.name).join(' → ') || '未选择'}`,
                        },
                        {
                          key: 'caps',
                          label: '设备协商能力',
                          span: 3,
                          children: state.capabilities?.pipelines?.length
                            ? `${state.capabilities.pipelines.map((p) => PIPELINE_META[p]?.label || p).join('、')}${
                                state.capabilities.audio_formats?.length
                                  ? `（音频：${state.capabilities.audio_formats.map((f) => `${f.container}/${f.codec} ${f.sample_rate_hz}Hz ${f.channels}ch`).join('，')}）`
                                  : ''
                              }${
                                state.capabilities.image_formats?.length
                                  ? `（图片：${state.capabilities.image_formats.map((f) => f.container).join('、')}）`
                                  : ''
                              }`
                            : '设备暂未上报协商能力（默认支持声音检测）',
                        },
                      ]}
                    />
                    <Form
                      name="recognition-device-quota"
                      key={`${loadedDevice}:${state.policy.revision}`}
                      disabled={!canEditDevice || busy}
                      layout="vertical"
                      initialValues={{
                        allowed: state.policy.allowed,
                        monthly_limit: state.policy.monthly_limit,
                        monthly_audio_seconds: state.policy.monthly_audio_seconds ?? 36000,
                        monthly_image_limit: state.policy.monthly_image_limit ?? 300,
                        reason: '',
                      }}
                      onFinish={async (v) => {
                        if (!loadedDevice || busy) return;
                        const request = deviceRequest.current;
                        setBusy(true);
                        try {
                          const next = await api<DeviceState>(
                            `/devices/${encodeURIComponent(loadedDevice)}/recognition`,
                            json('PUT', {
                              allowed: v.allowed,
                              monthly_limit: v.monthly_limit,
                              monthly_audio_seconds: v.monthly_audio_seconds,
                              monthly_image_limit: v.monthly_image_limit,
                              expected_revision: state.policy.revision,
                              reason: v.reason,
                            }),
                          );
                          if (request === deviceRequest.current) setState(next);
                          message.success(`设备 ${loadedDevice} 的识别额度已保存`);
                        } catch (e) {
                          reportError(e);
                        } finally {
                          setBusy(false);
                        }
                      }}
                    >
                      <Form.Item name="allowed" label="允许使用 AI 识别" valuePropName="checked">
                        <Switch />
                      </Form.Item>
                      <Space wrap align="start">
                        <Form.Item
                          name="monthly_limit"
                          label="每月识别次数上限（每执行一个类型计一次）"
                          rules={[{ required: true }]}
                        >
                          <InputNumber min={0} max={1000000} style={{ width: 220 }} />
                        </Form.Item>
                        <Form.Item
                          name="monthly_audio_seconds"
                          label="每月会议录音时长上限（秒，默认 36000 秒 = 600 分钟）"
                          rules={[{ required: true }]}
                        >
                          <InputNumber min={0} max={10000000} style={{ width: 240 }} />
                        </Form.Item>
                        <Form.Item
                          name="monthly_image_limit"
                          label="每月识图张数上限（默认 300 张，按实际张数累加）"
                          rules={[{ required: true }]}
                        >
                          <InputNumber min={0} max={10000000} style={{ width: 240 }} />
                        </Form.Item>
                      </Space>
                      <Form.Item
                        name="reason"
                        label="修改原因"
                        rules={[{ required: true, whitespace: true }]}
                      >
                        <Input maxLength={200} />
                      </Form.Item>
                      <Button
                        icon={<SaveOutlined />}
                        htmlType="submit"
                        type="primary"
                        loading={busy}
                      >
                        保存上限
                      </Button>
                    </Form>
                  </>
                )}
              </Card>
            ),
          },
          {
            key: 'records',
            label: '识别记录',
            children: (
              <Card
                title="统一识别记录"
                extra={
                  <RefreshButton
                    loading={recordsLoading}
                    onClick={() => void fetchRecords(appliedFilters, cursorStack)}
                  />
                }
              >
                <Form
                  layout="inline"
                  className="toolbar"
                  onFinish={() => void fetchRecords(filters, [0])}
                >
                  <Form.Item label="设备 ID">
                    <Input
                      placeholder="留空查全部"
                      value={filters.device_id}
                      onChange={(e) => setFilters({ ...filters, device_id: e.target.value })}
                      allowClear
                      style={{ width: 170 }}
                    />
                  </Form.Item>
                  <Form.Item label="用户 ID">
                    <Input
                      placeholder="正整数"
                      value={filters.user_id}
                      onChange={(e) => setFilters({ ...filters, user_id: e.target.value })}
                      allowClear
                      style={{ width: 120 }}
                    />
                  </Form.Item>
                  <Form.Item label="场景">
                    <Select
                      placeholder="全部场景"
                      allowClear
                      value={filters.pipeline || undefined}
                      onChange={(value) => setFilters({ ...filters, pipeline: value || '' })}
                      style={{ width: 150 }}
                      options={[
                        { value: 'audio_direct', label: '声音检测' },
                        { value: 'audio_asr_llm', label: 'AI 会议纪要' },
                        { value: 'image_batch_llm', label: 'AI 识图' },
                      ]}
                    />
                  </Form.Item>
                  <Form.Item label="类型 ID">
                    <Input
                      placeholder="scheme_id"
                      value={filters.scheme_id}
                      onChange={(e) => setFilters({ ...filters, scheme_id: e.target.value })}
                      allowClear
                      style={{ width: 150 }}
                    />
                  </Form.Item>
                  <Form.Item label="状态">
                    <Select
                      placeholder="全部状态"
                      allowClear
                      value={filters.status || undefined}
                      onChange={(value) => setFilters({ ...filters, status: value || '' })}
                      style={{ width: 130 }}
                      options={STATUS_OPTIONS}
                    />
                  </Form.Item>
                  <Space wrap>
                    <Button
                      icon={<SearchOutlined />}
                      type="primary"
                      htmlType="submit"
                      disabled={recordsLoading}
                      loading={recordsLoading}
                    >
                      查询
                    </Button>
                    <Button
                      icon={<ReloadOutlined />}
                      disabled={recordsLoading}
                      onClick={resetRecords}
                    >
                      重置
                    </Button>
                  </Space>
                </Form>
                <Typography.Paragraph type="secondary">
                  服务端游标分页，每页 50 条。主绑隐私类型（如 AI 会议纪要与默认 AI
                  识图）仅展示状态元信息与各阶段模型账本，不展示原声/原图与正文内容；关闭主绑隐私的识图方案可在详情中查看多图与结果。
                </Typography.Paragraph>
                <Table
                  pagination={false}
                  scroll={{ x: 1080 }}
                  rowKey="id"
                  dataSource={records}
                  loading={recordsLoading}
                  locale={{
                    emptyText: recordsLoaded
                      ? '没有匹配的识别记录'
                      : '点击「查询」读取最新识别记录',
                  }}
                  columns={[
                    {
                      title: '受理时间',
                      render: (_, v: AdminRecord) =>
                        v.task.created_at ? formatTime(v.task.created_at) : '—',
                    },
                    { title: '设备 ID', dataIndex: 'device_id' },
                    {
                      title: '用户 ID',
                      render: (_, v: AdminRecord) => (v.user_id > 0 ? v.user_id : '—'),
                    },
                    {
                      title: '场景 / 类型',
                      render: (_, v: AdminRecord) => {
                        const meta = PIPELINE_META[v.pipeline] || {
                          label: v.pipeline || '声音检测',
                          color: 'default',
                        };
                        const names = (v.task.results || [])
                          .map((r) => r.name || r.scheme_id)
                          .filter(Boolean);
                        return (
                          <>
                            <Tag color={meta.color}>{meta.label}</Tag>
                            {v.owner_only && <Tag color="gold">主绑隐私</Tag>}
                            <br />
                            <Typography.Text type="secondary">
                              {names.join('、') || v.primary_scheme_id || '—'}
                            </Typography.Text>
                          </>
                        );
                      },
                    },
                    {
                      title: '状态',
                      render: (_, v: AdminRecord) => {
                        const first = v.task.results?.[0];
                        const alarmInfo = !v.owner_only
                          ? parseAlarmInfo(first?.result?.alarm)
                          : null;
                        return (
                          <>
                            <Tag color={statusColor(v.status)}>{recognitionStatus(v.status)}</Tag>
                            {alarmInfo &&
                              (alarmInfo.level === 'warning' || alarmInfo.level === 'critical') && (
                                <Tag color={ALARM_LEVEL_META[alarmInfo.level]?.color || 'warning'}>
                                  {ALARM_LEVEL_META[alarmInfo.level]?.label || alarmInfo.level}
                                  {alarmInfo.type ? `·${alarmInfo.type}` : ''}
                                </Tag>
                              )}
                            {first?.asr && (
                              <div>
                                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                                  转写：{recognitionStatus(first.asr.status)}
                                  {first.summary_stage
                                    ? ` / 总结：${recognitionStatus(first.summary_stage.status)}`
                                    : ''}
                                </Typography.Text>
                              </div>
                            )}
                            {first?.vision_stage && (
                              <div>
                                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                                  识图：{recognitionStatus(first.vision_stage.status)}
                                  {first.vision_stage.repaired ? ' · 已纠错' : ''}
                                  {first.vision_stage.alarm_downgraded ? ' · 告警降级' : ''}
                                </Typography.Text>
                              </div>
                            )}
                          </>
                        );
                      },
                    },
                    {
                      title: '时长 / 媒体',
                      render: (_, v: AdminRecord) =>
                        v.media_type === 'image'
                          ? `${v.media_count} 张图`
                          : `${formatDuration(v.duration_ms)}（${v.media_count || 1} 份）`,
                    },
                    {
                      title: '文件大小',
                      render: (_, v: AdminRecord) => formatBytes(v.file_bytes),
                    },
                    {
                      title: '操作',
                      render: (_, v: AdminRecord) => (
                        <Space size={0}>
                          <Button type="link" icon={<EyeOutlined />} onClick={() => setSelected(v)}>
                            查看
                          </Button>
                          {can('recognition.write') && v.pipeline !== 'image_batch_llm' && (
                            <Button
                              type="link"
                              icon={<ReloadOutlined />}
                              loading={reprocessingId === v.id}
                              disabled={!canReprocess(v) || reprocessingId !== null}
                              onClick={() => triggerReprocess(v)}
                            >
                              重新识别
                            </Button>
                          )}
                        </Space>
                      ),
                    },
                  ]}
                />
                {recordsLoaded && (
                  <Space style={{ marginTop: 16, width: '100%', justifyContent: 'space-between' }}>
                    <Typography.Text type="secondary">
                      第 {currentPage} 页（本页 {records.length} 条）
                    </Typography.Text>
                    <Space>
                      <Button
                        icon={<LeftOutlined />}
                        disabled={recordsLoading || currentPage <= 1}
                        onClick={() => void fetchRecords(appliedFilters, cursorStack.slice(0, -1))}
                      >
                        上一页
                      </Button>
                      <Button
                        icon={<RightOutlined />}
                        disabled={recordsLoading || nextCursor == null}
                        onClick={() =>
                          nextCursor != null &&
                          void fetchRecords(appliedFilters, [...cursorStack, nextCursor])
                        }
                      >
                        下一页
                      </Button>
                    </Space>
                  </Space>
                )}
              </Card>
            ),
          },
          {
            key: 'connection',
            label: '服务配置',
            children: <ConfigPage namespace="recognition-server" embedded />,
          },
        ].filter((item) =>
          mode === 'configuration'
            ? (item.key === 'types' && canReadTypes) ||
              (item.key === 'connection' && can('config.read'))
            : item.key === 'device' || item.key === 'records',
        )}
      />

      {/* Scheme Create / Edit / Publish Drawer */}
      <Drawer
        width="min(720px, 100vw)"
        open={!!edit}
        title={edit?.scheme_id ? `编辑识别类型：${edit.name}` : '新增 AI 识别类型'}
        onClose={() => setEdit(undefined)}
      >
        <Form
          name="recognition-scheme-editor"
          form={form}
          disabled={!can('recognition.write')}
          layout="vertical"
          onFinish={(v) => {
            if (!edit) return;
            const pipeline = (v.pipeline || effectivePipeline(edit)) as Pipeline;
            const retention = {
              media_days: Number(v.media_days ?? 0),
              result_days: Number(v.result_days ?? 0),
            };
            if (retention.result_days > 0 && retention.result_days < retention.media_days) {
              message.error('结果留存天数非 0 时必须大于或等于原始媒体留存天数');
              return;
            }
            if (pipeline === 'image_batch_llm') {
              const maxFileBytes = Math.round(Number(v.image_max_file_mib) * MIB);
              const maxBatchBytes = Math.round(Number(v.image_max_batch_mib) * MIB);
              const maxBatchFiles = Number(v.image_max_batch_files);
              const formats = Array.isArray(v.image_formats) ? (v.image_formats as string[]) : [];
              if (!formats.length) {
                message.error('请至少选择一种允许的图片格式');
                return;
              }
              if (maxBatchBytes < maxFileBytes) {
                message.error('批次总上限不能小于单张图片上限');
                return;
              }
              let parsedSchema: FormatSpec = IMAGE_PRESETS.general.schema;
              try {
                parsedSchema = JSON.parse(String(v.vision_schema_json || '')) as FormatSpec;
                if (
                  !parsedSchema ||
                  typeof parsedSchema.title !== 'string' ||
                  (parsedSchema.mode !== 'rich_doc' &&
                    (!Array.isArray(parsedSchema.fields) || parsedSchema.fields.length < 1))
                ) {
                  throw new Error('bad');
                }
              } catch {
                message.error('输出模板（FormatSpec）不是合法 JSON 或缺少 title / fields');
                return;
              }
              const scheme: Scheme = {
                ...edit,
                pipeline: 'image_batch_llm',
                media_type: 'image',
                output_schema_mode: 'standard_alert',
                name: v.name,
                description: v.description || '',
                owner_only: Boolean(v.owner_only),
                model: String(v.model || '').trim(),
                prompt: String(v.prompt || ''),
                output_mode: 'text',
                voice: '',
                limits: {
                  max_file_bytes: maxFileBytes,
                  max_audio_seconds: 0,
                  max_batch_files: maxBatchFiles,
                  max_batch_bytes: maxBatchBytes,
                },
                asr: undefined,
                summary: undefined,
                capabilities: {
                  view_media_enabled: Boolean(v.view_media_enabled),
                  download_media_enabled: Boolean(v.download_media_enabled),
                },
                retention,
                vision: {
                  batch_mode: 'single_request',
                  max_output_tokens: Number(v.vision_max_output_tokens || 4096),
                  output_schema: parsedSchema,
                  schema_version: edit.vision?.schema_version || 1,
                  fallback_on_invalid: Boolean(v.vision_fallback_on_invalid),
                  critical_min_confidence: Number(v.vision_critical_min_confidence ?? 0.8),
                  url_ttl_seconds: Number(v.vision_url_ttl_seconds || 300),
                  formats,
                },
              };
              void mutate(scheme, 'save', v.reason);
              return;
            }
            if (pipeline === 'audio_asr_llm') {
              const maxBytes = Math.round(Number(v.meeting_max_mib) * MIB);
              const oggBytes = Math.round(Number(v.ogg_max_mib ?? 0) * MIB);
              const wavBytes = Math.round(Number(v.wav_max_mib ?? 0) * MIB);
              if (oggBytes === 0 && wavBytes === 0) {
                message.error('OGG 与 WAV 文件大小上限不能同时为 0');
                return;
              }
              if (oggBytes > maxBytes || wavBytes > maxBytes) {
                message.error('按格式文件上限不能超过总文件大小上限');
                return;
              }
              let parsedSchema: FormatSpec = RICH_BRIEF_SCHEMA;
              if (v.summary_enabled || String(v.summary_schema_json || '').trim()) {
                try {
                  parsedSchema = JSON.parse(String(v.summary_schema_json || '')) as FormatSpec;
                  if (
                    !parsedSchema ||
                    typeof parsedSchema.title !== 'string' ||
                    (parsedSchema.mode !== 'rich_doc' &&
                      (!Array.isArray(parsedSchema.fields) || parsedSchema.fields.length < 1))
                  ) {
                    throw new Error('bad');
                  }
                } catch {
                  message.error('结构化输出模板（FormatSpec）不是合法 JSON 或缺少 title / fields');
                  return;
                }
              }
              const scheme: Scheme = {
                ...edit,
                pipeline: 'audio_asr_llm',
                media_type: 'audio',
                output_schema_mode: 'structured_doc',
                name: v.name,
                description: v.description || '',
                owner_only: Boolean(v.owner_only),
                output_mode: 'text',
                model: '',
                prompt: '',
                voice: '',
                limits: {
                  max_file_bytes: maxBytes,
                  max_audio_seconds: 0,
                  format_limits: { ogg: oggBytes, wav: wavBytes },
                },
                asr: {
                  model: String(v.asr_model || '').trim(),
                  diarization_enabled: Boolean(v.diarization_enabled),
                },
                summary: {
                  enabled: Boolean(v.summary_enabled),
                  model: String(v.summary_model || '').trim(),
                  prompt: String(v.summary_prompt || ''),
                  output_schema: parsedSchema,
                  max_input_bytes: Number(v.summary_max_input_bytes || 262144),
                },
                capabilities: {
                  playback_enabled: Boolean(v.playback_enabled),
                  download_audio_enabled: Boolean(v.download_audio_enabled),
                  export_pdf_enabled: Boolean(v.export_pdf_enabled),
                  export_text_enabled: Boolean(v.export_text_enabled),
                },
                retention,
              };
              void mutate(scheme, 'save', v.reason);
              return;
            }

            // audio_direct
            const selectedOutputs: string[] = v.outputs || ['text'];
            const outputMode =
              selectedOutputs.length === 2 ? 'text_audio' : selectedOutputs[0] || 'text';
            const scheme: Scheme = {
              ...edit,
              pipeline: 'audio_direct',
              media_type: 'audio',
              output_schema_mode: 'standard_alert',
              name: v.name,
              description: v.description || '',
              owner_only: Boolean(v.owner_only),
              model: String(v.model || '').trim(),
              prompt: String(v.prompt || ''),
              voice: outputMode === 'text' ? '' : String(v.voice || 'Cherry'),
              output_mode: outputMode,
              limits: {
                max_file_bytes: Math.round(Number(v.file_mib) * MIB),
                max_audio_seconds: Number(v.seconds),
              },
              asr: undefined,
              summary: undefined,
              capabilities: undefined,
              retention,
            };
            void mutate(scheme, 'save', v.reason);
          }}
        >
          <Form.Item
            name="pipeline"
            label="场景模板 / 执行流水线"
            extra={
              edit?.scheme_id
                ? '流水线在创建后不可变更。'
                : '选择场景模板后会自动预填默认模型、提示词、结构化输出模板与上传限制。'
            }
          >
            {edit?.scheme_id ? (
              <Tag color={PIPELINE_META[watchedPipeline]?.color || 'default'}>
                {PIPELINE_META[watchedPipeline]?.label || watchedPipeline}（{watchedPipeline}）
              </Tag>
            ) : (
              <Radio.Group
                optionType="button"
                buttonStyle="solid"
                onChange={(e) => applyTemplate(e.target.value)}
                options={[
                  { label: '声音检测（audio_direct）', value: 'audio_direct' },
                  { label: 'AI 会议纪要（audio_asr_llm）', value: 'audio_asr_llm' },
                  { label: 'AI 识图（image_batch_llm）', value: 'image_batch_llm' },
                ]}
              />
            )}
          </Form.Item>

          <Form.Item name="name" label="名称" rules={[{ required: true, whitespace: true }]}>
            <Input maxLength={50} placeholder="例如：婴儿哭声检测、AI 会议纪要 或 通用看图" />
          </Form.Item>
          <Form.Item name="description" label="用户可见说明">
            <Input maxLength={300} />
          </Form.Item>
          <Form.Item
            name="owner_only"
            label="仅主绑账号可见（owner_only）"
            valuePropName="checked"
            extra={
              watchedPipeline === 'audio_asr_llm'
                ? 'AI 会议纪要始终仅主绑账号可见，不可关闭。'
                : watchedPipeline === 'image_batch_llm'
                  ? '图片方案默认开启：仅主绑可见，后台严格脱敏不展示图片与结果；如为公共区域设备可按方案关闭（需二次确认）。'
                  : '开启后分享访客不可见该类型的记录与媒体，管理后台也不展示原声与正文。'
            }
          >
            <Switch
              disabled={watchedPipeline === 'audio_asr_llm'}
              onChange={(checked) => {
                if (watchedPipeline === 'image_batch_llm' && !checked) {
                  form.setFieldValue('owner_only', true);
                  modal.confirm({
                    title: '确认关闭「仅主绑账号可见」？',
                    content:
                      '关闭后，设备共享访客可查看该方案拍摄的原图、用户提问与识别结果；管理后台中持有 recognition.read 权限的人员可查看用户提问与识别结果，同时持有 recognition.media.read 权限的人员可查看原图（每次查看写入审计日志）。如涉及家庭隐私画面，请保持开启。',
                    okText: '确认关闭',
                    okButtonProps: { danger: true },
                    cancelText: '保持开启',
                    onOk: () => {
                      form.setFieldValue('owner_only', false);
                    },
                  });
                }
              }}
            />
          </Form.Item>
          {watchedPipeline === 'image_batch_llm' && watchedOwnerOnly === false && (
            <Alert
              type="warning"
              showIcon
              style={{ marginBottom: 16 }}
              message="已关闭主绑隐私保护：该方案对设备共享访客可见；管理后台持有 recognition.read 的人员可查看用户提问与识别结果，持有 recognition.media.read 的人员可查看原图（每次查看写入审计日志）。"
            />
          )}

          {watchedPipeline === 'audio_direct' && (
            <>
              <Divider orientation="left">声音检测分析与输出</Divider>
              <Form.Item name="model" label="千问多模态模型" rules={[{ required: true }]}>
                <Input placeholder="qwen3-omni-flash" />
              </Form.Item>
              <Form.Item
                name="prompt"
                label="提示词"
                rules={[{ required: true, whitespace: true }]}
              >
                <Input.TextArea rows={5} maxLength={8000} />
              </Form.Item>
              <Form.Item
                name="outputs"
                label="返回内容"
                rules={[{ type: 'array', min: 1, required: true, message: '至少勾选一种返回内容' }]}
              >
                <Checkbox.Group
                  options={[
                    { label: '文字', value: 'text' },
                    { label: '语音', value: 'audio' },
                  ]}
                />
              </Form.Item>
              {watchedOutputs.includes('audio') && (
                <Form.Item name="voice" label="语音音色" rules={[{ required: true }]}>
                  <Select
                    options={['Cherry', 'Serena', 'Ethan', 'Chelsie'].map((value) => ({
                      value,
                      label: value,
                    }))}
                  />
                </Form.Item>
              )}
              <Space align="start" wrap>
                <Form.Item
                  name="file_mib"
                  label="文件上限（MiB，1–5）"
                  rules={[{ required: true }]}
                >
                  <InputNumber min={1} max={5} />
                </Form.Item>
                <Form.Item name="seconds" label="时长上限（秒，1–60）" rules={[{ required: true }]}>
                  <InputNumber min={1} max={60} />
                </Form.Item>
              </Space>
            </>
          )}

          {watchedPipeline === 'audio_asr_llm' && (
            <>
              <Divider orientation="left">上传文件大小限制（不限时长）</Divider>
              <Alert
                type="info"
                showIcon
                style={{ marginBottom: 16 }}
                message="AI 会议纪要不设 10 分钟时长限制，统一按上传文件字节大小控制（单请求硬上限 24 MiB；16kHz 单声道 Opus 8 MiB 约可录 45–65 分钟）。"
              />
              <Space align="start" wrap>
                <Form.Item
                  name="meeting_max_mib"
                  label="总文件上限（MiB，1–24）"
                  rules={[{ required: true }]}
                >
                  <InputNumber min={1} max={24} />
                </Form.Item>
                <Form.Item
                  name="ogg_max_mib"
                  label="OGG / Opus 上限（MiB，0 表示禁用）"
                  rules={[{ required: true }]}
                >
                  <InputNumber min={0} max={24} />
                </Form.Item>
                <Form.Item
                  name="wav_max_mib"
                  label="WAV / PCM 上限（MiB，0 表示禁用）"
                  rules={[{ required: true }]}
                >
                  <InputNumber min={0} max={24} />
                </Form.Item>
              </Space>

              <Divider orientation="left">语音转写（ASR）</Divider>
              <Form.Item
                name="asr_model"
                label="文件转写模型"
                rules={[{ required: true, whitespace: true }]}
              >
                <Input placeholder="qwen-audio-3.1-asr-flash-filetrans" />
              </Form.Item>
              <Form.Item name="diarization_enabled" label="开启说话人分离" valuePropName="checked">
                <Switch />
              </Form.Item>

              <Divider orientation="left">结构化会议总结（LLM）</Divider>
              <Form.Item name="summary_enabled" label="启用会议总结" valuePropName="checked">
                <Switch />
              </Form.Item>
              {watchedSummaryEnabled && (
                <>
                  <Space align="start" wrap>
                    <Form.Item
                      name="summary_model"
                      label="总结模型（需为 qwen* 系列）"
                      rules={[{ required: true, whitespace: true }]}
                    >
                      <Input placeholder="qwen-plus" style={{ width: 240 }} />
                    </Form.Item>
                    <Form.Item
                      name="summary_max_input_bytes"
                      label="逐字稿输入上限（字节，1024–524288）"
                      rules={[{ required: true }]}
                    >
                      <InputNumber min={1024} max={524288} style={{ width: 220 }} />
                    </Form.Item>
                  </Space>
                  <Form.Item
                    name="summary_prompt"
                    label="总结提示词"
                    rules={[{ required: true, whitespace: true }]}
                  >
                    <Input.TextArea rows={4} maxLength={8000} />
                  </Form.Item>
                  <Form.Item
                    name="summary_schema_json"
                    label="结构化输出模板（FormatSpec JSON）"
                    extra="支持 mode: rich_doc（动态分 PART + 8 种可视化组件，微信 AI 录音笔风格）或传统固定 fields 模式（text/list/table，最多 12 个字段、不超过 8192 字节）。"
                    rules={[{ required: true, whitespace: true }]}
                  >
                    <Input.TextArea rows={8} style={{ fontFamily: 'monospace' }} />
                  </Form.Item>
                  <Space wrap style={{ marginBottom: 16 }}>
                    <Button
                      type="primary"
                      ghost
                      icon={<CheckCircleOutlined />}
                      onClick={() => {
                        form.setFieldsValue({
                          summary_prompt: RICH_BRIEF_PROMPT,
                          summary_schema_json: JSON.stringify(RICH_BRIEF_SCHEMA, null, 2),
                        });
                        message.success('已填入可视化深度简报提示词与模板');
                      }}
                    >
                      套用可视化深度简报模板
                    </Button>
                    <Button
                      icon={<UndoOutlined />}
                      onClick={() =>
                        form.setFieldsValue({
                          summary_prompt: DEFAULT_MEETING_PROMPT,
                          summary_schema_json: JSON.stringify(DEFAULT_MEETING_SCHEMA, null, 2),
                        })
                      }
                    >
                      恢复精简会议纪要模板
                    </Button>
                  </Space>
                </>
              )}

              <Divider orientation="left">用户端回放与下载开关</Divider>
              <Space wrap size="large">
                <Form.Item name="playback_enabled" label="允许原声回放" valuePropName="checked">
                  <Switch />
                </Form.Item>
                <Form.Item
                  name="download_audio_enabled"
                  label="允许下载原声"
                  valuePropName="checked"
                >
                  <Switch />
                </Form.Item>
                <Form.Item name="export_pdf_enabled" label="允许导出 PDF" valuePropName="checked">
                  <Switch />
                </Form.Item>
                <Form.Item
                  name="export_text_enabled"
                  label="允许导出文本稿（MD/TXT）"
                  valuePropName="checked"
                >
                  <Switch />
                </Form.Item>
              </Space>
            </>
          )}

          {watchedPipeline === 'image_batch_llm' && (
            <>
              <Divider orientation="left">快速套用预置场景模板</Divider>
              <Space wrap style={{ marginBottom: 16 }}>
                {(['general', 'wiki', 'scene'] as const).map((key) => {
                  const tpl = IMAGE_PRESETS[key];
                  return (
                    <Button
                      key={key}
                      icon={<CheckCircleOutlined />}
                      onClick={() => {
                        form.setFieldsValue({
                          name: form.getFieldValue('name') || tpl.name,
                          description: tpl.description,
                          prompt: tpl.prompt,
                          vision_schema_json: JSON.stringify(tpl.schema, null, 2),
                        });
                        message.success(`已填入「${tpl.name}」提示词与输出格式`);
                      }}
                    >
                      套用「{tpl.name}」
                    </Button>
                  );
                })}
                <Button
                  icon={<UndoOutlined />}
                  onClick={() => {
                    form.setFieldsValue({
                      vision_schema_json: JSON.stringify(IMAGE_RICH_DOC_SCHEMA, null, 2),
                    });
                    message.success('已切换为可视化简报（rich_doc）输出格式');
                  }}
                >
                  套用可视化简报（rich_doc）
                </Button>
              </Space>

              <Divider orientation="left">上传图片限制与格式白名单</Divider>
              <Alert
                type="info"
                showIcon
                style={{ marginBottom: 16 }}
                message="平台硬上限：每批最多 16 张、单张 ≤ 10 MiB、整批 ≤ 24 MiB。上传阶段强制剥离 EXIF（含 GPS），坏图直接拒绝不扣额度。"
              />
              <Space align="start" wrap>
                <Form.Item
                  name="image_max_batch_files"
                  label="单批最大张数（1–16，默认 9）"
                  rules={[{ required: true }]}
                >
                  <InputNumber min={1} max={16} />
                </Form.Item>
                <Form.Item
                  name="image_max_file_mib"
                  label="单张上限（MiB，1–10，默认 4）"
                  rules={[{ required: true }]}
                >
                  <InputNumber min={1} max={10} />
                </Form.Item>
                <Form.Item
                  name="image_max_batch_mib"
                  label="批次总上限（MiB，1–24，默认 24）"
                  rules={[{ required: true }]}
                >
                  <InputNumber min={1} max={24} />
                </Form.Item>
              </Space>
              <Form.Item
                name="image_formats"
                label="允许的图片格式"
                rules={[{ type: 'array', min: 1, required: true, message: '至少勾选一种格式' }]}
              >
                <Checkbox.Group
                  options={[
                    { label: 'JPEG', value: 'jpeg' },
                    { label: 'PNG', value: 'png' },
                    { label: 'WebP', value: 'webp' },
                  ]}
                />
              </Form.Item>

              <Divider orientation="left">多模态视觉分析与输出格式</Divider>
              <Space align="start" wrap>
                <Form.Item
                  name="model"
                  label="多模态视觉模型（VL）"
                  rules={[{ required: true, whitespace: true }]}
                >
                  <Input placeholder="qwen3-vl-plus" style={{ width: 240 }} />
                </Form.Item>
                <Form.Item
                  name="vision_max_output_tokens"
                  label="输出 Token 上限（256–8192）"
                  rules={[{ required: true }]}
                >
                  <InputNumber min={256} max={8192} style={{ width: 180 }} />
                </Form.Item>
                <Form.Item
                  name="vision_url_ttl_seconds"
                  label="模型拉图签名 TTL（秒，60–600）"
                  rules={[{ required: true }]}
                >
                  <InputNumber min={60} max={600} style={{ width: 180 }} />
                </Form.Item>
              </Space>
              <Form.Item
                name="prompt"
                label="识图提示词"
                rules={[{ required: true, whitespace: true }]}
              >
                <Input.TextArea rows={5} maxLength={8000} />
              </Form.Item>
              <Form.Item
                name="vision_schema_json"
                label="方案专属 details 输出模板（FormatSpec / rich_doc JSON）"
                extra="所有图片方案共用结果外壳（summary / speech_text / alarm / labels / details），此处仅定义 details 结构；修改结构时会自动递增 schema_version 并冻结到新任务。"
                rules={[{ required: true, whitespace: true }]}
              >
                <Input.TextArea rows={8} style={{ fontFamily: 'monospace' }} />
              </Form.Item>

              <Divider orientation="left">告警门槛与格式容错</Divider>
              <Alert
                type="warning"
                showIcon
                style={{ marginBottom: 16 }}
                message="AI 识图警告仅供参考，该功能不能替代烟雾报警器等专业安防设备。建议在提示词中明确排除蜡烛、正常灶火、电视屏幕火焰等常见干扰源，并结合样本评估调整置信度门槛。"
              />
              <Space align="start" wrap size="large">
                <Form.Item
                  name="vision_critical_min_confidence"
                  label="严重警告（critical）最低置信度（0–1）"
                  extra="低于该置信度的 critical 警告将自动降级为 warning。"
                  rules={[{ required: true }]}
                >
                  <InputNumber min={0} max={1} step={0.05} style={{ width: 180 }} />
                </Form.Item>
                <Form.Item
                  name="vision_fallback_on_invalid"
                  label="纠错后仍不合格时降级保留文本（partial_failed）"
                  extra="关闭时（默认）将严格标记为 failed。"
                  valuePropName="checked"
                >
                  <Switch />
                </Form.Item>
              </Space>

              <Divider orientation="left">用户端图片访问开关</Divider>
              <Space wrap size="large">
                <Form.Item name="view_media_enabled" label="允许查看原图" valuePropName="checked">
                  <Switch />
                </Form.Item>
                <Form.Item
                  name="download_media_enabled"
                  label="允许下载原图"
                  valuePropName="checked"
                >
                  <Switch />
                </Form.Item>
              </Space>
            </>
          )}

          <Divider orientation="left">媒体与结果留存策略</Divider>
          <Space align="start" wrap>
            <Form.Item
              name="media_days"
              label={
                watchedPipeline === 'image_batch_llm'
                  ? '原图留存天数（0 = 终态即删）'
                  : '原声留存天数（0 = 终态即删）'
              }
              extra={
                watchedPipeline === 'audio_direct'
                  ? '设为大于 0 前须先在「服务配置」启用私有 OSS。'
                  : watchedPipeline === 'image_batch_llm'
                    ? '0 表示分析完成后即删原图，仅保留结构化分析结果（默认 30 天）。'
                    : '0 表示转写完成后即删原声，逐字稿与会议纪要不受影响。'
              }
              rules={[{ required: true }]}
            >
              <InputNumber min={0} max={3650} />
            </Form.Item>
            <Form.Item
              name="result_days"
              label={
                watchedPipeline === 'image_batch_llm'
                  ? '结果留存天数（0 = 长期保留）'
                  : '结果/逐字稿留存天数（0 = 长期保留）'
              }
              extra="非 0 时须大于或等于原始媒体留存天数。"
              rules={[{ required: true }]}
            >
              <InputNumber min={0} max={3650} />
            </Form.Item>
          </Space>

          <Form.Item name="reason" label="修改原因" rules={[{ required: true, whitespace: true }]}>
            <Input maxLength={200} />
          </Form.Item>
          <Space wrap>
            <Button icon={<SaveOutlined />} type="primary" htmlType="submit" loading={busy}>
              保存并生效
            </Button>
          </Space>
          <Typography.Paragraph type="secondary" style={{ marginTop: 12 }}>
            保存后立即生成新版本并生效；已绑定设备下次识别自动使用最新版本。模型 Key 与私有 OSS
            在本页「服务配置」页签中设置。
          </Typography.Paragraph>
        </Form>
      </Drawer>

      {/* Record Ledger Detail Drawer */}
      <Drawer
        width="min(760px, 100vw)"
        open={!!selected}
        title="任务元信息与逐阶段模型账本"
        extra={
          selected &&
          can('recognition.write') &&
          selected.pipeline !== 'image_batch_llm' && (
            <Button
              type="primary"
              ghost
              icon={<ReloadOutlined />}
              loading={reprocessingId === selected.id}
              disabled={!canReprocess(selected) || reprocessingId !== null}
              onClick={() => triggerReprocess(selected)}
            >
              重新识别
            </Button>
          )
        }
        onClose={() => setSelected(undefined)}
      >
        {selected && (
          <>
            {selected.owner_only && (
              <Alert
                type="info"
                showIcon
                style={{ marginBottom: 16 }}
                message="主绑隐私保护已生效"
                description="该记录属于主绑可见类型（owner_only），管理后台严格不展示原声/原图链接、用户提问、逐字稿原文与分析结果正文，仅保留任务元信息与模型调用账本供运维排障。"
              />
            )}
            <Descriptions
              bordered
              size="small"
              column={{ xs: 1, sm: 2 }}
              items={[
                { key: 'public_id', label: '公开编号', children: selected.public_id || '—' },
                { key: 'request', label: '任务编号', children: selected.task.request_id },
                { key: 'device', label: '设备 ID', children: selected.device_id },
                {
                  key: 'user',
                  label: '用户 ID',
                  children: selected.user_id > 0 ? selected.user_id : '—',
                },
                {
                  key: 'pipeline',
                  label: '场景 / 流水线',
                  children: (
                    <Tag color={PIPELINE_META[selected.pipeline]?.color || 'default'}>
                      {PIPELINE_META[selected.pipeline]?.label || selected.pipeline}
                    </Tag>
                  ),
                },
                {
                  key: 'status',
                  label: '任务状态',
                  children: (
                    <Tag color={statusColor(selected.status)}>
                      {recognitionStatus(selected.status)}
                    </Tag>
                  ),
                },
                {
                  key: 'media',
                  label: selected.media_type === 'image' ? '图片批次' : '媒体与时长',
                  children:
                    selected.media_type === 'image'
                      ? `${selected.media_count || 1} 张图 · ${formatBytes(selected.file_bytes)}`
                      : `${selected.media_type} × ${selected.media_count || 1} · ${formatBytes(selected.file_bytes)} · ${formatDuration(selected.duration_ms)}`,
                },
                {
                  key: 'created_at',
                  label: '受理时间',
                  children: selected.task.created_at ? formatTime(selected.task.created_at) : '—',
                },
                ...(selected.pipeline === 'image_batch_llm'
                  ? [
                      {
                        key: 'trigger',
                        label: '触发方式',
                        children:
                          TRIGGER_LABELS[selected.task.trigger || 'manual'] ||
                          selected.task.trigger ||
                          '手动触发',
                      },
                      {
                        key: 'versions',
                        label: '冻结版本',
                        children: (() => {
                          const it = selected.task.results?.[0];
                          return `scheme v${it?.scheme_version ?? '—'} / schema v${it?.schema_version ?? it?.vision_stage?.schema_version ?? '—'}`;
                        })(),
                      },
                      ...(!selected.owner_only && selected.task.question
                        ? [
                            {
                              key: 'question',
                              label: '用户提问',
                              span: 2,
                              children: selected.task.question,
                            },
                          ]
                        : []),
                    ]
                  : []),
              ]}
            />

            {selected.pipeline === 'image_batch_llm' && (selected.media?.length ?? 0) > 0 && (
              <>
                <Space
                  style={{
                    marginTop: 16,
                    marginBottom: 8,
                    width: '100%',
                    justifyContent: 'space-between',
                  }}
                >
                  <Typography.Title level={5} style={{ margin: 0 }}>
                    上传图片（{selected.media!.length} 张）
                  </Typography.Title>
                  {!selected.owner_only &&
                    canReadMedia &&
                    selected.media!.some((m) => m.available) && (
                      <Button
                        size="small"
                        icon={<ReloadOutlined />}
                        loading={mediaUrlsLoading}
                        onClick={() => setMediaRefreshTick((n) => n + 1)}
                      >
                        刷新预览
                      </Button>
                    )}
                </Space>
                {!selected.owner_only ? (
                  <>
                    {!canReadMedia && (
                      <Alert
                        type="info"
                        showIcon
                        style={{ marginBottom: 12 }}
                        message="当前账号未授予查看识图原图权限（recognition.media.read），仅展示图片元信息。"
                      />
                    )}
                    {mediaUrlError && (
                      <Alert
                        type="warning"
                        showIcon
                        style={{ marginBottom: 12 }}
                        message={mediaUrlError}
                      />
                    )}
                    {mediaUrlsLoading ? (
                      <Typography.Text type="secondary">正在加载图片预览…</Typography.Text>
                    ) : canReadMedia ? (
                      <Image.PreviewGroup>
                        <Space wrap size={12}>
                          {selected.media!.map((m) => (
                            <Card
                              key={m.media_id}
                              size="small"
                              style={{ width: 156 }}
                              styles={{ body: { padding: 8 } }}
                            >
                              {mediaUrls[m.media_id] ? (
                                <Image
                                  src={mediaUrls[m.media_id]}
                                  alt={`第 ${m.seq} 张`}
                                  width={138}
                                  height={104}
                                  style={{ objectFit: 'cover', borderRadius: 4 }}
                                  onError={() => void refreshAdminMediaURL(m.media_id)}
                                />
                              ) : (
                                <div
                                  style={{
                                    width: 138,
                                    height: 104,
                                    display: 'flex',
                                    alignItems: 'center',
                                    justifyContent: 'center',
                                    background: '#f5f5f5',
                                    borderRadius: 4,
                                    color: '#8c8c8c',
                                    fontSize: 12,
                                  }}
                                >
                                  {m.available ? '预览不可用' : '已按留存清理'}
                                </div>
                              )}
                              <div style={{ marginTop: 6, fontSize: 12 }}>
                                <b>#{m.seq}</b> · {m.container.toUpperCase()}
                                <br />
                                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                                  {m.width && m.height ? `${m.width}×${m.height} · ` : ''}
                                  {formatBytes(m.file_bytes)}
                                </Typography.Text>
                              </div>
                            </Card>
                          ))}
                        </Space>
                      </Image.PreviewGroup>
                    ) : (
                      <Table
                        rowKey="media_id"
                        pagination={false}
                        size="small"
                        dataSource={selected.media}
                        columns={[
                          { title: '序号', dataIndex: 'seq', render: (v: number) => `#${v}` },
                          {
                            title: '格式',
                            dataIndex: 'container',
                            render: (v: string) => v.toUpperCase(),
                          },
                          {
                            title: '分辨率',
                            render: (_, m: MediaView) =>
                              m.width && m.height ? `${m.width} × ${m.height}` : '—',
                          },
                          {
                            title: '大小',
                            render: (_, m: MediaView) => formatBytes(m.file_bytes),
                          },
                          {
                            title: '原图状态',
                            render: (_, m: MediaView) => (
                              <Tag color={m.available ? 'blue' : 'default'}>
                                {m.available ? '存储可用（需原图权限）' : '已清理'}
                              </Tag>
                            ),
                          },
                        ]}
                      />
                    )}
                  </>
                ) : (
                  <Table
                    rowKey="media_id"
                    pagination={false}
                    size="small"
                    dataSource={selected.media}
                    columns={[
                      { title: '序号', dataIndex: 'seq', render: (v: number) => `#${v}` },
                      {
                        title: '格式',
                        dataIndex: 'container',
                        render: (v: string) => v.toUpperCase(),
                      },
                      {
                        title: '分辨率',
                        render: (_, m: MediaView) =>
                          m.width && m.height ? `${m.width} × ${m.height}` : '—',
                      },
                      {
                        title: '大小',
                        render: (_, m: MediaView) => formatBytes(m.file_bytes),
                      },
                      {
                        title: '原图状态',
                        render: (_, m: MediaView) => (
                          <Tag color={m.available ? 'success' : 'default'}>
                            {m.available ? '存储可用（已脱敏）' : '已清理'}
                          </Tag>
                        ),
                      },
                    ]}
                  />
                )}
              </>
            )}

            {selected.pipeline === 'image_batch_llm' &&
              !selected.owner_only &&
              (() => {
                const first = selected.task.results?.[0];
                if (!first?.result && !first?.vision_stage?.fallback_text) return null;
                const alarm = parseAlarmInfo(first?.result?.alarm);
                const alarmMeta = alarm
                  ? ALARM_LEVEL_META[alarm.level] || { label: alarm.level, color: 'default' }
                  : null;
                return (
                  <>
                    <Typography.Title level={5} style={{ marginTop: 16 }}>
                      识图结果外壳
                    </Typography.Title>
                    <Descriptions
                      bordered
                      size="small"
                      column={1}
                      items={[
                        {
                          key: 'summary',
                          label: '一句话摘要',
                          children: first?.result?.summary || '—',
                        },
                        {
                          key: 'speech_text',
                          label: '设备播报口语',
                          children: first?.result?.speech_text || '—',
                        },
                        {
                          key: 'alarm',
                          label: '警告（alarm）',
                          children: alarm ? (
                            <Space wrap>
                              <Tag color={alarmMeta?.color}>{alarmMeta?.label}</Tag>
                              {alarm.type && <Tag>{alarm.type}</Tag>}
                              {typeof alarm.confidence === 'number' && (
                                <Typography.Text type="secondary">
                                  置信度 {(alarm.confidence * 100).toFixed(0)}%
                                </Typography.Text>
                              )}
                              {first?.vision_stage?.alarm_downgraded && (
                                <Tag color="orange">已由 critical 降级</Tag>
                              )}
                              {alarm.reason && <Typography.Text>{alarm.reason}</Typography.Text>}
                            </Space>
                          ) : (
                            '—'
                          ),
                        },
                        {
                          key: 'labels',
                          label: '标签（labels）',
                          children: first?.result?.labels?.length ? (
                            <Space wrap>
                              {first.result.labels.map((label) => (
                                <Tag key={label}>{label}</Tag>
                              ))}
                            </Space>
                          ) : (
                            '—'
                          ),
                        },
                        ...(first?.vision_stage?.fallback_text
                          ? [
                              {
                                key: 'fallback',
                                label: '降级纯文本',
                                children: (
                                  <pre className="profile-json">
                                    {first.vision_stage.fallback_text}
                                  </pre>
                                ),
                              },
                            ]
                          : []),
                        ...(first?.result?.details && Object.keys(first.result.details).length > 0
                          ? [
                              {
                                key: 'details',
                                label: '方案专属 details',
                                children: (
                                  <pre className="profile-json">
                                    {JSON.stringify(first.result.details, null, 2)}
                                  </pre>
                                ),
                              },
                            ]
                          : []),
                      ]}
                    />
                  </>
                );
              })()}

            <Typography.Title level={5} style={{ marginTop: 16 }}>
              子项状态
            </Typography.Title>
            <Table
              rowKey={(row, index) => row.item_id || String(index)}
              pagination={false}
              size="small"
              scroll={{ x: 600 }}
              dataSource={selected.task.results || []}
              columns={[
                {
                  title: '识别类型',
                  render: (_, row) => row.name || row.scheme_id || row.item_id || '—',
                },
                {
                  title: '状态',
                  render: (_, row) => (
                    <Tag color={statusColor(row.overall_status || row.status)}>
                      {recognitionStatus(row.overall_status || row.status)}
                    </Tag>
                  ),
                },
                {
                  title: selected.owner_only ? '阶段状态（正文已脱敏）' : '结果摘要 / 错误',
                  render: (_, row) => {
                    if (selected.owner_only) {
                      const parts: string[] = [];
                      if (row.asr) {
                        parts.push(
                          `ASR：${recognitionStatus(row.asr.status)}（${row.asr.segment_count} 句）`,
                        );
                      }
                      if (row.summary_stage) {
                        parts.push(`总结：${recognitionStatus(row.summary_stage.status)}`);
                      }
                      if (row.vision_stage) {
                        const vFlags = [
                          row.vision_stage.repaired ? '已纠错' : '',
                          row.vision_stage.alarm_downgraded ? '告警降级' : '',
                        ].filter(Boolean);
                        parts.push(
                          `识图：${recognitionStatus(row.vision_stage.status)}${vFlags.length ? `（${vFlags.join('、')}）` : ''}`,
                        );
                      }
                      const err =
                        row.error?.msg ||
                        row.asr?.error?.msg ||
                        row.summary_stage?.error?.msg ||
                        row.vision_stage?.error?.msg;
                      if (err) parts.push(`错误：${err}`);
                      return parts.join('；') || '正文已按主绑隐私策略脱敏';
                    }
                    return (
                      row.result?.summary ||
                      row.error?.msg ||
                      row.vision_stage?.error?.msg ||
                      '暂无文字结果'
                    );
                  },
                },
              ]}
            />

            <Typography.Title level={5} style={{ marginTop: 16 }}>
              模型调用账本（recognition_call）
            </Typography.Title>
            <Table
              rowKey={(row, index) => `${row.item_id}-${row.stage}-${index}`}
              pagination={false}
              size="small"
              scroll={{ x: 640 }}
              dataSource={selected.calls || []}
              locale={{ emptyText: '暂无模型调用记录' }}
              columns={[
                { title: '子项', dataIndex: 'item_id' },
                {
                  title: '阶段',
                  render: (_, row) => STAGE_LABELS[row.stage] || row.stage,
                },
                {
                  title: '状态',
                  render: (_, row) => (
                    <Tag color={statusColor(row.status)}>{recognitionStatus(row.status)}</Tag>
                  ),
                },
                {
                  title: '模型',
                  render: (_, row) => row.usage?.model || '—',
                },
                {
                  title: '用量明细',
                  render: (_, row) => renderCallUsage(row.usage),
                },
                {
                  title: '开始 / 完成',
                  render: (_, row) =>
                    row.started_at
                      ? `${formatTime(row.started_at)} → ${row.finished_at ? formatTime(row.finished_at) : '进行中'}`
                      : '—',
                },
              ]}
            />

            <Collapse
              style={{ marginTop: 16 }}
              items={[
                {
                  key: 'raw',
                  label: '查看脱敏后的结构化元信息',
                  children: <pre className="profile-json">{JSON.stringify(selected, null, 2)}</pre>,
                },
              ]}
            />
          </>
        )}
      </Drawer>
    </>
  );
}
