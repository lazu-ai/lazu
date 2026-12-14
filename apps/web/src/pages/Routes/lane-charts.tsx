import { useState } from 'react';
import './lane-charts.css';
import { useTranslation } from 'react-i18next';
import type { ChartSummary } from './catalog';

/** One lane's measured history, newest bucket last. Shared by the model
 *  plaza and the health page so both draw the same three charts. */
export type ChartLane = {
  key: string;
  label: string;
  buckets: {
    source?: string;
    success_rate?: number;
    ttft_p50_ms?: number;
    ttft_p95_ms?: number;
    output_tps?: number;
  }[];
  summary?: ChartSummary;
  bucketSeconds?: number;
};

const WIDTH = 300;
const LEFT = 36;
const RIGHT = 296;
const TOP = 8;
const BOTTOM = 100;
const WINDOW_SECONDS = 72 * 3600;

type Series = (number | undefined)[];

const pathOf = (values: Series, lo: number, hi: number) => {
  if (hi <= lo || !values.length) return '';
  const step = (RIGHT - LEFT) / Math.max(values.length - 1, 1);
  let pen = false;
  let d = '';
  values.forEach((value, index) => {
    if (value == null) {
      pen = false;
      return;
    }
    const v = Math.max(lo, Math.min(hi, value));
    const x = LEFT + index * step;
    const y = BOTTOM - ((v - lo) / (hi - lo)) * (BOTTOM - TOP);
    d += `${pen ? 'L' : 'M'}${x.toFixed(1)} ${y.toFixed(1)}`;
    if (!pen && values[index + 1] == null) d += 'h0.01';
    pen = true;
  });
  return d;
};

const yOf = (value: number, lo: number, hi: number) =>
  BOTTOM - ((value - lo) / (hi - lo)) * (BOTTOM - TOP);

const seriesOf = (
  lane: ChartLane,
  pick: (bucket: ChartLane['buckets'][number]) => number | undefined,
): Series => {
  const width = lane.bucketSeconds || 7200;
  const stride = Math.max(
    1,
    Math.floor((lane.summary?.bucket_seconds || width) / width),
  );
  return lane.buckets
    .slice(-Math.max(1, Math.floor(WINDOW_SECONDS / width)))
    .filter((_, i, all) => (all.length - i - 1) % stride === 0)
    .map((bucket) => (bucket.source === 'none' ? undefined : pick(bucket)));
};

const extent = (series: Series[]) => {
  const values = series.flat().filter((v): v is number => v != null);
  if (!values.length) return null;
  return [Math.min(...values), Math.max(...values)] as const;
};

export const formatSeconds = (ms?: number) =>
  ms == null || ms <= 0
    ? '—'
    : ms >= 10_000
      ? `${(ms / 1000).toFixed(0)}s`
      : `${(ms / 1000).toFixed(2)}s`;

export const formatUptime = (value?: number) => {
  if (value == null) return '—';
  if (value >= 1) return '100.0%';
  const percent = Math.min(value * 100, 99.99);
  return value >= 0.99 ? `${percent.toFixed(2)}%` : `${percent.toFixed(1)}%`;
};

export const formatTps = (value?: number) =>
  value == null || value <= 0 ? '—' : `${Math.round(value)} tok/s`;

type Chart = {
  key: string;
  title: string;
  ticks: { y: number; label: string }[];
  lines: {
    lane: ChartLane;
    d: string;
    alt?: string;
    avg: string;
    p95?: string;
  }[];
};

