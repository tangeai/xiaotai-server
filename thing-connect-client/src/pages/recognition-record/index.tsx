import { useEffect, useRef, useState } from 'react';
import Taro, { useLoad } from '@tarojs/taro';
import { Slider, Text, View } from '@tarojs/components';
import { Action, AIGeneratedNotice, Notice } from '../../components/ui';
import { Button } from '../../platform/button';
import {
  BackAction,
  PipelineTag,
  RecognitionStatusBadge,
} from '../../components/recognition-ui';
import {
  effectivePipeline,
  formatBytes,
  formatClock,
  formatTimestamp,
  type MediaURLResult,
  type MediaView,
  type RecordDetail,
  type RecognitionItem,
} from '../../domain/recognition';
import { useRecognitionAudio } from '../../hooks/recognition-audio';
import { downloadRemoteAudio, saveExportFile } from '../../platform/recognition-export';
import { tr, usePageLanguage } from '../../platform/translate';
import { ApiError, errorText, request, requestBinary } from '../../services/api';
import { SummaryPanel } from './summary';
import { TranscriptPanel } from './transcript';
import { ImageRecordView } from './vision';

function TTSSpeechPlayer({ recordPath, media }: { recordPath: string; media: MediaView }) {
  const audio = useRecognitionAudio(`${recordPath}/media/${media.media_id}/url?disposition=inline`, media.expires_at);
  return <View style={{ marginTop: 12 }}>
    <View className='row'>
      <Action secondary disabled={audio.loading || audio.expired} onClick={() => void audio.play()}>
        {tr(audio.loading ? '加载中…' : audio.playing ? '暂停播报' : '试听语音播报')}
      </Action>
      {media.duration_ms ? <Text className='rec-player-time'>{formatClock(audio.position)} / {formatClock(media.duration_ms)}</Text> : null}
    </View>
    <Notice error>{audio.error}</Notice>
  </View>;
}

function DirectResultsView({
  recordPath,
  items,
  media,
}: {
  recordPath: string;
  items: RecognitionItem[];
  media: MediaView[];
}) {
  return <View className='card'>
    <Text className='rec-heading'>{tr('识别分析结果')}</Text>
    {!items.length && <Text className='muted'>{tr('暂无识别结果')}</Text>}
    {items.map(item => {
      const ttsMedia = media.find(m => m.role === 'tts_audio' && m.item_id === item.item_id && m.available);
      return <View key={item.item_id} className='rec-item-card'>
        <View className='row between'>
          <Text className='rec-heading'>{item.name || item.scheme_id}</Text>
          <RecognitionStatusBadge value={item.overall_status || item.status} />
        </View>
        {item.result?.alarm && <View className='rec-labels'><Text className='rec-tag rec-tag-alarm'>{tr('异常告警')}</Text></View>}
        {!!item.result?.labels?.length && <View className='rec-labels'>
          {item.result.labels.map(label => <Text key={label} className='rec-tag'>{label}</Text>)}
        </View>}
        <View className='rec-copy'>
          <Text userSelect>{item.result?.summary || item.error?.msg || tr('暂无文字摘要')}</Text>
        </View>
        {ttsMedia && <TTSSpeechPlayer recordPath={recordPath} media={ttsMedia} />}
      </View>;
    })}
  </View>;
}

