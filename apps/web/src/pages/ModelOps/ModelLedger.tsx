import { Fragment, useState } from 'react';
import {
  aggregatePoolHealth,
  formatLatency,
  formatRate,
  formatSpend,
  laneHasAnyPrice,
  routeEnabled,
  routeHealthFailing,
  routeManuallyDisabled,
  routeObserving,
  routeServes,
} from './formatters';
import { emptyBuckets, ModelOpsBars, poolBuckets } from './healthBars';
import { officialOf } from './ratioPricing';
import { Badge } from '../../components/ui/badge';
import { Button } from '../../components/ui/button';
import { resolveProviderBrand } from '../../components/ui/provider-brands';
import { ProviderLogo } from '../../components/ui/provider-icons';
import { groupByMaker, makerLabel, makerOf } from '../../lib/model-makers';
import type { ModelView } from './modelView';
import type { LanePrice } from './sellPrices';
import type {
  ModelOpsModelSpend,
  ModelOpsPoolEntry,
} from '../../hooks/models/useModelOpsQuery';
import type { TFunction } from 'i18next';

const ns = 'page.console.modelOps';
const LANES = ['stable', 'agent'] as const;
/** Rows a maker shows before 展开其余. */
const GROUP_ROWS = 8;

/** A dollar figure without trailing zeros: $5, $0.3, $1.25. */
const dollars = (value: number | null | undefined) =>
  value == null || !Number.isFinite(value)
    ? '—'
    : `$${Number(value.toFixed(4)).toString()}`;

/** A lane's price as the ledger says it: the percent of the official price
 *  it follows, or the fixed price it charges. */
export function lanePriceText(
  price: LanePrice | undefined,
  laneRatio: number,
  t: TFunction,
) {
  if (!laneHasAnyPrice(price)) return '—';
  if (price?.follow_official) return `${price.price_ratio ?? laneRatio}%`;
  if (price?.per_call != null) {
    return `${dollars(price.per_call)}${t(`${ns}.tier.perCallUnit`, { defaultValue: '/ 次' })}`;
  }
  if (price?.per_second != null) {
    return `${dollars(price.per_second)}${t(`${ns}.tier.perSecondUnit`, { defaultValue: '/ 秒' })}`;
  }
  return `${dollars(price?.input_per_million)} / ${dollars(price?.output_per_million)}`;
}

/** 主用 2 · 备用 1 · 1 个故障 — what a lane routes to, counted. */
function laneRouteText(
  priced: boolean,
  entries: ModelOpsPoolEntry[],
  t: TFunction,
): { bad: boolean; text: string } {
  if (!priced) {
    return {
      bad: false,
      text: t(`${ns}.supply.route.notSold`, { defaultValue: '不卖' }),
    };
  }
  const live = entries.filter(routeEnabled);
  if (!entries.length) {
    return {
      bad: true,
      text: t(`${ns}.supply.route.none`, { defaultValue: '没有渠道' }),
    };
  }
  const observing = live.filter(routeObserving);
  const serving = live.filter(routeServes);
  const stopped = live.length - observing.length - serving.length;
  const primary = serving.filter(
    (entry) => (entry.role || 'primary') === 'primary',
  ).length;
  const backup = serving.filter((entry) => entry.role === 'backup').length;
  const disabled = entries.filter(routeManuallyDisabled).length;
  const failing = entries.filter(routeHealthFailing).length;
  const parts: string[] = [];
  if (primary)
    parts.push(
      t(`${ns}.supply.route.primary`, {
        count: primary,
        defaultValue: '主用 {{count}}',
      }),
    );
  if (backup)
    parts.push(
      t(`${ns}.supply.route.backup`, {
        count: backup,
        defaultValue: '备用 {{count}}',
      }),
    );
  if (observing.length) {
    const only = observing.length === 1 ? observing[0].observation : undefined;
    parts.push(
      only && !serving.length
        ? t(`${ns}.supply.route.observingDay`, {
            count: 1,
            day: only.complete ? only.days_required : only.day,
            defaultValue: '观察中 {{count}} · {{day}}/{{total}} 天',
            total: only.days_required,
          })
        : t(`${ns}.supply.route.observing`, {
            count: observing.length,
            defaultValue: '观察中 {{count}}',
          }),
    );
  }
  if (stopped)
    parts.push(
      t(`${ns}.supply.route.stopped`, {
        count: stopped,
        defaultValue: '停止分流 {{count}}',
      }),
    );
  if (disabled)
    parts.push(
      t(`${ns}.supply.route.disabled`, {
        count: disabled,
        defaultValue: '已停用 {{count}}',
      }),
    );
  if (failing)
    parts.push(
      t(`${ns}.supply.route.failing`, {
        count: failing,
        defaultValue: '{{count}} 个故障',
      }),
    );
  return { bad: serving.length === 0 || failing > 0, text: parts.join(' · ') };
}

