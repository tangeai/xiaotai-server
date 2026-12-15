import Taro from '@tarojs/taro';
import { Text, View } from '@tarojs/components';
import { Action } from '../../components/ui';
import { formatSummaryPlainText, type SummaryStage } from '../../domain/recognition';
import { tr } from '../../platform/translate';

function displayValue(text: unknown) {
  return typeof text === 'string' && text.trim() ? text : '—';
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

  async function copySummary() {
    try {
      await Taro.setClipboardData({ data: formatSummaryPlainText(schema, result) });
      await Taro.showToast({ title: tr('已复制总结'), icon: 'none' });
    } catch {
      await Taro.showToast({ title: tr('复制失败，请手动长按复制'), icon: 'none' });
    }
  }

  return <View className='rec-summary'>
    <View className='rec-toolbar-row'>
      <Text className='rec-heading'>{schema.title || tr('会议纪要')}</Text>
      <Action secondary onClick={() => void copySummary()}>{tr('一键复制总结')}</Action>
    </View>
    {schema.fields.map(field => {
      const content = result[field.key];
      return <View key={field.key} className='rec-block'>
        <View className='rec-heading'>{field.label}</View>
        {field.type === 'text' ? <Text userSelect>{displayValue(content)}</Text>
          : !Array.isArray(content) || !content.length ? <Text className='muted'>—</Text>
            : content.map((row, idx) =>
              field.type === 'list'
                ? <View key={idx}><Text userSelect>• {displayValue(row)}</Text></View>
                : <View key={idx} className='rec-columns'>
                  {field.columns?.map(col => (
                    <View key={col.key} className='rec-column'>
                      <Text className='muted'>{col.label}</Text>
                      <View><Text userSelect>{displayValue((row as Record<string, unknown>)?.[col.key])}</Text></View>
                    </View>
                  ))}
                </View>,
            )}
      </View>;
    })}
  </View>;
}
