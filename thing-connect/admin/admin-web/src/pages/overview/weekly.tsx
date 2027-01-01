import { useState } from 'react';
import { Button, Empty, Form, Segmented, Tag } from 'antd';
import { BarChartOutlined, DownOutlined, UpOutlined, CalendarOutlined } from '@ant-design/icons';
import { QueryFilter, ProFormDateRangePicker } from '@ant-design/pro-components';
import dayjs from 'dayjs';
import { queryActions, useCompactQueryLayout } from '../../shared/admin-ui';
import {
  interval,
  inclusiveDays,
  presets,
  weekName,
  features,
  keys,
  signed,
  percent,
  type Dates,
  type Weekly,
  type Week,
  type Feature,
} from './report';
import { Panel, Parts } from './summary';
import { Chart, colors } from './chart';
export function Filters({
  dates,
  submit,
  loading,
}: {
  dates: Dates;
  submit: (d: Dates) => void;
  loading: boolean;
}) {
  const [form] = Form.useForm();
  const layout = useCompactQueryLayout(['date']);
  function apply(d: Dates) {
    form.setFieldsValue({ dates: d.map((v) => dayjs(v)) });
    submit(d);
  }
  return (
    <div className="ov-filter">
      <div className="ov-line">
        {presets.map((p) => (
          <Button
            size="small"
            key={p}
            icon={<CalendarOutlined />}
            type={String(interval(p)) === String(dates) ? 'primary' : 'default'}
            onClick={() => apply(interval(p))}
          >
            {p}
          </Button>
        ))}
      </div>
      <QueryFilter
        {...layout}
        form={form}
        initialValues={{ dates: dates.map((v) => dayjs(v)) }}
        submitter={queryActions(loading)}
        onFinish={async (v) => submit(v.dates)}
        onReset={() => apply(interval('近 8 周'))}
      >
        <ProFormDateRangePicker
          name="dates"
          label="日期"
          rules={[
            { required: true, message: '请选择起止日期' },
            {
              validator: async (_, v) => {
                if (
                  v?.[0] &&
                  v[1] &&
                  inclusiveDays(v[0].format('YYYY-MM-DD'), v[1].format('YYYY-MM-DD')) > 366
                )
                  throw Error('日期范围最多 366 天');
              },
            },
          ]}
        />
      </QueryFilter>
    </div>
  );
}
function Period({ w }: { w: Week }) {
  return (
    <>
      <b>{weekName(w.start_date)}</b> {w.truncated && <Tag color="orange">截断</Tag>}
      <br />
      {w.start_date} 至 {w.end_date}
    </>
  );
}
function Boards({ w }: { w: Week }) {
  const [open, set] = useState(false);
  if (!w.board_models.length) return <>—</>;
  return (
    <>
      {open ? (
        <Parts items={w.board_models} />
      ) : (
        w.board_models.slice(0, 4).map((p) => (
          <span className="ov-chip" key={p.name}>
            {p.name} <b>{p.count}</b>
          </span>
        ))
      )}
      <Button
        type="link"
        size="small"
        icon={open ? <UpOutlined /> : <DownOutlined />}
        onClick={() => set(!open)}
      >
        {open ? '收起' : '展开全部'}（{w.board_models.length}）
      </Button>
    </>
  );
}
function axes(weeks: Week[]) {
  return {
    legend: { type: 'scroll', right: 0, top: 4, textStyle: { width: 140, overflow: 'truncate' } },
    tooltip: { trigger: 'axis', confine: true, renderMode: 'richText' },
    grid: { top: 50, left: 8, right: 8, bottom: 6, containLabel: true },
    xAxis: {
      type: 'category',
      axisLabel: { hideOverlap: true },
      data: weeks.map(
        (w) => weekName(w.start_date) + '\n' + w.start_date.slice(5) + '~' + w.end_date.slice(5),
      ),
    },
    yAxis: { type: 'value', minInterval: 1 },
  };
}
export function Growth({ weeks, stack }: { weeks: Week[]; stack: boolean }) {
  const last = weeks.at(-1);
  if (!last) return <Empty description="区间内暂无周报" />;
  const sum = (k: 'new_users' | 'weekly_binds' | 'weekly_unbinds') =>
    weeks.reduce((total, w) => total + w[k], 0);
  const boards = weeks.map((w) => new Map(w.board_models.map((p) => [p.name, p.count])));
  const names = [...new Set(boards.flatMap((b) => [...b.keys()]))];
  const base = axes(weeks);
  return (
    <>
      {stack && !names.length ? (
        <Empty description="暂无板型数据" />
      ) : (
        <Chart
          label={stack ? '开发板放量' : '用户与绑定增长'}
          option={{
            ...base,
            yAxis: stack
              ? base.yAxis
              : [base.yAxis, { ...base.yAxis, scale: true, splitLine: { show: false } }],
            series: stack
              ? names.map((name) => ({
                  name,
                  type: 'bar',
                  stack: 'board',
                  data: boards.map((b) => b.get(name) ?? 0),
                }))
              : [
                  {
                    name: '新增用户',
                    type: 'bar',
                    barMaxWidth: 32,
                    data: weeks.map((w) => w.new_users),
                  },
                  {
                    name: '新增绑定',
                    type: 'bar',
                    barMaxWidth: 32,
                    color: '#72afff',
                    data: weeks.map((w) => w.weekly_binds),
                  },
                  {
                    name: '累计在绑（右轴）',
                    type: 'line',
                    color: colors[1],
                    yAxisIndex: 1,
                    data: weeks.map((w) => w.cumulative_bound_devices),
                  },
                ],
          }}
        />
      )}
      <div className="ov-scroll">
        <table>
          <thead>
            <tr>
              <th>自然周（北京时间）</th>
              <th>新增用户 / 环比</th>
              <th>绑定 / 解绑</th>
              <th>累计在绑 / 净增</th>
              <th>期末开发板分布 · 当前资料</th>
            </tr>
          </thead>
          <tbody>
            {weeks.map((w) => (
              <tr key={w.start_date}>
                <td>
                  <Period w={w} />
                </td>
                <td>
                  {w.new_users} · {percent(w.new_users_wow)}
                </td>
                <td>
                  {w.weekly_binds} / {w.weekly_unbinds}
                </td>
                <td>
                  {w.cumulative_bound_devices} · {signed(w.weekly_binds - w.weekly_unbinds)}
                </td>
                <td>
                  <Boards w={w} />
                </td>
              </tr>
            ))}
          </tbody>
          <tfoot>
            <tr>
              <td>区间汇总（{weeks.length} 周）</td>
              <td>{sum('new_users')}</td>
              <td>
                {sum('weekly_binds')} / {sum('weekly_unbinds')}
              </td>
              <td>
                {last.cumulative_bound_devices} ·{' '}
                {signed(sum('weekly_binds') - sum('weekly_unbinds'))}
              </td>
              <td>期末共 {last.board_models.length} 类 · 净增按绑定减解绑计算</td>
            </tr>
          </tfoot>
        </table>
      </div>
    </>
  );
}
export function UsagePanel({ report }: { report: Weekly }) {
  const [mode, set] = useState('周趋势图');
  const [focus, pick] = useState<Feature>();
  const { weeks, totals, usage_since } = report;
  return (
    <Panel
      title="五大核心功能周度使用次数"
      extra={<Segmented options={['周趋势图', '周明细表']} value={mode} onChange={set} />}
    >
      <div className="ov-usage">
        {keys.map((k, i) => (
          <Button
            key={k}
            aria-pressed={focus === k}
            icon={<BarChartOutlined style={{ color: colors[i] }} />}
            onClick={() => {
              set('周趋势图');
              pick(focus === k ? undefined : k);
            }}
          >
            <span>
              {features[k]}
              <br />
              <strong>{totals[k].toLocaleString()}</strong>
              {k === 'multi_intercom' ? '房' : '次'}
            </span>
          </Button>
        ))}
      </div>
      {!weeks.length ? (
        <Empty description="暂无使用记录" />
      ) : mode === '周趋势图' ? (
        <Chart
          label={focus ? features[focus] + '周柱图' : '五项周趋势'}
          option={{
            ...axes(weeks),
            series: (focus ? [focus] : keys).map((k) => ({
              type: focus ? 'bar' : 'line',
              barMaxWidth: 44,
              name: features[k],
              color: colors[keys.indexOf(k)],
              data: weeks.map((w) => w[k]),
            })),
          }}
        />
      ) : (
        <div className="ov-scroll">
          <table>
            <thead>
              <tr>
                <th>自然周</th>
                {keys.map((k) => (
                  <th key={k}>{features[k]}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {weeks.map((w) => (
                <tr key={w.start_date}>
                  <td>
                    <Period w={w} />
                  </td>
                  {keys.map((k) => (
                    <td key={k}>{w[k]}</td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <aside>
        AI对讲、VOIP功能、设备互呼
        {usage_since ? '自 ' + usage_since + ' 起陆续计数，之前的零值不代表未使用' : '暂无计数记录'}
        。AI识别按计费任务，多人对讲按创建房间统计。点击功能聚焦，再次点击恢复对比。
      </aside>
    </Panel>
  );
}
