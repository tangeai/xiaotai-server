import { useMemo, useState } from 'react';
import { AimOutlined, UndoOutlined } from '@ant-design/icons';
import { Button, Empty, Input, Segmented, Space, Progress } from 'antd';
import { registerMap } from 'echarts/core';
import { Chart } from './chart';
import { Panel, Parts } from './summary';
import { prepareAtlas, areaCounts, maxAtlasBytes } from './atlas';
import { locationHint, percent, type Geo, type Part } from './report';
import cities from './cities.json' with { type: 'json' };
type City = Part & { province: string };
const coordinates: Record<string, Record<string, number[]>> = cities;
const point = (c: City) => coordinates[c.province]?.[c.name];
const id = (c: City) => c.province + '/' + c.name;
type Atlas =
  ({ credit: string } & Omit<NonNullable<ReturnType<typeof prepareAtlas>>, 'collection'>) | null;
let mapPromise: Promise<Atlas> | undefined;
async function readAsset(file: 'china' | 'meta') {
  const response = await fetch('/admin/geo/' + file + '.json', {
    mode: 'same-origin',
    redirect: 'error',
    cache: 'no-cache',
    signal: AbortSignal.timeout(30000),
  });
  if (!response.ok) return null;
  const reader = response.body?.getReader();
  if (!reader) return null;
  const decoder = new TextDecoder('utf-8', { fatal: true });
  let length = 0,
    text = '';
  while (true) {
    const { done, value } = await reader.read();
    if (done) break;
    length += value.byteLength;
    if (length > maxAtlasBytes) {
      await reader.cancel();
      return null;
    }
    text += decoder.decode(value, { stream: true });
  }
  return JSON.parse(text + decoder.decode());
}
let generation = 0;
async function registerAtlas(request: number): Promise<Atlas> {
  const data = await readAsset('china');
  const json = data?.geoJSON ?? data;
  const parsed = prepareAtlas(json);
  if (!parsed) return null;
  const meta = (await readAsset('meta').catch(() => null)) ?? (data.geoJSON ? data : null);
  const credit = [meta?.source, meta?.approval]
    .filter((v) => typeof v === 'string' && v.trim())
    .join(' · ');
  const { collection, ...atlas } = parsed;
  if (request !== generation) return null;
  registerMap('overview', collection);
  return { ...atlas, credit };
}
// useLoad owns the generation and unmount checks. Share the promise until an explicit refresh.
export function loadAtlas() {
  return (mapPromise ??= registerAtlas(generation).catch(() => null));
}
export function invalidateAtlas() {
  generation++;
  mapPromise = undefined;
}
function counts(users?: Part, devices?: Part) {
  const u = users?.count ?? 0,
    d = devices?.count ?? 0;
  return '用户 ' + u + ' · 设备 ' + d + ' · 设备/用户 ' + (u ? (d / u).toFixed(2) : '—');
}
function cityCounts(geo: Geo, city: City) {
  const match = (c: City) => id(c) === id(city);
  return counts(geo.users.cities.find(match), geo.devices.cities.find(match));
}
function tooltip(name: string, stats: string) {
  return [name, ...stats.split(' · ')].join('\n');
}
function Distribution({
  geo,
  dimension,
  selected,
  selection,
  atlas,
}: {
  geo: Geo;
  dimension: 'users' | 'devices';
  selected?: City;
  selection?: { id: string };
  atlas?: Atlas;
}) {
  const data = geo[dimension];
  const [reset, resetView] = useState(0);
  const title = atlas?.level === 'city' ? '城市热力与重点城市' : '省份热力与重点城市';
  const { option, focus } = useMemo(() => {
    const areaTip = ({ name }: { name: string }) => {
      const area = atlas?.areas.get(name);
      return area
        ? tooltip(area.name, counts(areaCounts(area, geo.users), areaCounts(area, geo.devices)))
        : '';
    };
    const fills = Array.from(atlas?.areas ?? [], ([name, area]) => ({
      name,
      value: areaCounts(area, data)?.count ?? 0,
    }));
    const markers = data.cities.filter(point).slice(0, 20);
    if (selected && point(selected) && !markers.includes(selected)) markers.push(selected);
    return {
      focus: selected ? markers.indexOf(selected) : -1,
      option: {
        tooltip: { trigger: 'item', renderMode: 'richText', confine: true },
        geo: {
          map: 'overview',
          tooltip: { show: true, formatter: areaTip },
          roam: true,
          scaleLimit: { min: 0.75, max: 12 },
          boundingCoords: atlas?.boundingCoords,
          layoutCenter: ['50%', '50%'],
          layoutSize: '96%',
          itemStyle: { areaColor: '#f1f6fc', borderColor: '#9db4cb' },
        },
        visualMap: {
          show: false,
          min: 0,
          max: fills.reduce((max, item) => Math.max(max, item.value), 1),
          seriesIndex: 0,
          inRange: { color: ['#eff6ff', '#4288eb'] },
        },
        series: [
          {
            type: 'map',
            tooltip: { formatter: areaTip },
            geoIndex: 0,
            data: fills,
          },
          {
            type: 'effectScatter',
            coordinateSystem: 'geo',
            itemStyle: { color: '#004ace' },
            symbolSize: (v: number[]) => 7 + 13 * Math.sqrt(v[2] / data.cities[0].count),
            data: markers.map((c) => ({ name: c.name, value: [...point(c), c.count] })),
            tooltip: {
              formatter: ({ dataIndex }: { dataIndex: number }) =>
                tooltip(markers[dataIndex].name, cityCounts(geo, markers[dataIndex])),
            },
          },
          {
            type: 'lines',
            coordinateSystem: 'geo',
            geoIndex: 0,
            polyline: true,
            silent: true,
            z: 3,
            tooltip: { show: false },
            emphasis: { disabled: true },
            lineStyle: { color: '#69538e', width: 2, opacity: 1 },
            data: atlas?.lines.map((coords) => ({ coords })),
          },
        ],
      },
    };
  }, [geo, data, selected, atlas]);
  const hint = locationHint(data.coverage.ipdb_available, data.provinces.length);
  if (hint) return <Empty description={hint} />;
  return (
    <div>
      <header>
        <h4>{atlas ? title : '省份分布'}</h4>
        {atlas && (
          <Button icon={<UndoOutlined />} size="small" onClick={() => resetView((v) => v + 1)}>
            重置视图
          </Button>
        )}
      </header>
      {atlas ? (
        <>
          <Chart
            height={390}
            key={reset}
            label={title}
            focus={focus}
            focusEvent={selection}
            option={option}
          />
          {atlas.credit && <small>{atlas.credit}</small>}
        </>
      ) : (
        <>
          {atlas === null && (
            <aside>
              {geo.external_data?.geo.available === false
                ? '未检测到可用底图，请检查外部数据目录的 geo/china.json，文件大小不能超过 20 MiB。'
                : '底图格式无效或加载失败，请检查外部数据目录的 geo/china.json。'}
            </aside>
          )}
          <Parts items={data.provinces} />
        </>
      )}
      {selected && (
        <aside>
          {selected.name} · {cityCounts(geo, selected)}
          {atlas && !point(selected) && ' · 暂无坐标'}
        </aside>
      )}
    </div>
  );
}
export function Geography({
  atlas,
  geo,
  range,
  toggle,
  loading,
}: {
  geo?: Geo;
  atlas?: Atlas;
  range: boolean;
  toggle: (v: boolean) => void;
  loading: boolean;
}) {
  const [dimension, set] = useState<'users' | 'devices'>('users');
  const [search, filter] = useState('');
  const [selection, select] = useState<{ id: string }>();
  const active = selection?.id;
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
              atlas={atlas}
              geo={geo}
              dimension={dimension}
              selection={selection}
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
                      onClick={() => select({ id: id(city) })}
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
