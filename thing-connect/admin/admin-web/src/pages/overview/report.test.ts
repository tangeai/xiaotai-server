import fixture from '../../../tests/overview-fixture.cjs';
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
  csv,
  usageColumns,
  countText,
  coverageNotes,
  type Weekly,
  weekName,
} from './report.ts';
import cities from './cities.json' with { type: 'json' };
const weekly: Weekly = fixture.weekly;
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
  assert.doesNotThrow(() => exportWeekly({ ...weekly, weeks: [] })));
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

test('seven device series preserve gaps, zero and independent interval counts', () => {
  const cols = usageColumns(weekly);
  assert.equal(cols.length, 7);
  assert.deepEqual(
    cols.map((c) => c.title),
    [
      'AI对讲(台)',
      'VOIP功能(台)',
      'AI识别(台)',
      '设备互呼(台)',
      '多人对讲(台)',
      '实时查看(台)',
      '共享领取(台)',
    ],
  );
  assert.equal(cols[0].total, 520);
  assert.deepEqual(cols[0].data, [null, 100, 200, 300, 400]);
  assert.deepEqual(cols[5].data, [null, 0, 70, 140, 210]);
  assert.equal(countText(cols[6].total), '0');
  assert.equal(countText(undefined), '—');
  assert.equal(countText(null), '—');
  assert.deepEqual(coverageNotes(weekly.features), [
    'AI对讲、VOIP功能、设备互呼、多人对讲、实时查看、共享领取自 2027-01-04 起统计，启用前未知',
    'AI识别覆盖全历史',
  ]);
});
test('custom column drives chart, detail and safe CSV in response order', () => {
  const r = structuredClone(weekly);
  r.features.unshift({
    ...r.features[0],
    key: 'custom_feature',
    label: '=新功能',
    unit: '套',
    since: '2027-01-11',
  });
  r.weeks[1].device_usage.custom_feature = null;
  r.weeks[2].device_usage.custom_feature = 0;
  r.weeks[3].device_usage.custom_feature = 4;
  r.weeks[4].device_usage.custom_feature = 5;
  const [extra] = usageColumns(r);
  assert.equal(extra.title, '=新功能(套)');
  assert.equal(extra.total, null);
  assert.deepEqual(extra.data, [null, null, 0, 4, 5]);
  assert.match(coverageNotes(r.features)[0], /2027-01-11/);
  const lines = csv(r).split('\r\n');
  assert.equal(lines[0].charCodeAt(0), 0xfeff);
  assert.ok(lines[0].includes(`"活跃设备 WAU(台)","活跃用户 WAU(人)","'=新功能(套)","AI对讲(台)"`));
  assert.ok(lines[1].includes('"—","—","—","—","—","300"'));
  assert.ok(lines[3].includes('"6400","5030","0","200"'));
});
