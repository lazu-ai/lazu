/* The request log's filter row, above the data card:
 * [time] [search] [时段] [模型] [用户] [Key] [渠道] [客户端] [线路] [状态] [清除].
 * A pill left unset shows its name and opens a list of the names with
 * traffic in the range; once set it shows the name and the value, and a click
 * clears it. The page head carries 平台全局 / 仅我自己 and 刷新. */
import { ChevronDown, RefreshCw, X } from 'lucide-react';
import { useContext, useMemo, useState } from 'react';
import { createPortal } from 'react-dom';
import { useSearchParams } from 'react-router-dom';
import { LogSearchBox } from './LogSearchBox';
import { agentName } from '../../components/ui/agent-badge';
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '../../components/ui/popover';
import { useUsageRange } from '../../hooks/usage-logs/usageRange';
import {
  useUsageLogFacetsQuery,
  type UsageLogFacet,
  type UsageLogFilters,
} from '../../hooks/usage-logs/useUsageLogsQuery';
import { UsageHeadSlotContext } from '../Usage/headSlot';
import { UsageRangePanel } from '../Usage/UsageRangePanel';
import type { useUsageLogsQuery } from '../../hooks/usage-logs/useUsageLogsQuery';

type Logs = ReturnType<typeof useUsageLogsQuery>;
type Option = { count?: number; label: string; value: string };
type Pill = {
  clear: Partial<UsageLogFilters>;
  key: string;
  label: string;
  options: Option[];
  pick: (value: string) => Partial<UsageLogFilters>;
  value: string;
  valueLabel: string;
};

const NONE = '__none__';

/** The address-bar key of a request opened by its ID. */
export const REQUEST_PARAM = 'request_id';

function FilterPill({
  apply,
  loading,
  pill,
  t,
}: {
  apply: (patch: Partial<UsageLogFilters>) => void;
  loading: boolean;
  pill: Pill;
  t: Logs['t'];
}) {
  const [open, setOpen] = useState(false);
  const [find, setFind] = useState('');
  if (pill.value) {
    return (
      <button
        aria-label={t('page.console.log.filter.clearOne', {
          name: pill.label,
          value: pill.valueLabel,
        })}
        className='logv3-pill'
        data-owns-chrome
        data-set
        onClick={() => apply(pill.clear)}
        type='button'
      >
        <span>{pill.label}</span>
        <b>{pill.valueLabel}</b>
        <X aria-hidden='true' size={11} />
      </button>
    );
  }
  const needle = find.trim().toLowerCase();
  const shown = needle
    ? pill.options.filter((option) =>
        option.label.toLowerCase().includes(needle),
      )
    : pill.options;
  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) setFind('');
      }}
    >
      <PopoverTrigger>
        <button
          className='logv3-pill'
          data-open={open || undefined}
          data-owns-chrome
          type='button'
        >
          <span>{pill.label}</span>
          <ChevronDown aria-hidden='true' size={13} />
        </button>
      </PopoverTrigger>
      <PopoverContent align='start' className='logv2-menu logv3-pillmenu'>
        {pill.options.length > 8 ? (
          <input
            aria-label={t('page.console.log.filter.find', { name: pill.label })}
            className='logv3-pillmenu__find'
            onChange={(event) => setFind(event.target.value)}
            placeholder={t('page.console.log.filter.find', {
              name: pill.label,
            })}
            type='search'
            value={find}
          />
        ) : null}
        <div
          aria-label={pill.label}
          className='logv3-pillmenu__list'
          role='listbox'
        >
          {shown.map((option) => (
            <button
              aria-selected={false}
              className='logv2-menu__opt'
              data-owns-chrome
              key={option.value}
              onClick={() => {
                setOpen(false);
                setFind('');
                apply(pill.pick(option.value));
              }}
              role='option'
              type='button'
            >
              <span>{option.label}</span>
              {option.count === undefined ? null : (
                <span className='logv3-pillmenu__n'>
                  {option.count.toLocaleString('en-US')}
                </span>
              )}
            </button>
          ))}
          {shown.length === 0 ? (
            <span className='logv3-pillmenu__empty'>
              {loading
                ? t('page.system.loading.title')
                : t('page.console.log.filter.none')}
            </span>
          ) : null}
        </div>
      </PopoverContent>
    </Popover>
  );
}

