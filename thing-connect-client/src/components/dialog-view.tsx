import { View } from '@tarojs/components';
import type { PropsWithChildren } from 'react';

type DialogViewProps = PropsWithChildren<{
  className: string;
  role?: 'dialog';
  ariaLabel?: string;
  'aria-label'?: string;
  'aria-modal'?: 'true';
  onClick?(event: { stopPropagation(): void }): void;
}>;

export function DialogView({ ariaLabel, ...props }: DialogViewProps) {
  // Taro's H5 View moves its slotted children on mount and can clear button focus.
  if (process.env.TARO_ENV === 'h5') return <div aria-label={ariaLabel} {...props} />;
  return <View ariaLabel={ariaLabel} {...props} />;
}