function RecordContent({ detail, recordPath }: { detail: RecordDetail; recordPath: string }) {
  const { task, media, capabilities } = detail;
  const pipeline = effectivePipeline(task.pipeline);
  const firstItem = task.results?.[0];
  const asrReady = firstItem?.asr?.status === 'succeeded';
  const summaryReady = firstItem?.summary_stage?.status === 'succeeded';

  const [tab, setTab] = useState<'summary' | 'transcript'>(summaryReady ? 'summary' : 'transcript');
  const [exporting, setExporting] = useState<string>('');
  const [exportError, setExportError] = useState('');
  const alive = useRef(true);
  useEffect(() => () => { alive.current = false; }, []);

  const sourceAudio = media.find(m => m.role === 'source' && m.media_type === 'audio');
  const sourceInlinePath = sourceAudio && sourceAudio.available
    ? `${recordPath}/media/${sourceAudio.media_id}/url?disposition=inline`
    : '';
  const audio = useRecognitionAudio(sourceInlinePath, sourceAudio?.expires_at);

  const canPlaySource = Boolean(sourceAudio && sourceAudio.available && capabilities.playback_enabled && !audio.expired);
  const canDownloadAudio = Boolean(sourceAudio && sourceAudio.available && capabilities.download_audio_enabled && !audio.expired);
  const canExportPDF = Boolean(pipeline === 'audio_asr_llm' && capabilities.export_pdf_enabled && asrReady);
  const totalDurationMs = task.duration_ms || sourceAudio?.duration_ms || 0;

  async function handleExport(format: 'pdf' | 'md' | 'txt') {
    if (exporting) return;
    setExporting(format);
    setExportError('');
    try {
      const data = await requestBinary(`${recordPath}/export?format=${format}`, format === 'pdf' ? 'pdf' : 'text');
      if (!alive.current) return;
      const ext = format;
      const mime = format === 'pdf' ? 'application/pdf' : format === 'md' ? 'text/markdown;charset=utf-8' : 'text/plain;charset=utf-8';
      await saveExportFile(data, `meeting-${task.public_id.slice(0, 8)}.${ext}`, mime, format);
    } catch (e) {
      if (alive.current) setExportError(e instanceof ApiError ? errorText(e) : '导出失败，请稍后重试');
    } finally {
      if (alive.current) setExporting('');
    }
  }

  async function handleDownloadAudio() {
    if (!sourceAudio || exporting) return;
    setExporting('audio');
    setExportError('');
    try {
      const signed = await request<MediaURLResult>(`${recordPath}/media/${sourceAudio.media_id}/url?disposition=attachment`);
      if (!alive.current) return;
      await downloadRemoteAudio(signed.url, signed.filename || `audio-${task.public_id.slice(0, 8)}.${sourceAudio.container || 'ogg'}`);
      if (process.env.TARO_ENV === 'h5') {
        void Taro.showToast({ title: tr('已开始下载原声'), icon: 'none' });
      }
    } catch (e) {
      if (alive.current) setExportError(e instanceof ApiError ? errorText(e) : (e instanceof Error ? e.message : '下载原声失败，请稍后重试'));
    } finally {
      if (alive.current) setExporting('');
    }
  }

  return <>
    <View className='card rec-detail-header'>
      <View className='row between'>
        <View className='rec-badges'>
          <PipelineTag pipeline={pipeline} />
          <Text className='rec-detail-time'>{formatTimestamp(task.created_at)}</Text>
        </View>
        <RecognitionStatusBadge value={task.status} />
      </View>
      <Text className='rec-detail-meta'>
        {[
          task.device_id,
          pipeline === 'image_batch_llm'
            ? (task.media_count ? `${task.media_count} 张图片` : '')
            : (totalDurationMs > 0 ? formatClock(totalDurationMs) : ''),
          task.file_bytes ? formatBytes(task.file_bytes) : '',
        ].filter(Boolean).join(' · ')}
      </Text>

      {/* Compact Source Audio Player */}
      {sourceAudio && <View className='rec-player rec-player-compact'>
        {canPlaySource ? <View className='rec-player-inline'>
          <Button
            className='rec-play-circle'
            ariaLabel={tr(audio.playing ? '暂停' : '播放')}
            disabled={audio.loading}
            onClick={() => void audio.play()}
          >
            <Text className='rec-play-glyph'>{audio.loading ? '…' : audio.playing ? '❚❚' : '▶'}</Text>
          </Button>
          {totalDurationMs > 0 && (
            <View className='rec-player-slider'>
              <Slider
                min={0}
                max={totalDurationMs}
                step={500}
                value={Math.min(audio.position, totalDurationMs)}
                activeColor='#07c160'
                blockSize={16}
                onChange={e => audio.seek(Number(e.detail.value))}
              />
            </View>
          )}
          <Text className='rec-player-time'>
            {formatClock(audio.position)}/{formatClock(totalDurationMs)}
          </Text>
        </View> : <Text className='muted'>
          {tr(!sourceAudio.available || audio.expired
            ? '原声已按留存策略清理，不影响查阅文字与导出文档'
            : '当前识别类型未开启原声回放')}
        </Text>}
        <Notice error>{audio.error}</Notice>
      </View>}

      {/* Minimal Icon Export Bar (PDF + Audio only) */}
      {(canExportPDF || canDownloadAudio) && <View className='rec-export-chips'>
        {canExportPDF && (
          <Button
            className='rec-icon-chip'
            ariaLabel={tr('下载会议纪要 PDF')}
            disabled={!!exporting}
            onClick={() => void handleExport('pdf')}
          >
            <Text className='rec-chip-icon'>⬇</Text>
            <Text>{exporting === 'pdf' ? tr('导出中…') : 'PDF'}</Text>
          </Button>
        )}
        {canDownloadAudio && (
          <Button
            className='rec-icon-chip'
            ariaLabel={tr('下载原始录音')}
            disabled={!!exporting}
            onClick={() => void handleDownloadAudio()}
          >
            <Text className='rec-chip-icon'>♫</Text>
            <Text>{tr(exporting === 'audio' ? '准备中…' : '原声')}</Text>
          </Button>
        )}
      </View>}
      <Notice error>{exportError}</Notice>
    </View>

    <AIGeneratedNotice text='以下识别、转写与总结内容由人工智能（AI）生成，仅供参考' />
    {pipeline === 'audio_asr_llm' ? (
      <View className='card'>
        <View className='rec-seg-tabs'>
          <Button className={tab === 'summary' ? 'rec-seg-tab rec-seg-tab-active' : 'rec-seg-tab'} onClick={() => setTab('summary')}>
            <Text>{tr('总结文字稿')}</Text>
          </Button>
          <Button className={tab === 'transcript' ? 'rec-seg-tab rec-seg-tab-active' : 'rec-seg-tab'} onClick={() => setTab('transcript')}>
            <Text>{tr('原始文字')}</Text>
          </Button>
        </View>
        {tab === 'summary' && <SummaryPanel stage={firstItem?.summary_stage} />}
        <View style={{ display: tab === 'transcript' ? 'block' : 'none' }}>
          {asrReady
            ? <TranscriptPanel recordPath={recordPath} seek={canPlaySource ? ms => void audio.play(ms) : undefined} position={audio.position} />
            : <Text className='muted'>
              {tr(firstItem?.asr?.status === 'failed'
                ? (firstItem.asr.error?.msg || '语音转写失败')
                : task.status === 'unknown' ? '任务状态待确认' : '语音转写尚未完成，请稍后刷新')}
            </Text>}
        </View>
      </View>
    ) : pipeline === 'image_batch_llm' ? (
      <ImageRecordView
        recordPath={recordPath}
        task={task}
        item={firstItem}
        media={media}
        capabilities={capabilities}
      />
    ) : (
      <DirectResultsView recordPath={recordPath} items={task.results || []} media={media} />
    )}
  </>;
}

