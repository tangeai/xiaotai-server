import messages from '../../thing-connect/user-server/user-i18n.json';

window.WebI18n?.addMessages(messages);
export const t = (s: string) => window.WebI18n?.t(s) ?? s;
