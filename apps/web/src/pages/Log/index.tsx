import {
  ChevronLeft,
  ChevronRight,
  Copy,
  RefreshCw,
  Settings,
  X,
} from 'lucide-react';
import React, {
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';
import { useSearchParams } from 'react-router-dom';
import { LogHistogram } from './log-histogram';
import {
  BudgetGuardPanel,
  UsageUserRanking,
  type LogViewMode,
} from './log-insights';
import {
  LogDetailPanel,
  NUMERIC_LOG_COLUMNS,
  PhoneLogCard,
  UsageLogFilters as UsageLogFiltersPanel,
  downloadUsageLogs,
  readBlobDownloadError,
  requestIdentity,
  renderLogCell,
  type LogCellContext,
  type LogRecord,
  type UsageRequestRecord,
} from './log-support';
import { SK } from './sessions/session-format';
import SessionsView from './sessions/SessionsView';
import { FilteredEmpty, LogsOnboarding } from './usage-empty';
import useOnboarding from '../../components/onboarding/useOnboarding';
import { Button } from '../../components/ui/button';
import { DropdownMenuItem } from '../../components/ui/dropdown-menu';
import { ErrorState } from '../../components/ui/error-state';
import { Modal } from '../../components/ui/modal';
import { Pagination } from '../../components/ui/pagination';
import { PendingValue } from '../../components/ui/pending';
import {
  ColumnVisibilityMenu,
  ConsoleTableFrame,
  DEFAULT_PAGE_SIZE_OPTIONS,
  InlineCode,
  MetricPill,
  TextStack,
  compactNumber,
  useColumnVisibility,
} from '../../components/ui/table-tools';
import { useConsoleScope } from '../../context/ConsoleScope';
import { rejectionLabelKey } from '../../features/projects/rejections';
import { asMicroUSD, formatMoney } from '../../helpers/money';
import { showError } from '../../helpers/utils';
import { useIsMobile } from '../../hooks/common/useIsMobile';
import {
  type UsageRangePreset,
  useUsageRange,
} from '../../hooks/usage-logs/usageRange';
import {
  LOG_COLUMN_KEYS,
  useSpendBudgetsQuery,
  useUsageLogRequestQuery,
  useUsageLogsQuery,
  useUsageUserAggregateQuery,
} from '../../hooks/usage-logs/useUsageLogsQuery';
import { UsageHeadSlotContext } from '../Usage/headSlot';
import './log-table.css';
import type { ConsoleColumnMeta } from '../../components/ui/table-tools';
import type { UsageProjectScope } from '../../hooks/usage-logs/usageProjectScope';
import type { UsageUserAggregateRow } from '../../hooks/usage-logs/useUsageLogsQuery';

/* How a log row is identified for selection. requestIdentity is the public
   request id and can be empty; the table already keys rows by `key`, so that is
   the reliable handle and the request id is only the fallback. */
const rowIdentity = (record: LogRecord) =>
  String((record as { key?: string | number }).key ?? requestIdentity(record));

type ScopeParam = 'result' | 'reason' | 'token_id' | 'user_id';

/* A deep link from a rejection chip or a Key row filters this table by
   project, result, reason and Key. Say so, and let each filter be dropped —
   silently filtered rows read as "the project barely gets any traffic". */
function ProjectScopeChips({
  onClear,
  projectName,
  scope,
  tokenName,
  userName,
}: {
  onClear: (param: ScopeParam | 'all') => void;
  projectName: string;
  scope?: UsageProjectScope;
  tokenName?: string;
  userName?: string;
}) {
  /* The reason labels live in the `projects` namespace, not this page's. */
  const { t } = useTranslation(['projects', 'translation'], {
    nsMode: 'fallback',
  });
  if (!scope?.project_id) return null;
  const chips: { key: ScopeParam; label: string }[] = [];
  if (scope.result === 'rejected')
    chips.push({ key: 'result', label: t('page.console.log.scope.rejected') });
  if (scope.reason)
    chips.push({
      key: 'reason',
      label: t('page.console.log.scope.reason', {
        reason: t(rejectionLabelKey(scope.reason)),
      }),
    });
  if (scope.user_id)
    chips.push({
      key: 'user_id',
      label: t('page.console.log.scope.member', {
        name: userName || scope.user_id,
      }),
    });
  if (scope.token_id)
    chips.push({
      key: 'token_id',
      label: t('page.console.log.scope.key', {
        name: tokenName || scope.token_id,
      }),
    });
  if (!chips.length) return null;
  return (
    <div className='logv2-scopechips'>
      <span className='logv2-scopechips__lb'>
        {t('page.console.log.scope.filtering')}
      </span>
      <span className='pj-rsn' data-tone='mute' data-compact>
        {t('page.console.log.scope.project', { name: projectName })}
      </span>
      {chips.map((chip) => (
        <button
          className='logv2-scopechip'
          key={chip.key}
          onClick={() => onClear(chip.key)}
          type='button'
        >
          {chip.label}
          <X aria-hidden='true' size={12} />
        </button>
      ))}
      {chips.length > 1 ? (
        <button
          className='pj-linkbtn'
          onClick={() => onClear('all')}
          type='button'
        >
          {t('page.console.log.scope.clearAll')}
        </button>
      ) : null}
    </div>
  );
}

const Token = () => {
  const logs = useUsageLogsQuery();
  const { t } = logs;
  const { range, setPreset } = useUsageRange();
  const { availableScopes, setActiveScope } = useConsoleScope();
  const headSlot = useContext(UsageHeadSlotContext);
  const platformScope = availableScopes.find(
    (scope) => scope.plane === 'platform',
  );
  const customerScope = availableScopes.find(
    (scope) => scope.plane === 'customer',
  );
  const [searchParams, setSearchParams] = useSearchParams();
  /* 平台全局 is the operator's default; 仅我自己 lives in the address only,
     so it never sticks to the next visit. */
  const selectLogScope = (plane: 'platform' | 'self') => {
    if (plane === 'platform' && platformScope) setActiveScope(platformScope.id);
    const next = new URLSearchParams(searchParams);
    if (plane === 'self') next.set('scope', 'self');
    else next.delete('scope');
    if (next.has('project_id')) {
      for (const key of [
        'project_id',
        'result',
        'reason',
        'token_id',
        'user_id',
      ])
        next.delete(key);
    }
    setSearchParams(next, { replace: true });
  };
  const clearScopeParam = useCallback(
    (param: ScopeParam | 'all') => {
      const next = new URLSearchParams(searchParams);
      if (param === 'all')
        for (const key of ['result', 'reason', 'token_id', 'user_id'])
          next.delete(key);
      else next.delete(param);
      /* A reason without a result reads as a filter that is not applied. */
      if (param === 'result') next.delete('reason');
      setSearchParams(next, { replace: true });
    },
    [searchParams, setSearchParams],
  );
  const narrow = useIsMobile();
  const { state: onboarding } = useOnboarding();
  const [viewMode, setViewMode] = useState<LogViewMode>('requests');
  const [selectedRequest, setSelectedRequest] = useState<LogRecord | null>(
    null,
  );
  const [requestRevealVersion, setRequestRevealVersion] = useState(0);
  const revealedRef = useRef(-1);
  const selectRequest = useCallback(
    (record: LogRecord) => {
      const alreadyOpen =
        selectedRequest !== null &&
        rowIdentity(selectedRequest) === rowIdentity(record);
      setSelectedRequest(alreadyOpen ? null : record);
      setRequestRevealVersion((current) => current + 1);
      /* Closing drops the request from the address too, or the deep-link
         effect below would open it again. */
      const id = requestIdentity(record);
      const next = new URLSearchParams(searchParams);
      if (alreadyOpen) next.delete('request');
      else if (id) next.set('request', id);
      if (next.toString() !== searchParams.toString()) {
        setSearchParams(next, { replace: true });
      }
    },
    [searchParams, selectedRequest, setSearchParams],
  );
  const selectedRequestId = selectedRequest
    ? requestIdentity(selectedRequest)
    : '';
  /* A row expands in place — but a deep link can name a request that is not on
     this page at all, fetched on its own. That one has no row to sit under, so
     it renders as a standalone panel above the list instead of silently not
     appearing. */
  const selectionOnPage = Boolean(
    selectedRequestId &&
    logs.usageLogs.some(
      (record) => requestIdentity(record) === selectedRequestId,
    ),
  );

  const requested = searchParams.get('request') || '';
  const requestedFromPage = useMemo(
    () =>
      logs.usageLogs.find((record) => requestIdentity(record) === requested) as
        | UsageRequestRecord
        | undefined,
    [logs.usageLogs, requested],
  );
  const requestedQuery = useUsageLogRequestQuery({
    admin: logs.isAdminUser,
    enabled: Boolean(requested && !requestedFromPage),
    requestId: requested,
  });

  useEffect(() => {
    if (!requested) return;
    const match = requestedFromPage || requestedQuery.data;
    if (match) {
      setSelectedRequest(match as LogRecord);
    } else if (!requestedQuery.isFetching) {
      setSelectedRequest(null);
    }
  }, [
    requested,
    requestedFromPage,
    requestedQuery.data,
    requestedQuery.isFetching,
  ]);

  useEffect(() => {
    if (!logs.isAdminUser && viewMode === 'budgets') {
      setViewMode('requests');
    }
  }, [logs.isAdminUser, viewMode]);

  // 请求 | 会话 are the page's two views; 明细 / 用户 is a body switch inside
  // the request view: same filters, same window, same stat tiles. Both live
  // in the URL so refresh and back keep them.
  const showingSessions = searchParams.get('view') === 'sessions';
  const usersRequested = searchParams.get('view') === 'users';
  const showingUsers =
    usersRequested && viewMode === 'requests' && logs.isAdminUser;
  const setUsersView = useCallback(
    (next: boolean) => {
      const params = new URLSearchParams(searchParams);
      if (next) {
        params.set('view', 'users');
      } else {
        params.delete('view');
      }
      setSearchParams(params, { replace: true });
    },
    [searchParams, setSearchParams],
  );
  useEffect(() => {
    if (usersRequested && !logs.isAdminUser) {
      setUsersView(false);
    }
  }, [logs.isAdminUser, setUsersView, usersRequested]);

  const userAggregateQuery = useUsageUserAggregateQuery({
    admin: logs.isAdminUser,
    enabled: showingUsers,
    filters: logs.filters,
  });
  const userRows = useMemo(
    () =>
      [...(userAggregateQuery.data || [])].sort(
        (a, b) =>
          Number(b.amount_microusd || 0) - Number(a.amount_microusd || 0),
      ),
    [userAggregateQuery.data],
  );
  const userRowsTotalMicrousd = userRows.reduce(
    (sum, row) => sum + Number(row.amount_microusd || 0),
    0,
  );
  const userRowsPeakMicrousd = userRows.reduce(
    (peak, row) => Math.max(peak, Number(row.amount_microusd || 0)),
    0,
  );
  const drillIntoUser = useCallback(
    (row: UsageUserAggregateRow) => {
      logs.submitFilters({
        ...logs.filters,
        user_id: String(row.id || ''),
        username: String(row.name || ''),
      });
      setUsersView(false);
    },
    [logs, setUsersView],
  );

  const showingBudgets = viewMode === 'budgets';
  const budgetQuery = useSpendBudgetsQuery(logs.isAdminUser && showingBudgets);

  /* Name the member and the Key in the chips from the rows already loaded;
     fall back to the opaque id rather than fetching just for a label. */
  const scopeUserName = useMemo(
    () =>
      logs.usageLogs.find(
        (row: LogRecord) => String(row.user_id ?? '') === logs.project?.user_id,
      )?.username,
    [logs.project?.user_id, logs.usageLogs],
  );
  const scopeTokenName = useMemo(
    () =>
      logs.usageLogs.find(
        (row: LogRecord) => Boolean(logs.project?.token_id) && row.token_name,
      )?.token_name,
    [logs.project?.token_id, logs.usageLogs],
  );

  const columnMeta = useMemo<ConsoleColumnMeta[]>(() => {
    const adminOnly = (meta: ConsoleColumnMeta[]) =>
      logs.isAdminUser ? meta : [];
    return [
      { id: LOG_COLUMN_KEYS.TIME, label: t('page.console.log.column.time') },
      {
        id: LOG_COLUMN_KEYS.SESSION,
        label: t(`${SK}.list.col.sessionColumn`, { defaultValue: '会话' }),
        defaultHidden: true,
      },
      // Attribution is the first thing an operator reads on a platform-wide
      // table, so the user column sits next to the timestamp and ships on.
      ...adminOnly([
        {
          id: LOG_COLUMN_KEYS.USERNAME,
          label: t('page.console.log.column.user'),
        },
      ]),
      {
        id: LOG_COLUMN_KEYS.TYPE,
        label: t('page.console.log.column.status'),
        defaultHidden: true,
      },
      // Inside a shared project a rejected row has to say WHY it was rejected;
      // the platform-wide table keeps its original columns.
      ...(logs.project?.project_id
        ? [
            {
              id: LOG_COLUMN_KEYS.REASON,
              label: t('page.console.log.column.reason'),
            },
          ]
        : []),
      // The lane (稳定 / Agent) is part of "which model answered", so it rides
      // in the model cell instead of a hidden 分组 column.
      {
        id: LOG_COLUMN_KEYS.MODEL,
        label: t('page.console.log.column.modelLane'),
      },
      { id: LOG_COLUMN_KEYS.TOKEN, label: t('page.console.log.column.key') },
      { id: LOG_COLUMN_KEYS.COST, label: t('page.console.log.column.cost') },
      {
        id: LOG_COLUMN_KEYS.PROMPT,
        label: t('page.console.log.column.input', { defaultValue: '输入' }),
      },
      {
        id: LOG_COLUMN_KEYS.COMPLETION,
        label: t('page.console.log.column.output', { defaultValue: '输出' }),
      },
      {
        id: LOG_COLUMN_KEYS.SPEED,
        label: t('page.console.log.column.speed', { defaultValue: '速度' }),
      },
      {
        id: LOG_COLUMN_KEYS.USE_TIME,
        label: t('page.console.log.column.latencyFirst'),
        defaultHidden: true,
      },
      ...adminOnly([
        {
          id: LOG_COLUMN_KEYS.CHANNEL,
          label: t('page.console.log.column.channel'),
        },
        {
          id: LOG_COLUMN_KEYS.RETRY,
          label: t('page.console.log.column.retry'),
        },
      ]),
      {
        id: LOG_COLUMN_KEYS.IP,
        label: t('page.console.log.column.ip'),
        defaultHidden: true,
      },
    ];
  }, [logs.isAdminUser, logs.project?.project_id, t]);
  const columnVisibility = useColumnVisibility(
    logs.isAdminUser
      ? 'page-console-log-columns-admin-v8'
      : 'page-console-log-columns-user-v8',
    columnMeta,
  );
  const cellContext = useMemo<LogCellContext>(
    () => ({
      copyText: logs.copyText,
      isAdminUser: logs.isAdminUser,
      isOpen: (record: LogRecord) =>
        Boolean(selectedRequestId) &&
        requestIdentity(record) === selectedRequestId,
      onOpen: selectRequest,
      showUserInfo: logs.showUserInfo,
      t,
    }),
    [logs, selectRequest, selectedRequestId, t],
  );
  /* A new account sees how to make its first call; a range or filter with
     nothing in it says so and offers the way back. */
  const firstRun =
    !logs.isLoading &&
    !logs.listError &&
    logs.usageLogs.length === 0 &&
    !logs.filtersActive &&
    onboarding?.has_request === false;
  const widerPreset =
    /* Phones offer three presets, so 90 天 is not one to switch to. */
    (
      { '24h': '7d', '7d': '30d', '30d': narrow ? undefined : '90d' } as Record<
        string,
        UsageRangePreset | undefined
      >
    )[range.preset];
  const listError = logs.listError ? (
    <ErrorState
      action={
        <Button onClick={logs.retryList} size='sm' variant='secondary'>
          {t('common.retry', { defaultValue: '重试' })}
        </Button>
      }
      error={logs.listError}
    />
  ) : null;
  const filteredEmpty = (
    <FilteredEmpty
      actions={
        logs.filtersActive || widerPreset ? (
          <>
            {logs.filtersActive ? (
              <Button
                onClick={logs.resetFilters}
                size='sm'
                type='button'
                variant='secondary'
              >
                {t('page.console.usage.empty.clearFilters', {
                  defaultValue: '清空全部筛选',
                })}
              </Button>
            ) : null}
            {widerPreset ? (
              <Button
                onClick={() => setPreset(widerPreset)}
                size='sm'
                type='button'
                variant='ghost'
              >
                {t('page.console.usage.empty.widen', {
                  defaultValue: '切到过去 {{range}}',
                  range: t(`${SK}.range.${widerPreset}`),
                })}
              </Button>
            ) : null}
          </>
        ) : null
      }
      title={
        range.preset === 'custom'
          ? t('page.console.usage.empty.noneCustom', {
              defaultValue: '这段时间没有符合条件的调用',
            })
          : t('page.console.usage.empty.noneInRange', {
              defaultValue: '过去 {{range}}没有符合条件的调用',
              range: t(`${SK}.range.${range.preset}`),
            })
      }
    />
  );
  const listEmpty = listError ?? filteredEmpty;

  const exportLogs = async (format: 'csv' | 'xlsx') => {
    try {
      await downloadUsageLogs(logs, format);
    } catch (error) {
      showError(
        await readBlobDownloadError(error),
        t('page.console.log.action.exportFailed'),
      );
    }
  };

  /* The operator's scope switch rides in the 筛选 popover; when it is set to
     仅我自己 a chip says so above the table and drops back to 平台全局. */
  const scopeSwitch =
    platformScope && customerScope ? (
      <span className='logv2-seg'>
        <button
          data-owns-chrome
          type='button'
          aria-pressed={logs.isAdminUser}
          className='logv2-seg__button'
          data-active={logs.isAdminUser ? 'true' : undefined}
          onClick={() => selectLogScope('platform')}
        >
          {t('page.console.log.scope.platform', {
            defaultValue: '平台全局',
          })}
        </button>
        <button
          data-owns-chrome
          type='button'
          aria-pressed={!logs.isAdminUser}
          className='logv2-seg__button'
          data-active={!logs.isAdminUser ? 'true' : undefined}
          onClick={() => selectLogScope('self')}
        >
          {t('page.console.log.scope.self', {
            defaultValue: '仅我自己',
          })}
        </button>
      </span>
    ) : null;
  const scopeChip =
    platformScope && customerScope && !logs.isAdminUser ? (
      <span className='logv2-filter-chip'>
        {t('page.console.log.filter.chipScope', {
          defaultValue: '范围：{{value}}',
          value: t('page.console.log.scope.self', { defaultValue: '仅我自己' }),
        })}
        <button
          type='button'
          aria-label={t('page.console.log.scope.platform', {
            defaultValue: '平台全局',
          })}
          onClick={() => selectLogScope('platform')}
        >
          <X aria-hidden='true' size={12} />
        </button>
      </span>
    ) : null;
  /* 用户消费 is chosen inside 筛选 too, so a chip says it is on. */
  const viewChip = showingUsers ? (
    <span className='logv2-filter-chip'>
      {t('page.console.log.filter.chipView', {
        defaultValue: '视图：{{value}}',
        value: t('page.console.log.view.users'),
      })}
      <button
        type='button'
        aria-label={t('page.console.log.view.detail')}
        onClick={() => setUsersView(false)}
      >
        <X aria-hidden='true' size={12} />
      </button>
    </span>
  ) : null;
  /* 清除全部 puts both back. The two never show together: 仅我自己 is not
     the platform view, and only the platform view has 用户消费. */
  const resetLogView = () => {
    if (scopeChip) selectLogScope('platform');
    else if (viewChip) setUsersView(false);
  };

  /* The head carries 刷新 beside 筛选 and the range; 列 and 导出 sit in the
     table's own gear menu. */
  const refreshCurrent = showingBudgets
    ? budgetQuery.refresh
    : showingUsers
      ? () => void userAggregateQuery.refetch()
      : logs.refresh;
  const headTools = headSlot
    ? createPortal(
        <Button
          aria-label={t('page.console.log.action.refresh', {
            defaultValue: '刷新',
          })}
          className='usage-head-refresh'
          size='sm'
          variant='ghost'
          onClick={() => refreshCurrent()}
        >
          <RefreshCw aria-hidden='true' size={15} />
        </Button>,
        headSlot,
      )
    : null;
  /* 页底: the count, then what the range cost. The stat answers spend for
     the whole range; under a 失败 or other non-consume filter the rows cost
     nothing, so the spend is left out. */
  const rangeSpend =
    !logs.statLoading && ['', '0', '2'].includes(logs.filters.logType || '')
      ? Number(logs.stat.amount_microusd || 0)
      : null;
  const rangeName = t(`page.console.overview.recent.${range.preset}`);
  const footSummary = logs.isLoading ? (
    <PendingValue chars={18} />
  ) : (
    [
      t(
        logs.totalAtLeast
          ? 'page.console.log.footer.summaryAtLeast'
          : 'page.console.log.footer.summary',
        {
          defaultValue: '共 {{total}} 条',
          total: Number(logs.total).toLocaleString('en-US'),
        },
      ),
      rangeSpend === null
        ? ''
        : t('page.console.log.footer.rangeSpend', {
            cost: formatMoney(asMicroUSD(rangeSpend), 2),
            defaultValue: '{{range}} {{cost}}',
            range: rangeName,
          }),
    ]
      .filter(Boolean)
      .join(' · ')
  );
  const hasNextLogPage = logs.totalAtLeast
    ? logs.usageLogs.length >= logs.pageSize
    : logs.page * logs.pageSize < logs.total;
  const gearMenu = (
    <ColumnVisibilityMenu
      extra={
        <>
          <DropdownMenuItem onSelect={() => exportLogs('csv')}>
            {t('page.console.log.action.exportCsv')}
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={() => exportLogs('xlsx')}>
            {t('page.console.log.action.exportXlsx')}
          </DropdownMenuItem>
        </>
      }
      icon={<Settings aria-hidden='true' size={15} />}
      iconOnly
      t={t}
      columns={columnMeta}
      value={columnVisibility.value}
      onChange={columnVisibility.setColumnVisible}
    />
  );

  if (showingSessions) {
    return <SessionsView admin={logs.isAdminUser} t={t} />;
  }

  return (
    <>
      {headTools}
      <ConsoleTableFrame
        showRefresh={false}
        className='usage-log-page'
        filtersAsForm={false}
        t={t}
        title={null}
        compact
        isFetching={
          showingBudgets
            ? budgetQuery.isFetching
            : showingUsers
              ? userAggregateQuery.isFetching
              : logs.isFetching
        }
        onRefresh={
          showingBudgets
            ? budgetQuery.refresh
            : showingUsers
              ? () => userAggregateQuery.refetch()
              : logs.refresh
        }
        stats={
          showingBudgets ? (
            <div className='flex flex-wrap gap-2'>
              <MetricPill
                label={t('page.console.log.budget.metric.rules')}
                value={compactNumber(budgetQuery.budgets.length)}
                variant='info'
              />
              <MetricPill
                label={t('page.console.log.budget.metric.alerts')}
                value={compactNumber(budgetQuery.alerts.length)}
                variant='warning'
              />
              <MetricPill
                label={t('page.console.log.budget.metric.blocks')}
                value={compactNumber(
                  budgetQuery.alerts.filter(
                    (alert) => alert.alert_type === 'blocked',
                  ).length,
                )}
                variant='danger'
              />
            </div>
          ) : null
        }
        filters={
          showingBudgets ? null : (
            <>
              <ProjectScopeChips
                onClear={clearScopeParam}
                projectName={
                  availableScopes.find(
                    (scope) => scope.project?.id === logs.project?.project_id,
                  )?.label ??
                  logs.project?.project_id ??
                  ''
                }
                scope={logs.project}
                tokenName={scopeTokenName}
                userName={scopeUserName}
              />
              <UsageLogFiltersPanel
                headSlot={headSlot}
                logs={logs}
                scope={scopeSwitch}
                viewNarrowed={(scopeChip ? 1 : 0) + (viewChip ? 1 : 0)}
                onResetView={resetLogView}
                scopeChip={
                  scopeChip || viewChip ? (
                    <>
                      {scopeChip}
                      {viewChip}
                    </>
                  ) : null
                }
                viewSwitcher={
                  logs.isAdminUser && viewMode === 'requests' ? (
                    <span className='logv2-seg'>
                      <button
                        data-owns-chrome
                        type='button'
                        aria-pressed={!showingUsers}
                        className='logv2-seg__button'
                        data-active={showingUsers ? undefined : 'true'}
                        onClick={() => setUsersView(false)}
                      >
                        {t('page.console.log.view.detail', {
                          defaultValue: '明细',
                        })}
                      </button>
                      <button
                        data-owns-chrome
                        type='button'
                        aria-pressed={showingUsers}
                        className='logv2-seg__button'
                        data-active={showingUsers ? 'true' : undefined}
                        onClick={() => setUsersView(true)}
                      >
                        {t('page.console.log.view.users', {
                          defaultValue: '用户',
                        })}
                      </button>
                    </span>
                  ) : null
                }
              />
            </>
          )
        }
      >
        {showingBudgets ? (
          <BudgetGuardPanel query={budgetQuery} t={t} />
        ) : showingUsers ? (
          <UsageUserRanking
            loading={userAggregateQuery.isLoading}
            onDrill={drillIntoUser}
            peakMicrousd={userRowsPeakMicrousd}
            rows={userRows}
            t={t}
            totalMicrousd={userRowsTotalMicrousd}
          />
        ) : firstRun ? (
          <LogsOnboarding />
        ) : (
          <div className='usage-investigation'>
            <div className='usage-investigation__master'>
              {selectedRequest && !selectionOnPage ? (
                <div
                  aria-label='Selected request receipt'
                  className='logv2-card logv2-receipt logv2-receipt--offpage'
                  ref={(node) => {
                    if (node && requestRevealVersion !== revealedRef.current) {
                      revealedRef.current = requestRevealVersion;
                      node.focus({ preventScroll: true });
                    }
                  }}
                  tabIndex={-1}
                >
                  <LogDetailPanel
                    record={selectedRequest}
                    standalone
                    t={t}
                    copyText={logs.copyText}
                    isAdminUser={logs.isAdminUser}
                  />
                </div>
              ) : null}
              <div className='logv2-card logv2-desktop-master'>
                <LogHistogram
                  loading={logs.statLoading}
                  preset={range.preset}
                  range={range}
                  stat={logs.stat}
                />
                {/* While the page is in flight the table holds a page's
                    worth of height, so the pager under it holds still. Once
                    the answer is here the table is as tall as its rows. */}
                <div
                  className='logv2-scroll'
                  style={
                    {
                      '--logv2-page-rows': logs.isLoading
                        ? Math.min(logs.pageSize || 10, 10)
                        : 0,
                    } as React.CSSProperties
                  }
                >
                  <table className='logv2-table'>
                    <thead>
                      <tr>
                        {columnVisibility.visibleColumns.map((column) => (
                          <th
                            key={column.id}
                            className={
                              NUMERIC_LOG_COLUMNS.has(column.id)
                                ? 'logv2-num'
                                : undefined
                            }
                          >
                            {column.label}
                          </th>
                        ))}
                        <th className='logv2-gear'>{gearMenu}</th>
                      </tr>
                    </thead>
                    <tbody>
                      {logs.isLoading ? (
                        /* One "加载中…" row, and everything under the table —
                           the pager, the investigation panel — sat a few
                           dozen pixels from the top and was thrown down when
                           the rows arrived (measured: 0.17 layout shift, the
                           worst in the console). The outline is the page the
                           query is about to return, at its height. */
                        Array.from({
                          length: Math.min(logs.pageSize || 10, 10),
                        }).map((_unused, rowIndex) => (
                          <tr aria-hidden='true' key={`pending-${rowIndex}`}>
                            {columnVisibility.visibleColumns.map((column) => (
                              <td
                                className={
                                  NUMERIC_LOG_COLUMNS.has(column.id)
                                    ? 'logv2-num'
                                    : undefined
                                }
                                key={column.id}
                              >
                                <PendingValue chars={6} />
                              </td>
                            ))}
                            <td />
                          </tr>
                        ))
                      ) : logs.usageLogs.length === 0 ? (
                        <tr data-empty>
                          <td
                            colSpan={columnVisibility.visibleColumns.length + 1}
                          >
                            {listEmpty}
                          </td>
                        </tr>
                      ) : (
                        logs.usageLogs.flatMap((record) => {
                          const isOpen = Boolean(
                            selectedRequestId &&
                            requestIdentity(record) === selectedRequestId,
                          );
                          return [
                            <tr
                              key={record.key}
                              className='logv2-row'
                              data-selected={isOpen ? 'true' : undefined}
                              onClick={() => selectRequest(record)}
                            >
                              {columnVisibility.visibleColumns.map((column) => (
                                <td
                                  key={column.id}
                                  className={
                                    NUMERIC_LOG_COLUMNS.has(column.id)
                                      ? 'logv2-num'
                                      : undefined
                                  }
                                >
                                  {renderLogCell(
                                    column.id,
                                    record,
                                    cellContext,
                                  )}
                                </td>
                              ))}
                              <td />
                            </tr>,
                            isOpen ? (
                              <tr
                                className='logv2-detail-row'
                                key={`${record.key}-detail`}
                              >
                                <td
                                  colSpan={
                                    columnVisibility.visibleColumns.length + 1
                                  }
                                >
                                  {/* Focus moves here on open so the detail is
                                      announced and keyboard-reachable, but with
                                      preventScroll: the reader keeps their
                                      place in the list. */}
                                  <div
                                    aria-label='Selected request receipt'
                                    className='logv2-receipt'
                                    ref={(node) => {
                                      if (
                                        node &&
                                        requestRevealVersion !==
                                          revealedRef.current
                                      ) {
                                        revealedRef.current =
                                          requestRevealVersion;
                                        node.focus({ preventScroll: true });
                                      }
                                    }}
                                    tabIndex={-1}
                                  >
                                    <LogDetailPanel
                                      record={record}
                                      t={t}
                                      copyText={logs.copyText}
                                      isAdminUser={logs.isAdminUser}
                                    />
                                  </div>
                                </td>
                              </tr>
                            ) : null,
                          ];
                        })
                      )}
                    </tbody>
                  </table>
                </div>
                {logs.total > logs.pageSize || logs.page > 1 ? (
                  <div className='logv2-foot'>
                    <span className='logv2-foot__summary'>{footSummary}</span>
                    <Pagination
                      currentPage={logs.page}
                      pageSize={logs.pageSize}
                      total={logs.total}
                      totalAtLeast={logs.totalAtLeast}
                      hasNextPage={logs.usageLogs.length >= logs.pageSize}
                      showTotal={false}
                      showSizeChanger
                      sizeChangerLast
                      pageSizeOpts={DEFAULT_PAGE_SIZE_OPTIONS}
                      onPageChange={logs.setPage}
                      onPageSizeChange={logs.setPageSize}
                    />
                  </div>
                ) : null}
              </div>
              <div className='logv2-mobile-master'>
                {/* The card list gets the same disclosure as the table: the
                    detail belongs to one row and opens under it, on either
                    layout. */}
                <div className='logv2-card'>
                  <LogHistogram
                    loading={logs.statLoading}
                    preset={range.preset}
                    range={range}
                    stat={logs.stat}
                  />
                </div>
                {logs.isLoading ? (
                  <div aria-hidden='true' className='logv2-pcards'>
                    {Array.from({ length: 4 }, (_, index) => (
                      <span className='logv2-pcard' key={index}>
                        <PendingValue chars={24} />
                        <PendingValue chars={18} />
                        <PendingValue chars={14} />
                      </span>
                    ))}
                  </div>
                ) : logs.usageLogs.length === 0 ? (
                  listEmpty
                ) : (
                  <div className='logv2-pcards'>
                    {logs.usageLogs.map((record: LogRecord) => (
                      <PhoneLogCard
                        ctx={cellContext}
                        key={String(record.key)}
                        record={record}
                      />
                    ))}
                  </div>
                )}
                {narrow && selectedRequest ? (
                  <Modal
                    body={
                      <div className='logv2-receipt logv2-psheet'>
                        <LogDetailPanel
                          record={selectedRequest}
                          t={t}
                          copyText={logs.copyText}
                          isAdminUser={logs.isAdminUser}
                        />
                      </div>
                    }
                    closeLabel={t('common.close')}
                    description={[
                      selectedRequest.timestamp2string,
                      selectedRequest.token_name,
                    ]
                      .filter(Boolean)
                      .join(' · ')}
                    footer={
                      selectedRequestId ? (
                        <div className='logv2-psheet__foot'>
                          <span>
                            <span>Request ID</span>
                            <b>{selectedRequestId}</b>
                          </span>
                          <Button
                            onClick={() => logs.copyText(selectedRequestId)}
                            type='button'
                            variant='primary'
                          >
                            <Copy aria-hidden='true' size={15} />
                            {t('page.console.log.phone.copyId', {
                              defaultValue: '复制 Request ID',
                            })}
                          </Button>
                        </div>
                      ) : null
                    }
                    onOpenChange={(open) => {
                      if (!open) selectRequest(selectedRequest);
                    }}
                    open
                    sheet='full'
                    title={renderLogCell(
                      LOG_COLUMN_KEYS.MODEL,
                      selectedRequest,
                      cellContext,
                    )}
                  />
                ) : null}
                {logs.total > logs.pageSize || logs.page > 1 ? (
                  <div className='logv2-foot logv2-mobile-foot'>
                    <span className='logv2-foot__summary'>{footSummary}</span>
                    {/* A phone has room for one page at a time: step back or
                        on, with the page you are on between. */}
                    <nav
                      className='logv2-mpager'
                      aria-label={t('legacy.i18n.pagination.88b6b4f79a')}
                    >
                      <button
                        type='button'
                        disabled={logs.page <= 1}
                        onClick={() => logs.setPage(logs.page - 1)}
                        aria-label={t('legacy.i18n.previous_page.b41561d807')}
                      >
                        <ChevronLeft aria-hidden='true' size={16} />
                      </button>
                      <span>
                        {t('page.console.log.footer.page', {
                          defaultValue: '第 {{page}} 页',
                          page: logs.page,
                        })}
                      </span>
                      <button
                        type='button'
                        disabled={!hasNextLogPage}
                        onClick={() => logs.setPage(logs.page + 1)}
                        aria-label={t('legacy.i18n.next_page.67a246a344')}
                      >
                        <ChevronRight aria-hidden='true' size={16} />
                      </button>
                    </nav>
                  </div>
                ) : null}
              </div>
            </div>
          </div>
        )}
      </ConsoleTableFrame>
      <Modal
        open={Boolean(logs.userInfo)}
        onOpenChange={(open) => {
          if (!open) {
            logs.setUserInfo(null);
          }
        }}
        title={t('legacy.i18n.user_information.55c26aba77')}
        body={
          logs.userInfo ? (
            <div className='grid gap-2 text-sm text-[var(--ui-text)]'>
              <TextStack
                title={logs.userInfo.username || logs.userInfo.display_name}
                description={logs.userInfo.email}
              />
              <div className='grid grid-cols-2 gap-2'>
                <InlineCode>
                  {t('page.console.tables.idValue', {
                    id: logs.userInfo.id,
                  })}
                </InlineCode>
                <InlineCode>{logs.userInfo.group || '-'}</InlineCode>
              </div>
            </div>
          ) : null
        }
      />
    </>
  );
};

export default Token;
