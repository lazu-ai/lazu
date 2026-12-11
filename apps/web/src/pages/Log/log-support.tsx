import { zodResolver } from '@hookform/resolvers/zod';
import { useQuery } from '@tanstack/react-query';
import { Copy, ListFilter, X } from 'lucide-react';
import { useEffect, useMemo, useState } from 'react';
import { createPortal } from 'react-dom';
import { useForm } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { Link, useSearchParams } from 'react-router-dom';
import { useDebouncedCallback } from 'use-debounce';
import { z } from 'zod';
import { SessionLogCell, SessionReceiptBlock } from './sessions/SessionReceipt';
import { Button } from '../../components/ui/button';
import { submitFilterFormFromSelect } from '../../components/ui/filter-bar';
import { Input } from '../../components/ui/input';
import { Modal } from '../../components/ui/modal';
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '../../components/ui/popover';
import { Select, SelectItem } from '../../components/ui/select';
import { createSearchParams } from '../../components/ui/table-tools';
import { useConsoleScope } from '../../context/ConsoleScope';
import { ReasonChip } from '../../features/projects/components/atoms';
import {
  isProjectRejection,
  rejectionEffectKey,
  rejectionLabelKey,
} from '../../features/projects/rejections';
import { API } from '../../helpers/api';
import { formatMoney } from '../../helpers/money';
import { asMicroUSD } from '../../helpers/money';
import { useIsMobile } from '../../hooks/common/useIsMobile';
import { getUsageProjectScope } from '../../hooks/usage-logs/usageProjectScope';
import { useUsageRange } from '../../hooks/usage-logs/usageRange';
import {
  LOG_COLUMN_KEYS,
  usageDashboardScopeParam,
  usageLogQueryParams,
  useUsageLogsQuery,
} from '../../hooks/usage-logs/useUsageLogsQuery';
import { LazuApiError, readApiError, unwrap } from '../../lib/api-error';
import { canonicalLane } from '../../lib/lane';
import { queryKeys } from '../../lib/query-keys';
import { useOverviewQuery } from '../Dashboard/overview/overview-api';
import { formatTierThreshold } from '../Routes/catalog';
import { formatTaskCost, formatTaskSeconds } from '../Tasks/format';
import { taskSpecText, type ConsoleTask } from '../Tasks/task-parts';
import { UsageRangeCalendarRow, UsageRangeSeg } from '../Usage/UsageRangeSeg';
import './log-table.css';
import type { UsageLogFilters } from '../../hooks/usage-logs/useUsageLogsQuery';
import type { TFunction } from 'i18next';
import type { MouseEvent, ReactNode } from 'react';

const filterSchema = z.object({
  channel: z.string(),
  dateRange: z.custom<UsageLogFilters['dateRange']>(),
  group: z.string(),
  logType: z.string(),
  model_name: z.string(),
  token_name: z.string(),
  user_id: z.string(),
  username: z.string(),
});

export type UsageRequestRecord = Record<string, unknown>;
type UsageLogsState = ReturnType<typeof useUsageLogsQuery>;
export type LogRecord = UsageLogsState['usageLogs'][number];
export type LogBadgeVariant =
  | 'danger'
  | 'info'
  | 'neutral'
  | 'success'
  | 'warning';
type BillingLineItem = Record<string, unknown> & {
  amount_microusd?: unknown;
  dimension?: unknown;
  quantity?: unknown;
  unit_microusd?: unknown;
};
type QuoteBreakdown = Record<string, unknown> & {
  /** Set when the request's input passed the model's long-context
   *  threshold and the whole request was billed at the long-context price. */
  context_tier?: { input_tokens?: number; threshold?: number };
  discount?: Record<string, unknown>;
  line_items?: BillingLineItem[];
  /** The same usage at the vendor's list price, recorded at billing time. */
  official?: { total_microusd?: number };
  /** Set when the request was priced inside the model's peak hours. */
  peak?: { multiplier?: number };
  subtotal_microusd?: unknown;
  total_microusd?: unknown;
};

const isUnknownRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === 'object' && value !== null && !Array.isArray(value);

export const requestIdentity = (value: unknown) => {
  if (!value || typeof value !== 'object') return '';
  const record = value as UsageRequestRecord;
  return String(record.request_id || record.id || record.key || '');
};

/** A download requested as a blob also receives its failure as a Blob.
 *  Read the error object out of it, so the reader gets the copy for its code
 *  instead of a generic sentence. Anything unreadable is returned as is. */
export const readBlobDownloadError = async (
  error: unknown,
): Promise<unknown> => {
  const response =
    error && typeof error === 'object' && 'response' in error
      ? (error as { response?: Record<string, unknown> }).response
      : undefined;
  const data = response?.data;
  if (!(data instanceof Blob)) return error;
  try {
    const body: unknown = JSON.parse(await data.text());
    const info = readApiError({ response: { ...response, data: body } });
    return info.code ? new LazuApiError(info) : error;
  } catch {
    return error;
  }
};

export const downloadUsageLogs = async (
  {
    filters,
    project,
    isAdminUser,
  }: Pick<UsageLogsState, 'filters' | 'project' | 'isAdminUser'>,
  format: 'csv' | 'xlsx',
) => {
  const params = usageLogQueryParams({ admin: isAdminUser, filters, project });
  const response = await API.get('/api/data/export', {
    params: {
      ...params,
      dataset: 'logs',
      format,
      scope: usageDashboardScopeParam(isAdminUser),
    },
    responseType: 'blob',
    skipErrorHandler: true,
  });
  const blob = new Blob([response.data]);
  const href = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = href;
  link.download = `usage-logs-${params.start_timestamp}-${params.end_timestamp}.${format}`;
  document.body.appendChild(link);
  link.click();
  link.remove();
  URL.revokeObjectURL(href);
};

const logTypeLabel = (
  type: unknown,
  t: TFunction,
): { label: string; variant: LogBadgeVariant } => {
  if (type === 1) {
    return { label: t('legacy.i18n.top_up.fa03c46253'), variant: 'info' };
  }
  if (type === 2) {
    return { label: t('legacy.i18n.consume.71d6df4130'), variant: 'success' };
  }
  if (type === 3) {
    return { label: t('legacy.i18n.manage.4989b5cf94'), variant: 'warning' };
  }
  if (type === 4) {
    return { label: t('legacy.i18n.system.1a1f6dff78'), variant: 'neutral' };
  }
  if (type === 5) {
    return { label: t('legacy.i18n.error.b859c7be75'), variant: 'danger' };
  }
  if (type === 6) {
    return { label: t('legacy.i18n.refund.b82ef83b7f'), variant: 'danger' };
  }
  return { label: t('legacy.i18n.unknown.d9c32a4c3d'), variant: 'neutral' };
};

/** Amounts on the log read to four decimals ("$0.0213"); a sub-tenth-of-a-
 *  cent request keeps six so it never rounds up to a cost it did not have. */
const formatCost = (microusd: unknown) => {
  const value = Number(microusd) || 0;
  if (value === 0) return '$0';
  if (Math.abs(value) < 1000) return formatMoney(asMicroUSD(value), 6);
  const usd = (Math.abs(value) / 1_000_000).toFixed(4);
  return `${value < 0 ? '-' : ''}$${usd}`;
};

/** "$1.25", "$10.00", "$0.125": at least cents, more only when the price has them. */
const formatUnitPrice = (microusd: number) => {
  const usd = microusd / 1_000_000;
  const [whole, fraction = ''] = usd.toFixed(6).split('.');
  const trimmed = fraction.replace(/0+$/, '');
  return `$${whole}.${trimmed.padEnd(2, '0')}`;
};

/** "2026-09-29 14:32:08" → "09-29 14:32:08" within the current year; the
 *  full stamp stays in the detail and the cell's title. */
const shortTimestamp = (value: unknown) => {
  const text = String(value ?? '').slice(0, 16);
  const year = String(new Date().getFullYear());
  return text.startsWith(`${year}-`) ? text.slice(year.length + 1) : text;
};

export const EMPTY_CELL = '—';

export const NUMERIC_LOG_COLUMNS = new Set<string>([
  LOG_COLUMN_KEYS.PROMPT,
  LOG_COLUMN_KEYS.COMPLETION,
  LOG_COLUMN_KEYS.SPEED,
  LOG_COLUMN_KEYS.COST,
  LOG_COLUMN_KEYS.USE_TIME,
  LOG_COLUMN_KEYS.RETRY,
]);

const userInitials = (name: unknown) => {
  const value = String(name ?? '').trim();
  if (!value) return '?';
  const parts = value.split(/[\s_.@-]+/).filter(Boolean);
  if (parts.length > 1) {
    return `${parts[0][0]}${parts[1][0]}`.toUpperCase();
  }
  return value.slice(0, 2).toUpperCase();
};

export function UserIdentity({
  name,
  onSelect,
  uid,
}: {
  name: string;
  onSelect?: (event: MouseEvent<HTMLButtonElement>) => void;
  uid?: number | string | null;
}) {
  const idLabel =
    uid === null || uid === undefined || uid === '' || Number(uid) === 0
      ? ''
      : `#${uid}`;
  return (
    <span className='logv2-who'>
      <span aria-hidden='true' className='logv2-avatar'>
        {userInitials(name)}
      </span>
      <span className='logv2-who__copy'>
        {onSelect ? (
          <button
            type='button'
            className='logv2-link logv2-who__name'
            onClick={onSelect}
          >
            {name}
          </button>
        ) : (
          <span className='logv2-who__name'>{name}</span>
        )}
        {idLabel ? <span className='logv2-who__uid'>{idLabel}</span> : null}
      </span>
    </span>
  );
}

