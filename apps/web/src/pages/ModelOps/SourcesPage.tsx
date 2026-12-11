import { Plus } from 'lucide-react';
import { Fragment, useMemo, useState } from 'react';
import {
  Navigate,
  useNavigate,
  useParams,
  useSearchParams,
} from 'react-router-dom';
import ChannelDialog from './ChannelDialog';
import { ChannelQuotaMonitorDialog } from './ChannelQuotaMonitorDialog';
import {
  formatLatency,
  formatRate,
  formatSpend,
  healthTone,
} from './formatters';
import { ModelOpsBars, emptyBuckets } from './healthBars';
import ModelOpsNav from './ModelOpsNav';
import { ObservationDialog } from './ObservationDialog';
import {
  formatRuntimeRates,
  hasConfiguredLimits,
  pacingStateLabel,
  pacingStateTone,
} from './quotaPacing';
import SourceDialog, {
  SOURCE_DIALOG_TABS,
  type SourceDialogTab,
} from './SourceDialog';
import { routeRoleLabel, sourceAdapterLabel } from './sourceStatus';
import { sourceTypeLabel } from './SourceTypeBadge';
import { Button } from '../../components/ui/button';
import ConsolePage from '../../components/ui/console-page';
import { deferUndoable, useUndoPending } from '../../components/ui/undo-toast';
import { API } from '../../helpers/api';
import {
  useChannelDetailQuery,
  useChannelsQuery,
} from '../../hooks/channels/useChannelsQuery';
import { useChannelLanesQuery } from '../../hooks/models/useModelOpsDimensions';
import {
  useModelOpsMutations,
  useModelOpsPoolsQuery,
  useModelOpsSourcesQuery,
  type ModelOpsSource,
} from '../../hooks/models/useModelOpsQuery';
import { unwrap } from '../../lib/api-error';
import type { TFunction } from 'i18next';
import './model-ops.css';
import './ledger.css';
import './source-pages.css';

const ns = 'page.console.modelOps';
const WINDOW_HOURS = 48;
const LIST = '/console/model-ops/sources';
const MODEL_ROWS = 4;

/** "$4,218" — whole dollars past a hundred, cents below. */

/** What the channel costs: its default percent of the official price, else
 *  the fixed price its own cost rows hold. */
export const channelCostLabel = (source: ModelOpsSource) => {
  if (source.cost_multiplier && source.cost_multiplier > 0) {
    return `${Math.round(source.cost_multiplier * 1000) / 10}%`;
  }
  if (source.cost_request_usd != null) return `$${source.cost_request_usd}`;
  if (source.cost_second_usd != null) return `$${source.cost_second_usd}/s`;
  if (source.cost_input_per_mtok != null) {
    return `$${source.cost_input_per_mtok} / $${source.cost_output_per_mtok ?? 0}`;
  }
  return '—';
};

const upstreamOf = (source: ModelOpsSource, t: TFunction) =>
  source.tag?.trim() ||
  t(`${ns}.supply.noUpstream`, { defaultValue: '未分组' });

type Issue = { text: string; tone: 'bad' | 'muted' | 'warn' };

/** The one thing a channel row asks the operator to look at, if any. */
const issueOf = (source: ModelOpsSource, t: TFunction): Issue | null => {
  if (source.status !== 1) {
    return {
      text: t(`${ns}.supply.issue.off`, { defaultValue: '已停用' }),
      tone: 'muted',
    };
  }
  if (source.needs_classification) {
    return {
      text: t(`${ns}.supply.issue.unclassified`, {
        defaultValue: '类型未填',
      }),
      tone: 'warn',
    };
  }
  const tone = healthTone(source.health, source.status);
  if (tone === 'bad' || tone === 'warn') {
    return {
      text: t(
        tone === 'bad' ? `${ns}.supply.issue.bad` : `${ns}.supply.issue.warn`,
        {
          defaultValue: tone === 'bad' ? '故障 · {{rate}}' : '波动 · {{rate}}',
          rate: formatRate(source.health.success_rate),
        },
      ),
      tone,
    };
  }
  if (source.observation?.models) {
    return {
      text: t(`${ns}.supply.issue.observing`, {
        count: source.observation.models,
        defaultValue: '{{count}} 个观察中',
      }),
      tone: 'muted',
    };
  }
  return null;
};