/** The measured margin over the spend window, or null without cost samples. */
export const measuredMargin = (spend: ModelOpsModelSpend | undefined) =>
  spend && spend.cost_sample_count > 0 && spend.amount_usd > 0
    ? (spend.gross_margin_usd / spend.amount_usd) * 100
    : null;

/** Whether a model belongs under 需要处理: a lane that fails or has nowhere
 *  to route, a listed model that cannot sell, or a margin below zero. */
export const modelNeedsWork = (
  view: ModelView,
  spend: ModelOpsModelSpend | undefined,
  t: TFunction,
) => {
  const laneBad = LANES.some(
    (lane) =>
      laneRouteText(
        laneHasAnyPrice(
          view.lanePrices[lane] ??
            (lane === 'stable' ? view.stable : view.agent),
        ),
        view.lanePools[lane] ?? [],
        t,
      ).bad,
  );
  const margin = measuredMargin(spend);
  return (
    laneBad ||
    (view.listed && Boolean(view.blockReason)) ||
    (margin !== null && margin < 0)
  );
};

type ModelLedgerProps = {
  /** Rows are not folded under their maker (a filter or a search is on). */
  expandAll: boolean;
  /** A model deleted a moment ago: the row reads 删除中 until the undo
   *  countdown ends, and offers nothing to click. */
  isUndoPending?: (view: ModelView) => boolean;
  /** Each lane's default ratio, percent of the official price. */
  laneRatios: Record<string, number>;
  onSelect: (id: string) => void;
  poolsLoading: boolean;
  spend: Record<string, ModelOpsModelSpend>;
  spendUnavailable?: boolean;
  t: TFunction;
  views: ModelView[];
};

/** 模型 — one row per model under its maker: each lane's price and routes,
 *  the last 48 hours, and what it earned over 7 days. */
