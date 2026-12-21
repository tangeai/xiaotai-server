import { useLayoutEffect, useRef, useState, type ComponentProps } from 'react';
import { createPortal } from 'react-dom';
import { DialogView } from './dialog-view';

export function DialogBackdrop(props: ComponentProps<typeof DialogView>) {
  const anchor = useRef<HTMLSpanElement>(null);
  const [pageClass, setPageClass] = useState<string>();

  useLayoutEffect(() => {
    setPageClass(anchor.current?.closest('.page')?.className || 'page');
  }, []);

  // Read the scope at the call site before moving the dialog outside Taro's Views.
  return <>
    <span ref={anchor} hidden />
    {pageClass && createPortal(
      <div className={pageClass} style={{ display: 'contents' }}>
        <DialogView {...props} />
      </div>,
      document.body,
    )}
  </>;
}
