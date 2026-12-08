/* 总览 (WorkspaceOverview): the range in the head, five compact KPI cards with
   sparklines, full-width multi-color model consumption chart, two non-redundant
   technical charts (Token 与缓存, 请求与失败), plus 主力模型 and Agent 会话. An
   empty wallet puts the one red notice above the cards. */
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import {
  buildModelColorMap,
  ModelStackedChart,
} from './ModelDistributionCharts';
import {
  bucketLabels,
  OVERVIEW_PRESETS,
  useOverviewQuery,
  type OverviewData,
  type OverviewRange,
} from './overview-api';
import { Metric, OverviewHeader } from './overview-parts';
import { Sparkline, StackBars } from './StackBars';
import { Button } from '../../../components/ui/button';
import { ErrorState } from '../../../components/ui/error-state';
import {
  formatCount,
  formatMicroUsd,
  formatMicroUsdCompact,
  relativeChange,
  splitDuration,
} from '../../../components/ui/metric-format';
import { PendingBlock, PendingValue } from '../../../components/ui/pending';
import { useIsMobile } from '../../../hooks/common/useIsMobile';
import './overview.css';

const ns = 'page.console.overview';
const SUCCESS_TARGET = 0.99;
const CHART_HEIGHT = 148;

type Props = {
  range: OverviewRange;
  onRange: (range: OverviewRange) => void;
  /** Wallet balance in microUSD; undefined while it is still loading. */
  balance: number | undefined;
  /** No request yet on this account: the cards wait for the first call. */
  awaitingFirstCall?: boolean;
  /** The first-run panel shown under the cards while awaitingFirstCall. */
  firstRun?: React.ReactNode;
  /** Links to apps beside the console, shown before the range picker. */
  appLinks?: { href: string; label: string }[];
  canInspectUsage: boolean;
  canTopUp?: boolean;
};

const integer = new Intl.NumberFormat('en-US', { maximumFractionDigits: 0 });

function ratio(part: number, whole: number): number | null {
  return whole > 0 ? Math.min(1, part / whole) : null;
}

function percent(value: number | null): string {
  return value === null ? '—' : `${(value * 100).toFixed(1)}%`;
}

type Kpi = {
  key: string;
  label: string;
  value: string;
  exactTitle?: string;
  spark: number[];
  /** Relative change for counts, point change for ratios. */
  change: { kind: 'rel' | 'pt'; value: number } | null;
  alert?: boolean;
  note?: string;
};

function KpiCard({
  kpi,
  pending,
  waiting,
}: {
  kpi: Kpi;
  pending: boolean;
  waiting: string | null;
}) {
  const { t } = useTranslation();
  const change = kpi.change;
  /* No movement reads as 0.0% without an arrow. */
  const still = change ? Math.abs(change.value) < 0.0005 : false;
  const arrow = !change || still ? '' : change.value > 0 ? '↑ ' : '↓ ';
  const amount = change
    ? change.kind === 'rel'
      ? `${Math.abs(change.value * 100).toFixed(1)}%`
      : t(`${ns}.points`, {
          defaultValue: '{{value}} 个点',
          value: Math.abs(change.value * 100).toFixed(1),
        })
    : '';
  return (
    <div
      className='ovk'
      data-alert={kpi.alert ? '' : undefined}
      data-kpi={kpi.key}
    >
      <div className='ovk__top'>
        <span className='ovk__label'>{kpi.label}</span>
        {pending ? null : <Sparkline values={waiting ? [] : kpi.spark} />}
      </div>
      <strong
        className='ovk__value'
        title={pending ? undefined : kpi.exactTitle}
      >
        <Metric pending={pending} chars={7}>
          {kpi.value}
        </Metric>
      </strong>
      <div className='ovk__foot'>
        {pending ? (
          <PendingValue chars={14} />
        ) : waiting ? (
          <span className='ovk__note'>{waiting}</span>
        ) : (
          <>
            <span className='ovk__delta ovw-mono'>
              {change ? `${arrow}${amount}` : '—'}
            </span>
            <span className='ovk__note'>
              {kpi.note ||
                t(`${ns}.vsPrevious`, { defaultValue: '较上一周期' })}
            </span>
          </>
        )}
      </div>
    </div>
  );
}

