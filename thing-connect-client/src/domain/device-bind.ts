export const bindPage = '/pages/bind/index';
export const bindPath = '/bind';
export const bindQRPath = '/bind/qr/open';

export type BindPrefill =
  | { kind: 'blank' }
  | { kind: 'code'; code: string }
  | { kind: 'device'; deviceId: string };

export function bindQuery(prefill: BindPrefill) {
  if (prefill.kind === 'code') return '?code=' + prefill.code;
  if (prefill.kind === 'device') return '?device_id=' + encodeURIComponent(prefill.deviceId);
  return '';
}

// Keep bare and duplicate keys visible. Only the outer WeChat q is URL-decoded.
export function parseBindQueryString(raw: string): BindPrefill {
  // WeChat can supply literal Unicode in otherwise ignored fields.
  if (raw.length > 2048 || encodeURIComponent(raw).replace(/%../g, '_').length > 2048) return { kind: 'blank' };
  const fields = raw.split('&');
  for (const key of ['code', 'device_id']) {
    const matches = fields.filter(field => field === key || field.startsWith(key + '='));
    if (!matches.length) continue;
    if (matches.length !== 1) break;
    const value = matches[0].slice(key.length + 1);
    if (key === 'code' && /^[0-9]{6}$/.test(value)) return { kind: 'code', code: value };
    if (key === 'device_id' && /^[A-Za-z0-9]{12}$/.test(value)) return { kind: 'device', deviceId: value.toUpperCase() };
    break;
  }
  return { kind: 'blank' };
}

export function parseBindQRLink(raw: string, expectedOrigin: string): BindPrefill | null {
  const base = expectedOrigin.replace(/\/$/, '');
  if (!/^https?:\/\/[^/?#@\\\s]+$/.test(base)) return null;
  const link = raw.trim().split('#', 1)[0];
  const index = link.indexOf('?');
  const path = index < 0 ? link : link.slice(0, index);
  if (path !== base + bindQRPath && path !== base + bindPath) return null;
  return parseBindQueryString(index < 0 ? '' : link.slice(index + 1));
}

export function parseWeChatBindQR(q: string, expectedOrigin: string): BindPrefill | null {
  try {
    return parseBindQRLink(decodeURIComponent(q), expectedOrigin);
  } catch {
    return null;
  }
}