const logChipClass = (variant: LogBadgeVariant) => {
  if (variant === 'success') return 'logv2-chip logv2-chip--ok';
  if (variant === 'danger') return 'logv2-chip logv2-chip--bad';
  if (variant === 'warning') return 'logv2-chip logv2-chip--warn';
  return 'logv2-chip';
};

const errorUsageUnknown = (record: LogRecord) =>
  Number(record.type) === 5 && record.otherParsed?.usage_unavailable !== false;
const recordedSeconds = (record: LogRecord): number | null => {
  const ms = record.otherParsed?.duration_ms;
  if (typeof ms === 'number' && Number.isFinite(ms)) return ms / 1000;
  if (Number(record.type) === 5 && !record.use_time) return null;
  return Number(record.use_time) || 0;
};

/** Time to the first output token: ttft_ms since 2026-10, before that the
 *  first frame (frt), which older rows store as -1000 when nothing streamed. */
const firstTokenMsOf = (
  other: { frt?: unknown; ttft_ms?: unknown } | undefined,
) => Math.max(Number(other?.ttft_ms) || Number(other?.frt) || 0, 0);

/** "6.8s", with the first token when the response streamed: "6.8s · 0.9s". */
const latencyLabel = (record: LogRecord) => {
  const duration = recordedSeconds(record);
  if (duration === null) return EMPTY_CELL;
  const total = formatSeconds(duration);
  const firstToken = firstTokenMsOf(record.otherParsed);
  if (!record.is_stream || firstToken <= 0) return total;
  return `${total} · ${formatSeconds(firstToken / 1000)}`;
};

const formatSeconds = (seconds: number) =>
  `${seconds >= 100 ? Math.round(seconds) : seconds.toFixed(1)}s`;

const compactTokenFormat = new Intl.NumberFormat('en', {
  maximumFractionDigits: 1,
  notation: 'compact',
});

/** 18400 → "18.4K". Latin K/M on purpose: 万 would change the column width. */
const shortTokens = (value: unknown) =>
  compactTokenFormat.format(Number(value) || 0);

/** Output tokens per second of generation, for a streamed answer only: a
 *  non-streamed duration includes reading the prompt. 0 when there is no
 *  measured generation time or output. */
export const outputSpeed = (record: LogRecord) => {
  if (Number(record.type) !== 2) return 0;
  const duration = recordedSeconds(record) ?? 0;
  const firstMs = firstTokenMsOf(record.otherParsed);
  const output = Number(record.completion_tokens) || 0;
  if (!record.is_stream || firstMs <= 0 || firstMs / 1000 >= duration) return 0;
  const generation = duration - firstMs / 1000;
  if (generation <= 0 || output <= 0) return 0;
  const raw = output / generation;
  return raw >= 1 ? Math.round(raw) : Math.max(0.1, Math.round(raw * 10) / 10);
};

const retryCount = (record: LogRecord) => {
  const useChannel = record.otherParsed?.admin_info?.use_channel;
  return Array.isArray(useChannel) ? Math.max(0, useChannel.length - 1) : 0;
};

type LogLane = 'stable' | 'agent' | 'fallback';

/** The lane a request ran on. The log's `group` is the lane slug; anything
 *  else (an old user-tier group, a top-up row) is not a lane and gets no tag. */
const logLane = (record: LogRecord | null): LogLane | null => {
  if (!record || ![2, 5].includes(Number(record.type))) return null;
  // A request refused before routing never reached a lane; its group is only
  // the default and would claim a lane it did not use.
  if (Number(record.type) === 5) {
    const other = record.otherParsed;
    const tried =
      other?.any_provider_attempted === true ||
      Number(other?.channel_id) > 0 ||
      (Array.isArray(other?.admin_info?.use_channel) &&
        other.admin_info.use_channel.length > 0);
    if (!tried) return null;
  }
  const group = String(record.group || record.otherParsed?.group || '')
    .trim()
    .toLowerCase();
  if (group && canonicalLane(group) === 'agent') return 'agent';
  if (!group || canonicalLane(group) !== 'stable') return null;
  // The gateway records the lane a Key asked for only when it had to serve
  // the request on the stable lane instead.
  const requested = String(record.otherParsed?.lane_requested || '');
  return requested && canonicalLane(requested) !== 'stable'
    ? 'fallback'
    : 'stable';
};

function LaneChip({ lane, t }: { lane: LogLane; t: TFunction }) {
  if (lane === 'fallback') {
    return (
      <span
        className='logv2-lane logv2-lane--fallback'
        title={t('page.console.log.lane.fallbackHint')}
      >
        {t('page.console.log.lane.fallback')}
      </span>
    );
  }
  return (
    <span className={`logv2-lane logv2-lane--${lane}`}>
      {t(`page.console.log.lane.${lane}`)}
    </span>
  );
}

/** Consumes and errors read as an outcome (a dot and a word); the other
 *  record kinds keep their type name. */
/** A video or image job not settled yet: its row is written at submission
 *  and completed in place when the job finishes. */
const isPendingMediaLog = (record: LogRecord | null) =>
  Number(record?.type) === 2 && record?.otherParsed?.pending === true;

function LogStatus({ record, t }: { record: LogRecord; t: TFunction }) {
  const type = Number(record.type);
  if (isPendingMediaLog(record)) {
    return (
      <span className='logv2-status logv2-status--pending'>
        <span aria-hidden='true' className='logv2-status__dot' />
        {t('page.console.log.status.pending')}
      </span>
    );
  }
  if (type === 2 || type === 5) {
    const failed = type === 5;
    return (
      <span className={`logv2-status${failed ? ' logv2-status--bad' : ''}`}>
        <span aria-hidden='true' className='logv2-status__dot' />
        {failed
          ? t('page.console.log.status.failed')
          : t('page.console.log.status.ok')}
      </span>
    );
  }
  const label = logTypeLabel(record.type, t);
  return <span className={logChipClass(label.variant)}>{label.label}</span>;
}

export type LogCellContext = {
  copyText: (value: unknown) => void | Promise<void>;
  isAdminUser: boolean;
  /** Whether this record's detail is expanded under its row. */
  isOpen?: (record: LogRecord) => boolean;
  onOpen: (record: LogRecord) => void;
  showUserInfo: (userId: number | string | null | undefined) => void;
  t: TFunction;
};

