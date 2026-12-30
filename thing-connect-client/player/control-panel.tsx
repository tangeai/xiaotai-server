import { useEffect, useRef, useState } from 'react';
import { defaults, directions, directionButton, type Direction, type ButtonConfig } from './controls';
import { ControlConfirm } from './control-confirm';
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
    const finish = (e: PointerEvent) => {
      starts.current.delete(e.pointerId);
      holds?.release('p' + e.pointerId);
    };
    const scroll = () => { reset(); holds?.clear(); };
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
  }, [holds]);
  useEffect(() => {
    if (unavailable) {
      holds?.clear();
      starts.current.clear();
      spaceTarget.current = undefined;
    }
  }, [unavailable, holds]);
  function invoke(id: string, b: ButtonConfig, source: string) {
    if (unavailable || document.hidden || document.querySelector('dialog[open]') || !b.visible) return;
    if (b.mode === 'confirm') {
      holds?.clear();
      confirm({ id, b });
    } else holds?.press(id, b, source);
  }
  useEffect(() => () => holds?.clear(), [holds]);
  useEffect(() => {
    const down = (e: KeyboardEvent) => {
      if (e.key === 'Meta') {
        spaceTarget.current = undefined;
        holds?.releaseKeyboard();
      }
      if (
        e.isComposing ||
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
    const up = (e: KeyboardEvent) => {
      if (e.key === 'Meta') holds?.releaseKeyboard();
      else holds?.release(e.code);
    };
    window.addEventListener('keydown', down);
    window.addEventListener('keyup', up);
    return () => {
      window.removeEventListener('keydown', down);
      window.removeEventListener('keyup', up);
    };
  }, [holds, config, blocked, pending, editing]);
  function validRelease(e: React.PointerEvent<HTMLButtonElement>) {
    const start = starts.current.get(e.pointerId)?.target;
    starts.current.delete(e.pointerId);
    return e.button === 0 && start === e.currentTarget && !start.disabled && !document.hidden &&
      document.elementFromPoint(e.clientX, e.clientY) === start;
  }
  function button(id: string, b: ButtonConfig, label = b.label, className = '') {
    if (!b.visible) return null;
    const hold = b.mode === 'hold';
    const wheel = hold && id.startsWith('dpad_');
    const release = (e: React.PointerEvent) => holds?.release('p' + e.pointerId);
    return (
      <button
        key={id}
        type="button"
        className={className}
        data-control={id}
        data-mode={b.mode}
        title={id.startsWith('dpad_') ? undefined : label}
        data-held={hold ? holds?.isHeld(id) : undefined}
        disabled={blocked}
        aria-label={id.startsWith('dpad_') ? id : label}
        aria-pressed={!!state.active?.[id]}
        onContextMenu={(e) => e.preventDefault()}
        onPointerDown={(e) => {
          if (!hold || wheel || e.button !== 0) return;
          e.preventDefault();
          if (starts.current.get(e.pointerId)?.target !== e.currentTarget) return;
          capture(e);
          invoke(id, b, 'p' + e.pointerId);
        }}
        onPointerMove={(e) => {
          const start = starts.current.get(e.pointerId);
          if (!hold && start && Math.hypot(e.clientX - start.x, e.clientY - start.y) > 10)
            starts.current.delete(e.pointerId);
          if (hold && !wheel &&
            document.elementFromPoint(e.clientX, e.clientY) !== e.currentTarget) release(e);
        }}
        onPointerUp={(e) => {
          if (wheel) return;
          if (hold) return release(e);
          // WebKit may synthesize a mouse click with a different pointer ID.
          // Match the original pointer and hit-test through implicit touch capture.
          if (validRelease(e)) invoke(id, b, 'click');
        }}
        onPointerCancel={release}
        onLostPointerCapture={wheel ? undefined : release}
        onPointerLeave={(e) => {
          if (hold && !wheel && !e.currentTarget.hasPointerCapture?.(e.pointerId)) release(e);
        }}
        onKeyDown={(e) => {
          if (e.ctrlKey || e.metaKey || e.altKey || e.nativeEvent.isComposing) {
            if (['Space', 'Enter', 'NumpadEnter'].includes(e.code)) e.preventDefault();
            return;
          }
          if (e.key === 'Enter' && e.repeat) e.preventDefault();
          if (!e.repeat && !unavailable && e.code === 'Space') spaceTarget.current = e.currentTarget;
          if (hold && ['Space', 'Enter', 'NumpadEnter'].includes(e.code)) {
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
            holds?.release('NumpadEnter');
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
  function capture(e: React.PointerEvent) {
    try { e.currentTarget.setPointerCapture(e.pointerId); } catch { /* Leave and window release are fallbacks. */ }
  }
  function steer(e: React.PointerEvent<HTMLDivElement>) {
    const wheel = e.currentTarget;
    const source = 'p' + e.pointerId;
    const rect = wheel.getBoundingClientRect();
    const x = e.clientX - rect.left - rect.width / 2;
    const y = e.clientY - rect.top - rect.height / 2;
    const radius = Math.hypot(x, y);
    const center = wheel.querySelector('.center')?.getBoundingClientRect();
    if (radius <= (center?.width ?? 0) / 2 || radius > rect.width / 2) {
      holds?.release(source);
      return;
    }
    const dir = directions[(Math.round(Math.atan2(x, -y) / (Math.PI / 2)) + 4) % 4];
    invoke('dpad_' + dir, directionButton(config, dir), source);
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
              <div className={config.dpad.visible ? 'wheel' : 'hub'}
                data-mode={config.dpad.mode}
                onPointerDown={(e) => {
                  if (!config.dpad.visible || config.dpad.mode !== 'hold' || e.button !== 0 || unavailable ||
                    (e.target !== e.currentTarget && !starts.current.get(e.pointerId)?.target.dataset.control?.startsWith('dpad_'))) return;
                  e.preventDefault();
                  capture(e);
                  steer(e);
                }}
                onPointerMove={(e) => { if (holds?.isSteering('p' + e.pointerId)) steer(e); }}
                onLostPointerCapture={(e) => {
                  if (e.target === e.currentTarget) holds?.release('p' + e.pointerId);
                }}
                onPointerLeave={(e) => {
                  if (!e.currentTarget.hasPointerCapture?.(e.pointerId)) holds?.release('p' + e.pointerId);
                }}
              >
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
        <ControlConfirm id="question" blocked={blocked}
          question={pending.b.confirm_text || t('确定执行「{p0}」吗？').replace('{p0}', () => pending.id === 'center' ? centerName : pending.b.label)}
          answerChoice={(accept) => {
            confirm(undefined);
            if (accept) holds?.press(pending.id, pending.b, 'confirm');
          }}
        />
      )}
    </aside>
  );
}