function ChartCard({
  title,
  meta,
  aside,
  children,
}: {
  title: string;
  meta?: string;
  aside?: React.ReactNode;
  children: React.ReactNode;
}) {
  return (
    <section className='ov-panel ovc'>
      <div className='ovc__head'>
        <div className='ovc__title-group'>
          <strong>{title}</strong>
          {meta ? <span className='ovc__meta ovw-mono'>{meta}</span> : null}
        </div>
        {aside ? <span className='ovc__aside'>{aside}</span> : null}
      </div>
      {children}
    </section>
  );
}

function rangeCaption(
  range: OverviewRange,
  t: (key: string, options?: Record<string, unknown>) => string,
) {
  switch (range.preset) {
    case '24h':
      return t(`${ns}.recent.24h`, { defaultValue: '近 24 小时' });
    case '7d':
      return t(`${ns}.recent.7d`, { defaultValue: '近 7 天' });
    case '30d':
      return t(`${ns}.recent.30d`, { defaultValue: '近 30 天' });
    case '90d':
      return t(`${ns}.recent.90d`, { defaultValue: '近 90 天' });
    default:
      return t(`${ns}.recent.custom`, { defaultValue: '所选时段' });
  }
}

function buildKpis(
  data: OverviewData | undefined,
  t: (key: string, options?: Record<string, unknown>) => string,
  exhausted: boolean,
): Kpi[] {
  const totals = data?.totals;
  const prev = data?.previous;
  const series = data?.series || [];
  const tokens = (x?: { prompt_tokens: number; completion_tokens: number }) =>
    (x?.prompt_tokens ?? 0) + (x?.completion_tokens ?? 0);
  const rel = (a: number, b: number) => {
    const value = relativeChange(a, b);
    return value === null ? null : { kind: 'rel' as const, value };
  };
  const pt = (a: number | null, b: number | null) =>
    a === null || b === null ? null : { kind: 'pt' as const, value: a - b };
  const cache = ratio(totals?.cached_tokens ?? 0, totals?.prompt_tokens ?? 0);
  const cachePrev = ratio(prev?.cached_tokens ?? 0, prev?.prompt_tokens ?? 0);
  /* No request settled in the window: there is no rate to show, and no
     alarm to raise. */
  const success = totals?.outcome_count ? (totals.success_rate ?? null) : null;
  const successPrev = prev?.outcome_count ? (prev.success_rate ?? null) : null;
  const successAlert = success !== null && success < SUCCESS_TARGET;
  const spendMicro = totals?.amount_microusd ?? 0;
  const reqCount = totals?.request_count ?? 0;
  return [
    {
      key: 'spend',
      label: t(`${ns}.totalSpend`, { defaultValue: '总花费' }),
      value: formatMicroUsdCompact(spendMicro),
      exactTitle: formatMicroUsd(spendMicro),
      spark: series.map((b) => b.amount_microusd),
      change: rel(spendMicro, prev?.amount_microusd ?? 0),
    },
    {
      key: 'requests',
      label: t(`${ns}.requests`, { defaultValue: '请求数' }),
      value: formatCount(reqCount),
      exactTitle: integer.format(reqCount),
      spark: series.map((b) => b.request_count),
      change: rel(reqCount, prev?.request_count ?? 0),
    },
    {
      key: 'tokens',
      label: 'Token',
      value: formatCount(tokens(totals)),
      spark: series.map((b) => tokens(b)),
      change: rel(tokens(totals), tokens(prev)),
    },
    {
      key: 'cache',
      label: t(`${ns}.cacheRate`, { defaultValue: '缓存命中率' }),
      value: percent(cache),
      spark: series.map((b) => ratio(b.cached_tokens, b.prompt_tokens) ?? 0),
      change: pt(cache, cachePrev),
    },
    {
      key: 'success',
      label: t(`${ns}.successRate`, { defaultValue: '成功率' }),
      value: percent(success),
      spark: series.map((b) =>
        b.outcome_count > 0 ? 1 - b.error_count / b.outcome_count : 1,
      ),
      change: pt(success, successPrev),
      alert: successAlert,
      note:
        successAlert && exhausted
          ? t(`${ns}.includesNoBalance`, { defaultValue: '含余额不足' })
          : undefined,
    },
  ];
}