export function renderLogCell(
  columnId: string,
  record: LogRecord,
  ctx: LogCellContext,
): ReactNode {
  const { copyText, isAdminUser, isOpen, onOpen, showUserInfo, t } = ctx;
  const type = Number(record.type);
  const isTokenLog = [0, 2, 5].includes(type);
  const isConsume = [2, 5].includes(type);

  if (columnId === LOG_COLUMN_KEYS.TIME) {
    // The whole row opens the detail by pointer; the time is its keyboard
    // handle, so it says whether the detail below is open.
    return (
      <button
        type='button'
        aria-expanded={isOpen ? isOpen(record) : undefined}
        aria-label={t('page.console.log.detail.toggle', {
          time: String(record.timestamp2string ?? ''),
        })}
        className='logv2-link logv2-time'
        title={String(record.timestamp2string ?? '')}
        onClick={(event: MouseEvent<HTMLButtonElement>) => {
          event.stopPropagation();
          onOpen(record);
        }}
      >
        {isOpen?.(record) ? '▾ ' : ''}
        {shortTimestamp(record.timestamp2string)}
      </button>
    );
  }
  if (columnId === LOG_COLUMN_KEYS.SESSION) {
    return <SessionLogCell record={record} t={t} />;
  }
  if (columnId === LOG_COLUMN_KEYS.TYPE) {
    return <LogStatus record={record} t={t} />;
  }
  if (columnId === LOG_COLUMN_KEYS.REASON) {
    const reason = typeof record.reason === 'string' ? record.reason : '';
    if (!reason) return EMPTY_CELL;
    return <ReasonChip code={reason} compact />;
  }
  if (columnId === LOG_COLUMN_KEYS.MODEL) {
    if (!record.model_name) return EMPTY_CELL;
    // The upstream model is operator information; customers see the model
    // they asked for and the lane it ran on.
    const upstream = isAdminUser
      ? record.otherParsed?.upstream_model_name
      : undefined;
    const lane = logLane(record);
    return (
      <span className='logv2-modelcell'>
        <span
          className='logv2-model'
          title={
            upstream && upstream !== record.model_name
              ? t('page.console.log.upstreamModel', { model: upstream })
              : String(record.model_name)
          }
        >
          {String(record.model_name)}
        </span>
        {lane ? <LaneChip lane={lane} t={t} /> : null}
        {isPendingMediaLog(record) ? (
          <span className='logv2-modelcell__note'>
            {' · '}
            {t('page.console.log.status.pending')}
          </span>
        ) : type === 5 ? (
          <span className='logv2-modelcell__note'>
            {' · '}
            {Number(record.otherParsed?.status_code) ||
              t('page.console.log.status.failed')}
          </span>
        ) : retryCount(record) > 0 ? (
          <span className='logv2-modelcell__note'>
            {' · '}
            {t('page.console.log.retryShort', {
              count: retryCount(record),
              defaultValue: '重试 {{count}}',
            })}
          </span>
        ) : null}
      </span>
    );
  }
  if (columnId === LOG_COLUMN_KEYS.TOKEN) {
    return record.token_name ? (
      <span className='logv2-keyname' title={String(record.token_name)}>
        {String(record.token_name)}
      </span>
    ) : (
      EMPTY_CELL
    );
  }
  if (columnId === LOG_COLUMN_KEYS.CHANNEL) {
    if (!isAdminUser || !isTokenLog) return EMPTY_CELL;
    // channel_id stays operator-internal (json:"-"); admin listings resolve
    // the readable channel_name server side.
    return (
      <span
        className='logv2-soft'
        title={record.channel_name ? String(record.channel_name) : undefined}
      >
        {record.channel_name || t('page.console.log.detail.unknownChannel')}
      </span>
    );
  }
  if (
    columnId === LOG_COLUMN_KEYS.PROMPT ||
    columnId === LOG_COLUMN_KEYS.COMPLETION
  ) {
    const value =
      columnId === LOG_COLUMN_KEYS.PROMPT
        ? record.prompt_tokens
        : record.completion_tokens;
    if (isPendingMediaLog(record) || !Number(value)) return EMPTY_CELL;
    return isTokenLog && !errorUsageUnknown(record)
      ? shortTokens(value)
      : EMPTY_CELL;
  }
  if (columnId === LOG_COLUMN_KEYS.SPEED && !isPendingMediaLog(record)) {
    const speed = outputSpeed(record);
    return speed > 0 ? (
      <span className='logv2-soft'>{speed.toLocaleString()} tok/s</span>
    ) : (
      EMPTY_CELL
    );
  }
  if (columnId === LOG_COLUMN_KEYS.COST) {
    if (isPendingMediaLog(record)) {
      return (
        <span className='logv2-soft'>
          {t('page.console.log.cost.held', {
            amount: formatCost(Number(record.otherParsed?.hold_microusd) || 0),
          })}
        </span>
      );
    }
    if (record.isRefund) {
      return (
        <span className='logv2-chip logv2-chip--bad'>
          {record.refundCostDisplay ||
            formatCost(-Math.abs(record.amount_microusd || 0))}
        </span>
      );
    }
    if (type === 1) {
      return (
        <span className='logv2-credit'>
          +{formatCost(record.amount_microusd)}
        </span>
      );
    }
    if (type === 5 && !(Number(record.amount_microusd) > 0)) {
      return '$0.0000';
    }
    const tier = logContextTier(record);
    const onPlan = Boolean(parseQuoteBreakdown(record)?.discount?.plan);
    return tier || onPlan ? (
      <span className='logv2-cost'>
        {tier ? (
          <span
            className='logv2-cost__tier'
            title={t('page.console.log.contextTier.tag', {
              defaultValue: '长上下文',
            })}
          >
            &gt;{formatTierThreshold(tier.threshold)}
          </span>
        ) : null}
        <span>{formatCost(record.amount_microusd)}</span>
        {onPlan ? (
          <span className='logv2-chip logv2-chip--plan'>
            {t('page.console.log.m3.planTag', { defaultValue: '专属' })}
          </span>
        ) : null}
      </span>
    ) : (
      formatCost(record.amount_microusd)
    );
  }
  if (
    columnId === LOG_COLUMN_KEYS.USE_TIME ||
    (columnId === LOG_COLUMN_KEYS.SPEED && isPendingMediaLog(record))
  ) {
    // A job still running has no speed; the time it has waited stands in.
    if (isPendingMediaLog(record)) {
      const waited = Math.max(
        0,
        Math.floor(Date.now() / 1000) - Number(record.created_at || 0),
      );
      return (
        <span className='logv2-soft'>
          {t('page.console.log.pendingFor', {
            time: `${Math.floor(waited / 60)}:${String(waited % 60).padStart(2, '0')}`,
          })}
        </span>
      );
    }
    return isConsume && !errorUsageUnknown(record) ? (
      <span className='logv2-soft'>{latencyLabel(record)}</span>
    ) : (
      EMPTY_CELL
    );
  }
  if (columnId === LOG_COLUMN_KEYS.RETRY) {
    if (!isAdminUser || !isTokenLog) return EMPTY_CELL;
    const count = retryCount(record);
    const useChannel = record.otherParsed?.admin_info?.use_channel;
    return (
      <span
        className={count > 0 ? undefined : 'logv2-faint'}
        title={Array.isArray(useChannel) ? useChannel.join(' → ') : undefined}
      >
        {count > 0
          ? t('page.console.log.retryTimes', {
              count,
              defaultValue: '{{count}} 次',
            })
          : EMPTY_CELL}
      </span>
    );
  }
  if (columnId === LOG_COLUMN_KEYS.GROUP) {
    const group = record.group || record.otherParsed?.group;
    return group ? (
      <span className='logv2-soft'>{String(group)}</span>
    ) : (
      EMPTY_CELL
    );
  }
  if (columnId === LOG_COLUMN_KEYS.IP) {
    return record.ip ? (
      <button
        type='button'
        className='logv2-link logv2-model'
        onClick={(event: MouseEvent<HTMLButtonElement>) => {
          event.stopPropagation();
          copyText(record.ip);
        }}
      >
        {String(record.ip)}
      </button>
    ) : (
      EMPTY_CELL
    );
  }
  if (columnId === LOG_COLUMN_KEYS.USERNAME) {
    if (!isAdminUser || !record.username) return EMPTY_CELL;
    return (
      <button
        type='button'
        className='logv2-link logv2-user'
        title={`#${record.user_id}`}
        onClick={(event: MouseEvent<HTMLButtonElement>) => {
          event.stopPropagation();
          showUserInfo(record.user_id);
        }}
      >
        {String(record.username)}
      </button>
    );
  }
  return EMPTY_CELL;
}

const parseQuoteBreakdown = (record: LogRecord): QuoteBreakdown | null => {
  const raw = record?.line_items;
  if (!raw) return null;
  if (typeof raw === 'object' && raw !== null) {
    return raw as QuoteBreakdown;
  }
  try {
    const parsed: unknown = JSON.parse(String(raw));
    return typeof parsed === 'object' && parsed !== null
      ? (parsed as QuoteBreakdown)
      : null;
  } catch {
    return null;
  }
};

/** The long-context tier a consume record was billed at, if any. */
const logContextTier = (record: LogRecord | null) => {
  const tier = record ? parseQuoteBreakdown(record)?.context_tier : undefined;
  const threshold = Number(tier?.threshold) || 0;
  if (threshold <= 0) return null;
  return { inputTokens: Number(tier?.input_tokens) || 0, threshold };
};

const lineItemLabel = (dimension: unknown, t: TFunction) => {
  const labels: Record<string, string> = {
    audio_input: t('page.console.log.detail.audioInput'),
    audio_output: t('page.console.log.detail.audioOutput'),
    cache_read: t('page.console.log.detail.cacheRead'),
    cache_write: t('page.console.log.detail.cacheWrite'),
    cache_write_5m: t('page.console.log.detail.cacheWrite5m'),
    cache_write_30m: t('page.console.log.detail.cacheWrite30m'),
    cache_write_12h: t('page.console.log.detail.cacheWrite12h'),
    cache_write_1h: t('page.console.log.detail.cacheWrite1h'),
    image_input: t('page.console.log.detail.imageInput'),
    image_output: t('page.console.log.detail.imageOutput'),
    input: t('page.console.log.detail.input'),
    output: t('page.console.log.detail.output'),
    request: t('page.console.log.detail.perCall'),
    web_search: t('page.console.log.detail.webSearch'),
    claude_web_search: t('page.console.log.detail.webSearch'),
    file_search: t('page.console.log.detail.fileSearch'),
    image_generation_call: t('page.console.log.detail.imageCall'),
    generated_image: t('pricing.images.generatedImage'),
    generated_image_high_resolution: t('pricing.images.highResolutionImage'),
    image_layer: t('pricing.images.imageLayer'),
    image_layer_high_resolution: t('pricing.images.highResolutionLayer'),
    image_reference: t('pricing.images.imageReference'),

    audio_input_separate: t('page.console.log.detail.audioInput'),
    minimum_charge: t('page.console.log.detail.minimumCharge'),
    second: t('page.console.log.detail.duration'),
  };
  return labels[String(dimension)] || String(dimension || '-');
};

type LedgerTone =
  | 'input'
  | 'cacheRead'
  | 'cacheWrite'
  | 'cacheWrite1h'
  | 'output'
  | 'image'
  | 'audio'
  | 'tool'
  | 'min';

type LedgerRow = {
  amountMicrousd: number;
  dimension: string;
  label: string;
  /** "96,512", "3 次"; empty when the line has only an amount. */
  quantity: string;
  tone: LedgerTone;
  /** "$2.00/M", "$10.00/千次"; empty when the line has only an amount. */
  unit: string;
};

/* Reading order of a bill: what went in, what came out, then the per-call
   extras and the minimum charge. */
const LEDGER_ORDER: Record<string, number> = {
  input: 0,
  image_input: 1,
  cache_read: 2,
  cache_write: 3,
  cache_write_5m: 3,
  cache_write_1h: 4,
  cache_write_30m: 3,
  cache_write_12h: 4,
  audio_input: 5,
  output: 6,
  image_output: 7,
  audio_output: 8,
  minimum_charge: 99,
};

const LEDGER_TONE: Record<string, LedgerTone> = {
  input: 'input',
  output: 'output',
  cache_read: 'cacheRead',
  cache_write: 'cacheWrite',
  cache_write_5m: 'cacheWrite',
  cache_write_1h: 'cacheWrite1h',
  cache_write_30m: 'cacheWrite',
  cache_write_12h: 'cacheWrite1h',
  image_input: 'image',
  image_output: 'image',
  audio_input: 'audio',
  audio_output: 'audio',
  minimum_charge: 'min',
};

const TOKEN_LINE_DIMENSIONS = new Set(
  Object.keys(LEDGER_TONE).filter((key) => key !== 'minimum_charge'),
);

const usdToMicro = (usd: unknown) => Math.round((Number(usd) || 0) * 1e6);

