/* Multi-model distribution charts shared by PlatformOverview (N1) and
   WorkspaceOverview: full-width stacked bar/area chart with hover breakdown
   and interactive legend, plus segmented donut ring / ranking card. */
import { useMemo, useState } from 'react';
import {
  formatCount,
  formatMicroUsd,
  formatMicroUsdCompact,
} from '../../../components/ui/metric-format';
import type {
  OverviewBucket,
  OverviewDimensionRow,
  OverviewModelSeries,
} from './overview-api';

const MODEL_PALETTE = [
  'var(--lazu-chart-cat-1)',
  'var(--lazu-chart-cat-2)',
  'var(--lazu-chart-cat-3)',
  'var(--lazu-chart-cat-4)',
  'var(--lazu-chart-cat-5)',
  'var(--lazu-chart-cat-6)',
  'var(--lazu-chart-cat-7)',
  'var(--lazu-chart-cat-8)',
] as const;

const MODEL_OTHER_COLOR = 'var(--lazu-chart-cat-other)';

const OTHER_KEY = '__other__';

/** Stable color map derived from ranked model series / rows so every chart and
    table on the page uses the same color for the same model. */
export function buildModelColorMap(
  modelSeries: OverviewModelSeries[] | undefined,
  models: OverviewDimensionRow[] | undefined,
): Map<string, string> {
  const map = new Map<string, string>();
  let slot = 0;
  const assign = (name: string, isOther?: boolean) => {
    if (isOther) {
      map.set(OTHER_KEY, MODEL_OTHER_COLOR);
      return;
    }
    if (!name || map.has(name)) return;
    map.set(name, MODEL_PALETTE[slot % MODEL_PALETTE.length]);
    slot += 1;
  };
  for (const entry of modelSeries ?? []) {
    assign(entry.name, entry.other);
  }
  for (const row of models ?? []) {
    assign(row.name, false);
  }
  return map;
}

function niceMax(value: number): number {
  if (value <= 0) return 1;
  const step = 10 ** Math.floor(Math.log10(value));
  for (const m of [1, 1.2, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10]) {
    if (m * step >= value) return m * step;
  }
  return 10 * step;
}

function formatAxisMoney(microUsd: number): string {
  if (microUsd <= 0) return '$0';
  const usd = microUsd / 1_000_000;
  if (usd >= 1000) return formatMicroUsdCompact(microUsd);
  if (usd >= 10) return `$${Math.round(usd)}`;
  if (usd >= 1) return `$${usd.toFixed(1)}`;
  return `$${usd.toFixed(2)}`;
}

type StackedMetric = 'amount' | 'requests';
type StackedMode = 'bar' | 'area';

type ResolvedSeries = {
  key: string;
  label: string;
  color: string;
  values: number[];
  total: number;
};

type ModelStackedChartProps = {
  title: string;
  subtitle?: string;
  labels: string[];
  titles: string[];
  partial: boolean[];
  modelSeries?: OverviewModelSeries[];
  fallbackSeries: OverviewBucket[];
  colorByModel: Map<string, string>;
  otherLabel: string;
  fallbackLabel: string;
  metricLabels: { amount: string; requests: string };
  modeLabels: { bar: string; area: string };
  emptyLabel: string;
  height?: number;
  maxLabels?: number;
  defaultMetric?: StackedMetric;
  aside?: React.ReactNode;
};

