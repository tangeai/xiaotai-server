import { View } from '@tarojs/components';
import Taro from '@tarojs/taro';
import type { PropsWithChildren } from 'react';
import { Button } from '../../platform/button';
import { tr } from '../../platform/translate';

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
      onClick={() => void Taro.showToast({ title: tr('默认角色不可编辑'), icon: 'none' })} />
  </View>;
}
