/* API 调用's trend, beside the breakdown in the data card: requests per hour
 * for a day or less and per day for longer ranges (bars), what they cost (a
 * line), and the hours with failures (a red mark under the bar), from
 * /api/log/(self/)stat under the list's filters. A bar picked narrows the
 * table to that hour or day. */
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import type {
  UsageLogSlot,
  UsageLogStat,
} from '../../hooks/usage-logs/useUsageLogsQuery';

const HOUR = 3_600;

type Bucket = { amount: number; at: Date; errors: number; requests: number };

const pad = (n: number) => String(n).padStart(2, '0');
const dayStart = (at: Date) =>
  new Date(at.getFullYear(), at.getMonth(), at.getDate());
const dayLabel = (at: Date) => pad(at.getMonth() + 1) + '-' + pad(at.getDate());
const clock = (at: Date) => pad(at.getHours()) + ':00';

/** The hourly series folded into local days (or kept by the hour when
 *  `hourly`), with the empty ones filled in. */
export function spendBuckets(
  series: UsageLogStat['series'],
  start: number,
  end: number,
  hourly: boolean,
): { buckets: Bucket[]; hourly: boolean } {
  const buckets: Bucket[] = [];
  const index = new Map<number, Bucket>();
  const keyOf = (at: Date) =>
    hourly
      ? Math.floor(at.getTime() / 1000 / HOUR)
      : dayStart(at).getTime() / 1000;
  const last = new Date(Math.min(end, Date.now() / 1000) * 1000);
  let at = hourly
    ? new Date(Math.floor(start / HOUR) * HOUR * 1000)
    : dayStart(new Date(start * 1000));
  while (at <= last && buckets.length < 400) {
    const bucket = { amount: 0, at, errors: 0, requests: 0 };
    buckets.push(bucket);
    index.set(keyOf(at), bucket);
    at = hourly
      ? new Date(at.getTime() + HOUR * 1000)
      : new Date(at.getFullYear(), at.getMonth(), at.getDate() + 1);
  }
  for (const point of series ?? []) {
    const bucket = index.get(keyOf(new Date(point.bucket * 1000)));
    if (!bucket) continue;
    bucket.amount += Number(point.amount_microusd || 0);
    bucket.requests += Number(point.request_count || 0);
    bucket.errors += Number(point.error_count || 0);
  }
  return { buckets, hourly };
}

/** 1, 2, 2.5, 5 × 10ⁿ at or above `value`, so the axis reads in round steps. */
function niceCeil(value: number) {
  if (!(value > 0)) return 1;
  const power = 10 ** Math.floor(Math.log10(value));
  const step = [1, 2, 2.5, 5, 10].find((n) => n * power >= value) ?? 10;
  return step * power;
}

const compact = new Intl.NumberFormat('en', {
  maximumFractionDigits: 1,
  notation: 'compact',
});
const axisMoney = (usd: number) =>
  '$' +
  (usd >= 100 ? Math.round(usd) : usd >= 1 ? usd.toFixed(0) : usd.toFixed(2));
const tipMoney = (micro: number) => '$' + (micro / 1_000_000).toFixed(2);

/** The bucket's own span, as the table pins it. */
const slotOf = (bucket: Bucket, hourly: boolean): UsageLogSlot => {
  const start = bucket.at.getTime() / 1000;
  const next = hourly
    ? start + HOUR
    : new Date(
        bucket.at.getFullYear(),
        bucket.at.getMonth(),
        bucket.at.getDate() + 1,
      ).getTime() / 1000;
  const label = hourly
    ? `${dayLabel(bucket.at)} ${clock(bucket.at)}–${clock(new Date(next * 1000))}`
    : dayLabel(bucket.at);
  return { end: next, label, start };
};