export function ModelStackedChart({
  title,
  subtitle,
  labels,
  titles,
  partial,
  modelSeries,
  fallbackSeries,
  colorByModel,
  otherLabel,
  fallbackLabel,
  metricLabels,
  modeLabels,
  emptyLabel,
  height = 232,
  maxLabels = 10,
  defaultMetric = 'amount',
  aside,
}: ModelStackedChartProps) {
  const [metric, setMetric] = useState<StackedMetric>(defaultMetric);
  const [mode, setMode] = useState<StackedMode>('bar');
  const [hover, setHover] = useState<number | null>(null);
  const [hidden, setHidden] = useState<Set<string>>(() => new Set());

  const count = labels.length;

  const allSeries = useMemo<ResolvedSeries[]>(() => {
    if (modelSeries && modelSeries.length > 0) {
      return modelSeries
        .map((entry, idx) => {
          const key = entry.other ? OTHER_KEY : entry.name;
          const values =
            metric === 'amount' ? entry.amount_microusd : entry.requests;
          const padded = Array.from({ length: count }, (_, i) =>
            Math.max(0, values[i] ?? 0),
          );
          const total = padded.reduce((sum, v) => sum + v, 0);
          return {
            key,
            label: entry.other ? otherLabel : entry.name,
            color: entry.other
              ? MODEL_OTHER_COLOR
              : (colorByModel.get(entry.name) ??
                MODEL_PALETTE[idx % MODEL_PALETTE.length]),
            values: padded,
            total,
          };
        })
        .filter((s) => s.total > 0);
    }
    const values = fallbackSeries.map((b) =>
      Math.max(0, metric === 'amount' ? b.amount_microusd : b.request_count),
    );
    const total = values.reduce((sum, v) => sum + v, 0);
    if (total <= 0) return [];
    return [
      {
        key: '__total__',
        label: fallbackLabel,
        color: MODEL_PALETTE[0],
        values,
        total,
      },
    ];
  }, [
    modelSeries,
    fallbackSeries,
    metric,
    count,
    colorByModel,
    otherLabel,
    fallbackLabel,
  ]);

  const visibleSeries = useMemo(
    () => allSeries.filter((s) => !hidden.has(s.key)),
    [allSeries, hidden],
  );

  const toggleSeries = (key: string) => {
    setHidden((prev) => {
      const next = new Set(prev);
      if (next.has(key)) {
        next.delete(key);
      } else {
        // Keep at least one series visible so the plot never empties by accident.
        if (allSeries.length - next.size <= 1) return new Set();
        next.add(key);
      }
      return next;
    });
  };

  const totals = useMemo(
    () =>
      Array.from({ length: count }, (_, i) =>
        visibleSeries.reduce((sum, s) => sum + (s.values[i] ?? 0), 0),
      ),
    [count, visibleSeries],
  );

  const maxVal = niceMax(Math.max(0, ...totals));
  const flat = totals.every((v) => v <= 0);
  const ticks = [4, 3, 2, 1, 0].map((step) => (maxVal * step) / 4);
  const formatY = (v: number) =>
    metric === 'amount' ? formatAxisMoney(v) : formatCount(v);
  const formatTip = (v: number) =>
    metric === 'amount' ? formatMicroUsd(v) : formatCount(v);
  const formatTipTotal = (v: number) =>
    metric === 'amount' ? formatMicroUsdCompact(v) : formatCount(v);

  const every = Math.max(1, Math.ceil(count / maxLabels));
  const shownLabels = labels.map((lbl, i) =>
    count <= maxLabels || (count - 1 - i) % every === 0 ? lbl : '',
  );

  // Stacked SVG area paths (bottom to top in visibleSeries order).
  const areaPaths = useMemo(() => {
    if (mode !== 'area' || count === 0 || flat) return [];
    const W = 1000;
    const H = 200;
    const xAt = (i: number) => (count === 1 ? W / 2 : (i / (count - 1)) * W);
    const yAt = (v: number) => H - (v / maxVal) * H;
    const baseline = Array.from({ length: count }, () => 0);

    return visibleSeries.map((s) => {
      const top = baseline.map((b, i) => b + (s.values[i] ?? 0));
      let areaD: string;
      let strokeD: string;
      if (count === 1) {
        const y0 = yAt(baseline[0]);
        const y1 = yAt(top[0]);
        areaD = `M 380 ${y1.toFixed(1)} L 620 ${y1.toFixed(1)} L 620 ${y0.toFixed(1)} L 380 ${y0.toFixed(1)} Z`;
        strokeD = `M 380 ${y1.toFixed(1)} L 620 ${y1.toFixed(1)}`;
      } else {
        const upper = top
          .map((v, i) => `${xAt(i).toFixed(1)},${yAt(v).toFixed(1)}`)
          .join(' L ');
        const lower = [...baseline]
          .reverse()
          .map(
            (v, rIdx) =>
              `${xAt(count - 1 - rIdx).toFixed(1)},${yAt(v).toFixed(1)}`,
          )
          .join(' L ');
        areaD = `M ${upper} L ${lower} Z`;
        strokeD = `M ${upper}`;
      }
      for (let i = 0; i < count; i += 1) baseline[i] = top[i];
      return { key: s.key, color: s.color, areaD, strokeD };
    });
  }, [mode, count, flat, visibleSeries, maxVal]);

  const hoverRows = useMemo(() => {
    if (hover === null || hover >= count) return [];
    const bucketTotal = totals[hover] || 0;
    return visibleSeries
      .map((s) => ({
        key: s.key,
        label: s.label,
        color: s.color,
        value: s.values[hover] ?? 0,
        share:
          bucketTotal > 0 ? ((s.values[hover] ?? 0) / bucketTotal) * 100 : 0,
      }))
      .filter((r) => r.value > 0)
      .sort((a, b) => b.value - a.value);
  }, [hover, count, totals, visibleSeries]);

  /* The tooltip is drawn for the eye only. Each bucket's own name carries the
     same figures: its time, its total and what each model holds of it. */
  const bucketName = (i: number) => {
    const total = formatTipTotal(totals[i] ?? 0);
    return [
      titles[i] || labels[i],
      metric === 'amount' ? total : `${metricLabels.requests} ${total}`,
      ...visibleSeries
        .filter((s) => visibleSeries.length > 1 && (s.values[i] ?? 0) > 0)
        .sort((a, b) => (b.values[i] ?? 0) - (a.values[i] ?? 0))
        .map((s) => `${s.label} ${formatTip(s.values[i] ?? 0)}`),
    ].join(', ');
  };

  const wideGap = count <= 8 ? 'wide' : count <= 16 ? 'medium' : 'dense';

  return (
    <section className='ov-panel ovc ovm-card'>
      <div className='ovm-head'>
        <div className='ovm-head__title'>
          <strong>{title}</strong>
          {subtitle ? <span className='ovm-sub'>{subtitle}</span> : null}
        </div>
        <div className='ovm-head__controls'>
          <div className='ov-seg ovm-seg' role='group' aria-label={title}>
            <button
              type='button'
              data-owns-chrome
              className='ov-seg__btn'
              aria-pressed={metric === 'amount'}
              onClick={() => setMetric('amount')}
            >
              {metricLabels.amount}
            </button>
            <button
              type='button'
              data-owns-chrome
              className='ov-seg__btn'
              aria-pressed={metric === 'requests'}
              onClick={() => setMetric('requests')}
            >
              {metricLabels.requests}
            </button>
          </div>
          <div className='ov-seg ovm-seg' role='group' aria-label={title}>
            <button
              type='button'
              data-owns-chrome
              className='ov-seg__btn'
              aria-pressed={mode === 'bar'}
              onClick={() => setMode('bar')}
            >
              {modeLabels.bar}
            </button>
            <button
              type='button'
              data-owns-chrome
              className='ov-seg__btn'
              aria-pressed={mode === 'area'}
              onClick={() => setMode('area')}
            >
              {modeLabels.area}
            </button>
          </div>
          {aside}
        </div>
      </div>

      {allSeries.length === 0 ? (
        <p className='ov-empty-line'>{emptyLabel}</p>
      ) : (
        <div className='ovm-chart' role='group' aria-label={title}>
          <div className='ovm-plot' style={{ height }}>
            <div className='ovm-y' aria-hidden='true'>
              {ticks.map((tick, idx) => (
                <span key={idx}>{flat && tick !== 0 ? '' : formatY(tick)}</span>
              ))}
            </div>
            <div className='ovm-area' onMouseLeave={() => setHover(null)}>
              <div className='ovm-grid' aria-hidden='true'>
                {ticks.map((_, idx) => (
                  <i key={idx} />
                ))}
              </div>

              {mode === 'area' ? (
                <>
                  <svg
                    className='ovm-svg'
                    viewBox='0 0 1000 200'
                    preserveAspectRatio='none'
                    aria-hidden='true'
                  >
                    {areaPaths.map((p) => (
                      <g key={p.key}>
                        <path d={p.areaD} fill={p.color} fillOpacity={0.82} />
                        <path
                          d={p.strokeD}
                          fill='none'
                          stroke={p.color}
                          strokeWidth='1.5'
                          vectorEffect='non-scaling-stroke'
                        />
                      </g>
                    ))}
                  </svg>
                  <div className='ovm-hits'>
                    {labels.map((_, i) => (
                      <button
                        key={i}
                        type='button'
                        data-owns-chrome
                        className='ovm-hit'
                        aria-label={bucketName(i)}
                        data-active={hover === i ? '' : undefined}
                        onMouseEnter={() => setHover(i)}
                        onFocus={() => setHover(i)}
                        onClick={() => setHover(hover === i ? null : i)}
                      />
                    ))}
                  </div>
                </>
              ) : (
                <div className='ovm-cols' data-density={wideGap}>
                  {labels.map((_, i) => {
                    const colTotal = totals[i] ?? 0;
                    const pctHeight =
                      maxVal > 0 ? (colTotal / maxVal) * 100 : 0;
                    return (
                      <button
                        key={i}
                        type='button'
                        data-owns-chrome
                        className='ovm-col'
                        aria-label={bucketName(i)}
                        data-active={hover === i ? '' : undefined}
                        data-dim={
                          hover !== null && hover !== i ? '' : undefined
                        }
                        data-partial={partial[i] ? '' : undefined}
                        onMouseEnter={() => setHover(i)}
                        onFocus={() => setHover(i)}
                        onClick={() => setHover(hover === i ? null : i)}
                      >
                        <div
                          className='ovm-stack'
                          style={{ height: `${pctHeight}%` }}
                        >
                          {[...visibleSeries].reverse().map((s) => {
                            const val = s.values[i] ?? 0;
                            if (val <= 0) return null;
                            return (
                              <i
                                key={s.key}
                                style={{
                                  background: s.color,
                                  flexGrow: val,
                                }}
                              />
                            );
                          })}
                        </div>
                      </button>
                    );
                  })}
                </div>
              )}

              {hover !== null && hover < count ? (
                <div
                  className='ovm-tip'
                  style={{
                    left: `${((hover + 0.5) / Math.max(1, count)) * 100}%`,
                    transform:
                      hover > count / 2
                        ? 'translateX(calc(-100% - 12px))'
                        : 'translateX(12px)',
                  }}
                >
                  <div className='ovm-tip__head'>
                    <span>{titles[hover]}</span>
                    <span className='ovm-mono'>
                      {formatTipTotal(totals[hover] ?? 0)}
                    </span>
                  </div>
                  {hoverRows.length > 0 ? (
                    hoverRows.map((row) => (
                      <div key={row.key} className='ovm-tip__row'>
                        <span className='ovm-tip__name'>
                          <i style={{ background: row.color }} />
                          <span className='ovm-mono'>{row.label}</span>
                        </span>
                        <span className='ovm-tip__val ovm-mono'>
                          {formatTip(row.value)}
                          <em>{Math.round(row.share)}%</em>
                        </span>
                      </div>
                    ))
                  ) : (
                    <div className='ovm-tip__empty'>{emptyLabel}</div>
                  )}
                </div>
              ) : null}
            </div>
          </div>

          <div className='ovm-x' aria-hidden='true'>
            {shownLabels.map((lbl, i) =>
              lbl ? (
                <span
                  key={i}
                  data-active={hover === i ? '' : undefined}
                  style={
                    count === 1
                      ? { left: '50%', transform: 'translateX(-50%)' }
                      : count > 14 && i === count - 1
                        ? { right: 0 }
                        : count > 14 && i === 0
                          ? { left: 0 }
                          : {
                              left: `${((i + 0.5) / count) * 100}%`,
                              transform: 'translateX(-50%)',
                            }
                  }
                >
                  {lbl}
                </span>
              ) : null,
            )}
          </div>

          {allSeries.length > 1 ? (
            <div className='ovm-legend'>
              {allSeries.map((s) => {
                const isOff = hidden.has(s.key);
                return (
                  <button
                    key={s.key}
                    type='button'
                    data-owns-chrome
                    className='ovm-legend__item'
                    data-muted={isOff ? '' : undefined}
                    aria-pressed={!isOff}
                    onClick={() => toggleSeries(s.key)}
                  >
                    <i style={{ background: s.color }} />
                    <span className='ovm-mono'>{s.label}</span>
                  </button>
                );
              })}
            </div>
          ) : null}
        </div>
      )}
    </section>
  );
}

