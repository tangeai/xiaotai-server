/// <reference types="vite/client" />
import { useEffect, useState } from 'react';
import { AimOutlined } from '@ant-design/icons';
import { Button, Empty, Input, Segmented, Space, Progress } from 'antd';
import { registerMap } from 'echarts/core';
import { Chart } from './chart';
import { Panel, Parts } from './summary';
import { hasProvinceCoverage, locationHint, percent, type Geo, type Part } from './report';
import cities from './cities.json';
type City = Part & { province: string };
const coordinates: Record<string, Record<string, number[]>> = cities;
const point = (c: City) => coordinates[c.province]?.[c.name];
const id = (c: City) => c.province + '/' + c.name;
type Asset = { source: string; approval: string; geoJSON: Parameters<typeof registerMap>[1] };
// Only reviewed build inputs are eligible. No runtime URL or external fallback.
const assets = import.meta.glob<Asset>('./maps/*.json', { import: 'default' });
async function loadMap() {
  const loaders = Object.values(assets);
  if (loaders.length !== 1) return;
  const { source, approval, geoJSON } = await loaders[0]();
  if (!source || !approval || !hasProvinceCoverage(geoJSON, Object.keys(coordinates))) return;
  registerMap('overview', geoJSON);
  return source + ' · ' + approval;
}
function Distribution({
  geo,
  dimension,
  selected,
}: {
  geo: Geo;
  dimension: keyof Geo;
  selected?: City;
}) {
  const [credit, set] = useState<string>();
  useEffect(() => {
    loadMap()
      .then(set)
      .catch(() => set(undefined));
  }, []);
  const data = geo[dimension];
  const counts = (key: string) => {
    const count = (d: keyof Geo) => geo[d].cities.find((c) => id(c) === key)?.count ?? 0;
    const u = count('users'),
      d = count('devices');
    return '用户 ' + u + ' · 设备 ' + d + ' · 设备/用户 ' + (u ? (d / u).toFixed(2) : '—');
  };
  const hint = locationHint(data.coverage.ipdb_available, data.provinces.length);
  if (hint) return <Empty description={hint} />;
  const markers = data.cities.filter(point).slice(0, 20);
  if (selected && point(selected) && !markers.includes(selected)) markers.push(selected);
  return (
    <div>
      <h4>{credit ? '省份热力与重点城市' : '省份分布 · 暂无可用离线底图'}</h4>
      {credit ? (
        <>
          <Chart
            height={390}
            label="省份热力与重点城市"
            focus={selected ? markers.indexOf(selected) : -1}
            option={{
              tooltip: { trigger: 'item', renderMode: 'richText', confine: true },
              geo: {
                map: 'overview',
                roam: false,
                layoutCenter: ['50%', '50%'],
                layoutSize: '96%',
                itemStyle: { areaColor: '#f1f6fc', borderColor: '#9db4cb' },
              },
              visualMap: {
                show: false,
                min: 0,
                max: data.provinces[0].count,
                seriesIndex: 0,
                inRange: { color: ['#eff6ff', '#4288eb'] },
              },
              series: [
                {
                  type: 'map',
                  geoIndex: 0,
                  data: data.provinces.map((p) => ({ name: p.name, value: p.count })),
                },
                {
                  type: 'effectScatter',
                  coordinateSystem: 'geo',
                  itemStyle: { color: '#004ace' },
                  symbolSize: (v: number[]) => 7 + 13 * Math.sqrt(v[2] / data.cities[0].count),
                  data: markers.map((c) => ({ name: c.name, value: [...point(c), c.count] })),
                  tooltip: {
                    formatter: ({ dataIndex }: { dataIndex: number }) =>
                      markers[dataIndex].name + '\n' + counts(id(markers[dataIndex])),
                  },
                },
              ],
            }}
          />
          <small>{credit}</small>
        </>
      ) : (
        <Parts items={data.provinces} />
      )}
      {selected && (
        <aside>
          {selected.name} · {counts(id(selected))}
          {credit && !point(selected) && ' · 暂无坐标'}
        </aside>
      )}
    </div>
  );
}
export function Geography({
  geo,
  range,
  toggle,
  loading,
}: {
  geo?: Geo;
  range: boolean;
  toggle: (v: boolean) => void;
  loading: boolean;
}) {
  const [dimension, set] = useState<keyof Geo>('users');
  const [search, filter] = useState('');
  const [active, select] = useState('');
  const data = geo?.[dimension],
    c = data?.coverage;
  const rows = (data?.cities ?? []).filter((city) => id(city).includes(search.trim()));
  return (
    <Panel
      title="城市分布地图报表"
      extra={
        <Space wrap>
          <Segmented
            value={dimension}
            onChange={set}
            options={[
              { label: '用户城市分布', value: 'users' },
              { label: '设备城市分布', value: 'devices' },
            ]}
          />
          <Segmented
            value={range ? 1 : 0}
            onChange={(v) => toggle(!!v)}
            options={[
              { label: '全量存量', value: 0 },
              { label: '联动所选时段', value: 1 },
            ]}
          />
        </Space>
      }
    >
      {geo && data && c ? (
        <>
          <div className="ov-geo">
            <Distribution
              geo={geo}
              dimension={dimension}
              selected={rows.find((x) => id(x) === active)}
            />
            <div>
              <header>
                <h4>城市排行（{rows.length}）</h4>
                <Input
                  allowClear
                  placeholder="搜索城市或省份"
                  value={search}
                  onChange={(e) => filter(e.target.value)}
                  style={{ maxWidth: 180 }}
                />
              </header>
              <div className="ov-list">
                {rows.map((city, i) => (
                  <div className="ov-part" key={id(city)}>
                    <Button
                      type="link"
                      aria-pressed={active === id(city)}
                      icon={<AimOutlined />}
                      onClick={() => select(id(city))}
                    >
                      {i + 1} {city.name}
                    </Button>
                    <Progress
                      size="small"
                      showInfo={false}
                      percent={(100 * city.count) / rows[0].count}
                    />
                    <b>
                      {city.count} · {percent(city.share)}
                    </b>
                  </div>
                ))}
                {!rows.length && <Empty description={search ? '无匹配城市' : '暂无城市记录'} />}
              </div>
            </div>
          </div>
          <aside>
            <div className="ov-line">
              <b>合计 {data.total}</b>
              <span>大陆已定位 {c.domestic}</span>
              <span>港澳台 {c.hmt}</span>
              <span>海外 {c.overseas}</span>
              <span>未记录 / 内网或无法定位 {c.unknown_ip}</span>
            </div>
            {data.overseas.length > 0 && (
              <p>
                海外前 {Math.min(5, data.overseas.length)} 名 ·{' '}
                {data.overseas
                  .slice(0, 5)
                  .map((p) => p.name + ' ' + p.count)
                  .join(' / ')}
              </p>
            )}
            {range ? '按区间内注册用户与当前绑定时间筛选。' : '全量用户与当前在绑设备。'}
            用户取最近登录或注册 IP，设备取最近上线 IP。
          </aside>
        </>
      ) : (
        <Empty description={loading ? '正在加载地域数据' : '地域数据不可用，请刷新重试'} />
      )}
    </Panel>
  );
}
