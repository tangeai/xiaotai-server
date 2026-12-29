import type { PlayerState } from './session';
import { defaults } from './controls';
import messages from '../../thing-connect/user-server/user-i18n.json';

window.WebI18n?.addMessages(messages);
export const t = (s: string) => window.WebI18n?.t(s) ?? s;

// Only the inherited system label is UI copy. The public stream patch also
// identifies explicit device labels for guests without a device_default view.
export function centerLabel(state: PlayerState, label: string) {
  const base = state.controls?.device_default?.center.label ?? state.offlineLayout?.deviceCenterLabel;
  if (state.profile?.controls?.center?.label !== undefined || (base !== undefined && base !== label))
    return label;
  return label === defaults.center.label ? t(label) : label;
}
