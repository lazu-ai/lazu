import {
  Plus,
  ChevronRight,
  ChevronDown,
  Route,
  Columns3,
  SlidersHorizontal,
  Search,
  Ellipsis,
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  Check,
  Layers3,
} from 'lucide-react';
import { Fragment, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Link,
  Navigate,
  useNavigate,
  useParams,
  useSearchParams,
} from 'react-router-dom';
import {
  ChannelActions,
  ChannelId,
  logPath,
  useChannelPools,
  type ChannelAction,
} from './ChannelActions';
import ChannelDialog from './ChannelDialog';
import {
  channelCostLabel,
  channelState,
  channelStates,
  matchesChannel,
  logChannelId,
  limited,
  summarizeModelBrands,
  usageLines,
  usagePressure,
} from './channelInventory';
import { ChannelQuotaMonitorDialog } from './ChannelQuotaMonitorDialog';
import {
  formatLatency,
  formatShare,
  formatTtft,
  formatRate,
  formatSpend,
  healthTone,
} from './formatters';
import { ModelOpsBars, emptyBuckets } from './healthBars';
import ModelOpsNav from './ModelOpsNav';
import { ObservationDialog } from './ObservationDialog';
import SourceDialog, {
  SOURCE_DIALOG_TABS,
  type SourceDialogTab,
} from './SourceDialog';
import { routeRoleLabel, sourceAdapterLabel } from './sourceStatus';
import { sourceTypeLabel } from './SourceTypeBadge';
import { Button } from '../../components/ui/button';
import ConsolePage from '../../components/ui/console-page';
import {
  DropdownMenu,
  DropdownMenuTrigger,
  DropdownMenuContent,
  DropdownMenuItem,
} from '../../components/ui/dropdown-menu';
import { Input } from '../../components/ui/input';
import { Pagination } from '../../components/ui/pagination';
import { PendingBlock } from '../../components/ui/pending';
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '../../components/ui/popover';
import { resolveProviderBrand } from '../../components/ui/provider-brands';
import { ProviderLogo } from '../../components/ui/provider-icons';
import { Select } from '../../components/ui/select';
import { Switch } from '../../components/ui/switch';
import { deferUndoable, useUndoPending } from '../../components/ui/undo-toast';
import { API } from '../../helpers/api';
import {
  useChannelDetailQuery,
  useChannelsQuery,
} from '../../hooks/channels/useChannelsQuery';
import { useDelayedReveal } from '../../hooks/common/useDelayedReveal';
import { useChannelLanesQuery } from '../../hooks/models/useModelOpsDimensions';
import {
  useModelOpsMutations,
  useModelOpsSourcesQuery,
  type ModelOpsSource,
} from '../../hooks/models/useModelOpsQuery';
import { errorMessage, readApiError, unwrap } from '../../lib/api-error';
import type { TFunction } from 'i18next';
import './model-ops.css';
import './ledger.css';
import './source-pages.css';

const ns = 'page.console.modelOps';
const WINDOW_HOURS = 48;
const LIST = '/console/model-ops/sources';
const MODEL_ROWS = 4;

type InlineProbeState =
  | { status: 'running' }
  | { status: 'ok'; detail: string }
  | { status: 'skip'; detail: string }
  | { status: 'fail'; detail: string };

const upstreamOf = (source: ModelOpsSource, t: TFunction) =>
  source.tag?.trim() ||
  t(`${ns}.supply.noUpstream`, { defaultValue: '未分组' });

/** Single-line author logo aggregation for the Models column so channels with
 *  30+ models stay crisp without wrapping or overflowing. */
function ModelMakerPills({ source }: { source: ModelOpsSource }) {
  const { groups, unknownCount, total } = useMemo(
    () => summarizeModelBrands(source.model_names, source.model_count),
    [source.model_names, source.model_count],
  );
  if (!total) return <span className='sp-mcount'>0</span>;
  if (!groups.length) return <span className='sp-mcount'>{total}</span>;
  if (groups.length === 1 && unknownCount === 0) {
    const only = groups[0];
    return (
      <span className='sp-maker-pills'>
        <span className='sp-mpill'>
          <ProviderLogo brand={only.brand} decorative size={14} />
          <span>{only.brand.companyName}</span>
          <b>{only.count}</b>
        </span>
      </span>
    );
  }
  const shown = groups.slice(0, 3);
  const shownSum = shown.reduce((sum, item) => sum + item.count, 0);
  const rest = total - shownSum;
  return (
    <span className='sp-maker-pills' title={`${total}`}>
      {shown.map((item) => (
        <span
          className='sp-mpill'
          key={item.brand.id}
          title={`${item.brand.companyName}: ${item.count}`}
        >
          <ProviderLogo brand={item.brand} decorative size={14} />
          <b>{item.count}</b>
        </span>
      ))}
      {rest > 0 ? <span className='sp-mcount'>+{rest}</span> : null}
    </span>
  );
}

/** Detached elevated pure-white card for an expanded channel (Channels A):
 *  zero grey inset well, inline model filter, and real per-model test feedback. */
