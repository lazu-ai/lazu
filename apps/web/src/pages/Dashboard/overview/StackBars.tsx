/* The overview's chart: one column per bucket, stacked bottom to top, a
   five-step value axis on the left and about seven date ticks below. Tones are
   token variables from the neutral chart ramp; only failures use danger. */
import { useState } from 'react';

type StackSeries = {
  key: string;
  label: string;
  /** A CSS colour, always a token variable. */
  tone: string;
  values: number[];
};

type Props = {
  ariaLabel: string;
  /** Bottom to top. */
  series: StackSeries[];
  labels: string[];
  titles: string[];
  partial: boolean[];
  format: (value: number) => string;
  /** The tooltip's figures; defaults to the axis format. */
  tipFormat?: (value: number) => string;
  height?: number;
  legend?: boolean;
  /** The value axis on the left; off, only the guides remain. */
  axis?: boolean;
  /** Most date labels under the bars; phones fit fewer. */
  maxLabels?: number;
};

function niceMax(value: number): number {
  if (value <= 0) return 1;
  const step = 10 ** Math.floor(Math.log10(value));
  for (const m of [1, 1.2, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10]) {
    if (m * step >= value) return m * step;
  }
  return 10 * step;
}

export function StackBars({
  ariaLabel,
  series,
  labels,
  titles,
  partial,
  format,
  tipFormat = format,
  height = 160,
  legend = true,
  axis = true,
  maxLabels = 7,
}: Props) {
  const [hover, setHover] = useState<number | null>(null);
  const count = labels.length;
  const totals = labels.map((_, i) =>
    series.reduce((sum, s) => sum + Math.max(0, s.values[i] || 0), 0),
  );
  const max = niceMax(Math.max(0, ...totals));
  /* With nothing in the window the axis names only its zero. */
  const flat = totals.every((value) => value <= 0);
  const ticks = [4, 3, 2, 1, 0].map((n) => (max * n) / 4);
  const every = Math.max(1, Math.ceil(count / maxLabels));
  const shown = labels.map(
    (label, i) => (count - 1 - i) % every === 0 && label,
  );
  return (
    <div
      className='ovb'
      data-axis={axis ? undefined : 'none'}
      role='img'
      aria-label={ariaLabel}
    >
      <div className='ovb__plot' style={{ height }}>
        <div className='ovb__y' aria-hidden='true'>
          {ticks.map((tick) => (
            <span key={tick}>{flat && tick !== 0 ? '' : format(tick)}</span>
          ))}
        </div>
        <div className='ovb__area'>
          <div className='ovb__grid' aria-hidden='true'>
            {ticks.map((tick) => (
              <i key={tick} />
            ))}
          </div>
          <div className='ovb__cols' onMouseLeave={() => setHover(null)}>
            {labels.map((_, i) => (
              <div
                key={i}
                className='ovb__col'
                data-partial={partial[i] || undefined}
                data-dim={hover !== null && hover !== i ? '' : undefined}
                onMouseEnter={() => setHover(i)}
              >
                <div
                  className='ovb__stack'
                  style={{ height: `${(totals[i] / max) * 100}%` }}
                >
                  {[...series].reverse().map((s) =>
                    (s.values[i] || 0) > 0 ? (
                      <i
                        key={s.key}
                        style={{
                          background: s.tone,
                          flexGrow: s.values[i],
                        }}
                      />
                    ) : null,
                  )}
                </div>
              </div>
            ))}
          </div>
          {hover !== null ? (
            <div
              className='ovb__tip'
              style={{
                left: `${((hover + 0.5) / count) * 100}%`,
                transform:
                  hover > count / 2
                    ? 'translateX(calc(-100% - 10px))'
                    : 'translateX(10px)',
              }}
            >
              <strong>{titles[hover]}</strong>
              {[...series].reverse().map((s) => (
                <span key={s.key}>
                  <i style={{ background: s.tone }} />
                  {s.label}
                  <b>{tipFormat(s.values[hover] || 0)}</b>
                </span>
              ))}
            </div>
          ) : null}
        </div>
      </div>
      {/* Each label sits under its own bar; the first and last keep inside
          the chart's edges. */}
      <div className='ovb__x' aria-hidden='true'>
        {shown.map((label, i) =>
          label ? (
            <span
              key={i}
              style={
                i === count - 1
                  ? { right: 0 }
                  : i === 0
                    ? { left: 0 }
                    : {
                        left: `${((i + 0.5) / count) * 100}%`,
                        transform: 'translateX(-50%)',
                      }
              }
            >
              {label}
            </span>
          ) : null,
        )}
      </div>
      {legend && series.length > 1 ? (
        <div className='ovb__legend'>
          {series.map((s) => (
            <span key={s.key}>
              <i style={{ background: s.tone }} />
              {s.label}
            </span>
          ))}
        </div>
      ) : null}
    </div>
  );
}

/** A KPI card's sparkline: the bucket values as one quiet line. */
export function Sparkline({ values }: { values: number[] }) {
  const w = 52;
  const h = 18;
  const points = values.filter((v) => Number.isFinite(v));
  if (points.length < 2 || points.every((v) => v === 0)) {
    return (
      <svg className='ovk__spark' viewBox={`0 0 ${w} ${h}`} aria-hidden='true'>
        <line x1='0' x2={w} y1={h / 2} y2={h / 2} data-empty='' />
      </svg>
    );
  }
  const min = Math.min(...points);
  const max = Math.max(...points);
  const span = max - min || 1;
  const d = points
    .map(
      (v, i) =>
        `${((i / (points.length - 1)) * w).toFixed(1)},${(h - 1 - ((v - min) / span) * (h - 2)).toFixed(1)}`,
    )
    .join(' ');
  return (
    <svg className='ovk__spark' viewBox={`0 0 ${w} ${h}`} aria-hidden='true'>
      <polyline points={d} />
    </svg>
  );
}
