import { useEffect, useRef, useState } from 'react';
import Taro from '@tarojs/taro';
import { Text, View } from '@tarojs/components';
import { Action, Notice } from '../../components/ui';
import { Button } from '../../platform/button';
import {
  formatClock,
  formatTranscriptPlainText,
  type RecordBatch,
  type TranscriptSegment,
} from '../../domain/recognition';
import { tr } from '../../platform/translate';
import { errorText, request } from '../../services/api';

export function TranscriptPanel({
  recordPath,
  seek,
  position,
}: {
  recordPath: string;
  seek?: (ms: number) => void;
  position: number;
}) {
  const [items, setItems] = useState<TranscriptSegment[]>([]);
  const [cursor, setCursor] = useState<number | null>(null);
  const [busy, setBusy] = useState(true);
  const [error, setError] = useState('');
  const generation = useRef(0);

  async function load(nextCursor?: number | null) {
    const current = ++generation.current;
    setBusy(true);
    setError('');
    try {
      const qs = nextCursor != null && nextCursor > 0 ? `?cursor=${nextCursor}` : '';
      const batch = await request<RecordBatch<TranscriptSegment>>(`${recordPath}/segments${qs}`);
      if (generation.current !== current) return;
      setItems(old => (nextCursor == null ? (batch.items || []) : [...old, ...(batch.items || [])]));
      setCursor(batch.next_cursor ?? null);
    } catch (e) {
      if (generation.current === current) setError(errorText(e));
    } finally {
      if (generation.current === current) setBusy(false);
    }
  }

  useEffect(() => {
    void load(null);
    return () => { generation.current++; };
  }, [recordPath]);

  async function copyTranscript() {
    if (!items.length) return;
    try {
      await Taro.setClipboardData({ data: formatTranscriptPlainText(items) });
      await Taro.showToast({ title: tr(cursor != null ? '已复制当前已加载逐字稿' : '已复制逐字稿'), icon: 'none' });
    } catch {
      await Taro.showToast({ title: tr('复制失败，请手动长按复制'), icon: 'none' });
    }
  }

  const speakers = new Map<number, number>();

  return <View>
    {!!items.length && <View className='rec-toolbar-row'>
      <Text className='muted'>{tr('已加载')} {items.length} {tr('句')}{seek ? ` · ${tr('点击时间戳可跳转播放')}` : ''}</Text>
      <Button className='rec-icon-chip' ariaLabel={tr('一键复制逐字稿')} onClick={() => void copyTranscript()}>
        <Text className='rec-chip-icon'>⧉</Text>
        <Text>{tr('复制原文')}</Text>
      </Button>
    </View>}
    {items.map(row => {
      const id = row.speaker_id;
      if (id != null && !speakers.has(id)) speakers.set(id, speakers.size + 1);
      const active = position > 0 && position >= row.start_ms && position < row.end_ms;
      return <View key={row.seq} className={'rec-block' + (active ? ' rec-current' : '')}>
        <View className='row'>
          {seek
            ? <Button className='rec-time-chip' ariaLabel={`${tr('跳转到')} ${formatClock(row.start_ms)}`} onClick={() => seek(row.start_ms)}>
              <Text className='rec-time-chip-icon'>▸</Text>
              <Text>{formatClock(row.start_ms)}</Text>
            </Button>
            : <Text className='rec-player-time'>{formatClock(row.start_ms)}</Text>}
          <Text className='muted'>{id == null ? tr('未区分说话人') : `${tr('说话人')} ${speakers.get(id)}`}</Text>
        </View>
        <View className='rec-copy'><Text userSelect>{row.content}</Text></View>
      </View>;
    })}
    <Notice error>{error}</Notice>
    {busy ? <Notice>{tr('加载中…')}</Notice>
      : error || cursor != null ? <Action secondary onClick={() => void load(cursor)}>{tr(error ? '重试' : '加载更多')}</Action>
        : !items.length && <Text className='muted'>{tr('暂无转写内容')}</Text>}
  </View>;
}