export default function WorkspaceOverview({
  range,
  onRange,
  balance,
  awaitingFirstCall = false,
  firstRun,
  appLinks = [],
  canInspectUsage,
  canTopUp = true,
}: Props) {
  const { t, i18n } = useTranslation();
  const query = useOverviewQuery('self', range);
  const data = query.data;
  /* With failures in the window, 调用日志 opens on them, in the same window. */
  const failuresHref = data?.totals?.error_count
    ? `/console/usage?${new URLSearchParams({
        type: '5',
        start_timestamp: String(data.start ?? 0),
        end_timestamp: String(data.end ?? 0),
      })}`
    : '/console/usage';
  const pending = query.isPending;
  const failedEmpty = query.isError && !data;
  const exhausted = balance !== undefined && balance <= 0;
  const { labels, titles, partial } = useMemo(
    () => bucketLabels(data, i18n.language),
    [data, i18n.language],
  );
  const nowLabel = t(`${ns}.now`, { defaultValue: '现在' });
  const axis = labels.map((label) => (label === 'now' ? nowLabel : label));
  const series = data?.series || [];
  const kpis = buildKpis(data, t, exhausted);
  const waiting = (key: string) =>
    !awaitingFirstCall
      ? null
      : key === 'cache' || key === 'success'
        ? t(`${ns}.noData`, { defaultValue: '暂无数据' })
        : t(`${ns}.waitingFirstCall`, { defaultValue: '等待首次调用' });

  const colorByModel = useMemo(
    () => buildModelColorMap(data?.model_series, data?.models),
    [data?.model_series, data?.models],
  );

  const cacheHitRate = ratio(
    data?.totals?.cached_tokens ?? 0,
    data?.totals?.prompt_tokens ?? 0,
  );

  const chart = (node: React.ReactNode) =>
    pending ? <PendingBlock height={CHART_HEIGHT + 22} /> : node;

  const narrow = useIsMobile();
  const common = {
    labels: axis,
    titles,
    partial,
    height: CHART_HEIGHT,
    maxLabels: narrow ? 4 : 7,
  };
  const presetLabel = (preset: string) =>
    t(`${ns}.range.${preset}`, { defaultValue: preset });

  const sessions = data?.sessions;
  const duration = splitDuration(sessions?.median_duration_seconds ?? 0);

  return (
    <div className='ov-page ovw'>
      {narrow ? (
        <div className='ovw-phead'>
          <div className='ovw-phead__row'>
            <h1 className='ov-title'>
              {t(`${ns}.workspaceTitle`, { defaultValue: '总览' })}
            </h1>
            <span className='ovw-phead__range'>{rangeCaption(range, t)}</span>
          </div>
          {/* Before the first call there is no range to pick (P08). */}
          <div
            className='ov-seg ovw-phead__seg'
            data-hidden={awaitingFirstCall ? 'true' : undefined}
            role='group'
            aria-label={t(`${ns}.range.group`, { defaultValue: '时间范围' })}
          >
            {OVERVIEW_PRESETS.map((preset) => (
              <button
                data-owns-chrome
                key={preset}
                type='button'
                className='ov-seg__btn'
                aria-pressed={range.preset === preset}
                onClick={() => onRange({ preset })}
              >
                {presetLabel(preset)}
              </button>
            ))}
          </div>
        </div>
      ) : (
        <OverviewHeader
          title={t(`${ns}.workspaceTitle`, { defaultValue: '总览' })}
          range={range}
          onRange={onRange}
          leading={
            appLinks.length > 0
              ? appLinks.map((link) => (
                  <a
                    className='ov-link ovw__app'
                    href={link.href}
                    key={link.href}
                  >
                    {link.label} ↗
                  </a>
                ))
              : null
          }
        />
      )}

      {exhausted && !awaitingFirstCall ? (
        <div className='ovw-stop' role='alert'>
          <span className='ovw-stop__tag ovw-mono'>STOP</span>
          <span className='ovw-stop__text'>
            {t(`${ns}.exhausted`, {
              defaultValue: '余额已用完，API 请求会被拒绝。充值后立即恢复。',
            })}
          </span>
          {canTopUp ? (
            <>
              <Link className='ovw-stop__link' to='/console/wallet#auto-reload'>
                {t(`${ns}.enableAutoReload`, {
                  defaultValue: '开启自动充值 →',
                })}
              </Link>
              <Link className='ovw-stop__cta' to='/console/wallet'>
                {t(`${ns}.topUpNow`, { defaultValue: '立即充值' })}
              </Link>
            </>
          ) : null}
        </div>
      ) : null}

      {query.isError ? (
        <ErrorState
          action={
            <Button
              onClick={() => void query.refetch()}
              size='sm'
              variant='secondary'
            >
              {t('common.retry', { defaultValue: '重试' })}
            </Button>
          }
          error={query.error}
        />
      ) : null}

      {/* Failed with nothing to show: the error alone, not $0.00 and empty
          charts that read as a quiet month. A refetch that fails keeps the
          figures it had under the error. */}
      {failedEmpty ? null : (
        <>
          <div className='ovw-kpis'>
            {/* A phone before the first call keeps 总花费 and 请求数 (P08). */}
            {(narrow && awaitingFirstCall
              ? kpis.filter(
                  (kpi) => kpi.key === 'spend' || kpi.key === 'requests',
                )
              : kpis
            ).map((kpi) => (
              <KpiCard
                key={kpi.key}
                kpi={
                  awaitingFirstCall &&
                  (kpi.key === 'cache' || kpi.key === 'success')
                    ? { ...kpi, value: '—', alert: false }
                    : kpi
                }
                pending={pending}
                waiting={waiting(kpi.key)}
              />
            ))}
          </div>

          {awaitingFirstCall ? (
            firstRun
          ) : (
            <>
              {pending ? (
                <section className='ov-panel ovc'>
                  <PendingBlock height={252} />
                </section>
              ) : (
                <ModelStackedChart
                  title={t(`${ns}.chart.modelUsage`, {
                    defaultValue: '模型消耗分布',
                  })}
                  subtitle={t(`${ns}.chart.totalSummary`, {
                    defaultValue: '总计 {{amount}} · {{requests}} 请求',
                    amount: formatMicroUsdCompact(
                      data?.totals?.amount_microusd ?? 0,
                    ),
                    requests: formatCount(data?.totals?.request_count ?? 0),
                  })}
                  labels={axis}
                  titles={titles}
                  partial={partial}
                  modelSeries={data?.model_series}
                  fallbackSeries={series}
                  colorByModel={colorByModel}
                  otherLabel={t(`${ns}.chart.other`, { defaultValue: '其他' })}
                  fallbackLabel={t(`${ns}.spendLabel`, {
                    defaultValue: '花费',
                  })}
                  metricLabels={{
                    amount: t(`${ns}.spendLabel`, { defaultValue: '花费' }),
                    requests: t(`${ns}.requests`, { defaultValue: '请求数' }),
                  }}
                  modeLabels={{
                    bar: t(`${ns}.chart.bar`, { defaultValue: '柱状图' }),
                    area: t(`${ns}.chart.area`, { defaultValue: '面积图' }),
                  }}
                  emptyLabel={t(`${ns}.noTraffic`, {
                    defaultValue: '这段时间没有请求',
                  })}
                  height={216}
                  maxLabels={narrow ? 4 : 10}
                  aside={
                    !narrow && canInspectUsage ? (
                      <Link className='ovc__link' to='/console/usage'>
                        {t(`${ns}.view`, { defaultValue: '查看 ›' })}
                      </Link>
                    ) : null
                  }
                />
              )}

              <div className='ovw-charts'>
                <ChartCard
                  title={t(`${ns}.tokenCache`, {
                    defaultValue: 'Token 与缓存',
                  })}
                  meta={
                    cacheHitRate !== null
                      ? t(`${ns}.hitRateShort`, {
                          defaultValue: '命中率 {{value}}',
                          value: percent(cacheHitRate),
                        })
                      : undefined
                  }
                  aside={
                    canInspectUsage ? (
                      <Link className='ovc__link' to='/console/usage'>
                        {t(`${ns}.view`, { defaultValue: '查看 ›' })}
                      </Link>
                    ) : null
                  }
                >
                  {chart(
                    <StackBars
                      ariaLabel={t(`${ns}.tokenCache`, {
                        defaultValue: 'Token 与缓存',
                      })}
                      {...common}
                      axis={false}
                      format={(v) => formatCount(v)}
                      series={[
                        {
                          key: 'input',
                          label: t(`${ns}.legend.newInput`, {
                            defaultValue: '新输入',
                          }),
                          tone: 'var(--lazu-chart-series-4)',
                          values: series.map((b) =>
                            Math.max(0, b.prompt_tokens - b.cached_tokens),
                          ),
                        },
                        {
                          key: 'cached',
                          label: t(`${ns}.cacheHit`, {
                            defaultValue: '缓存命中',
                          }),
                          tone: 'var(--lazu-chart-cache-hit)',
                          values: series.map((b) => b.cached_tokens),
                        },
                        {
                          key: 'output',
                          label: t(`${ns}.legend.output`, {
                            defaultValue: '输出',
                          }),
                          tone: 'var(--lazu-chart-series-1)',
                          values: series.map((b) => b.completion_tokens),
                        },
                      ]}
                    />,
                  )}
                </ChartCard>
                <ChartCard
                  title={t(`${ns}.chart.requestsFailures`, {
                    defaultValue: '请求与失败',
                  })}
                  aside={
                    canInspectUsage ? (
                      <Link className='ovc__link' to={failuresHref}>
                        {t(`${ns}.view`, { defaultValue: '查看 ›' })}
                      </Link>
                    ) : null
                  }
                >
                  {chart(
                    <StackBars
                      ariaLabel={t(`${ns}.chart.requestsFailures`, {
                        defaultValue: '请求与失败',
                      })}
                      {...common}
                      axis={false}
                      format={(v) => formatCount(v)}
                      series={[
                        {
                          key: 'ok',
                          label: t(`${ns}.legend.success`, {
                            defaultValue: '成功',
                          }),
                          tone: 'var(--lazu-chart-series-1)',
                          values: series.map((b) =>
                            Math.max(0, b.request_count - b.error_count),
                          ),
                        },
                        {
                          key: 'failed',
                          label: t(`${ns}.legend.failures`, {
                            defaultValue: '失败',
                          }),
                          tone: 'var(--lazu-chart-anomaly)',
                          values: series.map((b) => b.error_count),
                        },
                      ]}
                    />,
                  )}
                </ChartCard>
              </div>

              <div
                className='ovw-bottom'
                data-single={!canInspectUsage || undefined}
              >
                <section className='ov-panel ovw-models'>
                  <div className='ovc__head ovw-models__head'>
                    <strong>
                      {t(`${ns}.topModels`, { defaultValue: '主力模型' })}
                    </strong>
                    {canInspectUsage ? (
                      <Link className='ovc__link' to='/console/usage'>
                        {t(`${ns}.view`, { defaultValue: '查看 ›' })}
                      </Link>
                    ) : null}
                  </div>
                  {narrow && !pending && (data?.models || []).length ? (
                    <ul className='ovw-mlist'>
                      {(data?.models || []).slice(0, 3).map((m) => {
                        const hit = ratio(
                          m.cached_input_tokens,
                          m.prompt_tokens,
                        );
                        const sw = colorByModel.get(m.name);
                        return (
                          <li key={`${m.id}-${m.name}`}>
                            <span className='ovw-mlist__text'>
                              <span className='ovw-mono ovw-mlist__name ovm-model-cell'>
                                {sw ? (
                                  <i
                                    className='ovm-swatch'
                                    style={{ background: sw }}
                                    aria-hidden='true'
                                  />
                                ) : null}
                                <span>{m.name}</span>
                              </span>
                              <span className='ovw-mono ovw-mlist__sub'>
                                {[
                                  t(`${ns}.timesCount`, {
                                    defaultValue: '{{count}} 次',
                                    count: formatCount(m.request_count),
                                  }),
                                  hit
                                    ? t(`${ns}.cacheShort`, {
                                        defaultValue: '缓存 {{value}}',
                                        value: `${Math.round(hit * 100)}%`,
                                      })
                                    : '',
                                ]
                                  .filter(Boolean)
                                  .join(' · ')}
                              </span>
                            </span>
                            <span
                              className='ovw-mono ovw-mlist__amount'
                              title={formatMicroUsd(m.amount_microusd)}
                            >
                              {formatMicroUsdCompact(m.amount_microusd)}
                            </span>
                          </li>
                        );
                      })}
                    </ul>
                  ) : (
                    <table className='ovw-table'>
                      <thead>
                        <tr>
                          <th>{t(`${ns}.model`, { defaultValue: '模型' })}</th>
                          <th>
                            {t(`${ns}.requestsShort`, { defaultValue: '请求' })}
                          </th>
                          <th>
                            {t(`${ns}.spendLabel`, { defaultValue: '花费' })}
                          </th>
                          <th>
                            {t(`${ns}.cacheHit`, { defaultValue: '缓存命中' })}
                          </th>
                          <th>Token</th>
                        </tr>
                      </thead>
                      <tbody>
                        {pending ? (
                          Array.from({ length: 5 }, (_, i) => (
                            <tr key={i}>
                              <td>
                                <PendingValue chars={16} />
                              </td>
                              {[0, 1, 2, 3].map((c) => (
                                <td key={c}>
                                  <PendingValue chars={5} />
                                </td>
                              ))}
                            </tr>
                          ))
                        ) : (data?.models || []).length ? (
                          (data?.models || []).slice(0, 5).map((m) => {
                            const hit = ratio(
                              m.cached_input_tokens,
                              m.prompt_tokens,
                            );
                            const sw = colorByModel.get(m.name);
                            return (
                              <tr key={`${m.id}-${m.name}`}>
                                <td className='ovw-mono ovw-table__name'>
                                  <span className='ovm-model-cell'>
                                    {sw ? (
                                      <i
                                        className='ovm-swatch'
                                        style={{ background: sw }}
                                        aria-hidden='true'
                                      />
                                    ) : null}
                                    <span>{m.name}</span>
                                  </span>
                                </td>
                                <td
                                  className='ovw-mono'
                                  title={integer.format(m.request_count)}
                                >
                                  {formatCount(m.request_count)}
                                </td>
                                <td
                                  className='ovw-mono ovw-table__strong'
                                  title={formatMicroUsd(m.amount_microusd)}
                                >
                                  {formatMicroUsdCompact(m.amount_microusd)}
                                </td>
                                <td className='ovw-mono'>
                                  {hit === null || hit === 0
                                    ? '—'
                                    : `${Math.round(hit * 100)}%`}
                                </td>
                                <td className='ovw-mono'>
                                  {formatCount(
                                    m.prompt_tokens + m.completion_tokens,
                                  )}
                                </td>
                              </tr>
                            );
                          })
                        ) : (
                          <tr data-empty>
                            <td className='ovw-table__empty' colSpan={5}>
                              {t(`${ns}.noTraffic`, {
                                defaultValue: '这段时间没有请求',
                              })}
                            </td>
                          </tr>
                        )}
                      </tbody>
                    </table>
                  )}
                </section>
                {canInspectUsage ? (
                  <section className='ov-panel ovw-sessions'>
                    <div className='ovc__head'>
                      <strong>
                        {t(`${ns}.agentSessions`, {
                          defaultValue: 'Agent 会话',
                        })}
                      </strong>
                      <Link
                        className='ovc__link'
                        to='/console/usage?tab=logs&view=sessions'
                      >
                        {t(`${ns}.view`, { defaultValue: '查看 ›' })}
                      </Link>
                    </div>
                    <dl className='ovw-sessions__grid'>
                      <div>
                        <dt>
                          {t(`${ns}.sessionCount`, { defaultValue: '会话数' })}
                        </dt>
                        <dd className='ovw-mono'>
                          <Metric pending={pending}>
                            {formatCount(sessions?.sessions ?? 0)}
                          </Metric>
                        </dd>
                      </div>
                      <div>
                        <dt>
                          {t(`${ns}.sessionMedianCost`, {
                            defaultValue: '每次会话中位花费',
                          })}
                        </dt>
                        <dd className='ovw-mono'>
                          <Metric pending={pending}>
                            {sessions?.median_amount_microusd == null
                              ? '—'
                              : formatMicroUsd(sessions.median_amount_microusd)}
                          </Metric>
                        </dd>
                      </div>
                      <div>
                        <dt>
                          {t(`${ns}.sessionMedianDuration`, {
                            defaultValue: '中位时长',
                          })}
                        </dt>
                        <dd className='ovw-mono'>
                          <Metric pending={pending}>
                            {sessions?.median_duration_seconds == null
                              ? '—'
                              : duration.hours > 0
                                ? t(`${ns}.durationHoursMinutes`, {
                                    defaultValue:
                                      '{{hours}} 小时 {{minutes}} 分钟',
                                    hours: duration.hours,
                                    minutes: duration.minutes,
                                  })
                                : t(`${ns}.durationMinutes`, {
                                    defaultValue: '{{count}} 分钟',
                                    count: duration.minutes,
                                  })}
                          </Metric>
                        </dd>
                      </div>
                      <div>
                        <dt>
                          {t(`${ns}.subagentPct`, {
                            defaultValue: 'Subagent 占比',
                          })}
                        </dt>
                        <dd className='ovw-mono'>
                          <Metric pending={pending}>
                            {sessions?.subagent_share == null
                              ? '—'
                              : `${Math.round(sessions.subagent_share * 100)}%`}
                          </Metric>
                        </dd>
                      </div>
                    </dl>
                  </section>
                ) : null}
              </div>
            </>
          )}
        </>
      )}
    </div>
  );
}
