import Taro from '@tarojs/taro';
import { Text } from '@tarojs/components';
import { effectivePipeline, type Pipeline } from '../domain/recognition';
import { tr } from '../platform/translate';
import { Action } from './ui';
import './recognition-ui.css';

export const STATUS_NAMES: Record<string, string> = {
  queued: '排队中',
  processing: '处理中',
  succeeded: '已完成',
  partial_failed: '部分失败',
  failed: '失败',
  unknown: '结果待确认',
  cancelled: '已取消',
};

export const PIPELINE_NAMES: Record<Pipeline, string> = {
  audio_direct: '声音检测',
  audio_asr_llm: 'AI 会议纪要',
  image_batch_llm: 'AI 识图',
};

export function RecognitionStatusBadge({ value }: { value: string }) {
  return <Text className={'rec-status rec-' + (value || 'unknown')}>{tr(STATUS_NAMES[value] || '未知状态')}</Text>;
}

export function PipelineTag({ pipeline }: { pipeline?: string }) {
  const p = effectivePipeline(pipeline);
  const cls = p === 'audio_asr_llm' ? 'rec-tag rec-tag-meeting' : p === 'image_batch_llm' ? 'rec-tag rec-tag-image' : 'rec-tag';
  return <Text className={cls}>{tr(PIPELINE_NAMES[p])}</Text>;
}

export function BackAction({ fallback }: { fallback: string }) {
  if (process.env.TARO_ENV !== 'h5') return null;
  return <Action secondary onClick={() => {
    if (Taro.getCurrentPages().length > 1) void Taro.navigateBack();
    else void Taro.redirectTo({ url: fallback });
  }}>{tr('返回')}</Action>;
}
