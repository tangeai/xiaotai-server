import Taro from '@tarojs/taro';
import { Text, View } from '@tarojs/components';
import { Button } from '../../platform/button';
import { formatSummaryPlainText, type FormatField, type SummaryStage } from '../../domain/recognition';
import { tr } from '../../platform/translate';

function textOf(value: unknown): string {
  return typeof value === 'string' ? value.trim() : '';
}

function displayValue(text: unknown) {
  const s = textOf(text);
  return s || '—';
}

function RichText({ text, className }: { text: string; className?: string }) {
  const parts = text.split(/(\*\*[^*]+\*\*)/g);
  return <Text userSelect className={className}>
    {parts.map((part, idx) =>
      part.startsWith('**') && part.endsWith('**') && part.length > 4
        ? <Text key={idx} className='rec-brief-strong'>{part.slice(2, -2)}</Text>
        : <Text key={idx}>{part}</Text>,
    )}
  </Text>;
}

function pickCol(row: Record<string, unknown>, field: FormatField, index: number, preferredKeys: string[]): string {
  for (const key of preferredKeys) {
    const val = textOf(row[key]);
    if (val) return val;
  }
  const col = field.columns?.[index];
  return col ? textOf(row[col.key]) : '';
}

function renderRichField(field: FormatField, content: unknown) {
  const display = field.display;
  if (display === 'headline') {
    const txt = textOf(content);
    if (!txt) return null;
    return <View key={field.key} className='rec-brief-headline'>
      <Text userSelect>{txt.replace(/\*\*/g, '')}</Text>
    </View>;
  }
  if (display === 'lead') {
    const txt = textOf(content);
    if (!txt) return null;
    return <View key={field.key} className='rec-brief-lead'>
      <RichText text={txt} />
    </View>;
  }
  if (display === 'callout') {
    const txt = textOf(content);
    if (!txt) return null;
    return <View key={field.key} className='rec-brief-callout'>
      <Text className='rec-brief-callout-title'>{field.label}</Text>
      <View className='rec-brief-callout-body'>
        <RichText text={txt} />
      </View>
    </View>;
  }
  if (display === 'tags') {
    if (!Array.isArray(content) || !content.length) return null;
    return <View key={field.key} className='rec-brief-tags'>
      {content.map((item, idx) => {
        if (field.type === 'list') {
          const val = textOf(item);
          if (!val) return null;
          return <View key={idx} className='rec-brief-pill'>
            <Text userSelect className='rec-brief-pill-val'>{val.replace(/\*\*/g, '')}</Text>
          </View>;
        }
        const row = (item && typeof item === 'object' ? item : {}) as Record<string, unknown>;
        const k = pickCol(row, field, 0, ['label', 'key', 'name']);
        const v = pickCol(row, field, 1, ['value', 'content', 'val']);
        if (!k && !v) return null;
        return <View key={idx} className='rec-brief-pill'>
          {k && <Text className='rec-brief-pill-key'>{k}：</Text>}
          <Text userSelect className='rec-brief-pill-val'>{v || '—'}</Text>
        </View>;
      })}
    </View>;
  }
  if (display === 'timeline' && field.type === 'table') {
    if (!Array.isArray(content) || !content.length) return null;
    return <View key={field.key} className='rec-brief-section'>
      <Text className='rec-brief-section-title'>{field.label}</Text>
      <View className='rec-timeline'>
        {content.map((item, idx) => {
          const row = (item && typeof item === 'object' ? item : {}) as Record<string, unknown>;
          const stage = pickCol(row, field, 0, ['stage', 'step', 'phase']);
          const title = pickCol(row, field, 1, ['title', 'node', 'name']);
          const badge = pickCol(row, field, 2, ['badge', 'status', 'tag']);
          const detail = pickCol(row, field, 3, ['detail', 'desc', 'description']) || (field.columns && field.columns.length === 3 ? pickCol(row, field, 2, ['detail']) : '');
          const actualBadge = field.columns && field.columns.length === 3 ? '' : badge;
          const dotTone = idx < 2 || idx === content.length - 1 ? 'rec-timeline-dot-warm' : 'rec-timeline-dot-cool';
          return <View key={idx} className='rec-timeline-item'>
            <View className='rec-timeline-rail'>
              <View className={'rec-timeline-dot ' + dotTone} />
              {idx < content.length - 1 && <View className='rec-timeline-line' />}
            </View>
            <View className='rec-timeline-content'>
              {stage && <Text className='rec-timeline-stage'>{stage}</Text>}
              <View className='rec-timeline-title-row'>
                <Text userSelect className='rec-timeline-title'>{title || '—'}</Text>
                {actualBadge && <Text className='rec-timeline-badge'>{actualBadge}</Text>}
              </View>
              {detail && <View className='rec-timeline-detail'><RichText text={detail} /></View>}
            </View>
          </View>;
        })}
      </View>
    </View>;
  }
  if (display === 'flow' && field.type === 'table') {
    if (!Array.isArray(content) || !content.length) return null;
    return <View key={field.key} className='rec-brief-section'>
      <Text className='rec-brief-section-title'>{field.label}</Text>
      <View className='rec-flow'>
        {content.map((item, idx) => {
          const row = (item && typeof item === 'object' ? item : {}) as Record<string, unknown>;
          const node = pickCol(row, field, 0, ['node', 'title', 'step']);
          const sub = pickCol(row, field, 1, ['sub', 'detail', 'desc']);
          const arrow = pickCol(row, field, 2, ['arrow', 'relation', 'next']);
          if (!node) return null;
          const tone = idx === 0 ? 'rec-flow-node-start' : idx === content.length - 1 ? 'rec-flow-node-end' : 'rec-flow-node-mid';
          return <View key={idx} className='rec-flow-step'>
            <View className={'rec-flow-node ' + tone}>
              <Text userSelect className='rec-flow-node-title'>{node}</Text>
              {sub && <Text userSelect className='rec-flow-node-sub'>{sub}</Text>}
            </View>
            {idx < content.length - 1 && (
              <View className='rec-flow-arrow'>
                {arrow && <Text className='rec-flow-arrow-label'>{arrow}</Text>}
                <Text className='rec-flow-arrow-glyph'>→</Text>
              </View>
            )}
          </View>;
        })}
      </View>
    </View>;
  }
  if (display === 'cards') {
    if (!Array.isArray(content) || !content.length) return null;
    return <View key={field.key} className='rec-brief-section'>
      <Text className='rec-brief-section-title'>{field.label}</Text>
      <View className='rec-measure-list'>
        {content.map((item, idx) => {
          if (field.type === 'list') {
            return <View key={idx} className='rec-measure-card'>
              <View className='rec-measure-num'><Text>{idx + 1}</Text></View>
              <View className='rec-measure-body'>
                <RichText text={displayValue(item)} className='rec-measure-detail' />
              </View>
            </View>;
          }
          const row = (item && typeof item === 'object' ? item : {}) as Record<string, unknown>;
          const title = pickCol(row, field, 0, ['title', 'task', 'name']);
          const detail = pickCol(row, field, 1, ['detail', 'desc', 'description']);
          const owner = pickCol(row, field, 2, ['owner', 'status', 'due']);
          return <View key={idx} className='rec-measure-card'>
            <View className='rec-measure-num'><Text>{idx + 1}</Text></View>
            <View className='rec-measure-body'>
              <View className='rec-measure-head'>
                <Text userSelect className='rec-measure-title'>{title || '—'}</Text>
                {owner && <Text className='rec-measure-owner'>{owner}</Text>}
              </View>
              {detail && <View className='rec-measure-detail'><RichText text={detail} /></View>}
            </View>
          </View>;
        })}
      </View>
    </View>;
  }
  return undefined;
}

