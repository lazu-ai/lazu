import { useQuery } from '@tanstack/react-query';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router-dom';
import {
  bucketLabels,
  useOverviewQuery,
  type OverviewRange,
} from './overview-api';
import {
  comparisonLabel,
  Delta,
  Metric,
  OverviewHeader,
} from './overview-parts';
import {
  AgentBadge,
  agentName,
  isKnownAgent,
} from '../../../components/ui/agent-badge';
import { Button } from '../../../components/ui/button';
import { ComboChart } from '../../../components/ui/combo-chart';
import { ErrorState } from '../../../components/ui/error-state';
import {
  formatCount,
  formatMicroUsd,
  formatMicroUsdCompact,
  formatRatio,
  splitDuration,
} from '../../../components/ui/metric-format';
import { PendingBlock, PendingValue } from '../../../components/ui/pending';
import { Select } from '../../../components/ui/select';
import { API, isRoot } from '../../../helpers';
import {
  useChannelHealthQuery,
  type ChannelHealthStatus,
} from '../../../hooks/health/useChannelHealthQuery';
import { useModelInfoReviewsQuery } from '../../../hooks/models/useModelInfoQuery';
import { unwrap } from '../../../lib/api-error';
import './overview.css';

const ns = 'page.console.overview';
const SUCCESS_TARGET = 0.99;
const CHART_HEIGHT = 240;

type Props = {
  range: OverviewRange;
  onRange: (range: OverviewRange) => void;
  onExport: (format: 'csv' | 'xlsx') => void;
};

type PlatformSummary = {
  total_customers?: number;
  low_balance_active?: number;
};

type TimingDay = {
  day: string;
  samples: number;
  post_samples: number;
  gateway_pre_p95_ms: number | null;
  gateway_post_p95_ms: number | null;
};

type GatewayPerformanceResponse = {
  timezone: string;
  days: TimingDay[] | null;
};

type ChartTab = 'money' | 'sla' | 'growth';
type LedgerTab = 'sources' | 'models' | 'users' | 'topups';

type ActionItem = {
  key: string;
  tag: string;
  tone: 'bad' | 'warn' | 'neutral';
  text: string;
  actionLabel: string;
  to: string;
};

const STATUS_SEVERITY: Record<ChannelHealthStatus, number> = {
  outage: 3,
  degraded: 2,
  unknown: 1,
  operational: 0,
};

