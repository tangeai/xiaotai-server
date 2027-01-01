import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { csvCell, percent, interval, weekName } from './report.ts';
import cities from './cities.json' with { type: 'json' };
test('natural weeks use Beijing midnight and ISO week years', () => {
  const now = new Date('2026-12-31T16:01:00Z');
  assert.deepEqual(interval('本月', now), ['2027-01-01', '2027-01-01']);
  assert.deepEqual(interval('上月', now), ['2026-12-01', '2026-12-31']);
  assert.deepEqual(interval('近 4 周', now), ['2026-12-07', '2027-01-01']);
  assert.deepEqual(interval('近 8 周', now), ['2026-11-09', '2027-01-01']);
  assert.equal(weekName('2027-01-01'), '2026-W53');
  assert.equal(weekName('2027-01-04'), '2027-W01');
});
test('CSV quotes fields and neutralizes spreadsheet formulas', () => {
  for (const s of ['=1', '+1', '-1', '@a', '\tX', '\rX', '\nX', '  =SUM(1)', '＠A'])
    assert.equal(csvCell(s), '"\'' + s + '"');
  assert.equal(csvCell('a,"b"\nc'), '"a,""b""\nc"');
});
test('null rates stay distinct from zero', () => {
  assert.equal(percent(null), '—');
  assert.equal(percent(0), '0.0%');
});
test('all 34 divisions match the IP locator exactly', () => {
  const src = readFileSync(
    new URL('../../../../../internal/iplocation/divisions.go', import.meta.url),
    'utf8',
  );
  const provinces = [...src.matchAll(/\{"([^"]+)"/g)].map((m) => m[1]);
  assert.equal(provinces.length, 34);
  assert.deepEqual(Object.keys(cities), provinces);
  assert.ok(Object.values(cities).flatMap((c) => Object.keys(c)).length >= 330);
});
