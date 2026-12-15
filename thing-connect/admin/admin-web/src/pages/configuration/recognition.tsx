import {
  PlusOutlined,
  EditOutlined,
  StopOutlined,
  CheckCircleOutlined,
  SearchOutlined,
  ReloadOutlined,
  SaveOutlined,
  EyeOutlined,
  CloudUploadOutlined,
  LeftOutlined,
  RightOutlined,
  UndoOutlined,
} from '@ant-design/icons';
import { useRef, useState } from 'react';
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
type FormatSpec = { title: string; fields: FormatField[] };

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
    playback_enabled: boolean;
    download_audio_enabled: boolean;
    export_pdf_enabled: boolean;
    export_text_enabled: boolean;
  };
  retention?: { media_days: number; result_days: number };
  enabled: boolean;
};

type DeviceState = {
  policy: {
    enabled: boolean;
    allowed: boolean;
    monthly_limit: number;
    monthly_audio_seconds?: number;
    revision: number;
    schemes: { scheme_id: string; scheme_version: number }[];
  };
  schemes: Scheme[];
  usage: {
    used: number;
    month: string;
    audio_seconds?: number;
    input_tokens: number;
    output_tokens: number;
    unknown_calls: number;
    tts_characters: number;
    asr_calls?: number;
    summary_calls?: number;
  };
  capabilities?: {
    pipelines?: string[];
    audio_formats?: {
      codec: string;
      container: string;
      sample_rate_hz: number;
      channels: number;
    }[];
    updated_at?: string;
  };
};

type RecognitionItem = {
  item_id: string;
  scheme_id: string;
  name?: string;
  pipeline?: string;
  status: string;
  overall_status?: string;
  result?: { summary?: string; alarm?: boolean; labels?: string[] };
  error?: { code?: number; msg?: string };
  asr?: { status: string; segment_count: number; diarization: boolean; error?: { msg?: string } };
  summary_stage?: { status: string; reason?: string; error?: { msg?: string } };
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
    created_at?: string;
    results: RecognitionItem[];
  };
  calls: CallRow[];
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
  '请作为专业深度编辑，将这段录音逐字稿整理成类似“可视化深度简报”的结构化纪要。去除口语赘词与重复，严格忠于原意，绝不编造未提及的事实：',
  '1. headline（核心标题）：用 1 句 15～25 字的新闻式标题点明核心事件与动作。',
  '2. summary（事件导语）：用 2～3 句精炼概括背景、原因和应对动作，可用 **双星号** 标出 2～4 个最关键的事实短语。',
  '3. meta（关键信息）：提炼 2～5 个关键元信息维度（如“会议”“提案方”“问题来源”“涉及对象”等），录音中明确提及的才写。',
  '4. timeline（事件链条）：按事实发生或陈述的因果脉络梳理节点，stage 用简短阶段词（如“起因”“后果”“发现”“核实”“应对”），title 为 6～12 字节点标题，badge 为可选状态徽章（如“问题根源”“进行中”，无则留空 ""），detail 为精炼说明。',
  '5. flow（机制示意）：如果录音存在清晰因果链或流程（2～4 个环节），按顺序填入 node（环节短词）、sub（简短补充，无则留空）、arrow（指向下一环节的连接词，末节点留空）；若无明显因果流程则返回空数组 []。',
  '6. measures（核心方案与措施）：按陈述顺序提炼提出的具体方案、措施或待办；title 为措施标题，detail 写清出发点与具体做法（可用 **双星号** 标出核心短语），owner 写责任方或状态，未提及留空 ""。',
  '7. insight（要点提示）：用 2～3 句高一层提炼核心逻辑路径（如“止损 → 公开认错 → 长期承诺”），客观指出哪些是可立即执行的具体动作、哪些仍为方向性表述待明确。',
].join('\n');

