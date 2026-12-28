import { bindPath, bindQuery, parseBindQueryString, bindQRPath, parseBindQRLink, type BindPrefill } from './device-bind';
import { sharePath, tokenFromShareLink } from './device-sharing';

export type DeviceScanTarget =
  | { kind: 'bind'; prefill: BindPrefill }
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
  if (!candidate || /^SN_/i.test(candidate) || /[/?=&#\s]/.test(candidate)) return '';
  return candidate.toUpperCase();
}

export function parseDeviceScan(raw: string, shareOrigin: string): DeviceScanTarget | null {
  const token = tokenFromShareLink(raw, shareOrigin);
  if (token) return { kind: 'share', token };
  const prefill = parseBindQRLink(raw, shareOrigin);
  if (prefill) return { kind: 'bind', prefill };
  const path = raw.trim().split(/[?#]/, 1)[0];
  if (path.endsWith(sharePath) || path.includes(sharePath + '/') || path.includes(bindQRPath)) return null;
  const deviceId = deviceIdFromScan(raw);
  if (deviceId) return { kind: 'device', deviceId };
  return null;
}

export function browserBindEntry(search: string): { prefill: BindPrefill; target: string } {
  const raw = search.slice(1);
  if (raw.length <= 2048 && !/(?:^|&)(?:code|device_id)(?:=|&|$)/.test(raw)) {
    const ids = new URLSearchParams(search).getAll('scan_device_id');
    const deviceId = ids.length === 1 ? deviceIdFromScan(ids[0]) : '';
    if (deviceId) return { prefill: { kind: 'device', deviceId }, target: bindPath + '?scan_device_id=' + encodeURIComponent(deviceId) };
  }
  const prefill = parseBindQueryString(raw);
  return { prefill, target: bindPath + bindQuery(prefill) };
}
