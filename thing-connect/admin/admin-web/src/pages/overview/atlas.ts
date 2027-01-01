import cities from './cities.json' with { type: 'json' };
import type { Geo } from './report';
function position(v: unknown): v is number[] {
  return (
    Array.isArray(v) &&
    v.length >= 2 &&
    v.every(Number.isFinite) &&
    Math.abs(v[0]) <= 180 &&
    Math.abs(v[1]) <= 90
  );
}
function line(v: unknown): v is number[][] {
  return Array.isArray(v) && v.length >= 2 && v.every(position);
}
function ring(v: unknown) {
  if (!line(v) || v.length < 4) return false;
  const last = v[v.length - 1];
  return (
    v[0][0] === last[0] &&
    v[0][1] === last[1] &&
    v.some(
      ([x, y], i) =>
        i > 0 &&
        (x - v[0][0]) * (v[i - 1][1] - v[0][1]) !== (y - v[0][1]) * (v[i - 1][0] - v[0][0]),
    )
  );
}
function polygon(v: unknown) {
  return Array.isArray(v) && v.length > 0 && v.every(ring);
}
type Area = { name: string; province?: string; city?: string };
const provinces = Object.keys(cities);
const provinceForCode = new Map(
  Object.entries({
    '11': '北京市',
    '12': '天津市',
    '13': '河北省',
    '14': '山西省',
    '15': '内蒙古自治区',
    '21': '辽宁省',
    '22': '吉林省',
    '23': '黑龙江省',
    '31': '上海市',
    '32': '江苏省',
    '33': '浙江省',
    '34': '安徽省',
    '35': '福建省',
    '36': '江西省',
    '37': '山东省',
    '41': '河南省',
    '42': '湖北省',
    '43': '湖南省',
    '44': '广东省',
    '45': '广西壮族自治区',
    '46': '海南省',
    '50': '重庆市',
    '51': '四川省',
    '52': '贵州省',
    '53': '云南省',
    '54': '西藏自治区',
    '61': '陕西省',
    '62': '甘肃省',
    '63': '青海省',
    '64': '宁夏回族自治区',
    '65': '新疆维吾尔自治区',
    '71': '台湾省',
    '81': '香港特别行政区',
    '82': '澳门特别行政区',
  } satisfies Record<string, keyof typeof cities>),
);
const stems =
  '延边 恩施 湘西 阿坝 甘孜 凉山 黔西南 黔东南 黔南 楚雄 红河 文山 西双版纳 大理 德宏 怒江 迪庆 临夏 甘南 海北 黄南 海南 果洛 玉树 海西 昌吉 博尔塔拉 巴音郭楞 克孜勒苏 伊犁'.split(
    ' ',
  );
const aliases = new Map<string, Area[]>();
for (const [province, points] of Object.entries(cities)) {
  for (const city of Object.keys(points)) {
    const names = new Set([city, city.replace(/(市|特别行政区|地区)$/, '')]);
    if (city.endsWith('自治州')) {
      const stem = stems.find((s) => city.startsWith(s));
      if (stem) {
        names.add(stem);
        names.add(stem + '州');
        names.add(stem + '自治州');
      }
      if (city.startsWith('博尔塔拉')) names.add('博州');
      if (city.startsWith('巴音郭楞')) names.add('巴州');
      if (city.startsWith('克孜勒苏')) names.add('克州');
    }
    for (const name of names)
      aliases.set(name, [...(aliases.get(name) ?? []), { province, city, name: city }]);
  }
}
function resolveCity(name: string, province?: string): Area {
  const candidates = aliases.get(name)?.filter((a) => !province || a.province === province) ?? [];
  if (candidates.length === 1) return candidates[0];
  // Extra county-level areas cannot inherit the enclosing province's count.
  return { name, province, city: name };
}
export function areaCounts(area: Area, data: Geo[keyof Geo]) {
  if (!area.city) return data.provinces.find((p) => p.name === area.province);
  return data.cities.find(
    (c) =>
      c.province === area.province &&
      (c.name === area.city || (c.name.endsWith('市') && c.name.slice(0, -1) === area.city)),
  );
}
export const maxAtlasBytes = 20 * 1024 * 1024;