/* ── Segmented multi-color donut ring & ranking card (Root N1) ──────────── */

type RingSlice = {
  key: string;
  label: string;
  color: string;
  requests: number;
  amount: number;
  share: number;
};

type ModelDistributionCardProps = {
  title: string;
  totalLabel: string;
  centerLabel: string;
  totalRequests?: number;
  models: OverviewDimensionRow[];
  colorByModel: Map<string, string>;
  otherLabel: string;
  tabLabels: { ring: string; rank: string };
  emptyLabel: string;
};

function polarToCartesian(cx: number, cy: number, r: number, deg: number) {
  const rad = ((deg - 90) * Math.PI) / 180;
  return { x: cx + r * Math.cos(rad), y: cy + r * Math.sin(rad) };
}

function describeArc(
  cx: number,
  cy: number,
  r: number,
  startDeg: number,
  endDeg: number,
): string {
  const start = polarToCartesian(cx, cy, r, startDeg);
  const end = polarToCartesian(cx, cy, r, endDeg);
  const large = endDeg - startDeg > 180 ? 1 : 0;
  return `M ${start.x.toFixed(2)} ${start.y.toFixed(2)} A ${r} ${r} 0 ${large} 1 ${end.x.toFixed(2)} ${end.y.toFixed(2)}`;
}

