export type Mode = 'hold' | 'click' | 'confirm';
export interface ButtonConfig {
  visible: boolean;
  label: string;
  field: string;
  value: string;
  stop_value: string;
  mode: Mode;
  confirm_text: string;
}
export const directions = ['up', 'right', 'down', 'left'] as const;
export type Direction = (typeof directions)[number];
export interface Config {
  default_collapsed: boolean;
  dpad: {
    visible: boolean;
    field: string;
    mode: 'click' | 'hold';
    values: Record<Direction | 'stop', string>;
  };
  center: ButtonConfig;
  keys: (ButtonConfig & { slot: string })[];
}
export interface ControlsView {
  can_edit: boolean;
  has_override: boolean;
  effective: Config;
  device_default?: Config;
}
const button = (label: string, field: string, value: string): ButtonConfig => ({
  visible: true,
  label,
  field,
  value,
  mode: 'click',
  stop_value: '',
  confirm_text: '',
});
export const defaults: Config = {
  default_collapsed: true,
  dpad: {
    visible: true,
    field: 'dpad',
    mode: 'hold',
    values: { up: 'up', down: 'down', left: 'left', right: 'right', stop: 'stop' },
  },
  center: button('重置', 'center', 'reset'),
  keys: Array.from({ length: 7 }, (_, i) => ({
    slot: 'k' + (i + 1),
    ...button('K' + (i + 1), 'k' + (i + 1), '1'),
  })),
};
export function directionButton(c: Config, d: Direction): ButtonConfig {
  const pad = c.dpad;
  return {
    ...button(d, pad.field, pad.values[d]),
    visible: pad.visible,
    mode: pad.mode,
    stop_value: pad.values.stop,
  };
}
export type Action = 'click' | 'hold_start' | 'hold_ping' | 'hold_stop';
type Send = (control: string, action: Action, field: string, value: string, stopPrevious?: () => void) => void;
export class Holds {
  private held = new Map<
    string,
    { sources: Set<string>; timer: ReturnType<typeof setInterval>; button: ButtonConfig }
  >();
  // A new direction source permanently retires the previous one, even on the same heading.
  private steering?: { source: string; control: string; button: ButtonConfig };
  private send: Send;
  private changed?: (control: string) => void;
  constructor(send: Send, changed?: (control: string) => void) {
    this.changed = changed;
    this.send = send;
  }
  isHeld(control: string) {
    return this.held.has(control);
  }
  press(control: string, b: ButtonConfig, source: string) {
    if (!b.visible) return;
    if (b.mode !== 'hold') {
      this.send(control, 'click', b.field, b.value);
      return;
    }
    if (control.startsWith('dpad_')) {
      if (this.steering?.source === source && this.steering.control === control) return;
      this.steering = { source, control, button: b };
      this.updateDirection();
      return;
    }
    const current = this.held.get(control);
    if (current) current.sources.add(source);
    else this.start(control, b, new Set([source]));
  }
  hasActive() {
    return this.held.size > 0;
  }
  isSteering(source: string) {
    return this.steering?.source === source;
  }
  private start(control: string, button: ButtonConfig, sources: Set<string>, stopPrevious?: () => void) {
    const { field, value } = button;
    const timer = setInterval(() => this.send(control, 'hold_ping', field, value), 200);
    this.held.set(control, { sources, button, timer });
    this.send(control, 'hold_start', field, value, stopPrevious);
    this.changed?.(control);
  }
  private updateDirection() {
    const next = this.steering;
    const current = [...this.held.keys()].find(id => id.startsWith('dpad_'));
    if (current === next?.control) return;
    // A seamless handoff retires the old timer, but keeps its exact brake
    // command available if the replacement cannot be submitted.
    const stopPrevious = current ? this.stop(current, !next) : undefined;
    if (next) this.start(next.control, next.button, new Set(), stopPrevious);
  }
  release(source: string) {
    if (this.isSteering(source)) {
      this.steering = undefined;
      this.updateDirection();
    }
    for (const [id, h] of this.held) if (h.sources.delete(source) && !h.sources.size) this.stop(id, true);
  }
  releaseKeyboard() {
    if (this.steering && !this.steering.source.startsWith('p')) {
      this.steering = undefined;
      this.updateDirection();
    }
    for (const [id, h] of this.held) {
      if (id.startsWith('dpad_')) continue;
      for (const source of [...h.sources]) if (!source.startsWith('p')) h.sources.delete(source);
      if (!h.sources.size) this.stop(id, true);
    }
  }
  stopControl(control: string, notify = false) {
    if (this.isHeld(control) && control.startsWith('dpad_')) this.steering = undefined;
    this.stop(control, notify);
  }
  private stop(id: string, notify: boolean) {
    const h = this.held.get(id);
    if (!h) return;
    this.held.delete(id);
    clearInterval(h.timer);
    const { field, stop_value } = h.button;
    const sendStop = () => this.send(id, 'hold_stop', field, stop_value || 'stop');
    if (notify) sendStop();
    this.changed?.(id);
    return sendStop;
  }
  clear(notify = true) {
    this.steering = undefined;
    for (const id of this.held.keys()) this.stop(id, notify);
  }
}