export function prepareAtlas(json: unknown) {
  if (
    !json ||
    typeof json !== 'object' ||
    !('type' in json) ||
    json.type !== 'FeatureCollection' ||
    !('features' in json) ||
    !Array.isArray(json.features) ||
    ('UTF8Encoding' in json && json.UTF8Encoding)
  )
    return null;
  const lines: number[][][] = [];
  const polygons = [];
  const names: Area[] = [];
  for (const feature of json.features) {
    const properties = feature?.properties;
    const name = properties?.name;
    if (feature?.type !== 'Feature' || !feature.geometry) return null;
    const { type, coordinates } = feature.geometry;
    // Keep every segment in order. Shared boundary labels must not become region keys.
    if (type === 'LineString' && line(coordinates)) {
      lines.push(coordinates);
      continue;
    }
    if (
      type === 'MultiLineString' &&
      Array.isArray(coordinates) &&
      coordinates.length &&
      coordinates.every(line)
    ) {
      for (const segment of coordinates) lines.push(segment);
      continue;
    }
    if (typeof name !== 'string' || !name.trim()) return null;
    if (
      type === 'Polygon'
        ? !polygon(coordinates)
        : type !== 'MultiPolygon' ||
          !Array.isArray(coordinates) ||
          !coordinates.length ||
          !coordinates.every(polygon)
    )
      return null;
    const code = String(properties.gb || properties.adcode || '')
      .replace(/^156(?=\d{6}$)/, '')
      .slice(0, 2);
    const province =
      provinceForCode.get(code) ??
      (typeof properties.province === 'string' ? properties.province : undefined);
    names.push({ name: name.trim(), province });
    polygons.push(feature);
  }
  const provincial = provinces.every((p) => names.some((a) => a.name === p));
  const areas = new Map<string, Area>();
  const found = new Set<string>();
  const covered = new Set<string>();
  for (const { name, province } of names) {
    const area: Area = provincial
      ? { name, province: name }
      : name === '台湾省' || name === '台湾'
        ? { province: '台湾省', name: '台湾省' }
        : resolveCity(name, province);
    const key = area.city ? [area.province, area.city].join('/') : area.name;
    if (areas.has(key)) return null;
    areas.set(key, area);
    if (
      area.province &&
      area.city &&
      Object.hasOwn(cities, area.province) &&
      Object.hasOwn(cities[area.province as keyof typeof cities], area.city)
    ) {
      found.add(key);
      covered.add(area.province);
    }
  }
  if (!provincial) {
    if (areas.has('台湾省')) {
      if (covered.has('台湾省')) return null;
      covered.add('台湾省');
    }
    if (covered.size !== 34 || found.size < Math.ceil(348 * 0.95)) return null;
  }
  // Include offshore lines in the initial viewport even outside the polygon envelope.
  let xmin = 180,
    ymin = 90,
    xmax = -180,
    ymax = -90;
  function extend(path: number[][]) {
    for (const [x, y] of path) {
      xmin = Math.min(xmin, x);
      xmax = Math.max(xmax, x);
      ymin = Math.min(ymin, y);
      ymax = Math.max(ymax, y);
    }
  }
  for (const { geometry: g } of polygons) {
    for (const part of g.type === 'Polygon' ? [g.coordinates] : g.coordinates) extend(part[0]);
  }
  lines.forEach(extend);
  const boundingCoords = [
    [xmin, ymin],
    [xmax, ymax],
  ];
  const keys = [...areas.keys()];
  const features = polygons.map((feature, i) => ({ ...feature, properties: { name: keys[i] } }));
  return {
    boundingCoords,
    level: provincial ? 'province' : 'city',
    areas,
    lines,
    collection: { type: 'FeatureCollection' as const, features },
  };
}
