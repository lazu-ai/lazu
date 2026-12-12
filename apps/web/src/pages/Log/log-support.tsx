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
import { formatTaskCost } from '../Tasks/format';
import { UsageRangeCalendarRow, UsageRangeSeg } from '../Usage/UsageRangeSeg';
import './log-table.css';
import type { UsageLogFilters } from '../../hooks/usage-logs/useUsageLogsQuery';
import type { ConsoleTask } from '../Tasks/task-parts';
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
  LOG_COLUMN_KEYS.COST,
  LOG_COLUMN_KEYS.USAGE,
  LOG_COLUMN_KEYS.DURATION,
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

const formatSeconds = (seconds: number) =>
  `${seconds >= 100 ? Math.round(seconds) : seconds.toFixed(1)}s`;

/** "45 秒", "1 分 12 秒": how long a job has been running. */
const waitedText = (seconds: number, t: TFunction) => {
  const s = Math.max(0, Math.round(seconds));
  return s < 60
    ? t('page.console.tasks.spec.seconds', { n: s })
    : t('page.console.tasks.list.minSec', { m: Math.floor(s / 60), s: s % 60 });
};

/** "82ms" under a tenth of a second, "10.3s" from there on. */
const formatDuration = (seconds: number) =>
  seconds < 0.1
    ? `${Math.max(0, Math.round(seconds * 1000))}ms`
    : formatSeconds(seconds);

const compactTokenFormat = new Intl.NumberFormat('en', {
  maximumFractionDigits: 1,
  notation: 'compact',
});

/** 18400 → "18.4K". Latin K/M on purpose: 万 would change the column width. */
const shortTokens = (value: unknown) =>
  compactTokenFormat.format(Number(value) || 0);

/** Output tokens per second, and whether it was taken over the whole
 *  duration. A streamed answer counts the visible tokens (output less
 *  reasoning, which the model produces before the first token) over the time
 *  after the first token. When that window is under a second, or there is no
 *  first token or no visible output, the figure would measure the last burst
 *  rather than the model, so it falls back to all output over the whole
 *  duration, which needs at least one second. A non-streamed answer always
 *  takes the whole duration. 0 when there is no measured time or output. */
const outputSpeedOf = (
  record: LogRecord,
): { overTotal: boolean; speed: number } => {
  const none = { overTotal: false, speed: 0 };
  if (Number(record.type) !== 2 || isMediaLog(record)) return none;
  const duration = recordedSeconds(record) ?? 0;
  const output = Number(record.completion_tokens) || 0;
  if (output <= 0 || duration <= 0) return none;
  const round = (raw: number) =>
    raw >= 1 ? Math.round(raw) : Math.max(0.1, Math.round(raw * 10) / 10);
  if (record.is_stream) {
    const first = firstTokenMsOf(record.otherParsed) / 1000;
    const visible =
      output - (Number(record.otherParsed?.reasoning_tokens) || 0);
    const window = duration - first;
    if (first > 0 && window >= 1 && visible > 0) {
      return { overTotal: false, speed: round(visible / window) };
    }
  }
  if (duration < 1) return none;
  return { overTotal: true, speed: round(output / duration) };
};

export const outputSpeed = (record: LogRecord) => outputSpeedOf(record).speed;

const retryCount = (record: LogRecord) => {
  const useChannel = record.otherParsed?.admin_info?.use_channel;
  return Array.isArray(useChannel) ? Math.max(0, useChannel.length - 1) : 0;
};

/** The channels a request went through, in order. Operator data: customer
 *  views do not carry it, so they cannot say how often it was retried. */
const channelTrail = (record: LogRecord): string[] | null => {
  const useChannel = record.otherParsed?.admin_info?.use_channel;
  return Array.isArray(useChannel) ? useChannel.map(String) : null;
};

/** A video or image request: by its job, or by its endpoint. */
const isMediaLog = (record: LogRecord | null) => {
  const other = record?.otherParsed;
  return (
    Boolean(other?.media_job_id) ||
    /\/(videos|images)(\/|$)/.test(String(other?.request_path || ''))
  );
};

/** A failed request refused before it reached any upstream. */
const failedBeforeUpstream = (record: LogRecord) => {
  if (Number(record.type) !== 5) return false;
  const other = record.otherParsed;
  return !(
    other?.any_provider_attempted === true ||
    Number(other?.channel_id) > 0 ||
    (Array.isArray(other?.admin_info?.use_channel) &&
      other.admin_info.use_channel.length > 0)
  );
};

