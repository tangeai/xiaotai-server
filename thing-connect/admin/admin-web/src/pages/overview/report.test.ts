import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  hasProvinceCoverage,
  locationHint,
  csvCell,
  percent,
  interval,
  inclusiveDays,
  exportWeekly,
  weekName,
} from './report.ts';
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
  const divisions = [...src.matchAll(/\{("[^}]+")\}/g)].map(
    (m) => JSON.parse('[' + m[1] + ']') as string[],
  );
  assert.equal(divisions.length, 34);
  const expected = divisions.flatMap(([province, ...names]) =>
    (names.length ? names : [province]).map((name) => province + '/' + name),
  );
  const actual = Object.entries(cities).flatMap(([province, points]) =>
    Object.keys(points).map((name) => province + '/' + name),
  );
  assert.equal(expected.length, 348);
  assert.deepEqual(actual.sort(), expected.sort());
});
test('inclusive dates ignore DST transitions and enforce the 366-day boundary', () => {
  assert.equal(inclusiveDays('2024-03-09', '2024-03-11'), 3);
  assert.equal(inclusiveDays('2024-11-02', '2024-11-04'), 3);
  assert.equal(inclusiveDays('2024-01-01', '2024-12-31'), 366);
  assert.equal(inclusiveDays('2024-01-01', '2025-01-01'), 367);
});
test('empty weekly export does not access the browser', () =>
  assert.doesNotThrow(() => exportWeekly([])));
test('missing or incomplete atlas falls back to provincial totals', () => {
  const provinces = Object.keys(cities);
  const geometry = {
    type: 'Polygon',
    coordinates: [
      [
        [1, 1],
        [1, 2],
        [2, 2],
        [1, 1],
      ],
    ],
  };
  const features = provinces.map((name) => ({ type: 'Feature', geometry, properties: { name } }));
  const type = 'FeatureCollection';
  assert.equal(hasProvinceCoverage(undefined, provinces), false);
  assert.equal(hasProvinceCoverage({ type, features: features.slice(1) }, provinces), false);
  assert.equal(
    hasProvinceCoverage({ type, features: [...features, features[0]] }, provinces),
    false,
  );
  assert.equal(hasProvinceCoverage({ type, features }, provinces), true);
  for (const coordinates of [
    [],
    [
      [
        [1, 1],
        [1, 2],
        [2, 2],
        [3, 3],
      ],
    ],
    [
      [
        [1, 1],
        [2, 2],
        [3, 3],
        [1, 1],
      ],
    ],
    [
      [
        [1, 1],
        [1, 200],
        [2, 2],
        [1, 1],
      ],
    ],
  ]) {
    assert.equal(
      hasProvinceCoverage(
        {
          type,
          features: [
            { ...features[0], geometry: { ...geometry, coordinates } },
            ...features.slice(1),
          ],
        },
        provinces,
      ),
      false,
    );
  }
  assert.match(locationHint(false, 0), /IP 库/);
  assert.match(locationHint(true, 0), /暂无省市/);
  assert.equal(locationHint(true, 1), '');
});