export default function PlatformOverview({ range, onRange, onExport }: Props) {
  const { t, i18n } = useTranslation();
  const navigate = useNavigate();
  const [chartTab, setChartTab] = useState<ChartTab>('money');
  const [ledgerTab, setLedgerTab] = useState<LedgerTab>('sources');

  const query = useOverviewQuery('platform', range);
  const data = query.data;
  const pending = query.isPending;

  const health = useChannelHealthQuery('7d');
  const root = isRoot();

  const summary = useQuery<PlatformSummary>({
    queryKey: ['organizations-summary'],
    queryFn: async () =>
      unwrap<PlatformSummary>(
        await API.get('/api/user/summary', { skipErrorHandler: true }),
      ),
    staleTime: 60_000,
  });

  const gatewayPerf = useQuery<GatewayPerformanceResponse>({
    queryKey: ['ops', 'gateway-performance'],
    queryFn: async () =>
      unwrap<GatewayPerformanceResponse>(
        await API.get('/api/ops/gateway-performance', {
          skipErrorHandler: true,
        }),
      ),
    staleTime: 60_000,
  });

  const reviews = useModelInfoReviewsQuery(root);
  const drafts = useAnnouncementDraftCount(root);

  const { labels, titles, partial } = useMemo(
    () => bucketLabels(data, i18n.language),
    [data, i18n.language],
  );
  const nowLabel = t(`${ns}.now`, { defaultValue: '现在' });
  const axisLabels = labels.map((label) =>
    label === 'now' ? nowLabel : label,
  );
  const compare = comparisonLabel(range, t);
  const bucketWord =
    data?.bucket === 'hour'
      ? t(`${ns}.bucket.hour`, { defaultValue: '按小时' })
      : data?.bucket === 'week'
        ? t(`${ns}.bucket.week`, { defaultValue: '按周' })
        : t(`${ns}.bucket.day`, { defaultValue: '按天' });

  const totals = data?.totals;
  const previous = data?.previous;
  const growth = data?.growth;
  const successRate = totals?.success_rate ?? null;
  const revenue = totals?.amount_microusd ?? 0;
  const cost = totals?.upstream_cost_microusd ?? 0;
  const margin = totals?.gross_margin_microusd ?? 0;
  const missingCost = Math.max(
    0,
    (totals?.request_count ?? 0) - (totals?.cost_sample_count ?? 0),
  );

  const latestGateway = useMemo(() => {
    const days = gatewayPerf.data?.days ?? [];
    for (let i = days.length - 1; i >= 0; i -= 1) {
      const d = days[i];
      if (d && (d.samples > 0 || d.post_samples > 0)) {
        const pre = d.gateway_pre_p95_ms;
        const post = d.gateway_post_p95_ms;
        const total =
          pre != null && post != null ? pre + post : pre != null ? pre : post;
        return { total, pre, post };
      }
    }
    return null;
  }, [gatewayPerf.data]);

  const sources = useMemo(() => {
    return [...(health.data?.providers ?? [])]
      .filter((p) => !p.disabled)
      .sort(
        (a, b) =>
          STATUS_SEVERITY[b.status] - STATUS_SEVERITY[a.status] ||
          b.request_count - a.request_count,
      );
  }, [health.data]);

  const series = data?.series || [];
  const rateSeries = series.map((b) =>
    b.outcome_count > 0
      ? (b.outcome_count - b.error_count) / b.outcome_count
      : null,
  );
  const rateValues = rateSeries.filter((v): v is number => v !== null);
  const rateFloor = rateValues.length
    ? Math.min(0.97, Math.floor((Math.min(...rateValues) - 0.004) * 100) / 100)
    : 0.97;

  const actions = useMemo<ActionItem[]>(() => {
    const list: ActionItem[] = [];
    const weakModels = (data?.models || []).filter(
      (m) =>
        m.request_count >= 20 &&
        m.request_count > 0 &&
        1 - (m.error_count || 0) / m.request_count < SUCCESS_TARGET,
    );
    if (weakModels.length) {
      const worst = weakModels.reduce((a, b) =>
        (a.error_count || 0) / a.request_count >
        (b.error_count || 0) / b.request_count
          ? a
          : b,
      );
      list.push({
        key: 'models',
        tag: 'SLA',
        tone: 'bad',
        text: `${worst.name} ${formatRatio(1 - (worst.error_count || 0) / worst.request_count)}`,
        actionLabel: t(`${ns}.action.inspect`, { defaultValue: '查看' }),
        to: '/console/health',
      });
    }

    const issues = health.data?.summary?.active_issues ?? 0;
    if (issues > 0) {
      list.push({
        key: 'channels',
        tag: t(`${ns}.tag.source`, { defaultValue: '来源' }),
        tone: 'warn',
        text: t(`${ns}.needs.channels`, {
          defaultValue: '{{count}} 个通道需要关注',
          count: issues,
        }),
        actionLabel: t(`${ns}.action.manage`, { defaultValue: '处理' }),
        to: '/console/model-ops/sources',
      });
    }

    if (missingCost > 0) {
      list.push({
        key: 'missing-cost',
        tag: t(`${ns}.tag.cost`, { defaultValue: '成本' }),
        tone: 'warn',
        text: t(`${ns}.action.missingCost`, {
          defaultValue: '{{count}} 笔缺成本',
          count: formatCount(missingCost),
        }),
        actionLabel: t(`${ns}.action.calibrate`, { defaultValue: '校准' }),
        to: '/console/model-ops/sources',
      });
    }

    const lowBalance = summary.data?.low_balance_active ?? 0;
    if (lowBalance > 0) {
      list.push({
        key: 'balance',
        tag: t(`${ns}.tag.customer`, { defaultValue: '客户' }),
        tone: 'warn',
        text: t(`${ns}.needs.lowBalance`, {
          defaultValue: '{{count}} 个低余额用户仍在消费',
          count: lowBalance,
        }),
        actionLabel: t(`${ns}.action.inspect`, { defaultValue: '查看' }),
        to: '/console/organizations?filter=low_balance_active',
      });
    }

    const lowMarginUsers = (data?.users || []).filter(
      (u) =>
        u.amount_microusd > 0 &&
        (u.gross_margin_microusd || 0) / u.amount_microusd < 0.2,
    );
    if (lowMarginUsers.length > 0) {
      const worstUser = lowMarginUsers[0];
      const ratio = (
        ((worstUser.gross_margin_microusd || 0) / worstUser.amount_microusd) *
        100
      ).toFixed(1);
      list.push({
        key: 'low-margin',
        tag: t(`${ns}.tag.margin`, { defaultValue: '毛利' }),
        tone: 'warn',
        text:
          lowMarginUsers.length === 1
            ? `${worstUser.name} ${ratio}%`
            : t(`${ns}.action.lowMarginMulti`, {
                defaultValue: '{{count}} 户毛利 < 20%（{{name}} {{ratio}}%）',
                count: lowMarginUsers.length,
                name: worstUser.name,
                ratio,
              }),
        actionLabel: t(`${ns}.action.inspect`, { defaultValue: '查看' }),
        to: '/console/organizations',
      });
    }

    const pendingReviews = reviews.data?.pending_count ?? 0;
    if (root && pendingReviews > 0) {
      list.push({
        key: 'sync',
        tag: t(`${ns}.tag.sync`, { defaultValue: '同步' }),
        tone: 'neutral',
        text: t(`${ns}.action.pendingSync`, {
          defaultValue: 'models.dev {{count}} 条待确认',
          count: pendingReviews,
        }),
        actionLabel: t(`${ns}.action.confirm`, { defaultValue: '确认' }),
        to: '/console/model-ops',
      });
    }

    const draftCount = drafts.data ?? 0;
    if (root && draftCount > 0) {
      list.push({
        key: 'drafts',
        tag: t(`${ns}.tag.notice`, { defaultValue: '公告' }),
        tone: 'neutral',
        text: t(`${ns}.needs.drafts`, {
          defaultValue: '{{count}} 条公告待发布',
          count: draftCount,
        }),
        actionLabel: t(`${ns}.action.publish`, { defaultValue: '发布' }),
        to: '/console/ops/notices',
      });
    }

    return list;
  }, [
    data?.models,
    data?.users,
    drafts.data,
    health.data?.summary?.active_issues,
    missingCost,
    reviews.data?.pending_count,
    root,
    summary.data?.low_balance_active,
    t,
  ]);

  const newUsers = growth?.new_users ?? 0;
  const activated = growth?.activated ?? 0;
  const paid = growth?.paid ?? 0;
  const net =
    newUsers + (growth?.returned_users ?? 0) - (growth?.churned_users ?? 0);
  const pct = (part: number) =>
    newUsers > 0 ? `${Math.round((part / newUsers) * 100)}%` : '';

  const clients = data?.clients || [];
  const clientTotal = clients.reduce((sum, c) => sum + c.request_count, 0);

  if (query.isError && !data) {
    return (
      <div className='ov-page'>
        <OverviewHeader
          title={t(`${ns}.platformTitle`, { defaultValue: '平台总览' })}
          range={range}
          onRange={onRange}
          onExport={onExport}
        />
        <ErrorState
          title={t(`${ns}.error.title`, { defaultValue: '平台总览加载失败' })}
          error={query.error}
          action={
            <Button
              size='sm'
              variant='secondary'
              onClick={() => void query.refetch()}
            >
              {t('common.retry', { defaultValue: '重试' })}
            </Button>
          }
        />
      </div>
    );
  }

  return (
    <div className='ov-page ov-v2'>
      <OverviewHeader
        title={t(`${ns}.platformTitle`, { defaultValue: '平台总览' })}
        range={range}
        onRange={onRange}
        onExport={onExport}
      >
        <Button
          size='sm'
          variant='primary'
          onClick={() => navigate('/console/model-ops/sources')}
        >
          {t(`${ns}.sourcesCta`, { defaultValue: '来源应急' })}
        </Button>
      </OverviewHeader>

      <section
        className='ov-v2-groups3'
        aria-label={t(`${ns}.metrics`, { defaultValue: '关键指标' })}
      >
        <div className='ov-panel ov-v2-card'>
          <div className='ov-v2-card__hd'>
            <span>
              {t(`${ns}.group.service`, { defaultValue: '服务质量' })}
            </span>
            <span className='lz-mono'>
              <Metric pending={pending} chars={8}>
                {formatCount(totals?.request_count)}{' '}
                {t(`${ns}.legend.requests`, { defaultValue: '请求' })}
              </Metric>
            </span>
          </div>
          <div className='ov-v2-cells3'>
            <div className='ov-v2-cell'>
              <span className='ov-v2-k'>
                {t(`${ns}.successRate`, { defaultValue: '成功率' })}
              </span>
              <strong
                className='ov-v2-v lz-mono'
                data-alert={
                  successRate !== null && successRate < SUCCESS_TARGET
                    ? ''
                    : undefined
                }
              >
                <Metric pending={pending} chars={6}>
                  {formatRatio(successRate)}
                </Metric>
              </strong>
              <span className='ov-v2-s'>
                <Metric pending={pending} chars={8}>
                  {t(`${ns}.legend.failures`, { defaultValue: '失败' })}{' '}
                  {formatCount(totals?.error_count)}
                </Metric>
              </span>
            </div>
            <div className='ov-v2-cell'>
              <span className='ov-v2-k'>
                {t(`${ns}.p95ttft`, { defaultValue: 'P95 首字' })}
              </span>
              <strong className='ov-v2-v lz-mono'>
                <Metric pending={pending} chars={5}>
                  {totals?.p95_ttft_ms
                    ? `${(totals.p95_ttft_ms / 1000).toFixed(2)}s`
                    : '—'}
                </Metric>
              </strong>
              <span className='ov-v2-s'>
                {t(`${ns}.streamShort`, { defaultValue: '流式' })}
              </span>
            </div>
            <div className='ov-v2-cell'>
              <span className='ov-v2-k'>
                {t(`${ns}.gatewayLatency`, { defaultValue: '网关耗时' })}
              </span>
              <strong className='ov-v2-v lz-mono'>
                <Metric pending={gatewayPerf.isPending} chars={5}>
                  {latestGateway?.total != null
                    ? `${Math.round(latestGateway.total)}ms`
                    : '—'}
                </Metric>
              </strong>
              <span className='ov-v2-s lz-mono'>
                {latestGateway?.pre != null || latestGateway?.post != null
                  ? `${latestGateway.pre != null ? Math.round(latestGateway.pre) : '—'} / ${latestGateway.post != null ? Math.round(latestGateway.post) : '—'}ms`
                  : 'P95'}
              </span>
            </div>
          </div>
        </div>

        <div className='ov-panel ov-v2-card'>
          <div className='ov-v2-card__hd'>
            <span>
              {t(`${ns}.group.revenueMargin`, { defaultValue: '收入与毛利' })}
            </span>
            <span className='lz-mono'>
              <Metric pending={pending} chars={9}>
                {t(`${ns}.costShort`, { defaultValue: '成本' })}{' '}
                {formatMicroUsdCompact(cost)}
              </Metric>
            </span>
          </div>
          <div className='ov-v2-cells2'>
            <div className='ov-v2-cell'>
              <span className='ov-v2-k'>
                {t(`${ns}.revenue`, { defaultValue: '收入' })}
              </span>
              <strong className='ov-v2-v lz-mono'>
                <Metric pending={pending} chars={8}>
                  {formatMicroUsd(revenue)}
                </Metric>
              </strong>
              {pending ? (
                <PendingValue chars={10} />
              ) : (
                <Delta
                  current={revenue}
                  previous={previous?.amount_microusd ?? 0}
                  label={compare}
                />
              )}
            </div>
            <div className='ov-v2-cell'>
              <span className='ov-v2-k'>
                {t(`${ns}.margin`, { defaultValue: '毛利' })}
              </span>
              <strong className='ov-v2-v lz-mono'>
                <Metric pending={pending} chars={8}>
                  {formatMicroUsd(margin)}
                </Metric>
              </strong>
              <span className='ov-v2-s lz-mono'>
                <Metric pending={pending} chars={6}>
                  {revenue > 0
                    ? `${((margin / revenue) * 100).toFixed(1)}%`
                    : '—'}
                </Metric>
              </span>
            </div>
          </div>
        </div>

        <div className='ov-panel ov-v2-card'>
          <div className='ov-v2-card__hd'>
            <span>{t(`${ns}.group.growth`, { defaultValue: '用户增长' })}</span>
            <span className='lz-mono'>
              <Metric pending={pending} chars={8}>
                {t(`${ns}.totalCustomers`, {
                  defaultValue: '共 {{count}} 个用户',
                  count: formatCount(growth?.total_customers),
                })}
              </Metric>
            </span>
          </div>
          <div className='ov-v2-cells3'>
            <div className='ov-v2-cell'>
              <span className='ov-v2-k'>
                {t(`${ns}.newUsers`, { defaultValue: '新注册' })}
              </span>
              <strong className='ov-v2-v lz-mono'>
                <Metric pending={pending} chars={4}>
                  {formatCount(newUsers)}
                </Metric>
              </strong>
              <span className='ov-v2-s'>
                {pct(paid)
                  ? `${t(`${ns}.firstTopupShort`, { defaultValue: '首充' })} ${pct(paid)}`
                  : '—'}
              </span>
            </div>
            <div className='ov-v2-cell'>
              <span className='ov-v2-k'>
                {t(`${ns}.activeUsers`, { defaultValue: '活跃用户' })}
              </span>
              <strong className='ov-v2-v lz-mono'>
                <Metric pending={pending} chars={4}>
                  {formatCount(growth?.active_users)}
                </Metric>
              </strong>
              <span className='ov-v2-s'>
                {growth?.churn_applicable
                  ? `${t(`${ns}.net`, { defaultValue: '净增' })} ${net >= 0 ? '+' : ''}${net}`
                  : '—'}
              </span>
            </div>
            <div className='ov-v2-cell'>
              <span className='ov-v2-k'>
                {t(`${ns}.churned`, { defaultValue: '流失' })}
              </span>
              <strong className='ov-v2-v lz-mono'>
                <Metric pending={pending} chars={3}>
                  {growth?.churn_applicable
                    ? formatCount(growth.churned_users)
                    : '—'}
                </Metric>
              </strong>
              <span className='ov-v2-s'>
                {t(`${ns}.returned`, { defaultValue: '回流' })}{' '}
                {formatCount(growth?.returned_users)}
              </span>
            </div>
          </div>
        </div>
      </section>

      <div className='ov-v2-mid'>
        <section className='ov-panel ov-v2-card'>
          <div className='ov-v2-toolbar'>
            <div
              className='ov-v2-seg'
              role='tablist'
              aria-label={t(`${ns}.chart.switch`, { defaultValue: '趋势图' })}
            >
              <button
                data-owns-chrome
                type='button'
                role='tab'
                aria-selected={chartTab === 'money'}
                className='ov-v2-seg__btn'
                onClick={() => setChartTab('money')}
              >
                {t(`${ns}.chart.money`, { defaultValue: '收入、成本与毛利' })}
              </button>
              <button
                data-owns-chrome
                type='button'
                role='tab'
                aria-selected={chartTab === 'sla'}
                className='ov-v2-seg__btn'
                onClick={() => setChartTab('sla')}
              >
                {t(`${ns}.chart.success`, { defaultValue: '成功率' })}
              </button>
              <button
                data-owns-chrome
                type='button'
                role='tab'
                aria-selected={chartTab === 'growth'}
                className='ov-v2-seg__btn'
                onClick={() => setChartTab('growth')}
              >
                {t(`${ns}.chart.growth`, { defaultValue: '用户增长' })}
              </button>
            </div>
            <span className='ov-v2-meta lz-mono'>
              {chartTab === 'money'
                ? `${bucketWord} · USD`
                : chartTab === 'sla'
                  ? `${bucketWord} · 99.0%`
                  : `${bucketWord} · ${t(`${ns}.people`, { defaultValue: '人' })}`}
            </span>
          </div>

          {pending ? (
            <PendingBlock height={CHART_HEIGHT} />
          ) : chartTab === 'money' ? (
            <ComboChart
              ariaLabel={t(`${ns}.chart.money`, {
                defaultValue: '收入、成本与毛利',
              })}
              labels={axisLabels}
              titles={titles}
              partial={partial}
              height={CHART_HEIGHT}
              bars={[
                {
                  key: 'req',
                  label: t(`${ns}.legend.requests`, { defaultValue: '请求' }),
                  values: series.map((b) => b.request_count),
                  tone: 'pale',
                },
              ]}
              lines={[
                {
                  key: 'rev',
                  label: t(`${ns}.revenue`, { defaultValue: '收入' }),
                  values: series.map((b) => b.amount_microusd),
                  tone: 'ink',
                  area: true,
                },
                {
                  key: 'cost',
                  label: t(`${ns}.cost`, { defaultValue: '上游成本' }),
                  values: series.map((b) => b.upstream_cost_microusd ?? 0),
                  tone: 'grey',
                  dashed: true,
                },
              ]}
              left={{ format: (v) => formatCount(v) }}
              right={{ format: (v) => formatMicroUsdCompact(v) }}
              tooltip={(i) => {
                const b = series[i];
                const rev = b?.amount_microusd ?? 0;
                const m = b?.gross_margin_microusd ?? 0;
                return [
                  {
                    label: t(`${ns}.revenue`, { defaultValue: '收入' }),
                    value: formatMicroUsd(rev),
                    tone: 'ink',
                  },
                  {
                    label: t(`${ns}.cost`, { defaultValue: '上游成本' }),
                    value: formatMicroUsd(b?.upstream_cost_microusd ?? 0),
                    tone: 'grey',
                  },
                  {
                    label: t(`${ns}.margin`, { defaultValue: '毛利' }),
                    value: `${formatMicroUsd(m)} · ${rev > 0 ? ((m / rev) * 100).toFixed(1) : '0'}%`,
                    tone: 'ink',
                  },
                  {
                    label: t(`${ns}.legend.requests`, { defaultValue: '请求' }),
                    value: formatCount(b?.request_count),
                    tone: 'pale',
                  },
                ];
              }}
            />
          ) : chartTab === 'sla' ? (
            <ComboChart
              ariaLabel={t(`${ns}.chart.success`, { defaultValue: '成功率' })}
              labels={axisLabels}
              titles={titles}
              partial={partial}
              height={CHART_HEIGHT}
              bars={[
                {
                  key: 'req',
                  label: t(`${ns}.legend.requests`, { defaultValue: '请求' }),
                  values: series.map((b) => b.request_count),
                  tone: 'pale',
                },
              ]}
              lines={[
                {
                  key: 'rate',
                  label: t(`${ns}.successRate`, { defaultValue: '成功率' }),
                  values: rateSeries,
                  tone: 'ink',
                },
              ]}
              left={{ format: (v) => formatCount(v) }}
              right={{
                format: (v) => `${(v * 100).toFixed(1)}%`,
                min: rateFloor,
                max: 1,
              }}
              threshold={{
                value: SUCCESS_TARGET,
                label: t(`${ns}.target`, { defaultValue: '99% 目标' }),
              }}
              alertPoints={rateSeries.map(
                (v) => v !== null && v < SUCCESS_TARGET,
              )}
              extraLegend={[
                {
                  label: t(`${ns}.target`, { defaultValue: '99% 目标' }),
                  tone: 'danger',
                  kind: 'dash',
                },
              ]}
              tooltip={(i) => {
                const b = series[i];
                const rate = rateSeries[i];
                return [
                  {
                    label: t(`${ns}.successRate`, { defaultValue: '成功率' }),
                    value: formatRatio(rate),
                    tone: 'ink',
                    alert: rate !== null && rate < SUCCESS_TARGET,
                  },
                  {
                    label: t(`${ns}.legend.requests`, { defaultValue: '请求' }),
                    value: formatCount(b?.request_count),
                    tone: 'pale',
                  },
                  {
                    label: t(`${ns}.legend.failures`, { defaultValue: '失败' }),
                    value: formatCount(b?.error_count),
                    tone: 'danger',
                  },
                ];
              }}
            />
          ) : (
            <ComboChart
              ariaLabel={t(`${ns}.chart.growth`, { defaultValue: '用户增长' })}
              labels={axisLabels}
              titles={titles}
              partial={partial}
              height={CHART_HEIGHT}
              bars={[
                {
                  key: 'new',
                  label: t(`${ns}.newUsers`, { defaultValue: '新注册' }),
                  values: series.map((b) => b.new_users ?? 0),
                  tone: 'ink',
                },
              ]}
              lines={[
                {
                  key: 'active',
                  label: t(`${ns}.activeUsers`, { defaultValue: '活跃用户' }),
                  values: series.map((b) => b.active_users ?? 0),
                  tone: 'grey',
                },
              ]}
              left={{ format: (v) => formatCount(v) }}
              right={{ format: (v) => formatCount(v) }}
              tooltip={(i) => {
                const b = series[i];
                return [
                  {
                    label: t(`${ns}.newUsers`, { defaultValue: '新注册' }),
                    value: formatCount(b?.new_users ?? 0),
                    tone: 'ink',
                  },
                  {
                    label: t(`${ns}.returned`, { defaultValue: '回流' }),
                    value: formatCount(b?.returned_users ?? 0),
                    tone: 'grey',
                  },
                  {
                    label: t(`${ns}.churned`, { defaultValue: '流失' }),
                    value:
                      b?.churned_users === undefined
                        ? '—'
                        : formatCount(b.churned_users),
                    tone: 'danger',
                  },
                  {
                    label: t(`${ns}.activeUsers`, { defaultValue: '活跃用户' }),
                    value: formatCount(b?.active_users ?? 0),
                    tone: 'grey',
                  },
                ];
              }}
            />
          )}
        </section>

        <section
          className='ov-panel ov-v2-card ov-v2-queue'
          aria-label={t(`${ns}.needs`, { defaultValue: '待处理' })}
        >
          <div className='ov-v2-card__title-row'>
            <strong>{t(`${ns}.needs`, { defaultValue: '待处理' })}</strong>
            <span className='ov-v2-meta lz-mono'>{actions.length}</span>
          </div>
          {pending ? (
            <PendingBlock height={180} />
          ) : actions.length === 0 ? (
            <div className='ov-v2-queue__empty'>
              <span className='ov-v2-dot' data-tone='ok' aria-hidden='true' />
              <span>
                {t(`${ns}.queueEmpty`, { defaultValue: '暂无待处理事项' })}
              </span>
            </div>
          ) : (
            <div className='ov-v2-queue__list'>
              {actions.map((item) => (
                <div key={item.key} className='ov-v2-queue__row'>
                  <div className='ov-v2-queue__main'>
                    <span className='ov-v2-tag lz-mono' data-tone={item.tone}>
                      {item.tag}
                    </span>
                    <span className='ov-v2-queue__text'>{item.text}</span>
                  </div>
                  <Link
                    to={item.to}
                    className='ov-v2-queue__btn'
                    data-tone={item.tone === 'bad' ? 'bad' : undefined}
                  >
                    {item.actionLabel}
                  </Link>
                </div>
              ))}
            </div>
          )}
        </section>
      </div>

      <div className='ov-v2-pair'>
        <section className='ov-panel ov-v2-card'>
          <div className='ov-v2-card__title-row'>
            <strong>{t(`${ns}.funnel`, { defaultValue: '新用户漏斗' })}</strong>
            <span className='ov-v2-meta lz-mono'>
              {pending ? (
                <PendingValue chars={4} />
              ) : (
                `${formatCount(newUsers)} ${t(`${ns}.people`, { defaultValue: '人' })}`
              )}
            </span>
          </div>
          <div className='ov-v2-funnel'>
            {[
              {
                key: 'reg',
                label: t(`${ns}.funnel.registered`, { defaultValue: '注册' }),
                value: newUsers,
                ratio: '',
                opacity: 0.24,
              },
              {
                key: 'act',
                label: t(`${ns}.funnel.firstRequest`, {
                  defaultValue: '首次请求',
                }),
                value: activated,
                ratio: pct(activated),
                opacity: 0.52,
              },
              {
                key: 'paid',
                label: t(`${ns}.funnel.firstTopup`, {
                  defaultValue: '首次充值',
                }),
                value: paid,
                ratio: pct(paid),
                opacity: 1,
              },
            ].map((step) => (
              <div key={step.key} className='ov-v2-funnel__step'>
                <div className='ov-v2-funnel__head'>
                  <span>{step.label}</span>
                  <span className='lz-mono'>
                    <strong>
                      {pending ? (
                        <PendingValue chars={3} />
                      ) : (
                        formatCount(step.value)
                      )}
                    </strong>
                    {step.ratio ? (
                      <span className='ov-v2-meta'> · {step.ratio}</span>
                    ) : null}
                  </span>
                </div>
                <div className='ov-v2-funnel__track'>
                  <div
                    className='ov-v2-funnel__fill'
                    style={{
                      width: `${newUsers > 0 ? (step.value / newUsers) * 100 : 0}%`,
                      opacity: step.opacity,
                    }}
                  />
                </div>
              </div>
            ))}
          </div>
          <SignupSources
            sources={growth?.sources}
            campaigns={growth?.campaigns}
            landingPages={growth?.landing_pages}
            pending={pending}
          />
        </section>

        <section className='ov-panel ov-v2-card'>
          <div className='ov-v2-card__title-row ov-v2-card__title-row--wrap'>
            <strong>{t(`${ns}.clients`, { defaultValue: '客户端' })}</strong>
            <span className='ov-v2-meta lz-mono'>
              {pending ? (
                <PendingValue chars={18} />
              ) : (
                [
                  `${t(`${ns}.sessions`, { defaultValue: '会话' })} ${formatCount(data?.sessions?.sessions)}`,
                  formatMicroUsd(data?.sessions?.median_amount_microusd),
                  data?.sessions?.median_duration_seconds != null
                    ? formatSessionDuration(
                        data.sessions.median_duration_seconds,
                        t,
                      )
                    : '—',
                  `Sub ${formatRatio(data?.sessions?.subagent_share, 0)}`,
                ].join(' · ')
              )}
            </span>
          </div>
          {!pending && clients.length === 0 ? (
            <p className='ov-empty-line'>
              {t(`${ns}.noTraffic`, { defaultValue: '这段时间没有请求' })}
            </p>
          ) : (
            <div className='ov-v2-table-wrap'>
              <table className='ov-v2-table'>
                <thead>
                  <tr>
                    <th>{t(`${ns}.client`, { defaultValue: '客户端' })}</th>
                    <th className='ov-v2-num'>
                      {t(`${ns}.users`, { defaultValue: '用户' })}
                    </th>
                    <th className='ov-v2-num'>
                      {t(`${ns}.tokens`, { defaultValue: 'Token' })}
                    </th>
                    <th className='ov-v2-num'>
                      {t(`${ns}.spend`, { defaultValue: '花费' })}
                    </th>
                    <th className='ov-v2-num'>
                      {t(`${ns}.requestShare`, { defaultValue: '占比' })}
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {pending
                    ? Array.from({ length: 4 }, (_, i) => (
                        <tr key={i}>
                          <td>
                            <PendingValue chars={10} />
                          </td>
                          <td className='ov-v2-num'>
                            <PendingValue chars={3} />
                          </td>
                          <td className='ov-v2-num'>
                            <PendingValue chars={5} />
                          </td>
                          <td className='ov-v2-num'>
                            <PendingValue chars={5} />
                          </td>
                          <td className='ov-v2-num'>
                            <PendingValue chars={4} />
                          </td>
                        </tr>
                      ))
                    : clients.slice(0, 6).map((client) => {
                        const known = isKnownAgent(client.client);
                        const share =
                          clientTotal > 0
                            ? client.request_count / clientTotal
                            : 0;
                        const name =
                          client.client === 'unknown'
                            ? t(`${ns}.unknownClient`, {
                                defaultValue: '通用 SDK',
                              })
                            : agentName(client.client);
                        return (
                          <tr key={client.client}>
                            <td>
                              <span className='ov-v2-client-name'>
                                <AgentBadge
                                  client={
                                    client.client === 'unknown'
                                      ? ''
                                      : client.client
                                  }
                                  ungrouped={!known}
                                />
                                <span
                                  className={
                                    known ? 'ov-v2-strong' : 'ov-v2-muted'
                                  }
                                >
                                  {name}
                                </span>
                              </span>
                            </td>
                            <td className='ov-v2-num lz-mono'>
                              {formatCount(client.users)}
                            </td>
                            <td className='ov-v2-num lz-mono'>
                              {formatCount(client.tokens)}
                            </td>
                            <td className='ov-v2-num lz-mono'>
                              {formatMicroUsdCompact(client.amount_microusd)}
                            </td>
                            <td className='ov-v2-num lz-mono'>
                              {Math.round(share * 100)}%
                            </td>
                          </tr>
                        );
                      })}
                </tbody>
              </table>
            </div>
          )}
        </section>
      </div>

      <section className='ov-panel ov-v2-card'>
        <div className='ov-v2-tabs-head'>
          <div className='ov-v2-tabs' role='tablist'>
            <button
              data-owns-chrome
              type='button'
              role='tab'
              aria-selected={ledgerTab === 'sources'}
              className='ov-v2-tab'
              onClick={() => setLedgerTab('sources')}
            >
              {t(`${ns}.tab.sources`, { defaultValue: '来源健康' })}
            </button>
            <button
              data-owns-chrome
              type='button'
              role='tab'
              aria-selected={ledgerTab === 'models'}
              className='ov-v2-tab'
              onClick={() => setLedgerTab('models')}
            >
              {t(`${ns}.modelSuccess`, { defaultValue: '模型成功率' })}
            </button>
            <button
              data-owns-chrome
              type='button'
              role='tab'
              aria-selected={ledgerTab === 'users'}
              className='ov-v2-tab'
              onClick={() => setLedgerTab('users')}
            >
              {t(`${ns}.userMargin`, { defaultValue: '用户毛利' })}
            </button>
            <button
              data-owns-chrome
              type='button'
              role='tab'
              aria-selected={ledgerTab === 'topups'}
              className='ov-v2-tab'
              onClick={() => setLedgerTab('topups')}
            >
              {t(`${ns}.topups`, { defaultValue: '充值到账' })}
              {data?.topups
                ? ` (${formatMicroUsdCompact(data.topups.amount_microusd)})`
                : ''}
            </button>
          </div>
          <Link
            className='ov-link'
            to={
              ledgerTab === 'sources'
                ? '/console/model-ops/sources'
                : ledgerTab === 'models'
                  ? '/console/health'
                  : '/console/organizations'
            }
          >
            {ledgerTab === 'sources'
              ? t(`${ns}.manageSources`, { defaultValue: '来源管理 →' })
              : ledgerTab === 'models'
                ? t(`${ns}.channelHealth`, { defaultValue: '模型状态 →' })
                : t(`${ns}.allUsers`, { defaultValue: '全部用户 →' })}
          </Link>
        </div>

        <div className='ov-v2-table-wrap'>
          {ledgerTab === 'sources' ? (
            !health.isPending && sources.length === 0 ? (
              <p className='ov-empty-line'>
                {t(`${ns}.noSources`, { defaultValue: '暂无启用的来源' })}
              </p>
            ) : (
              <table className='ov-v2-table'>
                <thead>
                  <tr>
                    <th>{t(`${ns}.source`, { defaultValue: '来源' })}</th>
                    <th className='ov-v2-num'>
                      {t(`${ns}.legend.requests`, { defaultValue: '请求' })}
                    </th>
                    <th className='ov-v2-num'>
                      {t(`${ns}.successRate`, { defaultValue: '成功率' })}
                    </th>
                    <th className='ov-v2-num'>
                      {t(`${ns}.status`, { defaultValue: '状态' })}
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {health.isPending
                    ? Array.from({ length: 4 }, (_, i) => (
                        <tr key={i}>
                          <td>
                            <PendingValue chars={14} />
                          </td>
                          <td className='ov-v2-num'>
                            <PendingValue chars={5} />
                          </td>
                          <td className='ov-v2-num'>
                            <PendingValue chars={5} />
                          </td>
                          <td className='ov-v2-num'>
                            <PendingValue chars={5} />
                          </td>
                        </tr>
                      ))
                    : sources.slice(0, 8).map((src) => {
                        const tone =
                          src.status === 'outage'
                            ? 'bad'
                            : src.status === 'degraded'
                              ? 'warn'
                              : src.status === 'operational'
                                ? 'ok'
                                : 'muted';
                        const statusLabel =
                          src.status === 'outage'
                            ? t(`${ns}.statusOutage`, { defaultValue: '故障' })
                            : src.status === 'degraded'
                              ? t(`${ns}.statusDegraded`, {
                                  defaultValue: '波动',
                                })
                              : src.status === 'operational'
                                ? t(`${ns}.statusOk`, { defaultValue: '正常' })
                                : '—';
                        return (
                          <tr key={src.channel_id}>
                            <td className='ov-v2-strong'>
                              {src.channel_name || `#${src.channel_id}`}
                            </td>
                            <td className='ov-v2-num lz-mono'>
                              {formatCount(src.request_count)}
                            </td>
                            <td className='ov-v2-num lz-mono'>
                              {src.success_rate != null
                                ? formatRatio(src.success_rate)
                                : '—'}
                            </td>
                            <td className='ov-v2-num'>
                              <span className='ov-v2-status'>
                                <span
                                  className='ov-v2-dot'
                                  data-tone={tone}
                                  aria-hidden='true'
                                />
                                <span>{statusLabel}</span>
                              </span>
                            </td>
                          </tr>
                        );
                      })}
                </tbody>
              </table>
            )
          ) : ledgerTab === 'models' ? (
            !pending &&
            (data?.models || []).filter((m) => m.request_count > 0).length ===
              0 ? (
              <p className='ov-empty-line'>
                {t(`${ns}.noTraffic`, { defaultValue: '这段时间没有请求' })}
              </p>
            ) : (
              <table className='ov-v2-table'>
                <thead>
                  <tr>
                    <th>{t(`${ns}.model`, { defaultValue: '模型' })}</th>
                    <th className='ov-v2-num'>
                      {t(`${ns}.legend.requests`, { defaultValue: '请求' })}
                    </th>
                    <th className='ov-v2-num'>
                      {t(`${ns}.revenue`, { defaultValue: '收入' })}
                    </th>
                    <th className='ov-v2-num'>
                      {t(`${ns}.successRate`, { defaultValue: '成功率' })}
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {[...(data?.models || [])]
                    .filter((m) => m.request_count > 0)
                    .sort(
                      (a, b) =>
                        (b.error_count || 0) / b.request_count -
                        (a.error_count || 0) / a.request_count,
                    )
                    .slice(0, 8)
                    .map((m) => {
                      const rate = 1 - (m.error_count || 0) / m.request_count;
                      return (
                        <tr key={m.name}>
                          <td className='ov-v2-strong lz-mono'>{m.name}</td>
                          <td className='ov-v2-num lz-mono'>
                            {formatCount(m.request_count)}
                          </td>
                          <td className='ov-v2-num lz-mono'>
                            {formatMicroUsdCompact(m.amount_microusd)}
                          </td>
                          <td
                            className='ov-v2-num lz-mono'
                            data-tone={
                              rate < SUCCESS_TARGET ? 'alert' : undefined
                            }
                          >
                            {formatRatio(rate)}
                          </td>
                        </tr>
                      );
                    })}
                </tbody>
              </table>
            )
          ) : ledgerTab === 'users' ? (
            !pending && (data?.users || []).length === 0 ? (
              <p className='ov-empty-line'>
                {t(`${ns}.noTraffic`, { defaultValue: '这段时间没有请求' })}
              </p>
            ) : (
              <table className='ov-v2-table'>
                <thead>
                  <tr>
                    <th>{t(`${ns}.user`, { defaultValue: '用户' })}</th>
                    <th className='ov-v2-num'>
                      {t(`${ns}.revenue`, { defaultValue: '收入' })}
                    </th>
                    <th className='ov-v2-num'>
                      {t(`${ns}.margin`, { defaultValue: '毛利' })}
                    </th>
                    <th className='ov-v2-num'>
                      {t(`${ns}.marginRate`, { defaultValue: '毛利率' })}
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {(data?.users || []).slice(0, 8).map((u) => {
                    const ratio =
                      u.amount_microusd > 0
                        ? (u.gross_margin_microusd || 0) / u.amount_microusd
                        : null;
                    return (
                      <tr key={`${u.id}-${u.name}`}>
                        <td className='ov-v2-strong'>
                          <Link
                            className='ov-list__link'
                            to={`/console/usage?${new URLSearchParams({
                              scope: 'platform',
                              owner: u.name || '',
                              ...(u.id ? { user_id: String(u.id) } : {}),
                            })}`}
                          >
                            {u.name}
                          </Link>
                        </td>
                        <td className='ov-v2-num lz-mono'>
                          {formatMicroUsd(u.amount_microusd)}
                        </td>
                        <td className='ov-v2-num lz-mono'>
                          {formatMicroUsd(u.gross_margin_microusd ?? 0)}
                        </td>
                        <td
                          className='ov-v2-num lz-mono'
                          data-tone={
                            ratio !== null && ratio < 0.2 ? 'warn' : undefined
                          }
                        >
                          {ratio === null
                            ? '—'
                            : `${(ratio * 100).toFixed(1)}%`}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            )
          ) : !pending && (data?.topups?.recent || []).length === 0 ? (
            <p className='ov-empty-line'>
              {t(`${ns}.topupsEmpty`, {
                defaultValue: '这段时间没有到账的充值',
              })}
            </p>
          ) : (
            <table className='ov-v2-table'>
              <thead>
                <tr>
                  <th>{t(`${ns}.user`, { defaultValue: '用户' })}</th>
                  <th className='ov-v2-num'>
                    {t(`${ns}.amount`, { defaultValue: '金额' })}
                  </th>
                  <th className='ov-v2-num'>
                    {t(`${ns}.time`, { defaultValue: '时间' })}
                  </th>
                </tr>
              </thead>
              <tbody>
                {(data?.topups?.recent || []).map((topup, i) => (
                  <tr key={`${topup.username}-${topup.completed_at}-${i}`}>
                    <td className='ov-v2-strong'>{topup.username || '—'}</td>
                    <td className='ov-v2-num lz-mono'>
                      {formatMicroUsd(topup.amount_microusd)}
                    </td>
                    <td className='ov-v2-num ov-v2-muted'>
                      {relativeTime(topup.completed_at, i18n.language)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      </section>
    </div>
  );
}

type SignupBreakdown = Array<{
  source: string;
  users: number;
  activated: number;
  paid: number;
}>;

function SignupSources({
  sources,
  campaigns,
  landingPages,
  pending,
}: {
  sources?: SignupBreakdown;
  campaigns?: SignupBreakdown;
  landingPages?: SignupBreakdown;
  pending: boolean;
}) {
  const { t } = useTranslation();
  const [dimension, setDimension] = useState('source');
  const rows =
    dimension === 'campaign'
      ? campaigns
      : dimension === 'landing'
        ? landingPages
        : sources;
  if (pending) return <PendingBlock height={52} />;
  if (!sources || !sources.length) {
    return (
      <div className='ov-v2-sources__empty'>
        {t(`${ns}.sourcesEmptyShort`, { defaultValue: '暂无来源记录' })}
      </div>
    );
  }
  return (
    <div className='ov-v2-sources'>
      <div className='ov-v2-sources__head'>
        <span className='ov-v2-k'>
          {t(`${ns}.sources`, { defaultValue: '注册来源' })}
        </span>
        <Select
          size='sm'
          aria-label={t(`${ns}.attributionDimension`, {
            defaultValue: '归因维度',
          })}
          value={dimension}
          onValueChange={setDimension}
          options={[
            {
              value: 'source',
              label: t(`${ns}.sources`, { defaultValue: '注册来源' }),
            },
            {
              value: 'campaign',
              label: t(`${ns}.campaigns`, { defaultValue: '推广活动' }),
            },
            {
              value: 'landing',
              label: t(`${ns}.landingPages`, { defaultValue: '首次落地页' }),
            },
          ]}
        />
      </div>
      {(rows ?? []).slice(0, 4).map((s) => (
        <div key={s.source} className='ov-v2-sources__row'>
          <span className='lz-mono'>
            {s.source ||
              (dimension === 'source'
                ? t(`${ns}.sourceDirect`, { defaultValue: '直接访问' })
                : t(`${ns}.attributionMissing`, { defaultValue: '未记录' }))}
          </span>
          <span className='lz-mono ov-v2-sources__nums'>
            {s.users} → {s.activated} → {s.paid}
          </span>
        </div>
      ))}
    </div>
  );
}

type AnnouncementPage = {
  items?: { published_at?: string | null; unpublished_at?: string | null }[];
  next_before_id?: number;
};

/** Unpublished announcement drafts; only root can manage announcements. */
function useAnnouncementDraftCount(enabled: boolean) {
  return useQuery({
    enabled,
    queryKey: ['announcements', 'draft-count'],
    queryFn: async () => {
      let before: number | undefined;
      let count = 0;
      do {
        const data =
          unwrap<AnnouncementPage | undefined>(
            await API.get('/api/admin/announcements', {
              params: { limit: 50, before_id: before },
              skipErrorHandler: true,
            }),
          ) ?? {};
        count += (data.items || []).filter(
          (item) => !item.published_at && !item.unpublished_at,
        ).length;
        const next = data.next_before_id;
        if (next && before && next >= before) break;
        before = next && next > 0 ? next : undefined;
      } while (before);
      return count;
    },
    staleTime: 60_000,
  });
}

function formatSessionDuration(
  seconds: number,
  t: (key: string, options?: Record<string, unknown>) => string,
): string {
  if (seconds < 60)
    return t(`${ns}.seconds`, {
      defaultValue: '{{count}} 秒',
      count: Math.round(seconds),
    });
  if (seconds < 3600)
    return t(`${ns}.minutes`, {
      defaultValue: '{{count}} 分',
      count: Math.round(seconds / 60),
    });
  const { hours, minutes } = splitDuration(seconds);
  return t(`${ns}.hoursMinutes`, {
    defaultValue: '{{h}} 小时 {{m}} 分',
    h: hours,
    m: minutes,
  });
}

function relativeTime(unix: number, locale: string): string {
  const diff = Date.now() / 1000 - unix;
  const rtf = new Intl.RelativeTimeFormat(locale, { numeric: 'auto' });
  if (diff < 3600)
    return rtf.format(-Math.max(1, Math.round(diff / 60)), 'minute');
  if (diff < 86400) return rtf.format(-Math.round(diff / 3600), 'hour');
  return new Intl.DateTimeFormat(locale, {
    month: 'numeric',
    day: 'numeric',
  }).format(new Date(unix * 1000));
}
