import { useEffect, useLayoutEffect, useRef } from 'react';
import { bindSheetKeyboard } from '../platform/browser/sheet-keyboard';
import { tr } from '../platform/translate';

export function CornerClose({ onClose, disabled }: { onClose(): void; disabled?: boolean }) {
  const ref = useRef<HTMLButtonElement>(null);
  useEffect(() => bindSheetKeyboard(ref.current!), []);
  useLayoutEffect(() => {
    const button = ref.current!;
    // Handle the native activation before Taro's sheet receives the same click.
    const close = (event: MouseEvent) => {
      event.stopPropagation();
      onClose();
    };
    button.addEventListener('click', close);
    return () => button.removeEventListener('click', close);
  }, [onClose]);
  return <button ref={ref} type='button' className='corner-close' aria-label={tr('关闭')} disabled={disabled}>
    <span className='corner-close-icon' aria-hidden='true' />
  </button>;
}
