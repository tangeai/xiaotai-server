import Taro from '@tarojs/taro';
import { Text, View } from '@tarojs/components';
import { Button } from '../../platform/button';
import {
  formatSummaryPlainText,
  type FormatField,
  type FormatSpec,
  type RichBlock,
  type RichCard,
  type RichDocument,
  type SummaryStage,
} from '../../domain/recognition';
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

function renderRichDocBlock(blk: RichBlock, idx: number) {
  switch (blk.type) {
    case 'paragraph':
      if (!blk.text) return null;
      return <View key={idx} className='rdoc-paragraph'><RichText text={blk.text} /></View>;

    case 'callout':
      if (!blk.text) return null;
      return <View key={idx} className='rdoc-callout'>
        <Text className='rdoc-callout-label'>{blk.label || tr('提示')}</Text>
        <View className='rdoc-callout-body'><RichText text={blk.text} /></View>
      </View>;

    case 'two_col_cards': {
      const cols = blk.columns || [];
      if (!cols.length) return null;
      return <View key={idx} className='rdoc-cols'>
        {cols.map((col, ci) => (
          <View key={ci} className='rdoc-col-card'>
            {(col.title || col.badge) && (
              <View className='rdoc-col-head'>
                {col.title && <Text userSelect className='rdoc-col-title'>{col.title}</Text>}
                {col.badge && <Text className='rdoc-badge rdoc-badge-blue'>{col.badge}</Text>}
              </View>
            )}
            {col.subtitle && <Text userSelect className='rdoc-col-sub'>{col.subtitle}</Text>}
            <View className='rdoc-col-items'>
              {(col.items || []).map((it, ii) => (
                <View key={ii} className='rdoc-col-item'>
                  <Text className='rdoc-bullet'>•</Text>
                  <View className='rdoc-col-item-text'><RichText text={it} /></View>
                </View>
              ))}
            </View>
          </View>
        ))}
      </View>;
    }

    case 'layer_diagram': {
      const layers = blk.layers || [];
      if (!layers.length) return null;
      return <View key={idx} className='rdoc-layers'>
        {layers.map((layer, li) => (
          <View key={li} className='rdoc-layer-wrap'>
            <View className={layer.highlight ? 'rdoc-layer rdoc-layer-hi' : 'rdoc-layer'}>
              {layer.title && <Text userSelect className='rdoc-layer-title'>{layer.title}</Text>}
              {layer.detail && <Text userSelect className='rdoc-layer-detail'>{layer.detail}</Text>}
            </View>
            {li < layers.length - 1 && (
              <View className='rdoc-layer-arrow'>
                <Text className='rdoc-layer-arrow-glyph'>↓</Text>
                {layer.arrow && <Text className='rdoc-layer-arrow-label'>{layer.arrow}</Text>}
              </View>
            )}
          </View>
        ))}
        {blk.note && <Text userSelect className='rdoc-note'>{blk.note}</Text>}
      </View>;
    }

    case 'step_flow': {
      const steps = blk.steps || [];
      if (!steps.length) return null;
      return <View key={idx} className='rdoc-steps'>
        {steps.map((st, si) => (
          <View key={si} className='rdoc-step'>
            <View className='rdoc-step-num'><Text>{st.num || String(si + 1)}</Text></View>
            <View className='rdoc-step-body'>
              <View className='rdoc-step-head'>
                <Text userSelect className='rdoc-step-title'>{st.title}</Text>
                {st.badge && <Text className='rdoc-badge rdoc-badge-blue'>{st.badge}</Text>}
              </View>
              {st.detail && <View className='rdoc-step-detail'><RichText text={st.detail} /></View>}
            </View>
          </View>
        ))}
      </View>;
    }

    case 'metric_bars': {
      const bars = blk.bars || [];
      if (!bars.length) return null;
      return <View key={idx} className='rdoc-bars'>
        {bars.map((bar, bi) => {
          const pct = Math.max(4, Math.min(100, Number(bar.percent) || 0));
          return <View key={bi} className='rdoc-bar-row'>
            <View className='rdoc-bar-head'>
              <Text userSelect className='rdoc-bar-label'>{bar.label}</Text>
              <Text userSelect className={bar.highlight ? 'rdoc-bar-val rdoc-bar-val-hi' : 'rdoc-bar-val'}>{bar.value}</Text>
            </View>
            <View className='rdoc-bar-track'>
              <View className={bar.highlight ? 'rdoc-bar-fill rdoc-bar-fill-hi' : 'rdoc-bar-fill'} style={{ width: `${pct}%` }} />
            </View>
          </View>;
        })}
        {blk.note && <Text userSelect className='rdoc-note'>{blk.note}</Text>}
      </View>;
    }

    case 'badge_table': {
      const rows = blk.rows || [];
      if (!rows.length) return null;
      const headers = blk.headers || [];
      return <View key={idx} className='rdoc-table'>
        {headers.length > 0 && (
          <View className='rdoc-table-head'>
            {headers.map((h, hi) => (
              <Text key={hi} className='rdoc-table-th'>{h}</Text>
            ))}
          </View>
        )}
        {rows.map((row, ri) => (
          <View key={ri} className='rdoc-table-row'>
            {(row.cells || []).map((cell, ci) => {
              const isBadge = row.badge_col != null && row.badge_col >= 0 && row.badge_col === ci && cell;
              const tone = row.badge_tone || 'blue';
              return <View key={ci} className='rdoc-table-td'>
                {isBadge
                  ? <Text className={`rdoc-badge rdoc-badge-${tone}`}>{cell}</Text>
                  : <RichText text={cell || '—'} className={ci === 0 ? 'rdoc-table-strong' : 'rdoc-table-text'} />}
              </View>;
            })}
          </View>
        ))}
      </View>;
    }

    case 'kv_list': {
      const items = blk.items || [];
      if (!items.length) return null;
      return <View key={idx} className='rdoc-kv-list'>
        {items.map((it, ii) => (
          <View key={ii} className='rdoc-kv-item'>
            {it.key && <Text userSelect className='rdoc-kv-key'>{it.key}：</Text>}
            <RichText text={it.value} className='rdoc-kv-val' />
          </View>
        ))}
      </View>;
    }

    default:
      return blk.text ? <View key={idx} className='rdoc-paragraph'><RichText text={blk.text} /></View> : null;
  }
}

