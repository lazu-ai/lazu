import {
  keepPreviousData,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';
import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useSearchParams } from 'react-router-dom';
import {
  getDefaultUsageLogDateRange,
  toUnixRange,
  type UsageLogDateRange,
} from './usageLogDateRange';
import { getUsageLogOwnerScope } from './usageLogOwnerScope';
import { getUsageLogUrlRange } from './usageLogUrlRange';
import {
  getUsageProjectScope,
  type UsageProjectScope,
} from './usageProjectScope';
import { useUsageRange } from './usageRange';
import { useUsageScope } from './useUsageScope';
import { trimFilterValues } from '../../components/ui/filter-bar';
import {
  coerceItemsPayload,
  createSearchParams,
} from '../../components/ui/table-tools';
import { notify } from '../../components/ui/toast';
import { ITEMS_PER_PAGE } from '../../constants/common.constant';
import { API } from '../../helpers/api';
import { getLogOther } from '../../helpers/log';
import { asMicroUSD, formatMoney } from '../../helpers/money';
import { copy, showError } from '../../helpers/utils';
import { apiErrorHandler, unwrap } from '../../lib/api-error';
import { formatTimestamp } from '../../lib/date';
import { queryKeys } from '../../lib/query-keys';

export type UsageLogFilters = {
  channel: string;
  /* The client tag (client_framework); `__none__` asks for untagged rows. */
  client: string;
  /* Typed patterns from the search box; the server resolves each to the
     names it matches. q matches any of user, model, Key and channel. */
  channel_match: string;
  dateRange: UsageLogDateRange;
  group: string;
  logType: string;
  model_match: string;
  model_name: string;
  q: string;
  token_match: string;
  token_name: string;
  user_id: string;
  user_match: string;
  username: string;
};

/** One bar of the trend: unix seconds, end exclusive. */
export type UsageLogSlot = { end: number; label: string; start: number };

/** What the search box suggests: names with traffic in the range. */
export type UsageLogFacet = { count: number; id: string; name: string };
type UsageLogFacets = {
  channels: UsageLogFacet[] | null;
  clients?: UsageLogFacet[] | null;
  keys: UsageLogFacet[] | null;
  models: UsageLogFacet[] | null;
  users: UsageLogFacet[] | null;
};

type UsageLogRecord = {
  agent_id?: string;
  amount_microusd?: number;
  channel?: number | string;
  channel_id?: number;
  channel_name?: string;
  content?: string;
  created_at?: number;
  group?: string;
  id?: number | string;
  ip?: string;
  is_stream?: boolean;
  line_items?: unknown;
  /** Gateway arrival → first output token (reasoning counts). Null when
   *  the upstream did not stream or produced nothing. */
  ttft_ms?: number | null;
  /** Output tokens incl. reasoning ÷ first-to-last output token. Null
   *  under two tokens or when the output came in one chunk. */
  output_tps?: number | null;
  usage_fact?: string;
  model_name?: string;
  other?: unknown;
  prompt_tokens?: number;
  completion_tokens?: number;
  /** Contract rejection code on a rejected request; empty on a normal one. */
  reason?: string;
  request_id?: string;
  retry?: unknown;
  /** Session the request belongs to; see useAgentSessions. */
  session_id?: string;
  /** Where session_id came from; "token" = grouped by Key, no id sent. */
  session_source?: string;
  thread_id?: string;
  parent_thread_id?: string;
  /** main / subagent / compact / review. */
  request_kind?: string;
  client_framework?: string;
  client_version?: string;
  token_name?: string;
  type?: number;
  use_time?: number;
  user_id?: number | string;
  username?: string;
  [key: string]: unknown;
};

type UsageLogOther = Record<string, unknown> & {
  admin_info?: Record<string, unknown>;
  frt?: number | string;
  ttft_ms?: number;
  group?: string;
  refund?: boolean | string;
  refund_amount?: number;
  refund_display?: string;
  refund_task_id?: string;
  task_id?: string;
  taskId?: string;
  TaskID?: string;
  taskID?: string;
  upstream_model_name?: string;
};

