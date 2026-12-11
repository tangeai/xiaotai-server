import { Image, Text, View } from '@tarojs/components';
import { useState } from 'react';
import { Button } from '../../platform/button';
import { tr } from '../../platform/translate';
import { SearchField } from '../../components/ui';
import { roleRegionLabel, type Role } from '../../domain/roles';
import robot from '../../assets/auth/xiaotai-green-small.png';

export interface RoleEntry extends Role { id: string; preset?: boolean; unavailable?: boolean }
export interface SharedRoleSummary { role_name: string }
interface Props {
  roles: RoleEntry[];
  active?: string;
  busy: boolean;
  copyBlocked: boolean;
  copying?: string;
  search: string;
  setSearch(value: string): void;
  edit(role: RoleEntry): void;
  duplicate(role: RoleEntry): void;
  exportFile(role: RoleEntry): void;
  switchTo(role: RoleEntry): void;
  reload(): void;
}

export function RoleLibrary({ roles, active, busy, copyBlocked, copying, search, setSearch, edit, duplicate, exportFile, switchTo, reload }: Props) {
  const visible = roles.filter(role => (role.name || '').toLowerCase().includes(search.trim().toLowerCase()));
  return <View className='card role-library role-list'>
    <View className='library-toolbar'>
      <Text className='library-caption'>{tr('我的角色')} <Text className='library-count muted'>{visible.length}</Text></Text>
      <SearchField value={search} onChange={setSearch} placeholder={tr('搜索角色名称')}/>
    </View>
    <View className='library-columns' ariaHidden>
      <Text>{tr('角色名称')}</Text>
      <Text>{tr('配置操作')}</Text>
      <Text className='library-column-device'>{tr('当前设备')}</Text>
    </View>
    {!visible.length && <View className='empty'>{tr(search.trim() ? '没有匹配的角色' : '暂无角色')}</View>}
    {visible.map(role => {
      const name = role.name || tr('未命名角色');
      return <View key={role.id} className={'settings-row library-row' + (role.id === active ? ' library-current' : '')}>
        <Button className='settings-link library-identity' disabled={busy || role.unavailable} ariaLabel={name} onClick={() => edit(role)}>
          <RoleAvatar role={role}/>
          <View className='library-text'><Text className='role-name'>{name}</Text>
            <Text className='settings-detail'>{tr(role.preset ? '默认角色' : '自建角色')} · {tr(roleRegionLabel(role.region))}{role.unavailable && tr(' · 暂不可用')}</Text>
          </View>
        </Button>
        <View className='role-row-actions library-actions'>
          {!role.unavailable && <>
            <Button className='action library-command' disabled={busy || copyBlocked} ariaLabel={tr('创建副本') + ' · ' + name} onClick={() => duplicate(role)}>
              <View className='library-copy-icon' ariaHidden/><Text>{tr(copying === role.id ? '创建中…' : '创建副本')}</Text>
            </Button>
            <View className='library-divider' ariaHidden/>
            <Button className='action library-command' disabled={busy} ariaLabel={tr('导出角色配置') + ' · ' + name} onClick={() => exportFile(role)}>
              <Text className='library-export-icon' ariaHidden>↓</Text><Text>{tr('导出')}</Text>
            </Button>
          </>}
        </View>
        <View className='library-state'>
          {role.unavailable ? <Button className='action secondary library-switch' disabled={busy} onClick={reload}>{tr('重试加载')}</Button>
            : role.id === active ? <Text className='library-using'>{tr('✓ 使用中')}</Text>
            : <Button className='action secondary library-switch' ariaLabel={tr('切换到{name}').replace('{name}', () => name)} disabled={busy} onClick={() => switchTo(role)}>{tr('切换')}</Button>}
        </View>
      </View>;
    })}
  </View>;
}

export function SharedRoleLibrary({ name }: { name: string }) {
  return <View className='card role-library role-list shared-role-library'>
    <View className='library-toolbar'><Text className='library-caption'>{tr('当前使用的角色')}</Text></View>
    {name ? <View className='settings-row library-row library-current'>
      <View className='library-text'><Text className='role-name'>{name}</Text></View>
      <View className='library-state'><Text className='library-using'>{tr('✓ 使用中')}</Text></View>
    </View> : <View className='shared-role-unavailable'><Text className='muted'>{tr('当前角色暂不可用')}</Text></View>}
  </View>;
}

function RoleAvatar({ role }: { role: RoleEntry }) {
  const [failed, setFailed] = useState('');
  const image = role.avatar || (role.preset ? robot : '');
  const initial = Array.from(role.name?.trim() || '·')[0];
  return <View className='library-avatar' ariaHidden>
    {image && image !== failed ? <Image src={image} mode='aspectFit' onError={() => setFailed(image)}/> : <Text>{initial}</Text>}
  </View>;
}
