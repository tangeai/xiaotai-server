import { useEffect, useMemo, useRef, useState } from 'react';
import Taro from '@tarojs/taro';
import { Image, Text, View } from '@tarojs/components';
import { Notice } from '../../components/ui';
import { Button } from '../../platform/button';
import {
  alarmLevelLabel,
  formatBytes,
  parseAlarmInfo,
  triggerLabel,
  type MediaURLResult,
  type MediaView,
  type RecognitionItem,
  type RecognitionTask,
  type SchemeCapabilities,
} from '../../domain/recognition';
import { downloadRemoteImage } from '../../platform/recognition-export';
import { tr } from '../../platform/translate';
import { ApiError, errorText, request } from '../../services/api';
import { StructuredContent } from './summary';

export function ImageRecordView({
  recordPath,
  task,
  item,
  media,
  capabilities,
}: {
  recordPath: string;
  task: RecognitionTask;
  item?: RecognitionItem;
  media: MediaView[];
  capabilities: SchemeCapabilities;
}) {
  const images = useMemo(
    () =>
      media
        .filter(m => m.role === 'source' && m.media_type === 'image')
        .sort((a, b) => a.seq - b.seq),
    [media],
  );
  const canView = Boolean(capabilities.view_media_enabled);
  const canDownload = Boolean(capabilities.download_media_enabled);

  const [urls, setUrls] = useState<Record<number, string>>({});
  const [loadingUrls, setLoadingUrls] = useState(false);
  const [galleryError, setGalleryError] = useState('');
  const [downloadingId, setDownloadingId] = useState<number | null>(null);
  const [lightboxIndex, setLightboxIndex] = useState<number | null>(null);
  const alive = useRef(true);

  useEffect(() => {
    alive.current = true;
    return () => { alive.current = false; };
  }, []);

  useEffect(() => {
    setUrls({});
    setGalleryError('');
    setLightboxIndex(null);
    if (!canView) {
      setLoadingUrls(false);
      return;
    }
    const available = images.filter(m => m.available);
    if (!available.length) {
      setLoadingUrls(false);
      return;
    }
    let cancelled = false;
    setLoadingUrls(true);
    void Promise.allSettled(
      available.map(async m => {
        const res = await request<MediaURLResult>(`${recordPath}/media/${m.media_id}/url?disposition=inline`);
        return [m.media_id, res.url] as const;
      }),
    ).then(results => {
      if (cancelled || !alive.current) return;
      const next: Record<number, string> = {};
      let failed = 0;
      for (const r of results) {
        if (r.status === 'fulfilled') next[r.value[0]] = r.value[1];
        else failed++;
      }
      setUrls(next);
      if (failed > 0) setGalleryError(`有 ${failed} 张图片暂无法加载，请点击刷新重试`);
      setLoadingUrls(false);
    });
    return () => { cancelled = true; };
  }, [canView, images, recordPath]);

  const loadedEntries = useMemo(
    () => images.filter(m => Boolean(urls[m.media_id])).map(m => ({ media: m, url: urls[m.media_id] })),
    [images, urls],
  );

  function openPreview(mediaID: number) {
    const idx = loadedEntries.findIndex(e => e.media.media_id === mediaID);
    if (idx < 0) return;
    if (process.env.TARO_ENV === 'h5') {
      setLightboxIndex(idx);
      return;
    }
    void Taro.previewImage({
      current: loadedEntries[idx].url,
      urls: loadedEntries.map(e => e.url),
    });
  }

  async function handleDownload(m: MediaView) {
    if (downloadingId !== null) return;
    setDownloadingId(m.media_id);
    setGalleryError('');
    try {
      const signed = await request<MediaURLResult>(`${recordPath}/media/${m.media_id}/url?disposition=attachment`);
      if (!alive.current) return;
      await downloadRemoteImage(signed.url, signed.filename || `image-${task.public_id.slice(0, 8)}-${String(m.seq).padStart(2, '0')}.${m.container || 'jpg'}`);
      if (process.env.TARO_ENV === 'h5') {
        void Taro.showToast({ title: tr('已开始下载原图'), icon: 'none' });
      }
    } catch (e) {
      if (alive.current) setGalleryError(e instanceof ApiError ? errorText(e) : (e instanceof Error ? e.message : '下载原图失败，请稍后重试'));
    } finally {
      if (alive.current) setDownloadingId(null);
    }
  }

  const vision = item?.vision_stage;
  const result = item?.result;
  const alarm = parseAlarmInfo(result?.alarm);
  const showAlarmCard = Boolean(alarm && alarm.level && alarm.level !== 'none');
  const details = result?.details && Object.keys(result.details).length > 0 ? result.details : null;
  const hasAnyAvailable = images.some(m => m.available);
  const activeLightbox = lightboxIndex !== null ? loadedEntries[lightboxIndex] : undefined;

  return <>
    {/* Multi-image gallery card */}
    <View className='card'>
      <View className='row between' style={{ marginBottom: '10px' }}>
        <Text className='rec-heading'>{tr('上传图片')}（{images.length || task.media_count || 0} {tr('张')}）</Text>
        <Text className='rec-detail-meta'>{tr(triggerLabel(task.trigger))}</Text>
      </View>

      {task.question && (
        <View className='rec-vision-question'>
          <Text className='rec-vision-question-label'>{tr('提问')}</Text>
          <Text userSelect className='rec-vision-question-text'>{task.question}</Text>
        </View>
      )}

      {!canView ? (
        <Text className='muted'>{tr('当前识别类型未开启原图查看，不影响查阅分析结果')}</Text>
      ) : !hasAnyAvailable ? (
        <Text className='muted'>{tr('原图已按留存策略清理，不影响查阅分析结果')}</Text>
      ) : (
        <>
          {loadingUrls && <Text className='muted'>{tr('正在加载图片…')}</Text>}
          <View className='rec-gallery-grid'>
            {images.map(m => {
              const url = urls[m.media_id];
              return <View key={m.media_id} className='rec-gallery-cell'>
                {url ? (
                  <Button
                    className='rec-gallery-thumb-btn'
                    ariaLabel={`${tr('查看第')} ${m.seq} ${tr('张图片')}`}
                    onClick={() => openPreview(m.media_id)}
                  >
                    <Image className='rec-gallery-img' src={url} mode='aspectFill' lazyLoad />
                    <Text className='rec-gallery-badge'>#{m.seq}</Text>
                  </Button>
                ) : (
                  <View className='rec-gallery-placeholder'>
                    <Text className='muted'>{tr(m.available ? (loadingUrls ? '加载中…' : '暂不可用') : '已清理')}</Text>
                  </View>
                )}
                <View className='rec-gallery-meta'>
                  <Text className='rec-gallery-dims'>
                    {m.width && m.height ? `${m.width}×${m.height}` : m.container.toUpperCase()}
                    {m.file_bytes ? ` · ${formatBytes(m.file_bytes)}` : ''}
                  </Text>
                  {canDownload && m.available && (
                    <Button
                      className='rec-gallery-dl'
                      disabled={downloadingId !== null}
                      onClick={() => void handleDownload(m)}
                    >
                      <Text>{tr(downloadingId === m.media_id ? '…' : '原图')}</Text>
                    </Button>
                  )}
                </View>
              </View>;
            })}
          </View>
        </>
      )}
      <Notice error>{galleryError}</Notice>
    </View>

    {/* Alarm banner when info / warning / critical */}
    {showAlarmCard && alarm && (
      <View className={'card rec-alarm-card rec-alarm-' + alarm.level}>
        <View className='row between'>
          <View className='rec-badges' style={{ marginBottom: 0 }}>
            <Text className={'rec-alarm-level rec-alarm-level-' + alarm.level}>
              {tr(alarmLevelLabel(alarm.level))}
            </Text>
            {alarm.type && <Text className='rec-tag'>{alarm.type}</Text>}
            {vision?.alarm_downgraded && <Text className='rec-tag'>{tr('已由严重警告降级')}</Text>}
          </View>
          {typeof alarm.confidence === 'number' && (
            <Text className='rec-alarm-conf'>{tr('置信度')} {Math.round(alarm.confidence * 100)}%</Text>
          )}
        </View>
        {alarm.reason && (
          <View className='rec-alarm-reason'>
            <Text userSelect>{alarm.reason}</Text>
          </View>
        )}
      </View>
    )}

    {/* Result shell + scheme-specific structured details */}
    <View className='card'>
      <View className='row between' style={{ marginBottom: '10px' }}>
        <Text className='rec-heading'>{item?.name || tr('AI 识图结果')}</Text>
        {vision?.repaired && <Text className='rec-tag'>{tr('已自动纠错')}</Text>}
      </View>

      {result ? (
        <>
          <View className='rec-vision-summary'>
            <Text userSelect>{result.summary}</Text>
          </View>
          {result.speech_text && result.speech_text !== result.summary && (
            <View className='rec-vision-speech'>
              <Text className='rec-vision-speech-label'>{tr('设备播报')}</Text>
              <Text userSelect className='rec-vision-speech-text'>{result.speech_text}</Text>
            </View>
          )}
          {!!result.labels?.length && (
            <View className='rec-labels'>
              {result.labels.map(label => <Text key={label} className='rec-tag'>{label}</Text>)}
            </View>
          )}
          {vision?.status === 'fallback' && vision.fallback_text && (
            <View className='rec-vision-fallback'>
              <Text className='rec-vision-fallback-note'>{tr('输出格式未完全符合方案模板，以下为保留的模型文本：')}</Text>
              <Text userSelect className='rec-vision-fallback-body'>{vision.fallback_text}</Text>
            </View>
          )}
          {vision?.output_schema && details && (
            <View className='rec-vision-details'>
              <StructuredContent schema={vision.output_schema} result={details} copyLabel='复制结果' />
            </View>
          )}
        </>
      ) : (
        <Text className='muted'>
          {tr(vision?.status === 'failed'
            ? (vision.error?.msg || item?.error?.msg || '图片分析失败')
            : vision?.status === 'unknown' || task.status === 'unknown'
              ? '分析状态待确认，请稍后刷新查看'
              : task.status === 'cancelled'
                ? '识别任务已取消'
                : '图片分析中，请稍后点击右上角「刷新」')}
        </Text>
      )}
    </View>

    {/* H5 Lightbox Overlay */}
    {process.env.TARO_ENV === 'h5' && activeLightbox && lightboxIndex !== null && (
      <View className='rec-lightbox' onClick={() => setLightboxIndex(null)}>
        <View className='rec-lightbox-inner' onClick={e => e.stopPropagation()}>
          <View className='rec-lightbox-top'>
            <Text className='rec-lightbox-counter'>
              #{activeLightbox.media.seq}（{lightboxIndex + 1} / {loadedEntries.length}）
            </Text>
            <View className='row' style={{ gap: '8px' }}>
              {canDownload && activeLightbox.media.available && (
                <Button
                  className='rec-lightbox-btn'
                  disabled={downloadingId !== null}
                  onClick={() => void handleDownload(activeLightbox.media)}
                >
                  <Text>{tr('下载原图')}</Text>
                </Button>
              )}
              <Button className='rec-lightbox-btn' onClick={() => setLightboxIndex(null)}>
                <Text>{tr('关闭')}</Text>
              </Button>
            </View>
          </View>
          <Image className='rec-lightbox-img' src={activeLightbox.url} mode='aspectFit' />
          {loadedEntries.length > 1 && (
            <View className='rec-lightbox-nav'>
              <Button
                className='rec-lightbox-btn'
                disabled={lightboxIndex <= 0}
                onClick={() => setLightboxIndex(Math.max(0, lightboxIndex - 1))}
              >
                <Text>{tr('上一张')}</Text>
              </Button>
              <Button
                className='rec-lightbox-btn'
                disabled={lightboxIndex >= loadedEntries.length - 1}
                onClick={() => setLightboxIndex(Math.min(loadedEntries.length - 1, lightboxIndex + 1))}
              >
                <Text>{tr('下一张')}</Text>
              </Button>
            </View>
          )}
        </View>
      </View>
    )}
  </>;
}