/** The expanded row: connection facts, then every model the channel serves
 *  with its role, 48 hours and latest rate. */
function ChannelDetailRow({
  onTest,
  onTestAll,
  source,
  t,
  testing,
}: {
  onTest: (model: string) => void;
  onTestAll: () => void;
  source: ModelOpsSource;
  t: TFunction;
  testing: boolean;
}) {
  const [showAll, setShowAll] = useState(false);
  const names = useMemo(() => source.model_names || [], [source.model_names]);
  const pools = useModelOpsPoolsQuery(names).data;
  const detail = useChannelDetailQuery(source.id, true).data;
  const mapping = useMemo(() => {
    try {
      return detail?.model_mapping
        ? (JSON.parse(detail.model_mapping) as Record<string, string>)
        : {};
    } catch {
      return {};
    }
  }, [detail?.model_mapping]);
  const shown = showAll ? names : names.slice(0, MODEL_ROWS);
  const keyLabel = source.key_fingerprint
    ? `sk-••••${source.key_fingerprint}`
    : '—';

  return (
    <tr className='sp-detail'>
      <td colSpan={9}>
        <div className='sp-facts'>
          <span>
            {t(`${ns}.supply.protocol`, { defaultValue: '协议' })}{' '}
            <b>{sourceAdapterLabel(source, t)}</b>
          </span>
          <span>
            {t(`${ns}.supply.address`, { defaultValue: '地址' })}{' '}
            <b className='sp-mono'>{source.endpoint || '—'}</b>
          </span>
          <span>
            Key <b className='sp-mono'>{keyLabel}</b>
          </span>
          <span className='sp-grow' />
          <Button
            loading={testing}
            size='sm'
            variant='secondary'
            onClick={onTestAll}
          >
            {t(`${ns}.supply.testAll`, { defaultValue: '全部测试' })}
          </Button>
        </div>
        <table className='sp-models'>
          <thead>
            <tr>
              <th>{t(`${ns}.supply.colModel`, { defaultValue: '模型' })}</th>
              <th>{t(`${ns}.supply.colRole`, { defaultValue: '角色' })}</th>
              <th>
                {t(`${ns}.supply.col48h`, { defaultValue: '近 48 小时' })}
              </th>
              <th>
                {t(`${ns}.supply.colRate`, {
                  defaultValue: '成功率 · 延迟',
                })}
              </th>
              <th aria-label={t('common.actions', { defaultValue: '操作' })} />
            </tr>
          </thead>
          <tbody>
            {shown.map((name) => {
              const entries = pools?.[name]?.[source.lane] || [];
              const entry = entries.find(
                (item) => String(item.channel_id) === String(source.id),
              );
              const tone = entry ? healthTone(entry.health) : 'idle';
              const upstream = mapping[name];
              return (
                <tr key={name}>
                  <td>
                    <div className='sp-mono sp-ink'>{name}</div>
                    {upstream && upstream !== name ? (
                      <div className='sp-mono sp-sub'>
                        {t(`${ns}.supply.upstreamName`, {
                          defaultValue: '上游叫 {{name}}',
                          name: upstream,
                        })}
                      </div>
                    ) : null}
                  </td>
                  <td>{entry ? routeRoleLabel(entries, entry, t) : '—'}</td>
                  <td>
                    <ModelOpsBars
                      buckets={
                        entry?.health.buckets?.length
                          ? entry.health.buckets
                          : emptyBuckets(WINDOW_HOURS)
                      }
                      height={16}
                      label={name}
                      probed={
                        entry?.health.source === 'probe'
                          ? entry.observation
                            ? 'observing'
                            : 'idle'
                          : undefined
                      }
                    />
                  </td>
                  <td className={`sp-mono${tone === 'bad' ? ' is-bad' : ''}`}>
                    {entry
                      ? `${formatRate(entry.health.success_rate)} · ${formatLatency(entry.health.avg_latency_ms)}`
                      : '—'}
                  </td>
                  <td className='sp-end'>
                    <Button
                      size='sm'
                      variant='soft'
                      onClick={() => onTest(name)}
                    >
                      {t(`${ns}.supply.test`, { defaultValue: '测试' })}
                    </Button>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
        {names.length > MODEL_ROWS ? (
          <button
            className='sp-more'
            type='button'
            onClick={() => setShowAll((value) => !value)}
          >
            {showAll
              ? t(`${ns}.supply.collapse`, { defaultValue: '收起' })
              : t(`${ns}.supply.expandModels`, {
                  count: names.length - MODEL_ROWS,
                  defaultValue: '··· 展开其余 {{count}} 个模型',
                })}
          </button>
        ) : null}
      </td>
    </tr>
  );
}

/**
 * 模型与供应 · 渠道 — every channel, grouped under its upstream. A row opens
 * in place to show its models; 编辑 and 复制 open the channel dialog over
 * the list.
 */
export default function SourcesPage() {
  const { id: activeId = '' } = useParams();
  const [searchParams, setSearchParams] = useSearchParams();
  const navigate = useNavigate();
  const channels = useChannelsQuery();
  const { t } = channels;
  const sourcesQuery = useModelOpsSourcesQuery('', WINDOW_HOURS);
  const ops = useModelOpsMutations(t);
  const lanes = useChannelLanesQuery().data ?? [];
  const [openId, setOpenId] = useState<string | null>(null);
  const [observed, setObserved] = useState<ModelOpsSource | null>(null);
  const [monitorSource, setMonitorSource] = useState<ModelOpsSource | null>(
    null,
  );
  const [pacingOnly, setPacingOnly] = useState(false);
  const [testingId, setTestingId] = useState<string | null>(null);

  const undoPending = useUndoPending();
  const sources = useMemo(
    () =>
      (sourcesQuery.data?.items || []).filter(
        (source) => !undoPending.has(`channel:${String(source.id)}`),
      ),
    [sourcesQuery.data?.items, undoPending],
  );

  const pacingSources = useMemo(
    () => sources.filter((source) => hasConfiguredLimits(source.quota_runtime)),
    [sources],
  );

  const visibleSources = useMemo(
    () => (pacingOnly ? pacingSources : sources),
    [pacingOnly, pacingSources, sources],
  );

  const groups = useMemo(() => {
    const map = new Map<string, ModelOpsSource[]>();
    for (const source of visibleSources) {
      const key = upstreamOf(source, t);
      map.set(key, [...(map.get(key) || []), source]);
    }
    return [...map.entries()]
      .map(([name, items]) => ({
        hasSpend: items.some((item) => Boolean(item.spend?.cost_sample_count)),
        items,
        name,
        spend: items.reduce(
          (sum, item) => sum + (item.spend?.upstream_cost_usd || 0),
          0,
        ),
      }))
      .sort((a, b) => b.spend - a.spend || a.name.localeCompare(b.name));
  }, [t, visibleSources]);

  const totals = useMemo(() => {
    let spend = 0;
    let amount = 0;
    let gross = 0;
    for (const source of sources) {
      spend += source.spend?.upstream_cost_usd || 0;
      amount += source.spend?.amount_usd || 0;
      gross += source.spend?.gross_margin_usd || 0;
    }
    return {
      bad: sources.filter(
        (source) => source.status === 1 && healthTone(source.health) === 'bad',
      ).length,
      margin: amount > 0 ? gross / amount : null,
      observing: sources.reduce(
        (sum, source) => sum + (source.observation?.routes || 0),
        0,
      ),
      fallbacks24h: sources.reduce(
        (sum, source) => sum + (source.quota_runtime?.fallback_count_24h || 0),
        0,
      ),
      /* Absent when the usage store did not answer: show "—", not $0. */
      spend: sources.some((source) => source.spend) ? spend : null,
    };
  }, [sources]);

  const laneName = (slug: string) =>
    slug === 'stable'
      ? t(`${ns}.supply.lane.stable`, { defaultValue: '稳定' })
      : slug === 'agent'
        ? t(`${ns}.supply.lane.agent`, { defaultValue: 'Agent' })
        : lanes.find((lane) => lane.slug === slug)?.name || slug;

  const testModel = async (source: ModelOpsSource, model: string) => {
    await API.get(
      `/api/channel/test/${source.id}?model=${encodeURIComponent(model)}`,
    );
    ops.invalidate();
  };
  const testAll = async (source: ModelOpsSource) => {
    setTestingId(source.id);
    try {
      for (const model of source.model_names || []) {
        await API.get(
          `/api/channel/test/${source.id}?model=${encodeURIComponent(model)}`,
          { skipErrorHandler: true },
        ).catch(() => undefined);
      }
    } finally {
      setTestingId(null);
      ops.invalidate();
    }
  };

  const closeDialog = () => navigate(LIST);
  const copyOf = searchParams.get('copy');
  const legacySource = searchParams.get('source');
  if (!activeId && searchParams.get('new') === '1') {
    return <Navigate replace to={`${LIST}/new`} />;
  }
  if (!activeId && legacySource) {
    return <Navigate replace to={`${LIST}/${legacySource}`} />;
  }

  /* 全部设置: the full form, for the fields the channel dialog leaves out. */
  const rawTab = searchParams.get('tab') as SourceDialogTab | null;
  const fullForm = Boolean(rawTab && SOURCE_DIALOG_TABS.includes(rawTab));
  const activeSource =
    activeId && activeId !== 'new'
      ? (sources.find((item) => String(item.id) === activeId) ?? null)
      : null;

  return (
    <ConsolePage
      appearance='review'
      className='model-ops-page--compact sp-page'
      title={t(`${ns}.title`, { defaultValue: '模型与供应' })}
      tabs={<ModelOpsNav t={t} />}
      actions={
        <Button
          size='sm'
          variant='primary'
          onClick={() => navigate(`${LIST}/new`)}
        >
          <Plus size={14} />
          {t(`${ns}.supply.create`, { defaultValue: '新建渠道' })}
        </Button>
      }
    >
      <div className='sp-stats'>
        <span>
          {t(`${ns}.supply.stat.spend`, { defaultValue: '7 天花费' })}{' '}
          <b className='sp-mono'>
            {totals.spend === null ? '—' : formatSpend(totals.spend)}
          </b>
        </span>
        <span>
          {t(`${ns}.supply.stat.margin`, { defaultValue: '毛利' })}{' '}
          <b className='sp-mono'>
            {totals.margin === null ? '—' : formatRate(totals.margin)}
          </b>
        </span>
        <span>
          {t(`${ns}.supply.stat.bad`, { defaultValue: '故障渠道' })}{' '}
          <b className={`sp-mono${totals.bad ? ' is-bad' : ''}`}>
            {totals.bad}
          </b>
        </span>
        <span>
          {t(`${ns}.supply.stat.observing`, { defaultValue: '观察中' })}{' '}
          <b className='sp-mono'>{totals.observing}</b>
        </span>
        {pacingSources.length > 0 ? (
          <>
            <span>
              {t(`${ns}.supply.quota.statFallbacks`, {
                defaultValue: '今日限流转备用',
              })}{' '}
              <b className='sp-mono'>{totals.fallbacks24h}</b>
            </span>
            <span className='sp-grow' />
            <div className='qp-seg' role='tablist'>
              <button
                aria-selected={!pacingOnly}
                className={`qp-seg__btn${!pacingOnly ? ' is-active' : ''}`}
                role='tab'
                type='button'
                onClick={() => setPacingOnly(false)}
              >
                {t(`${ns}.supply.quota.filterAll`, {
                  count: sources.length,
                  defaultValue: '全部 ({{count}})',
                })}
              </button>
              <button
                aria-selected={pacingOnly}
                className={`qp-seg__btn${pacingOnly ? ' is-active' : ''}`}
                role='tab'
                type='button'
                onClick={() => setPacingOnly(true)}
              >
                {t(`${ns}.supply.quota.filterPacing`, {
                  count: pacingSources.length,
                  defaultValue: '已启配额调速 ({{count}})',
                })}
              </button>
            </div>
          </>
        ) : null}
      </div>

      <div className='sp-card'>
        <table className='sp-table'>
          <thead>
            <tr>
              <th className='sp-col-name'>
                {t(`${ns}.supply.colChannel`, { defaultValue: '渠道' })}
              </th>
              <th>
                {t(`${ns}.supply.colSourceLane`, {
                  defaultValue: '类型 · 线路',
                })}
              </th>
              <th>{t(`${ns}.supply.colCost`, { defaultValue: '成本' })}</th>
              <th>{t(`${ns}.supply.colModels`, { defaultValue: '模型' })}</th>
              <th>
                {t(`${ns}.supply.quota.colRates`, {
                  defaultValue: '并发 · RPM · TPM',
                })}
              </th>
              <th>
                {t(`${ns}.supply.quota.colUsage`, {
                  defaultValue: '配额用量',
                })}
              </th>
              <th>
                {t(`${ns}.supply.colIssue`, { defaultValue: '需要处理' })}
              </th>
              <th className='sp-end'>
                {t(`${ns}.supply.colSpend`, { defaultValue: '7 天花费' })}
              </th>
              <th aria-label={t('common.actions', { defaultValue: '操作' })} />
            </tr>
          </thead>
          <tbody>
            {sourcesQuery.isLoading ? (
              <tr>
                <td className='sp-empty' colSpan={9}>
                  {t(`${ns}.supply.loading`, { defaultValue: '正在读取渠道' })}
                </td>
              </tr>
            ) : visibleSources.length === 0 ? (
              <tr>
                <td className='sp-empty' colSpan={9}>
                  {t(`${ns}.supply.empty`, { defaultValue: '还没有渠道' })}
                </td>
              </tr>
            ) : (
              groups.map((group) => (
                <Fragment key={group.name}>
                  <tr className='sp-group'>
                    <td colSpan={9}>
                      <b>{group.name}</b>
                      <span>
                        {t(`${ns}.supply.groupMeta`, {
                          count: group.items.length,
                          defaultValue: '{{count}} 个渠道 · 7 天 {{spend}}',
                          spend: group.hasSpend
                            ? formatSpend(group.spend)
                            : '—',
                        })}
                      </span>
                    </td>
                  </tr>
                  {group.items.map((source) => {
                    const open = openId === source.id;
                    const issue = issueOf(source, t);
                    const toggle = () => setOpenId(open ? null : source.id);
                    return (
                      <Fragment key={source.id}>
                        <tr
                          aria-expanded={open}
                          className={`sp-row${open ? ' is-open' : ''}`}
                          tabIndex={0}
                          onClick={(event) => {
                            if ((event.target as HTMLElement).closest('button'))
                              return;
                            toggle();
                          }}
                          onKeyDown={(event) => {
                            if (
                              event.target === event.currentTarget &&
                              (event.key === 'Enter' || event.key === ' ')
                            ) {
                              event.preventDefault();
                              toggle();
                            }
                          }}
                        >
                          <td className='sp-col-name'>
                            <span aria-hidden='true' className='sp-caret'>
                              {open ? '▾' : '▸'}
                            </span>
                            <span className='sp-ink sp-strong'>
                              {source.name}
                            </span>
                          </td>
                          <td>
                            <span className='sp-chips'>
                              <span className='sp-chip'>
                                {sourceTypeLabel(source.source_type, t)}
                              </span>
                              <span
                                className={`sp-chip${source.lane === 'stable' ? ' is-ink' : ''}`}
                              >
                                {laneName(source.lane)}
                              </span>
                            </span>
                          </td>
                          <td className='sp-mono'>
                            {channelCostLabel(source)}
                          </td>
                          <td className='sp-mono'>{source.model_count}</td>
                          <td className='sp-mono'>
                            {hasConfiguredLimits(source.quota_runtime) ? (
                              <div className='qp-cell-quota'>
                                <span>
                                  {formatRuntimeRates(
                                    source.quota_runtime,
                                    t(`${ns}.supply.quota.unlimited`, {
                                      defaultValue: '不限',
                                    }),
                                  )}
                                </span>
                                {source.quota_runtime?.shared_limit_group ? (
                                  <span
                                    className='qp-muted'
                                    style={{ fontSize: 11 }}
                                  >
                                    {source.quota_runtime.shared_limit_group}
                                  </span>
                                ) : null}
                              </div>
                            ) : (
                              <span className='qp-muted'>—</span>
                            )}
                          </td>
                          <td>
                            {hasConfiguredLimits(source.quota_runtime) ? (
                              <button
                                className='qp-cell-quota__btn'
                                title={
                                  source.quota_runtime?.status_stale
                                    ? source.quota_runtime.status_error ||
                                      t(`${ns}.supply.quota.statusStale`, {
                                        defaultValue: '状态源失联',
                                      })
                                    : undefined
                                }
                                type='button'
                                onClick={() => setMonitorSource(source)}
                              >
                                <div className='qp-cell-quota__top'>
                                  <span className='qp-inline-group'>
                                    <span
                                      className={`qp-dot qp-dot--${
                                        source.quota_runtime?.status_stale
                                          ? 'bad'
                                          : source.quota_runtime
                                                ?.cooldown_until &&
                                              source.quota_runtime
                                                .cooldown_until *
                                                1000 >
                                                Date.now()
                                            ? 'warn'
                                            : pacingStateTone(
                                                source.quota_runtime
                                                  ?.pacing_state,
                                              )
                                      }`}
                                    />
                                    <span>
                                      {source.quota_runtime?.status_stale
                                        ? t(`${ns}.supply.quota.statusStale`, {
                                            defaultValue: '状态源失联',
                                          })
                                        : source.quota_runtime
                                              ?.cooldown_until &&
                                            source.quota_runtime
                                              .cooldown_until *
                                              1000 >
                                              Date.now()
                                          ? t(
                                              `${ns}.supply.quota.cooldownShort`,
                                              {
                                                defaultValue: '429 冷却',
                                              },
                                            )
                                          : source.quota_runtime?.pacing_enabled
                                            ? pacingStateLabel(
                                                source.quota_runtime
                                                  .pacing_state,
                                                t,
                                              )
                                            : t(`${ns}.supply.quota.payg`, {
                                                defaultValue: '按量',
                                              })}
                                    </span>
                                  </span>
                                  <span className='qp-mono qp-muted'>
                                    {source.quota_runtime?.pacing_enabled &&
                                    source.quota_runtime.used_percent != null
                                      ? `${Math.round(source.quota_runtime.used_percent)}%`
                                      : '—'}
                                  </span>
                                </div>
                                {source.quota_runtime?.pacing_enabled ? (
                                  <div className='qp-progress'>
                                    <div
                                      className={`qp-progress__fill${
                                        (source.quota_runtime.used_percent ??
                                          0) >= 99
                                          ? ' qp-progress__fill--bad'
                                          : (source.quota_runtime
                                                .used_percent ?? 0) >= 80
                                            ? ' qp-progress__fill--ink'
                                            : ''
                                      }`}
                                      style={{
                                        width: `${Math.min(100, Math.max(0, Math.round(source.quota_runtime.used_percent ?? 0)))}%`,
                                      }}
                                    />
                                  </div>
                                ) : null}
                              </button>
                            ) : (
                              <span className='qp-muted'>—</span>
                            )}
                          </td>
                          <td className={issue ? `is-${issue.tone}` : ''}>
                            {issue &&
                            source.observation?.models &&
                            issue.tone === 'muted' &&
                            source.status === 1 ? (
                              <button
                                className='sp-link'
                                type='button'
                                onClick={() => setObserved(source)}
                              >
                                {issue.text}
                              </button>
                            ) : (
                              issue?.text
                            )}
                          </td>
                          <td className='sp-mono sp-end'>
                            {source.spend &&
                            (source.spend.cost_sample_count > 0 ||
                              source.spend.request_count === 0)
                              ? formatSpend(source.spend.upstream_cost_usd)
                              : '—'}
                          </td>
                          <td className='sp-end'>
                            <span className='sp-actions'>
                              <Button
                                size='sm'
                                variant='soft'
                                onClick={() =>
                                  navigate(`${LIST}/new?copy=${source.id}`)
                                }
                              >
                                {t(`${ns}.supply.copy`, {
                                  defaultValue: '复制',
                                })}
                              </Button>
                              <Button
                                size='sm'
                                variant='soft'
                                onClick={() => navigate(`${LIST}/${source.id}`)}
                              >
                                {t(`${ns}.supply.edit`, {
                                  defaultValue: '编辑',
                                })}
                              </Button>
                            </span>
                          </td>
                        </tr>
                        {open ? (
                          <ChannelDetailRow
                            source={source}
                            t={t}
                            testing={testingId === source.id}
                            onTest={(model) => void testModel(source, model)}
                            onTestAll={() => void testAll(source)}
                          />
                        ) : null}
                      </Fragment>
                    );
                  })}
                </Fragment>
              ))
            )}
          </tbody>
        </table>
      </div>

      {activeId && fullForm ? (
        <SourceDialog
          channels={channels}
          hasNext={false}
          hasPrev={false}
          isSourcesLoading={sourcesQuery.isLoading}
          source={activeSource}
          sourceId={activeId}
          tab={rawTab as SourceDialogTab}
          onClose={closeDialog}
          onCreated={() => {
            void sourcesQuery.refetch();
            closeDialog();
          }}
          onNext={() => undefined}
          onPrev={() => undefined}
          onSaved={() => {
            void sourcesQuery.refetch();
            closeDialog();
          }}
          onTabChange={(next) => {
            const params = new URLSearchParams(searchParams);
            params.set('tab', next);
            setSearchParams(params, { replace: true });
          }}
        />
      ) : activeId ? (
        <ChannelDialog
          channels={channels}
          copyOf={activeId === 'new' ? copyOf : null}
          lanes={lanes}
          source={activeSource}
          sourceId={activeId === 'new' ? null : activeId}
          sources={sources}
          onClose={closeDialog}
          onDeleted={(source) => {
            const path = `/api/channel/${source.id}/`;
            closeDialog();
            deferUndoable({
              keys: [`channel:${String(source.id)}`],
              message: t('undo.channel.deleted', {
                defaultValue: '已删除 {{name}}',
                name: source.name,
              }),
              restored: t('undo.channel.restored', {
                defaultValue: '已恢复 {{name}}',
                name: source.name,
              }),
              failed: t('undo.channel.failed', {
                defaultValue: '没删成，{{name}} 已放回',
                name: source.name,
              }),
              commit: async () =>
                unwrap(await API.delete(path, { skipErrorHandler: true })),
              keepalive: { method: 'DELETE', path },
              onCommitted: channels.refresh,
            });
          }}
          onFullForm={() => navigate(`${LIST}/${activeId}?tab=connection`)}
          onSaved={() => {
            void sourcesQuery.refetch();
            closeDialog();
          }}
        />
      ) : null}

      <ChannelQuotaMonitorDialog
        source={monitorSource}
        onClose={() => setMonitorSource(null)}
      />

      <ObservationDialog
        busy={
          ops.goLiveSourceMutation.isPending ||
          ops.removeWatchedModelsMutation.isPending
        }
        source={observed}
        t={t}
        onGoLive={async (models) => {
          if (!observed) return;
          await ops.goLiveSourceMutation.mutateAsync({
            models,
            source: observed,
          });
          if (models.length >= (observed.observation?.routes ?? 0)) {
            setObserved(null);
          }
        }}
        onOpenChange={(openState) => {
          if (
            !openState &&
            !ops.goLiveSourceMutation.isPending &&
            !ops.removeWatchedModelsMutation.isPending
          )
            setObserved(null);
        }}
        onRemove={async (models) => {
          if (!observed) return;
          await ops.removeWatchedModelsMutation.mutateAsync({
            models,
            source: observed,
          });
          if (models.length >= (observed.observation?.routes ?? 0)) {
            setObserved(null);
          }
        }}
      />
    </ConsolePage>
  );
}
