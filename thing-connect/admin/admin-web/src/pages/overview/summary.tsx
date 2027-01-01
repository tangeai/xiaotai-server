import { useState, type ReactNode } from 'react';
import { Progress, Segmented, Empty } from 'antd';
import { type Part, type Summary, percent, signed, countText } from './report';
import { Chart, colors } from './chart';
export function Panel({
  title,
  extra,
  children,
}: {
  title: string;
  extra?: ReactNode;
  children: ReactNode;
}) {
  return (
    <section aria-label={title} className="ov-panel">
      <header>
        <h3>{title}</h3>
        {extra}
      </header>
      {children}
    </section>
  );
}
function Metric({
  title,
  value,
  caption,
  negative = false,
  rate,
  children,
}: {
  title: string;
  value: ReactNode;
  caption: ReactNode;
  negative?: boolean;
  rate: number | null;
  children: ReactNode;
}) {
  return (
    <section className="ov-panel">
      <b>{title}</b>
      <div className="ov-line">
        <strong>{value}</strong>
        {caption != null && <em className={negative ? 'ov-negative' : undefined}>{caption}</em>}
      </div>
      {rate != null && (
        <Progress
          showInfo={false}
          percent={rate * 100}
          size="small"
          strokeColor="var(--ov-color)"
        />
      )}
      <div className="ov-line">{children}</div>
    </section>
  );
}
export function Metrics({ s }: { s: Summary }) {
  const p = s.pulse;
  const a = s.activity;
  const activity = [
    ['活跃设备（台）', a?.dau_devices, a?.wau_devices],
    ['活跃用户（人）', a?.dau_users, a?.wau_users],
    ['登录用户（人）', a?.login_users_1d, a?.login_users_7d],
  ] as const;
  return (
    <>
      <div className="ov-metrics">
        <Metric
          title="用户总数 · 绑定转化"
          value={s.user_total.toLocaleString()}
          caption={'转化率 ' + percent(s.conversion_rate)}
          rate={s.conversion_rate}
        >
          <span>
            持设备用户 <b>{s.bound_users}</b>
          </span>
          <span>
            户均 <b>{s.devices_per_bound_user?.toFixed(2) ?? '—'}</b> 台
          </span>
          <span>
            本周新增 <em>{signed(s.new_users)}</em>
          </span>
        </Metric>
        <Metric
          title="已绑定设备总数"
          value={s.bound_total.toLocaleString()}
          caption={'本周净增 ' + signed(s.weekly_net)}
          negative={s.weekly_net < 0}
          rate={null}
        >
          <span>
            本周绑定 <em>{s.weekly_binds}</em> / 解绑 <b>{s.weekly_unbinds}</b>
          </span>
          <span>
            周解绑率{' '}
            <b>
              {s.weekly_unbind_rate == null ? '—' : (s.weekly_unbind_rate * 100).toFixed(2) + '%'}
            </b>
          </span>
        </Metric>
        <Metric
          title="实时在线 · 滚动 7 日"
          value={s.online_known ? s.online_devices.toLocaleString() : <small>在线状态同步中</small>}
          caption={s.online_known ? '在线率 ' + percent(s.online_rate) : null}
          rate={s.online_known ? s.online_rate : null}
        >
          <span>
            7 日活跃 <b>{s.active_devices_7d}</b> · 周活率 {percent(s.active_rate_7d)}
          </span>
          <span>
            7 日登录用户 <b>{s.login_users_7d}</b>
          </span>
        </Metric>
      </div>
      <Panel
        title="活跃概览"
        extra={<span className="ov-line">按北京自然日估算去重 · 近 7 日含今日</span>}
      >
        <div className="ov-activity">
          {activity.map(([name, today, week]) => (
            <div key={name}>
              <b>{name}</b>
              <div className="ov-line">
                <span>
                  今日 <strong>{countText(today)}</strong>
                </span>
                <span>
                  近 7 日 <strong>{countText(week)}</strong>
                </span>
              </div>
            </div>
          ))}
        </div>
      </Panel>
      <div className="ov-panel ov-line">
        <em>● 实时脉搏</em>
        <span>
          有效共享关系 <b>{countText(p.active_shares)}</b>
        </span>
        <span>
          可用设备池 <b>{p.available_pool}</b>
        </span>
        <span>
          24h 绑定 / 解绑{' '}
          <b>
            {p.binds_24h} / {p.unbinds_24h}
          </b>
        </span>
        <span>
          微信 VoIP 授权设备 <b>{p.voip_authorized}</b>
        </span>
        <span>
          7 天提醒送达率 <b>{percent(p.push_delivery_rate_7d)}</b>
        </span>
        <span>
          7 天短信受理率 <b>{percent(p.sms_acceptance_rate_7d)}</b>
        </span>
        <span>
          待清理 / 异常管理任务{' '}
          <b className={p.failed_admin_jobs ? 'ov-alert' : ''}>
            {p.cleanup_pending} / {p.failed_admin_jobs}
          </b>
        </span>
      </div>
    </>
  );
}
export function Parts({ items }: { items: Part[] }) {
  return (
    <div className="ov-list">
      {items.map((p, i) => (
        <div className="ov-part" key={p.name}>
          <span>
            <i style={{ background: colors[i % colors.length] }} />
            {p.name}
          </span>
          <Progress
            showInfo={false}
            percent={(p.share ?? 0) * 100}
            size="small"
            strokeColor={colors[i % colors.length]}
          />
          <b>
            {p.count} · {percent(p.share)}
          </b>
        </div>
      ))}
    </div>
  );
}
const dimensions = {
  固件版本: 'firmware_versions',
  芯片型号: 'chip_models',
  开发板占比: 'board_models',
} as const;
export function Hardware({ s }: { s: Summary }) {
  const [tab, set] = useState<keyof typeof dimensions>('固件版本');
  const h = s.hardware,
    ota = h.ota,
    items = h[dimensions[tab]];
  const majors = new Map<string, number>();
  for (const part of h.firmware_versions) {
    const major = /^v?(\d+)\./i.exec(part.name)?.[1];
    if (major) majors.set(major, (majors.get(major) ?? 0) + part.count);
  }
  const top = [...majors].sort((a, b) => b[1] - a[1])[0];
  return (
    <Panel
      title="硬件与固件版本画像"
      extra={
        <Segmented
          options={Object.keys(dimensions) as (keyof typeof dimensions)[]}
          value={tab}
          onChange={set}
        />
      }
    >
      <div className="ov-hardware">
        {items.length ? (
          <>
            <Chart
              height={212}
              label={tab}
              option={{
                tooltip: { trigger: 'item', confine: true, renderMode: 'richText' },
                series: [
                  {
                    type: 'pie',
                    radius: ['54%', '82%'],
                    label: { show: false },
                    itemStyle: { borderWidth: 2, borderColor: '#fff' },
                    data: items.map((p) => ({ name: p.name, value: p.count })),
                  },
                ],
              }}
            />
            <Parts items={items} />
          </>
        ) : (
          <Empty description="暂无在绑设备" />
        )}
        <aside>
          <h4>OTA 升级健康摘要</h4>
          <p>
            最新版覆盖率{' '}
            <em>
              {percent(ota.latest_rate)}（{ota.latest} 台）
            </em>
          </p>
          <p title="按固件版本号首段汇总，占全部在绑设备的比例">
            主系列{top ? ' ' + top[0] + '.x' : ''} 占比{' '}
            <b>{top && s.bound_total ? percent(top[1] / s.bound_total) : '—'}</b>
          </p>
          <p>
            升级中 <b>{ota.in_progress} 台</b>
          </p>
          <p>
            失败或回滚 <b className={ota.failed ? 'ov-alert' : ''}>{ota.failed} 台</b>
          </p>
        </aside>
      </div>
    </Panel>
  );
}
