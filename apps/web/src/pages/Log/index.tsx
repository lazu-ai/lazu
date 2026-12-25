import {
  ChevronLeft,
  ChevronRight,
  Copy,
  SlidersVertical,
  X,
} from 'lucide-react';
import React, {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import { useTranslation } from 'react-i18next';
import { useSearchParams } from 'react-router-dom';
import {
  BudgetGuardPanel,
  UsageUserRanking,
  type LogViewMode,
} from './log-insights';
import { LogOverview } from './log-overview';
import {
  LogDetailPanel,
  NUMERIC_LOG_COLUMNS,
  PhoneLogCard,
  requestIdentity,
  renderLogCell,
  servingChannelId,
  type LogCellContext,
  type LogRecord,
  type UsageRequestRecord,
} from './log-support';
import { LogToolbar, REQUEST_PARAM } from './LogToolbar';
import { SK } from './sessions/session-format';
import { SESSION_PARAMS } from './sessions/session-params';
import SessionsView from './sessions/SessionsView';
import { FilteredEmpty, LogsOnboarding } from './usage-empty';
import { UsageExport } from './UsageExportDialog';
import useOnboarding from '../../components/onboarding/useOnboarding';
import { Button } from '../../components/ui/button';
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
import {
  isProjectRejection,
  rejectionLabelKey,
} from '../../features/projects/rejections';
import { asMicroUSD, formatMoney } from '../../helpers/money';
import { useIsMobile } from '../../hooks/common/useIsMobile';
import {
  type UsageRangePreset,
  useUsageRange,
} from '../../hooks/usage-logs/usageRange';
import {
  LOG_COLUMN_KEYS,
  getDefaultUsageLogFilters,
  type UsageLogFilters,
  useSpendBudgetsQuery,
  useUsageLogRequestQuery,
  useUsageLogRequestRowsQuery,
  useUsageLogsQuery,
  useUsageUserAggregateQuery,
} from '../../hooks/usage-logs/useUsageLogsQuery';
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
  /* Project rules have their own copy. Other reasons use the request log. */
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
        reason: isProjectRejection(scope.reason)
          ? t(rejectionLabelKey(scope.reason))
          : t(`page.console.log.fail.${scope.reason}`, {
              defaultValue: t(rejectionLabelKey(scope.reason)),
              nsSeparator: false,
            }),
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
    /* A user, a page and an open session belong to the scope they were
       picked in. */
    for (const key of [
      SESSION_PARAMS.user,
      SESSION_PARAMS.page,
      SESSION_PARAMS.open,
    ])
      next.delete(key);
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

  /* A request opened by its ID: the table holds its rows alone, the first
     charge or failure open under it; the filters and the range wait. */
  const lookupId = searchParams.get(REQUEST_PARAM) || '';
  const lookup = useUsageLogRequestRowsQuery({
    admin: logs.isAdminUser,
    enabled: Boolean(lookupId),
    requestId: lookupId,
  });
  const lookupRows = useMemo(
    () => (lookup.data ?? []) as LogRecord[],
    [lookup.data],
  );
  const [lookupPick, setLookupPick] = useState<{
    id: string;
    key: string;
  } | null>(null);
  const lookupOpenKey =
    lookupPick?.id === lookupId
      ? lookupPick.key
      : String(
          (
            lookupRows.find((record) => Number(record.type) !== 6) ??
            lookupRows[0]
          )?.key ?? '',
        );
  const listRows = lookupId ? lookupRows : logs.usageLogs;
  const listLoading = lookupId ? lookup.isLoading : logs.isLoading;
  const isRowOpen = (record: LogRecord) =>
    lookupId && !narrow
      ? String(record.key) === lookupOpenKey
      : Boolean(selectedRequestId) &&
        requestIdentity(record) === selectedRequestId;
  /* A phone opens a row as a sheet, in either mode. */
  const openRow = (record: LogRecord) =>
    lookupId && !narrow
      ? setLookupPick({
          id: lookupId,
          key: String(record.key) === lookupOpenKey ? '' : String(record.key),
        })
      : selectRequest(record);
  /* 该用户前后 1 小时 / 该渠道前后 1 小时: the list around the request, by
     the same user or channel, with the request open in it. */
  const pivot = (record: LogRecord, patch: Partial<UsageLogFilters>) => {
    const at = Number(record.created_at) || 0;
    const next = new URLSearchParams(searchParams);
    for (const key of [
      REQUEST_PARAM,
      'range',
      'from',
      'to',
      'owner',
      'user_id',
      'channel',
      'key',
      'model',
      'model_name',
      'type',
    ])
      next.delete(key);
    next.set('start_timestamp', String(at - 3600));
    next.set('end_timestamp', String(at + 3600));
    if (patch.user_id) next.set('user_id', patch.user_id);
    if (patch.username) next.set('owner', patch.username);
    if (patch.channel) next.set('channel', patch.channel);
    const id = requestIdentity(record);
    if (id) next.set('request', id);
    logs.resetFilters();
    logs.submitFilters({ ...getDefaultUsageLogFilters(), ...patch });
    setSearchParams(next);
  };
  const pivots = (record: LogRecord) => {
    if (!lookupId || !logs.isAdminUser) return null;
    const userId = String(record.user_id || '');
    const channel = servingChannelId(record);
    if (!userId && !channel) return null;
    return (
      <>
        {userId ? (
          <button
            className='logv2-tbtn'
            data-owns-chrome
            onClick={() =>
              pivot(record, {
                user_id: userId,
                username: String(record.username || ''),
              })
            }
            type='button'
          >
            {t('page.console.log.request.aroundUser')}
          </button>
        ) : null}
        {channel ? (
          <button
            className='logv2-tbtn'
            data-owns-chrome
            onClick={() => pivot(record, { channel })}
            type='button'
          >
            {t('page.console.log.request.aroundChannel')}
          </button>
        ) : null}
      </>
    );
  };

  const requested = searchParams.get('request') || '';
  const requestedFromPage = useMemo(
    () =>
      listRows.find((record) => requestIdentity(record) === requested) as
        | UsageRequestRecord
        | undefined,
    [listRows, requested],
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
      { id: LOG_COLUMN_KEYS.TYPE, label: t('page.console.log.column.status') },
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
      { id: LOG_COLUMN_KEYS.MODEL, label: t('page.console.log.column.model') },
      { id: LOG_COLUMN_KEYS.GROUP, label: t('page.console.log.lane.label') },
      {
        id: LOG_COLUMN_KEYS.CLIENT,
        label: t('page.console.log.column.client'),
      },
      { id: LOG_COLUMN_KEYS.TOKEN, label: t('page.console.log.column.key') },
      {
        id: LOG_COLUMN_KEYS.USAGE,
        label: t('page.console.log.column.inOut'),
      },
      { id: LOG_COLUMN_KEYS.CACHE, label: t('page.console.log.column.cache') },
      { id: LOG_COLUMN_KEYS.TTFT, label: t('page.console.log.column.ttft') },
      {
        id: LOG_COLUMN_KEYS.SPEED,
        label: t('page.console.log.column.speed'),
      },
      // The total time is in the detail; the list reads TTFT and speed.
      {
        id: LOG_COLUMN_KEYS.DURATION,
        label: t('page.console.log.column.duration'),
        defaultHidden: true,
      },
      { id: LOG_COLUMN_KEYS.COST, label: t('page.console.log.column.cost') },
      ...adminOnly([
        {
          id: LOG_COLUMN_KEYS.CHANNEL,
          label: t('page.console.log.column.channel'),
          defaultHidden: true,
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
      ? 'page-console-log-columns-admin-v11'
      : 'page-console-log-columns-user-v11',
    columnMeta,
  );
  const cellContext = useMemo<LogCellContext>(
    () => ({
      copyText: logs.copyText,
      isAdminUser: logs.isAdminUser,
      isOpen: isRowOpen,
      onOpen: openRow,
      showUserInfo: logs.showUserInfo,
      t,
    }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [
      logs,
      lookupId,
      lookupOpenKey,
      narrow,
      selectRequest,
      selectedRequestId,
      t,
    ],
  );
  /* A new account sees how to make its first call; a range or filter with
     nothing in it says so and offers the way back. */
  const firstRun =
    !lookupId &&
    !logs.isLoading &&
    !logs.listError &&
    logs.usageLogs.length === 0 &&
    !logs.filtersActive &&
    onboarding?.has_request === false;
  const widerPreset =
    /* Phones offer three presets, so 90 天 is not one to switch to. */
    (
      {
        '1h': '24h',
        '24h': '7d',
        '7d': '30d',
        '30d': narrow ? undefined : '90d',
      } as Record<string, UsageRangePreset | undefined>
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
  const lookupError = lookup.isError ? (
    <ErrorState
      action={
        <Button
          onClick={() => void lookup.refetch()}
          size='sm'
          variant='secondary'
        >
          {t('common.retry', { defaultValue: '重试' })}
        </Button>
      }
      error={lookup.error}
    />
  ) : null;
  const listEmpty = lookupId
    ? (lookupError ?? (
        <FilteredEmpty title={t('page.console.log.search.requestMissing')} />
      ))
    : (listError ?? filteredEmpty);

  /* 刷新 sits at the right end of the table's toolbar. */
  /* The head carries 刷新 beside 筛选 and the range; 列 and 导出 sit in the
     table's own gear menu. */
  const refreshCurrent = showingBudgets
    ? budgetQuery.refresh
    : showingUsers
      ? () => void userAggregateQuery.refetch()
      : logs.refresh;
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
      icon={<SlidersVertical aria-hidden='true' size={15} />}
      iconOnly
      t={t}
      columns={columnMeta}
      value={columnVisibility.value}
      onChange={columnVisibility.setColumnVisible}
    />
  );

  if (showingSessions) {
    return (
      <SessionsView
        admin={logs.isAdminUser}
        onScope={selectLogScope}
        scopeChoice={Boolean(platformScope && customerScope)}
        t={t}
      />
    );
  }

  return (
    <>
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
          showingBudgets || (firstRun && !showingUsers) ? null : (
            <>
              <LogToolbar
                isFetching={
                  showingUsers ? userAggregateQuery.isFetching : logs.isFetching
                }
                logs={logs}
                onRefresh={refreshCurrent}
                onScope={selectLogScope}
                scopeChoice={Boolean(platformScope && customerScope)}
              />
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
            </>
          )
        }
      >
        {showingBudgets ? (
          <BudgetGuardPanel query={budgetQuery} t={t} />
        ) : firstRun && !showingUsers ? (
          <LogsOnboarding />
        ) : (
          <div className='logv2-datacard'>
            {lookupId ? null : <LogOverview logs={logs} />}
            {lookupId ? null : (
              <div className='logv3-tablebar'>
                {logs.isAdminUser && viewMode === 'requests' ? (
                  <span
                    aria-label={t('page.console.log.view.label')}
                    className='logv2-seg logv3-seg'
                    role='group'
                  >
                    {[false, true].map((users) => (
                      <button
                        aria-pressed={showingUsers === users}
                        className='logv2-seg__button'
                        data-active={
                          showingUsers === users ? 'true' : undefined
                        }
                        data-owns-chrome
                        key={String(users)}
                        onClick={() => setUsersView(users)}
                        type='button'
                      >
                        {t(
                          users
                            ? 'page.console.log.view.users'
                            : 'page.console.log.view.detail',
                        )}
                      </button>
                    ))}
                  </span>
                ) : (
                  <span className='logv3-tablebar__title'>
                    {t('page.console.log.view.detail')}
                  </span>
                )}
                <span className='logv3-tablebar__tools'>
                  <UsageExport logs={logs} />
                  {showingUsers ? null : gearMenu}
                </span>
              </div>
            )}
            {showingUsers && !lookupId ? (
              <UsageUserRanking
                loading={userAggregateQuery.isLoading}
                onDrill={drillIntoUser}
                peakMicrousd={userRowsPeakMicrousd}
                rows={userRows}
                t={t}
                totalMicrousd={userRowsTotalMicrousd}
              />
            ) : (
              <div className='usage-investigation'>
                <div className='usage-investigation__master'>
                  {selectedRequest && !selectionOnPage && !lookupId ? (
                    <div
                      aria-label='Selected request receipt'
                      className='logv2-card logv2-receipt logv2-receipt--offpage'
                      ref={(node) => {
                        if (
                          node &&
                          requestRevealVersion !== revealedRef.current
                        ) {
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
                    {/* While the page is in flight the table holds a page's
                    worth of height, so the pager under it holds still. Once
                    the answer is here the table is as tall as its rows. */}
                    <div
                      className='logv2-scroll'
                      style={
                        {
                          '--logv2-page-rows': listLoading
                            ? lookupId
                              ? 1
                              : Math.min(logs.pageSize || 10, 10)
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
                          </tr>
                        </thead>
                        <tbody>
                          {listLoading ? (
                            /* One "加载中…" row, and everything under the table —
                           the pager, the investigation panel — sat a few
                           dozen pixels from the top and was thrown down when
                           the rows arrived (measured: 0.17 layout shift, the
                           worst in the console). The outline is the page the
                           query is about to return, at its height. */
                            Array.from({
                              length: lookupId
                                ? 1
                                : Math.min(logs.pageSize || 10, 10),
                            }).map((_unused, rowIndex) => (
                              <tr
                                aria-hidden='true'
                                key={`pending-${rowIndex}`}
                              >
                                {columnVisibility.visibleColumns.map(
                                  (column) => (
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
                                  ),
                                )}
                              </tr>
                            ))
                          ) : listRows.length === 0 ? (
                            <tr data-empty>
                              <td
                                colSpan={columnVisibility.visibleColumns.length}
                              >
                                {listEmpty}
                              </td>
                            </tr>
                          ) : (
                            listRows.flatMap((record) => {
                              const isOpen = isRowOpen(record);
                              return [
                                <tr
                                  key={record.key}
                                  className='logv2-row'
                                  data-selected={isOpen ? 'true' : undefined}
                                  onClick={() => openRow(record)}
                                >
                                  {columnVisibility.visibleColumns.map(
                                    (column) => (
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
                                    ),
                                  )}
                                </tr>,
                                isOpen ? (
                                  <tr
                                    className='logv2-detail-row'
                                    key={`${record.key}-detail`}
                                  >
                                    <td
                                      colSpan={
                                        columnVisibility.visibleColumns.length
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
                                          actions={pivots(record)}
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
                    {lookupId && lookupRows.length ? (
                      <div className='logv2-foot'>
                        <span className='logv2-foot__summary'>
                          {t('page.console.log.footer.summary', {
                            defaultValue: '共 {{total}} 条',
                            total: lookupRows.length,
                          })}
                        </span>
                      </div>
                    ) : !lookupId &&
                      (logs.total > logs.pageSize || logs.page > 1) ? (
                      <div className='logv2-foot'>
                        <span className='logv2-foot__summary'>
                          {footSummary}
                        </span>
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
                    {listLoading ? (
                      <div aria-hidden='true' className='logv2-pcards'>
                        {Array.from({ length: 4 }, (_, index) => (
                          <span className='logv2-pcard' key={index}>
                            <PendingValue chars={24} />
                            <PendingValue chars={18} />
                            <PendingValue chars={14} />
                          </span>
                        ))}
                      </div>
                    ) : listRows.length === 0 ? (
                      listEmpty
                    ) : (
                      <div className='logv2-pcards'>
                        {listRows.map((record: LogRecord) => (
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
                    {!lookupId &&
                    (logs.total > logs.pageSize || logs.page > 1) ? (
                      <div className='logv2-foot logv2-mobile-foot'>
                        <span className='logv2-foot__summary'>
                          {footSummary}
                        </span>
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
                            aria-label={t(
                              'legacy.i18n.previous_page.b41561d807',
                            )}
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
