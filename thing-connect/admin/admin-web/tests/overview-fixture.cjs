const part = (name, count, total = 8615) => ({ name, count, share: count / total });
const boards = [
  'ESP32-S3-KORVO-2',
  'TANGE-S3-BOX',
  'ESP32-S3-LCD-EV',
  'TANGE-KINE-C6',
  '未上报',
  '=TEST,"引号"\n换行',
].map((name, i) => part(name, [3395, 2228, 1278, 954, 700, 60][i]));
const summary = {
  as_of: '2027-01-31T16:15:00+08:00',
  user_total: 12846,
  bound_users: 6782,
  conversion_rate: 0.528,
  devices_per_bound_user: 1.27,
  new_users: 428,
  bound_total: 8615,
  weekly_binds: 319,
  weekly_unbinds: 33,
  weekly_net: 286,
  weekly_unbind_rate: 0.0038,
  online_devices: 3942,
  online_known: true,
  online_rate: 0.458,
  active_devices_7d: 6548,
  active_rate_7d: 0.76,
  login_users_7d: 4812,
  activity: {
    dau_devices: 3123,
    wau_devices: 7123,
    dau_users: 2345,
    wau_users: 5678,
    login_users_1d: 1234,
    login_users_7d: 4321,
  },
  pulse: {
    active_shares: 387,
    available_pool: 1385,
    binds_24h: 64,
    unbinds_24h: 7,
    voip_authorized: 4728,
    push_delivery_rate_7d: 0.992,
    sms_acceptance_rate_7d: null,
    cleanup_pending: 0,
    failed_admin_jobs: 0,
  },
  hardware: {
    board_models: boards,
    chip_models: [part('ESP32-S3', 7501), part('ESP32-C6', 1114)],
    firmware_versions: [
      part('v3.1.0', 3670),
      part('v3.0.2', 2490),
      part('v2.4.8', 1580),
      part('v2.3.1', 635),
      part('未上报', 240),
    ],
    ota: { latest: 3670, latest_rate: 0.426, in_progress: 48, failed: 11 },
  },
};
const weeks = ['01', '04', '11', '18', '25'].map((d, i) => ({
  start_date: '2027-01-' + d,
  end_date: '2027-01-' + ['03', '10', '17', '24', '31'][i],
  truncated: i === 0,
  new_users: [194, 348, 392, 415, 428][i],
  new_users_wow: [null, 0.794, 0.126, 0.059, 0.031][i],
  weekly_binds: [175, 322, 344, 345, 319][i],
  weekly_unbinds: [17, 30, 36, 34, 33][i],
  cumulative_bound_devices: [7418, 7710, 8018, 8329, 8615][i],
  board_models: boards.map((p, j) =>
    j === 0 && i === 0 ? { ...p, name: '=TEST,"引号"\n换行' } : p,
  ),
  wau_devices: [null, 6123, 6400, 6920, 7123][i],
  wau_users: [null, 4810, 5030, 5250, 5678][i],
  device_usage: {
    ai_talk: i ? 100 * i : null,
    voip_call: i ? 50 * i : null,
    ai_recognition: 300 + i * 90,
    device_call: i ? 45 * i : null,
    multi_intercom: i ? 35 * i : null,
    device_watch: i ? (i - 1) * 70 : null,
    device_share_claim: i ? 0 : null,
  },
}));
const weekly = {
  weeks,
  features: [
    ['ai_talk', 'AI对讲', 'ai'],
    ['voip_call', 'VOIP功能', 'voice'],
    ['ai_recognition', 'AI识别', 'ai'],
    ['device_call', '设备互呼', 'voice'],
    ['multi_intercom', '多人对讲', 'voice'],
    ['device_watch', '实时查看', 'device'],
    ['device_share_claim', '共享领取', 'collaboration'],
  ].map(([key, label, category], i) => ({
    key,
    label,
    category,
    unit: '台',
    sort_order: (i + 1) * 10,
    subject_type: 'device',
    source: key === 'ai_recognition' ? 'rollup_sql' : 'collector',
    since: key === 'ai_recognition' ? null : '2027-01-04',
  })),
  device_usage_totals: {
    ai_talk: 520,
    voip_call: 250,
    ai_recognition: 920,
    device_call: 280,
    multi_intercom: 230,
    device_watch: 310,
    device_share_claim: 0,
  },
};
function stats(scale) {
  const total = 5000 * scale;
  const p = (n, c) => part(n, c * scale, total);
  return {
    total,
    provinces: [p('广东省', 2600), p('上海市', 1400), p('北京市', 600), p('香港特别行政区', 120)],
    cities: [
      ['广东省', '深圳市', 1800],
      ['上海市', '上海市', 1400],
      ['广东省', '广州市', 800],
      ['北京市', '北京市', 600],
      ['香港特别行政区', '香港特别行政区', 120],
    ].map(([province, name, n]) => ({ ...p(name, n), province })),
    overseas: [p('美国', 120)],
    coverage: {
      domestic: 4600 * scale,
      hmt: 120 * scale,
      overseas: 120 * scale,
      unknown_ip: 160 * scale,
      ipdb_available: true,
    },
  };
}
module.exports = {
  summary,
  weekly,
  geo: {
    external_data: {
      ipdb: { available: true, source: 'default', loaded_files: ['qqwry.dat'], partial: false },
      geo: { available: false, has_meta: false, source: 'none' },
    },
    users: stats(2),
    devices: stats(1),
  },
};
