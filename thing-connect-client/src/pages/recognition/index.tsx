import { tr, usePageLanguage } from '../../platform/translate';
import Taro from '@tarojs/taro';
import { Switch, Text, View } from '@tarojs/components';
import { useState } from 'react';
import { RecognitionReminders } from '../../components/recognition-reminders';
import { Action, DevicePageHeading, Notice } from '../../components/ui';
import { Button } from '../../platform/button';
import { useDeviceWorkspace } from '../../hooks/device-workspace';
import { ApiError, errorText, request } from '../../services/api';
import { devicesChanged } from '../../services/device-events';
import { RecognitionTypes } from '../../components/recognition-types';
import '../../components/recognition-ui.css';
import {
  effectivePipeline,
  formatDurationLabel,
  recognitionPayload,
  type RecognitionConfig,
  type Scheme,
} from '../../domain/recognition';

export default function Recognition() {
  usePageLanguage();
  const [conflict, setConflict] = useState(false);
  const w = useDeviceWorkspace(async id => {
    const [config, catalog] = await Promise.all([request<RecognitionConfig>(url(id)), request<Scheme[]>('/v1/recognition/types')]);
    if (w.alive.current) setConflict(false);
    return { config, catalog };
  }, true);
  function url(id: string) { return '/v1/recognition/devices/' + encodeURIComponent(id) + '/config'; }

  const isSharedGuest = Boolean(w.device && 'share_id' in w.device && w.device.share_id) || (w.value?.config.is_owner === false);
  const allSelected = w.value?.config.policy.enabled ? w.value.config.schemes : [];
  const catalog = w.value?.catalog || [];

  const directCatalog = catalog.filter(s => effectivePipeline(s) === 'audio_direct' && (!isSharedGuest || !s.owner_only));
  const directSelected = allSelected.filter(s => effectivePipeline(s) === 'audio_direct');

  const meetingCatalog = isSharedGuest
    ? catalog.filter(s => effectivePipeline(s) === 'audio_asr_llm' && !s.owner_only)
    : catalog.filter(s => effectivePipeline(s) === 'audio_asr_llm');
  const meetingSelected = allSelected.filter(s => effectivePipeline(s) === 'audio_asr_llm');
  const meetingSelectedIds = new Set(meetingSelected.map(s => s.scheme_id));

  const imageCatalog = isSharedGuest
    ? catalog.filter(s => effectivePipeline(s) === 'image_batch_llm' && !s.owner_only)
    : catalog.filter(s => effectivePipeline(s) === 'image_batch_llm');
  const imageSelected = allSelected.filter(s => effectivePipeline(s) === 'image_batch_llm');
  const imageSelectedIds = new Set(imageSelected.map(s => s.scheme_id));

  const otherSelected = allSelected.filter(s => {
    const p = effectivePipeline(s);
    return p !== 'audio_direct' && p !== 'audio_asr_llm' && p !== 'image_batch_llm';
  });

  const deviceDeclaresMeeting = Boolean(w.value?.config.capabilities?.pipelines?.includes('audio_asr_llm'));
  const deviceDeclaresImage = Boolean(w.value?.config.capabilities?.pipelines?.includes('image_batch_llm'));
  const locked = w.busy || conflict;

  async function saveAll(nextDirect: Scheme[], nextMeeting: Scheme[], nextImage: Scheme[]) {
    if (!w.value || !w.device) return;
    const merged = [...nextDirect, ...nextMeeting, ...nextImage, ...otherSelected];
    let payload;
    try { payload = recognitionPayload(merged.length > 0, merged, w.value.config.policy.revision); }
    catch (e) { w.setError(e instanceof Error ? e.message : '请检查识别设置'); return; }
    await w.run(async () => {
      try {
        const config = await request<RecognitionConfig>(url(w.device!.device_id), 'PUT', payload);
        devicesChanged();
        w.commit({ ...w.value!, config });
      } catch (e) {
        if (w.alive.current) {
          if (e instanceof ApiError && e.code === 40901) setConflict(true);
          void Taro.showToast({ title: errorText(e), icon: 'none' });
        }
        throw e;
      }
    });
  }

  const monthlyAudioSec = w.value?.config.policy.monthly_audio_seconds ?? 36000;
  const usedAudioSec = w.value?.config.usage.audio_seconds ?? 0;
  const monthlyImageLimit = w.value?.config.policy.monthly_image_limit ?? 300;
  const usedImageCount = w.value?.config.usage.image_count ?? 0;

  return <View className='page content-page settings-page'>
    <View className='row'><DevicePageHeading title='AI 识别' device={w.device} /></View>
    <Notice error>{w.error}</Notice>
    {!w.value && w.error && <Action disabled={w.busy} onClick={() => void w.refresh()}>{tr("重新加载识别设置")}</Action>}
    {w.busy && !w.value && <Notice>{tr("正在加载识别设置…")}</Notice>}
    {w.value && <>
      {w.device && <View className='settings-section'>
        <Button className='rec-shortcut' onClick={() => void Taro.navigateTo({ url: '/pages/recognition-records/index?device_id=' + encodeURIComponent(w.device!.device_id) })}>
          <View className='grow'>
            <Text className='rec-shortcut-title'>{tr('查看识别记录')}</Text>
            <Text className='rec-shortcut-desc'>{tr('查看当前设备的声音检测、AI 会议纪要与 AI 识图记录')}</Text>
          </View>
          <View className='settings-chevron' ariaHidden />
        </Button>
      </View>}

      <View className='settings-section'>
        <RecognitionTypes
          heading='环境声音检测'
          selected={directSelected}
          catalog={directCatalog}
          totalSelected={allSelected.length}
          locked={locked}
          change={nextDirect => void saveAll(nextDirect, meetingSelected, imageSelected)}
        />
      </View>

      {!isSharedGuest && (meetingCatalog.length > 0 || meetingSelected.length > 0) && <View className='settings-section'>
        <View className='card scheme-list'>
          <View className='scheme-header'>
            <Text className='reminder-heading'>{tr('AI 会议纪要')}</Text>
            <Text className='scheme-count'>{tr('已开')} {meetingSelected.length}</Text>
          </View>
          {!deviceDeclaresMeeting && <Text className='reminder-caption'>{tr('当前设备固件暂未声明会议纪要能力，固件升级并完成协商后即可使用。')}</Text>}
          {meetingCatalog.map(item => {
            const on = meetingSelectedIds.has(item.scheme_id);
            const retDesc = item.retention
              ? (item.retention.media_days === 0 ? '原声转写后即删' : `原声留存 ${item.retention.media_days} 天`)
              : '';
            return <View key={item.scheme_id} className={'scheme-row' + (on ? ' scheme-selected' : '')}>
              <View className='grow'>
                <Text>{item.name}</Text>
                <Text className='reminder-caption'>{[item.description, retDesc].filter(Boolean).join(' · ')}</Text>
              </View>
              <Switch
                ariaLabel={item.name}
                checked={on}
                disabled={locked || (!on && allSelected.length >= 8)}
                color='#07c160'
                onChange={e => {
                  if (e.detail.value !== on) {
                    const nextMeeting = on
                      ? meetingSelected.filter(s => s.scheme_id !== item.scheme_id)
                      : [...meetingSelected, item];
                    void saveAll(directSelected, nextMeeting, imageSelected);
                  }
                }}
              />
            </View>;
          })}
        </View>
      </View>}

      {(imageCatalog.length > 0 || imageSelected.length > 0) && <View className='settings-section'>
        <View className='card scheme-list'>
          <View className='scheme-header'>
            <Text className='reminder-heading'>{tr('AI 识图')}</Text>
            <Text className='scheme-count'>{tr('已开')} {imageSelected.length}</Text>
          </View>
          {!deviceDeclaresImage && <Text className='reminder-caption'>{tr('当前设备固件暂未声明 AI 识图能力，完成能力协商后即可上传图片识别。')}</Text>}
          {imageCatalog.map(item => {
            const on = imageSelectedIds.has(item.scheme_id);
            const retDesc = item.retention
              ? (item.retention.media_days === 0 ? '原图识别后即删' : `原图留存 ${item.retention.media_days} 天`)
              : '';
            return <View key={item.scheme_id} className={'scheme-row' + (on ? ' scheme-selected' : '')}>
              <View className='grow'>
                <Text>{item.name}</Text>
                <Text className='reminder-caption'>{[item.description, retDesc].filter(Boolean).join(' · ')}</Text>
              </View>
              <Switch
                ariaLabel={item.name}
                checked={on}
                disabled={locked || (!on && allSelected.length >= 8)}
                color='#07c160'
                onChange={e => {
                  if (e.detail.value !== on) {
                    const nextImage = on
                      ? imageSelected.filter(s => s.scheme_id !== item.scheme_id)
                      : [...imageSelected, item];
                    void saveAll(directSelected, meetingSelected, nextImage);
                  }
                }}
              />
            </View>;
          })}
        </View>
      </View>}

      <Text className='settings-footnote'>{tr('开启任一类型即可识别，全部关闭即停止。修改后自动保存。')}</Text>

      {conflict && <View className='card'>
        <Notice error>{tr("设备配置已更新，载入最新设置后可继续修改。")}</Notice>
        <Action disabled={w.busy} onClick={() => void w.refresh()}>{tr("载入最新设置")}</Action>
      </View>}

      {w.device && !isSharedGuest && <RecognitionReminders key={w.device.device_id} device={w.device.device_id} enabled={w.value.config.policy.enabled} />}

      <View className='settings-section'>
        <View className='card'>
          <View className='rec-usage-row'>
            <Text>{tr("本月识别用量")}</Text>
            <Text className='recognition-usage-value'>{w.value.config.usage.used} / {w.value.config.policy.monthly_limit} {tr("次")}</Text>
          </View>
          {!isSharedGuest && <View className='rec-usage-row'>
            <Text className='muted'>{tr("会议录音累计时长")}</Text>
            <Text className='recognition-audio-usage-value'>{formatDurationLabel(usedAudioSec * 1000)} / {formatDurationLabel(monthlyAudioSec * 1000)}</Text>
          </View>}
          <View className='rec-usage-row'>
            <Text className='muted'>{tr("本月识图张数")}</Text>
            <Text className='recognition-audio-usage-value'>{usedImageCount} / {monthlyImageLimit} {tr("张")}</Text>
          </View>
        </View>
        <Text className='settings-footnote'>{tr("每执行一个识别类型计一次，按 UTC 自然月统计。")}</Text>
      </View>
    </>}
  </View>;
}
