/* The top of API 调用's data card: four figures for the range, then the
 * trend and the breakdown side by side. Every figure follows the list's
 * filters; a name picked in the breakdown filters the table by it. */
import { useState } from 'react';
import { LogTrend } from './log-histogram';
import { agentName } from '../../components/ui/agent-badge';
import { PendingValue } from '../../components/ui/pending';
import { asMicroUSD, formatMoney } from '../../helpers/money';
import { useUsageRange } from '../../hooks/usage-logs/usageRange';
import {
  type UsageBreakdownDim,
  type UsageUserAggregateRow,
  useUsageBreakdownQuery,
} from '../../hooks/usage-logs/useUsageLogsQuery';
import type { useUsageLogsQuery } from '../../hooks/usage-logs/useUsageLogsQuery';

type Logs = ReturnType<typeof useUsageLogsQuery>;

const BAND_KEY = 'page-console-log-band';
const compact = new Intl.NumberFormat('en', {
  maximumFractionDigits: 1,
  notation: 'compact',
});

/** "420ms" under a second, "1.24s" from there on. */
const ttftText = (ms: number) =>
  ms < 1000 ? `${Math.round(ms)}ms` : `${(ms / 1000).toFixed(2)}s`;

function Figure({
  children,
  label,
  loading,
}: {
  children: React.ReactNode;
  label: string;
  loading: boolean;
}) {
  return (
    <div className='logv3-kpi__cell'>
      <span className='logv3-kpi__label'>{label}</span>
      <div className='logv3-kpi__row'>
        {loading ? <PendingValue chars={8} /> : children}
      </div>
    </div>
  );
}

function KpiStrip({ logs }: { logs: Logs }) {
  const { stat, statLoading: loading, t } = logs;
  const amount = Number(stat.amount_microusd || 0);
  const previous = stat.previous_amount_microusd;
  const change =
    previous && previous > 0 ? ((amount - previous) / previous) * 100 : null;
  const failed = Number(stat.error_count || 0);
  const onlyFailed = ['5', '6'].includes(logs.filters.logType);
  const prompt = Number(stat.prompt_tokens || 0);
  const ttft = Number(stat.median_ttft_ms || 0);
  return (
    <div className='logv3-kpi'>
      <Figure
        label={t('page.console.log.kpi.spend', { defaultValue: '消费' })}
        loading={loading}
      >
        <span className='logv3-kpi__value'>
          {formatMoney(asMicroUSD(amount), 2)}
        </span>
        {change !== null && Math.abs(change) >= 0.05 ? (
          <span
            className='logv3-kpi__aside'
            title={t('page.console.log.kpi.vsPrevious', {
              defaultValue: '与上一段同样长的时间相比',
            })}
          >
            {change > 0 ? '↑' : '↓'}
            {Math.abs(change).toFixed(1)}%
          </span>
        ) : null}
      </Figure>
      <Figure
        label={t('page.console.log.kpi.requests', { defaultValue: '请求' })}
        loading={loading}
      >
        <span className='logv3-kpi__value'>
          {/* Under 失败 the stat counts no consumption; the matching
              requests are the failures. */}
          {Number(
            (onlyFailed ? stat.error_count : stat.request_count) || 0,
          ).toLocaleString('en-US')}
        </span>
        {failed > 0 || onlyFailed ? (
          <button
            aria-pressed={onlyFailed}
            className='logv3-errlink'
            data-active={onlyFailed || undefined}
            onClick={() =>
              logs.submitFilters({
                ...logs.filters,
                logType: onlyFailed ? '0' : '5',
              })
            }
            type='button'
          >
            {t('page.console.log.kpi.failed', {
              count: failed,
              defaultValue: '{{count}} 失败',
            })}
          </button>
        ) : null}
      </Figure>
      <Figure
        label={t('page.console.log.kpi.input', { defaultValue: '输入 Token' })}
        loading={loading}
      >
        <span className='logv3-kpi__value'>{compact.format(prompt)}</span>
        {prompt > 0 ? (
          <span className='logv3-kpi__aside'>
            {t('page.console.log.kpi.cacheHit', {
              defaultValue: '缓存命中 {{pct}}%',
              pct: (Number(stat.cache_hit_ratio || 0) * 100).toFixed(1),
            })}
          </span>
        ) : null}
      </Figure>
      <Figure
        label={t('page.console.log.kpi.ttft', { defaultValue: '首字（中位）' })}
        loading={loading}
      >
        <span className='logv3-kpi__value'>
          {ttft > 0 ? ttftText(ttft) : '—'}
        </span>
      </Figure>
    </div>
  );
}

type Dim = { key: UsageBreakdownDim; label: string };

