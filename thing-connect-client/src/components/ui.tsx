import { tr } from '../platform/translate';
import { useSheetDismiss } from './use-sheet-dismiss';
import { CornerClose } from './corner-close';
import { DialogView } from './dialog-view';
import { DialogBackdrop } from './dialog-backdrop';
import { Button } from '../platform/button';
import { Input, Text, View } from '@tarojs/components';
import type { PropsWithChildren } from 'react';

export function Action({ children, onClick, disabled, primary, secondary, danger, muted, ariaLabel, className }: PropsWithChildren<{ onClick(): void; disabled?: boolean; primary?: boolean; secondary?: boolean; danger?: boolean; muted?: boolean; ariaLabel?: string; className?: string }>) {
  return <Button className={`action ${primary ? 'primary' : secondary ? 'secondary' : ''} ${danger ? 'danger' : ''} ${muted ? 'is-unavailable' : ''} ${className || ''}`} ariaLabel={ariaLabel} disabled={disabled} onClick={onClick}>{children}</Button>;
}
export function DevicePageHeading({ title, device }: { title: string; device?: { device_name?: string; device_id: string } }) {
  const name = device?.device_name?.trim() || device?.device_id;
  if (process.env.TARO_ENV !== 'h5') return <Text className='title device-page-name'>{name || tr('当前设备')}</Text>;
  return <View className='device-page-heading'><Text className='title'>{tr(title)}</Text>
    {name && <Text className='device-page-context'>{tr('当前设备')} · {name}</Text>}
  </View>;
}

export function Field({ label, value, onChange, password, numeric, disabled, placeholder, focus = false }: { label: string; value: string; onChange(value: string): void; password?: boolean; numeric?: boolean; disabled?: boolean; placeholder?: string; focus?: boolean }) {
  return <View className='field'><Text className='label'>{label}</Text><Input className='input field-input' value={value} password={password} type={numeric ? 'number' : 'text'} disabled={disabled} focus={focus} placeholder={placeholder || label} onInput={e => onChange(e.detail.value)} /></View>;
}
export function Notice({ children, error }: PropsWithChildren<{ error?: boolean }>) { return children ? <View className={error ? 'notice error' : 'notice'}>{typeof children === 'string' ? tr(children) : children}</View> : null; }
export function AIGeneratedNotice({ text = '本页内容由人工智能（AI）生成，仅供参考' }: { text?: string }) {
  return <View className='ai-generated-banner'>
    <Text className='ai-generated-badge'>{tr('AI生成')}</Text>
    <Text className='ai-generated-text'>{tr(text)}</Text>
  </View>;
}
export function Sheet({ title, onClose, children, busy, dirty = false }: PropsWithChildren<{ title: string; onClose(): void; busy?: boolean; dirty?: boolean }>) {
  const { dismiss, confirmation } = useSheetDismiss(onClose, dirty, busy);
  return <DialogBackdrop className='mask' onClick={dismiss}>
    <DialogView className='sheet' role='dialog' ariaLabel={title} onClick={e => e.stopPropagation()}>
      <DialogView className='sheet-heading'>
        <Text className='title'>{title}</Text>
        <CornerClose disabled={busy} onClose={dismiss} />
      </DialogView>
      {children}
      {confirmation}
    </DialogView>
  </DialogBackdrop>;
}

export { SearchField } from '../platform/search-field';

export function RobotIcon() {
  return <View className='device-robot' ariaHidden><View className='robot-antenna' /><View className='robot-ear robot-ear-left' /><View className='robot-face'><View className='robot-eyes'><View className='robot-eye' /><View className='robot-eye' /></View><View className='robot-smile' /></View><View className='robot-ear robot-ear-right' /></View>;
}