export function SummaryPanel({ stage }: { stage?: SummaryStage | null }) {
  if (!stage || stage.status === 'skipped') {
    return <Text className='muted'>{tr('该类型未启用会议总结，请查看「原始文字」逐字稿。')}</Text>;
  }
  if (stage.status !== 'succeeded' || !stage.output_schema || !stage.structured_result) {
    const hint = stage.status === 'failed'
      ? (stage.reason === 'input_limit'
        ? '逐字稿超过总结输入上限，未生成总结，仍可查看完整原始文字。'
        : (stage.error?.msg || '总结生成失败，仍可查看完整原始文字。'))
      : stage.status === 'queued' ? '总结排队中，请稍后点击右上角「刷新」。'
        : stage.status === 'processing' ? '总结生成中，请稍后点击右上角「刷新」。'
          : stage.status === 'unknown' ? '总结结果待确认，可先查看原始文字。'
            : '总结暂不可用。';
    return <Text className='muted'>{tr(hint)}</Text>;
  }

  const schema = stage.output_schema;
  const result = stage.structured_result;
  const isRichBrief = schema.fields.some(f => Boolean(f.display));

  async function copySummary() {
    try {
      await Taro.setClipboardData({ data: formatSummaryPlainText(schema, result) });
      await Taro.showToast({ title: tr('已复制总结'), icon: 'none' });
    } catch {
      await Taro.showToast({ title: tr('复制失败，请手动长按复制'), icon: 'none' });
    }
  }

  return <View className={isRichBrief ? 'rec-summary rec-brief' : 'rec-summary'}>
    <View className='rec-toolbar-row'>
      {isRichBrief
        ? <View className='rec-brief-eyebrow'>
          <View className='rec-brief-eyebrow-dash' />
          <Text>{schema.title || tr('AI 深度纪要')}</Text>
        </View>
        : <Text className='rec-heading'>{schema.title || tr('会议纪要')}</Text>}
      <Button className='rec-icon-chip' ariaLabel={tr('一键复制总结')} onClick={() => void copySummary()}>
        <Text className='rec-chip-icon'>⧉</Text>
        <Text>{tr('复制总结')}</Text>
      </Button>
    </View>
    {schema.fields.map(field => {
      const content = result[field.key];
      if (field.display) {
        const rendered = renderRichField(field, content);
        if (rendered !== undefined) return rendered;
      }
      return <View key={field.key} className='rec-block'>
        <View className='rec-heading'>{field.label}</View>
        {field.type === 'text' ? <RichText text={displayValue(content)} />
          : !Array.isArray(content) || !content.length ? <Text className='muted'>—</Text>
            : content.map((row, idx) =>
              field.type === 'list'
                ? <View key={idx}><Text userSelect>• </Text><RichText text={displayValue(row)} /></View>
                : <View key={idx} className='rec-columns'>
                  {field.columns?.map(col => (
                    <View key={col.key} className='rec-column'>
                      <Text className='muted'>{col.label}</Text>
                      <View><RichText text={displayValue((row as Record<string, unknown>)?.[col.key])} /></View>
                    </View>
                  ))}
                </View>,
            )}
      </View>;
    })}
  </View>;
}
