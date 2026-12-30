import { useEffect, useRef } from 'react';
import { t } from './i18n';

export function ControlConfirm({ id, question, blocked, answerChoice }: {
  id: string;
  question: string;
  blocked: boolean;
  answerChoice: (accept: boolean) => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const starts = useRef(new Map<number, HTMLButtonElement>());
  useEffect(() => {
    const modal = dialog.current!;
    modal.showModal();
    modal.querySelector('p')?.focus({ preventScroll: true });
    // The opening tap must not generate a compatibility click underneath.
    const suppressMouse = (e: TouchEvent) => {
      if (e.target instanceof HTMLButtonElement) e.preventDefault();
    };
    const reset = () => starts.current.clear();
    const finish = (e: PointerEvent) => starts.current.delete(e.pointerId);
    modal.addEventListener('touchstart', suppressMouse, { passive: false });
    window.addEventListener('pointerup', finish);
    window.addEventListener('pointercancel', finish, true);
    window.addEventListener('scroll', reset, true);
    window.addEventListener('blur', reset);
    document.addEventListener('visibilitychange', reset);
    return () => {
      modal.removeEventListener('touchstart', suppressMouse);
      window.removeEventListener('pointerup', finish);
      window.removeEventListener('pointercancel', finish, true);
      window.removeEventListener('scroll', reset, true);
      window.removeEventListener('blur', reset);
      document.removeEventListener('visibilitychange', reset);
    };
  }, []);
  function validRelease(e: React.PointerEvent<HTMLButtonElement>) {
    const start = starts.current.get(e.pointerId);
    starts.current.delete(e.pointerId);
    return e.button === 0 && start === e.currentTarget && !start.disabled && !document.hidden &&
      document.elementFromPoint(e.clientX, e.clientY) === start;
  }
  function answerButton(accept = false) {
    const answer = () => {
      if (!dialog.current?.open || document.hidden || (accept && blocked)) return;
      starts.current.clear();
      answerChoice(accept);
    };
    return (
      <button
        type="button"
        className={accept ? 'primary' : undefined}
        disabled={accept && blocked}
        onPointerDown={(e) => {
          // The opening tap can generate a click here, but never a new pointerdown.
          if (e.button === 0 && dialog.current?.open && !e.currentTarget.disabled && !document.hidden)
            starts.current.set(e.pointerId, e.currentTarget);
        }}
        onPointerMove={(e) => {
          if (starts.current.get(e.pointerId) === e.currentTarget &&
            document.elementFromPoint(e.clientX, e.clientY) !== e.currentTarget)
            starts.current.delete(e.pointerId);
        }}
        onPointerLeave={(e) => starts.current.delete(e.pointerId)}
        onPointerUp={(e) => { if (validRelease(e)) answer(); }}
        onClick={(e) => { if (e.detail === 0) answer(); }}
      >
        {accept ? t('确定') : t('取消')}
      </button>
    );
  }
  return (
    <dialog
      className="control-confirm"
      ref={dialog}
      aria-labelledby={id}
      onCancel={() => answerChoice(false)}
      // Keep the title focused through WebKit's compatibility mousedown.
      onMouseDown={(e) => e.preventDefault()}
    >
      <p id={id} tabIndex={-1}>{question}</p>
      <div>{answerButton()}{answerButton(true)}</div>
    </dialog>
  );
}
