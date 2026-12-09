import type { Device } from './devices';

export interface SharedDevice extends Device {
  share_id: string;
}

export const shareApi = '/v1/user/device/shares';
export const sharePage = '/pages/device-share/index';
export const sharePath = '/device-share';
export const shareQRPath = '/device-share/qr/open';

export function validShareToken(value: string) {
  return /^[A-Za-z0-9_-]{42}[AEIMQUYcgkosw048]$/.test(value);
}

export function shareLink(origin: string, token: string, ordinaryLink: boolean) {
  return origin.replace(/\/$/, '') + (ordinaryLink ? shareQRPath : sharePath) + '#' + token;
}

export function tokenFromShareLink(value: string, origin: string) {
  const input = value.trim();
  const base = origin.replace(/\/$/, '');
  for (const path of [shareQRPath, sharePath]) {
    const prefix = base + path + '#';
    if (input.startsWith(prefix)) {
      const token = input.slice(prefix.length);
      return validShareToken(token) ? token : '';
    }
  }
  return '';
}

export function tokenFromWeChatShare(q: string, origin: string) {
  try {
    return tokenFromShareLink(decodeURIComponent(q), origin);
  } catch {
    return '';
  }
}

export type ManagedShare = {
  id: string;
  expires_at: number;
  claimed?: boolean;
  recipient_email?: string;
};

export function isClaimedShare(share: ManagedShare): boolean {
  return share.claimed ?? Boolean(share.recipient_email);
}