/** Every line of a consume record's bill, with the quantity and unit price a
 *  reader can multiply by hand. Per-call tools keep only their total in the
 *  line item, so their count and price come from the request record. */
function buildLedgerRows(record: LogRecord, t: TFunction): LedgerRow[] {
  const quote = parseQuoteBreakdown(record);
  const other = record.otherParsed || {};
  const lineItems = Array.isArray(quote?.line_items) ? quote.line_items : [];
  const perThousand = (count: unknown, priceUSD: unknown) => ({
    quantity:
      Number(count) > 0 ? t('page.console.log.m3.times', { n: count }) : '',
    unit:
      Number(priceUSD) > 0
        ? `${formatUnitPrice(usdToMicro(priceUSD))}${t('page.console.log.m3.perThousand')}`
        : '',
  });
  return lineItems
    .map((item): LedgerRow => {
      const dimension = String(item?.dimension || '');
      const quantity = Number(item?.quantity) || 0;
      const unitMicrousd = Number(item?.unit_microusd) || 0;
      let shown = { quantity: '', unit: '' };
      if (TOKEN_LINE_DIMENSIONS.has(dimension)) {
        shown = {
          quantity: quantity.toLocaleString(),
          unit: `${formatUnitPrice(unitMicrousd)}/M`,
        };
      } else if (dimension === 'request') {
        shown = {
          quantity: t('page.console.log.m3.times', { n: quantity }),
          unit: `${formatUnitPrice(unitMicrousd)}${t('page.console.log.m3.perCall')}`,
        };
      } else if (
        [
          'generated_image',
          'generated_image_high_resolution',
          'image_layer',
          'image_layer_high_resolution',
          'image_reference',
        ].includes(dimension)
      ) {
        shown = {
          quantity: t('pricing.images.imagesQty', { n: quantity }),
          unit: `${formatUnitPrice(unitMicrousd)}${t('pricing.images.perImage')}`,
        };
      } else if (dimension === 'second') {
        shown = {
          quantity: t('page.console.log.m3.secondsQty', { n: quantity }),
          unit: `${formatUnitPrice(unitMicrousd)}${t('page.console.log.m3.perSecond')}`,
        };
      } else if (
        dimension === 'web_search' ||
        dimension === 'claude_web_search'
      ) {
        shown = perThousand(
          other.web_search_call_count,
          other.web_search_price,
        );
      } else if (dimension === 'file_search') {
        shown = perThousand(
          other.file_search_call_count,
          other.file_search_price,
        );
      } else if (dimension === 'image_generation_call') {
        const price = Number(other.image_generation_call_price) || 0;
        shown = {
          quantity: t('page.console.log.m3.times', { n: 1 }),
          unit:
            price > 0
              ? `${formatUnitPrice(usdToMicro(price))}${t('page.console.log.m3.perCall')}`
              : '',
        };
      }
      return {
        amountMicrousd: Number(item?.amount_microusd) || 0,
        dimension,
        label: ledgerLabel(dimension, t),
        tone: LEDGER_TONE[dimension] ?? 'tool',
        ...shown,
      };
    })
    .sort(
      (a, b) =>
        (LEDGER_ORDER[a.dimension] ?? 50) - (LEDGER_ORDER[b.dimension] ?? 50),
    );
}

const ledgerLabel = (dimension: string, t: TFunction) => {
  if (dimension === 'cache_write_30m')
    return t('page.console.log.m3.cacheWrite30m');
  if (dimension === 'cache_write_12h')
    return t('page.console.log.m3.cacheWrite12h');
  if (dimension === 'cache_write_5m')
    return t('page.console.log.m3.cacheWrite5m');
  if (dimension === 'cache_write_1h')
    return t('page.console.log.m3.cacheWrite1h');
  if (dimension === 'second') return t('page.console.log.m3.perSecondLine');
  return lineItemLabel(dimension, t);
};

/** What the same usage would have cost at the vendor's list price, recorded
 *  when the request was billed. Shown only when it is a real saving: no
 *  "省 0%", never a negative number. */
const officialSaving = (record: LogRecord) => {
  if (record.isRefund) return null;
  const quote = parseQuoteBreakdown(record);
  const minimumCharge = (quote?.line_items ?? []).some(
    (item) => String(item?.dimension) === 'minimum_charge',
  );
  if (minimumCharge) return null;
  const official = Number(quote?.official?.total_microusd) || 0;
  const charged = Number(record.amount_microusd) || 0;
  if (official <= 0 || charged <= 0) return null;
  // More than 20× the charge is not a discount anyone sells; it is a
  // catalogue price in the wrong unit, and the page must not advertise it.
  if (official > charged * 20) return null;
  const saved = official - charged;
  const pct = Math.round((saved / official) * 100);
  if (pct < 1) return null;
  return { official, pct, saved };
};

function DetailFact({
  label,
  children,
}: {
  children: ReactNode;
  label: ReactNode;
}) {
  return (
    <>
      <span className='logv2-d__k'>{label}</span>
      <span className='logv2-d__v'>{children}</span>
    </>
  );
}

/** One figure in the detail's top row: a label, the value, a caption. */
function DetailMini({
  label,
  sub,
  value,
}: {
  label: ReactNode;
  sub?: ReactNode;
  value: ReactNode;
}) {
  return (
    <div className='logv2-d__mini'>
      <span className='logv2-d__label'>{label}</span>
      <b className='logv2-d__value'>{value}</b>
      {sub ? <span className='logv2-d__sub'>{sub}</span> : null}
    </div>
  );
}

/** A span of the request on one track: where it starts and how long it ran,
 *  as fractions of the whole. */
function TimingRow({
  label,
  left,
  tone,
  value,
  width,
}: {
  label: ReactNode;
  left: number;
  tone: 'ink' | 'soft';
  value: string;
  width: number;
}) {
  const widthPct = Math.min(Math.max(width * 100, 1), 100);
  const leftPct = Math.min(Math.max(left * 100, 0), 100 - widthPct);
  return (
    <div className='logv2-d__timing'>
      <span>{label}</span>
      <span className='logv2-d__track'>
        <i
          data-tone={tone}
          style={{
            left: `${leftPct.toFixed(1)}%`,
            width: `${widthPct.toFixed(1)}%`,
          }}
        />
      </span>
      <span className='logv2-mono'>{value}</span>
    </div>
  );
}

/* A video or image request's job, read by its Task ID when the row opens:
   its spec, timeline, charge and error. */
function useLogMediaTask(jobId: string, admin: boolean) {
  const [searchParams] = useSearchParams();
  const { activeScope } = useConsoleScope();
  const activeProjectId =
    activeScope.plane === 'customer' && activeScope.project?.isShared
      ? activeScope.project.id
      : undefined;
  const project = getUsageProjectScope(
    searchParams.toString(),
    activeProjectId,
  );
  const query = useQuery({
    queryKey: queryKeys.console.detail('log-media-task', [
      jobId,
      admin,
      project.project_id ?? '',
    ]),
    queryFn: async () => {
      /* q matches inside prompts too, so a newer job can come first; read a
         few and take the exact ID. */
      const search = createSearchParams({
        p: 1,
        page_size: 10,
        project_id: project.project_id,
        q: jobId,
        token_id: project.token_id,
        user_id: project.user_id,
      });
      const url = admin ? '/api/log/tasks' : '/api/log/self/tasks';
      const page = unwrap<{ items?: ConsoleTask[] }>(
        await API.get(`${url}?${search}`, {
          skipErrorHandler: true,
        } as never),
      );
      return page?.items?.find((task) => task.id === jobId) ?? null;
    },
    enabled: Boolean(jobId),
    staleTime: 30_000,
    // Keep looking while the job runs, as the list does.
    refetchInterval: (state) => {
      const status = state.state.data?.status;
      return status && status !== 'succeeded' && status !== 'failed'
        ? 10_000
        : false;
    },
  });
  return query.data ?? null;
}

const clock = (unix: number) => {
  const d = new Date(unix * 1000);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
};

/** 提交 → 开始生成 → 完成 (or 上游拒绝 → 退回), one line each. */
function MediaTimeline({ task, t }: { task: ConsoleTask; t: TFunction }) {
  const M = 'page.console.log.media';
  const failed = task.status === 'failed';
  const steps: { at: number; text: string; quiet?: boolean }[] = [
    {
      at: task.created_at,
      text: task.hold_microusd
        ? t(`${M}.tl.submit`, { amount: formatTaskCost(task.hold_microusd) })
        : t(`${M}.tl.submitted`),
    },
  ];
  if (task.started_at)
    steps.push({ at: task.started_at, text: t(`${M}.tl.start`) });
  if (task.completed_at) {
    steps.push(
      failed
        ? {
            at: task.completed_at,
            quiet: true,
            text:
              task.error?.code === 'content_policy_violation'
                ? t(`${M}.tl.rejected`)
                : t(`${M}.tl.failed`),
          }
        : {
            at: task.completed_at,
            text: t(`${M}.tl.done`, {
              amount: formatTaskCost(task.charge_microusd),
            }),
          },
    );
    if (task.refund_microusd)
      steps.push({
        at: task.completed_at,
        quiet: true,
        text: t(`${M}.tl.refund`, {
          amount: formatTaskCost(task.refund_microusd),
        }),
      });
  }
  return (
    <>
      <ol className='logv2-d__tl'>
        {steps.map((step, index) => (
          <li data-quiet={step.quiet || undefined} key={index}>
            <span className='logv2-mono'>{clock(step.at)}</span>
            <span>{step.text}</span>
          </li>
        ))}
      </ol>
      {failed && task.error?.message ? (
        <pre className='logv2-d__err'>
          {task.error.code ? `${task.error.code}: ` : ''}
          {task.error.message}
        </pre>
      ) : null}
    </>
  );
}