export type NormalizedUsageLogRecord = UsageLogRecord & {
  isRefund: boolean;
  key?: number | string;
  otherParsed: UsageLogOther;
  refundCostDisplay: string;
  refundTaskId: string;
  taskIdentifier: string;
  timestamp2string: string;
};

type ItemsPayload<T> = {
  items: T[];
  meta?: unknown;
  page: number;
  pageSize: number;
  total: number;
  totalAtLeast?: boolean;
};

type FetchUsageLogsParams = {
  admin: boolean;
  filters: UsageLogFilters;
  page: number;
  pageSize: number;
  project?: UsageProjectScope;
};

type FetchUsageLogStatParams = {
  admin: boolean;
  filters: UsageLogFilters;
  project?: UsageProjectScope;
};

type FetchUsageLogRequestParams = {
  admin: boolean;
  requestId: string;
};

type FetchUsageUserAggregateParams = {
  admin: boolean;
  filters: UsageLogFilters;
};

/** One row of `by_user` from GET /api/data/dashboard (admin scope only). */
export type UsageUserAggregateRow = {
  amount_microusd?: number;
  completion_tokens?: number;
  error_count?: number;
  id?: number;
  last_used_at?: number;
  name?: string;
  prompt_tokens?: number;
  request_count?: number;
};

/** GET /api/log/(self/)stat: the range's totals under the list's filters,
 *  whatever result the list itself is narrowed to. */
export type UsageLogStat = {
  amount_microusd?: number;
  cache_hit_ratio?: number;
  cached_input_tokens?: number;
  error_count?: number;
  median_ttft_ms?: number;
  previous_amount_microusd?: number;
  prompt_tokens?: number;
  request_count?: number;
  series?: {
    amount_microusd: number;
    bucket: number;
    error_count?: number;
    request_count: number;
  }[];
};
type UserInfo =
  | (Record<string, unknown> & {
      display_name?: string;
      email?: string;
      group?: string;
      id?: number | string;
      username?: string;
    })
  | null;

export type SpendBudgetScope = 'org' | 'token' | 'user';
export type SpendBudgetPeriod = 'day' | 'month';
export type SpendBudgetEnforcement = 'alert' | 'block';

export type SpendBudget = {
  burst_multiplier?: number;
  created_at?: string;
  enabled?: boolean;
  enforcement?: SpendBudgetEnforcement;
  id: number;
  limit_microusd?: number;
  period?: SpendBudgetPeriod;
  scope?: SpendBudgetScope;
  token_id?: number;
  updated_at?: string;
  user_id?: number;
  warning_threshold_pct?: number;
};

export type SpendBudgetDraft = {
  burst_multiplier: number;
  enabled: boolean;
  enforcement: SpendBudgetEnforcement;
  id?: number;
  limit_microusd: number;
  period: SpendBudgetPeriod;
  scope: SpendBudgetScope;
  token_id: number;
  user_id: number;
  warning_threshold_pct: number;
};

export type SpendBudgetAlert = {
  agent_id?: string;
  alert_type?: string;
  budget_id?: number;
  created_at?: string;
  delta_microusd?: number;
  id: number;
  limit_microusd?: number;
  message?: string;
  period?: string;
  request_id?: string;
  scope?: string;
  session_id?: string;
  spent_microusd?: number;
  threshold_pct?: number;
  token_id?: number;
  user_id?: number;
};