const facetOptions = (
  list: UsageLogFacet[] | null | undefined,
  value: (facet: UsageLogFacet) => string,
  label: (facet: UsageLogFacet) => string = (facet) => facet.name,
): Option[] =>
  (list || []).map((facet) => ({
    count: facet.count,
    label: label(facet),
    value: value(facet),
  }));

export function LogToolbar({
  isFetching,
  logs,
  onRefresh,
  onScope,
  scopeChoice,
}: {
  isFetching: boolean;
  logs: Logs;
  onRefresh: () => void;
  onScope: (plane: 'platform' | 'self') => void;
  /* Offered only to an operator who also has a customer account. */
  scopeChoice: boolean;
}) {
  const { t, filters, isAdminUser: admin } = logs;
  const { range } = useUsageRange();
  const [searchParams, setSearchParams] = useSearchParams();
  /* A request opened by its ID holds the page on its own; the filters wait. */
  const request = searchParams.get(REQUEST_PARAM) || '';
  const setRequest = (id: string) =>
    setSearchParams(
      (current) => {
        const next = new URLSearchParams(current);
        next.delete('request');
        if (id) next.set(REQUEST_PARAM, id);
        else next.delete(REQUEST_PARAM);
        return next;
      },
      { replace: true },
    );
  const headSlot = useContext(UsageHeadSlotContext);
  const [facetsWanted, setFacetsWanted] = useState(false);
  const facets = useUsageLogFacetsQuery(
    admin,
    range.start,
    range.end,
    facetsWanted,
  );
  const apply = (patch: Partial<UsageLogFilters>) =>
    logs.submitFilters({ ...filters, ...patch });
  const clientLabel = (name: string) =>
    name === NONE || !name
      ? t('page.console.log.breakdown.noClient')
      : agentName(name);

  const pills = useMemo<Pill[]>(() => {
    const data = facets.data;
    const status = ['5', '6'].includes(filters.logType)
      ? '5'
      : filters.logType === '2'
        ? '2'
        : '';
    const list: (Pill | null)[] = [
      {
        clear: { model_name: '' },
        key: 'model',
        label: t('page.console.log.pill.model'),
        options: facetOptions(data?.models, (facet) => facet.name),
        pick: (model_name) => ({ model_name }),
        value: filters.model_name,
        valueLabel: filters.model_name,
      },
      admin
        ? {
            clear: { user_id: '', username: '' },
            key: 'user',
            label: t('page.console.log.pill.user'),
            options: facetOptions(data?.users, (facet) => facet.id),
            pick: (user_id) => ({
              user_id,
              username:
                data?.users?.find((facet) => facet.id === user_id)?.name || '',
            }),
            value: filters.user_id || filters.username,
            valueLabel: filters.username || filters.user_id,
          }
        : null,
      {
        clear: { token_name: '' },
        key: 'key',
        label: t('page.console.log.pill.key'),
        options: facetOptions(data?.keys, (facet) => facet.name),
        pick: (token_name) => ({ token_name }),
        value: filters.token_name,
        valueLabel: filters.token_name,
      },
      admin
        ? {
            clear: { channel: '' },
            key: 'channel',
            label: t('page.console.log.pill.channel'),
            options: facetOptions(data?.channels, (facet) => facet.id),
            pick: (channel) => ({ channel }),
            value: filters.channel,
            valueLabel:
              data?.channels?.find((facet) => facet.id === filters.channel)
                ?.name || `#${filters.channel}`,
          }
        : null,
      {
        clear: { client: '' },
        key: 'client',
        label: t('page.console.log.pill.client'),
        options: facetOptions(
          data?.clients,
          (facet) => facet.name || NONE,
          (facet) => clientLabel(facet.name),
        ),
        pick: (client) => ({ client }),
        value: filters.client,
        valueLabel: clientLabel(filters.client),
      },
      {
        clear: { group: '' },
        key: 'lane',
        label: t('page.console.log.lane.label'),
        options: [
          { label: t('page.console.log.lane.stable'), value: 'stable' },
          { label: t('page.console.log.lane.agent'), value: 'agent' },
        ],
        pick: (group) => ({ group }),
        value: filters.group,
        valueLabel: t(`page.console.log.lane.${filters.group || 'all'}`),
      },
      {
        clear: { logType: '0' },
        key: 'status',
        label: t('page.console.log.column.status'),
        options: [
          { label: t('page.console.log.status.ok'), value: '2' },
          { label: t('page.console.log.status.failed'), value: '5' },
        ],
        pick: (logType) => ({ logType }),
        value: status,
        valueLabel:
          status === '2'
            ? t('page.console.log.status.ok')
            : t('page.console.log.status.failed'),
      },
    ];
    return list.filter((pill): pill is Pill => pill !== null);
    // clientLabel only reads t.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [admin, facets.data, filters, t]);

  const head = headSlot
    ? createPortal(
        <div className='logv3-headtools'>
          {scopeChoice ? (
            <span
              aria-label={t('page.console.log.scope.label')}
              className='logv2-seg logv3-seg'
              role='group'
            >
              {(['platform', 'self'] as const).map((plane) => {
                const active = (plane === 'platform') === admin;
                return (
                  <button
                    aria-pressed={active}
                    className='logv2-seg__button'
                    data-active={active ? 'true' : undefined}
                    data-owns-chrome
                    key={plane}
                    onClick={() => onScope(plane)}
                    type='button'
                  >
                    {t(`page.console.log.scope.${plane}`)}
                  </button>
                );
              })}
            </span>
          ) : null}
          <button
            aria-label={t('page.console.log.action.refresh')}
            className='logv2-toolbar__refresh logv3-refresh'
            data-busy={isFetching || undefined}
            data-owns-chrome
            onClick={onRefresh}
            type='button'
          >
            <RefreshCw aria-hidden='true' size={15} />
          </button>
        </div>,
        headSlot,
      )
    : null;

  return (
    <div
      className='logv3-filters'
      onPointerEnter={() => setFacetsWanted(true)}
      onFocus={() => setFacetsWanted(true)}
    >
      {head}
      <fieldset className='logv3-held' disabled={Boolean(request)}>
        <UsageRangePanel />
      </fieldset>
      <LogSearchBox
        admin={admin}
        end={range.end}
        filters={filters}
        onClearRequest={() => setRequest('')}
        onRequest={setRequest}
        onSubmit={(next) => {
          if (request) setRequest('');
          logs.submitFilters(next);
        }}
        request={request}
        start={range.start}
        t={t}
      />
      <fieldset className='logv3-held' disabled={Boolean(request)}>
        {logs.slot ? (
          <button
            aria-label={t('page.console.log.filter.clearOne', {
              name: t('page.console.log.filter.slot'),
              value: logs.slot.label,
            })}
            className='logv3-pill'
            data-owns-chrome
            data-set
            onClick={() => logs.setSlot(null)}
            type='button'
          >
            <span>{t('page.console.log.filter.slot')}</span>
            <b>{logs.slot.label}</b>
            <X aria-hidden='true' size={11} />
          </button>
        ) : null}
        {pills.map((pill) => (
          <FilterPill
            apply={apply}
            key={pill.key}
            loading={facets.isLoading}
            pill={pill}
            t={t}
          />
        ))}
      </fieldset>
      {request || logs.filtersActive ? (
        <button
          className='logv3-clear'
          data-owns-chrome
          onClick={request ? () => setRequest('') : logs.resetFilters}
          type='button'
        >
          {t('page.console.log.filter.clear')}
        </button>
      ) : null}
    </div>
  );
}
