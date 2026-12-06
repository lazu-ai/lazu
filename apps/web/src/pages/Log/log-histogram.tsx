/* API 调用's traffic strip, on top of the log table: requests per hour for
 * 24 小时 and per day for longer ranges, from /api/log/(self/)stat under the
 * list's filters. It folds away to give the table the room. */
import { ChevronDown, ChevronUp } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { UsageRangePreset } from '../../hooks/usage-logs/usageRange';
import type { UsageLogStat } from '../../hooks/usage-logs/useUsageLogsQuery';

const HOUR = 3_600;

type Bucket = { amount: number; at: Date; requests: number };

const pad = (n: number) => String(n).padStart(2, '0');
const dayStart = (at: Date) =>
  new Date(at.getFullYear(), at.getMonth(), at.getDate());
const bucketLabel = (at: Date, hourly: boolean) =>
  pad(at.getMonth() + 1) +
  '-' +
  pad(at.getDate()) +
  (hourly ? ' ' + pad(at.getHours()) + ':00' : '');
const money = (micro: number) => '$' + (micro / 1_000_000).toFixed(2);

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
    const bucket = { amount: 0, at, requests: 0 };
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
  }
  return { buckets, hourly };
}

export function LogHistogram({
  loading,
  preset,
  range,
  stat,
}: {
  loading: boolean;
  preset: UsageRangePreset | 'custom';
  range: { days: number; end: number; start: number };
  stat: UsageLogStat;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(true);
  const { buckets, hourly } = spendBuckets(
    stat.series,
    range.start,
    range.end,
    preset === '24h' || range.days <= 1,
  );
  const peak = Math.max(...buckets.map((bucket) => bucket.requests), 0);
  const label = open
    ? t('page.console.log.histogram.hide', { defaultValue: '收起图表' })
    : t('page.console.log.histogram.show', { defaultValue: '展开图表' });
  const height = (requests: number) => {
    if (!peak) return 2;
    return Math.max((requests / peak) * 100, requests ? 4 : 2);
  };
  return (
    <div className='logv2-hist' data-open={open ? 'true' : undefined}>
      <button
        aria-expanded={open}
        aria-label={label}
        className='logv2-hist__toggle'
        onClick={() => setOpen((current) => !current)}
        title={label}
        type='button'
      >
        {open ? (
          <ChevronUp aria-hidden='true' size={15} />
        ) : (
          <ChevronDown aria-hidden='true' size={15} />
        )}
      </button>
      {open ? (
        <div
          aria-busy={loading}
          aria-label={t('page.console.log.histogram.label', {
            defaultValue: '每个时段的请求数',
          })}
          className='logv2-hist__bars'
          role='img'
        >
          {buckets.map((bucket) => (
            <i
              key={bucket.at.getTime()}
              style={{ height: `${height(bucket.requests)}%` }}
              title={[
                bucketLabel(bucket.at, hourly),
                t('page.console.log.histogram.requests', {
                  count: bucket.requests,
                  defaultValue: '{{count}} 次',
                }),
                money(bucket.amount),
              ].join(' · ')}
            />
          ))}
        </div>
      ) : null}
    </div>
  );
}
