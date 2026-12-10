import { useLayoutEffect, useRef } from 'react';
import { tr } from '../../platform/translate';

export function CopyProgress() {
  const ref = useRef<HTMLDialogElement>(null);
  useLayoutEffect(() => {
    const dialog = ref.current!;
    const stay = (event: Event) => event.preventDefault();
    dialog.addEventListener('cancel', stay);
    dialog.showModal();
    return () => {
      dialog.removeEventListener('cancel', stay);
      dialog.close();
    };
  }, []);
  return <dialog ref={ref} className='role-copy-progress' aria-labelledby='role-copy-status'>
    <span className='role-copy-spinner' aria-hidden='true'/>
    <span id='role-copy-status' role='status'>{tr('正在创建副本…')}</span>
  </dialog>;
}