/* Models get the categorical colours (they are the one dimension charts
   compare by colour); the other dimensions stay on the neutral ramp. */
const TONES = {
  colored: [1, 2, 3, 4].map((n) => `var(--lazu-chart-cat-${n})`),
  neutral: [1, 2, 3, 4].map((n) => `var(--lazu-chart-series-${n})`),
  other: 'var(--lazu-chart-cat-other)',
};

/** The name a breakdown row filters the table by, and how it reads. */
const rowFilter = (dim: UsageBreakdownDim, row: UsageUserAggregateRow) => {
  const name = String(row.name ?? '');
  switch (dim) {
    case 'channel':
      return { channel: String(row.id || ''), channel_match: '' };
    case 'client':
      return { client: name || '__none__' };
    case 'key':
      return { token_match: '', token_name: name };
    case 'user':
      return { user_id: String(row.id || ''), user_match: '', username: name };
    default:
      return { model_match: '', model_name: name };
  }
};

const isPicked = (
  dim: UsageBreakdownDim,
  row: UsageUserAggregateRow,
  filters: Logs['filters'],
) => {
  const name = String(row.name ?? '');
  switch (dim) {
    case 'channel':
      return filters.channel !== '' && filters.channel === String(row.id);
    case 'client':
      return filters.client === (name || '__none__');
    case 'key':
      return filters.token_name !== '' && filters.token_name === name;
    case 'user':
      return filters.username !== '' && filters.username === name;
    default:
      return filters.model_name !== '' && filters.model_name === name;
  }
};

const CLEAR: Record<UsageBreakdownDim, Partial<Logs['filters']>> = {
  channel: { channel: '', channel_match: '' },
  client: { client: '' },
  key: { token_match: '', token_name: '' },
  model: { model_match: '', model_name: '' },
  user: { user_id: '', user_match: '', username: '' },
};