export function LogDetailPanel({
  record,
  t,
  copyText,
  isAdminUser,
  standalone = false,
  hideSession = false,
}: {
  copyText: (value: unknown) => void | Promise<void>;
  isAdminUser: boolean;
  record: LogRecord | null;
  /** A deep-linked request that is not on the page has no row above it, so
   *  the panel names the request itself. */
  standalone?: boolean;
  /** Inside a session's own page the "which session" block says nothing. */
  hideSession?: boolean;
  t: TFunction;
}) {
  const rows = useMemo(
    () => (record ? buildLedgerRows(record, t) : []),
    [record, t],
  );
  const task = useLogMediaTask(
    String(record?.otherParsed?.media_job_id || ''),
    isAdminUser,
  );

  if (!record) return null;

  const other = record.otherParsed || {};
  const type = Number(record.type);
  const isConsume = type === 2;
  const isFailed = type === 5;
  const isTokenLog = [0, 2, 5].includes(type);
  const lane = logLane(record);
  const saving = officialSaving(record);
  const tier = logContextTier(record);

  const duration = recordedSeconds(record);
  const firstTokenMs = firstTokenMsOf(other);
  const isStream = Boolean(record.is_stream);
  const hasFirstToken = isStream && firstTokenMs > 0;
  const streamed = hasFirstToken && firstTokenMs / 1000 <= (duration ?? 0);
  const speed = outputSpeed(record);
  const retries = retryCount(record);

  const effortClamped =
    other.effort_clamped === true && other.effort_applied
      ? t('page.console.log.detail.effortClamped', {
          requested: String(other.effort_requested ?? ''),
          applied: String(other.effort_applied),
          source:
            other.effort_cap_source === 'member'
              ? t('page.console.log.detail.effortSourceMember')
              : t('page.console.log.detail.effortSourceKey'),
        })
      : '';
  const reasoning = effortClamped || String(other.reasoning_effort || '');
  const path = String(other.request_path || '');
  const requestId = String(record.request_id || '');
  // A video or image job settles minutes after its request; its own page has
  // the file, the timeline and the hold.
  const mediaJobId = String(other.media_job_id || '');
  const isMedia = Boolean(mediaJobId) || /\/(videos|images)(\/|$)/.test(path);
  const pending = isPendingMediaLog(record);
  const decisionMeta = isUnknownRecord(other.decision) ? other.decision : null;
  const generationId = String(decisionMeta?.generation_request_id || '');
  const parentId = String(other.parent_request_id || '');
  const statusCode = Number(other.status_code) || 0;
  const errorCode = String(other.error_code || other.error_type || '');
  const reason = typeof record.reason === 'string' ? record.reason : '';
  const useChannel = Array.isArray(other?.admin_info?.use_channel)
    ? (other.admin_info.use_channel as unknown[]).map(String)
    : [];
  const upstream = String(other.upstream_model_name || '');
  const chargeLabel = record.isRefund
    ? record.refundCostDisplay ||
      formatCost(-Math.abs(record.amount_microusd || 0))
    : formatCost(record.amount_microusd);
  const usageKnown = isTokenLog && !errorUsageUnknown(record);
  const cacheRow = rows.find((row) => row.dimension === 'cache_read');
  const cacheTokens = Number(cacheRow?.quantity.replace(/[^\d]/g, '')) || 0;
  const priceRows = rows.filter((row) => row.amountMicrousd > 0).slice(0, 2);
  const none = EMPTY_CELL;

  const tierRates: string[] = [];
  if (tier) {
    const pick = (dim: string, labelKey: string, fallback: string) => {
      const row = rows.find((item) => item.dimension === dim && item.unit);
      if (!row?.unit) return null;
      return `${t(labelKey, { defaultValue: fallback })} ${row.unit.replace(/\/M$/, '')}`;
    };
    const cacheWrite = rows.find(
      (item) => item.dimension.startsWith('cache_write') && item.unit,
    );
    [
      pick('input', 'page.console.log.d.rateIn', '入'),
      pick('cache_read', 'page.console.log.d.rateCacheRead', '缓读'),
      cacheWrite?.unit
        ? `${t('page.console.log.d.rateCacheWrite', { defaultValue: '缓写' })} ${cacheWrite.unit.replace(/\/M$/, '')}`
        : null,
      pick('output', 'page.console.log.d.rateOut', '出'),
    ].forEach((part) => {
      if (part) tierRates.push(part);
    });
  }

  const chargeSub = saving
    ? t('page.console.log.d.officialSaved', {
        defaultValue: '官方价 {{official}} · 省 {{pct}}%',
        official: formatCost(saving.official),
        pct: saving.pct,
      })
    : tier
      ? t('page.console.log.d.tierChargeSub', {
          defaultValue: '长上下文段',
        })
      : priceRows.length
        ? priceRows
            .map((row) => `${row.label} ${formatCost(row.amountMicrousd)}`)
            .join(' · ')
        : undefined;
  const retryMini = (
    <DetailMini
      label={t('page.console.log.column.retry')}
      value={
        retries > 0
          ? t('page.console.log.d.times', {
              count: retries,
              defaultValue: '{{count}} 次',
            })
          : none
      }
    />
  );
  const durationMini = (
    <DetailMini
      label={t('page.console.log.d.duration', { defaultValue: '用时' })}
      value={duration ? formatSeconds(duration) : none}
    />
  );
  const M = 'page.console.log.media';
  const taskFailed = task?.status === 'failed';
  const taskDone = task?.status === 'succeeded';
  const minis = isMedia ? (
    <>
      <DetailMini
        label={t('page.console.log.m3.statusCode')}
        sub={taskFailed ? t(`${M}.failedLater`) : undefined}
        value={statusCode || (isFailed ? none : pending ? none : 200)}
      />
      <DetailMini
        label={t('page.console.log.column.cost')}
        sub={
          task?.refund_microusd && task.hold_microusd
            ? t(`${M}.heldRefunded`, {
                amount: formatTaskCost(task.hold_microusd),
              })
            : rows[0]?.quantity && rows[0]?.unit
              ? `${rows[0].quantity} × ${rows[0].unit}`
              : undefined
        }
        value={pending && !record.amount_microusd ? none : chargeLabel}
      />
      <DetailMini
        label={t(`${M}.submitTime`)}
        value={duration ? formatSeconds(duration) : none}
      />
      <DetailMini
        label={taskFailed ? t(`${M}.failedAt`) : t(`${M}.genTime`)}
        value={
          task?.completed_at
            ? taskFailed
              ? t(`${M}.after`, {
                  time: formatTaskSeconds(
                    task.completed_at - task.created_at,
                    t,
                  ),
                })
              : formatTaskSeconds(
                  task.completed_at - (task.started_at || task.created_at),
                  t,
                )
            : none
        }
      />
      <DetailMini
        label={t(`${M}.output`)}
        sub={taskDone ? taskSpecText(task, t) : undefined}
        value={
          taskDone
            ? task.kind === 'image'
              ? t(`${M}.images`, { n: task.spec?.images || 1 })
              : t(`${M}.videos`, { n: 1 })
            : none
        }
      />
      {retryMini}
    </>
  ) : (
    <>
      <DetailMini
        label='TTFT'
        value={hasFirstToken ? formatSeconds(firstTokenMs / 1000) : none}
      />
      <DetailMini
        label={t('page.console.log.d.speed', { defaultValue: '输出速度' })}
        value={speed > 0 ? `${speed.toLocaleString()} tok/s` : none}
      />
      <DetailMini
        label={t('page.console.log.m3.charged')}
        sub={chargeSub}
        value={chargeLabel}
      />
      <DetailMini
        label='Token'
        sub={
          usageKnown && Number(record.prompt_tokens) > 0
            ? cacheTokens > 0
              ? t('page.console.log.d.cacheRead', {
                  defaultValue: '缓存读取 {{tokens}}',
                  tokens: shortTokens(cacheTokens),
                })
              : t('page.console.log.d.cacheMiss', {
                  defaultValue: '未命中缓存',
                })
            : undefined
        }
        value={
          usageKnown &&
          (Number(record.prompt_tokens) > 0 ||
            Number(record.completion_tokens) > 0)
            ? `${shortTokens(record.prompt_tokens)} → ${shortTokens(record.completion_tokens)}`
            : none
        }
      />
      {retryMini}
      {durationMini}
    </>
  );

  /* 上游响应: the first token and the generation on one track; a request
     that did not stream is one span. */
  const total = duration ?? 0;
  const firstSeconds = streamed ? firstTokenMs / 1000 : 0;
  const timing =
    isConsume && total > 0 && !isMedia ? (
      <section className='logv2-d__col'>
        <h4 className='logv2-d__h'>
          {t('page.console.log.d.upstream', { defaultValue: '上游响应' })}
        </h4>
        <div className='logv2-d__timings'>
          {streamed ? (
            <TimingRow
              label={
                <>
                  {t('page.console.log.d.upstreamTtft', {
                    defaultValue: '上游 · TTFT',
                  })}
                  <span className='logv2-d__tag'>{statusCode || 200}</span>
                </>
              }
              left={0}
              tone='ink'
              value={formatSeconds(firstSeconds)}
              width={firstSeconds / total}
            />
          ) : null}
          <TimingRow
            label={t('page.console.log.d.upstreamGenerate', {
              defaultValue: '上游 · 生成',
            })}
            left={firstSeconds / total}
            tone='soft'
            value={formatSeconds(total - firstSeconds)}
            width={(total - firstSeconds) / total}
          />
          <span className='logv2-d__total'>
            {t('page.console.log.d.total', {
              defaultValue: '合计 {{time}}',
              time: formatSeconds(total),
            })}
          </span>
        </div>
      </section>
    ) : isMedia && mediaJobId ? (
      <section className='logv2-d__col'>
        <h4 className='logv2-d__h'>
          {t('page.console.log.d.task', { defaultValue: '任务' })}
        </h4>
        <div className='logv2-d__facts'>
          <DetailFact label='Task ID'>
            <Link
              className='logv2-link logv2-mono'
              to={`/console/tasks?${createSearchParams({
                q: mediaJobId,
                start_timestamp: String(
                  Math.max(0, Number(record.created_at || 0) - 3600),
                ),
                end_timestamp: String(Math.floor(Date.now() / 1000) + 60),
                task: mediaJobId,
              })}`}
              onClick={(event) => event.stopPropagation()}
            >
              {mediaJobId} ↗
            </Link>
          </DetailFact>
          <DetailFact
            label={t('page.console.log.d.taskStatus', { defaultValue: '状态' })}
          >
            {taskFailed
              ? task?.error?.code === 'content_policy_violation'
                ? t(`${M}.failedPolicy`)
                : t('page.console.log.status.failed')
              : task && task.status !== 'succeeded'
                ? t('page.console.log.status.pending')
                : pending
                  ? t('page.console.log.status.pending')
                  : isFailed
                    ? t('page.console.log.status.failed')
                    : t('page.console.log.status.ok')}
          </DetailFact>
        </div>
        {task ? <MediaTimeline task={task} t={t} /> : null}
      </section>
    ) : isFailed && statusCode > 0 ? (
      <section className='logv2-d__col'>
        <h4 className='logv2-d__h'>
          {t('page.console.log.d.upstream', { defaultValue: '上游响应' })}
        </h4>
        <div className='logv2-d__facts'>
          <DetailFact label={t('page.console.log.m3.statusCode')}>
            <span className='logv2-mono'>
              {errorCode ? `${statusCode} · ${errorCode}` : statusCode}
            </span>
          </DetailFact>
        </div>
      </section>
    ) : null;

  return (
    <div className='logv2-d'>
      {standalone ? (
        <div className='logv2-m3__standalone'>
          <span className='logv2-time'>{record.timestamp2string}</span>
          <LogStatus record={record} t={t} />
          {record.model_name ? (
            <span className='logv2-modelcell'>
              <span className='logv2-model'>{String(record.model_name)}</span>
              {lane ? <LaneChip lane={lane} t={t} /> : null}
            </span>
          ) : null}
        </div>
      ) : null}

      {isFailed ? (
        <FailureSummary
          amountMicrousd={Number(record.amount_microusd) || 0}
          content={String(record.content || '')}
          reason={reason}
          t={t}
        />
      ) : null}

      {!isTokenLog && record.content ? (
        <p className='logv2-m3__content'>{String(record.content)}</p>
      ) : null}

      {isTokenLog ? <div className='logv2-d__minis'>{minis}</div> : null}

      {isTokenLog || requestId ? (
        <div className='logv2-d__cols'>
          <section className='logv2-d__col'>
            <h4 className='logv2-d__h'>
              {t('page.console.log.d.model', { defaultValue: '模型' })}
            </h4>
            <div className='logv2-d__facts'>
              <DetailFact
                label={t('page.console.log.d.model', { defaultValue: '模型' })}
              >
                <span className='logv2-mono'>
                  {String(record.model_name || none)}
                </span>
              </DetailFact>
              {isAdminUser && upstream ? (
                <DetailFact label={t('page.console.log.m3.upstream')}>
                  <span className='logv2-mono'>{upstream}</span>
                </DetailFact>
              ) : null}
              <DetailFact label={t('page.console.log.lane.label')}>
                {lane ? t(`page.console.log.lane.${lane}`) : none}
              </DetailFact>
              {isMedia && task ? (
                <DetailFact label={t(`${M}.spec`)}>
                  {taskSpecText(task, t) || none}
                </DetailFact>
              ) : null}
              {isMedia ? null : (
                <DetailFact label='Reasoning effort'>
                  <span className='logv2-mono'>{reasoning || none}</span>
                </DetailFact>
              )}
              {tier ? (
                <>
                  <span className='logv2-d__tier-sep' aria-hidden='true' />
                  <DetailFact
                    label={t('page.console.log.d.billingTier', {
                      defaultValue: '计费分段',
                    })}
                  >
                    <span className='logv2-d__tierval'>
                      <span className='logv2-d__tierdot' aria-hidden='true' />
                      <span className='logv2-mono'>
                        &gt;{formatTierThreshold(tier.threshold)}
                      </span>
                      <span>
                        {t('page.console.log.contextTier.tag', {
                          defaultValue: '长上下文',
                        })}
                      </span>
                      {tier.inputTokens > 0 ? (
                        <span className='logv2-d__tier-in'>
                          ({shortTokens(tier.inputTokens)})
                        </span>
                      ) : null}
                    </span>
                  </DetailFact>
                  {tierRates.length ? (
                    <DetailFact
                      label={t('page.console.log.d.appliedRates', {
                        defaultValue: '执行单价',
                      })}
                    >
                      <span className='logv2-mono logv2-d__rates'>
                        {tierRates.join(' · ')}
                      </span>
                    </DetailFact>
                  ) : null}
                </>
              ) : null}
            </div>
          </section>
          <section className='logv2-d__col'>
            <h4 className='logv2-d__h'>
              {t('page.console.log.d.request', { defaultValue: '请求' })}
            </h4>
            <div className='logv2-d__facts'>
              <DetailFact label='Key'>
                <span className='logv2-mono'>
                  {String(record.token_name || none)}
                </span>
              </DetailFact>
              {requestId ? (
                <DetailFact label='Request ID'>
                  <span className='logv2-d__rid'>
                    <span className='logv2-mono'>{requestId}</span>
                    <button
                      type='button'
                      aria-label={t('page.console.tables.copy')}
                      className='logv2-d__copy'
                      onClick={(event) => {
                        event.stopPropagation();
                        void copyText(requestId);
                      }}
                    >
                      <Copy aria-hidden='true' size={13} />
                    </button>
                  </span>
                </DetailFact>
              ) : null}
              {path ? (
                <DetailFact label='Endpoint'>
                  <span className='logv2-mono'>POST {path}</span>
                </DetailFact>
              ) : null}
              {isMedia ? null : (
                <DetailFact
                  label={t('page.console.log.d.stream', {
                    defaultValue: '流式',
                  })}
                >
                  {isStream
                    ? t('page.console.log.d.yes', { defaultValue: '是' })
                    : t('page.console.log.d.no', { defaultValue: '否' })}
                </DetailFact>
              )}
              {record.ip ? (
                <DetailFact label={t('page.console.log.column.ip')}>
                  <span className='logv2-mono'>{String(record.ip)}</span>
                </DetailFact>
              ) : null}
              {isAdminUser && record.channel_name ? (
                <DetailFact label={t('page.console.log.column.channel')}>
                  {String(record.channel_name)}
                </DetailFact>
              ) : null}
              {isAdminUser && useChannel.length > 1 ? (
                <DetailFact label={t('page.console.log.column.retry')}>
                  <span className='logv2-mono'>{useChannel.join(' → ')}</span>
                </DetailFact>
              ) : null}
              {parentId ? (
                <DetailFact label={t('page.console.log.decision.parent')}>
                  <Link
                    className='logv2-link'
                    to={`/console/usage?scope=${isAdminUser ? 'platform' : 'self'}&request=${encodeURIComponent(parentId)}`}
                  >
                    {parentId}
                  </Link>
                </DetailFact>
              ) : null}
              {generationId ? (
                <DetailFact label={t('page.console.log.decision.generator')}>
                  <Link
                    className='logv2-link'
                    to={`/console/usage?scope=${isAdminUser ? 'platform' : 'self'}&request=${encodeURIComponent(generationId)}`}
                  >
                    {generationId}
                  </Link>
                </DetailFact>
              ) : null}
            </div>
          </section>
          {timing}
        </div>
      ) : null}

      {record.session_id && !hideSession ? (
        <SessionReceiptBlock isAdminUser={isAdminUser} record={record} t={t} />
      ) : null}
    </div>
  );
}

