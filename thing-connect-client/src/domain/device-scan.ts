import { tokenFromShareLink } from './device-sharing';

export type DeviceScanTarget =
  | { kind: 'share'; token: string }
  | { kind: 'device'; deviceId: string };

export function deviceIdFromScan(raw: string): string {
  const input = raw.trim();
  if (!input) return '';
  const query = input.match(/[?&](?:device_id|deviceid|sn|id)=([^&#]+)/i);
  let candidate = input;
  if (query) {
    try {
      candidate = decodeURIComponent(query[1]).trim();
    } catch {
      return '';
    }
  }
  if (!candidate || /[/?=&#\s]/.test(candidate)) return '';
  return candidate.toUpperCase();
}

export function parseDeviceScan(raw: string, shareOrigin: string): DeviceScanTarget | null {
  const token = tokenFromShareLink(raw, shareOrigin);
  if (token) return { kind: 'share', token };
  const deviceId = deviceIdFromScan(raw);
  if (deviceId) return { kind: 'device', deviceId };
  return null;
}
