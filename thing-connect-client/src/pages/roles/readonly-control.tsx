import { ScrollView, Text, View } from '@tarojs/components';
import Taro from '@tarojs/taro';
import type { PropsWithChildren } from 'react';
import { Button } from '../../platform/button';
import { tr } from '../../platform/translate';

function showReadonlyNotice() {
  void Taro.showToast({ title: tr('默认角色不可编辑'), icon: 'none' });
}

export function ReadonlyRoleText({ label, value, welcome }: { label: string; value: string; welcome?: boolean }) {
  return <ScrollView scrollY className={'textarea role-readonly-text' + (welcome ? ' role-welcome-input' : '')}
    ariaLabel={label} onClick={showReadonlyNotice}>
    <Text selectable>{value}</Text>
  </ScrollView>;
}

export function RoleEditControl({ readonly, label, value, children }: PropsWithChildren<{
  readonly: boolean;
  label: string;
  value?: string | boolean;
}>) {
  if (!readonly) return <>{children}</>;
  const detail = typeof value === 'boolean' ? tr(value ? '已开启' : '已关闭') : value;
  return <View className='role-edit-control'>
    <View className='role-edit-control-display' ariaHidden>{children}</View>
    <Button className='role-edit-control-hit' hoverClass='none'
      ariaLabel={detail ? label + ' · ' + detail : label}
      onClick={showReadonlyNotice} />
  </View>;
}
