import { useEffect, useRef, useState } from 'react';
import Taro, { useLoad } from '@tarojs/taro';
import { Text, View } from '@tarojs/components';
import { Action, AIGeneratedNotice, Notice } from '../../components/ui';
import {
  BackAction,
  PIPELINE_NAMES,
  PipelineTag,
  RecognitionStatusBadge,
  STATUS_NAMES,
} from '../../components/recognition-ui';
import {
  alarmLevelLabel,
  DURATION_FILTER_OPTIONS,
  effectivePipeline,
  formatBytes,
  formatClock,
  formatTimestamp,
  INITIAL_RECORD_FILTERS,
  isAlarmActive,
  parseAlarmInfo,
  RECORD_STATUSES,
  recordsPath,
  type Pipeline,
  type RecordBatch,
  type RecordFilters,
  type RecognitionTask,
} from '../../domain/recognition';
import type { Device } from '../../domain/devices';
import { shareApi, type SharedDevice } from '../../domain/device-sharing';
import { Button } from '../../platform/button';
import { RecognitionFilterInput } from '../../platform/recognition-input';
import { tr, usePageLanguage } from '../../platform/translate';
import { readDevices } from '../../services/device-directory';
import { errorText, request } from '../../services/api';

const PIPELINE_TABS: Array<{ value: '' | Pipeline; label: string }> = [
  { value: '', label: '全部' },
  { value: 'audio_asr_llm', label: PIPELINE_NAMES.audio_asr_llm },
  { value: 'image_batch_llm', label: PIPELINE_NAMES.image_batch_llm },
  { value: 'audio_direct', label: PIPELINE_NAMES.audio_direct },
];
const STATUS_OPTIONS = ['', ...RECORD_STATUSES] as const;

function recordPreview(task: RecognitionTask): string {
  const summaries = (task.results || [])
    .map(item => item.result?.summary?.trim())
    .filter((s): s is string => Boolean(s));
  return summaries.join('；').replace(/\*\*/g, '');
}

function activeAdvancedCount(f: RecordFilters): number {
  let count = 0;
  if (f.device) count++;
  if (f.status) count++;
  if (f.duration > 0) count++;
  if (f.start) count++;
  if (f.end) count++;
  return count;
}