function renderRichDocCard(card: RichCard, key: string) {
  return <View key={key} className='rdoc-card'>
    {card.title && <Text userSelect className='rdoc-card-title'>{card.title}</Text>}
    {card.intro && <View className='rdoc-card-intro'><RichText text={card.intro} /></View>}
    <View className='rdoc-card-blocks'>
      {(card.blocks || []).map((blk, bi) => renderRichDocBlock(blk, bi))}
    </View>
    {card.footer && <View className='rdoc-card-footer'><RichText text={card.footer} /></View>}
  </View>;
}

export function StructuredContent({
  schema,
  result,
  copyLabel = '复制内容',
}: {
  schema: FormatSpec;
  result: Record<string, unknown>;
  copyLabel?: string;
}) {
  const isRichDoc = schema.mode === 'rich_doc';
  const isRichBrief = isRichDoc || (schema.fields || []).some(f => Boolean(f.display));

  async function copyContent() {
    try {
      await Taro.setClipboardData({ data: formatSummaryPlainText(schema, result) });
      await Taro.showToast({ title: tr('已复制内容'), icon: 'none' });
    } catch {
      await Taro.showToast({ title: tr('复制失败，请手动长按复制'), icon: 'none' });
    }
  }

  if (isRichDoc) {
    const doc = result as unknown as RichDocument;
    return <View className='rec-summary rdoc'>
      <View className='rec-toolbar-row'>
        <Text className='rdoc-eyebrow'>{doc.eyebrow || schema.title || tr('AI 深度纪要')}</Text>
        <Button className='rec-icon-chip' ariaLabel={tr(copyLabel)} onClick={() => void copyContent()}>
          <Text className='rec-chip-icon'>⧉</Text>
          <Text>{tr(copyLabel)}</Text>
        </Button>
      </View>
      {doc.title && <View className='rdoc-title'><Text userSelect>{doc.title.replace(/\*\*/g, '')}</Text></View>}
      {doc.subtitle && <View className='rdoc-subtitle'><RichText text={doc.subtitle} /></View>}
      {doc.overview && renderRichDocCard(doc.overview, 'overview')}
      {(doc.parts || []).map((part, pi) => (
        <View key={pi} className='rdoc-part'>
          <View className='rdoc-part-head'>
            <Text className='rdoc-part-label'>{part.label || `PART ${pi + 1}`}</Text>
            <Text userSelect className='rdoc-part-title'>{part.title}</Text>
          </View>
          {part.subtitle && <Text userSelect className='rdoc-part-sub'>{part.subtitle}</Text>}
          <View className='rdoc-part-cards'>
            {(part.cards || []).map((card, ci) => renderRichDocCard(card, `p${pi}-c${ci}`))}
          </View>
        </View>
      ))}
    </View>;
  }

  return <View className={isRichBrief ? 'rec-summary rec-brief' : 'rec-summary'}>
    <View className='rec-toolbar-row'>
      {isRichBrief
        ? <View className='rec-brief-eyebrow'>
          <View className='rec-brief-eyebrow-dash' />
          <Text>{schema.title || tr('AI 识别详情')}</Text>
        </View>
        : <Text className='rec-heading'>{schema.title || tr('AI 识别详情')}</Text>}
      <Button className='rec-icon-chip' ariaLabel={tr(copyLabel)} onClick={() => void copyContent()}>
        <Text className='rec-chip-icon'>⧉</Text>
        <Text>{tr(copyLabel)}</Text>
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
  return <StructuredContent schema={stage.output_schema} result={stage.structured_result} copyLabel='复制总结' />;
}
