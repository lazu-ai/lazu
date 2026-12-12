import { useQueryClient } from '@tanstack/react-query';
import { ChevronDown } from 'lucide-react';
import { useState } from 'react';
import {
  formatRate,
  grossMargin,
  poolCostBasis,
  primaryShare,
  editablePrimary,
  routeEnabled,
  routeHealthFailing,
  routeManuallyDisabled,
  routeObserving,
  weightsForShares,
  evenShares,
} from './formatters';
import { emptyBuckets, ModelOpsBars } from './healthBars';
import { measuredMargin } from './ModelLedger';
import ModelOverview from './ModelOverview';
import {
  formatRuntimeRates,
  hasConfiguredLimits,
  pacingStateLabel,
  pacingStateTone,
} from './quotaPacing';
import './quota-pacing.css';
import {
  derivedPrice,
  effectiveRatio,
  CONTEXT_PRICE_FIELDS,
  contextPriceKeys,
  PIN_KEYS,
  type LaneDraft,
  type OfficialPrice,
  type PinKey,
} from './ratioPricing';
import { applyUpstreamRows } from './upstreamCheck';
import { Button } from '../../components/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '../../components/ui/dropdown-menu';
import { Select } from '../../components/ui/select';
import { Switch } from '../../components/ui/switch';
import { Textarea } from '../../components/ui/textarea';
import { notify } from '../../components/ui/toast';
import { API } from '../../helpers/api';
import { showError } from '../../helpers/utils';
import { useModelOpsSourcesQuery } from '../../hooks/models/useModelOpsQuery';
import { makerFullLabel } from '../../lib/model-makers';
import type { ModelView } from './modelView';
import type { BillingMode, SellPriceRow } from './sellPrices';
import type {
  ModelOpsModelSpend,
  ModelOpsPoolEntry,
} from '../../hooks/models/useModelOpsQuery';
import type { TFunction } from 'i18next';

const ns = 'page.console.modelOps';
const sx = `${ns}.supply.model`;

const money = (value: number | null | undefined, digits = 2) =>
  value == null || !Number.isFinite(value) ? '—' : `$${value.toFixed(digits)}`;
const short = (value: number | null | undefined) =>
  value == null || !Number.isFinite(value)
    ? '—'
    : `$${Number(value.toFixed(4)).toString()}`;
const pct = (value: number | null) =>
  value == null ? '—' : `${(Math.round(value * 10) / 10).toFixed(1)}%`;

/* Routes in the order the router tries them: primaries, backups by
   priority, then routes still being watched. */
const ordered = (entries: ModelOpsPoolEntry[]) => {
  const rank = (entry: ModelOpsPoolEntry) =>
    routeObserving(entry) ? 2 : entry.role === 'backup' ? 1 : 0;
  return [...entries].sort(
    (a, b) => rank(a) - rank(b) || b.priority - a.priority,
  );
};

const pinLabel = (key: PinKey, t: TFunction) =>
  ({
    cache_read: t('pricing.cacheRead', { defaultValue: '缓存读取' }),
    cache_write_5m: t(`${ns}.price.cacheWrite`, { defaultValue: '缓存写入' }),
    input: t('pricing.input', { defaultValue: '输入' }),
    output: t('pricing.output', { defaultValue: '输出' }),
  })[key];

type Props = {
  canEditPrice: boolean;
  currentRow: (lane: string) => SellPriceRow | undefined;
  drafts: Record<string, LaneDraft>;
  laneLabel: (lane: string) => string;
  laneRatio: (lane: string) => number;
  lanes: string[];
  official: OfficialPrice | null;
  onEditInfo: () => void;
  onGoLive: (lane: string, entry: ModelOpsPoolEntry) => void;
  onListedChange: (listed: boolean) => void;
  onPatch: (lane: string, patch: Partial<LaneDraft>) => void;
  onPromote: (lane: string, entry: ModelOpsPoolEntry) => void;
  spend: ModelOpsModelSpend | undefined;
  t: TFunction;
  view: ModelView;
};

/** The model dialog's body: a unified lane price card, independent routing
 *  cards per lane, and the model facts fold (expanded by default). */