export default function ModelLedger({
  expandAll,
  isUndoPending,
  laneRatios,
  onSelect,
  poolsLoading,
  spend,
  spendUnavailable = false,
  t,
  views,
}: ModelLedgerProps) {
  const [opened, setOpened] = useState<Set<string>>(() => new Set());
  const serverRanks = new Map(views.map((view, index) => [view, index]));
  const groups = groupByMaker(
    views,
    (view) =>
      makerOf(String(view.record.maker_resolved || ''), { id: view.name }),
    (view) => serverRanks.get(view),
  );

  return (
    <div className='sp-card'>
      <table className='sp-table mo-table'>
        <thead>
          <tr>
            <th className='mo-table__name'>
              {t(`${ns}.models.colModel`, { defaultValue: '模型' })}
            </th>
            {LANES.map((lane) => (
              <th key={lane}>
                {t(`${ns}.supply.laneColumn`, {
                  defaultValue: '{{lane}} · 售价 / 路由',
                  lane: t(`${ns}.supply.lane.${lane}`, {
                    defaultValue: lane === 'stable' ? '稳定' : 'Agent',
                  }),
                })}
              </th>
            ))}
            <th>{t(`${ns}.supply.last48h`, { defaultValue: '近 48 小时' })}</th>
            <th className='sp-end'>
              {t(`${ns}.supply.revenue7d`, { defaultValue: '7 天收入' })}
            </th>
            <th className='sp-end'>
              {t(`${ns}.supply.margin`, { defaultValue: '实测毛利' })}
            </th>
            <th>
              <span className='sr-only'>
                {t('page.console.tables.actions', { defaultValue: '操作' })}
              </span>
            </th>
          </tr>
        </thead>
        <tbody>
          {groups.map(({ maker, rows }) => {
            const open = expandAll || opened.has(maker);
            const shown = open ? rows : rows.slice(0, GROUP_ROWS);
            const hidden = rows.length - shown.length;
            return (
              <Fragment key={maker || 'other'}>
                <tr className='sp-group'>
                  <td colSpan={7}>
                    <b>{makerLabel(maker, t)}</b>
                    <span className='sp-mono'>{rows.length}</span>
                  </td>
                </tr>
                {shown.map(renderRow)}
                {hidden > 0 ? (
                  <tr>
                    <td colSpan={7}>
                      <button
                        className='mo-table__more'
                        type='button'
                        onClick={() =>
                          setOpened((current) => new Set(current).add(maker))
                        }
                      >
                        {t(`${ns}.supply.showRest`, {
                          count: hidden,
                          defaultValue: '··· 展开其余 {{count}} 个',
                        })}
                      </button>
                    </td>
                  </tr>
                ) : null}
              </Fragment>
            );
          })}
        </tbody>
      </table>
    </div>
  );

  function renderRow(view: ModelView) {
    const id = String(view.id);
    const official = officialOf(view.record as Record<string, unknown>);
    const deleting = Boolean(isUndoPending?.(view));
    const pooled = aggregatePoolHealth(view.pool);
    const buckets = poolBuckets(view.pool);
    const sold = spend[view.name];
    const margin = measuredMargin(sold);
    const open = () => {
      if (!deleting) onSelect(id);
    };
    return (
      <tr
        className={`sp-row${deleting ? ' is-undo-pending' : ''}`}
        key={id}
        tabIndex={deleting ? -1 : 0}
        onClick={(event) => {
          if ((event.target as HTMLElement).closest('button')) return;
          open();
        }}
        onKeyDown={(event) => {
          if (
            event.target === event.currentTarget &&
            (event.key === 'Enter' || event.key === ' ')
          ) {
            event.preventDefault();
            open();
          }
        }}
      >
        <td className='mo-table__name mo-table__top'>
          {(() => {
            const brand = resolveProviderBrand({
              id: view.name,
              owned_by: view.vendorName,
            });
            return (
              <div className='sp-model-cell'>
                {brand.logoSrc && (
                  <ProviderLogo brand={brand} decorative size={20} />
                )}
                <div className='sp-model-cell__text'>
                  <div className='sp-mono sp-ink'>{view.name}</div>
                  <div className='sp-sub'>
                    {t(`${ns}.supply.official`, { defaultValue: '官价' })}{' '}
                    <span className='sp-mono'>
                      {official
                        ? `${dollars(official.input)} / ${dollars(official.output)}`
                        : '—'}
                    </span>
                    {view.listed
                      ? null
                      : ` · ${t(`${ns}.supply.unlisted`, { defaultValue: '未上架' })}`}
                  </div>
                </div>
              </div>
            );
          })()}
        </td>
        {LANES.map((lane) => {
          const price =
            view.lanePrices[lane] ??
            (lane === 'stable' ? view.stable : view.agent);
          const route = laneRouteText(
            laneHasAnyPrice(price),
            view.lanePools[lane] ?? [],
            t,
          );
          return (
            <td className='mo-table__top' key={lane}>
              <div className='sp-mono sp-ink'>
                {lanePriceText(price, laneRatios[lane] ?? 100, t)}
              </div>
              <div
                className={`sp-sub${route.bad ? ' is-bad' : ''}${laneHasAnyPrice(price) ? '' : ' is-faint'}`}
              >
                {poolsLoading && !view.pool.length
                  ? t(`${ns}.models.poolLoading`, { defaultValue: '读取中' })
                  : route.text}
              </div>
            </td>
          );
        })}
        <td className='mo-table__top'>
          <ModelOpsBars
            buckets={buckets.length ? buckets : emptyBuckets(48)}
            height={16}
            label={t(`${ns}.supply.barsLabel`, {
              defaultValue: '{{name}} 近 48 小时',
              name: view.name,
            })}
          />
          <div className='sp-sub'>
            {pooled.request_count > 0
              ? `${formatRate(pooled.success_rate)} · ${formatLatency(pooled.avg_latency_ms)}`
              : t(`${ns}.supply.noTraffic`, { defaultValue: '无流量' })}
          </div>
        </td>
        <td className='sp-mono sp-ink sp-end mo-table__top'>
          {spendUnavailable ? '—' : formatSpend(sold?.amount_usd ?? 0)}
        </td>
        <td
          className={`sp-mono sp-end mo-table__top${margin !== null && margin < 0 ? ' is-bad' : ' sp-ink'}`}
        >
          {margin === null ? '—' : `${margin.toFixed(1)}%`}
        </td>
        <td className='sp-end mo-table__top'>
          {deleting ? (
            <Badge variant='neutral'>
              {t('undo.deleting', { defaultValue: '删除中' })}
            </Badge>
          ) : (
            <Button size='sm' variant='soft' onClick={open}>
              {t(`${ns}.supply.edit`, { defaultValue: '编辑' })}
            </Button>
          )}
        </td>
      </tr>
    );
  }
}