const failureCode = (record: LogRecord) =>
  String(
    record.otherParsed?.error_code || record.otherParsed?.error_type || '',
  );

/** A failure in a few words: "Key 预算用完". */
const failureLabel = (record: LogRecord, t: TFunction) => {
  const code = failureCode(record);
  const label = code
    ? String(t(`page.console.log.fail.${code}`, { defaultValue: '' }))
    : '';
  return label || t('page.console.log.status.failed');
};

/** Input tokens the gateway counted itself because the upstream returned no
 *  usage; shown as an estimate on a failed row. */
const estimatedInput = (record: LogRecord) =>
  Number(record.type) === 5 && errorUsageUnknown(record)
    ? Number(record.prompt_tokens) || 0
    : 0;

type LogLane = 'stable' | 'agent' | 'fallback';

/** The lane a request ran on. The log's `group` is the lane slug; anything
 *  else (an old user-tier group, a top-up row) is not a lane and gets no tag. */
const logLane = (record: LogRecord | null): LogLane | null => {
  if (!record || ![2, 5].includes(Number(record.type))) return null;
  // A request refused before routing never reached a lane; its group is only
  // the default and would claim a lane it did not use.
  if (failedBeforeUpstream(record)) return null;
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

/** 用量: "104.8K → 412"; input alone when nothing came back (embeddings);
 *  "≈152K" when the gateway estimated it; the billed quantity for media. */
function LogUsage({ record, t }: { record: LogRecord; t: TFunction }) {
  const type = Number(record.type);
  if (![0, 2, 5].includes(type) || isPendingMediaLog(record)) return null;
  const estimate = estimatedInput(record);
  if (estimate > 0) {
    return <span className='logv2-soft'>≈{shortTokens(estimate)}</span>;
  }
  if (errorUsageUnknown(record)) return null;
  if (isMediaLog(record) && record.otherParsed?.media_job_id) {
    const quantity = buildLedgerRows(record, t)[0]?.quantity;
    return quantity ? <span className='logv2-cjk'>{quantity}</span> : null;
  }
  const input = Number(record.prompt_tokens) || 0;
  const output = Number(record.completion_tokens) || 0;
  if (!input && !output) return null;
  return output > 0 ? (
    <>
      {shortTokens(input)} → {shortTokens(output)}
    </>
  ) : (
    <>{shortTokens(input)}</>
  );
}

/** 用时: the total, then the output speed when there is one; a job still
 *  running shows how long it has waited. */
function LogDuration({ record, t }: { record: LogRecord; t: TFunction }) {
  if (isPendingMediaLog(record)) {
    const waited = Math.max(
      0,
      Math.floor(Date.now() / 1000) - Number(record.created_at || 0),
    );
    return (
      <span className='logv2-soft logv2-cjk'>
        {t('page.console.log.pendingFor', { time: waitedText(waited, t) })}
      </span>
    );
  }
  if (![2, 5].includes(Number(record.type))) return null;
  const duration = recordedSeconds(record);
  if (duration === null) return null;
  if (isMediaLog(record) && duration >= 60) {
    return <span className='logv2-cjk'>{waitedText(duration, t)}</span>;
  }
  const speed = outputSpeed(record);
  return (
    <>
      {formatDuration(duration)}
      {speed > 0 ? (
        <span className='logv2-soft'>
          {'\u00a0·\u00a0'}
          {speed.toLocaleString()} tok/s
        </span>
      ) : null}
    </>
  );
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
          <span className='logv2-modelcell__note logv2-modelcell__note--bad'>
            {' · '}
            {[
              Number(record.otherParsed?.status_code) || '',
              failureLabel(record, t),
            ]
              .filter(Boolean)
              .join(' ')}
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
    if (isPendingMediaLog(record) && !record.channel_name) return null;
    if (failedBeforeUpstream(record)) {
      return (
        <span className='logv2-soft'>
          {t('page.console.log.notSent', { defaultValue: '未发出' })}
        </span>
      );
    }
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
  if (columnId === LOG_COLUMN_KEYS.USAGE) {
    return <LogUsage record={record} t={t} />;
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
      return <span className='logv2-soft'>$0</span>;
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
  if (columnId === LOG_COLUMN_KEYS.DURATION) {
    return <LogDuration record={record} t={t} />;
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
          : null}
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
  span,
  sub,
  text = false,
  tone,
  value,
}: {
  label: ReactNode;
  /** Columns the card takes; a sentence needs two. */
  span?: number;
  sub?: ReactNode;
  /** Words, not a figure: set in the text face. */
  text?: boolean;
  tone?: 'bad' | 'muted';
  value: ReactNode;
}) {
  return (
    <div
      className='logv2-d__mini'
      style={span ? { gridColumn: `span ${span}` } : undefined}
    >
      <span className='logv2-d__label'>{label}</span>
      <b
        className='logv2-d__value'
        data-text={text || undefined}
        data-tone={tone}
      >
        {value}
      </b>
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
  const { overTotal, speed } = outputSpeedOf(record);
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
  const isMedia = isMediaLog(record);
  const pending = isPendingMediaLog(record);
  const decisionMeta = isUnknownRecord(other.decision) ? other.decision : null;
  const generationId = String(decisionMeta?.generation_request_id || '');
  const parentId = String(other.parent_request_id || '');
  const statusCode = Number(other.status_code) || 0;
  const reason = typeof record.reason === 'string' ? record.reason : '';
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
  const M = 'page.console.log.media';
  const D = 'page.console.log.d';
  const taskFailed = task?.status === 'failed';
  const taskDone = task?.status === 'succeeded';
  const trail = channelTrail(record);
  const notSent = failedBeforeUpstream(record);
  const estimate = estimatedInput(record);
  const inputTokens = Number(record.prompt_tokens) || 0;
  const outputTokens = Number(record.completion_tokens) || 0;
  const finishReason = String(other.finish_reason || '');
  const taskLink = mediaJobId
    ? `/console/tasks?${createSearchParams({
        q: mediaJobId,
        start_timestamp: String(
          Math.max(0, Number(record.created_at || 0) - 3600),
        ),
        end_timestamp: String(Math.floor(Date.now() / 1000) + 60),
        task: mediaJobId,
      })}`
    : '';

  /* The top row: one card per figure the request has, spread over the
     width. A card with nothing to say is left out, never shown as "—". */
  const durationMini =
    duration !== null && duration > 0 ? (
      <DetailMini
        label={t(`${D}.duration`, { defaultValue: '用时' })}
        text={isMedia && duration >= 60}
        value={
          isMedia && duration >= 60
            ? waitedText(duration, t)
            : formatDuration(duration)
        }
      />
    ) : null;
  const chargeMini = (
    <DetailMini
      label={t('page.console.log.m3.charged')}
      sub={chargeSub}
      value={chargeLabel}
    />
  );
  const tokensMini =
    usageKnown && (inputTokens > 0 || outputTokens > 0) ? (
      <DetailMini
        label='Token'
        sub={
          outputTokens > 0
            ? cacheTokens > 0
              ? t(`${D}.cacheRead`, {
                  defaultValue: '缓存读取 {{tokens}}',
                  tokens: shortTokens(cacheTokens),
                })
              : undefined
            : t('page.console.log.column.input', { defaultValue: '输入' })
        }
        value={
          outputTokens > 0
            ? `${shortTokens(inputTokens)} → ${shortTokens(outputTokens)}`
            : shortTokens(inputTokens)
        }
      />
    ) : null;
  const retryMini = trail ? (
    <DetailMini
      label={t('page.console.log.column.retry')}
      text={retries > 0}
      sub={
        retries > 0 && !isFailed
          ? t(`${D}.succeededOn`, {
              defaultValue: '第 {{n}} 次成功',
              n: retries + 1,
            })
          : undefined
      }
      value={
        retries > 0
          ? t(`${D}.times`, { count: retries, defaultValue: '{{count}} 次' })
          : '0'
      }
    />
  ) : null;

  let minis: ReactNode;
  if (isFailed) {
    minis = (
      <>
        <DetailMini
          label={t(`${D}.taskStatus`, { defaultValue: '状态' })}
          tone='bad'
          value={statusCode || t('page.console.log.status.failed')}
        />
        <DetailMini
          label={t('page.console.log.column.reason')}
          span={2}
          text
          value={
            <FailReason
              notSent={notSent}
              reason={reason}
              record={record}
              t={t}
            />
          }
        />
        {durationMini}
        {chargeMini}
        {estimate > 0 ? (
          <DetailMini
            label={t('page.console.log.column.input', { defaultValue: '输入' })}
            sub={t(`${D}.estimated`, { defaultValue: '本地估算' })}
            value={`≈${shortTokens(estimate)}`}
          />
        ) : null}
        {retries > 0 ? retryMini : null}
      </>
    );
  } else if (isMedia && (mediaJobId || pending)) {
    const waited = Math.max(
      0,
      Math.floor(Date.now() / 1000) - Number(record.created_at || 0),
    );
    const isImage = task?.kind === 'image' || other.kind === 'image';
    const taskSpec = task?.spec;
    const spec = [
      taskSpec?.seconds
        ? t('page.console.tasks.spec.seconds', { n: taskSpec.seconds })
        : '',
      taskSpec?.resolution || '',
    ]
      .filter(Boolean)
      .join(' · ');
    const specSub = [
      taskSpec?.aspect_ratio && /^\d+:\d+$/.test(taskSpec.aspect_ratio)
        ? taskSpec.aspect_ratio
        : '',
      taskSpec?.audio ? t('page.console.tasks.spec.audio') : '',
    ]
      .filter(Boolean)
      .join(' · ');
    minis = (
      <>
        <DetailMini
          label={t(`${D}.taskStatus`, { defaultValue: '状态' })}
          sub={
            taskFailed
              ? task?.error?.code === 'content_policy_violation'
                ? t(`${M}.policy`, { defaultValue: '上游审核拦截' })
                : undefined
              : pending
                ? t('page.console.log.pendingFor', {
                    time: waitedText(waited, t),
                  })
                : undefined
          }
          text
          tone={taskFailed ? 'bad' : pending ? 'muted' : undefined}
          value={
            taskFailed
              ? t('page.console.log.status.failed')
              : pending || (task && !taskDone)
                ? t('page.console.log.status.pending')
                : t(`${M}.done`, { defaultValue: '完成' })
          }
        />
        {pending ? (
          <DetailMini
            label={t(`${M}.held`, { defaultValue: '预扣' })}
            sub={
              rows[0]?.quantity && rows[0]?.unit
                ? `${rows[0].quantity} × ${rows[0].unit}`
                : undefined
            }
            value={formatCost(Number(other.hold_microusd) || 0)}
          />
        ) : (
          <DetailMini
            label={t('page.console.log.m3.charged')}
            sub={
              task?.refund_microusd && task.hold_microusd
                ? t(`${M}.heldRefunded`, {
                    amount: formatTaskCost(task.hold_microusd),
                  })
                : rows[0]?.quantity && rows[0]?.unit
                  ? `${rows[0].quantity} × ${rows[0].unit}`
                  : undefined
            }
            value={chargeLabel}
          />
        )}
        {isImage && task?.spec?.images ? (
          <DetailMini
            label={t(`${M}.output`)}
            text
            value={t('page.console.tasks.spec.images', {
              n: task.spec.images,
            })}
          />
        ) : spec ? (
          <DetailMini
            label={t(`${M}.spec`)}
            sub={specSub || undefined}
            text
            value={spec}
          />
        ) : null}
        {task?.completed_at ? (
          <DetailMini
            label={
              taskFailed
                ? t(`${D}.duration`, { defaultValue: '用时' })
                : t(`${M}.genTime`)
            }
            text
            value={waitedText(
              task.completed_at -
                (taskFailed
                  ? task.created_at
                  : task.started_at || task.created_at),
              t,
            )}
          />
        ) : null}
      </>
    );
  } else {
    minis = (
      <>
        {isMedia ? (
          <DetailMini
            label={t(`${D}.taskStatus`, { defaultValue: '状态' })}
            text
            value={t(`${M}.done`, { defaultValue: '完成' })}
          />
        ) : null}
        {durationMini}
        {hasFirstToken && !isMedia ? (
          <DetailMini
            label={t(`${D}.ttft`, { defaultValue: '首字' })}
            value={formatSeconds(firstTokenMs / 1000)}
          />
        ) : null}
        {speed > 0 ? (
          <DetailMini
            label={t(`${D}.speed`, { defaultValue: '输出速度' })}
            sub={
              overTotal
                ? t(`${D}.overTotal`, { defaultValue: '按总用时' })
                : undefined
            }
            value={`${speed.toLocaleString()} tok/s`}
          />
        ) : null}
        {chargeMini}
        {tokensMini}
        {retryMini}
      </>
    );
  }

  /* 上游响应: the first token and the generation on one track; a request
     that did not stream is one span. A retried request lists its attempts
     instead: the timing of each attempt is not recorded. */
  const total = duration ?? 0;
  const firstSeconds = streamed ? firstTokenMs / 1000 : 0;
  const attempts =
    isAdminUser && trail && trail.length > 1 ? (
      <section className='logv2-d__col'>
        <h4 className='logv2-d__h'>
          {t(`${D}.attempts`, { defaultValue: '尝试' })}
        </h4>
        <AttemptList failed={isFailed} trail={trail} t={t} />
        {total > 0 ? (
          <span className='logv2-d__total'>
            {t(`${D}.total`, {
              defaultValue: '合计 {{time}}',
              time: formatDuration(total),
            })}
          </span>
        ) : null}
      </section>
    ) : null;
  const timing =
    attempts ??
    (isConsume && total > 0 && !isMedia ? (
      <section className='logv2-d__col'>
        <h4 className='logv2-d__h'>
          {t(`${D}.upstream`, { defaultValue: '上游响应' })}
        </h4>
        <div className='logv2-d__timings'>
          {streamed ? (
            <TimingRow
              label={t(`${D}.ttft`, { defaultValue: '首字' })}
              left={0}
              tone='ink'
              value={formatDuration(firstSeconds)}
              width={firstSeconds / total}
            />
          ) : null}
          <TimingRow
            label={t(`${D}.generate`, { defaultValue: '生成' })}
            left={firstSeconds / total}
            tone={streamed ? 'soft' : 'ink'}
            value={formatDuration(total - firstSeconds)}
            width={(total - firstSeconds) / total}
          />
          {total >= 0.1 ? (
            <span className='logv2-d__total'>
              {t(`${D}.total`, {
                defaultValue: '合计 {{time}}',
                time: formatDuration(total),
              })}
            </span>
          ) : null}
        </div>
      </section>
    ) : null);

  const keyFact = (
    <span className='logv2-d__fact'>
      <span className='logv2-d__k'>Key</span>
      <span className='logv2-mono'>{String(record.token_name || none)}</span>
    </span>
  );
  const channelFact =
    isAdminUser && record.channel_name && !notSent ? (
      <span className='logv2-d__fact'>
        <span className='logv2-d__k'>
          {t('page.console.log.column.channel')}
        </span>
        {String(record.channel_name)}
      </span>
    ) : null;
  const endpointFact = path ? (
    <span className='logv2-d__fact'>
      <span className='logv2-d__k'>Endpoint</span>
      <span className='logv2-mono'>POST {path}</span>
    </span>
  ) : null;
  const requestIdFact = requestId ? (
    <span className='logv2-d__fact'>
      <span className='logv2-d__k'>Request ID</span>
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
    </span>
  ) : null;

  /* Media and failures: a summary line of facts and, where there is one,
     the place to go next. Text requests keep the three columns. */
  const compact = isFailed || (isMedia && Boolean(mediaJobId || pending));
  const action =
    isMedia && taskLink ? (
      <Link
        className='logv2-d__go'
        onClick={(event) => event.stopPropagation()}
        to={taskLink}
      >
        {t(`${M}.viewTask`, { defaultValue: '在生成任务里查看 ↗' })}
      </Link>
    ) : isFailed && failureCode(record) === 'key_budget_exceeded' ? (
      <Link
        className='logv2-d__go'
        onClick={(event) => event.stopPropagation()}
        to='/console/token'
      >
        {t(`${D}.adjustKeyBudget`, { defaultValue: '调整 Key 预算' })}
      </Link>
    ) : null;
  const upstreamText =
    isFailed && !notSent && record.content ? String(record.content) : '';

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

      {!isTokenLog && record.content ? (
        <p className='logv2-m3__content'>{String(record.content)}</p>
      ) : null}

      {isTokenLog ? <div className='logv2-d__minis'>{minis}</div> : null}

      {upstreamText ? <pre className='logv2-d__err'>{upstreamText}</pre> : null}

      {compact && isAdminUser && isFailed && trail && trail.length > 1 ? (
        <div className='logv2-d__attempts'>
          <AttemptList failed trail={trail} t={t} />
        </div>
      ) : null}

      {compact ? (
        <div className='logv2-d__foot'>
          {keyFact}
          {isFailed ? requestIdFact : null}
          {isFailed || !mediaJobId ? endpointFact : null}
          {channelFact}
          {mediaJobId ? (
            <span className='logv2-d__fact'>
              <span className='logv2-d__k'>Task ID</span>
              <span className='logv2-mono'>{mediaJobId}</span>
            </span>
          ) : null}
          {action}
        </div>
      ) : isTokenLog || requestId ? (
        <div className='logv2-d__cols'>
          <section className='logv2-d__col'>
            <h4 className='logv2-d__h'>
              {t(`${D}.model`, { defaultValue: '模型' })}
            </h4>
            <div className='logv2-d__facts'>
              <DetailFact label={t(`${D}.model`, { defaultValue: '模型' })}>
                <span className='logv2-mono'>
                  {String(record.model_name || none)}
                </span>
              </DetailFact>
              {isAdminUser && upstream ? (
                <DetailFact label={t('page.console.log.m3.upstream')}>
                  <span className='logv2-mono'>{upstream}</span>
                </DetailFact>
              ) : null}
              {lane ? (
                <DetailFact label={t('page.console.log.lane.label')}>
                  {t(`page.console.log.lane.${lane}`)}
                </DetailFact>
              ) : null}
              {finishReason ? (
                <DetailFact
                  label={t(`${D}.finishReason`, { defaultValue: '结束原因' })}
                >
                  <span className='logv2-mono'>{finishReason}</span>
                </DetailFact>
              ) : null}
              {reasoning ? (
                <DetailFact label='Reasoning effort'>
                  <span className='logv2-mono'>{reasoning}</span>
                </DetailFact>
              ) : null}
              {tier ? (
                <>
                  <span className='logv2-d__tier-sep' aria-hidden='true' />
                  <DetailFact
                    label={t(`${D}.billingTier`, { defaultValue: '计费分段' })}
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
                      label={t(`${D}.appliedRates`, {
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
              {t(`${D}.request`, { defaultValue: '请求' })}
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
                <DetailFact label={t(`${D}.stream`, { defaultValue: '流式' })}>
                  {isStream
                    ? t(`${D}.yes`, { defaultValue: '是' })
                    : t(`${D}.no`, { defaultValue: '否' })}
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

/** Each channel the request went through, in order, and how it ended. */
function AttemptList({
  failed,
  trail,
  t,
}: {
  failed: boolean;
  trail: string[];
  t: TFunction;
}) {
  const D = 'page.console.log.d';
  return (
    <ol className='logv2-d__attemptlist'>
      {trail.map((channel, index) => {
        const ok = !failed && index === trail.length - 1;
        return (
          <li key={`${channel}-${index}`}>
            <span className='logv2-d__k'>
              {t(`${D}.attemptN`, {
                defaultValue: '第 {{n}} 次',
                n: index + 1,
              })}
            </span>
            <span>
              {t(`${D}.channelN`, { defaultValue: '渠道 {{id}}', id: channel })}
            </span>
            <span data-tone={ok ? undefined : 'bad'}>
              {ok
                ? t('page.console.log.status.ok')
                : t('page.console.log.status.failed')}
            </span>
          </li>
        );
      })}
    </ol>
  );
}

/** Why a request failed, in a sentence: the project rule that refused it,
 *  or the gateway's reason, and whether it ever left the gateway. */
function FailReason({
  notSent,
  reason,
  record,
  t,
}: {
  notSent: boolean;
  reason: string;
  record: LogRecord;
  t: TFunction;
}) {
  return (
    <>
      {reason && isProjectRejection(reason) ? (
        <ProjectRejectionLabel reason={reason} />
      ) : (
        failureLabel(record, t)
      )}
      {notSent
        ? t('page.console.log.d.notSentSuffix', {
            defaultValue: '，请求未发出',
          })
        : ''}
    </>
  );
}

function ProjectRejectionLabel({ reason }: { reason: string }) {
  // The rejection copy lives in the lazily loaded `projects` bundle.
  const { t: tProjects } = useTranslation(['projects', 'translation'], {
    nsMode: 'fallback',
  });
  return <>{tProjects(rejectionLabelKey(reason))}</>;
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
  const tokens = <LogUsage record={record} t={t} />;
  const reason = typeof record.reason === 'string' ? record.reason : '';
  const foot =
    type === 5 ? (
      [
        t('page.console.log.phone.notCharged', { defaultValue: '未扣费' }),
        reason ? <ReasonChip code={reason} compact key='r' /> : null,
      ]
    ) : (
      <LogDuration record={record} t={t} />
    );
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