export default function ModelPricingPanel({
  canEditPrice,
  currentRow,
  drafts,
  laneLabel,
  laneRatio,
  lanes,
  official,
  onEditInfo,
  onGoLive,
  onListedChange,
  onPatch,
  onPromote,
  spend,
  t,
  view,
}: Props) {
  const queryClient = useQueryClient();
  const sourcesQuery = useModelOpsSourcesQuery('', 48);
  const [more, setMore] = useState<Set<string>>(new Set());
  const [infoOpen, setInfoOpen] = useState(true);
  const [shareText, setShareText] = useState<Record<string, string>>({});
  const [testing, setTesting] = useState<string | null>(null);
  const record = view.record as Record<string, unknown>;
  const measured = measuredMargin(spend);
  const soldLanes = lanes.filter((lane) => drafts[lane]?.exists);
  /* A route without its own cost row costs its channel's default share of
     the official price. */
  const withCost = (entries: ModelOpsPoolEntry[]) =>
    entries.map((entry) => {
      const multiplier = (sourcesQuery.data?.items || []).find(
        (item) => String(item.id) === String(entry.channel_id),
      )?.cost_multiplier;
      if (!multiplier || entry.cost_input_per_mtok != null) return entry;
      return {
        ...entry,
        cost_input_per_mtok:
          official?.input != null ? official.input * multiplier : null,
        cost_output_per_mtok:
          official?.output != null ? official.output * multiplier : null,
      };
    });
  const invalidate = () =>
    queryClient.invalidateQueries({ queryKey: ['console'] });

  const toggleMore = (lane: string) =>
    setMore((current) => {
      const next = new Set(current);
      if (next.has(lane)) next.delete(lane);
      else next.add(lane);
      return next;
    });

  /* A primary's share as typed, else as its weight works out to. */
  const shareOf = (
    lane: string,
    primaries: ModelOpsPoolEntry[],
    entry: ModelOpsPoolEntry,
  ) => {
    const typed = shareText[`${lane}:${entry.channel_id}`];
    if (typed !== undefined) return typed;
    const weights = drafts[lane]?.weights || {};
    const weighted = primaries.map((item) => ({
      weight: Number(weights[item.channel_id] ?? item.weight) || 0,
    }));
    const index = primaries.indexOf(entry);
    return String(
      Math.round(
        primaryShare(weighted, weighted[index] || { weight: 0 }) * 100,
      ),
    );
  };
  const setShares = (
    lane: string,
    primaries: ModelOpsPoolEntry[],
    percents: string[],
  ) => {
    setShareText((current) => {
      const next = { ...current };
      primaries.forEach((entry, index) => {
        next[`${lane}:${entry.channel_id}`] = percents[index];
      });
      return next;
    });
    const numbers = percents.map((value) =>
      value.trim() ? Number(value) : NaN,
    );
    if (numbers.some((value) => !Number.isFinite(value) || value < 0)) return;
    const weights = weightsForShares(numbers);
    const draft = drafts[lane];
    onPatch(lane, {
      weights: {
        ...draft.weights,
        ...Object.fromEntries(
          primaries.map((entry, index) => [
            entry.channel_id,
            String(weights[index]),
          ]),
        ),
      },
    });
  };

  const test = async (entry: ModelOpsPoolEntry) => {
    setTesting(entry.channel_id);
    try {
      await API.get(
        `/api/channel/test/${entry.channel_id}?model=${encodeURIComponent(view.name)}`,
      );
      invalidate();
    } finally {
      setTesting(null);
    }
  };

  const addChannel = async (source: { id: string; name: string }) => {
    try {
      await applyUpstreamRows({
        added: [{ channels: [source], name: view.name }],
        catalog: new Set([view.name]),
        gone: [],
      });
      notify.success(
        t(`${sx}.channelAdded`, {
          defaultValue: '已接入 {{name}}',
          name: source.name,
        }),
      );
      invalidate();
    } catch (error) {
      showError(error);
    }
  };

  const tier = record.official_context_tier as
    | { input_per_mtok?: number; output_per_mtok?: number; threshold?: number }
    | undefined;
  const tierLanes = soldLanes
    .map((lane) => [lane, currentRow(lane)] as const)
    .filter(([, row]) => (row?.context_tier_threshold ?? 0) > 0);
  const threshold =
    Number(tier?.threshold) || tierLanes[0]?.[1]?.context_tier_threshold || 0;
  const thresholdText =
    threshold >= 1_000_000
      ? `${Math.round(threshold / 100_000) / 10}M`
      : `${Math.round(threshold / 1000)}K`;

  const capabilities =
    (record.capabilities as Record<string, boolean> | undefined) || {};
  const modalities = (record.modalities as
    | { input?: string[] }
    | undefined) || {
    input: [],
  };
  const capSummary = [
    capabilities.supports_function_calling
      ? t(`${ns}.info.capability.supports_function_calling`, {
          defaultValue: '工具调用',
        })
      : '',
    (modalities.input || []).includes('image')
      ? t(`${ns}.info.modality.image`, { defaultValue: '图片' })
      : '',
    capabilities.supports_prompt_caching
      ? t(`${ns}.info.capability.supports_prompt_caching`, {
          defaultValue: '提示缓存',
        })
      : '',
    capabilities.supports_reasoning
      ? t(`${ns}.info.overview.thinking`, { defaultValue: '思考' })
      : '',
  ]
    .filter(Boolean)
    .join(' / ');

  const facts = [
    record.maker_resolved || record.maker
      ? makerFullLabel(String(record.maker || record.maker_resolved), t)
      : view.vendorName,
    Number(record.input_limit || record.context_length)
      ? t(`${sx}.context`, {
          defaultValue: '上下文 {{value}}',
          value: tokens(Number(record.input_limit || record.context_length)),
        })
      : '',
    Number(record.output_limit || record.max_output_tokens)
      ? t(`${sx}.output`, {
          defaultValue: '输出 {{value}}',
          value: tokens(
            Number(record.output_limit || record.max_output_tokens),
          ),
        })
      : '',
    capSummary,
  ].filter(Boolean);

  const infoSourceLabel = record.info_locked
    ? t(`${ns}.info.overview.locked`, { defaultValue: '已锁定' })
    : t(`${sx}.infoSource`, {
        defaultValue: '来源 {{source}}',
        source: record.models_dev_id
          ? 'models.dev'
          : t(`${ns}.info.source.manual`, { defaultValue: '手填' }),
      });

  const longContextRow =
    threshold > 0 && soldLanes.length > 0 ? (
      <>
        <span className='mdl-facts__label'>
          {t(`${sx}.longSell`, {
            defaultValue: '超 {{threshold}} 售价',
            threshold: thresholdText,
          })}
        </span>
        <span className='mdl-facts__text md-long-lanes'>
          {soldLanes.map((lane, index) => {
            const row = currentRow(lane);
            const has = (row?.context_tier_threshold ?? 0) > 0;
            return (
              <span className='md-long-lanes__item' key={lane}>
                {index > 0 ? (
                  <span aria-hidden='true' className='md-long-lanes__sep'>
                    ·
                  </span>
                ) : null}
                <span>{laneLabel(lane)}</span>{' '}
                {has ? (
                  <span className='sp-mono sp-ink'>
                    {short(row?.context_tier_input_per_mtok)} /{' '}
                    {short(row?.context_tier_output_per_mtok)}
                  </span>
                ) : drafts[lane]?.mode === 'follow' ? (
                  <span className='md-cap'>
                    {t(`${sx}.longFollows`, { defaultValue: '跟随官价比例' })}
                  </span>
                ) : (
                  <span className='md-cap'>—</span>
                )}
              </span>
            );
          })}
        </span>
      </>
    ) : null;

  const visibleRouteLanes = lanes.filter(
    (lane) => drafts[lane]?.exists || (view.lanePools[lane]?.length ?? 0) > 0,
  );

  return (
    <div className='md-body'>
      <div
        className={
          lanes.length === 1 ? 'md-prices md-prices--single' : 'md-prices'
        }
      >
        {lanes.map((lane) => {
          const draft = drafts[lane];
          if (!draft) return null;
          const name = laneLabel(lane);
          const pool = view.lanePools[lane] ?? [];
          const cost = poolCostBasis(withCost(pool));
          const costRatio =
            official?.input && cost.input != null
              ? `${Math.round((cost.input / official.input) * 100)}%`
              : '—';
          if (!draft.exists) {
            return (
              <section aria-label={name} className='md-price is-off' key={lane}>
                <div className='md-price__head'>
                  <b>
                    {t(`${sx}.pricing`, {
                      defaultValue: '{{lane}} · 定价',
                      lane: name,
                    })}
                  </b>
                  <span className='sp-grow' />
                  <span className='md-cap'>
                    {t(`${ns}.supply.route.notSold`, { defaultValue: '不卖' })}
                  </span>
                </div>
                {canEditPrice ? (
                  <Button
                    size='sm'
                    variant='soft'
                    onClick={() => onPatch(lane, { exists: true })}
                  >
                    {t(`${sx}.startSelling`, { defaultValue: '开始卖' })}
                  </Button>
                ) : null}
              </section>
            );
          }
          const current = currentRow(lane);
          const following = draft.mode === 'follow' && Boolean(official);
          const price = derivedPrice(draft, official, laneRatio(lane), current);
          const perToken = following || draft.billingMode === 'per_token';
          const listMargin = perToken
            ? grossMargin(price.input, price.output, cost.input, cost.output)
            : null;
          const priceText = perToken
            ? `${money(price.input)} / ${money(price.output)}`
            : draft.billingMode === 'per_call'
              ? `${short(Number(draft.perCall))}${t(`${ns}.tier.perCallUnit`, { defaultValue: '/ 次' })}`
              : `${short(Number(draft.perSecond))}${t(`${ns}.tier.perSecondUnit`, { defaultValue: '/ 秒' })}`;
          return (
            <section aria-label={name} className='md-price' key={lane}>
              <div className='md-price__head'>
                <b>
                  {t(`${sx}.pricing`, {
                    defaultValue: '{{lane}} · 定价',
                    lane: name,
                  })}
                </b>
                <span
                  aria-label={t(`${sx}.priceMode`, {
                    defaultValue: '定价方式',
                  })}
                  className='md-mini-seg'
                  role='radiogroup'
                >
                  {(
                    [
                      ['follow', t(`${sx}.byList`, { defaultValue: '按官价' })],
                      ['fixed', t(`${sx}.fixed`, { defaultValue: '固定价' })],
                    ] as const
                  ).map(([mode, label]) => (
                    <button
                      aria-checked={draft.mode === mode}
                      className={draft.mode === mode ? 'is-on' : ''}
                      disabled={
                        !canEditPrice || (mode === 'follow' && !official)
                      }
                      key={mode}
                      role='radio'
                      type='button'
                      onClick={() =>
                        mode === 'fixed'
                          ? onPatch(lane, {
                              billingMode: draft.billingMode,
                              cacheRead: String(price.cache_read ?? ''),
                              cacheWrite5m: String(price.cache_write_5m ?? ''),
                              input: String(price.input ?? ''),
                              mode: 'fixed',
                              output: String(price.output ?? ''),
                              pins: {},
                            })
                          : onPatch(lane, { mode: 'follow', pins: {} })
                      }
                    >
                      {label}
                    </button>
                  ))}
                </span>
                <span className='sp-grow' />
                <span className='md-cap'>
                  {t(`${sx}.cost`, { defaultValue: '成本' })}{' '}
                  <span className='sp-mono'>{costRatio}</span>
                </span>
              </div>
              <div className='md-price__row'>
                <span className='md-cap'>
                  {t(`${sx}.sell`, { defaultValue: '售价' })}
                </span>
                {following ? (
                  <>
                    <input
                      aria-label={t(`${sx}.ratioLabel`, {
                        defaultValue: '售价占官价比例',
                      })}
                      className='md-pin'
                      disabled={!canEditPrice}
                      inputMode='decimal'
                      placeholder={String(laneRatio(lane))}
                      value={draft.ratio}
                      onChange={(event) =>
                        onPatch(lane, { ratio: event.target.value })
                      }
                    />
                    <span className='md-cap'>
                      {t(`${sx}.ofList`, { defaultValue: '% 官价' })}
                    </span>
                  </>
                ) : draft.billingMode === 'per_token' ? (
                  <>
                    <input
                      aria-label={t('pricing.input', { defaultValue: '输入' })}
                      className='md-pin'
                      disabled={!canEditPrice}
                      inputMode='decimal'
                      value={draft.input}
                      onChange={(event) =>
                        onPatch(lane, { input: event.target.value })
                      }
                    />
                    <span className='md-cap'>/</span>
                    <input
                      aria-label={t('pricing.output', { defaultValue: '输出' })}
                      className='md-pin'
                      disabled={!canEditPrice}
                      inputMode='decimal'
                      value={draft.output}
                      onChange={(event) =>
                        onPatch(lane, { output: event.target.value })
                      }
                    />
                    <span className='md-cap'>$/M</span>
                  </>
                ) : (
                  <input
                    aria-label={t(`${ns}.price.perCallPrice`, {
                      defaultValue: '每次 $',
                    })}
                    className='md-pin'
                    disabled={!canEditPrice}
                    inputMode='decimal'
                    value={
                      draft.billingMode === 'per_call'
                        ? draft.perCall
                        : draft.perSecond
                    }
                    onChange={(event) =>
                      onPatch(
                        lane,
                        draft.billingMode === 'per_call'
                          ? { perCall: event.target.value }
                          : { perSecond: event.target.value },
                      )
                    }
                  />
                )}
                <span className='sp-mono sp-ink md-price__figure'>
                  {following
                    ? priceText
                    : perToken
                      ? `${t(`${sx}.ofListShort`, { defaultValue: '官价的' })} ${
                          official?.input && price.input != null
                            ? `${Math.round((price.input / official.input) * 100)}%`
                            : '—'
                        }`
                      : priceText}
                </span>
              </div>
              <div className='md-cap md-price__margins'>
                <span>
                  {t(`${sx}.listMargin`, { defaultValue: '毛利（按牌价）' })}{' '}
                  <b className='sp-mono'>
                    {listMargin == null ? '—' : pct(listMargin * 100)}
                  </b>
                </span>
                <span>
                  {soldLanes.length > 1
                    ? t(`${sx}.measuredAll`, {
                        defaultValue: '近 7 天实测（合计）',
                      })
                    : t(`${sx}.measured`, { defaultValue: '近 7 天实测' })}{' '}
                  <b
                    className={`sp-mono${measured != null && measured < 0 ? ' is-bad' : ''}`}
                  >
                    {pct(measured)}
                  </b>
                </span>
                <span className='sp-grow' />
                <button
                  aria-expanded={more.has(lane)}
                  className='md-link'
                  type='button'
                  onClick={() => toggleMore(lane)}
                >
                  {t(`${sx}.morePrices`, { defaultValue: '更多价格' })}
                </button>
              </div>
              {more.has(lane) ? (
                <MorePrices
                  canEditPrice={canEditPrice}
                  current={current}
                  draft={draft}
                  following={following}
                  laneRatio={laneRatio(lane)}
                  official={official}
                  t={t}
                  onPatch={(patch) => onPatch(lane, patch)}
                />
              ) : null}
            </section>
          );
        })}
      </div>

      {visibleRouteLanes.length ? (
        <div className='md-routes-group'>
          {visibleRouteLanes.map((lane) => {
            const entries = ordered(view.lanePools[lane] ?? []);
            const primaries = entries.filter(editablePrimary);
            const candidates = (sourcesQuery.data?.items || []).filter(
              (source) =>
                source.lane === lane &&
                source.status === 1 &&
                !entries.some(
                  (entry) => String(entry.channel_id) === String(source.id),
                ),
            );
            const backups = entries.filter(
              (entry) => !routeObserving(entry) && entry.role === 'backup',
            );
            return (
              <section className='md-routes' key={lane}>
                <div className='md-routes__head'>
                  <b>
                    {t(`${sx}.routes`, {
                      defaultValue: '{{lane}} · 路由',
                      lane: laneLabel(lane),
                    })}
                  </b>
                  <span className='md-cap'>
                    {t(`${ns}.supply.last48h`, { defaultValue: '近 48 小时' })}
                  </span>
                  <span className='sp-grow' />
                  {primaries.length > 1 &&
                  primaries.every(
                    (item) => item.priority === primaries[0]?.priority,
                  ) ? (
                    <Button
                      size='sm'
                      variant='secondary'
                      onClick={() =>
                        setShares(
                          lane,
                          primaries,
                          evenShares(primaries.length).map(String),
                        )
                      }
                    >
                      {t(`${sx}.even`, { defaultValue: '主用均分' })}
                    </Button>
                  ) : null}
                  <DropdownMenu>
                    <DropdownMenuTrigger>
                      <Button
                        disabled={!candidates.length}
                        size='sm'
                        variant='secondary'
                      >
                        {t(`${sx}.addChannel`, { defaultValue: '+ 加渠道' })}
                      </Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align='end'>
                      {candidates.map((source) => (
                        <DropdownMenuItem
                          key={source.id}
                          onSelect={() => void addChannel(source)}
                        >
                          {source.tag
                            ? `${source.tag} · ${source.name}`
                            : source.name}
                        </DropdownMenuItem>
                      ))}
                    </DropdownMenuContent>
                  </DropdownMenu>
                </div>
                <div className='md-routes__list'>
                  {entries.length ? (
                    entries.map((entry) => {
                      const observing = routeObserving(entry);
                      const backupIndex = backups.indexOf(entry);
                      const peers = primaries.filter(
                        (item) => item.priority === entry.priority,
                      );
                      const weight = Number(
                        drafts[lane]?.weights[entry.channel_id] ?? entry.weight,
                      );
                      const manuallyDisabled = routeManuallyDisabled(entry);
                      const role = manuallyDisabled
                        ? t(`${ns}.supply.issue.off`, {
                            defaultValue: '已停用',
                          })
                        : observing
                          ? t(`${ns}.supply.role.observing`, {
                              defaultValue: '观察中',
                            })
                          : entry.role === 'backup'
                            ? t(`${ns}.supply.role.backup`, {
                                defaultValue: '备用 {{n}}',
                                n: backupIndex + 1,
                              })
                            : t(`${ns}.supply.role.primary`, {
                                defaultValue: '主用',
                              });
                      const bad = routeHealthFailing(entry);
                      const source = (sourcesQuery.data?.items || []).find(
                        (item) => String(item.id) === String(entry.channel_id),
                      );
                      return (
                        <div className='md-route' key={entry.channel_id}>
                          {manuallyDisabled ? (
                            <span className='md-route__role'>{role}</span>
                          ) : observing && entry.observation ? (
                            <button
                              className='md-link md-route__role'
                              type='button'
                              onClick={() => onGoLive(lane, entry)}
                            >
                              {role}
                            </button>
                          ) : entry.role === 'backup' ? (
                            <button
                              className='md-link md-route__role'
                              type='button'
                              onClick={() => onPromote(lane, entry)}
                            >
                              {role}
                            </button>
                          ) : (
                            <span className='md-route__role'>{role}</span>
                          )}
                          <div className='md-route__name qp-route-name'>
                            <span className='qp-route-name__title'>
                              {source?.tag
                                ? `${source.tag} · ${entry.name}`
                                : entry.name}
                            </span>
                            {hasConfiguredLimits(
                              entry.quota_runtime ?? source?.quota_runtime,
                            ) ? (
                              <span className='qp-route-meta'>
                                {(entry.quota_runtime ?? source?.quota_runtime)
                                  ?.pacing_enabled ? (
                                  <span className='qp-badge'>
                                    <span
                                      className={`qp-dot qp-dot--${pacingStateTone((entry.quota_runtime ?? source?.quota_runtime)?.pacing_state)}`}
                                    />
                                    {pacingStateLabel(
                                      (
                                        entry.quota_runtime ??
                                        source?.quota_runtime
                                      )?.pacing_state,
                                      t,
                                    )}
                                    {(
                                      entry.quota_runtime ??
                                      source?.quota_runtime
                                    )?.used_percent != null
                                      ? ` ${Math.round((entry.quota_runtime ?? source?.quota_runtime)?.used_percent ?? 0)}%`
                                      : ''}
                                  </span>
                                ) : null}
                                {(entry.quota_runtime ?? source?.quota_runtime)
                                  ?.status_stale ? (
                                  <span
                                    className='qp-badge'
                                    title={
                                      (
                                        entry.quota_runtime ??
                                        source?.quota_runtime
                                      )?.status_error || undefined
                                    }
                                  >
                                    <span className='qp-dot qp-dot--bad' />
                                    {t(`${ns}.supply.quota.statusStale`, {
                                      defaultValue: '状态源失联',
                                    })}
                                  </span>
                                ) : null}
                                {(entry.quota_runtime ?? source?.quota_runtime)
                                  ?.cooldown_until &&
                                ((entry.quota_runtime ?? source?.quota_runtime)
                                  ?.cooldown_until ?? 0) *
                                  1000 >
                                  Date.now() ? (
                                  <span className='qp-badge'>
                                    <span className='qp-dot qp-dot--warn' />
                                    {t(`${ns}.supply.quota.cooldownShort`, {
                                      defaultValue: '429 冷却',
                                    })}
                                  </span>
                                ) : null}
                                <span className='qp-mono qp-muted qp-route-rates'>
                                  {formatRuntimeRates(
                                    entry.quota_runtime ??
                                      source?.quota_runtime,
                                    t(`${ns}.supply.quota.unlimited`, {
                                      defaultValue: '不限',
                                    }),
                                  )}
                                </span>
                              </span>
                            ) : null}
                          </div>
                          <span className='md-route__share'>
                            {editablePrimary(entry) && peers.length > 1 ? (
                              <>
                                <input
                                  aria-label={t(`${sx}.share`, {
                                    defaultValue: '{{name}} 占比',
                                    name: entry.name,
                                  })}
                                  className='md-pin'
                                  inputMode='numeric'
                                  value={shareOf(lane, peers, entry)}
                                  onChange={(event) =>
                                    setShares(
                                      lane,
                                      peers,
                                      peers.map((item) =>
                                        item === entry
                                          ? event.target.value
                                          : shareOf(lane, peers, item),
                                      ),
                                    )
                                  }
                                />
                                <span className='md-cap'>%</span>
                              </>
                            ) : !observing && routeEnabled(entry) ? (
                              <button
                                className='md-link'
                                type='button'
                                onClick={() =>
                                  onPatch(lane, {
                                    weights: {
                                      ...drafts[lane]?.weights,
                                      [entry.channel_id]:
                                        weight > 0
                                          ? '0'
                                          : String(entry.weight || 10),
                                    },
                                  })
                                }
                              >
                                {weight > 0
                                  ? t(
                                      'page.console.modelOps.supply.model.stopTraffic',
                                    )
                                  : t(
                                      'page.console.modelOps.supply.model.resumeTraffic',
                                    )}
                              </button>
                            ) : null}
                          </span>
                          <ModelOpsBars
                            buckets={
                              entry.health?.buckets?.length
                                ? entry.health.buckets
                                : emptyBuckets(48)
                            }
                            height={14}
                            label={t(`${ns}.supply.barsLabel`, {
                              defaultValue: '{{name}} 近 48 小时',
                              name: entry.name,
                            })}
                            probed={observing ? 'observing' : undefined}
                          />
                          <span
                            className={`sp-mono md-route__rate${bad ? ' is-bad' : ''}`}
                          >
                            {observing && entry.observation
                              ? t(`${sx}.observeDay`, {
                                  day: entry.observation.complete
                                    ? entry.observation.days_required
                                    : entry.observation.day,
                                  defaultValue: '{{day}}/{{total}} 天',
                                  total: entry.observation.days_required,
                                })
                              : entry.health?.request_count > 0
                                ? formatRate(entry.health.success_rate)
                                : '—'}
                          </span>
                          <Button
                            loading={testing === entry.channel_id}
                            size='sm'
                            variant='soft'
                            onClick={() => void test(entry)}
                          >
                            {t(`${ns}.supply.test`, { defaultValue: '测试' })}
                          </Button>
                        </div>
                      );
                    })
                  ) : (
                    <div className='md-route md-route--empty'>
                      {t(`${ns}.supply.route.none`, {
                        defaultValue: '没有渠道',
                      })}
                    </div>
                  )}
                </div>
              </section>
            );
          })}
        </div>
      ) : null}

      <div className='md-fold'>
        <button
          aria-expanded={infoOpen}
          className='md-fold__head'
          type='button'
          onClick={() => setInfoOpen(!infoOpen)}
        >
          <span className='md-fold__title'>
            {t(`${sx}.info`, { defaultValue: '模型资料' })}
          </span>
          {facts.length ? (
            <span className='md-fold__summary md-cap'>{facts.join(' · ')}</span>
          ) : null}
          <span className='md-fold__cue'>
            <span>
              {infoOpen
                ? t(`${ns}.supply.collapse`, { defaultValue: '收起' })
                : t(`${sx}.expand`, { defaultValue: '展开' })}
            </span>
            <ChevronDown
              aria-hidden='true'
              className={infoOpen ? 'md-fold__chev is-open' : 'md-fold__chev'}
              size={15}
              strokeWidth={1.8}
            />
          </span>
        </button>
        {infoOpen ? (
          <div className='md-fold__body'>
            <div className='md-info-bar'>
              <label className='md-listed'>
                <span className='md-listed__title'>
                  {t(`${ns}.models.colListed`, { defaultValue: '上架' })}
                </span>
                <Switch
                  checked={view.listed}
                  disabled={!view.listed && Boolean(view.blockReason)}
                  title={view.blockReason || undefined}
                  onCheckedChange={(checked: boolean) =>
                    onListedChange(checked)
                  }
                />
                <span className='md-cap'>
                  {view.blockReason && !view.listed
                    ? view.blockReason
                    : view.listed
                      ? t(`${sx}.listed`, { defaultValue: '已上架' })
                      : t(`${ns}.supply.unlisted`, { defaultValue: '未上架' })}
                </span>
              </label>
              <div className='md-info-bar__actions'>
                <span
                  className='md-cap'
                  title={String(record.models_dev_id || '')}
                >
                  {infoSourceLabel}
                </span>
                <Button size='sm' variant='secondary' onClick={onEditInfo}>
                  {t(`${ns}.info.overview.edit`, { defaultValue: '编辑资料' })}
                </Button>
              </div>
            </div>
            <ModelOverview extraFacts={longContextRow} t={t} view={view} />
          </div>
        ) : null}
      </div>
    </div>
  );
}