function DetachedChannelCard({
  inline = false,
  laneLabel,
  onCollapse,
  onEdit,
  onMonitor,
  onObserve,
  onRefresh,
  onRoute,
  onStatus,
  onTestAll,
  renderMoreMenu,
  source,
  t,
}: {
  inline?: boolean;
  laneLabel: string;
  onCollapse: () => void;
  onEdit: () => void;
  onMonitor: () => void;
  onObserve: () => void;
  onRefresh: () => void;
  onRoute: (model: string) => void;
  onStatus: () => void;
  onTestAll: () => void;
  renderMoreMenu: (s: ModelOpsSource) => JSX.Element;
  source: ModelOpsSource;
  t: TFunction;
}) {
  const [showAll, setShowAll] = useState(false);
  const [modelQuery, setModelQuery] = useState('');
  const [roleFilter, setRoleFilter] = useState<'all' | 'primary' | 'backup'>(
    'all',
  );
  const [probes, setProbes] = useState<Record<string, InlineProbeState>>({});

  const names = useMemo(() => source.model_names || [], [source.model_names]);
  const { data: pools, pending, error, retry } = useChannelPools(names);
  const reveal = useDelayedReveal(pending);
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

  const roleOf = (name: string) => {
    const entries = pools?.[name]?.[source.lane] || [];
    const entry = entries.find(
      (item) => String(item.channel_id) === String(source.id),
    );
    return { entries, entry, role: entry?.role || 'primary' };
  };

  const roleCounts = useMemo(() => {
    let primary = 0;
    let backup = 0;
    for (const name of names) {
      const entries = pools?.[name]?.[source.lane] || [];
      const entry = entries.find(
        (item) => String(item.channel_id) === String(source.id),
      );
      if (entry?.role === 'backup') backup += 1;
      else primary += 1;
    }
    return { all: names.length, primary, backup };
  }, [names, pools, source.id, source.lane]);

  const filteredNames = useMemo(() => {
    const term = modelQuery.trim().toLowerCase();
    return names.filter((name) => {
      if (term) {
        const up = mapping[name] || '';
        if (
          !name.toLowerCase().includes(term) &&
          !up.toLowerCase().includes(term)
        )
          return false;
      }
      if (roleFilter === 'all') return true;
      const entries = pools?.[name]?.[source.lane] || [];
      const entry = entries.find(
        (item) => String(item.channel_id) === String(source.id),
      );
      const isBackup = entry?.role === 'backup';
      return roleFilter === 'backup' ? isBackup : !isBackup;
    });
  }, [mapping, modelQuery, names, pools, roleFilter, source.id, source.lane]);

  const shown =
    showAll || modelQuery.trim()
      ? filteredNames
      : filteredNames.slice(0, MODEL_ROWS);
  const hiddenCount = filteredNames.length - shown.length;
  const keyLabel = source.key_fingerprint
    ? `sk-••••${source.key_fingerprint}`
    : '—';
  const lines = usageLines(source.quota_runtime, t);
  const state = channelState(source);

  const runInlineProbe = async (modelName: string) => {
    setProbes((prev) => ({ ...prev, [modelName]: { status: 'running' } }));
    try {
      const data = unwrap<{ skipped?: boolean; time: number }>(
        await API.get('/api/channel/test/' + source.id, {
          params: { model: modelName },
          skipErrorHandler: true,
        }),
      );
      setProbes((prev) => ({
        ...prev,
        [modelName]: data.skipped
          ? {
              status: 'skip',
              detail: t(`${ns}.supply.inventory.skipped`, {
                defaultValue: '已跳过',
              }),
            }
          : { status: 'ok', detail: formatLatency(data.time * 1000) },
      }));
      onRefresh();
    } catch (err) {
      const info = readApiError(err);
      const detailText = [
        info.details.status ? `HTTP ${info.details.status}` : '',
        errorMessage(err),
        info.requestId,
      ]
        .filter(Boolean)
        .join(' · ');
      setProbes((prev) => ({
        ...prev,
        [modelName]: { status: 'fail', detail: detailText },
      }));
    }
  };

  return (
    <section
      aria-label={source.name}
      className={
        'sp-detached sp-detail' + (inline ? ' sp-detached--inline' : '')
      }
    >
      <div className='sp-detached__head sp-row is-open'>
        <div className='sp-detached__title'>
          <button
            aria-expanded='true'
            className='sp-plain sp-detached__toggle'
            type='button'
            onClick={onCollapse}
          >
            <ChevronDown size={15} />
            <strong>{source.name}</strong>
          </button>
          <ChannelId source={source} />
          <span
            className={'sp-chip' + (source.lane === 'stable' ? ' is-ink' : '')}
          >
            {laneLabel}
          </span>
          <span className='sp-detached__meta'>
            <span>{source.tag || upstreamOf(source, t)}</span>
            <span>·</span>
            <span className='sp-inline-dot'>
              <span className={'sp-dot is-' + state} />
              <span className='sp-mono'>
                {formatRate(source.health.success_rate)}
              </span>
            </span>
            {lines[0] ? (
              <>
                <span>·</span>
                <span className='sp-mono'>{lines[0]}</span>
              </>
            ) : null}
            {!!source.observation?.models && (
              <>
                <span>·</span>
                <button className='sp-link' type='button' onClick={onObserve}>
                  {t(`${ns}.supply.issue.observing`, {
                    count: source.observation.models,
                  })}
                </button>
              </>
            )}
          </span>
        </div>
        <div className='sp-actions'>
          <Switch
            aria-label={
              source.status === 1
                ? t(`${ns}.supply.inventory.disable`)
                : t(`${ns}.supply.inventory.enable`)
            }
            checked={source.status === 1}
            onCheckedChange={onStatus}
          />
          <Button size='sm' variant='ghost' onClick={onMonitor}>
            {t(`${ns}.supply.inventory.limits`)}
          </Button>
          <Button
            disabled={!names.length}
            size='sm'
            variant='secondary'
            onClick={onTestAll}
          >
            {t(`${ns}.supply.testAll`, { defaultValue: '全部测试' })}
          </Button>
          <Button size='sm' variant='secondary' onClick={onEdit}>
            {t(`${ns}.supply.edit`)}
          </Button>
          {renderMoreMenu(source)}
        </div>
      </div>

      <div className='sp-detached__tools'>
        <div className='sp-detached__filters'>
          {names.length > 1 && (
            <div className='sp-search sp-search--compact'>
              <Search size={13} />
              <Input
                aria-label={t(`${ns}.supply.inventory.searchModels`, {
                  count: names.length,
                  defaultValue: '搜索这 {{count}} 个模型…',
                })}
                placeholder={t(`${ns}.supply.inventory.searchModels`, {
                  count: names.length,
                  defaultValue: '搜索这 {{count}} 个模型…',
                })}
                type='search'
                value={modelQuery}
                onChange={(e) => setModelQuery(e.target.value)}
              />
            </div>
          )}
          {names.length > 1 && (
            <div className='sp-seg' role='group'>
              {(
                [
                  ['all', t(`${ns}.supply.inventory.all`), roleCounts.all],
                  [
                    'primary',
                    t(`${ns}.supply.inventory.rolePrimary`, {
                      defaultValue: '主用',
                    }),
                    roleCounts.primary,
                  ],
                  [
                    'backup',
                    t(`${ns}.supply.inventory.roleBackup`, {
                      defaultValue: '备用',
                    }),
                    roleCounts.backup,
                  ],
                ] as const
              ).map(([key, label, cnt]) => (
                <button
                  aria-pressed={roleFilter === key}
                  className={
                    'sp-seg__item' + (roleFilter === key ? ' is-on' : '')
                  }
                  key={key}
                  type='button'
                  onClick={() => setRoleFilter(key)}
                >
                  <span>{label}</span>
                  <span className='sp-seg__cnt'>{cnt}</span>
                </button>
              ))}
            </div>
          )}
        </div>
        <div className='sp-detached__facts sp-mono'>
          <span>{sourceAdapterLabel(source, t)}</span>
          {source.endpoint ? (
            <>
              <span>·</span>
              <span>{source.endpoint}</span>
            </>
          ) : null}
          <span>·</span>
          <span>{keyLabel}</span>
        </div>
      </div>

      {error && (
        <div className='sp-detached__alert'>
          <Button size='sm' variant='secondary' onClick={retry}>
            {t('common.retry')}
          </Button>
        </div>
      )}
      {reveal && pending && (
        <div className='sp-detached__alert'>
          <PendingBlock height={32} />
        </div>
      )}

      {!names.length ? (
        <div className='sp-detached__empty'>
          {t(`${ns}.supply.inventory.noModels`)}
        </div>
      ) : !filteredNames.length ? (
        <div className='sp-detached__empty'>
          {t(`${ns}.supply.inventory.noMatches`)}
        </div>
      ) : (
        <div className='sp-scroll'>
          <table className='sp-models sp-models--detached'>
            <thead>
              <tr>
                <th>{t(`${ns}.supply.colModel`, { defaultValue: '模型' })}</th>
                <th>{t(`${ns}.supply.colRole`, { defaultValue: '角色' })}</th>
                <th>
                  {t(`${ns}.supply.col48h`, { defaultValue: '近 48 小时' })}
                </th>
                <th className='sp-end'>
                  {t(`${ns}.supply.colRequests`, { defaultValue: '请求' })}
                </th>
                <th className='sp-end'>
                  {t(`${ns}.supply.colSuccess`, { defaultValue: '成功率' })}
                </th>
                <th className='sp-end'>TTFT P50 / P95</th>
                <th className='sp-end'>
                  {t(`${ns}.supply.colSpeed`, { defaultValue: '输出速度' })}
                </th>
                <th className='sp-end'>
                  {t(`${ns}.supply.colInterrupted`, {
                    defaultValue: '中断率',
                  })}
                </th>
                <th className='sp-end'>
                  {t('common.actions', { defaultValue: '操作' })}
                </th>
              </tr>
            </thead>
            <tbody>
              {shown.map((name) => {
                const { entries, entry } = roleOf(name);
                const tone = entry ? healthTone(entry.health) : 'idle';
                const upstream = mapping[name];
                const brand = resolveProviderBrand({ id: name });
                const probe = probes[name];
                return (
                  <tr
                    className={probe?.status === 'fail' ? 'is-row-err' : ''}
                    key={name}
                  >
                    <td>
                      <div className='sp-model-cell'>
                        {brand.logoSrc && (
                          <ProviderLogo brand={brand} decorative size={20} />
                        )}
                        <div className='sp-model-cell__text'>
                          <button
                            className='sp-plain sp-mono sp-ink'
                            type='button'
                            onClick={() => onRoute(name)}
                          >
                            {name}
                          </button>
                          {upstream && upstream !== name ? (
                            <div className='sp-mono sp-sub'>
                              {t(`${ns}.supply.upstreamName`, {
                                defaultValue: '上游叫 {{name}}',
                                name: upstream,
                              })}
                            </div>
                          ) : null}
                        </div>
                      </div>
                    </td>
                    <td>{entry ? routeRoleLabel(entries, entry, t) : '—'}</td>
                    <td>
                      <ModelOpsBars
                        buckets={
                          entry?.health.buckets?.length
                            ? entry.health.buckets
                            : emptyBuckets(WINDOW_HOURS)
                        }
                        height={14}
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
                    <td className='sp-mono sp-end'>
                      {entry?.health.request_count
                        ? entry.health.request_count.toLocaleString('en-US')
                        : '—'}
                    </td>
                    <td
                      className={`sp-mono sp-end${tone === 'bad' ? ' is-bad' : ''}`}
                    >
                      {entry ? formatRate(entry.health.success_rate) : '—'}
                    </td>
                    <td className='sp-mono sp-end'>
                      {entry?.health.ttft_p50_ms
                        ? `${formatTtft(entry.health.ttft_p50_ms)} / ${formatTtft(entry.health.ttft_p95_ms)}`
                        : '—'}
                    </td>
                    <td className='sp-mono sp-end'>
                      {entry?.health.output_tps
                        ? `${Math.round(entry.health.output_tps)} tok/s`
                        : '—'}
                    </td>
                    <td
                      className={`sp-mono sp-end${(entry?.health.interruption_rate ?? 0) >= 0.01 ? ' is-warn' : ''}`}
                    >
                      {entry?.health.interruption_rate != null &&
                      entry.health.request_count
                        ? formatShare(entry.health.interruption_rate)
                        : '—'}
                    </td>
                    <td className='sp-end'>
                      <div className='sp-probe-cell'>
                        {probe?.status === 'ok' ? (
                          <span className='sp-pill is-ok sp-mono'>
                            <Check size={11} />
                            {probe.detail}
                          </span>
                        ) : probe?.status === 'skip' ? (
                          <span className='sp-sub sp-mono'>{probe.detail}</span>
                        ) : probe?.status === 'fail' ? (
                          <>
                            <span
                              className='sp-probe-err sp-mono'
                              title={probe.detail}
                            >
                              {probe.detail}
                            </span>
                            <Link
                              className='sp-link sp-probe-log'
                              to={logPath(source, true)}
                            >
                              {t(`${ns}.supply.inventory.errors`)} ↗
                            </Link>
                          </>
                        ) : null}
                        <Button
                          disabled={probe?.status === 'running'}
                          size='sm'
                          variant={
                            probe?.status === 'fail' ? 'soft-danger' : 'ghost'
                          }
                          onClick={() => void runInlineProbe(name)}
                        >
                          {probe?.status === 'running' ? (
                            <>
                              <span className='sp-spin' aria-hidden='true' />
                              {t(`${ns}.supply.inventory.testing`, {
                                defaultValue: '测试中',
                              })}
                            </>
                          ) : probe?.status === 'fail' ? (
                            t('common.retry')
                          ) : probe?.status === 'ok' ? (
                            t(`${ns}.supply.inventory.retest`, {
                              defaultValue: '重测',
                            })
                          ) : (
                            t(`${ns}.supply.test`, { defaultValue: '测试' })
                          )}
                        </Button>
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      <div className='sp-detached__foot'>
        <span>
          {t(`${ns}.supply.inventory.showingModels`, {
            shown: shown.length,
            total: filteredNames.length,
            defaultValue: '显示 {{shown}} / 共 {{total}} 个模型',
          })}
        </span>
        <div className='sp-actions'>
          {hiddenCount > 0 ? (
            <Button size='sm' variant='ghost' onClick={() => setShowAll(true)}>
              {t(`${ns}.supply.expandModels`, {
                count: hiddenCount,
                defaultValue: '展开其余 {{count}} 个模型',
              })}
            </Button>
          ) : showAll && filteredNames.length > MODEL_ROWS ? (
            <Button size='sm' variant='ghost' onClick={() => setShowAll(false)}>
              {t(`${ns}.supply.collapse`, { defaultValue: '收起' })}
            </Button>
          ) : null}
          <Button size='sm' variant='ghost' onClick={onCollapse}>
            {t(`${ns}.supply.collapse`, { defaultValue: '收起' })}
          </Button>
        </div>
      </div>
    </section>
  );
}

const initialFilters = {
  search: '',
  lane: '',
  upstream: '',
  state: '',
  kind: '',
  limited: false,
};
const preferencesKey = 'lazu:channel-columns';
function savedColumns(): string[] {
  try {
    const value: unknown = JSON.parse(
      localStorage.getItem(preferencesKey) || 'null',
    );
    if (Array.isArray(value) && value.every((x) => typeof x === 'string'))
      return value;
  } catch {
    /* Storage can be unavailable. */
  }
  return ['spend'];
}

export default function SourcesPage() {
  const { id: activeId = '' } = useParams();
  const [searchParams, setSearchParams] = useSearchParams();
  const navigate = useNavigate();
  const channels = useChannelsQuery();
  const { t } = useTranslation(['channels', 'translation'], {
    nsMode: 'fallback',
  });
  const sourcesQuery = useModelOpsSourcesQuery('', WINDOW_HOURS);
  const ops = useModelOpsMutations(t);
  const lanes = useChannelLanesQuery().data ?? [];
  const [openId, setOpenId] = useState<string | null>(null);
  const [observed, setObserved] = useState<ModelOpsSource | null>(null);
  const [monitorSource, setMonitorSource] = useState<ModelOpsSource | null>(
    null,
  );
  const undoPending = useUndoPending();
  const sources = useMemo(
    () =>
      (sourcesQuery.data?.items || []).filter(
        (source) => !undoPending.has(`channel:${String(source.id)}`),
      ),
    [sourcesQuery.data?.items, undoPending],
  );

  const laneName = (slug: string) =>
    slug === 'stable'
      ? t(`${ns}.supply.lane.stable`, { defaultValue: '稳定' })
      : slug === 'agent'
        ? t(`${ns}.supply.lane.agent`, { defaultValue: 'Agent' })
        : lanes.find((lane) => lane.slug === slug)?.name || slug;

  const [action, setAction] = useState<ChannelAction | null>(null);
  const [filters, setFilters] = useState(initialFilters);
  const [group, setGroup] = useState('');
  const [collapsed, setCollapsed] = useState<string[]>([]);
  const [hidden, setHidden] = useState(savedColumns);
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(20);
  const [sort, setSort] = useState({ key: '', desc: false });
  const reveal = useDelayedReveal(sourcesQuery.isPending);
  const setColumns = (cols: string[]) => {
    setHidden(cols);
    try {
      localStorage.setItem(preferencesKey, JSON.stringify(cols));
    } catch {
      /* Keep in memory. */
    }
  };
  const filter = (patch: Partial<typeof initialFilters>) => {
    setFilters({ ...filters, ...patch });
    setPage(1);
    setCollapsed([]);
  };
  const onDelete = (source: ModelOpsSource) => {
    const path = `/api/channel/${source.id}/`;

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
  };
  const laneOptions = [
    ...new Set([
      'stable',
      'agent',
      ...lanes.map((l) => l.slug),
      ...sources.map((s) => s.lane),
    ]),
  ].map((value) => ({
    value,
    label: laneName(value),
    stopped: lanes.some((l) => l.slug === value && !l.enabled),
  }));
  const upstreams = [...new Set(sources.map((s) => upstreamOf(s, t)))].sort();
  const kinds = [...new Set(sources.map((s) => s.source_type))];
  const states = channelStates(t);
  const stateOptions = [
    ['', t(`${ns}.supply.inventory.all`)],
    ['ok', states.ok],
    ['fault', t(`${ns}.supply.inventory.unhealthy`)],
    ['watch', t(`${ns}.supply.role.observing`)],
    ['off', states.off],
    ['idle', states.idle],
  ];
  const stateMatches = (s: ModelOpsSource, target = filters.state) => {
    const state = channelState(s);
    switch (target) {
      case 'fault':
        return ['bad', 'warn', 'bypass'].includes(state);
      case 'watch':
        return !!s.observation?.models;
      default:
        return !target || state === target;
    }
  };

  const stateCounts = useMemo(() => {
    let fault = 0;
    let watch = 0;
    let off = 0;
    for (const s of sources) {
      const st = channelState(s);
      if (['bad', 'warn', 'bypass'].includes(st)) fault += 1;
      if (s.observation?.models) watch += 1;
      if (st === 'off') off += 1;
    }
    return { all: sources.length, fault, watch, off };
  }, [sources]);

  const cols = [
    {
      key: 'name',
      label: t(`${ns}.supply.inventory.channel`),
      order: (s: ModelOpsSource) => s.name,
    },
    {
      key: 'models',
      label: t(`${ns}.supply.colModels`),
      order: (s: ModelOpsSource) => s.model_count,
    },
    {
      key: 'lane',
      label: t(`${ns}.supply.dialog.lane`),
      order: (s: ModelOpsSource) => laneName(s.lane),
    },
    {
      key: 'cost',
      order: (s: ModelOpsSource) =>
        channelCostLabel(s) === '—' ? null : channelCostLabel(s),
      label: t(`${ns}.supply.inventory.cost`),
    },
    {
      key: 'health',
      label: t(`${ns}.supply.inventory.health`),
      order: (s: ModelOpsSource) => s.health.success_rate,
    },
    {
      key: 'limits',
      order: (s: ModelOpsSource) => usagePressure(s.quota_runtime),
      label: t(`${ns}.supply.inventory.limits`),
    },
    {
      key: 'spend',
      label: t(`${ns}.supply.colSpend`),
      order: (s: ModelOpsSource) =>
        s.spend?.cost_sample_count ? s.spend.upstream_cost_usd : null,
    },
  ];
  const visible = (key: string) => key === 'name' || !hidden.includes(key);
  const columns = cols.filter((c) => visible(c.key));
  const order = columns.find((c) => c.key === sort.key)?.order;
  const matched = sources.filter((s) => matchesChannel(s, filters.search));
  const filtered = matched.filter(
    (s) =>
      (!filters.lane || s.lane === filters.lane) &&
      (!filters.upstream || upstreamOf(s, t) === filters.upstream) &&
      (!filters.kind || s.source_type === filters.kind) &&
      (!filters.limited || limited(s.quota_runtime)) &&
      stateMatches(s),
  );
  if (order)
    filtered.sort((a, b) => {
      const x = order(a),
        y = order(b);
      if (x == null || y == null) return Number(x == null) - Number(y == null);
      return (
        (sort.desc ? -1 : 1) *
        (typeof x === 'number'
          ? x - Number(y)
          : x.localeCompare(String(y), undefined, { numeric: true }))
      );
    });
  const current = Math.min(
    page,
    Math.max(1, Math.ceil(filtered.length / size)),
  );
  const pagedItems = group
    ? filtered
    : filtered.slice((current - 1) * size, current * size);
  const groups = new Map<string, ModelOpsSource[]>();
  for (const s of pagedItems) {
    const label =
      group === 'upstream'
        ? upstreamOf(s, t)
        : group === 'lane'
          ? laneName(s.lane)
          : group === 'kind'
            ? sourceTypeLabel(s.source_type, t)
            : '';
    if (!groups.has(label)) groups.set(label, []);
    groups.get(label)?.push(s);
  }
  const advanced = [filters.kind, filters.limited].filter(Boolean).length;
  const hasFilters = Object.values(filters).some(Boolean);
  const extractedLogId = logChannelId(filters.search);
  const locatedByLog =
    extractedLogId && matched.length === 1 ? matched[0] : null;
  const locate = (s: ModelOpsSource) => {
    filter({ ...initialFilters, search: '#' + s.internal_id });
    setOpenId(s.id);
    setAction(null);
  };
  const test = (source: ModelOpsSource, model?: string) =>
    setAction({ kind: 'test', source, model });
  const edit = (s: ModelOpsSource, mode = '') =>
    navigate(LIST + '/' + s.id + mode);
  const count = columns.length + 1;

  const renderMoreMenu = (s: ModelOpsSource) => (
    <DropdownMenu>
      <DropdownMenuTrigger>
        <Button variant='ghost' size='sm' aria-label={t('common.more')}>
          <Ellipsis size={16} />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align='end'>
        <DropdownMenuItem
          onSelect={() => setAction({ kind: 'health', source: s })}
        >
          {t(`${ns}.supply.inventory.health`)}
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => setMonitorSource(s)}>
          {t(`${ns}.supply.inventory.limits`)}
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => navigate(logPath(s))}>
          {t(`${ns}.supply.inventory.logs`)}
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => navigate(logPath(s, true))}>
          {t(`${ns}.supply.inventory.errors`)}
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => edit(s, '?focus=detect')}>
          {t(`${ns}.supply.inventory.detect`)}
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => navigate(LIST + '/new?copy=' + s.id)}>
          {t(`${ns}.supply.dialog.copyTitle`)}
        </DropdownMenuItem>
        <DropdownMenuItem
          onSelect={() => setAction({ kind: 'status', source: s })}
        >
          {s.status === 1
            ? t(`${ns}.supply.inventory.disable`)
            : t(`${ns}.supply.inventory.enable`)}
        </DropdownMenuItem>
        <DropdownMenuItem
          className='sp-danger'
          onSelect={() => setAction({ kind: 'delete', source: s })}
        >
          {t(`${ns}.supply.dialog.delete`)}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );

  const renderColGroup = () => (
    <colgroup>
      {columns.map((c) => (
        <col key={c.key} className={'sp-col-' + c.key} />
      ))}
      <col className='sp-col-actions' />
    </colgroup>
  );

  const renderTableHead = () => (
    <thead>
      <tr>
        {columns.map((c) => (
          <th
            key={c.key}
            className={'sp-col-' + c.key}
            aria-sort={
              sort.key === c.key
                ? sort.desc
                  ? 'descending'
                  : 'ascending'
                : undefined
            }
          >
            <button
              type='button'
              className='sp-plain'
              onClick={() => {
                setSort({
                  key: c.key,
                  desc:
                    sort.key === c.key
                      ? !sort.desc
                      : c.key !== 'name' && c.key !== 'lane',
                });
                setPage(1);
              }}
            >
              {c.label}
              {sort.key === c.key ? (
                sort.desc ? (
                  <ArrowDown size={12} />
                ) : (
                  <ArrowUp size={12} />
                )
              ) : (
                <ArrowUpDown size={12} />
              )}
            </button>
          </th>
        ))}
        <th className='sp-end'>{t('common.actions')}</th>
      </tr>
    </thead>
  );

  const renderChannelRow = (s: ModelOpsSource) => {
    const expanded = openId === s.id;
    const toggle = () => setOpenId(expanded ? null : s.id);
    const state = channelState(s);
    const lines = usageLines(s.quota_runtime, t);
    const showHealth = () => setAction({ kind: 'health', source: s });
    return (
      <tr
        key={s.id}
        className={'sp-row' + (expanded ? ' is-open' : '')}
        onClick={(event) => {
          if (
            event.target instanceof Element &&
            !event.target.closest('button, a, input, [role="switch"]')
          )
            toggle();
        }}
      >
        <td className='sp-col-name'>
          <div className='sp-name'>
            <button
              className='sp-plain'
              type='button'
              aria-expanded={expanded}
              onClick={toggle}
            >
              {expanded ? (
                <ChevronDown size={14} />
              ) : (
                <ChevronRight size={14} />
              )}
              <strong>{s.name}</strong>
            </button>
            <ChannelId source={s} />
          </div>
          <div className='sp-sub sp-indent'>
            {s.tag || upstreamOf(s, t)}
            {visible('lane') && (
              <span className='sp-inline-lane'> · {laneName(s.lane)}</span>
            )}
            {!!s.observation?.models && (
              <>
                {' '}
                ·{' '}
                <button
                  className='sp-link'
                  type='button'
                  onClick={() => setObserved(s)}
                >
                  {t(`${ns}.supply.issue.observing`, {
                    count: s.observation.models,
                  })}
                </button>
              </>
            )}
          </div>
        </td>
        {visible('models') && (
          <td
            className='sp-col-models'
            data-label={t(`${ns}.supply.colModels`)}
          >
            <button
              className='sp-plain sp-models-trigger'
              type='button'
              aria-expanded={expanded}
              onClick={toggle}
            >
              <ModelMakerPills source={s} />
            </button>
          </td>
        )}
        {visible('lane') && (
          <td className='sp-col-lane'>
            <span
              className={'sp-chip' + (s.lane === 'stable' ? ' is-ink' : '')}
            >
              {laneName(s.lane)}
            </span>
          </td>
        )}
        {visible('cost') && (
          <td
            className='sp-col-cost'
            data-label={t(`${ns}.supply.inventory.cost`)}
          >
            <button
              type='button'
              className='sp-plain sp-mono'
              onClick={() => edit(s, '?focus=models')}
            >
              {channelCostLabel(s)}
            </button>
          </td>
        )}
        {visible('health') && (
          <td className='sp-col-health'>
            <div className='sp-health'>
              <button type='button' className='sp-plain' onClick={showHealth}>
                <span className={'sp-dot is-' + state} />
                {s.health.source === 'probe' && s.status === 1
                  ? t('page.console.channelHealth.source.probe') + ' · '
                  : ''}
                {states[state]}{' '}
                <span className='sp-mono'>
                  {formatRate(s.health.success_rate)}
                </span>
              </button>
              <ModelOpsBars
                buckets={
                  s.health.buckets?.length
                    ? s.health.buckets
                    : emptyBuckets(WINDOW_HOURS)
                }
                height={12}
                label={s.name}
                onSelectSlice={showHealth}
                probed={s.health.source === 'probe' ? 'idle' : undefined}
              />
            </div>
          </td>
        )}
        {visible('limits') && (
          <td
            className='sp-col-limits'
            data-label={t(`${ns}.supply.inventory.limits`)}
          >
            <button
              type='button'
              className='sp-plain sp-usage'
              aria-label={
                lines.join(' · ') || t(`${ns}.supply.inventory.limits`)
              }
              onClick={() => setMonitorSource(s)}
              title={lines.join(' · ') || t(`${ns}.supply.inventory.limits`)}
            >
              <span>{lines[0] || '—'}</span>
              {lines.length > 1 && (
                <span className='sp-sub'>
                  {lines[1]}
                  {lines.length > 2 ? ' +' + (lines.length - 2) : ''}
                </span>
              )}
            </button>
          </td>
        )}
        {visible('spend') && (
          <td
            data-label={t(`${ns}.supply.colSpend`)}
            className='sp-col-spend sp-mono'
          >
            {s.spend?.cost_sample_count
              ? formatSpend(s.spend.upstream_cost_usd)
              : '—'}
          </td>
        )}
        <td className='sp-end'>
          <div className='sp-actions'>
            <Switch
              aria-label={
                s.status === 1
                  ? t(`${ns}.supply.inventory.disable`)
                  : t(`${ns}.supply.inventory.enable`)
              }
              checked={s.status === 1}
              onCheckedChange={() => setAction({ kind: 'status', source: s })}
            />
            <Button variant='ghost' size='sm' onClick={() => test(s)}>
              {t(`${ns}.supply.test`)}
            </Button>
            <Button variant='secondary' size='sm' onClick={() => edit(s)}>
              {t(`${ns}.supply.edit`)}
            </Button>
            {renderMoreMenu(s)}
          </div>
        </td>
      </tr>
    );
  };

  const renderDetached = (s: ModelOpsSource, inline = false) => (
    <DetachedChannelCard
      inline={inline}
      key={`detached-${s.id}`}
      laneLabel={laneName(s.lane)}
      renderMoreMenu={renderMoreMenu}
      source={s}
      t={t}
      onCollapse={() => setOpenId(null)}
      onEdit={() => edit(s)}
      onMonitor={() => setMonitorSource(s)}
      onObserve={() => setObserved(s)}
      onRefresh={channels.refresh}
      onRoute={(model) =>
        setAction({
          kind: 'diagnose',
          model,
          lane: s.lane,
        })
      }
      onStatus={() => setAction({ kind: 'status', source: s })}
      onTestAll={() => test(s)}
    />
  );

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

  /* In flat mode, detach the expanded channel cleanly into its own elevated
     pure-white card between top and bottom table cards (zero grey well). */
  const detachedIdx =
    !group && openId ? pagedItems.findIndex((item) => item.id === openId) : -1;
  const beforeRows = detachedIdx >= 0 ? pagedItems.slice(0, detachedIdx) : [];
  const detachedSource = detachedIdx >= 0 ? pagedItems[detachedIdx] : null;
  const afterRows = detachedIdx >= 0 ? pagedItems.slice(detachedIdx + 1) : [];

  const renderPagination = () =>
    !group && filtered.length > 0 ? (
      <Pagination
        className='sp-pagination'
        currentPage={current}
        total={filtered.length}
        pageSize={size}
        pageSizeOpts={[10, 20, 50]}
        onPageChange={setPage}
        onPageSizeChange={(v) => {
          setSize(v);
          setPage(1);
        }}
        showSizeChanger
        showTotal
      />
    ) : null;

  return (
    <ConsolePage
      appearance='review'
      className='model-ops-page--compact sp-page'
      title={t(`${ns}.title`, { defaultValue: '模型与供应' })}
      tabs={<ModelOpsNav t={t} />}
      actions={
        <div className='sp-actions'>
          <Button
            size='sm'
            variant='secondary'
            disabled={sourcesQuery.isPending || !sources.length}
            onClick={() => setAction({ kind: 'diagnose' })}
          >
            <Route size={14} />
            {t(`${ns}.supply.inventory.diagnose`)}
          </Button>
          <Button
            size='sm'
            variant='primary'
            onClick={() => navigate(`${LIST}/new`)}
          >
            <Plus size={14} />
            {t(`${ns}.supply.create`, { defaultValue: '新建渠道' })}
          </Button>
        </div>
      }
    >
      {locatedByLog && (
        <div className='sp-locate-notice'>
          <div className='sp-locate-notice__l'>
            <span className='sp-pill is-ok sp-mono'>#{extractedLogId}</span>
            <span>
              {t(`${ns}.supply.inventory.locateBanner`, {
                id: extractedLogId,
                name: locatedByLog.name,
                defaultValue: '已自动定位渠道 #{{id}}（{{name}}）',
              })}
            </span>
          </div>
          <div className='sp-actions'>
            <Link className='sp-link' to={logPath(locatedByLog, true)}>
              {t(`${ns}.supply.inventory.errors`)} ↗
            </Link>
            <Button
              size='sm'
              variant='ghost'
              onClick={() => filter({ search: '' })}
            >
              {t(`${ns}.supply.inventory.clearLocate`, {
                defaultValue: '清除定位',
              })}
            </Button>
          </div>
        </div>
      )}

      <div className='sp-card'>
        <div className='sp-flex sp-toolbar'>
          <div
            className={
              'sp-search' + (filters.search.trim() ? ' is-filled' : '')
            }
          >
            <Search size={15} />
            <Input
              type='search'
              placeholder={t(`${ns}.supply.inventory.search`)}
              aria-label={t(`${ns}.supply.inventory.search`)}
              value={filters.search}
              onChange={(e) => filter({ search: e.target.value })}
            />
          </div>
          <div className='sp-seg' role='group'>
            {(
              [
                ['', t(`${ns}.supply.inventory.all`), stateCounts.all, false],
                [
                  'fault',
                  t(`${ns}.supply.inventory.unhealthy`),
                  stateCounts.fault,
                  true,
                ],
                [
                  'watch',
                  t(`${ns}.supply.role.observing`),
                  stateCounts.watch,
                  false,
                ],
                ['off', states.off, stateCounts.off, false],
              ] as const
            ).map(([key, label, cnt, danger]) => (
              <button
                aria-pressed={filters.state === key}
                className={
                  'sp-seg__item' + (filters.state === key ? ' is-on' : '')
                }
                key={key || 'all'}
                type='button'
                onClick={() => filter({ state: key })}
              >
                <span>{label}</span>
                <span
                  className={
                    'sp-seg__cnt' + (danger && cnt > 0 ? ' is-danger' : '')
                  }
                >
                  {cnt}
                </span>
              </button>
            ))}
          </div>
          <div className='sp-flex sp-tools'>
            <Select
              size='sm'
              aria-label={t(`${ns}.supply.inventory.upstream`)}
              value={filters.upstream}
              onValueChange={(upstream) => filter({ upstream })}
              options={[
                {
                  value: '',
                  label: t(`${ns}.supply.inventory.upstream`),
                },
                ...upstreams.map((value) => ({ value, label: value })),
              ]}
            />
            <Select
              size='sm'
              aria-label={t(`${ns}.supply.inventory.lanes`)}
              value={filters.lane}
              onValueChange={(lane) => filter({ lane })}
              options={[
                {
                  value: '',
                  label: t(`${ns}.supply.inventory.lanes`),
                },
                ...laneOptions,
              ]}
            />
            <Popover>
              <PopoverTrigger>
                <Button
                  size='sm'
                  variant={advanced ? 'soft' : 'secondary'}
                  aria-label={t(`${ns}.supply.inventory.more`)}
                >
                  <SlidersHorizontal size={14} />
                  <span className='sp-caption'>
                    {t(`${ns}.supply.inventory.more`)}
                  </span>
                  {advanced || null}
                </Button>
              </PopoverTrigger>
              <PopoverContent align='end' className='sp-menu sp-filters'>
                <div>
                  <b>{t(`${ns}.supply.inventory.status`)}</b>
                  {stateOptions.map(([state, label]) => (
                    <button
                      key={state}
                      type='button'
                      aria-pressed={filters.state === state}
                      onClick={() => filter({ state })}
                    >
                      {label}
                      {filters.state === state && <Check size={14} />}
                    </button>
                  ))}
                  <button
                    type='button'
                    aria-pressed={filters.limited}
                    onClick={() => filter({ limited: !filters.limited })}
                  >
                    {t(`${ns}.supply.inventory.onlyLimits`)}
                    {filters.limited && <Check size={14} />}
                  </button>
                </div>
                <div>
                  <b>{t(`${ns}.supply.inventory.kind`)}</b>
                  {['', ...kinds].map((kind) => (
                    <button
                      key={kind}
                      type='button'
                      aria-pressed={filters.kind === kind}
                      onClick={() => filter({ kind })}
                    >
                      {kind
                        ? sourceTypeLabel(
                            kind as ModelOpsSource['source_type'],
                            t,
                          )
                        : t(`${ns}.supply.inventory.all`)}
                      {filters.kind === kind && <Check size={14} />}
                    </button>
                  ))}
                </div>
              </PopoverContent>
            </Popover>
            {hasFilters && (
              <Button
                size='sm'
                variant='ghost'
                onClick={() => filter(initialFilters)}
              >
                {t(`${ns}.supply.inventory.reset`)}
              </Button>
            )}
            <DropdownMenu>
              <DropdownMenuTrigger>
                <Button
                  size='sm'
                  variant='ghost'
                  aria-label={t(`${ns}.supply.inventory.group`)}
                >
                  <Layers3 size={15} />
                  <span className='sp-caption'>
                    {group === 'upstream'
                      ? t(`${ns}.supply.inventory.byUpstream`)
                      : group === 'lane'
                        ? t(`${ns}.supply.inventory.byLane`)
                        : group === 'kind'
                          ? t(`${ns}.supply.inventory.byKind`)
                          : t(`${ns}.supply.inventory.flat`)}
                  </span>
                  <ChevronDown size={12} />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align='end'>
                {[
                  ['', t(`${ns}.supply.inventory.flat`)],
                  ['upstream', t(`${ns}.supply.inventory.byUpstream`)],
                  ['lane', t(`${ns}.supply.inventory.byLane`)],
                  ['kind', t(`${ns}.supply.inventory.byKind`)],
                ].map(([value, label]) => (
                  <DropdownMenuItem
                    key={value}
                    onSelect={() => {
                      setGroup(value);
                      setCollapsed([]);
                      setPage(1);
                    }}
                  >
                    {label}
                    {value === group && <Check size={14} />}
                  </DropdownMenuItem>
                ))}
              </DropdownMenuContent>
            </DropdownMenu>
            <Popover>
              <PopoverTrigger>
                <Button
                  size='sm'
                  variant='ghost'
                  aria-label={t(`${ns}.supply.inventory.columns`)}
                >
                  <Columns3 size={15} />
                  <span className='sp-caption'>
                    {t(`${ns}.supply.inventory.columns`)}
                  </span>
                </Button>
              </PopoverTrigger>
              <PopoverContent align='end' className='sp-menu'>
                {cols.slice(1).map((c) => (
                  <button
                    type='button'
                    key={c.key}
                    aria-pressed={visible(c.key)}
                    onClick={() =>
                      setColumns(
                        visible(c.key)
                          ? [...hidden, c.key]
                          : hidden.filter((k) => k !== c.key),
                      )
                    }
                  >
                    {c.label}
                    {visible(c.key) && <Check size={14} />}
                  </button>
                ))}
                <button type='button' onClick={() => setColumns(['spend'])}>
                  {t(`${ns}.supply.inventory.defaults`)}
                </button>
              </PopoverContent>
            </Popover>
          </div>
        </div>

        {detachedSource ? (
          beforeRows.length > 0 ? (
            <div className='sp-scroll'>
              <table className='sp-table sp-table--sync'>
                {renderColGroup()}
                {renderTableHead()}
                <tbody>{beforeRows.map(renderChannelRow)}</tbody>
              </table>
            </div>
          ) : null
        ) : (
          <>
            <div className='sp-scroll'>
              <table className='sp-table sp-table--sync'>
                {renderColGroup()}
                {renderTableHead()}
                <tbody>
                  {[...groups].map(([name, items]) => (
                    <Fragment key={name}>
                      {group && (
                        <tr className='sp-group'>
                          <td colSpan={count}>
                            <button
                              type='button'
                              className='sp-plain'
                              aria-expanded={!collapsed.includes(name)}
                              onClick={() =>
                                setCollapsed(
                                  collapsed.includes(name)
                                    ? collapsed.filter((x) => x !== name)
                                    : [...collapsed, name],
                                )
                              }
                            >
                              {collapsed.includes(name) ? (
                                <ChevronRight size={14} />
                              ) : (
                                <ChevronDown size={14} />
                              )}
                              <b>{name}</b>
                              {items.length}
                              {visible('spend') &&
                              items.some((s) => s.spend?.cost_sample_count) ? (
                                <span>
                                  {formatSpend(
                                    items.reduce(
                                      (sum, s) =>
                                        sum + (s.spend?.upstream_cost_usd ?? 0),
                                      0,
                                    ),
                                  )}
                                </span>
                              ) : null}
                            </button>
                          </td>
                        </tr>
                      )}
                      {!collapsed.includes(name) &&
                        items.map((item) =>
                          openId === item.id ? (
                            <tr className='sp-inline-host' key={item.id}>
                              <td colSpan={count}>
                                {renderDetached(item, true)}
                              </td>
                            </tr>
                          ) : (
                            renderChannelRow(item)
                          ),
                        )}
                    </Fragment>
                  ))}
                </tbody>
              </table>
            </div>
            {sourcesQuery.isPending ? (
              reveal && <PendingBlock height={180} />
            ) : sourcesQuery.isError ? (
              <div className='sp-empty'>
                <Button
                  variant='secondary'
                  onClick={() => void sourcesQuery.refetch()}
                >
                  {t('common.retry')}
                </Button>
              </div>
            ) : !filtered.length ? (
              <div className='sp-empty'>
                <div>
                  {!sources.length
                    ? t(`${ns}.supply.empty`)
                    : t(`${ns}.supply.inventory.noMatches`)}
                </div>
                <div className='sp-empty__actions'>
                  {extractedLogId && matched.length > 0 && (
                    <Button
                      size='sm'
                      variant='secondary'
                      onClick={() =>
                        filter({ ...initialFilters, search: filters.search })
                      }
                    >
                      {t(`${ns}.supply.inventory.onlyId`)}
                    </Button>
                  )}
                  {hasFilters && (
                    <Button
                      size='sm'
                      variant='ghost'
                      onClick={() => filter(initialFilters)}
                    >
                      {t(`${ns}.supply.inventory.reset`)}
                    </Button>
                  )}
                </div>
              </div>
            ) : (
              renderPagination()
            )}
          </>
        )}
      </div>

      {detachedSource && renderDetached(detachedSource)}

      {detachedSource && (afterRows.length > 0 || filtered.length > size) && (
        <div className='sp-card'>
          {afterRows.length > 0 && (
            <div className='sp-scroll'>
              <table className='sp-table sp-table--sync'>
                {renderColGroup()}
                {beforeRows.length === 0 ? renderTableHead() : null}
                <tbody>{afterRows.map(renderChannelRow)}</tbody>
              </table>
            </div>
          )}
          {renderPagination()}
        </div>
      )}

      {action && (
        <ChannelActions
          key={action.kind}
          action={action}
          sources={sources}
          laneOptions={laneOptions}
          onAction={setAction}
          onLocate={locate}
          onRefresh={channels.refresh}
          onDelete={onDelete}
        />
      )}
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
            closeDialog();
            setAction({ kind: 'delete', source });
          }}
          focusSection={searchParams.get('focus')}
          onFullForm={() => navigate(`${LIST}/${activeId}?tab=connection`)}
          onSaved={() => {
            void sourcesQuery.refetch();
            closeDialog();
          }}
        />
      ) : null}

      <ChannelQuotaMonitorDialog
        source={monitorSource}
        sources={sources}
        onLocate={(s) => {
          setMonitorSource(null);
          locate(s);
        }}
        onEdit={(s) => {
          setMonitorSource(null);
          edit(s, '?focus=limits');
        }}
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
