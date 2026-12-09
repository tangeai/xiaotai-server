import type { Device } from './devices';

export interface SharedDevice extends Device {
  share_id: string;
}

export const shareApi = '/v1/user/device/shares';
export const sharePage = '/pages/device-share/index';
export const sharePath = '/device-share';

export function validShareToken(value: string) {
  return /^[A-Za-z0-9_-]{43}$/.test(value);
}

export function shareLink(origin: string, token: string) {
  return origin.replace(/\/$/, '') + sharePath + '#' + token;
}

export function tokenFromShareLink(value: string, origin: string) {
  const prefix = shareLink(origin, '');
  const input = value.trim();
  const token = input.startsWith(prefix) ? input.slice(prefix.length) : '';
  return validShareToken(token) ? token : '';
}
