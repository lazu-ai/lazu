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
  usageLines,
  usagePressure,
} from './channelInventory';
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
import { Select } from '../../components/ui/select';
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
import { unwrap } from '../../lib/api-error';
import type { TFunction } from 'i18next';
import './model-ops.css';
import './ledger.css';
import './source-pages.css';

const ns = 'page.console.modelOps';
const WINDOW_HOURS = 48;
const LIST = '/console/model-ops/sources';
const MODEL_ROWS = 4;

const upstreamOf = (source: ModelOpsSource, t: TFunction) =>
  source.tag?.trim() ||
  t(`${ns}.supply.noUpstream`, { defaultValue: '未分组' });

/** The expanded row: connection facts, then every model the channel serves
 *  with its role, 48 hours and latest rate. */
function ChannelDetailRow({
  onTest,
  onTestAll,
  source,
  t,
  onRoute,
  columns,
}: {
  onTest: (model: string) => void;
  onTestAll: () => void;
  source: ModelOpsSource;
  t: TFunction;
  onRoute: (model: string) => void;
  columns: number;
}) {
  const [showAll, setShowAll] = useState(false);
  const names = useMemo(() => source.model_names || [], [source.model_names]);
  const shown = showAll ? names : names.slice(0, MODEL_ROWS);
  const { data: pools, pending, error, retry } = useChannelPools(shown);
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
  const keyLabel = source.key_fingerprint
    ? `sk-••••${source.key_fingerprint}`
    : '—';

  return (
    <tr className='sp-detail'>
      <td colSpan={columns}>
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
            disabled={!names.length}
            size='sm'
            variant='secondary'
            onClick={onTestAll}
          >
            {t(`${ns}.supply.testAll`, { defaultValue: '全部测试' })}
          </Button>
        </div>
        {error && (
          <Button size='sm' variant='secondary' onClick={retry}>
            {t('common.retry')}
          </Button>
        )}
        {reveal && pending && <PendingBlock height={32} />}
        {!names.length ? (
          t('page.console.modelOps.supply.inventory.noModels')
        ) : (
          <div className='sp-scroll'>
            <table className='sp-models'>
              <thead>
                <tr>
                  <th>
                    {t(`${ns}.supply.colModel`, { defaultValue: '模型' })}
                  </th>
                  <th>{t(`${ns}.supply.colRole`, { defaultValue: '角色' })}</th>
                  <th>
                    {t(`${ns}.supply.col48h`, { defaultValue: '近 48 小时' })}
                  </th>
                  <th>
                    {t(`${ns}.supply.colRate`, {
                      defaultValue: '成功率 · 延迟',
                    })}
                  </th>
                  <th
                    aria-label={t('common.actions', { defaultValue: '操作' })}
                  />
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
                      <td
                        className={`sp-mono${tone === 'bad' ? ' is-bad' : ''}`}
                      >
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
          </div>
        )}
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
    ['', t('page.console.modelOps.supply.inventory.all')],
    ['ok', states.ok],
    ['fault', t('page.console.modelOps.supply.inventory.unhealthy')],
    ['watch', t('page.console.modelOps.supply.role.observing')],
    ['off', states.off],
    ['idle', states.idle],
  ];
  const stateMatches = (s: ModelOpsSource) => {
    const state = channelState(s);
    switch (filters.state) {
      case 'fault':
        return ['bad', 'warn', 'bypass'].includes(state);
      case 'watch':
        return !!s.observation?.models;
      default:
        return !filters.state || state === filters.state;
    }
  };
  const cols = [
    {
      key: 'name',
      label: t('page.console.modelOps.supply.inventory.channel'),
      order: (s: ModelOpsSource) => s.name,
    },
    {
      key: 'lane',
      label: t('page.console.modelOps.supply.dialog.lane'),
      order: (s: ModelOpsSource) => laneName(s.lane),
    },
    {
      key: 'models',
      label: t('page.console.modelOps.supply.colModels'),
      order: (s: ModelOpsSource) => s.model_count,
    },
    {
      key: 'cost',
      order: (s: ModelOpsSource) =>
        channelCostLabel(s) === '—' ? null : channelCostLabel(s),
      label: t('page.console.modelOps.supply.inventory.cost'),
    },
    {
      key: 'health',
      label: t('page.console.modelOps.supply.inventory.health'),
      order: (s: ModelOpsSource) => s.health.success_rate,
    },
    {
      key: 'limits',
      order: (s: ModelOpsSource) => usagePressure(s.quota_runtime),
      label: t('page.console.modelOps.supply.inventory.limits'),
    },
    {
      key: 'spend',
      label: t('page.console.modelOps.supply.colSpend'),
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
  const groups = new Map<string, ModelOpsSource[]>();
  for (const s of group
    ? filtered
    : filtered.slice((current - 1) * size, current * size)) {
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
  const advanced = [filters.state, filters.kind, filters.limited].filter(
    Boolean,
  ).length;
  const hasFilters = Object.values(filters).some(Boolean);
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
  const renderChannel = (s: ModelOpsSource) => {
    const expanded = openId === s.id;
    const toggle = () => setOpenId(expanded ? null : s.id);
    const state = channelState(s);
    const lines = usageLines(s.quota_runtime, t);
    const showHealth = () => setAction({ kind: 'health', source: s });
    return (
      <Fragment key={s.id}>
        <tr
          className={'sp-row' + (expanded ? ' is-open' : '')}
          onClick={(event) => {
            if (
              event.target instanceof Element &&
              event.target.closest('td') === event.target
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
                    {t('page.console.modelOps.supply.issue.observing', {
                      count: s.observation.models,
                    })}
                  </button>
                </>
              )}
            </div>
          </td>
          {visible('lane') && (
            <td className='sp-col-lane'>
              <span className='sp-chip'>{laneName(s.lane)}</span>
            </td>
          )}
          {visible('models') && (
            <td data-label={t('page.console.modelOps.supply.colModels')}>
              <button
                className='sp-plain sp-mono'
                type='button'
                aria-expanded={expanded}
                onClick={toggle}
              >
                {s.model_count}
              </button>
            </td>
          )}
          {visible('cost') && (
            <td data-label={t('page.console.modelOps.supply.inventory.cost')}>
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
            <td>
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
            <td data-label={t('page.console.modelOps.supply.inventory.limits')}>
              <button
                type='button'
                className='sp-plain sp-usage'
                aria-label={
                  lines.join(' · ') ||
                  t('page.console.modelOps.supply.inventory.limits')
                }
                onClick={() => setMonitorSource(s)}
                title={
                  lines.join(' · ') ||
                  t('page.console.modelOps.supply.inventory.limits')
                }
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
              data-label={t('page.console.modelOps.supply.colSpend')}
              className='sp-mono'
            >
              {s.spend?.cost_sample_count
                ? formatSpend(s.spend.upstream_cost_usd)
                : '—'}
            </td>
          )}
          <td className='sp-end'>
            <div className='sp-actions'>
              <Button variant='ghost' size='sm' onClick={() => test(s)}>
                {t('page.console.modelOps.supply.test')}
              </Button>
              <Button variant='secondary' size='sm' onClick={() => edit(s)}>
                {t('page.console.modelOps.supply.edit')}
              </Button>
              <DropdownMenu>
                <DropdownMenuTrigger>
                  <Button
                    variant='ghost'
                    size='sm'
                    aria-label={t('common.more')}
                  >
                    <Ellipsis size={16} />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align='end'>
                  <DropdownMenuItem onSelect={() => navigate(logPath(s))}>
                    {t('page.console.modelOps.supply.inventory.logs')}
                  </DropdownMenuItem>
                  <DropdownMenuItem onSelect={() => navigate(logPath(s, true))}>
                    {t('page.console.modelOps.supply.inventory.errors')}
                  </DropdownMenuItem>
                  <DropdownMenuItem onSelect={() => edit(s, '?focus=detect')}>
                    {t('page.console.modelOps.supply.inventory.detect')}
                  </DropdownMenuItem>
                  <DropdownMenuItem onSelect={() => setMonitorSource(s)}>
                    {t('page.console.modelOps.supply.inventory.limits')}
                  </DropdownMenuItem>
                  <DropdownMenuItem
                    onSelect={() => navigate(LIST + '/new?copy=' + s.id)}
                  >
                    {t('page.console.modelOps.supply.dialog.copyTitle')}
                  </DropdownMenuItem>
                  <DropdownMenuItem
                    onSelect={() => setAction({ kind: 'status', source: s })}
                  >
                    {s.status === 1
                      ? t('page.console.modelOps.supply.inventory.disable')
                      : t('page.console.modelOps.supply.inventory.enable')}
                  </DropdownMenuItem>
                  <DropdownMenuItem
                    className='sp-danger'
                    onSelect={() => setAction({ kind: 'delete', source: s })}
                  >
                    {t('page.console.modelOps.supply.dialog.delete')}
                  </DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
            </div>
          </td>
        </tr>
        {expanded && (
          <ChannelDetailRow
            columns={count}
            source={s}
            t={t}
            onTest={(m) => test(s, m)}
            onTestAll={() => test(s)}
            onRoute={(model) =>
              setAction({
                kind: 'diagnose',
                model,
                lane: s.lane,
              })
            }
          />
        )}
      </Fragment>
    );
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
      tabs={
        <div className='sp-flex sp-tabs'>
          <ModelOpsNav t={t} />
          <span className='sp-grow' />
          <Button
            size='sm'
            variant='ghost'
            disabled={sourcesQuery.isPending || !sources.length}
            onClick={() => setAction({ kind: 'diagnose' })}
          >
            <Route size={15} />
            {t('page.console.modelOps.supply.inventory.diagnose')}
          </Button>
        </div>
      }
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
      <div className='sp-card'>
        <div className='sp-flex sp-toolbar'>
          <div className='sp-search'>
            <Search size={15} />
            <Input
              type='search'
              placeholder={t('page.console.modelOps.supply.inventory.search')}
              aria-label={t('page.console.modelOps.supply.inventory.search')}
              value={filters.search}
              onChange={(e) => filter({ search: e.target.value })}
            />
          </div>
          <Select
            size='sm'
            aria-label={t('page.console.modelOps.supply.inventory.upstream')}
            value={filters.upstream}
            onValueChange={(upstream) => filter({ upstream })}
            options={[
              {
                value: '',
                label: t('page.console.modelOps.supply.inventory.upstream'),
              },
              ...upstreams.map((value) => ({ value, label: value })),
            ]}
          />
          <Select
            size='sm'
            aria-label={t('page.console.modelOps.supply.inventory.lanes')}
            value={filters.lane}
            onValueChange={(lane) => filter({ lane })}
            options={[
              {
                value: '',
                label: t('page.console.modelOps.supply.inventory.lanes'),
              },
              ...laneOptions,
            ]}
          />
          <Popover>
            <PopoverTrigger>
              <Button
                size='sm'
                variant={advanced ? 'soft' : 'secondary'}
                aria-label={t('page.console.modelOps.supply.inventory.more')}
              >
                <SlidersHorizontal size={14} />
                <span className='sp-caption'>
                  {t('page.console.modelOps.supply.inventory.more')}
                </span>
                {advanced || null}
              </Button>
            </PopoverTrigger>
            <PopoverContent align='start' className='sp-menu sp-filters'>
              <div>
                <b>{t('page.console.modelOps.supply.inventory.status')}</b>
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
                  {t('page.console.modelOps.supply.inventory.onlyLimits')}
                  {filters.limited && <Check size={14} />}
                </button>
              </div>
              <div>
                <b>{t('page.console.modelOps.supply.inventory.kind')}</b>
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
                      : t('page.console.modelOps.supply.inventory.all')}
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
              {t('page.console.modelOps.supply.inventory.reset')}
            </Button>
          )}
          <div className='sp-flex sp-tools'>
            <DropdownMenu>
              <DropdownMenuTrigger>
                <Button
                  size='sm'
                  variant='ghost'
                  aria-label={t('page.console.modelOps.supply.inventory.group')}
                >
                  <Layers3 size={15} />
                  <span className='sp-caption'>
                    {group === 'upstream'
                      ? t('page.console.modelOps.supply.inventory.byUpstream')
                      : group === 'lane'
                        ? t('page.console.modelOps.supply.inventory.byLane')
                        : group === 'kind'
                          ? t('page.console.modelOps.supply.inventory.byKind')
                          : t('page.console.modelOps.supply.inventory.flat')}
                  </span>
                  <ChevronDown size={12} />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align='end'>
                {[
                  ['', t('page.console.modelOps.supply.inventory.flat')],
                  [
                    'upstream',
                    t('page.console.modelOps.supply.inventory.byUpstream'),
                  ],
                  ['lane', t('page.console.modelOps.supply.inventory.byLane')],
                  ['kind', t('page.console.modelOps.supply.inventory.byKind')],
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
                  aria-label={t(
                    'page.console.modelOps.supply.inventory.columns',
                  )}
                >
                  <Columns3 size={15} />
                  <span className='sp-caption'>
                    {t('page.console.modelOps.supply.inventory.columns')}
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
                  {t('page.console.modelOps.supply.inventory.defaults')}
                </button>
              </PopoverContent>
            </Popover>
          </div>
        </div>
        <div className='sp-scroll'>
          <table className='sp-table'>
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
                  {!collapsed.includes(name) && items.map(renderChannel)}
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
            {!sources.length
              ? t('page.console.modelOps.supply.empty')
              : t('page.console.modelOps.supply.inventory.noMatches')}
            {logChannelId(filters.search) && matched.length > 0 && (
              <Button
                size='sm'
                variant='link'
                onClick={() =>
                  filter({ ...initialFilters, search: filters.search })
                }
              >
                {t('page.console.modelOps.supply.inventory.onlyId')}
              </Button>
            )}
          </div>
        ) : (
          !group && (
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
          )
        )}
      </div>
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