export function ModelDistributionCard({
  title,
  totalLabel,
  centerLabel,
  totalRequests,
  models,
  colorByModel,
  otherLabel,
  tabLabels,
  emptyLabel,
}: ModelDistributionCardProps) {
  const [tab, setTab] = useState<'ring' | 'rank'>('ring');
  const [activeKey, setActiveKey] = useState<string | null>(null);

  const { slices, totalCalls } = useMemo(() => {
    const sorted = [...models]
      .filter((m) => m.request_count > 0)
      .sort((a, b) => b.request_count - a.request_count);
    const listedTotal = sorted.reduce((sum, m) => sum + m.request_count, 0);
    const total = Math.max(listedTotal, totalRequests ?? 0);
    if (total <= 0) return { slices: [] as RingSlice[], totalCalls: 0 };

    const top = sorted.slice(0, 7);
    const tail = sorted.slice(7);
    const list: RingSlice[] = top.map((m, idx) => ({
      key: m.name,
      label: m.name,
      color:
        colorByModel.get(m.name) ?? MODEL_PALETTE[idx % MODEL_PALETTE.length],
      requests: m.request_count,
      amount: m.amount_microusd,
      share: m.request_count / total,
    }));
    const unlistedReq = Math.max(0, total - listedTotal);
    const otherReq =
      tail.reduce((sum, m) => sum + m.request_count, 0) + unlistedReq;
    if (otherReq > 0) {
      const otherAmt = tail.reduce((sum, m) => sum + m.amount_microusd, 0);
      list.push({
        key: OTHER_KEY,
        label: otherLabel,
        color: MODEL_OTHER_COLOR,
        requests: otherReq,
        amount: otherAmt,
        share: otherReq / total,
      });
    }
    return { slices: list, totalCalls: total };
  }, [models, totalRequests, colorByModel, otherLabel]);

  const arcs = useMemo(() => {
    if (slices.length === 0) return [];
    const gapDeg = slices.length > 1 ? 11 : 0;
    const available = 360 - gapDeg * slices.length;
    const rawSpans = slices.map((s) => Math.max(4, s.share * available));
    const rawSum = rawSpans.reduce((sum, v) => sum + v, 0) || 1;
    const scale = available / rawSum;
    let cursor = 0;
    return slices.map((s, idx) => {
      const span = rawSpans[idx] * scale;
      const startDeg = cursor + gapDeg / 2;
      const endDeg = startDeg + Math.min(358, span);
      cursor += span + gapDeg;
      return {
        ...s,
        d: describeArc(90, 90, 64, startDeg, endDeg),
      };
    });
  }, [slices]);

  const focused = activeKey
    ? (slices.find((s) => s.key === activeKey) ?? null)
    : null;
  const maxReq = slices[0]?.requests ?? 1;

  return (
    <section className='ov-panel ovc ovm-dist'>
      <div className='ovm-head'>
        <div className='ovm-head__title'>
          <strong>{title}</strong>
          <span className='ovm-sub ovm-mono'>{totalLabel}</span>
        </div>
        <div className='ov-seg ovm-seg' role='group' aria-label={title}>
          <button
            type='button'
            data-owns-chrome
            className='ov-seg__btn'
            aria-pressed={tab === 'ring'}
            onClick={() => setTab('ring')}
          >
            {tabLabels.ring}
          </button>
          <button
            type='button'
            data-owns-chrome
            className='ov-seg__btn'
            aria-pressed={tab === 'rank'}
            onClick={() => setTab('rank')}
          >
            {tabLabels.rank}
          </button>
        </div>
      </div>

      {slices.length === 0 ? (
        <p className='ov-empty-line'>{emptyLabel}</p>
      ) : tab === 'ring' ? (
        <div className='ovm-ring' onMouseLeave={() => setActiveKey(null)}>
          <div className='ovm-ring__svgwrap'>
            <svg
              viewBox='0 0 180 180'
              className='ovm-ring__svg'
              role='img'
              aria-label={title}
            >
              {arcs.map((arc) => {
                const isActive = activeKey === arc.key;
                const isDim = activeKey !== null && !isActive;
                return (
                  <path
                    key={arc.key}
                    d={arc.d}
                    fill='none'
                    stroke={arc.color}
                    strokeWidth={isActive ? 22 : 18}
                    strokeLinecap='round'
                    opacity={isDim ? 0.35 : 1}
                    className='ovm-ring__arc'
                    onMouseEnter={() => setActiveKey(arc.key)}
                  />
                );
              })}
            </svg>
            <div className='ovm-ring__center'>
              <strong className='ovm-mono'>
                {focused
                  ? formatCount(focused.requests)
                  : formatCount(totalCalls)}
              </strong>
              <span>
                {focused ? `${Math.round(focused.share * 100)}%` : centerLabel}
              </span>
            </div>
          </div>

          <ul className='ovm-ring__list'>
            {slices.map((slice) => {
              const isActive = activeKey === slice.key;
              return (
                <li key={slice.key}>
                  <button
                    type='button'
                    data-owns-chrome
                    className='ovm-ring__btn'
                    data-active={isActive ? '' : undefined}
                    aria-pressed={isActive}
                    onMouseEnter={() => setActiveKey(slice.key)}
                    onFocus={() => setActiveKey(slice.key)}
                    onClick={() =>
                      setActiveKey(activeKey === slice.key ? null : slice.key)
                    }
                  >
                    <span className='ovm-ring__name'>
                      <i style={{ background: slice.color }} />
                      <span className='ovm-mono'>{slice.label}</span>
                    </span>
                    <span className='ovm-ring__stat ovm-mono'>
                      <span>{formatCount(slice.requests)}</span>
                      <em>{Math.round(slice.share * 100)}%</em>
                    </span>
                  </button>
                </li>
              );
            })}
          </ul>
        </div>
      ) : (
        <ul className='ovm-rank'>
          {slices.map((slice) => (
            <li key={slice.key}>
              <div className='ovm-rank__row'>
                <span className='ovm-ring__name'>
                  <i style={{ background: slice.color }} />
                  <span className='ovm-mono'>{slice.label}</span>
                </span>
                <span className='ovm-ring__stat ovm-mono'>
                  <span>{formatCount(slice.requests)}</span>
                  <em title={formatMicroUsd(slice.amount)}>
                    {formatMicroUsdCompact(slice.amount)}
                  </em>
                </span>
              </div>
              <div className='ovm-rank__track'>
                <span
                  style={{
                    width: `${Math.max(2, (slice.requests / maxReq) * 100)}%`,
                    background: slice.color,
                  }}
                />
              </div>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