const tokens = (value: number) =>
  value >= 1_000_000
    ? `${Math.round(value / 100_000) / 10}M`
    : `${Math.round(value / 1000)}K`;

/** The prices a card does not show: single-item pins while following, or
 *  the fixed price's billing unit, cache prices and peak hours. */
function MorePrices({
  canEditPrice,
  current,
  draft,
  following,
  laneRatio,
  official,
  onPatch,
  t,
}: {
  canEditPrice: boolean;
  current: SellPriceRow | undefined;
  draft: LaneDraft;
  following: boolean;
  laneRatio: number;
  official: OfficialPrice | null;
  onPatch: (patch: Partial<LaneDraft>) => void;
  t: TFunction;
}) {
  const contextEditor =
    draft.billingMode === 'per_token' || following ? (
      <div className='md-more'>
        <label className='md-more__field'>
          <span className='md-cap'>
            {t('page.console.log.contextTier.tag')}
          </span>
          <Select
            aria-label={t('page.console.log.contextTier.tag')}
            disabled={!canEditPrice}
            options={[
              {
                label: following
                  ? t('page.console.modelOps.supply.model.longFollows')
                  : t('page.console.modelOps.supply.model.contextOff'),
                value: 'inherit',
              },
              {
                label: t('page.console.modelOps.supply.model.contextCustom'),
                value: 'custom',
              },
            ]}
            size='sm'
            value={draft.keepTierPin ? 'custom' : 'inherit'}
            onValueChange={(value) =>
              onPatch({
                keepTierPin: value === 'custom',
                contextThreshold:
                  value === 'custom'
                    ? draft.contextThreshold ||
                      String(official?.tierThreshold || '')
                    : draft.contextThreshold,
              })
            }
          />
        </label>
        {draft.keepTierPin ? (
          <div className='md-more__grid'>
            <label className='md-more__field'>
              <span className='md-cap'>
                {t('page.console.modelOps.supply.model.contextThreshold')}
              </span>
              <input
                className='md-pin md-pin--wide'
                disabled={!canEditPrice}
                inputMode='numeric'
                value={draft.contextThreshold}
                onChange={(event) =>
                  onPatch({ contextThreshold: event.target.value })
                }
              />
            </label>
            {contextPriceKeys.map((key) => (
              <label className='md-more__field' key={key}>
                <span className='md-cap'>
                  {t(CONTEXT_PRICE_FIELDS[key])} $/M
                </span>
                <input
                  className='md-pin md-pin--wide'
                  disabled={!canEditPrice}
                  inputMode='decimal'
                  value={draft.contextPrices[key] ?? ''}
                  onChange={(event) =>
                    onPatch({
                      contextPrices: {
                        ...draft.contextPrices,
                        [key]: event.target.value,
                      },
                    })
                  }
                />
              </label>
            ))}
          </div>
        ) : null}
      </div>
    ) : null;
  if (following && official) {
    const followed = derivedPrice(
      { ...draft, pins: {} },
      official,
      laneRatio,
      current,
    );
    return (
      <div className='md-more'>
        <span className='md-cap'>
          {t(`${ns}.price.itemsHint`, { defaultValue: '留空 = 跟随比例' })} ·{' '}
          {t(`${sx}.ratioIs`, {
            defaultValue: '当前 {{ratio}}%',
            ratio: effectiveRatio(draft, laneRatio),
          })}
        </span>
        <div className='md-more__grid'>
          {PIN_KEYS.map((key) => (
            <label className='md-more__field' key={key}>
              <span className='md-cap'>{pinLabel(key, t)} $/M</span>
              <input
                className='md-pin md-pin--wide'
                disabled={!canEditPrice}
                inputMode='decimal'
                placeholder={
                  followed[key] == null ? '—' : String(followed[key])
                }
                value={draft.pins[key] ?? ''}
                onChange={(event) => {
                  const next = { ...draft.pins };
                  if (event.target.value === '') delete next[key];
                  else next[key] = event.target.value;
                  onPatch({ pins: next });
                }}
              />
            </label>
          ))}
        </div>
        {contextEditor}
      </div>
    );
  }
  const fields: Array<[keyof LaneDraft, string]> =
    draft.billingMode === 'per_token'
      ? [
          ['cacheRead', `${pinLabel('cache_read', t)} $/M`],
          [
            'cacheWrite5m',
            `${t('pricing.cacheWrite5m', { defaultValue: '缓存写入 · 5 分钟' })} $/M`,
          ],
          [
            'cacheWrite1h',
            `${t('pricing.cacheWrite1h', { defaultValue: '缓存写入 · 1 小时' })} $/M`,
          ],
        ]
      : [];
  return (
    <div className='md-more'>
      <div className='md-more__grid'>
        <label className='md-more__field'>
          <span className='md-cap'>
            {t(`${ns}.tier.billingMode`, { defaultValue: '计价方式' })}
          </span>
          <Select
            aria-label={t(`${ns}.tier.billingMode`, {
              defaultValue: '计价方式',
            })}
            disabled={!canEditPrice || Boolean(draft.imagePricing)}
            options={[
              {
                label: t(`${ns}.price.perToken`, { defaultValue: '按 token' }),
                value: 'per_token',
              },
              {
                label: t(`${ns}.price.perCall`, { defaultValue: '按次' }),
                value: 'per_call',
              },
              {
                label: t(`${ns}.price.perSecond`, { defaultValue: '按秒' }),
                value: 'per_second',
              },
            ]}
            size='sm'
            value={draft.billingMode}
            onValueChange={(value) =>
              onPatch({ billingMode: value as BillingMode })
            }
          />
        </label>
        {fields.map(([field, label]) => (
          <label className='md-more__field' key={field}>
            <span className='md-cap'>{label}</span>
            <input
              className='md-pin md-pin--wide'
              disabled={!canEditPrice}
              inputMode='decimal'
              value={String(draft[field] ?? '')}
              onChange={(event) => onPatch({ [field]: event.target.value })}
            />
          </label>
        ))}
        {draft.imagePricing
          ? Object.entries(draft.imagePricing).map(([key, amount]) => (
              <label className='md-more__field' key={key}>
                <span className='md-cap'>
                  {key}
                  {key.endsWith('_usd') ? ' ($)' : ''}
                </span>
                <input
                  className='md-pin md-pin--wide'
                  disabled={!canEditPrice}
                  inputMode='decimal'
                  value={amount}
                  onChange={(event) =>
                    onPatch({
                      imagePricing: {
                        ...draft.imagePricing!,
                        [key]: Number(event.target.value),
                      },
                    })
                  }
                />
              </label>
            ))
          : null}
        <label className='md-more__field'>
          <span className='md-cap'>
            {t(`${ns}.tier.peakHours`, { defaultValue: '高峰 UTC' })}
          </span>
          <input
            className='md-pin md-pin--wide'
            disabled={!canEditPrice}
            placeholder='1-4,6-10'
            value={draft.peakHours}
            onChange={(event) => onPatch({ peakHours: event.target.value })}
          />
        </label>
        <label className='md-more__field'>
          <span className='md-cap'>
            {t(`${ns}.tier.peakMultiplier`, { defaultValue: '倍率 ×' })}
          </span>
          <input
            className='md-pin md-pin--wide'
            disabled={!canEditPrice}
            inputMode='decimal'
            placeholder='2'
            value={draft.peakMultiplier}
            onChange={(event) =>
              onPatch({ peakMultiplier: event.target.value })
            }
          />
        </label>
      </div>
      {contextEditor}
      {draft.billingMode === 'per_second' ? (
        <label className='md-more__field'>
          <span className='md-cap'>
            {t(`${ns}.tier.videoPricing`, { defaultValue: '视频价格 JSON' })}
          </span>
          <Textarea
            disabled={!canEditPrice}
            placeholder='{"resolution_second_usd":{"720p":0.05,"1080p":0.1}}'
            rows={3}
            value={draft.videoPricing}
            onChange={(event) => onPatch({ videoPricing: event.target.value })}
          />
        </label>
      ) : null}
    </div>
  );
}
