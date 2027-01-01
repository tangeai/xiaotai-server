import dayjs from 'dayjs';
import isoWeek from 'dayjs/plugin/isoWeek.js';
import utc from 'dayjs/plugin/utc.js';
dayjs.extend(isoWeek);
dayjs.extend(utc);
export type Feature = {
  key: string;
  label: string;
  unit: string;
  since: string | null;
  category: string;
  subject_type: string;
  source: string;
  sort_order: number;
};
type Count = number | null | undefined;
type Usage = Record<string, Count>;
export const countText = (n: Count) => n?.toLocaleString('zh-CN') ?? '—';
export const featureTitle = (f: Feature) => f.label + '(' + f.unit + ')';
export function usageColumns({ features, device_usage_totals, weeks }: Weekly) {
  return features.map((f) => ({
    ...f,
    title: featureTitle(f),
    total: device_usage_totals?.[f.key] ?? null,
    data: weeks.map((w) => w.device_usage?.[f.key] ?? null),
  }));
}
export function coverageNotes(features: Feature[]) {
  const groups = new Map<string | null, string[]>();
  for (const { since, label } of features) {
    if (!groups.has(since)) groups.set(since, []);
    groups.get(since)!.push(label);
  }
  return Array.from(
    groups,
    ([since, labels]) =>
      labels.join('、') + (since === null ? '覆盖全历史' : '自 ' + since + ' 起统计，启用前未知'),
  );
}
export type Part = { name: string; count: number; share: number | null };
export type Week = {
  device_usage: Usage;
  wau_devices: Count;
  wau_users: Count;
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
export type Weekly = { weeks: Week[]; features: Feature[]; device_usage_totals: Usage };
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
  activity: {
    dau_devices: Count;
    wau_devices: Count;
    dau_users: Count;
    wau_users: Count;
    login_users_1d: Count;
    login_users_7d: Count;
  };
  pulse: {
    active_shares: Count;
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
type DataSource = 'explicit' | 'external_data' | 'default' | 'legacy' | 'none';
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
> & {
  external_data?: {
    ipdb: { available: boolean; source: DataSource; loaded_files: string[]; partial: boolean };
    geo: { available: boolean; has_meta: boolean; source: DataSource };
  };
};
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
export function csv(report: Weekly) {
  const columns = usageColumns(report);
  const header = [
    '自然周',
    '开始日期',
    '结束日期',
    '新增用户量',
    '当周新增绑定',
    '当周解绑',
    '累计绑定设备量',
    '活跃设备 WAU(台)',
    '活跃用户 WAU(人)',
    ...columns.map((c) => c.title),
    '开发板型号分布',
  ]
    .map(csvCell)
    .join(',');
  return (
    '\uFEFF' +
    [
      header,
      ...report.weeks.map((w, i) =>
        [
          weekName(w.start_date),
          w.start_date,
          w.end_date,
          w.new_users,
          w.weekly_binds,
          w.weekly_unbinds,
          w.cumulative_bound_devices,
          w.wau_devices ?? '—',
          w.wau_users ?? '—',
          ...columns.map((c) => c.data[i] ?? '—'),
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
export function exportWeekly(report: Weekly) {
  const { weeks } = report;
  if (!weeks.length) return;
  const a = document.createElement('a');
  a.href = URL.createObjectURL(new Blob([csv(report)], { type: 'text/csv;charset=utf-8' }));
  a.download = '周报_' + weeks[0].start_date + '_' + weeks.at(-1)!.end_date + '.csv';
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
}

export function locationHint(available: boolean, count: number) {
  if (!available) return '未配置可用 IP 库，暂时无法定位';
  return count ? '' : '暂无省市定位数据';
}
