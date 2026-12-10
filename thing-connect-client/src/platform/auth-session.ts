const cooldownKey = 'auth.code-cooldowns';
const accountKey = 'auth.next-account';
let cooldowns: Record<string, number> = {};
let next: { mode: string; account: string } | undefined;

function codeCooldowns(): Record<string, number> {
  if (process.env.TARO_ENV === 'h5') {
    try { return { ...JSON.parse(sessionStorage.getItem(cooldownKey) || '{}'), ...cooldowns }; }
    catch { /* Storage can be unavailable in private browsing. */ }
  }
  return cooldowns;
}

export function codeCooldown(account: string): number {
  return Math.max(0, Math.ceil(((codeCooldowns()[account] || 0) - Date.now()) / 1000));
}

export function startCodeCooldown(account: string): void {
  const now = Date.now();
  cooldowns = Object.fromEntries(Object.entries(codeCooldowns()).filter(([, until]) => until > now));
  cooldowns[account] = now + 60000;
  if (process.env.TARO_ENV === 'h5') {
    try { sessionStorage.setItem(cooldownKey, JSON.stringify(cooldowns)); }
    catch { /* Keep the current page usable. */ }
  }
}

export function passAuthAccount(mode: string, account: string): void {
  next = { mode, account };
  if (process.env.TARO_ENV === 'h5') {
    try { sessionStorage.setItem(accountKey, JSON.stringify(next)); }
    catch { /* The target page can request the account again. */ }
  }
}

export function takeAuthAccount(mode: string): string | undefined {
  let saved = next;
  next = undefined;
  if (process.env.TARO_ENV === 'h5') {
    try {
      saved = JSON.parse(sessionStorage.getItem(accountKey) || 'null') ?? saved;
      sessionStorage.removeItem(accountKey);
    } catch { /* The account field can use its normal default. */ }
  }
  return saved?.mode === mode ? saved.account : undefined;
}
