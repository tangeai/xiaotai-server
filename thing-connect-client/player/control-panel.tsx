import { useEffect, useRef, useState } from 'react';
import { defaults, directions, directionButton, type Direction, type ButtonConfig } from './controls';
import { Drawer } from './control-drawer';
import { centerLabel, t } from './i18n';
import type { MediaSession, PlayerState } from './session';

const shortcuts: Record<string, Direction> = {
  ArrowUp: 'up',
  KeyW: 'up',
  ArrowDown: 'down',
  KeyS: 'down',
  ArrowLeft: 'left',
  KeyA: 'left',
  ArrowRight: 'right',
  KeyD: 'right',
};
type Command = { id: string; b: ButtonConfig };

export function Panel({
  state,
  media,
  device,
  editing,
  edit,
}: {
  editing: boolean;
  edit: (open: boolean) => void;
  state: PlayerState;
  media?: MediaSession;
  device: string;
}) {
  const config = state.controls?.effective ?? state.offlineLayout?.config ?? defaults;
  const centerName = centerLabel(state, config.center.label);
  const [pending, confirm] = useState<Command>();
  const dialog = useRef<HTMLDialogElement>(null);
  const blocked = !state.connected || state.connecting || !!state.inCall;
  const holds = media?.holds;
  const unavailable = blocked || editing || !!pending;
  const spaceTarget = useRef<HTMLButtonElement>();
  const starts = useRef(new Map<number, { target: HTMLButtonElement; x: number; y: number }>());
  useEffect(() => {
    const reset = () => {
      starts.current.clear();
      spaceTarget.current = undefined;
    };
    // Clean up outside releases after the button's pointerup handler.
    const finish = (e: PointerEvent) => starts.current.delete(e.pointerId);
    const scroll = () => starts.current.clear();
    window.addEventListener('scroll', scroll, { passive: true, capture: true });
    window.addEventListener('pointerup', finish);
    window.addEventListener('pointercancel', finish, true);
    window.addEventListener('blur', reset);
    document.addEventListener('visibilitychange', reset);
    return () => {
      window.removeEventListener('scroll', scroll, true);
      window.removeEventListener('pointerup', finish);
      window.removeEventListener('pointercancel', finish, true);
      window.removeEventListener('blur', reset);
      document.removeEventListener('visibilitychange', reset);
    };
  }, []);
  useEffect(() => {
    if (unavailable) {
      starts.current.clear();
      spaceTarget.current = undefined;
    }
  }, [unavailable, blocked, pending]);
  function invoke(id: string, b: ButtonConfig, source: string) {
    if (unavailable || document.hidden || document.querySelector('dialog[open]') || !b.visible) return;
    if (b.mode === 'confirm') {
      holds?.clear();
      confirm({ id, b });
    } else holds?.press(id, b, source);
  }
  useEffect(() => {
    const modal = dialog.current;
    if (!pending || !modal) return;
    modal.showModal();
    // Closing on pointerup must not retarget a compatibility click to the panel below.
    const suppressMouse = (e: TouchEvent) => {
      if (e.target instanceof HTMLButtonElement) e.preventDefault();
    };
    modal.addEventListener('touchstart', suppressMouse, { passive: false });
    return () => modal.removeEventListener('touchstart', suppressMouse);
  }, [pending]);
  useEffect(() => () => holds?.clear(), [holds]);
  useEffect(() => {
    const down = (e: KeyboardEvent) => {
      if (
        !document.hasFocus() ||
        document.querySelector('dialog[open]') ||
        blocked ||
        pending ||
        editing ||
        e.ctrlKey ||
        e.metaKey ||
        e.altKey ||
        (e.target instanceof HTMLElement &&
          e.target.closest('input,textarea,select,[contenteditable],dialog,.control-toast'))
      )
        return;
      const dir = shortcuts[e.code];
      if ((!dir && e.code !== 'Space') || (e.code === 'Space' && e.target instanceof HTMLButtonElement))
        return;
      e.preventDefault();
      if (e.repeat) return;
      if (dir) invoke('dpad_' + dir, directionButton(config, dir), e.code);
      else invoke('center', config.center, e.code);
    };
    const up = (e: KeyboardEvent) => holds?.release(e.code);
    window.addEventListener('keydown', down);
    window.addEventListener('keyup', up);
    return () => {
      window.removeEventListener('keydown', down);
      window.removeEventListener('keyup', up);
    };
  });
  function validRelease(e: React.PointerEvent<HTMLButtonElement>) {
    const start = starts.current.get(e.pointerId)?.target;
    starts.current.delete(e.pointerId);
    return e.button === 0 && start === e.currentTarget && !start.disabled && !document.hidden &&
      document.elementFromPoint(e.clientX, e.clientY) === start;
  }
  function answerButton(command?: Command) {
    const answer = () => {
      if (!dialog.current?.open || document.hidden || (command && blocked)) return;
      starts.current.clear();
      confirm(undefined);
      if (command) holds?.press(command.id, command.b, 'confirm');
    };
    return (
      <button
        type="button"
        className={command && 'primary'}
        disabled={!!command && blocked}
        onPointerDown={(e) => {
          // The opening tap can generate a click here, but never a new pointerdown.
          if (e.button === 0 && dialog.current?.open && !e.currentTarget.disabled && !document.hidden)
            starts.current.set(e.pointerId, { target: e.currentTarget, x: e.clientX, y: e.clientY });
        }}
        onPointerMove={(e) => {
          if (starts.current.get(e.pointerId)?.target === e.currentTarget &&
            document.elementFromPoint(e.clientX, e.clientY) !== e.currentTarget)
            starts.current.delete(e.pointerId);
        }}
        onPointerLeave={(e) => starts.current.delete(e.pointerId)}
        onPointerUp={(e) => { if (validRelease(e)) answer(); }}
        onClick={(e) => { if (e.detail === 0) answer(); }}
      >
        {command ? t('确定') : t('取消')}
      </button>
    );
  }
  function button(id: string, b: ButtonConfig, label = b.label, className = '') {
    if (!b.visible) return null;
    const hold = b.mode === 'hold';
    const release = (e: React.PointerEvent) => holds?.release('p' + e.pointerId);
    return (
      <button
        key={id}
        type="button"
        className={className}
        data-control={id}
        data-mode={b.mode}
        title={id.startsWith('dpad_') ? undefined : label}
        data-held={id.startsWith('dpad_') && hold ? holds?.isHeld(id) : undefined}
        disabled={blocked}
        aria-label={id.startsWith('dpad_') ? id : label}
        aria-pressed={!!state.active?.[id]}
        onContextMenu={(e) => e.preventDefault()}
        onPointerDown={(e) => {
          if (!hold || e.button !== 0) return;
          e.preventDefault();
          if (starts.current.get(e.pointerId)?.target !== e.currentTarget) return;
          e.currentTarget.setPointerCapture(e.pointerId);
          invoke(id, b, 'p' + e.pointerId);
        }}
        onPointerMove={(e) => {
          const start = starts.current.get(e.pointerId);
          if (!hold && start && Math.hypot(e.clientX - start.x, e.clientY - start.y) > 10)
            starts.current.delete(e.pointerId);
          if (hold && e.currentTarget.hasPointerCapture(e.pointerId) &&
            document.elementFromPoint(e.clientX, e.clientY) !== e.currentTarget) release(e);
        }}
        onPointerUp={(e) => {
          if (hold) return release(e);
          // WebKit may synthesize a mouse click with a different pointer ID.
          // Match the original pointer and hit-test through implicit touch capture.
          if (validRelease(e)) invoke(id, b, 'click');
        }}
        onPointerCancel={release}
        onLostPointerCapture={release}
        onKeyDown={(e) => {
          if (e.key === 'Enter' && e.repeat) e.preventDefault();
          if (!e.repeat && !unavailable && e.code === 'Space') spaceTarget.current = e.currentTarget;
          if (hold && ['Space', 'Enter'].includes(e.code)) {
            e.preventDefault();
            if (!e.repeat) invoke(id, b, e.code);
          }
        }}
        onKeyUp={(e) => {
          if (e.code === 'Space') {
            if (spaceTarget.current !== e.currentTarget) e.preventDefault();
            spaceTarget.current = undefined;
          }
        }}
        onBlur={() => {
          spaceTarget.current = undefined;
          if (hold) {
            holds?.release('Space');
            holds?.release('Enter');
          }
        }}
        onClick={(e) => {
          // Pointer activation already ran on release. Keep keyboard and assistive clicks.
          if (!hold && e.detail === 0) invoke(id, b, 'click');
        }}
      >
        {!id.startsWith('dpad_') ? <span>{label}</span> : label}
      </button>
    );
  }
  const keys = config.keys.map((k) => button(k.slot, k));
  const pad = config.dpad.visible || config.center.visible;
  return (
    <aside
      className="hardware"
      aria-label={t('硬件控制')}
      onPointerDownCapture={(e) => {
        // A release is valid only if the initial press was enabled.
        starts.current.delete(e.pointerId);
        const target = e.target;
        if (e.button === 0 && !unavailable && !document.hidden &&
          target instanceof HTMLButtonElement && target.dataset.control && !target.disabled)
          starts.current.set(e.pointerId, { target, x: e.clientX, y: e.clientY });
      }}
    >
      <div className="hardware-card">
        <div className="hardware-title">
          <strong>{t('设备控制')}</strong>
          {(state.controls?.can_edit || state.offlineLayout?.showEdit) && (
            <button
              disabled={!state.connected}
              onClick={() => {
                holds?.clear();
                edit(true);
              }}
            >
              ⚙ {t('自定义')}
            </button>
          )}
        </div>
        <div className="wheel-row">
          {pad ? (
            <>
              <div>{keys.slice(3, 5)}</div>
              <div className={config.dpad.visible ? 'wheel' : 'hub'}>
                {directions.map((d) => button('dpad_' + d, directionButton(config, d), '▲', d))}
                {button('center', config.center, centerName, 'center')}
              </div>
              <div>{keys.slice(5)}</div>
            </>
          ) : (
            keys.slice(3)
          )}
        </div>
        <div className="main-keys">{keys.slice(0, 3)}</div>
      </div>
      {editing && state.controls?.can_edit && (
        <Drawer
          state={state}
          media={media}
          device={device}
          view={state.controls}
          close={() => edit(false)}
          saved={(view) => media?.updateControls(state.epoch!, view)}
        />
      )}
      {pending && (
        <dialog ref={dialog} aria-labelledby="question" onCancel={() => confirm(undefined)}>
          <p id="question">
            {pending.b.confirm_text || t('确定执行「{p0}」吗？').replace('{p0}', () => pending.id === 'center' ? centerName : pending.b.label)}
          </p>
          <div className="hardware-title">
            {answerButton()}
            {answerButton(pending)}
          </div>
        </dialog>
      )}
    </aside>
  );
}
