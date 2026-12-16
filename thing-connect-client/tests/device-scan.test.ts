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
  parseDeviceScan(raw: string, shareOrigin: string): { kind: 'share'; token: string } | { kind: 'device'; deviceId: string } | null;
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
