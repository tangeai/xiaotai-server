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
type Send = (control: string, action: Action, field: string, value: string) => void;
export class Holds {
  private held = new Map<
    string,
    { sources: Set<string>; timer: ReturnType<typeof setInterval>; button: ButtonConfig }
  >();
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
    const current = this.held.get(control);
    if (current) {
      current.sources.add(source);
      return;
    }
    const timer = setInterval(() => this.send(control, 'hold_ping', b.field, b.value), 250);
    this.held.set(control, { sources: new Set([source]), button: b, timer });
    this.send(control, 'hold_start', b.field, b.value);
    this.changed?.(control);
  }
  release(source: string) {
    for (const [id, h] of this.held) if (h.sources.delete(source) && !h.sources.size) this.stop(id, true);
  }
  private stop(id: string, notify: boolean) {
    const h = this.held.get(id);
    if (!h) return;
    this.held.delete(id);
    clearInterval(h.timer);
    if (notify) this.send(id, 'hold_stop', h.button.field, h.button.stop_value || 'stop');
    this.changed?.(id);
  }
  clear(notify = true) {
    for (const id of this.held.keys()) this.stop(id, notify);
  }
}