export function LogTrend({
  failedOnly = false,
  hourly: wantHourly,
  loading,
  onCollapse,
  onPick,
  picked,
  range,
  stat,
}: {
  /** Under 状态 失败 the matching requests are the failures. */
  failedOnly?: boolean;
  hourly: boolean;
  loading: boolean;
  onCollapse: () => void;
  onPick: (slot: UsageLogSlot | null) => void;
  picked: UsageLogSlot | null;
  range: { end: number; start: number };
  stat: UsageLogStat;
}) {
  const { t } = useTranslation();
  const [hover, setHover] = useState(-1);
  const { buckets, hourly } = spendBuckets(
    stat.series,
    range.start,
    range.end,
    wantHourly,
  );
  if (failedOnly) for (const b of buckets) b.requests = b.errors;
  const count = Math.max(buckets.length, 1);
  const ceilReq = niceCeil(Math.max(...buckets.map((b) => b.requests), 0));
  const ceilUsd = niceCeil(
    Math.max(...buckets.map((b) => b.amount), 0) / 1_000_000,
  );
  const width = count * 100;
  const points = buckets.map((bucket, i) => ({
    x: i * 100 + 50,
    y: 100 - (bucket.amount / 1_000_000 / ceilUsd) * 100,
  }));
  const line = points
    .map((p, i) => `${i ? 'L' : 'M'} ${p.x} ${p.y.toFixed(1)}`)
    .join(' ');
  const area = points.length
    ? `${line} L ${points[points.length - 1].x} 100 L ${points[0].x} 100 Z`
    : '';
  const pickedIndex = picked
    ? buckets.findIndex((b) => b.at.getTime() / 1000 === picked.start)
    : -1;
  const shown = hover >= 0 ? hover : pickedIndex;
  const current = shown >= 0 ? buckets[shown] : null;
  const leftPct = ((shown + 0.5) / count) * 100;
  /* Five evenly spaced ticks under the bars. */
  const ticks = Array.from({ length: 5 }, (_, i) => {
    const index = Math.round((i * (count - 1)) / 4);
    const at = buckets[index]?.at;
    if (!at) return '';
    if (!hourly) return dayLabel(at);
    const prev = buckets[Math.round(((i - 1) * (count - 1)) / 4)]?.at;
    return i === 0 || (prev && prev.getDate() !== at.getDate())
      ? `${dayLabel(at)} ${clock(at)}`
      : clock(at);
  });
  const tickLeft = ticks.map((_, i) => {
    const index = Math.round((i * (count - 1)) / 4);
    return ((index + 0.5) / count) * 100;
  });

  return (
    <div className='logv3-trend' aria-busy={loading}>
      <div className='logv3-trend__head'>
        <div className='logv3-legend'>
          <span>
            <i className='logv3-legend__bar' />
            {t('page.console.log.trend.requests', { defaultValue: '请求' })}
          </span>
          <span>
            <i className='logv3-legend__line' />
            {t('page.console.log.trend.spend', { defaultValue: '消费' })}
          </span>
          <span>
            <i className='logv3-legend__err' />
            {t('page.console.log.trend.failed', { defaultValue: '失败' })}
          </span>
        </div>
        <button
          aria-label={t('page.console.log.histogram.hide', {
            defaultValue: '收起图表',
          })}
          className='logv3-iconbtn logv3-iconbtn--sm'
          onClick={onCollapse}
          title={t('page.console.log.histogram.hide', {
            defaultValue: '收起图表',
          })}
          type='button'
        >
          <svg
            aria-hidden='true'
            fill='none'
            height='14'
            stroke='currentColor'
            strokeLinecap='round'
            strokeLinejoin='round'
            strokeWidth='1.6'
            viewBox='0 0 24 24'
            width='14'
          >
            <path d='m18 15-6-6-6 6' />
          </svg>
        </button>
      </div>
      <div className='logv3-trend__grid'>
        <div className='logv3-axis logv3-axis--left'>
          <span>{compact.format(ceilReq)}</span>
          <span>{compact.format(ceilReq / 2)}</span>
          <span>0</span>
        </div>
        <div
          aria-label={t('page.console.log.histogram.label', {
            defaultValue: '每个时段的请求数',
          })}
          className='logv3-plot'
          onMouseLeave={() => setHover(-1)}
          role='group'
        >
          <i className='logv3-plot__rule' style={{ top: 0 }} />
          <i className='logv3-plot__rule' style={{ top: '50%' }} />
          <div className='logv3-plot__bars'>
            {buckets.map((bucket, i) => {
              const slot = slotOf(bucket, hourly);
              const on = i === shown;
              return (
                <button
                  aria-label={`${slot.label} · ${bucket.requests}`}
                  aria-pressed={i === pickedIndex}
                  className='logv3-hit'
                  data-active={i === hover || undefined}
                  key={bucket.at.getTime()}
                  onClick={() => onPick(i === pickedIndex ? null : slot)}
                  onFocus={() => setHover(i)}
                  onMouseEnter={() => setHover(i)}
                  type='button'
                >
                  <i
                    className='logv3-hit__bar'
                    data-on={on || undefined}
                    style={{
                      height: `${Math.max(bucket.requests ? 4 : 2, (bucket.requests / ceilReq) * 100)}%`,
                    }}
                  />
                  {bucket.errors > 0 ? <i className='logv3-hit__err' /> : null}
                </button>
              );
            })}
          </div>
          <svg
            aria-hidden='true'
            className='logv3-plot__line'
            preserveAspectRatio='none'
            viewBox={`0 0 ${width} 100`}
          >
            <path d={area} className='logv3-plot__area' />
            <path
              d={line}
              className='logv3-plot__stroke'
              vectorEffect='non-scaling-stroke'
            />
          </svg>
          {current ? (
            <>
              <i
                className='logv3-plot__dot'
                style={{
                  bottom: `${(current.amount / 1_000_000 / ceilUsd) * 100}%`,
                  left: `${leftPct}%`,
                }}
              />
              <div
                className='logv3-tip'
                style={
                  shown >= count / 2
                    ? { right: `${100 - leftPct + 2}%` }
                    : { left: `${leftPct + 2}%` }
                }
              >
                <div className='logv3-tip__span'>
                  {slotOf(current, hourly).label}
                </div>
                <dl>
                  <dt>
                    {t('page.console.log.trend.spend', {
                      defaultValue: '消费',
                    })}
                  </dt>
                  <dd>{tipMoney(current.amount)}</dd>
                  <dt>
                    {t('page.console.log.trend.requests', {
                      defaultValue: '请求',
                    })}
                  </dt>
                  <dd>{current.requests.toLocaleString('en-US')}</dd>
                  <dt>
                    {t('page.console.log.trend.failed', {
                      defaultValue: '失败',
                    })}
                  </dt>
                  <dd data-bad={current.errors > 0 || undefined}>
                    {current.errors.toLocaleString('en-US')}
                  </dd>
                </dl>
              </div>
            </>
          ) : null}
        </div>
        <div className='logv3-axis'>
          <span>{axisMoney(ceilUsd)}</span>
          <span>{axisMoney(ceilUsd / 2)}</span>
          <span>$0</span>
        </div>
      </div>
      <div className='logv3-ticks'>
        {ticks.map((tick, i) => (
          <span key={i} style={{ left: `${tickLeft[i]}%` }}>
            {tick}
          </span>
        ))}
      </div>
    </div>
  );
}