const buildCharts = (
  lanes: ChartLane[],
  textModel: boolean,
  t: (key: string, options?: Record<string, unknown>) => string,
): Chart[] => {
  const charts: Chart[] = [];
  const uptime = lanes.map((lane) =>
    seriesOf(lane, (b) =>
      b.success_rate == null ? undefined : b.success_rate * 100,
    ),
  );
  const uptimeRange = extent(uptime);
  if (uptimeRange) {
    const floor = Math.min(95, Math.floor(uptimeRange[0]));
    charts.push({
      key: 'uptime',
      title: t('page.console.charts.uptime', { defaultValue: '可用率（72h）' }),
      ticks: [100, (floor + 100) / 2, floor].map((v) => ({
        y: yOf(v, floor, 100),
        label: `${Number(v.toFixed(1))}%`,
      })),
      lines: lanes.map((lane, index) => ({
        lane,
        d: pathOf(uptime[index], floor, 100),
        avg: formatUptime(lane.summary?.availability),
      })),
    });
  }
  if (!textModel) return charts;
  const p50 = lanes.map((lane) => seriesOf(lane, (b) => b.ttft_p50_ms));
  const p95 = lanes.map((lane) => seriesOf(lane, (b) => b.ttft_p95_ms));
  const ttftRange = extent([...p50, ...p95]);
  if (ttftRange) {
    const top = ttftRange[1] * 1.15;
    charts.push({
      key: 'ttft',
      title: t('page.console.charts.ttft', { defaultValue: '延迟（首字）' }),
      ticks: [top, top / 2, 0].map((v) => ({
        y: yOf(v, 0, top),
        label: `${(v / 1000).toFixed(1)}s`,
      })),
      lines: lanes.map((lane, index) => ({
        lane,
        d: pathOf(p50[index], 0, top),
        alt: pathOf(p95[index], 0, top),
        avg: formatSeconds(lane.summary?.ttft_p50_ms),
        p95: formatSeconds(lane.summary?.ttft_p95_ms),
      })),
    });
  }
  const tps = lanes.map((lane) => seriesOf(lane, (b) => b.output_tps));
  const tpsRange = extent(tps);
  if (tpsRange) {
    const bottom = Math.max(0, tpsRange[0] * 0.8);
    const top = Math.max(tpsRange[1] * 1.1, bottom + 1);
    charts.push({
      key: 'speed',
      title: t('page.console.charts.speed', { defaultValue: '输出速度' }),
      ticks: [top, (top + bottom) / 2, bottom].map((v) => ({
        y: yOf(v, bottom, top),
        label: `${Math.round(v)}`,
      })),
      lines: lanes.map((lane, index) => ({
        lane,
        d: pathOf(tps[index], bottom, top),
        avg: formatTps(lane.summary?.output_tps),
      })),
    });
  }
  return charts;
};

/** Uptime, first-token time (P50 or P95) and output speed over 72 hours, one
 *  line per lane: Stable teal, Agent amber (brand/tokens/data-viz.css). */
export function LaneCharts({
  lanes,
  textModel = true,
}: {
  lanes: ChartLane[];
  textModel?: boolean;
}) {
  const { t } = useTranslation();
  const [percentile, setPercentile] = useState<'p50' | 'p95'>('p50');
  const charts = buildCharts(lanes, textModel, t);
  if (!charts.length) {
    return (
      <p className='lane-charts__empty'>
        {t('page.console.charts.empty', {
          defaultValue: '近 72 小时没有测到请求。',
        })}
      </p>
    );
  }
  return (
    <div className='lane-charts'>
      {textModel && charts.some((chart) => chart.key === 'ttft') ? (
        <div className='lane-charts__toggle' role='group'>
          {(['p50', 'p95'] as const).map((value) => (
            <button
              aria-pressed={percentile === value}
              key={value}
              onClick={() => setPercentile(value)}
              type='button'
            >
              {value.toUpperCase()}
            </button>
          ))}
        </div>
      ) : null}
      <div className='lane-charts__grid'>
        {charts.map((chart) => (
          <figure className='lane-chart' key={chart.key}>
            <figcaption>{chart.title}</figcaption>
            <svg
              aria-label={chart.title}
              role='img'
              viewBox={`0 0 ${WIDTH} 112`}
            >
              {chart.ticks.map((tick) => (
                <g key={tick.y}>
                  <line
                    className='lane-chart__grid'
                    x1={LEFT}
                    x2={RIGHT}
                    y1={tick.y}
                    y2={tick.y}
                  />
                  <text className='lane-chart__tick' dy={3} x={30} y={tick.y}>
                    {tick.label}
                  </text>
                </g>
              ))}
              {chart.lines.map((line) => {
                const d = percentile === 'p95' ? (line.alt ?? line.d) : line.d;
                return d ? (
                  <path
                    className='lane-chart__line'
                    data-chart-lane={line.lane.key}
                    d={d}
                    key={line.lane.key}
                  />
                ) : null;
              })}
            </svg>
            <ul className='lane-chart__legend'>
              {chart.lines.map((line) => (
                <li key={line.lane.key}>
                  <span
                    aria-hidden='true'
                    className='lane-key'
                    data-chart-lane={line.lane.key}
                  />
                  <span>{line.lane.label}</span>
                  <span className='lane-chart__avg'>
                    {chart.key === 'ttft'
                      ? percentile.toUpperCase()
                      : t('page.console.charts.avg', {
                          defaultValue: '平均',
                        })}{' '}
                    <b>
                      {percentile === 'p95' ? (line.p95 ?? line.avg) : line.avg}
                    </b>
                  </span>
                </li>
              ))}
            </ul>
          </figure>
        ))}
      </div>
    </div>
  );
}