const RICH_BRIEF_SCHEMA: FormatSpec = {
  title: 'AI 深度纪要',
  fields: [
    { key: 'headline', label: '核心标题', type: 'text', display: 'headline' },
    { key: 'summary', label: '事件导语', type: 'text', display: 'lead' },
    {
      key: 'meta',
      label: '关键信息',
      type: 'table',
      display: 'tags',
      columns: [
        { key: 'label', label: '维度' },
        { key: 'value', label: '内容' },
      ],
    },
    {
      key: 'timeline',
      label: '事件链条',
      type: 'table',
      display: 'timeline',
      columns: [
        { key: 'stage', label: '阶段' },
        { key: 'title', label: '节点' },
        { key: 'badge', label: '标签' },
        { key: 'detail', label: '说明' },
      ],
    },
    {
      key: 'flow',
      label: '机制示意',
      type: 'table',
      display: 'flow',
      columns: [
        { key: 'node', label: '环节' },
        { key: 'sub', label: '补充' },
        { key: 'arrow', label: '流向' },
      ],
    },
    {
      key: 'measures',
      label: '核心方案与措施',
      type: 'table',
      display: 'cards',
      columns: [
        { key: 'title', label: '措施' },
        { key: 'detail', label: '具体内容' },
        { key: 'owner', label: '责任方/状态' },
      ],
    },
    { key: 'insight', label: '要点提示', type: 'text', display: 'callout' },
  ],
};

const PIPELINE_META: Record<string, { label: string; color: string }> = {
  audio_direct: { label: '声音检测', color: 'blue' },
  audio_asr_llm: { label: 'AI 会议纪要', color: 'purple' },
  image_batch_llm: { label: 'AI 识图（预留）', color: 'cyan' },
};

