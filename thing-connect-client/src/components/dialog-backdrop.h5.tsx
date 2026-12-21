import type { ComponentProps } from 'react';
import { createPortal } from 'react-dom';
import { DialogView } from './dialog-view';

export function DialogBackdrop(props: ComponentProps<typeof DialogView>) {
  // Taro can also relocate the backdrop when an enclosing page View renders.
  return createPortal(
    <div className='page' style={{ display: 'contents' }}>
      <DialogView {...props} />
    </div>,
    document.body,
  );
}