export default function RecognitionRecord() {
  usePageLanguage();
  const recordPath = useRef(''), generation = useRef(0);
  const [detail, setDetail] = useState<RecordDetail>();
  const [busy, setBusy] = useState(true);
  const [error, setError] = useState('');

  useEffect(() => () => { generation.current++; }, []);

  useLoad(options => {
    const id = options.id || '';
    if (!id) {
      setBusy(false);
      setError('请选择识别记录');
      return;
    }
    recordPath.current = '/v1/recognition/records/' + encodeURIComponent(id);
    void load();
  });

  async function load() {
    const current = ++generation.current;
    setBusy(true);
    setError('');
    try {
      const res = await request<RecordDetail>(recordPath.current);
      if (generation.current !== current) return;
      setDetail(res);
    } catch (e) {
      if (generation.current === current) setError(errorText(e));
    } finally {
      if (generation.current === current) setBusy(false);
    }
  }

  return <View className='page content-page rec-page'>
    <View className='row between rec-detail-topbar'>
      {process.env.TARO_ENV === 'h5' && <Text className='title'>{tr(detail?.task.pipeline === 'audio_asr_llm' ? 'AI 会议纪要' : detail?.task.pipeline === 'image_batch_llm' ? 'AI 识图详情' : 'AI 识别详情')}</Text>}
      <View className='row rec-detail-topbar-actions'>
        {!!recordPath.current && <Action disabled={busy} onClick={() => void load()}>{tr(error ? '重试' : '刷新')}</Action>}
        <BackAction fallback={'/pages/recognition-records/index' + (detail?.task.device_id ? '?device_id=' + encodeURIComponent(detail.task.device_id) : '')} />
      </View>
    </View>
    <Notice error>{error}</Notice>
    {busy && !detail ? <Notice>{tr('加载中…')}</Notice> : detail && <RecordContent detail={detail} recordPath={recordPath.current} />}
  </View>;
}
