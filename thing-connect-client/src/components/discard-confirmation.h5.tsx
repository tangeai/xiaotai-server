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
    return () => {
      dialog.removeEventListener('close', finish);
      dialog.close();
    };
  }, []);
  return <dialog ref={ref} className='discard-confirmation' aria-label={tr('放弃修改？')}>
    <h2>{tr('放弃修改？')}</h2>
    <p>{tr('关闭后将丢失未保存的修改。')}</p>
    <form method='dialog'><button value='keep'>{tr('继续编辑')}</button>
      <button value='discard'>{tr('放弃修改')}</button></form>
  </dialog>;
}