const STAGE_LABELS: Record<string, string> = {
  analysis: '音频分析',
  tts: '语音合成',
  asr: '文件转写（ASR）',
  summary: '会议总结（LLM）',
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

const recognitionStatus = (value: string) =>
  STATUS_OPTIONS.find((item) => item.value === value)?.label || value || '未知状态';

const statusColor = (value: string) =>
  ({
    succeeded: 'success',
    partial_failed: 'warning',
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
  (effectivePipeline(s) === 'audio_asr_llm'
    ? { media_days: 30, result_days: 90 }
    : { media_days: 0, result_days: 0 });

const formatRetention = (s: Scheme) => {
  const ret = effectiveRetention(s);
  const media = ret.media_days === 0 ? '原声 0天即删' : `原声 ${ret.media_days}天`;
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

const buildTemplateScheme = (pipeline: 'audio_direct' | 'audio_asr_llm'): Scheme =>
  pipeline === 'audio_asr_llm'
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
          prompt: DEFAULT_MEETING_PROMPT,
          output_schema: DEFAULT_MEETING_SCHEMA,
          max_input_bytes: 65536,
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

const schemeToFormValues = (v: Scheme) => {
  const pipeline = effectivePipeline(v);
  const retention = effectiveRetention(v);
  const caps = v.capabilities || {
    playback_enabled: pipeline === 'audio_asr_llm',
    download_audio_enabled: pipeline === 'audio_asr_llm',
    export_pdf_enabled: pipeline === 'audio_asr_llm',
    export_text_enabled: pipeline === 'audio_asr_llm',
  };
  return {
    pipeline,
    name: v.name,
    description: v.description || '',
    owner_only: Boolean(v.owner_only),
    model: v.model || 'qwen3-omni-flash',
    prompt: v.prompt || '',
    outputs: v.output_mode === 'text_audio' ? ['text', 'audio'] : [v.output_mode || 'text'],
    voice: v.voice || 'Cherry',
    file_mib: Math.max(1, Math.round((v.limits?.max_file_bytes || 5 * MIB) / MIB)),
    seconds: v.limits?.max_audio_seconds || 15,
    meeting_max_mib: Math.max(1, Math.round((v.limits?.max_file_bytes || 24 * MIB) / MIB)),
    ogg_max_mib: Math.round((v.limits?.format_limits?.ogg ?? 8 * MIB) / MIB),
    wav_max_mib: Math.round((v.limits?.format_limits?.wav ?? 24 * MIB) / MIB),
    asr_model: v.asr?.model || 'qwen-audio-3.1-asr-flash-filetrans',
    diarization_enabled: v.asr?.diarization_enabled ?? true,
    summary_enabled: v.summary?.enabled ?? true,
    summary_model: v.summary?.model || 'qwen-plus',
    summary_prompt: v.summary?.prompt ?? DEFAULT_MEETING_PROMPT,
    summary_max_input_bytes: v.summary?.max_input_bytes ?? 65536,
    summary_schema_json: JSON.stringify(
      v.summary?.output_schema?.fields?.length ? v.summary.output_schema : DEFAULT_MEETING_SCHEMA,
      null,
      2,
    ),
    playback_enabled: caps.playback_enabled,
    download_audio_enabled: caps.download_audio_enabled,
    export_pdf_enabled: caps.export_pdf_enabled,
    export_text_enabled: caps.export_text_enabled,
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
  const [reprocessingId, setReprocessingId] = useState<number | null>(null);
  const recordRequest = useRef(0);

  const watchedPipeline = (Form.useWatch('pipeline', form) ||
    (edit ? effectivePipeline(edit) : 'audio_direct')) as Pipeline;
  const watchedOutputs = (Form.useWatch('outputs', form) || ['text', 'audio']) as string[];
  const watchedSummaryEnabled = Form.useWatch('summary_enabled', form) ?? true;

  const changeDevice = (value: string) => {
    deviceRequest.current++;
    setDevice(value);
    setState(undefined);
    setLoadedDevice('');
    setDeviceLoading(false);
  };

  const open = (s?: Scheme, template: 'audio_direct' | 'audio_asr_llm' = 'audio_direct') => {
    const v = s ? { ...s, pipeline: effectivePipeline(s) } : buildTemplateScheme(template);
    setEdit(v);
    form.setFieldsValue(schemeToFormValues(v));
  };

  const applyTemplate = (pipeline: 'audio_direct' | 'audio_asr_llm') => {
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
        action === 'save' ? '草稿已保存' : action === 'publish' ? '识别类型已发布' : '状态已更新',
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
          ? '统一识别类型（声音检测 / AI 会议纪要）、版本发布与模型/存储服务配置'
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
                  统一管理声音检测与 AI
                  会议纪要识别类型，支持草稿保存、不可变版本发布与留存策略配置；列表显示最近 200
                  个类型。
                </Typography.Paragraph>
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
                            编辑 / 发布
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
                  <Empty description="输入设备 ID 并查询，查看该设备的月次数、会议录音秒数用量与额度上限" />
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
                          key: 'tokens',
                          label: '分析/总结 Token（输入 / 输出）',
                          children: `${state.usage.input_tokens} / ${state.usage.output_tokens}`,
                        },
                        {
                          key: 'stages',
                          label: '阶段调用（ASR / 总结 / TTS字符）',
                          children: `ASR ${state.usage.asr_calls ?? 0} 次 · 总结 ${state.usage.summary_calls ?? 0} 次 · TTS ${state.usage.tts_characters} 字符`,
                        },
                        {
                          key: 'unknown',
                          label: '结果待确认调用',
                          children: `${state.usage.unknown_calls} 次`,
                        },
                        {
                          key: 'selection',
                          label: '用户开关与已选类型',
                          span: 3,
                          children: `${state.policy.enabled ? '已开启' : '已关闭'}；${state.schemes.map((s) => s.name).join(' → ') || '未选择'}`,
                        },
                        {
                          key: 'caps',
                          label: '设备协商能力',
                          span: 3,
                          children: state.capabilities?.pipelines?.length
                            ? `${state.capabilities.pipelines.map((p) => PIPELINE_META[p]?.label || p).join('、')}${
                                state.capabilities.audio_formats?.length
                                  ? `（${state.capabilities.audio_formats.map((f) => `${f.container}/${f.codec} ${f.sample_rate_hz}Hz ${f.channels}ch`).join('，')}）`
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
                        { value: 'image_batch_llm', label: 'AI 识图（预留）' },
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
                  服务端游标分页，每页 50 条。主绑隐私类型（如 AI
                  会议纪要）仅展示状态元信息与各阶段模型账本，不展示原声与正文内容。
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
                        return (
                          <>
                            <Tag color={statusColor(v.status)}>{recognitionStatus(v.status)}</Tag>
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
                          {can('recognition.write') && (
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
              message.error('结果留存天数非 0 时必须大于或等于原声留存天数');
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
              let parsedSchema: FormatSpec = DEFAULT_MEETING_SCHEMA;
              if (v.summary_enabled || String(v.summary_schema_json || '').trim()) {
                try {
                  parsedSchema = JSON.parse(String(v.summary_schema_json || '')) as FormatSpec;
                  if (
                    !parsedSchema ||
                    typeof parsedSchema.title !== 'string' ||
                    !Array.isArray(parsedSchema.fields) ||
                    parsedSchema.fields.length < 1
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
                  max_input_bytes: Number(v.summary_max_input_bytes || 65536),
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
                ]}
              />
            )}
          </Form.Item>

          <Form.Item name="name" label="名称" rules={[{ required: true, whitespace: true }]}>
            <Input maxLength={50} placeholder="例如：婴儿哭声检测 或 AI 会议纪要" />
          </Form.Item>
          <Form.Item name="description" label="用户可见说明">
            <Input maxLength={300} />
          </Form.Item>
          <Form.Item
            name="owner_only"
            label="仅主绑账号可见（owner_only）"
            valuePropName="checked"
            extra="开启后分享访客不可见该类型的记录与媒体，管理后台也不展示原声与正文。"
          >
            <Switch />
          </Form.Item>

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
                      label="逐字稿输入上限（字节，1024–131072）"
                      rules={[{ required: true }]}
                    >
                      <InputNumber min={1024} max={131072} style={{ width: 220 }} />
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
                    extra="支持 text、list、table，以及可选 display 视觉组件（headline/lead/tags/timeline/flow/cards/callout）；最多 12 个字段、不超过 8192 字节。"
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

          <Divider orientation="left">媒体与结果留存策略</Divider>
          <Space align="start" wrap>
            <Form.Item
              name="media_days"
              label="原声留存天数（0 = 终态即删）"
              extra={
                watchedPipeline === 'audio_direct'
                  ? '设为大于 0 前须先在「服务配置」启用私有 OSS。'
                  : '0 表示转写完成后即删原声，逐字稿与会议纪要不受影响。'
              }
              rules={[{ required: true }]}
            >
              <InputNumber min={0} max={3650} />
            </Form.Item>
            <Form.Item
              name="result_days"
              label="结果/逐字稿留存天数（0 = 长期保留）"
              extra="非 0 时须大于或等于原声留存天数。"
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
              保存草稿
            </Button>
            <Button
              icon={<CloudUploadOutlined />}
              disabled={!edit?.scheme_id || busy}
              onClick={async () => {
                if (!edit) return;
                try {
                  const reason = await form.validateFields(['reason']);
                  await mutate(edit, 'publish', reason.reason);
                } catch {
                  /* Form displays validation errors. */
                }
              }}
            >
              发布已保存草稿
            </Button>
          </Space>
          <Typography.Paragraph type="secondary" style={{ marginTop: 12 }}>
            发布会使用服务器已保存的草稿，生成不可变版本快照。模型 Key 与私有 OSS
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
          can('recognition.write') && (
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
                description="该记录属于主绑可见类型（owner_only），管理后台严格不展示原声播放/下载链接、逐字稿原文与会议纪要正文，仅保留任务元信息与模型调用账本供运维排障。"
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
                  label: '媒体与时长',
                  children: `${selected.media_type} × ${selected.media_count || 1} · ${formatBytes(selected.file_bytes)} · ${formatDuration(selected.duration_ms)}`,
                },
                {
                  key: 'created_at',
                  label: '受理时间',
                  children: selected.task.created_at ? formatTime(selected.task.created_at) : '—',
                },
              ]}
            />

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
                      const err =
                        row.error?.msg || row.asr?.error?.msg || row.summary_stage?.error?.msg;
                      if (err) parts.push(`错误：${err}`);
                      return parts.join('；') || '正文已按主绑隐私策略脱敏';
                    }
                    return row.result?.summary || row.error?.msg || '暂无文字结果';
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
