import type { ComponentProps } from 'react';
import { DialogView } from './dialog-view';

export function DialogBackdrop(props: ComponentProps<typeof DialogView>) {
  return <DialogView {...props} />;
}
