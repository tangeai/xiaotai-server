import { useEffect, useRef, useState } from 'react';
import { defaults, directions, directionButton, type Direction, type ButtonConfig } from './controls';
import { Drawer, t } from './control-drawer';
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
}: {
  state: PlayerState;
  media?: MediaSession;
  device: string;
}) {
  const config = state.controls?.effective ?? defaults;
  const [editing, edit] = useState(false);
  const [pending, confirm] = useState<Command>();
  const dialog = useRef<HTMLDialogElement>(null);
  const blocked = !state.connected || state.connecting || state.talking || !!state.inCall;
  const holds = media?.holds;
  function invoke(id: string, b: ButtonConfig, source: string) {
    if (blocked || editing || pending || document.hidden || !b.visible) return;
    if (b.mode === 'confirm') {
      holds?.clear();
      confirm({ id, b });
    } else holds?.press(id, b, source);
  }
  useEffect(() => {
    if (pending) dialog.current?.showModal();
  }, [pending]);
  useEffect(() => () => holds?.clear(), [holds]);
  useEffect(() => {
    const down = (e: KeyboardEvent) => {
      if (
        blocked ||
        pending ||
        editing ||
        e.ctrlKey ||
        e.metaKey ||
        e.altKey ||
        (e.target instanceof HTMLElement &&
          e.target.closest('input,textarea,select,[contenteditable],dialog'))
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
  function button(id: string, b: ButtonConfig, label = t(b.label), className = '') {
    if (!b.visible) return null;
    const hold = b.mode === 'hold';
    const release = (e: React.PointerEvent) => holds?.release('p' + e.pointerId);
    return (
      <button
        key={id}
        type="button"
        className={className}
        data-control={id}
        disabled={blocked}
        aria-label={id.startsWith('dpad_') ? id : label}
        aria-pressed={!!state.active?.[id]}
        onContextMenu={(e) => e.preventDefault()}
        onPointerDown={(e) => {
          if (!hold || e.button !== 0) return;
          e.preventDefault();
          e.currentTarget.setPointerCapture(e.pointerId);
          invoke(id, b, 'p' + e.pointerId);
        }}
        onPointerUp={release}
        onPointerCancel={release}
        onLostPointerCapture={release}
        onKeyDown={(e) => {
          if (hold && ['Space', 'Enter'].includes(e.code)) {
            e.preventDefault();
            if (!e.repeat) invoke(id, b, e.code);
          }
        }}
        onBlur={() => {
          if (hold) {
            holds?.release('Space');
            holds?.release('Enter');
          }
        }}
        onClick={() => {
          if (!hold) invoke(id, b, 'click');
        }}
      >
        {label}
      </button>
    );
  }
  const keys = config.keys.map((k) => button(k.slot, k));
  const pad = config.dpad.visible || config.center.visible;
  return (
    <aside className="hardware">
      <div className="hardware-title">
        <strong>{t('硬件控制')}</strong>
        {state.controls?.can_edit && (
          <button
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
              {button('center', config.center, t(config.center.label), 'center')}
            </div>
            <div>{keys.slice(5)}</div>
          </>
        ) : (
          keys.slice(3)
        )}
      </div>
      <div className="main-keys">{keys.slice(0, 3)}</div>
      {editing && state.controls?.can_edit && (
        <Drawer
          device={device}
          view={state.controls}
          close={() => edit(false)}
          saved={(view) => media?.updateControls(state.epoch!, view)}
        />
      )}
      {pending && (
        <dialog ref={dialog} aria-labelledby="question" onCancel={() => confirm(undefined)}>
          <p id="question">
            {pending.b.confirm_text || t('确定执行「{p0}」吗？').replace('{p0}', t(pending.b.label))}
          </p>
          <div className="hardware-title">
            <button onClick={() => confirm(undefined)}>{t('取消')}</button>
            <button
              className="primary"
              disabled={blocked}
              onClick={() => {
                confirm(undefined);
                holds?.press(pending.id, pending.b, 'confirm');
              }}
            >
              {t('确定')}
            </button>
          </div>
        </dialog>
      )}
    </aside>
  );
}
