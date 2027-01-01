import { useEffect, useRef } from 'react';
import { init, use, type ECharts, type EChartsCoreOption } from 'echarts/core';
import {
  LinesChart,
  BarChart,
  LineChart,
  PieChart,
  EffectScatterChart,
  MapChart,
} from 'echarts/charts';
import {
  GridComponent,
  LegendComponent,
  TooltipComponent,
  GeoComponent,
  VisualMapComponent,
} from 'echarts/components';
import { CanvasRenderer } from 'echarts/renderers';
use([
  LinesChart,
  BarChart,
  LineChart,
  PieChart,
  MapChart,
  EffectScatterChart,
  GridComponent,
  LegendComponent,
  TooltipComponent,
  GeoComponent,
  VisualMapComponent,
  CanvasRenderer,
]);
export const colors = [
  '#1677ff',
  '#00ad76',
  '#8754eb',
  '#ef961b',
  '#089bbf',
  '#9aa8bf',
  '#dc548b',
  '#4361b5',
];
export function Chart({
  option,
  label,
  focus,
  focusEvent,
  height = 256,
}: {
  option: EChartsCoreOption;
  label: string;
  focus?: number;
  focusEvent?: object;
  height?: number;
}) {
  const el = useRef<HTMLDivElement>(null);
  const instance = useRef<ECharts | null>(null);
  useEffect(() => {
    const chart = init(el.current!, undefined, { renderer: 'canvas' });
    instance.current = chart;
    const observer = new ResizeObserver(() => chart.resize());
    observer.observe(el.current!);
    return () => {
      observer.disconnect();
      chart.dispose();
      instance.current = null;
    };
  }, []);
  useEffect(() => {
    const chart = instance.current!;
    chart.setOption({ animation: false, color: colors, ...option }, true);
  }, [option]);
  useEffect(() => {
    const chart = instance.current!;
    if (focus != null && focus >= 0) {
      chart.dispatchAction({ type: 'highlight', seriesIndex: 1, dataIndex: focus });
      chart.dispatchAction({ type: 'showTip', seriesIndex: 1, dataIndex: focus });
    }
  }, [option, focus, focusEvent]);
  return <div role="img" aria-label={label} style={{ height, minWidth: 0 }} ref={el} />;
}