/** A failed request leads with what went wrong and whether it cost anything,
 *  then the upstream's own words. */
function FailureSummary({
  amountMicrousd,
  content,
  reason,
  t,
}: {
  amountMicrousd: number;
  content: string;
  reason: string;
  t: TFunction;
}) {
  // The rejection copy lives in the lazily loaded `projects` bundle.
  const { t: tProjects } = useTranslation(['projects', 'translation'], {
    nsMode: 'fallback',
  });
  const known = Boolean(reason) && isProjectRejection(reason);
  return (
    <div className='logv2-m3__fail'>
      <span className='logv2-m3__eyebrow'>
        {t('page.console.log.m3.whatHappened')}
      </span>
      <b className='logv2-m3__failtitle'>
        {known
          ? tProjects(rejectionLabelKey(reason))
          : t('page.console.log.m3.failed')}
      </b>
      <span className='logv2-m3__failbody'>
        {known ? `${tProjects(rejectionEffectKey(reason))} ` : ''}
        {amountMicrousd <= 0 ? t('page.console.log.m3.notCharged') : ''}
      </span>
      {content ? <pre className='logv2-m3__error'>{content}</pre> : null}
    </div>
  );
}

export function UsageLogFilters({
  headSlot,
  logs,
  viewSwitcher,
  scope,
  scopeChip,
  viewNarrowed = 0,
  onResetView,
}: {
  /* The page head, where 筛选 sits beside the range; inline without one. */
  headSlot?: HTMLElement | null;
  logs: UsageLogsState;
  viewSwitcher?: ReactNode;
  /* The operator's 平台全局 / 仅我自己 switch; it lives in the 筛选 popover. */
  scope?: ReactNode;
  /* A removable chip naming the current scope when it is not the default. */
  scopeChip?: ReactNode;
  /* How many of those chips are on (仅我自己, 用户消费): they count on the
     筛选 button like any condition. */
  viewNarrowed?: number;
  /* Puts 范围 and 视图 back to 平台全局 and 请求记录 for 清除全部. */
  onResetView?: () => void;
}) {
  const { t } = logs;
  const { availableScopes } = useConsoleScope();
  const hasPlatformScope = availableScopes.some(
    (item) => item.plane === 'platform',
  );
  /* On phones the lane switch and every condition move into one bottom
     sheet behind 筛选, and each change there applies at once so its
     「显示 N 条」 is the real count. */
  const narrow = useIsMobile();
  const [moreOpen, setMoreOpen] = useState(false);
  const form = useForm({
    defaultValues: logs.filters,
    resolver: zodResolver(filterSchema),
  });
  const values = form.watch();
  const { reset: resetForm } = form;

  // The 用户 view drills back into 明细 by pushing a username into the shared
  // filter state, so the form has to follow filters it did not submit itself.
  useEffect(() => {
    resetForm(logs.filters);
  }, [logs.filters, resetForm]);

  /* A customer's search box takes a model name or a request ID; an ID opens
     that request rather than filtering the list. */
  const [, setSearchParams] = useSearchParams();
  const submit = form.handleSubmit((values) => {
    const requestId = logs.isAdminUser ? '' : values.model_name.trim();
    if (requestId.startsWith('req_')) {
      setSearchParams(
        (current) => {
          const next = new URLSearchParams(current);
          next.set('request', requestId);
          return next;
        },
        { replace: true },
      );
      return;
    }
    logs.submitFilters({
      ...values,
      // An operator typing a different username intentionally leaves the
      // immutable deep-link scope and starts a fresh username search.
      user_id:
        values.username === logs.filters.username ? logs.filters.user_id : '',
    });
  });

  const applyFilters = (patch: Partial<UsageLogFilters>) => {
    logs.submitFilters({ ...logs.filters, ...patch });
  };

  /* 清除全部 (chip row and popover) and the phone sheet's 全部重置 take away
     everything 筛选 counts: the conditions, the lane, 仅我自己 and 用户消费.
     They apply at once; only the time range stays. */
  const clearAll = () => {
    const next = {
      ...logs.filters,
      channel: '',
      group: '',
      logType: '0',
      model_name: '',
      token_name: '',
      user_id: '',
      username: '',
    };
    form.reset(next);
    logs.submitFilters(next);
    onResetView?.();
  };

  /* The page has no search box: model, member and Key are conditions behind
     筛选. In the phone sheet text fields apply a beat after the last key. */
  const searchDebounced = useDebouncedCallback(() => void submit(), 400);
  const sheetText = (
    name: 'channel' | 'model_name' | 'token_name' | 'username',
  ) =>
    form.register(name, {
      onChange: () => {
        if (narrow) searchDebounced();
      },
    });

  // API request outcomes only: 全部 / 成功 / 失败 / 退款.
  // Top-ups live in Wallet; admin and system events live in Audit Logs.
  const statusOptions: Array<[string, string]> = [
    ['0', t('legacy.i18n.all.778fc8f994')],
    ['2', t('page.console.log.status.ok')],
    ['5', t('page.console.log.status.failed')],
    ['6', t('legacy.i18n.refund.b82ef83b7f')],
  ];
  const statusLabels = Object.fromEntries(statusOptions);
  const pickStatus = (value: string) => {
    form.setValue('logType', value);
    void submit();
  };

  const laneOptions: Array<{ label: string; value: string }> = [
    { label: t('page.console.log.lane.all'), value: '' },
    { label: t('page.console.log.lane.stable'), value: 'stable' },
    { label: t('page.console.log.lane.agent'), value: 'agent' },
  ];
  const pickLane = (value: string) => {
    form.setValue('group', value);
    void submit();
  };

  /* What the 筛选 button counts and the chip row names: the filters that live
     behind the popover and are set to something other than their default.
     On phones the lane is one of them. */
  const applied = logs.filters;
  const chips: Array<{ key: string; label: string; clear: () => void }> = [];
  if (applied.group) {
    chips.push({
      key: 'lane',
      label: t('page.console.log.filter.chipLane', {
        value:
          laneOptions.find((option) => option.value === applied.group)?.label ??
          applied.group,
      }),
      clear: () => applyFilters({ group: '' }),
    });
  }
  if (applied.logType && applied.logType !== '0') {
    chips.push({
      key: 'logType',
      label: t('page.console.log.filter.chipStatus', {
        defaultValue: '状态：{{value}}',
        value:
          statusLabels[applied.logType] ??
          logTypeLabel(Number(applied.logType), t).label,
      }),
      clear: () => applyFilters({ logType: '0' }),
    });
  }
  if (applied.model_name) {
    chips.push({
      key: 'model',
      label: t('page.console.log.filter.chipModel', {
        defaultValue: '模型：{{value}}',
        value: applied.model_name,
      }),
      clear: () => applyFilters({ model_name: '' }),
    });
  }
  if (applied.token_name) {
    chips.push({
      key: 'token',
      label: t('page.console.log.filter.chipKey', {
        defaultValue: 'Key：{{value}}',
        value: applied.token_name,
      }),
      clear: () => applyFilters({ token_name: '' }),
    });
  }
  if (logs.isAdminUser && applied.channel) {
    chips.push({
      key: 'channel',
      label: t('page.console.log.filter.chipChannel', {
        defaultValue: '渠道 ID：{{value}}',
        value: applied.channel,
      }),
      clear: () => applyFilters({ channel: '' }),
    });
  }
  if (logs.isAdminUser && applied.username) {
    chips.push({
      key: 'user',
      label: t('page.console.log.filter.userChip', {
        defaultValue: '用户：{{name}}',
        name: applied.username,
      }),
      clear: () => applyFilters({ user_id: '', username: '' }),
    });
  }
  const moreCount = chips.length + viewNarrowed;
  const popoverDirty = () =>
    (
      ['logType', 'model_name', 'token_name', 'channel', 'username'] as const
    ).some((key) => (values[key] ?? '') !== (logs.filters[key] ?? ''));

  /* A customer picks a Key from the ones that sent requests in this range;
     the overview already counts them per Key. */
  const { range } = useUsageRange();
  const keysInRange = useOverviewQuery(
    'self',
    { preset: 'custom', start: range.start, end: range.end },
    moreOpen && !logs.isAdminUser,
  );
  const keyOptions = useMemo(() => {
    const names = (keysInRange.data?.keys ?? [])
      .filter((key) => key.request_count > 0)
      .map((key) => key.name);
    if (applied.token_name && !names.includes(applied.token_name)) {
      names.unshift(applied.token_name);
    }
    return names;
  }, [applied.token_name, keysInRange.data?.keys]);
  const allKeys = '__all';
  const pickKey = (value: string) => {
    form.setValue('token_name', value === allKeys ? '' : value);
    if (narrow) void submit();
  };

  const keyField = logs.isAdminUser ? (
    <div className='logv2-filter-pop__field'>
      <label className='logv2-filter-pop__label' htmlFor='log-token-name'>
        {t('page.console.log.column.key')}
      </label>
      <Input
        id='log-token-name'
        placeholder={t('legacy.i18n.all.778fc8f994')}
        {...sheetText('token_name')}
      />
    </div>
  ) : (
    <div className='logv2-filter-pop__field'>
      <span className='logv2-filter-pop__label'>Key</span>
      {narrow ? (
        <div className='logv2-sheet__options' role='radiogroup'>
          {['', ...keyOptions].map((name) => (
            <button
              aria-checked={(values.token_name ?? '') === name}
              data-owns-chrome
              className='logv2-sheet__option'
              key={name || allKeys}
              onClick={() => pickKey(name || allKeys)}
              role='radio'
              type='button'
            >
              {name || t('page.console.log.filter.allKeys')}
            </button>
          ))}
        </div>
      ) : (
        <Select
          value={values.token_name || allKeys}
          onValueChange={(value) => pickKey(String(value))}
        >
          <SelectItem value={allKeys}>
            {t('page.console.log.filter.allKeys')}
          </SelectItem>
          {keyOptions.map((name) => (
            <SelectItem key={name} value={name}>
              {name}
            </SelectItem>
          ))}
        </Select>
      )}
    </div>
  );

  const statusField = (
    <div className='logv2-filter-pop__field'>
      <span className='logv2-filter-pop__label'>
        {t('page.console.log.column.status')}
      </span>
      {narrow ? (
        <div className='logv2-sheet__chips' role='radiogroup'>
          {statusOptions.map(([value, label]) => (
            <button
              aria-checked={(values.logType || '0') === value}
              data-owns-chrome
              className='logv2-sheet__chip'
              key={value}
              onClick={() => pickStatus(value)}
              role='radio'
              type='button'
            >
              {label}
            </button>
          ))}
        </div>
      ) : (
        <span
          className='logv2-seg'
          role='group'
          aria-label={t('page.console.log.column.status')}
        >
          {statusOptions.map(([value, label]) => (
            <button
              data-owns-chrome
              type='button'
              key={value}
              aria-pressed={(values.logType || '0') === value}
              className='logv2-seg__button'
              data-active={
                (values.logType || '0') === value ? 'true' : undefined
              }
              onClick={() => pickStatus(value)}
            >
              {label}
            </button>
          ))}
        </span>
      )}
    </div>
  );

  const auditSplitHint = hasPlatformScope ? (
    <div className='logv2-filter-pop__hint'>
      <span>{t('page.console.log.filter.auditSplitHint')}</span>
      <Link
        className='logv2-filter-pop__hint-link'
        to='/console/audit'
        onClick={() => setMoreOpen(false)}
      >
        {t('nav.auditLogs')} →
      </Link>
    </div>
  ) : null;

  const adminFields = (
    <>
      {logs.isAdminUser ? (
        <div className='logv2-filter-pop__field'>
          <label className='logv2-filter-pop__label' htmlFor='log-username'>
            {t('page.console.log.column.user')}
          </label>
          <Input
            id='log-username'
            placeholder={t('legacy.i18n.all.778fc8f994')}
            {...sheetText('username')}
          />
        </div>
      ) : null}
      <div className='logv2-filter-pop__field'>
        <label className='logv2-filter-pop__label' htmlFor='log-model-name'>
          {t('page.console.log.filter.model')}
        </label>
        <Input
          id='log-model-name'
          placeholder={t('legacy.i18n.all.778fc8f994')}
          {...sheetText('model_name')}
        />
      </div>
    </>
  );
  const channelField = logs.isAdminUser ? (
    <div className='logv2-filter-pop__field'>
      <label className='logv2-filter-pop__label' htmlFor='log-channel'>
        {t('page.console.log.filter.sourceId')}
      </label>
      <Input
        id='log-channel'
        placeholder={t('legacy.i18n.all.778fc8f994')}
        {...sheetText('channel')}
      />
    </div>
  ) : null;
  const scopeField = scope ? (
    <div className='logv2-filter-pop__field'>
      <span className='logv2-filter-pop__label'>
        {t('page.console.log.scope.label', { defaultValue: '范围' })}
      </span>
      {scope}
    </div>
  ) : null;

  /* 请求记录 / 用户消费 sits under 范围: both say what the table is about
     before any condition narrows it. */
  const viewField = viewSwitcher ? (
    <div className='logv2-filter-pop__field'>
      <span className='logv2-filter-pop__label'>
        {t('page.console.log.view.label', { defaultValue: '视图' })}
      </span>
      {viewSwitcher}
    </div>
  ) : null;
  const viewRule =
    scopeField || viewField ? <hr className='logv2-filter-pop__rule' /> : null;

  const laneSwitch = (
    <span
      className='logv2-seg'
      role='group'
      aria-label={t('page.console.log.lane.label')}
    >
      {laneOptions.map((option) => (
        <button
          data-owns-chrome
          type='button'
          key={option.value || 'all'}
          aria-pressed={values.group === option.value}
          className='logv2-seg__button'
          data-active={values.group === option.value ? 'true' : undefined}
          onClick={() => pickLane(option.value)}
        >
          {option.label}
        </button>
      ))}
    </span>
  );

  const laneField = (
    <div className='logv2-filter-pop__field'>
      <span className='logv2-filter-pop__label'>
        {t('page.console.log.lane.label')}
      </span>
      {laneSwitch}
    </div>
  );

  const moreButton = (
    <Button
      className='usage-filter-button'
      type='button'
      size='sm'
      variant='secondary'
      onClick={narrow ? () => setMoreOpen(true) : undefined}
    >
      <ListFilter aria-hidden='true' size={14} />
      {t('page.console.log.filter.more', { defaultValue: '筛选' })}
      {moreCount > 0 ? (
        <span className='logv2-filter-count'>{moreCount}</span>
      ) : null}
    </Button>
  );

  const filterControl = narrow ? (
    moreButton
  ) : (
    <Popover
      open={moreOpen}
      onOpenChange={(open) => {
        setMoreOpen(open);
        // Changes made in the popover apply when it closes.
        if (!open && popoverDirty()) void submit();
      }}
    >
      <PopoverTrigger>{moreButton}</PopoverTrigger>
      <PopoverContent align='end' className='logv2-filter-pop'>
        {scopeField}
        {viewField}
        {viewRule}
        {laneField}
        {statusField}
        {adminFields}
        {keyField}
        {channelField}
        <div className='logv2-filter-pop__foot'>
          <Button type='button' size='sm' variant='ghost' onClick={clearAll}>
            {t('page.console.log.filter.clearAll', {
              defaultValue: '清除全部',
            })}
          </Button>
          <Button
            type='button'
            size='sm'
            variant='primary'
            onClick={() => {
              setMoreOpen(false);
              if (popoverDirty()) void submit();
            }}
          >
            {t('page.console.log.filter.apply', { defaultValue: '应用' })}
          </Button>
        </div>
        {auditSplitHint}
      </PopoverContent>
    </Popover>
  );

  return (
    <form
      className='logv2-filters'
      onKeyDownCapture={submitFilterFormFromSelect}
      onSubmit={submit}
    >
      {headSlot ? createPortal(filterControl, headSlot) : filterControl}
      {chips.length || scopeChip ? (
        <div className='logv2-filter-chips'>
          {scopeChip}
          {chips.map((chip) => (
            <span className='logv2-filter-chip' key={chip.key}>
              {chip.label}
              <button
                type='button'
                aria-label={t('page.console.log.filter.removeChip', {
                  defaultValue: '移除 {{label}}',
                  label: chip.label,
                })}
                onClick={chip.clear}
              >
                <X aria-hidden='true' size={12} />
              </button>
            </span>
          ))}
          {moreCount > 0 ? (
            <button
              type='button'
              className='logv2-filter-clear'
              onClick={clearAll}
            >
              {t('page.console.log.filter.clearAll', {
                defaultValue: '清除全部',
              })}
            </button>
          ) : null}
        </div>
      ) : null}
      {narrow ? (
        <Modal
          body={
            <div className='logv2-sheet'>
              <section className='logv2-sheet__section'>
                <h3 className='logv2-filter-pop__label'>
                  {t('page.console.usage.range.title')}
                </h3>
                <UsageRangeSeg calendar={false} />
                <UsageRangeCalendarRow />
              </section>
              <section className='logv2-sheet__section'>
                <h3 className='logv2-filter-pop__label'>
                  {t('page.console.log.lane.label')}
                </h3>
                {laneSwitch}
              </section>
              {scopeField}
              {viewField}
              {statusField}
              {adminFields}
              {keyField}
              {channelField}
              {auditSplitHint}
            </div>
          }
          closeLabel={t('common.close')}
          footer={
            <>
              <Button type='button' variant='ghost' onClick={clearAll}>
                {t('page.console.log.filter.resetAll')}
              </Button>
              <Button
                type='button'
                variant='primary'
                onClick={() => setMoreOpen(false)}
              >
                {t('page.console.log.filter.showCount', {
                  count: logs.total,
                })}
              </Button>
            </>
          }
          onOpenChange={setMoreOpen}
          open={moreOpen}
          sheet
          title={t('page.console.log.filter.more', { defaultValue: '筛选' })}
        />
      ) : null}
    </form>
  );
}

