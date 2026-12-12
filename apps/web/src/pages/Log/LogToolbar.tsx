/* The request log's one-row toolbar, inside the data card:
 * [search] [线路] [状态] [范围] ··· [请求记录 | 用户消费] [time] [刷新].
 * A dropdown left at its default shows only its name; once changed it shows
 * the name muted and the value. */
import { ChevronDown, RefreshCw } from 'lucide-react';
import { useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { LogSearchBox } from './LogSearchBox';
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '../../components/ui/popover';
import { useUsageRange } from '../../hooks/usage-logs/usageRange';
import { UsageRangePanel } from '../Usage/UsageRangePanel';
import type { useUsageLogsQuery } from '../../hooks/usage-logs/useUsageLogsQuery';

type Logs = ReturnType<typeof useUsageLogsQuery>;
type Option = { label: string; value: string };

function ToolbarSelect({
  name,
  onPick,
  options,
  value,
}: {
  name: string;
  onPick: (value: string) => void;
  options: Option[];
  value: string;
}) {
  const [open, setOpen] = useState(false);
  const current = options.find((option) => option.value === value);
  const changed = value !== options[0].value;
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger>
        <button
          data-owns-chrome
          className='logv2-tbtn'
          data-open={open || undefined}
          aria-label={`${name} ${current?.label ?? ''}`}
          type='button'
        >
          {changed ? (
            <>
              <span className='logv2-tbtn__name'>{name}</span>
              {current?.label}
            </>
          ) : (
            name
          )}
          <ChevronDown aria-hidden='true' size={12} />
        </button>
      </PopoverTrigger>
      <PopoverContent align='start' className='logv2-menu'>
        <div role='listbox' aria-label={name}>
          {options.map((option) => (
            <button
              data-owns-chrome
              aria-selected={option.value === value}
              className='logv2-menu__opt'
              data-active={option.value === value || undefined}
              key={option.value}
              onClick={() => {
                setOpen(false);
                if (option.value !== value) onPick(option.value);
              }}
              role='option'
              type='button'
            >
              <span>{option.label}</span>
              <span aria-hidden='true' className='logv2-menu__mark'>
                {option.value === value ? '✓' : ''}
              </span>
            </button>
          ))}
        </div>
      </PopoverContent>
    </Popover>
  );
}

export function LogToolbar({
  isFetching,
  logs,
  onRefresh,
  onScope,
  onView,
  scopeChoice,
  showingUsers,
  showView,
}: {
  isFetching: boolean;
  logs: Logs;
  onRefresh: () => void;
  onScope: (plane: 'platform' | 'self') => void;
  onView: (users: boolean) => void;
  /* Offered only to an operator who also has a customer account. */
  scopeChoice: boolean;
  showingUsers: boolean;
  showView: boolean;
}) {
  const { t } = logs;
  const { range } = useUsageRange();
  const [, setSearchParams] = useSearchParams();
  const apply = (patch: Partial<Logs['filters']>) =>
    logs.submitFilters({ ...logs.filters, ...patch });
  const status = ['2', '5'].includes(logs.filters.logType)
    ? logs.filters.logType
    : logs.filters.logType === '6'
      ? '5'
      : '0';
  return (
    <div className='logv2-toolbar'>
      <LogSearchBox
        admin={logs.isAdminUser}
        end={range.end}
        filters={logs.filters}
        onRequest={
          logs.isAdminUser
            ? undefined
            : (id) =>
                setSearchParams(
                  (current) => {
                    const next = new URLSearchParams(current);
                    next.set('request', id);
                    return next;
                  },
                  { replace: true },
                )
        }
        onSubmit={logs.submitFilters}
        start={range.start}
        t={t}
      />
      <div className='logv2-toolbar__rest'>
        <div className='logv2-toolbar__drops'>
          <ToolbarSelect
            name={t('page.console.log.lane.label')}
            onPick={(group) => apply({ group })}
            options={[
              { label: t('legacy.i18n.all.778fc8f994'), value: '' },
              { label: t('page.console.log.lane.stable'), value: 'stable' },
              { label: t('page.console.log.lane.agent'), value: 'agent' },
            ]}
            value={logs.filters.group || ''}
          />
          <ToolbarSelect
            name={t('page.console.log.column.status')}
            onPick={(logType) => apply({ logType })}
            options={[
              { label: t('legacy.i18n.all.778fc8f994'), value: '0' },
              { label: t('page.console.log.status.ok'), value: '2' },
              {
                label: t('page.console.log.status.failedOrDisconnected'),
                value: '5',
              },
            ]}
            value={status}
          />
          {scopeChoice ? (
            <ToolbarSelect
              name={t('page.console.log.scope.label')}
              onPick={(plane) => onScope(plane as 'platform' | 'self')}
              options={[
                {
                  label: t('page.console.log.scope.platform'),
                  value: 'platform',
                },
                { label: t('page.console.log.scope.self'), value: 'self' },
              ]}
              value={logs.isAdminUser ? 'platform' : 'self'}
            />
          ) : null}
        </div>
        <span className='logv2-toolbar__spacer' />
        {showView ? (
          <span
            className='logv2-seg logv2-toolbar__view'
            role='group'
            aria-label={t('page.console.log.view.label')}
          >
            <button
              data-owns-chrome
              aria-pressed={!showingUsers}
              className='logv2-seg__button'
              data-active={showingUsers ? undefined : 'true'}
              onClick={() => onView(false)}
              type='button'
            >
              {t('page.console.log.view.detail')}
            </button>
            <button
              data-owns-chrome
              aria-pressed={showingUsers}
              className='logv2-seg__button'
              data-active={showingUsers ? 'true' : undefined}
              onClick={() => onView(true)}
              type='button'
            >
              {t('page.console.log.view.users')}
            </button>
          </span>
        ) : null}
        <UsageRangePanel />
        <button
          data-owns-chrome
          aria-label={t('page.console.log.action.refresh')}
          className='logv2-toolbar__refresh'
          data-busy={isFetching || undefined}
          onClick={onRefresh}
          type='button'
        >
          <RefreshCw aria-hidden='true' size={17} />
        </button>
      </div>
    </div>
  );
}
