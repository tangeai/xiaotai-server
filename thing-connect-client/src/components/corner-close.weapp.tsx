import { tr } from '../platform/translate';

declare global {
  namespace JSX {
    interface IntrinsicElements {
      'corner-close': { label: string; disabled?: boolean; onDismiss(): void };
    }
  }
}

export function CornerClose({ onClose, disabled }: { onClose(): void; disabled?: boolean }) {
  // Taro's WeChat Button template omits aria-label.
  return <corner-close label={tr('关闭')} disabled={disabled} onDismiss={onClose} />;
}