function Breakdown({ logs }: { logs: Logs }) {
  const { t } = logs;
  const dims: Dim[] = logs.isAdminUser
    ? [
        { key: 'model', label: t('page.console.log.pill.model') },
        { key: 'user', label: t('page.console.log.pill.user') },
        { key: 'channel', label: t('page.console.log.pill.channel') },
        { key: 'client', label: t('page.console.log.pill.client') },
      ]
    : [
        { key: 'model', label: t('page.console.log.pill.model') },
        { key: 'key', label: t('page.console.log.pill.key') },
        { key: 'client', label: t('page.console.log.pill.client') },
      ];
  const [dimKey, setDimKey] = useState<UsageBreakdownDim>('model');
  const [chosen, setSort] = useState<'amount' | 'requests'>('amount');
  /* Under 状态 失败 nothing was charged: rank by the failures. */
  const failedOnly = ['5', '6'].includes(logs.filters.logType);
  const sort = failedOnly ? 'requests' : chosen;
  const dim = dims.find((item) => item.key === dimKey) ?? dims[0];
  const query = useUsageBreakdownQuery({
    admin: logs.isAdminUser,
    dim: dim.key,
    filters: logs.filters,
    project: logs.project,
  });
  const value = (row: UsageUserAggregateRow) =>
    Number(
      (sort === 'amount'
        ? row.amount_microusd
        : failedOnly
          ? row.error_count
          : row.request_count) || 0,
    );
  const all = [...(query.data ?? [])].sort((a, b) => value(b) - value(a));
  const top = all.slice(0, 4);
  const rest = all.slice(4);
  const restValue = rest.reduce((sum, row) => sum + value(row), 0);
  const total = all.reduce((sum, row) => sum + value(row), 0);
  const peak = Math.max(...top.map(value), restValue, 1);
  const tones = dim.key === 'model' ? TONES.colored : TONES.neutral;
  const shown = (v: number) =>
    sort === 'amount'
      ? formatMoney(asMicroUSD(v), 2)
      : v.toLocaleString('en-US');
  const pct = (v: number) =>
    total > 0 ? `${Math.round((v / total) * 100)}%` : '';
  const label = (row: UsageUserAggregateRow) => {
    const name = String(row.name ?? '');
    if (dim.key === 'client')
      return name
        ? agentName(name)
        : t('page.console.log.breakdown.noClient', { defaultValue: '未识别' });
    return name || '—';
  };
  return (
    <div className='logv3-break'>
      <div className='logv3-break__head'>
        <div className='logv3-seg' role='group'>
          {dims.map((item) => (
            <button
              aria-pressed={item.key === dim.key}
              className='logv3-seg__btn'
              data-active={item.key === dim.key || undefined}
              key={item.key}
              onClick={() => setDimKey(item.key)}
              type='button'
            >
              {item.label}
            </button>
          ))}
        </div>
        <div className='logv3-seg logv3-seg--sm' role='group'>
          {(failedOnly
            ? (['requests'] as const)
            : (['amount', 'requests'] as const)
          ).map((key) => (
            <button
              aria-pressed={sort === key}
              className='logv3-seg__btn'
              data-active={sort === key || undefined}
              key={key}
              onClick={() => setSort(key)}
              type='button'
            >
              {key === 'amount'
                ? t('page.console.log.trend.spend', { defaultValue: '消费' })
                : failedOnly
                  ? t('page.console.log.trend.failed', { defaultValue: '失败' })
                  : t('page.console.log.trend.requests', {
                      defaultValue: '请求',
                    })}
            </button>
          ))}
        </div>
      </div>
      <div className='logv3-break__rows' aria-busy={query.isLoading}>
        {query.isLoading ? (
          Array.from({ length: 5 }, (_, i) => (
            <span className='logv3-rank' key={i}>
              <PendingValue chars={22} />
            </span>
          ))
        ) : !all.length ? (
          <span className='logv3-break__empty'>
            {t('page.console.log.breakdown.empty', {
              defaultValue: '没有数据',
            })}
          </span>
        ) : (
          <>
            {top.map((row, i) => {
              const picked = isPicked(dim.key, row, logs.filters);
              return (
                <button
                  aria-pressed={picked}
                  className='logv3-rank'
                  data-active={picked || undefined}
                  key={`${row.id}-${row.name}`}
                  onClick={() =>
                    logs.submitFilters({
                      ...logs.filters,
                      ...(picked ? CLEAR[dim.key] : rowFilter(dim.key, row)),
                    })
                  }
                  style={{ '--tone': tones[i] } as React.CSSProperties}
                  title={label(row)}
                  type='button'
                >
                  <i className='logv3-rank__sw' />
                  <span className='logv3-rank__name'>{label(row)}</span>
                  <span className='logv3-rank__track'>
                    <i
                      style={{
                        width: `${Math.max(4, (value(row) / peak) * 100)}%`,
                      }}
                    />
                  </span>
                  <span className='logv3-rank__val'>{shown(value(row))}</span>
                  <span className='logv3-rank__pct'>{pct(value(row))}</span>
                </button>
              );
            })}
            {rest.length ? (
              <span
                className='logv3-rank logv3-rank--rest'
                style={{ '--tone': TONES.other } as React.CSSProperties}
              >
                <i className='logv3-rank__sw' />
                <span className='logv3-rank__name'>
                  {t('page.console.log.breakdown.other', {
                    count: rest.length,
                    defaultValue: '其他 {{count}} 个',
                  })}
                </span>
                <span className='logv3-rank__track'>
                  <i
                    style={{
                      width: `${Math.max(4, (restValue / peak) * 100)}%`,
                    }}
                  />
                </span>
                <span className='logv3-rank__val'>{shown(restValue)}</span>
                <span className='logv3-rank__pct'>{pct(restValue)}</span>
              </span>
            ) : null}
          </>
        )}
      </div>
    </div>
  );
}

export function LogOverview({ logs }: { logs: Logs }) {
  const { range } = useUsageRange();
  const [open, setOpen] = useState(
    () => localStorage.getItem(BAND_KEY) !== 'closed',
  );
  const toggle = (next: boolean) => {
    setOpen(next);
    localStorage.setItem(BAND_KEY, next ? 'open' : 'closed');
  };
  const hourly =
    range.preset === '24h' || range.preset === '1h' || range.days <= 2;
  return (
    <>
      <KpiStrip logs={logs} />
      {open ? (
        <div className='logv3-band'>
          <LogTrend
            failedOnly={['5', '6'].includes(logs.filters.logType)}
            hourly={hourly}
            loading={logs.statLoading}
            onCollapse={() => toggle(false)}
            onPick={logs.setSlot}
            picked={logs.slot}
            range={range}
            stat={logs.stat}
          />
          <Breakdown logs={logs} />
        </div>
      ) : (
        <div className='logv3-bandbar'>
          <button
            className='logv3-tbtn logv3-tbtn--bare'
            onClick={() => toggle(true)}
            type='button'
          >
            {logs.t('page.console.log.histogram.show', {
              defaultValue: '展开图表',
            })}
            <svg
              aria-hidden='true'
              fill='none'
              height='13'
              stroke='currentColor'
              strokeLinecap='round'
              strokeLinejoin='round'
              strokeWidth='1.6'
              viewBox='0 0 24 24'
              width='13'
            >
              <path d='m6 9 6 6 6-6' />
            </svg>
          </button>
        </div>
      )}
    </>
  );
}
