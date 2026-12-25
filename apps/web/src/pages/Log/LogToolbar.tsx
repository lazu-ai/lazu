/* The request log's filter row, above the data card:
 * [time] [search] [时段] [模型] [用户] [Key] [渠道] [客户端] [线路] [状态] [清除].
 * A pill left unset shows its name and opens a list of the names with
 * traffic in the range; once set it shows the name and the value, and a click
 * clears it. The page head carries 平台全局 / 仅我自己 and 刷新. */
import { X } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { FilterPill, type FilterOption } from './FilterPill';
import { LogHeadTools } from './LogHeadTools';
import { LogSearchBox } from './LogSearchBox';
import { agentName } from '../../components/ui/agent-badge';
import { useUsageRange } from '../../hooks/usage-logs/usageRange';
import {
  useUsageLogFacetsQuery,
  type UsageLogFacet,
  type UsageLogFilters,
} from '../../hooks/usage-logs/useUsageLogsQuery';
import { UsageRangePanel } from '../Usage/UsageRangePanel';
import type { useUsageLogsQuery } from '../../hooks/usage-logs/useUsageLogsQuery';

type Logs = ReturnType<typeof useUsageLogsQuery>;
type Pill = {
  clear: Partial<UsageLogFilters>;
  key: string;
  label: string;
  options: FilterOption[];
  pick: (value: string) => Partial<UsageLogFilters>;
  value: string;
  valueLabel: string;
};

const NONE = '__none__';

/** The address-bar key of a request opened by its ID. */
export const REQUEST_PARAM = 'request_id';

const facetOptions = (
  list: UsageLogFacet[] | null | undefined,
  value: (facet: UsageLogFacet) => string,
  label: (facet: UsageLogFacet) => string = (facet) => facet.name,
): FilterOption[] =>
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

  return (
    <div
      className='logv3-filters'
      onPointerEnter={() => setFacetsWanted(true)}
      onFocus={() => setFacetsWanted(true)}
    >
      <LogHeadTools
        admin={admin}
        isFetching={isFetching}
        onRefresh={onRefresh}
        onScope={onScope}
        scopeChoice={scopeChoice}
      />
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
            key={pill.key}
            label={pill.label}
            loading={facets.isLoading}
            onClear={() => apply(pill.clear)}
            onPick={(value) => apply(pill.pick(value))}
            options={pill.options}
            value={pill.value}
            valueLabel={pill.valueLabel}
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