/** A request on a phone: model and cost, Key and time with the tokens, then
 *  the speed (or why nothing was charged) beside 展开详情, which opens the
 *  detail as a sheet. */
export function PhoneLogCard({
  ctx,
  record,
}: {
  ctx: LogCellContext;
  record: LogRecord;
}) {
  const { onOpen, t } = ctx;
  const type = Number(record.type);
  const prompt = renderLogCell(LOG_COLUMN_KEYS.PROMPT, record, ctx);
  const completion = renderLogCell(LOG_COLUMN_KEYS.COMPLETION, record, ctx);
  const tokens =
    prompt === EMPTY_CELL && completion === EMPTY_CELL ? (
      EMPTY_CELL
    ) : (
      <>
        {prompt} → {completion}
      </>
    );
  const firstMs = firstTokenMsOf(record.otherParsed);
  const speed = outputSpeed(record);
  const reason = typeof record.reason === 'string' ? record.reason : '';
  const foot = isPendingMediaLog(record)
    ? renderLogCell(LOG_COLUMN_KEYS.SPEED, record, ctx)
    : type === 5
      ? [
          t('page.console.log.phone.notCharged', { defaultValue: '未扣费' }),
          reason ? <ReasonChip code={reason} compact key='r' /> : null,
        ]
      : [
          record.is_stream && firstMs > 0
            ? `TTFT ${formatSeconds(firstMs / 1000)}`
            : latencyLabel(record),
          speed > 0 ? `${speed.toLocaleString()} tok/s` : '',
        ]
          .filter(Boolean)
          .join(' · ');
  const time = String(record.timestamp2string ?? '').slice(11, 16);
  return (
    <button
      className='logv2-pcard'
      data-owns-chrome
      onClick={() => onOpen(record)}
      type='button'
    >
      <span className='logv2-pcard__line'>
        {renderLogCell(LOG_COLUMN_KEYS.MODEL, record, ctx)}
        <b className='logv2-pcard__cost'>
          {renderLogCell(LOG_COLUMN_KEYS.COST, record, ctx)}
        </b>
      </span>
      <span className='logv2-pcard__line logv2-pcard__sub'>
        <span className='logv2-pcard__ellipsis'>
          {[record.token_name, time].filter(Boolean).join(' · ')}
        </span>
        <span>{tokens}</span>
      </span>
      <span className='logv2-pcard__line logv2-pcard__foot'>
        <span className='logv2-pcard__ellipsis'>{foot}</span>
        <b>
          {t('page.console.log.phone.open', { defaultValue: '展开详情 ›' })}
        </b>
      </span>
    </button>
  );
}