export default function RecognitionRecords() {
  usePageLanguage();
  const originDevice = useRef(''), generation = useRef(0);
  const [devices, setDevices] = useState<Device[]>([]);
  const [filters, setFilters] = useState<RecordFilters>(INITIAL_RECORD_FILTERS);
  const [showFilters, setShowFilters] = useState(false);
  const [items, setItems] = useState<RecognitionTask[]>([]);
  const [cursor, setCursor] = useState<number | null>(null);
  const [busy, setBusy] = useState(true);
  const [error, setError] = useState('');

  useEffect(() => () => { generation.current++; }, []);

  useLoad(options => {
    const dev = options.device_id || '';
    originDevice.current = dev;
    const initial: RecordFilters = { ...INITIAL_RECORD_FILTERS, device: dev };
    setFilters(initial);
    void load(initial);
  });

  async function load(next: RecordFilters, after?: number) {
    const current = ++generation.current;
    if (after == null) {
      setFilters(next);
      setItems([]);
      setCursor(null);
    }
    setError('');
    setBusy(true);
    try {
      if (next.start && next.end && next.start > next.end) {
        setError('结束日期不能早于开始日期');
        return;
      }
      const [owned, shared, batch] = await Promise.all([
        readDevices(),
        request<SharedDevice[]>(shareApi).catch(() => [] as SharedDevice[]),
        request<RecordBatch<RecognitionTask>>(recordsPath(next, after)),
      ]);
      if (current !== generation.current) return;
      const merged = new Map<string, Device>();
      for (const d of owned) merged.set(d.device_id, d);
      for (const d of shared) {
        if (!merged.has(d.device_id)) merged.set(d.device_id, d);
      }
      setDevices(Array.from(merged.values()));
      setItems(previous => {
        const rows = new Map((after == null ? [] : previous).map(row => [row.public_id || row.request_id, row]));
        for (const row of batch.items || []) rows.set(row.public_id || row.request_id, row);
        return Array.from(rows.values());
      });
      setCursor(batch.next_cursor ?? null);
    } catch (e) {
      if (current === generation.current) setError(errorText(e));
    } finally {
      if (current === generation.current) setBusy(false);
    }
  }

  const names = new Map(devices.map(d => [d.device_id, d.device_name || d.device_id]));
  if (filters.device && !names.has(filters.device)) names.set(filters.device, filters.device);
  const deviceIds = ['', ...names.keys()];
  const advCount = activeAdvancedCount(filters);

  function update(changes: Partial<RecordFilters>) {
    const next: RecordFilters = { ...filters, ...changes };
    if (next.pipeline !== 'audio_asr_llm') next.duration = 0;
    void load(next);
  }

  return <View className='page content-page rec-page'>
    {process.env.TARO_ENV === 'h5' && <View className='row between'>
      <Text className='title'>{tr('AI 识别记录')}</Text>
      <BackAction fallback={originDevice.current ? '/pages/recognition/index?device_id=' + encodeURIComponent(originDevice.current) : '/pages/devices/index'} />
    </View>}

    {/* Compact pipeline pills + collapsible filter toggle + refresh */}
    <View className='rec-topbar'>
      <View className='rec-pills'>
        {PIPELINE_TABS.map(tab => {
          const active = filters.pipeline === tab.value;
          return <Button
            key={tab.value || 'all'}
            className={active ? 'rec-pill rec-pill-active' : 'rec-pill'}
            onClick={() => update({ pipeline: tab.value })}
          >
            <Text>{tr(tab.label)}</Text>
          </Button>;
        })}
      </View>
      <View className='rec-topbar-tools'>
        <Button
          className={showFilters || advCount > 0 ? 'rec-tool-btn rec-tool-btn-active' : 'rec-tool-btn'}
          onClick={() => setShowFilters(v => !v)}
        >
          <Text>{tr('筛选')}{advCount > 0 ? ` (${advCount})` : ''}</Text>
        </Button>
        <Button className='rec-tool-btn' disabled={busy} onClick={() => void load(filters)}>
          <Text>{tr('刷新')}</Text>
        </Button>
      </View>
    </View>

    {/* Collapsible advanced filter drawer */}
    {showFilters && <View className='card rec-filter-panel'>
      <View className='rec-filters'>
        <RecognitionFilterInput
          label={tr('设备')}
          options={[tr('全部设备'), ...Array.from(names.values())]}
          value={String(Math.max(0, deviceIds.indexOf(filters.device)))}
          change={v => update({ device: deviceIds[Number(v)] || '' })}
        />
        <RecognitionFilterInput
          label={tr('状态')}
          options={[tr('全部状态'), ...RECORD_STATUSES.map(s => tr(STATUS_NAMES[s]))]}
          value={String(Math.max(0, STATUS_OPTIONS.indexOf(filters.status)))}
          change={v => update({ status: STATUS_OPTIONS[Number(v)] || '' })}
        />
        {filters.pipeline === 'audio_asr_llm' && (
          <RecognitionFilterInput
            label={tr('录音时长')}
            options={DURATION_FILTER_OPTIONS.map(tr)}
            value={String(filters.duration)}
            change={v => update({ duration: Number(v) })}
          />
        )}
        <RecognitionFilterInput
          label={tr('开始日期')}
          value={filters.start}
          change={start => update({ start })}
        />
        <RecognitionFilterInput
          label={tr('结束日期')}
          value={filters.end}
          change={end => update({ end })}
        />
      </View>
      <View className='row rec-actions'>
        <Action onClick={() => void load({ ...INITIAL_RECORD_FILTERS, pipeline: filters.pipeline })}>{tr('清空筛选')}</Action>
        <Action primary onClick={() => setShowFilters(false)}>{tr('收起')}</Action>
      </View>
    </View>}

    <AIGeneratedNotice text='以下识别摘要与分析结果由人工智能（AI）生成，仅供参考' />

    {!!items.length && <View className='rec-card-list'>
      {items.map(item => {
        const pipeline = effectivePipeline(item.pipeline);
        const deviceName = names.get(item.device_id) || item.device_id;
        const preview = recordPreview(item);
        const firstAlarm = parseAlarmInfo(item.results?.[0]?.result?.alarm);
        const hasAlarm = (item.results || []).some(r => isAlarmActive(r.result?.alarm));
        const schemeNames = (item.results || []).map(r => r.name || r.scheme_id).filter(Boolean).join('、');
        const headline = preview || schemeNames || tr(PIPELINE_NAMES[pipeline]);
        const metaParts = [
          deviceName,
          pipeline === 'image_batch_llm'
            ? [item.media_count ? `${item.media_count} 张图片` : '', formatBytes(item.file_bytes)].filter(Boolean).join(' · ')
            : (item.duration_ms ? formatClock(item.duration_ms) : ''),
          formatTimestamp(item.created_at),
        ].filter(Boolean);
        return <Button
          key={item.public_id || item.request_id}
          className='rec-record-card'
          onClick={() => void Taro.navigateTo({ url: '/pages/recognition-record/index?id=' + encodeURIComponent(item.public_id) })}
        >
          <View className='rec-record-head'>
            <View className='rec-badges'>
              <PipelineTag pipeline={pipeline} />
              {pipeline === 'audio_direct' && hasAlarm && <Text className='rec-tag rec-tag-alarm'>{tr('异常告警')}</Text>}
              {pipeline === 'image_batch_llm' && <Text className='rec-tag rec-tag-image'>{item.media_count || 1} {tr('张图片')}</Text>}
              {pipeline === 'image_batch_llm' && hasAlarm && (
                <Text className={firstAlarm?.level === 'critical' ? 'rec-tag rec-tag-alarm-critical' : 'rec-tag rec-tag-alarm'}>
                  {tr(alarmLevelLabel(firstAlarm?.level))}{firstAlarm?.type ? `·${firstAlarm.type}` : ''}
                </Text>
              )}
            </View>
            <RecognitionStatusBadge value={item.status} />
          </View>
          <View className='rec-record-title'>
            <Text>{headline}</Text>
          </View>
          <View className='rec-record-foot'>
            <Text className='rec-record-meta'>{metaParts.join(' · ')}</Text>
            <Text className='rec-record-chevron'>›</Text>
          </View>
        </Button>;
      })}
    </View>}

    {busy ? <Notice>{tr('加载中…')}</Notice>
      : error ? <View><Notice error>{error}</Notice>
        <Action onClick={() => void load(filters, cursor ?? undefined)}>{tr('重试')}</Action></View>
        : cursor != null ? <Action secondary onClick={() => void load(filters, cursor)}>{tr('加载更多')}</Action>
          : <View className='rec-list-end'><Text className='muted'>{items.length ? tr('没有更多识别记录') : tr('暂无符合条件的识别记录')}</Text></View>}
  </View>;
}
