import { useState } from 'react';
import { DiscardConfirmation } from './discard-confirmation';

export function useSheetDismiss(close: () => void, dirty: boolean, busy?: boolean) {
  const [confirming, setConfirming] = useState(false);
  function dismiss() {
    if (busy || confirming) return;
    if (dirty) setConfirming(true);
    else close();
  }
  function decide(discard: boolean) {
    setConfirming(false);
    if (discard && !busy) close();
  }
  return { dismiss, confirmation: confirming && <DiscardConfirmation decide={decide} /> };
}
