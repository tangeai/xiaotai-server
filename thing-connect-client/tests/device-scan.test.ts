import assert from 'node:assert/strict';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import { shareLink } from '../src/domain/device-sharing.ts';
import { loadSource } from './helpers/load-source.ts';

const { deviceIdFromScan, parseDeviceScan } = loadSource(
  fileURLToPath(new URL('../src/domain/device-scan.ts', import.meta.url)),
  {},
) as {
  deviceIdFromScan(raw: string): string;
  parseDeviceScan: typeof import('../src/domain/device-scan.ts').parseDeviceScan;
};

const origin = 'https://xiaotai.chat';
const validToken = 'A'.repeat(42) + 'A';

test('parseDeviceScan recognizes share QR links for the current origin', () => {
  assert.deepEqual(
    { ...parseDeviceScan(shareLink(origin, validToken, true), origin) },
    { kind: 'share', token: validToken },
  );
  assert.deepEqual(
    { ...parseDeviceScan(shareLink(origin, validToken, false), origin) },
    { kind: 'share', token: validToken },
  );
});

test('parseDeviceScan rejects foreign share links instead of treating them as device IDs', () => {
  assert.equal(parseDeviceScan(shareLink('https://other.example', validToken, true), origin), null);
  assert.equal(parseDeviceScan('https://xiaotai.chat/device-share#invalid', origin), null);
});

test('parseDeviceScan recognizes plain device IDs and query-encoded device URLs', () => {
  assert.deepEqual(
    { ...parseDeviceScan('  abc-12345  ', origin) },
    { kind: 'device', deviceId: 'ABC-12345' },
  );
  assert.deepEqual(
    { ...parseDeviceScan('https://example.com/bind?device_id=dev_001&foo=bar', origin) },
    { kind: 'device', deviceId: 'DEV_001' },
  );
  assert.deepEqual(
    { ...parseDeviceScan('https://example.com/q?sn=sn-9988', origin) },
    { kind: 'device', deviceId: 'SN-9988' },
  );
});

test('deviceIdFromScan rejects URLs without device parameters and malformed strings', () => {
  assert.equal(deviceIdFromScan(''), '');
  assert.equal(deviceIdFromScan('https://example.com/plain'), '');
  assert.equal(deviceIdFromScan('hello world'), '');
  assert.equal(deviceIdFromScan('foo#bar'), '');
  assert.equal(deviceIdFromScan('https://example.com/?id=%E0%A4%A'), '');
});

test('bind links are handled before legacy query aliases and never cross QR categories', () => {
  const link = origin + '/bind/qr/open';
  for (const [suffix, prefill] of [
    ['', { kind: 'blank' }],
    ['?code=123456', { kind: 'code', code: '123456' }],
    ['?device_id=tirz00000001', { kind: 'device', deviceId: 'TIRZ00000001' }],
    ['?device_id=TIRZ00000001&code=000001', { kind: 'code', code: '000001' }],
    ['?device_id=sn_TIRZ00000001', { kind: 'blank' }],
    ['?code=bad&device_id=TIRZ00000001', { kind: 'blank' }],
    ['?code=123456&code', { kind: 'blank' }],
    ['?sn=TIRZ00000001', { kind: 'blank' }],
    ['#?device_id=TIRZ00000001', { kind: 'blank' }],
  ] as const) {
    assert.deepEqual(structuredClone(parseDeviceScan(link + suffix, origin)), { kind: 'bind', prefill });
  }
  for (const input of [
    'sn_TIRZ00000001', 'SN_DEV_001', 'https://example.test/q?id=sn_123',
    'https://example.test/bind/qr/open?device_id=TIRZ00000001',
    origin + '/device-share/qr/open?device_id=TIRZ00000001',
    origin + '/device-share?sn=ABC-12345#bad', 'some text', 'https://example.test/plain',
  ]) assert.equal(parseDeviceScan(input, origin), null);
  for (const name of ['device_id', 'deviceid', 'sn', 'id']) {
    assert.equal(deviceIdFromScan('https://example.test/q?' + name + '=dev_001'), 'DEV_001');
  }
});
