import { useLayoutEffect, useRef } from 'react';
import { tr } from '../platform/translate';

export function DiscardConfirmation({ decide }: { decide(discard: boolean): void }) {
  const ref = useRef<HTMLDialogElement>(null);
  const latest = useRef(decide);
  latest.current = decide;
  useLayoutEffect(() => {
    const dialog = ref.current!;
    const finish = () => latest.current(dialog.returnValue === 'discard');
    dialog.addEventListener('close', finish);
    dialog.showModal();
    dialog.querySelector<HTMLElement>('.discard-confirmation-title')?.focus({ preventScroll: true });
    return () => {
      dialog.removeEventListener('close', finish);
      dialog.close();
    };
  }, []);
  return <dialog ref={ref} className='discard-confirmation' aria-label={tr('放弃修改？')}>
    <h2 tabIndex={-1} className='discard-confirmation-title'>{tr('放弃修改？')}</h2>
    <p className='discard-confirmation-message'>{tr('关闭后将丢失未保存的修改。')}</p>
    <form method='dialog' className='discard-confirmation-actions'>
      <button className='discard-confirmation-button' value='keep'>{tr('继续编辑')}</button>
      <button className='discard-confirmation-button discard-confirmation-discard' value='discard'>{tr('放弃修改')}</button>
    </form>
  </dialog>;
}
