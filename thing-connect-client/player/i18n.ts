import { defaults } from './controls';
import messages from '../../thing-connect/user-server/user-i18n.json';

window.WebI18n?.addMessages(messages);
export const t = (s: string) => window.WebI18n?.t(s) ?? s;
export const centerLabel = (label: string) => label === defaults.center.label ? t(label) : label;
