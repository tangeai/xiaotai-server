import { useState } from 'react';
import { Button, Empty, Segmented, Space, Skeleton } from 'antd';
import { DownloadOutlined } from '@ant-design/icons';
import { api } from '../api';
import { RefreshButton, formatTime, pageTitle, useLoad } from '../shared/admin-ui';
import { Metrics, Panel, Hardware } from './overview/summary';
import { Filters, Growth, UsagePanel } from './overview/weekly';
import { Operations, type Status } from './overview/operations';
import { Geography, loadAtlas, invalidateAtlas } from './overview/geo';
import {
  exportWeekly,
  interval,
  type Dates,
  type Weekly,
  type Summary,
  type Geo,
} from './overview/report';
import './overview/style.css';
function pending(loading: boolean, label: string) {
  return loading ? <Skeleton active /> : <Empty description={label + '不可用，请刷新重试'} />;
}
export function OverviewPage() {
  const [revision, refresh] = useState(0);
  const [query, update] = useState(() => ({ dates: interval('近 8 周'), revision: 0 }));
  const [scope, change] = useState({ range: false, revision: 0 });
  const [mode, set] = useState('用户与绑定增长');
  const { dates } = query;
  const period = 'start_date=' + dates[0] + '&end_date=' + dates[1];
  const [atlas, mapping] = useLoad(loadAtlas, [revision]);
  const [summary, busy] = useLoad(
    () => api<Summary>('/overview/summary?refresh=' + Number(revision > 0)),
    [revision],
    revision > 0,
  );
  const [status, checking] = useLoad(
    () => api<Status>('/services/status?include_metrics=0'),
    [revision],
  );
  const [weekly, loading] = useLoad(
    () =>
      api<Weekly>('/overview/weekly?' + period + '&refresh=' + Number(revision > query.revision)),
    [revision, query],
    revision > query.revision,
  );
  const [geo, locating] = useLoad(
    () =>
      api<Geo>(
        '/overview/geo?scope=' +
          (scope.range ? 'range&' + period : 'all') +
          '&refresh=' +
          Number(revision > scope.revision && (!scope.range || revision > query.revision)),
      ),
    [revision, scope, scope.range ? query : null],
    revision > scope.revision && (!scope.range || revision > query.revision),
  );
  return (
    <div className="ov">
      {pageTitle(
        '数据概览',
        '统计生成时间 ' + formatTime(summary?.as_of),
        <Space wrap>
          <Button
            icon={<DownloadOutlined />}
            disabled={!weekly?.weeks.length || loading}
            onClick={() => weekly && exportWeekly(weekly.weeks)}
          >
            导出周报 CSV
          </Button>
          <RefreshButton
            loading={busy || checking || loading || locating || mapping}
            onClick={() => {
              invalidateAtlas();
              refresh((v) => v + 1);
            }}
          />
        </Space>,
      )}
      {summary ? <Metrics s={summary} /> : pending(busy, '经营与硬件数据')}
      <Panel
        title="按自然周增长与开发板型号明细"
        extra={<Segmented options={['用户与绑定增长', '开发板放量']} value={mode} onChange={set} />}
      >
        <Filters
          dates={dates}
          loading={loading}
          submit={(dates: Dates) => update({ dates, revision })}
        />
        <aside>
          北京时间 · 周一至周日，首尾按实际区间截断　<b>{dates.join(' 至 ')}</b>
        </aside>
        {weekly ? (
          <Growth weeks={weekly.weeks} stack={mode === '开发板放量'} />
        ) : (
          pending(loading, '周报')
        )}
      </Panel>
      {weekly && <UsagePanel report={weekly} />}
      {summary && <Hardware s={summary} />}
      <Geography
        atlas={atlas}
        geo={geo}
        loading={locating}
        range={scope.range}
        toggle={(range) => change({ range, revision })}
      />
      {status ? <Operations data={status} /> : pending(checking, '运维数据')}
    </div>
  );
}
