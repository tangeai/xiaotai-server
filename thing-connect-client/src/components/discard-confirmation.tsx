import { confirmModal } from '../platform/confirm-modal';
import { useEffect, useRef } from 'react';
import { tr } from '../platform/translate';

export function DiscardConfirmation({ decide }: { decide(discard: boolean): void }) {
  const latest = useRef(decide);
  latest.current = decide;
  useEffect(() => {
    let active = true;
    void confirmModal({
      title: tr('放弃修改？'), content: tr('关闭后将丢失未保存的修改。'),
      cancelText: tr('继续编辑'), confirmText: tr('放弃修改'),
    }).then(result => { if (active) latest.current(result.confirm); },
      () => { if (active) latest.current(false); });
    return () => { active = false; };
  }, []);
  return null;
}
