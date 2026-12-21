import { ScrollView, Text, View } from '@tarojs/components';
import { useState } from 'react';
import { CornerClose } from '../../components/corner-close';
import { DialogView } from '../../components/dialog-view';
import { DialogBackdrop } from '../../components/dialog-backdrop';
import { Button } from '../../platform/button';
import { tr } from '../../platform/translate';
import type { PluginConfig, PluginParameter } from './role-file';

function ParameterTable({ params, input }: { params?: PluginParameter[]; input?: boolean }) {
  return <View className={params?.length ? 'plugin-doc-section' : 'plugin-doc-section plugin-doc-section-empty'}>
    <Text className='plugin-doc-heading'>{tr(input ? '输入参数' : '返回字段')}</Text>
    {!params?.length ? <Text className='plugin-doc-empty'>{tr(input ? '无需输入参数' : '无返回字段')}</Text> : <>
      <View className='plugin-doc-row plugin-doc-columns'>
        <Text>{tr(input ? '参数' : '字段')}</Text><Text>{tr('说明')}</Text>
      </View>
      {params.map((p, i) => <View className='plugin-doc-row' key={p.name || i}>
        <View className='plugin-doc-cell'>
          <Text selectable className='plugin-doc-key'>{p.name || '—'}</Text>
          <View className='plugin-doc-meta'>
            {p.type && <Text selectable className='plugin-doc-type'>{p.type}</Text>}
            {(input || p.required !== undefined) && <Text>{tr(p.required ? '必填' : '选填')}</Text>}
          </View>
        </View>
        <View className='plugin-doc-cell'>
          <Text selectable>{p.description || '—'}</Text>
          {p.default_value !== undefined && <Text selectable className='plugin-doc-note'>{tr('默认值')} · {p.default_value === '' ? '""' : p.default_value}</Text>}
          {!!p.enum?.length && <Text selectable className='plugin-doc-note'>{tr('枚举值')} · {p.enum.join('、')}</Text>}
        </View>
      </View>)}
    </>}
  </View>;
}

export function PluginDocumentation({ plugin, close }: { plugin: PluginConfig; close(): void }) {
  const [expanded, setExpanded] = useState(false);
  const title = plugin.name || tr('设备插件');
  const description = plugin.description?.trim() || '';
  const summary = description.length > 120 && description.match(/^[\s\S]+?(?:[。！？]|[.!?](?=\s))(?=[\s\S])/)?.[0];
  return <DialogBackdrop className='mask plugin-doc-mask' onClick={close}>
    <DialogView className='sheet plugin-doc' role='dialog' ariaLabel={title}
      onClick={event => event.stopPropagation()}>
      <DialogView className='plugin-doc-header'>
        <View className='plugin-doc-cell'>
          <Text className='plugin-doc-title'>{title}</Text>
          {plugin.action && <Text selectable className='plugin-doc-action'>{plugin.action}</Text>}
        </View>
        <CornerClose onClose={close} />
      </DialogView>
      <ScrollView scrollY className='plugin-doc-scroll'>
        <View className='plugin-doc-body'>
          {description && <View>
            <Text selectable className='plugin-doc-description'>{summary && !expanded ? summary : description}</Text>
            {summary && <Button className='plugin-doc-more' aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
              {tr(expanded ? '收起说明' : '展开说明')}
            </Button>}
          </View>}
          <ParameterTable params={plugin.input_params} input/>
          <ParameterTable params={plugin.return_params}/>
        </View>
      </ScrollView>
    </DialogView>
  </DialogBackdrop>;
}
