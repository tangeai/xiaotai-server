import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import Taro from '@tarojs/taro';
import { Image, Text, View } from '@tarojs/components';
import { Notice } from '../../components/ui';
import { Button } from '../../platform/button';
import {
  alarmLevelLabel,
  formatBytes,
  isSignedURLExpiring,
  mediaListKey,
  parseAlarmInfo,
  runWithConcurrency,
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

type SignedMediaEntry = {
  url: string;
  expiresAt?: string;
  gen?: number;
};

const MEDIA_FETCH_CONCURRENCY = 4;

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
  const imagesKey = useMemo(() => mediaListKey(images), [images]);
  const imagesRef = useRef(images);
  imagesRef.current = images;

  const canView = Boolean(capabilities.view_media_enabled);
  const canDownload = Boolean(capabilities.download_media_enabled);

  const [entries, setEntries] = useState<Record<number, SignedMediaEntry>>({});
  const [loadingUrls, setLoadingUrls] = useState(false);
  const [galleryError, setGalleryError] = useState('');
  const [downloadingId, setDownloadingId] = useState<number | null>(null);
  const [lightboxIndex, setLightboxIndex] = useState<number | null>(null);
  const [reloadTick, setReloadTick] = useState(0);

  const alive = useRef(true);
  const inFlightRefresh = useRef<Record<number, Promise<SignedMediaEntry | null> | undefined>>({});
  const autoRetried = useRef<Record<number, boolean>>({});
  const lightboxRef = useRef<HTMLElement | null>(null);
  const previousFocusRef = useRef<HTMLElement | null>(null);

  useEffect(() => {
    alive.current = true;
    return () => { alive.current = false; };
  }, []);

  useEffect(() => {
    setEntries({});
    setGalleryError('');
    setLightboxIndex(null);
    inFlightRefresh.current = {};
    autoRetried.current = {};
    if (!canView) {
      setLoadingUrls(false);
      return;
    }
    const available = imagesRef.current.filter(m => m.available);
    if (!available.length) {
      setLoadingUrls(false);
      return;
    }
    let cancelled = false;
    setLoadingUrls(true);
    void runWithConcurrency(available, MEDIA_FETCH_CONCURRENCY, async m => {
      const res = await request<MediaURLResult>(`${recordPath}/media/${m.media_id}/url?disposition=inline`);
      return [m.media_id, { url: res.url, expiresAt: res.expires_at }] as const;
    }).then(results => {
      if (cancelled || !alive.current) return;
      const next: Record<number, SignedMediaEntry> = {};
      let failed = 0;
      for (const r of results) {
        if (r.status === 'fulfilled') next[r.value[0]] = r.value[1];
        else failed++;
      }
      setEntries(next);
      if (failed > 0) setGalleryError(tr('图片链接暂无法加载，请点击重新加载'));
      setLoadingUrls(false);
    });
    return () => { cancelled = true; };
  }, [canView, imagesKey, recordPath, reloadTick]);

  const refreshMediaURL = useCallback(async (mediaID: number): Promise<SignedMediaEntry | null> => {
    const existing = inFlightRefresh.current[mediaID];
    if (existing) return existing;
    const req = request<MediaURLResult>(`${recordPath}/media/${mediaID}/url?disposition=inline`)
      .then(res => {
        const entry: SignedMediaEntry = { url: res.url, expiresAt: res.expires_at };
        if (alive.current) {
          setEntries(prev => ({
            ...prev,
            [mediaID]: { ...entry, gen: (prev[mediaID]?.gen ?? 0) + 1 },
          }));
        }
        return entry;
      })
      .catch(() => null)
      .finally(() => {
        delete inFlightRefresh.current[mediaID];
      });
    inFlightRefresh.current[mediaID] = req;
    return req;
  }, [recordPath]);

  const handleImageError = useCallback(async (mediaID: number) => {
    if (!canView || !alive.current) return;
    if (autoRetried.current[mediaID]) {
      setGalleryError(tr('图片链接已过期或加载失败，请点击重新加载'));
      return;
    }
    autoRetried.current[mediaID] = true;
    const refreshed = await refreshMediaURL(mediaID);
    if (!refreshed && alive.current) {
      setGalleryError(tr('图片链接已过期或加载失败，请点击重新加载'));
    } else if (alive.current) {
      setGalleryError('');
    }
  }, [canView, refreshMediaURL]);

  const loadedEntries = useMemo(
    () => images.filter(m => Boolean(entries[m.media_id]?.url)).map(m => ({
      media: m,
      url: entries[m.media_id].url,
      expiresAt: entries[m.media_id].expiresAt,
    })),
    [images, entries],
  );

  const ensureFreshBeforeView = useCallback(async (targets: { media: MediaView; url: string; expiresAt?: string }[]) => {
    const expired = targets.filter(t => isSignedURLExpiring(t.expiresAt));
    if (!expired.length) return targets.map(t => t.url);
    const results = await runWithConcurrency(expired, MEDIA_FETCH_CONCURRENCY, async t => {
      const fresh = await refreshMediaURL(t.media.media_id);
      return [t.media.media_id, fresh?.url || t.url] as const;
    });
    const map: Record<number, string> = {};
    for (const r of results) {
      if (r.status === 'fulfilled') map[r.value[0]] = r.value[1];
    }
    return targets.map(t => map[t.media.media_id] || t.url);
  }, [refreshMediaURL]);

  async function openPreview(mediaID: number) {
    const idx = loadedEntries.findIndex(e => e.media.media_id === mediaID);
    if (idx < 0) return;
    if (process.env.TARO_ENV === 'h5') {
      if (typeof document !== 'undefined' && document.activeElement instanceof HTMLElement) {
        previousFocusRef.current = document.activeElement;
      }
      if (isSignedURLExpiring(loadedEntries[idx].expiresAt)) {
        void refreshMediaURL(mediaID);
      }
      setLightboxIndex(idx);
      return;
    }
    const freshUrls = await ensureFreshBeforeView(loadedEntries);
    if (!alive.current) return;
    void Taro.previewImage({
      current: freshUrls[idx] || loadedEntries[idx].url,
      urls: freshUrls,
    });
  }

  const closeLightbox = useCallback(() => {
    setLightboxIndex(null);
    if (process.env.TARO_ENV === 'h5') {
      const prev = previousFocusRef.current;
      previousFocusRef.current = null;
      if (prev && typeof prev.focus === 'function') {
        setTimeout(() => prev.focus(), 0);
      }
    }
  }, []);

  const stepLightbox = useCallback((delta: number) => {
    setLightboxIndex(curr => {
      if (curr === null) return null;
      const next = Math.max(0, Math.min(loadedEntries.length - 1, curr + delta));
      const target = loadedEntries[next];
      if (target && isSignedURLExpiring(target.expiresAt)) {
        void refreshMediaURL(target.media.media_id);
      }
      return next;
    });
  }, [loadedEntries, refreshMediaURL]);

  // I7: H5 lightbox keyboard shortcuts (Esc/ArrowLeft/ArrowRight), focus trap/restore, and body scroll lock.
  useEffect(() => {
    if (process.env.TARO_ENV !== 'h5' || lightboxIndex === null || typeof document === 'undefined') {
      return;
    }
    const prevOverflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';

    const dialog = lightboxRef.current;
    const activeSeq = loadedEntries[lightboxIndex]?.media.seq;
    const syncLightboxImgAlt = () => {
      if (!dialog || !activeSeq) return;
      const lbImg = dialog.querySelector('img');
      if (lbImg) {
        lbImg.setAttribute('alt', `${tr('图片大图预览')} #${activeSeq}`);
      }
    };
    if (dialog) {
      dialog.setAttribute('role', 'dialog');
      dialog.setAttribute('aria-modal', 'true');
      dialog.setAttribute('aria-label', tr('图片大图预览'));
      syncLightboxImgAlt();
      const closeBtn = dialog.querySelector('[data-lightbox-close="true"]') as HTMLElement | null;
      if (closeBtn && typeof closeBtn.focus === 'function') {
        closeBtn.focus();
      }
    }
    const rafId = typeof window !== 'undefined' && typeof window.requestAnimationFrame === 'function'
      ? window.requestAnimationFrame(syncLightboxImgAlt)
      : 0;

    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        closeLightbox();
      } else if (e.key === 'ArrowLeft') {
        e.preventDefault();
        stepLightbox(-1);
      } else if (e.key === 'ArrowRight') {
        e.preventDefault();
        stepLightbox(1);
      } else if (e.key === 'Tab' && dialog) {
        const focusables = Array.from(
          dialog.querySelectorAll<HTMLElement>('button:not([disabled]), taro-button-core:not([disabled="true"]), [tabindex="0"]'),
        ).filter(el => el.offsetParent !== null && !el.hasAttribute('disabled') && el.getAttribute('aria-disabled') !== 'true');
        if (!focusables.length) return;
        const first = focusables[0];
        const last = focusables[focusables.length - 1];
        if (e.shiftKey && document.activeElement === first) {
          e.preventDefault();
          last.focus();
        } else if (!e.shiftKey && document.activeElement === last) {
          e.preventDefault();
          first.focus();
        }
      }
    };

    document.addEventListener('keydown', onKeyDown);
    return () => {
      if (rafId && typeof window !== 'undefined' && typeof window.cancelAnimationFrame === 'function') {
        window.cancelAnimationFrame(rafId);
      }
      document.removeEventListener('keydown', onKeyDown);
      document.body.style.overflow = prevOverflow;
    };
  }, [lightboxIndex, loadedEntries, closeLightbox, stepLightbox]);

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
              const url = entries[m.media_id]?.url;
              return <View key={m.media_id} className='rec-gallery-cell'>
                {url ? (
                  <Button
                    className='rec-gallery-thumb-btn'
                    ariaLabel={`${tr('查看第')} ${m.seq} ${tr('张图片')}`}
                    onClick={() => void openPreview(m.media_id)}
                  >
                    <Image
                      key={`${m.media_id}-${entries[m.media_id]?.gen ?? 0}`}
                      className='rec-gallery-img'
                      src={url}
                      mode='aspectFill'
                      lazyLoad
                      imgProps={{ alt: `第 ${m.seq} 张图片` }}
                      onError={() => void handleImageError(m.media_id)}
                    />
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
      {!!galleryError && (
        <View className='row between' style={{ marginTop: '10px', gap: '8px' }}>
          <Notice error>{galleryError}</Notice>
          {canView && hasAnyAvailable && (
            <Button
              className='rec-tool-btn'
              disabled={loadingUrls}
              onClick={() => setReloadTick(n => n + 1)}
            >
              <Text>{tr('重新加载图片')}</Text>
            </Button>
          )}
        </View>
      )}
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
          {typeof alarm.confidence === 'number' && alarm.confidence > 0 && (
            <Text className='rec-alarm-conf'>{tr('置信度')} {Math.round(alarm.confidence * 100)}%</Text>
          )}
        </View>
        {alarm.reason && (
          <View className='rec-alarm-reason'>
            <Text userSelect>{alarm.reason}</Text>
          </View>
        )}
        <Text className='rec-alarm-disclaimer'>
          {tr('AI 识图警告仅供参考，该功能不能替代烟雾报警器等专业安防设备')}
        </Text>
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

    {/* H5 Lightbox Overlay with keyboard & ARIA accessibility */}
    {process.env.TARO_ENV === 'h5' && activeLightbox && lightboxIndex !== null && (
      <View
        ref={node => { lightboxRef.current = node as unknown as HTMLElement | null; }}
        className='rec-lightbox'
        onClick={closeLightbox}
      >
        <View className='rec-lightbox-inner' onClick={e => e.stopPropagation()}>
          <View className='rec-lightbox-top'>
            <Text className='rec-lightbox-counter'>
              #{activeLightbox.media.seq}（{lightboxIndex + 1} / {loadedEntries.length}）
            </Text>
            <View className='rec-lightbox-actions'>
              {canDownload && activeLightbox.media.available && (
                <Button
                  className='rec-lightbox-btn'
                  disabled={downloadingId !== null}
                  onClick={() => void handleDownload(activeLightbox.media)}
                >
                  <Text>{tr('下载原图')}</Text>
                </Button>
              )}
              <Button
                className='rec-lightbox-btn'
                data-lightbox-close='true'
                ariaLabel={tr('关闭图片预览')}
                onClick={closeLightbox}
              >
                <Text>{tr('关闭')}</Text>
              </Button>
            </View>
          </View>
          <Image
            key={`${activeLightbox.media.media_id}-${entries[activeLightbox.media.media_id]?.gen ?? 0}`}
            className='rec-lightbox-img'
            src={activeLightbox.url}
            mode='aspectFit'
            imgProps={{ alt: `第 ${activeLightbox.media.seq} 张图片` }}
            onError={() => void handleImageError(activeLightbox.media.media_id)}
          />
          {loadedEntries.length > 1 && (
            <View className='rec-lightbox-nav'>
              <Button
                className='rec-lightbox-btn'
                disabled={lightboxIndex <= 0}
                onClick={() => stepLightbox(-1)}
              >
                <Text>{tr('上一张')}</Text>
              </Button>
              <Button
                className='rec-lightbox-btn'
                disabled={lightboxIndex >= loadedEntries.length - 1}
                onClick={() => stepLightbox(1)}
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
