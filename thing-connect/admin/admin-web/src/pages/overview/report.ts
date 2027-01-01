import dayjs from 'dayjs';
import isoWeek from 'dayjs/plugin/isoWeek.js';
import utc from 'dayjs/plugin/utc.js';
dayjs.extend(isoWeek);
dayjs.extend(utc);
export const features = {
  ai_talk: 'AI对讲',
  voip_call: 'VOIP功能',
  ai_recognition: 'AI识别',
  device_call: '设备互呼',
  multi_intercom: '多人对讲',
};
export type Feature = keyof typeof features;
export const keys = Object.keys(features) as Feature[];
export type Part = { name: string; count: number; share: number | null };
export type Usage = Record<Feature, number>;
export type Week = Usage & {
  start_date: string;
  end_date: string;
  truncated: boolean;
  new_users: number;
  new_users_wow: number | null;
  weekly_binds: number;
  weekly_unbinds: number;
  cumulative_bound_devices: number;
  board_models: Part[];
};
export type Weekly = { weeks: Week[]; totals: Usage; usage_since: string | null };
export type Summary = {
  as_of: string;
  user_total: number;
  bound_users: number;
  conversion_rate: number | null;
  devices_per_bound_user: number | null;
  new_users: number;
  bound_total: number;
  weekly_binds: number;
  weekly_unbinds: number;
  weekly_net: number;
  weekly_unbind_rate: number | null;
  online_known: boolean;
  online_devices: number;
  online_rate: number | null;
  active_devices_7d: number;
  active_rate_7d: number | null;
  login_users_7d: number;
  pulse: {
    available_pool: number;
    binds_24h: number;
    unbinds_24h: number;
    voip_authorized: number;
    cleanup_pending: number;
    failed_admin_jobs: number;
    push_delivery_rate_7d: number | null;
    sms_acceptance_rate_7d: number | null;
  };
  hardware: {
    firmware_versions: Part[];
    chip_models: Part[];
    board_models: Part[];
    ota: { latest: number; latest_rate: number | null; in_progress: number; failed: number };
  };
};
export type Geo = Record<
  'users' | 'devices',
  {
    total: number;
    provinces: Part[];
    cities: (Part & { province: string })[];
    overseas: Part[];
    coverage: {
      domestic: number;
      hmt: number;
      overseas: number;
      unknown_ip: number;
      ipdb_available: boolean;
    };
  }
>;
export const percent = (v: number | null) => (v == null ? '—' : (100 * v).toFixed(1) + '%');
export const signed = (n: number) => (n > 0 ? '+' : '') + n.toLocaleString();
export const presets = ['本月', '上月', '近 4 周', '近 8 周'] as const;
export type Dates = [string, string];
export function interval(preset: (typeof presets)[number], now = new Date()): Dates {
  const today = dayjs.utc(now).utcOffset(480);
  const end = preset === '上月' ? today.startOf('month').subtract(1, 'day') : today;
  const start =
    preset === '本月' || preset === '上月'
      ? end.startOf('month')
      : end.startOf('isoWeek').subtract(preset === '近 4 周' ? 3 : 7, 'week');
  return [start.format('YYYY-MM-DD'), end.format('YYYY-MM-DD')];
}
export function weekName(date: string) {
  const d = dayjs.utc(date);
  return d.isoWeekYear() + '-W' + String(d.isoWeek()).padStart(2, '0');
}
export function csvCell(v: string | number) {
  const s = String(v);
  return (
    '"' + (/^(?:\s*[=+@\-＝＋－＠]|[\t\r\n])/.test(s) ? "'" : '') + s.replaceAll('"', '""') + '"'
  );
}
export function csv(weeks: Week[]) {
  const header =
    '自然周,开始日期,结束日期,新增用户量,当周新增绑定,当周解绑,累计绑定设备量,AI对讲(次),VOIP功能(次),AI识别(次),设备互呼(次),多人对讲(房),开发板型号分布';
  return (
    '\uFEFF' +
    [
      header,
      ...weeks.map((w) =>
        [
          weekName(w.start_date),
          w.start_date,
          w.end_date,
          w.new_users,
          w.weekly_binds,
          w.weekly_unbinds,
          w.cumulative_bound_devices,
          ...keys.map((k) => w[k]),
          w.board_models.map((b) => b.name + ': ' + b.count).join('；'),
        ]
          .map(csvCell)
          .join(','),
      ),
    ].join('\r\n')
  );
}
export function inclusiveDays(start: string, end: string) {
  return dayjs.utc(end).diff(dayjs.utc(start), 'day') + 1;
}
export function exportWeekly(weeks: Week[]) {
  if (!weeks.length) return;
  const a = document.createElement('a');
  a.href = URL.createObjectURL(new Blob([csv(weeks)], { type: 'text/csv;charset=utf-8' }));
  a.download = '周报_' + weeks[0].start_date + '_' + weeks.at(-1)!.end_date + '.csv';
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
}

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
// Province areas require closed polygons. Auxiliary line features can carry island insets.
export function hasProvinceCoverage(json: unknown, provinces: string[]) {
  if (
    !json ||
    typeof json !== 'object' ||
    !('type' in json) ||
    json.type !== 'FeatureCollection' ||
    !('features' in json) ||
    !Array.isArray(json.features) ||
    ('UTF8Encoding' in json && json.UTF8Encoding)
  )
    return false;
  const areas = new Set<string>();
  for (const feature of json.features) {
    const name = feature?.properties?.name;
    if (feature?.type !== 'Feature' || typeof name !== 'string' || !feature.geometry) return false;
    const { type, coordinates } = feature.geometry;
    if (type === 'LineString' && line(coordinates)) continue;
    if (
      type === 'MultiLineString' &&
      Array.isArray(coordinates) &&
      coordinates.length &&
      coordinates.every(line)
    )
      continue;
    if (
      type === 'Polygon'
        ? !polygon(coordinates)
        : type !== 'MultiPolygon' ||
          !Array.isArray(coordinates) ||
          !coordinates.length ||
          !coordinates.every(polygon)
    )
      return false;
    if (areas.has(name)) return false;
    areas.add(name);
  }
  return provinces.every((p) => areas.has(p));
}
export function locationHint(available: boolean, count: number) {
  if (!available) return '未配置可用 IP 库，暂时无法定位';
  return count ? '' : '暂无省市定位数据';
}