const extractRefundTaskIdFromContent = (content: unknown) => {
  if (!content || typeof content !== 'string') {
    return '';
  }
  let match = content.match(/failed\s+([^\s(，,]+)/i);
  if (match?.[1]) {
    return match[1];
  }
  match = content.match(/任务(?:\s|ID)?([^\s,，]+)/);
  return match?.[1] || '';
};

const extractRefundAmountDisplay = (content: unknown) => {
  if (!content || typeof content !== 'string') {
    return '';
  }
  const match =
    content.match(
      /refund[^\d￥¥＄$¤-]*([￥¥＄$¤]?\s*-?\s*[\d.]+)(?:\s*额度)?/i,
    ) ||
    content.match(/退还[^\d￥¥＄$¤-]*([￥¥＄$¤]?\s*-?\s*[\d.]+)/) ||
    content.match(/退款[^\d￥¥＄$¤-]*([￥¥＄$¤]?\s*-?\s*[\d.]+)/);
  if (!match?.[1]) {
    return '';
  }
  const value = match[1].replace(/\s+/g, '').replace(/额度$/i, '');
  return value.startsWith('-') ? value : `-${value}`;
};

const getTaskAmount = (
  taskAmountMap: Map<string, number | undefined>,
  taskId: unknown,
) => {
  if (!taskId) {
    return undefined;
  }
  const amount = taskAmountMap.get(String(taskId));
  return typeof amount === 'number' ? amount : undefined;
};

const isRecord = (value: unknown): value is Record<string, unknown> =>
  value !== null && typeof value === 'object' && !Array.isArray(value);

const parseUsageLogOther = (value: unknown): UsageLogOther => {
  if (typeof value === 'string' || value === undefined) {
    return getLogOther(value) as UsageLogOther;
  }
  if (isRecord(value)) {
    return value as UsageLogOther;
  }
  return {};
};

const otherString = (other: UsageLogOther, key: keyof UsageLogOther) => {
  const value = other[key];
  return typeof value === 'string' ? value : '';
};

const firstOtherString = (
  other: UsageLogOther,
  keys: Array<keyof UsageLogOther>,
) => {
  for (const key of keys) {
    const value = otherString(other, key);
    if (value) {
      return value;
    }
  }
  return '';
};

const otherNumber = (other: UsageLogOther, key: keyof UsageLogOther) => {
  const value = other[key];
  if (typeof value === 'number' && Number.isFinite(value)) {
    return value;
  }
  if (typeof value === 'string') {
    const numberValue = Number(value);
    return Number.isFinite(numberValue) ? numberValue : undefined;
  }
  return undefined;
};

export const LOG_COLUMN_KEYS = {
  CACHE: 'cache',
  CHANNEL: 'channel',
  CLIENT: 'client',
  COST: 'cost',
  DETAILS: 'details',
  DURATION: 'duration',
  GROUP: 'group',
  IP: 'ip',
  MODEL: 'model',
  REASON: 'reason',
  RETRY: 'retry',
  SESSION: 'session',
  SPEED: 'speed',
  TIME: 'time',
  TOKEN: 'token',
  TTFT: 'ttft',
  TYPE: 'type',
  USAGE: 'usage',
  USERNAME: 'username',
} as const;

export function getDefaultUsageLogFilters(): UsageLogFilters {
  return {
    channel: '',
    channel_match: '',
    client: '',
    dateRange: getDefaultUsageLogDateRange(),
    group: '',
    logType: '0',
    model_match: '',
    model_name: '',
    q: '',
    token_match: '',
    token_name: '',
    user_id: '',
    user_match: '',
    username: '',
  };
}

function channelFromSearch(search: string) {
  const value = new URLSearchParams(search).get('channel') || '';
  return /^[1-9]\d*$/.test(value) ? value : '';
}

export function getInitialUsageLogFilters(
  search = window.location.search,
): UsageLogFilters {
  const filters = getDefaultUsageLogFilters();
  const scope = getUsageLogOwnerScope(search);
  filters.channel = channelFromSearch(search);
  filters.username = scope.username;
  filters.user_id = scope.userID;
  filters.token_name = scope.key;
  filters.model_name = scope.model;
  if (scope.logType) filters.logType = scope.logType;
  const urlRange = getUsageLogUrlRange(search);
  if (urlRange) filters.dateRange = urlRange;
  return filters;
}

const normalizeLog = (record: UsageLogRecord): NormalizedUsageLogRecord => {
  const other = parseUsageLogOther(record?.other);
  const content = record?.content || '';
  const taskIdentifier = firstOtherString(other, [
    'task_id',
    'taskId',
    'TaskID',
    'taskID',
  ]);
  const refundAmount = otherNumber(other, 'refund_amount');
  const refundDisplay = otherString(other, 'refund_display');
  let isRefund =
    record?.type === 6 ||
    other?.refund === true ||
    other?.refund === 'true' ||
    (typeof record?.amount_microusd === 'number' && record.amount_microusd < 0);
  if (
    !isRefund &&
    (content.toLowerCase().includes('refund') ||
      content.includes(String.fromCharCode(0x9000, 0x6b3e)))
  ) {
    isRefund = true;
  }

  return {
    ...record,
    isRefund,
    key: record?.id,
    otherParsed: other,
    refundCostDisplay:
      refundDisplay ||
      (typeof refundAmount === 'number' ? `-${Math.abs(refundAmount)}` : '') ||
      extractRefundAmountDisplay(content),
    refundTaskId:
      otherString(other, 'refund_task_id') ||
      extractRefundTaskIdFromContent(content),
    taskIdentifier,
    timestamp2string: formatTimestamp(record?.created_at || 0),
  };
};

const normalizeLogs = (
  records: UsageLogRecord[],
): NormalizedUsageLogRecord[] => {
  const taskAmountMap = new Map<string, number | undefined>();
  records.forEach((record) => {
    const other = parseUsageLogOther(record?.other);
    const taskIdentifier = firstOtherString(other, [
      'task_id',
      'taskId',
      'TaskID',
      'taskID',
    ]);
    if (
      taskIdentifier &&
      typeof record?.type === 'number' &&
      [0, 2, 5].includes(record.type)
    ) {
      taskAmountMap.set(String(taskIdentifier), record?.amount_microusd);
    }
  });

  return records.map((record) => {
    const normalized = normalizeLog(record);
    if (!normalized.isRefund) {
      return normalized;
    }

    const taskAmount =
      getTaskAmount(taskAmountMap, normalized.taskIdentifier) ??
      getTaskAmount(taskAmountMap, normalized.refundTaskId);
    let refundCostDisplay = '';
    const refundAmount = otherNumber(normalized.otherParsed, 'refund_amount');
    const refundDisplay = otherString(normalized.otherParsed, 'refund_display');
    if (typeof refundAmount === 'number') {
      refundCostDisplay = String(
        formatMoney(asMicroUSD(-Math.abs(refundAmount)), 6),
      );
    } else if (
      typeof normalized.amount_microusd === 'number' &&
      normalized.amount_microusd < 0
    ) {
      refundCostDisplay = String(
        formatMoney(asMicroUSD(normalized.amount_microusd), 6),
      );
    } else if (typeof taskAmount === 'number') {
      refundCostDisplay = String(
        formatMoney(asMicroUSD(-Math.abs(taskAmount)), 6),
      );
    } else if (refundDisplay) {
      refundCostDisplay = refundDisplay;
    }

    return {
      ...normalized,
      refundCostDisplay:
        refundCostDisplay ||
        normalized.refundCostDisplay ||
        extractRefundAmountDisplay(normalized.content),
    };
  });
};

function usageLogQueryParams({
  admin,
  filters,
  project,
}: FetchUsageLogStatParams) {
  const range = toUnixRange(filters.dateRange);
  return {
    ...(!admin && project),
    channel: admin ? filters.channel : undefined,
    channel_match: admin ? filters.channel_match : undefined,
    client: filters.client || undefined,
    end_timestamp: range.end,
    group: filters.group,
    model_match: filters.model_match,
    model_name: filters.model_name,
    q: filters.q,
    start_timestamp: range.start,
    token_match: filters.token_match,
    token_name: filters.token_name,
    type: filters.logType || '0',
    user_match: admin ? filters.user_match : undefined,
    // A project deep link carries the actor in the URL; the filter form is
    // empty then, so the link's user_id must not be overwritten by it.
    user_id:
      admin || project?.project_id
        ? filters.user_id || project?.user_id
        : undefined,
    username: admin ? filters.username : undefined,
  };
}

async function fetchUsageLogs({
  admin,
  filters,
  page,
  pageSize,
  project,
}: FetchUsageLogsParams): Promise<ItemsPayload<NormalizedUsageLogRecord>> {
  const base = admin ? '/api/log/' : '/api/log/self/';
  const query = createSearchParams({
    ...usageLogQueryParams({ admin, filters, project }),
    p: page,
    page_size: pageSize,
  });
  const pageData = coerceItemsPayload(
    unwrap<unknown>(await API.get(`${base}?${query}`)),
    page,
    pageSize,
  ) as ItemsPayload<UsageLogRecord>;
  return {
    ...pageData,
    items: normalizeLogs(pageData.items),
  };
}

async function fetchUsageLogStat({
  admin,
  filters,
  project,
}: FetchUsageLogStatParams): Promise<UsageLogStat> {
  const base = admin ? '/api/log/stat' : '/api/log/self/stat';
  const query = createSearchParams(
    usageLogQueryParams({ admin, filters, project }),
  );
  return unwrap<UsageLogStat | null>(await API.get(`${base}?${query}`)) || {};
}

/** Every log row of one request (a charge and its refund are two), newest
 *  first. The search also returns content matches; only the id counts. */
async function fetchUsageLogRequestRows({
  admin,
  requestId,
}: FetchUsageLogRequestParams): Promise<NormalizedUsageLogRecord[]> {
  const base = admin ? '/api/log/search' : '/api/log/self/search';
  const query = createSearchParams({ keyword: requestId });
  const found = unwrap<unknown>(await API.get(`${base}?${query}`));
  const records = Array.isArray(found) ? (found as UsageLogRecord[]) : [];
  return normalizeLogs(
    records.filter((record) => String(record.request_id || '') === requestId),
  );
}

async function fetchUsageLogRequest(
  params: FetchUsageLogRequestParams,
): Promise<NormalizedUsageLogRecord | null> {
  return (await fetchUsageLogRequestRows(params))[0] ?? null;
}

/**
 * The dashboard aggregate is role-scoped server side: `scope=self` downgrades
 * the caller to their own rows, anything else keeps the session role (see
 * resolveDashboardScopeRole). Both the 用户 aggregate and the CSV/XLSX export
 * send this so they always match the table the operator is looking at.
 */
const usageDashboardScopeParam = (admin: boolean) =>
  admin ? 'platform' : 'self';

/** The dashboard read under the log's filters, narrowed to one `view`. */
function usageDashboardParams(
  admin: boolean,
  filters: UsageLogFilters,
  view: string | undefined,
) {
  const range = toUnixRange(filters.dateRange);
  // A whole-day range ends at the next midnight; ending a second earlier
  // makes it whole hours, which the server answers from hourly rows.
  const end = range.end % 3600 === 0 ? range.end - 1 : range.end;
  return {
    channel: admin ? filters.channel : undefined,
    channel_match: admin ? filters.channel_match || undefined : undefined,
    client: filters.client || undefined,
    end_timestamp: end,
    group: filters.group,
    model_match: filters.model_match || undefined,
    model_name: filters.model_name || undefined,
    q: filters.q || undefined,
    scope: usageDashboardScopeParam(admin),
    start_timestamp: range.start,
    token_match: filters.token_match || undefined,
    token_name: filters.token_name || undefined,
    user_id: admin ? filters.user_id : undefined,
    user_match: admin ? filters.user_match || undefined : undefined,
    username: admin ? filters.username : undefined,
    view,
  };
}

async function fetchUsageUserAggregate({
  admin,
  filters,
}: FetchUsageUserAggregateParams): Promise<UsageUserAggregateRow[]> {
  // Only the user rows: the platform dashboard's other parts read every
  // routing outcome of the range.
  const response = await API.get('/api/data/dashboard', {
    params: usageDashboardParams(admin, filters, admin ? 'users' : undefined),
  });
  const rows = unwrap<{ by_user?: unknown } | null>(response)?.by_user;
  return Array.isArray(rows) ? (rows as UsageUserAggregateRow[]) : [];
}

export function useUsageUserAggregateQuery(
  params: FetchUsageUserAggregateParams & { enabled?: boolean },
) {
  const { enabled = true, ...queryParams } = params;
  return useQuery({
    enabled,
    queryKey: queryKeys.console.table('usageLogUsers', queryParams),
    queryFn: () => fetchUsageUserAggregate(queryParams),
    placeholderData: keepPreviousData,
  });
}

export type UsageBreakdownDim = 'channel' | 'client' | 'key' | 'model' | 'user';

/** One dimension's rows from GET /api/data/dashboard?view=<dim>, under the
 *  log's filters: what the breakdown beside the trend lists. */
async function fetchUsageBreakdown(
  admin: boolean,
  filters: UsageLogFilters,
  dim: UsageBreakdownDim,
  project?: UsageProjectScope,
): Promise<UsageUserAggregateRow[]> {
  /* The list's and the stat's own parameters, so the rows add up to the
     figures beside them. */
  const response = await API.get('/api/data/dashboard', {
    params: {
      ...usageLogQueryParams({ admin, filters, project }),
      scope: usageDashboardScopeParam(admin),
      view: dim,
    },
  });
  const rows = unwrap<Record<string, unknown> | null>(response)?.[`by_${dim}`];
  return Array.isArray(rows) ? (rows as UsageUserAggregateRow[]) : [];
}

export function useUsageBreakdownQuery({
  admin,
  dim,
  enabled = true,
  filters,
  project,
}: {
  admin: boolean;
  dim: UsageBreakdownDim;
  enabled?: boolean;
  filters: UsageLogFilters;
  project?: UsageProjectScope;
}) {
  return useQuery({
    enabled,
    queryKey: queryKeys.console.detail('usageBreakdown', [
      admin,
      dim,
      filters,
      project,
    ]),
    queryFn: () => fetchUsageBreakdown(admin, filters, dim, project),
    placeholderData: keepPreviousData,
  });
}

async function fetchUsageLogFacets(
  admin: boolean,
  start: number,
  end: number,
): Promise<UsageLogFacets> {
  const base = admin ? '/api/log/facets' : '/api/log/self/facets';
  const query = createSearchParams({
    end_timestamp: end,
    start_timestamp: start,
  });
  return (
    unwrap<UsageLogFacets | null>(await API.get(`${base}?${query}`)) || {
      channels: null,
      keys: null,
      models: null,
      users: null,
    }
  );
}

/** The search box's suggestions for the shared range; fetched once the box
 *  is used, kept for a minute. */
export function useUsageLogFacetsQuery(
  admin: boolean,
  start: number,
  end: number,
  enabled: boolean,
) {
  return useQuery({
    enabled,
    queryKey: queryKeys.console.detail('usageLogFacets', [admin, start, end]),
    queryFn: () => fetchUsageLogFacets(admin, start, end),
    staleTime: 60_000,
  });
}

async function fetchSpendBudgets(): Promise<SpendBudget[]> {
  const budgets = unwrap<unknown>(await API.get('/api/admin/spend-budgets'));
  return Array.isArray(budgets) ? (budgets as SpendBudget[]) : [];
}

async function fetchSpendBudgetAlerts(): Promise<SpendBudgetAlert[]> {
  const alerts = unwrap<unknown>(
    await API.get('/api/admin/spend-budgets/alerts'),
  );
  return Array.isArray(alerts) ? (alerts as SpendBudgetAlert[]) : [];
}

async function saveSpendBudget(draft: SpendBudgetDraft): Promise<SpendBudget> {
  const id = Number(draft.id || 0);
  const response = id
    ? await API.put(`/api/admin/spend-budgets/${id}`, draft)
    : await API.post('/api/admin/spend-budgets', draft);
  return unwrap<SpendBudget>(response);
}

async function deleteSpendBudget(id: number): Promise<boolean> {
  unwrap(await API.delete(`/api/admin/spend-budgets/${id}`));
  return true;
}

export function useUsageLogRequestQuery(
  params: FetchUsageLogRequestParams & { enabled?: boolean },
) {
  const { enabled = true, ...queryParams } = params;
  return useQuery({
    enabled: enabled && Boolean(queryParams.requestId),
    queryKey: queryKeys.console.detail('usageLogRequest', queryParams),
    queryFn: () => fetchUsageLogRequest(queryParams),
  });
}

export function useUsageLogRequestRowsQuery(
  params: FetchUsageLogRequestParams & { enabled?: boolean },
) {
  const { enabled = true, ...queryParams } = params;
  return useQuery({
    enabled: enabled && Boolean(queryParams.requestId),
    queryKey: queryKeys.console.detail('usageLogRequestRows', queryParams),
    queryFn: () => fetchUsageLogRequestRows(queryParams),
    staleTime: 30_000,
  });
}

export function useSpendBudgetsQuery(enabled: boolean) {
  const queryClient = useQueryClient();
  const budgetsKey = queryKeys.console.table('spendBudgets');
  const alertsKey = queryKeys.console.table('spendBudgetAlerts');
  const budgetsQuery = useQuery({
    enabled,
    queryKey: budgetsKey,
    queryFn: fetchSpendBudgets,
  });
  const alertsQuery = useQuery({
    enabled,
    queryKey: alertsKey,
    queryFn: fetchSpendBudgetAlerts,
  });
  const invalidate = () => {
    queryClient.invalidateQueries({ queryKey: budgetsKey });
    queryClient.invalidateQueries({ queryKey: alertsKey });
  };
  const saveMutation = useMutation({
    mutationFn: saveSpendBudget,
    onSuccess: invalidate,
    onError: apiErrorHandler,
  });
  const deleteMutation = useMutation({
    mutationFn: deleteSpendBudget,
    onSuccess: invalidate,
    onError: apiErrorHandler,
  });
  return {
    alerts: alertsQuery.data || [],
    budgets: budgetsQuery.data || [],
    deleteBudget: (id: number) => deleteMutation.mutate(id),
    deletePending: deleteMutation.isPending,
    isFetching: budgetsQuery.isFetching || alertsQuery.isFetching,
    isLoading: budgetsQuery.isLoading || alertsQuery.isLoading,
    refresh: () => {
      budgetsQuery.refetch();
      alertsQuery.refetch();
    },
    saveBudget: (draft: SpendBudgetDraft) => saveMutation.mutate(draft),
    savePending: saveMutation.isPending,
  };
}

export function useUsageLogsQuery() {
  const { t } = useTranslation();
  const { activeScope, admin } = useUsageScope();
  const [searchParams] = useSearchParams();
  const scopeParams = getUsageLogOwnerScope(searchParams.toString());
  const channelParam = admin ? channelFromSearch(searchParams.toString()) : '';
  const ownerParam = scopeParams.username;
  const userIDParam = scopeParams.userID;
  const keyParam = scopeParams.key;
  const modelParam = scopeParams.model;
  const logTypeParam = scopeParams.logType;
  const [chosenFilters, setFilters] = useState<UsageLogFilters>(() =>
    getInitialUsageLogFilters(searchParams.toString()),
  );
  /* The window comes from the range the usage tabs share in the address
     bar, not from the form. */
  const { range } = useUsageRange();
  const filters = useMemo<UsageLogFilters>(
    () => ({
      ...chosenFilters,
      dateRange: {
        exact: true,
        from: new Date(range.start * 1000),
        to: new Date(range.end * 1000),
      },
    }),
    [chosenFilters, range.end, range.start],
  );
  /* A bar picked on the trend (an hour or a day) narrows the table to it;
     the strip, the trend and the breakdown keep the whole range. */
  const [slot, setSlotState] = useState<UsageLogSlot | null>(null);
  useEffect(() => {
    setPage(1);
    setSlotState(null);
  }, [range.end, range.start]);
  const listFilters = useMemo<UsageLogFilters>(
    () =>
      slot === null
        ? filters
        : {
            ...filters,
            dateRange: {
              exact: true,
              from: new Date(Math.max(slot.start, range.start) * 1000),
              to: new Date(Math.min(slot.end, range.end) * 1000),
            },
          },
    [filters, slot, range.end, range.start],
  );
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(() => {
    return Number(localStorage.getItem('page-size')) || ITEMS_PER_PAGE;
  });
  const [userInfo, setUserInfo] = useState<UserInfo>(null);

  useEffect(() => {
    setFilters((current) => {
      // A deep link only asserts the dimensions it names; an absent `type`
      // leaves whatever the reader had selected rather than resetting it.
      const nextLogType = logTypeParam || current.logType;
      if (
        current.channel === channelParam &&
        current.username === ownerParam &&
        current.user_id === userIDParam &&
        current.token_name === keyParam &&
        current.model_name === modelParam &&
        current.logType === nextLogType
      ) {
        return current;
      }
      return {
        ...current,
        channel: channelParam,
        logType: nextLogType,
        model_name: modelParam,
        token_name: keyParam,
        user_id: userIDParam,
        username: ownerParam,
      };
    });
    setPage(1);
  }, [
    channelParam,
    keyParam,
    logTypeParam,
    modelParam,
    ownerParam,
    userIDParam,
  ]);

  // Project scope rides on the console scope (a shared project) and on
  // deep links; the key carries it so switching projects never shows another
  // project's rows through keepPreviousData.
  const activeProjectId =
    !admin && activeScope.plane === 'customer' && activeScope.project?.isShared
      ? activeScope.project.id
      : undefined;
  const project = useMemo(
    () => getUsageProjectScope(searchParams.toString(), activeProjectId),
    [activeProjectId, searchParams],
  );
  const params = useMemo(
    () => ({ admin, filters: listFilters, page, pageSize, project }),
    [admin, listFilters, page, pageSize, project],
  );

  const logsQuery = useQuery({
    queryKey: queryKeys.console.table('usageLogs', params),
    queryFn: () => fetchUsageLogs(params),
    placeholderData: project.project_id ? undefined : keepPreviousData,
    // A video or image job's row is written when it is accepted and
    // completed when it finishes; while one is in progress, keep looking.
    refetchInterval: (query) =>
      query.state.data?.items.some(
        (item) => Number(item.type) === 2 && item.otherParsed?.pending === true,
      )
        ? 10_000
        : false,
  });

  const statQuery = useQuery({
    queryKey: queryKeys.console.detail('usageLogs', [
      'stat',
      admin,
      filters,
      project,
    ]),
    queryFn: () => fetchUsageLogStat({ admin, filters, project }),
    placeholderData: project.project_id ? undefined : keepPreviousData,
  });

  const userInfoMutation = useMutation<
    UserInfo,
    Error,
    number | string | null | undefined
  >({
    mutationFn: async (userId) => {
      if (!admin || !userId) {
        return null;
      }
      return unwrap<UserInfo>(await API.get(`/api/user/${userId}`));
    },
    onSuccess: setUserInfo,
    onError: apiErrorHandler,
  });

  const copyText = async (value: unknown) => {
    if (await copy(String(value ?? ''))) {
      notify.success(t('page.console.tables.copied'));
    } else {
      showError(t('page.console.tables.copyFailed'));
    }
  };

  const submitFilters = (nextFilters: UsageLogFilters) => {
    setFilters(trimFilterValues(nextFilters));
    setPage(1);
  };

  const resetFilters = () => {
    setFilters(getDefaultUsageLogFilters());
    setSlotState(null);
    setPage(1);
  };

  const setSlot = (next: UsageLogSlot | null) => {
    setSlotState(next);
    setPage(1);
  };

  const pageData = logsQuery.data || {
    items: [],
    page,
    pageSize,
    total: 0,
    totalAtLeast: false,
  };

  return {
    copyText,
    filters,
    listFilters,
    setSlot,
    slot,
    isAdminUser: admin,
    isFetching: logsQuery.isFetching || statQuery.isFetching,
    isLoading: logsQuery.isLoading,
    /* The list failed and there is nothing earlier to keep showing. */
    listError: logsQuery.isError && !logsQuery.data ? logsQuery.error : null,
    retryList: () => void logsQuery.refetch(),
    page: pageData.page || page,
    pageSize: pageData.pageSize || pageSize,
    project,
    refresh: () => {
      logsQuery.refetch();
      statQuery.refetch();
    },
    resetFilters,
    /** Any filter set beyond the defaults (the range is not a filter). */
    filtersActive: (() => {
      const defaults = getDefaultUsageLogFilters();
      return (
        slot !== null ||
        (Object.keys(defaults) as (keyof UsageLogFilters)[]).some(
          (key) => key !== 'dateRange' && filters[key] !== defaults[key],
        )
      );
    })(),
    setPage,
    setPageSize: (nextSize: number) => {
      localStorage.setItem('page-size', String(nextSize));
      setPageSize(nextSize);
      setPage(1);
    },
    setUserInfo,
    showUserInfo: (userId: number | string | null | undefined) =>
      userInfoMutation.mutate(userId),
    stat: statQuery.data || {},
    statLoading: statQuery.isLoading,
    submitFilters,
    t,
    total: pageData.total,
    // The server stopped counting at `total`; show it as a lower bound.
    totalAtLeast: pageData.totalAtLeast === true,
    userInfo,
    userInfoLoading: userInfoMutation.isPending,
    usageLogs: pageData.items,
  };
}
