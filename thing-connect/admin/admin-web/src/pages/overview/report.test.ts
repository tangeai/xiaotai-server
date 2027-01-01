import { prepareAtlas, areaCounts } from './atlas.ts';
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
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
  const hasProvinceCoverage = (input: unknown) => prepareAtlas(input)?.level === 'province';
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
  assert.equal(hasProvinceCoverage(undefined), false);
  assert.equal(hasProvinceCoverage({ type, features: features.slice(1) }), false);
  assert.equal(hasProvinceCoverage({ type, features: [...features, features[0]] }), false);
  assert.equal(hasProvinceCoverage({ type, features }), true);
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
      hasProvinceCoverage({
        type,
        features: [
          { ...features[0], geometry: { ...geometry, coordinates } },
          ...features.slice(1),
        ],
      }),
      false,
    );
  }
  assert.match(locationHint(false, 0), /IP 库/);
  assert.match(locationHint(true, 0), /暂无省市/);
  assert.equal(locationHint(true, 1), '');
});
test('city atlas resolves aliases and Taiwan once, retains every boundary path', () => {
  const geometry = {
    type: 'MultiPolygon',
    coordinates: [
      [
        [
          [1, 1],
          [1, 2],
          [2, 2],
          [1, 1],
        ],
      ],
    ],
  };
  const feature = (name: string, province: string) => ({
    type: 'Feature',
    properties: { name, province },
    geometry,
  });
  const features = Object.entries(cities).flatMap(([province, points]) =>
    province === '台湾省'
      ? [feature(province, province)]
      : Object.keys(points).map((name) => feature(name, province)),
  );
  const aliases: Record<string, string> = {
    香港特别行政区: '香港',
    澳门特别行政区: '澳门',
    北京市: '北京',
    海北藏族自治州: '海北州',
    深圳市: '深圳',
  };
  for (const { properties: p } of features) p.name = aliases[p.name] ?? p.name;
  Object.assign(features.find((f) => f.properties.name === '深圳')!.properties, {
    province: undefined,
    gb: '156440300',
  });
  const boundary = (y: number) => ({
    type: 'Feature',
    properties: { name: '境界线' },
    geometry: {
      type: 'MultiLineString',
      coordinates: [
        [
          [1, y],
          [2, y],
        ],
        [
          [3, y],
          [4, y],
        ],
      ],
    },
  });
  const type = 'FeatureCollection';
  const lines = [boundary(0), boundary(3)];
  const atlas = prepareAtlas({
    type,
    features: [...features, feature('仙桃市', '湖北省'), ...lines],
  });
  assert.equal(atlas?.level, 'city');
  assert.deepEqual(
    atlas.lines,
    lines.flatMap((l) => l.geometry.coordinates),
  );
  assert.deepEqual(atlas.boundingCoords, [
    [1, 0],
    [4, 3],
  ]);
  assert.equal(atlas.areas.size, 341);
  const data = {
    cities: [
      { province: '其他', name: '深圳市', count: 5 },
      { province: '广东省', name: '深圳市', count: 2 },
    ],
    provinces: [
      { name: '台湾省', count: 9 },
      { name: '湖北省', count: 8 },
    ],
  } as Parameters<typeof areaCounts>[1];
  assert.equal(areaCounts(atlas.areas.get('广东省/深圳市')!, data)?.count, 2);
  assert.equal(areaCounts(atlas.areas.get('台湾省')!, data)?.count, 9);
  assert.equal(areaCounts(atlas.areas.get('湖北省/仙桃市')!, data), undefined);
  assert.equal(prepareAtlas({ type, features: [...features, feature('台北市', '台湾省')] }), null);
  assert.equal(
    prepareAtlas({ type, features: features.filter((f) => f.properties.name !== '香港') }),
    null,
  );
  assert.equal(
    prepareAtlas({
      type,
      features: features.filter(
        (f) => f.properties.province !== '广东省' || f.properties.name === '深圳',
      ),
    }),
    null,
  );
  assert.equal(prepareAtlas({ type, features: [...features, boundary(100)] }), null);
});
