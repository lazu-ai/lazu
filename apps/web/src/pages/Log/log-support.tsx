import { useQuery } from '@tanstack/react-query';
import { Copy } from 'lucide-react';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useSearchParams } from 'react-router-dom';
import { DispatchDetails } from './DispatchDetails';
import { SessionLogCell, SessionReceiptBlock } from './sessions/SessionReceipt';
import { agentName } from '../../components/ui/agent-badge';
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
import { getUsageProjectScope } from '../../hooks/usage-logs/usageProjectScope';
import {
  LOG_COLUMN_KEYS,
  useUsageLogsQuery,
} from '../../hooks/usage-logs/useUsageLogsQuery';
import { LazuApiError, readApiError, unwrap } from '../../lib/api-error';
import { canonicalLane } from '../../lib/lane';
import { queryKeys } from '../../lib/query-keys';
import { formatTierThreshold } from '../Routes/catalog';
import { formatTaskCost } from '../Tasks/format';
import './log-table.css';
import type { ConsoleTask } from '../Tasks/task-parts';
import type { TFunction } from 'i18next';
import type { MouseEvent, ReactNode } from 'react';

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
  /** The same usage at the vendor's list price, recorded at billing time;
   *  newer receipts also carry each line at the list price. */
  official?: { line_items?: BillingLineItem[]; total_microusd?: number };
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
  LOG_COLUMN_KEYS.CACHE,
  LOG_COLUMN_KEYS.COST,
  LOG_COLUMN_KEYS.USAGE,
  LOG_COLUMN_KEYS.DURATION,
  LOG_COLUMN_KEYS.RETRY,
  LOG_COLUMN_KEYS.SPEED,
  LOG_COLUMN_KEYS.TTFT,
]);

/** A row's time: the clock alone today, the date and minute before. */
const rowTime = (value: unknown) => {
  const text = String(value ?? '');
  const day = text.slice(0, 10);
  const now = new Date();
  const today = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}-${String(now.getDate()).padStart(2, '0')}`;
  return day === today ? text.slice(11, 19) : shortTimestamp(text);
};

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

/** TTFT in ms: the gateway's figure for the row, else the request's own
 *  timing field. Historical frt measured a frame which could contain only
 *  metadata, so it is never used. 0 when the upstream did not stream. */
const ttftMsOf = (record: LogRecord) => {
  if (Number(record.type) !== 2 || isMediaLog(record)) return 0;
  const row = Number(record.ttft_ms);
  if (Number.isFinite(row) && row > 0) return row;
  return Math.max(Number(record.otherParsed?.ttft_ms) || 0, 0);
};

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

/** TTFT: "0.61s" under ten seconds, "7.9s" and "94s" above. */
// 0.58s, 1.8s, 94.0s, 612s: two decimals only under a second.
const formatTtft = (ms: number) =>
  ms < 1000
    ? `${(ms / 1000).toFixed(2)}s`
    : ms < 100_000
      ? `${(ms / 1000).toFixed(1)}s`
      : `${Math.round(ms / 1000)}s`;

const compactTokenFormat = new Intl.NumberFormat('en', {
  maximumFractionDigits: 1,
  notation: 'compact',
});

/** 18400 → "18.4K". Latin K/M on purpose: 万 would change the column width. */
const shortTokens = (value: unknown) =>
  compactTokenFormat.format(Number(value) || 0);

/** Output speed, tok/s: every output token, reasoning included, over the
 *  time from the first output token to the last (Artificial Analysis and
 *  OpenRouter measure it the same way). Never over the end-to-end duration,
 *  which includes upstream queueing. 0 when there is nothing to measure:
 *  under two tokens, or the whole output arrived in one chunk. */
export const outputSpeed = (record: LogRecord): number => {
  if (Number(record.type) !== 2 || isMediaLog(record)) return 0;
  let raw = Number(record.output_tps);
  if (!(Number.isFinite(raw) && raw > 0)) {
    const span = Number(record.otherParsed?.output_span_ms);
    const tokens = Number(record.completion_tokens) || 0;
    raw = span > 0 && tokens >= 2 ? (tokens * 1000) / span : 0;
  }
  if (!(raw > 0)) return 0;
  return raw >= 1 ? Math.round(raw) : Math.max(0.1, Math.round(raw * 10) / 10);
};

const retryCount = (record: LogRecord) => {
  const sends = record.otherParsed?.admin_info?.dispatches;
  if (Array.isArray(sends)) return Math.max(0, sends.length - 1);
  const attempts = Number(record.otherParsed?.attempts);
  if (Number.isInteger(attempts) && attempts > 0) return attempts - 1;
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
    /\/(videos|images|audio|media)(\/|$)/.test(
      String(other?.request_path || ''),
    )
  );
};

const failureCode = (record: LogRecord) =>
  String(
    record.otherParsed?.error_code ||
      record.reason ||
      record.otherParsed?.error_type ||
      '',
  );

const isClientCancel = (record: LogRecord) =>
  Number(record.type) === 5 &&
  ['client_canceled', 'downstream_write_failed'].includes(failureCode(record));

/** A failed request refused before it reached any upstream. */
const failedBeforeUpstream = (record: LogRecord) => {
  if (Number(record.type) !== 5) return false;
  const other = record.otherParsed;
  if (typeof other?.any_provider_attempted === 'boolean')
    return !other.any_provider_attempted;
  // Older disconnect and async job receipts didn't record dispatch.
  if (isClientCancel(record) || other?.media_job_id) return false;
  return !(
    Number(other?.channel_id) > 0 ||
    (Array.isArray(other?.admin_info?.use_channel) &&
      other.admin_info.use_channel.length > 0)
  );
};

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

const interruptedStream = (record: LogRecord) =>
  Number(record.type) === 2 &&
  record.otherParsed?.delivery_status === 'interrupted';

function LogStatus({ record, t }: { record: LogRecord; t: TFunction }) {
  const type = Number(record.type);
  if (interruptedStream(record)) {
    return (
      <span className='logv2-status logv2-status--bad'>
        {t('page.console.log.status.interrupted')}
      </span>
    );
  }
  if (isClientCancel(record)) {
    return <span className='logv2-status'>{failureLabel(record, t)}</span>;
  }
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

/** Why a row is not a plain success, in words: "502 Upstream error",
 *  "Client disconnected", "interrupted", "pending", "↻2"; "" when it is. */
function statusNote(record: LogRecord, t: TFunction): string {
  const type = Number(record.type);
  if (interruptedStream(record))
    return t('page.console.log.status.interrupted');
  if (isPendingMediaLog(record)) return t('page.console.log.status.pending');
  if (type === 5) {
    const other = record.otherParsed;
    return [
      Number(other?.client_status || other?.status_code) || '',
      failureLabel(record, t),
    ]
      .filter(Boolean)
      .join(' ');
  }
  const retries = retryCount(record);
  return retries > 0 ? `↻${retries}` : '';
}

/** The phone card's note beside the model: the desktop row says the same
 *  with its 状态 column. */
function LogStatusNote({ record, t }: { record: LogRecord; t: TFunction }) {
  const note = statusNote(record, t);
  if (!note) return null;
  const bad =
    interruptedStream(record) ||
    (Number(record.type) === 5 && !isClientCancel(record));
  return (
    <span
      className={`logv2-modelcell__note${bad ? ' logv2-modelcell__note--bad' : ''}`}
    >
      {' · '}
      {note}
    </span>
  );
}

/** 状态: the HTTP status the client got, then how many times the gateway
 *  tried again (↻2). Columns line up whatever the model name is. */
function LogCode({
  admin,
  record,
  t,
}: {
  admin: boolean;
  record: LogRecord;
  t: TFunction;
}) {
  const type = Number(record.type);
  if (isPendingMediaLog(record) || ![2, 5].includes(type)) {
    return <LogStatus record={record} t={t} />;
  }
  const other = record.otherParsed;
  const code =
    Number(other?.client_status || other?.status_code) ||
    (type === 2 ? 200 : 0);
  const bad = type === 5 || interruptedStream(record);
  // How often the gateway retried is operator information.
  const retries = admin ? retryCount(record) : 0;
  return (
    <span
      className='logv2-code'
      title={bad ? statusNote(record, t) : undefined}
    >
      <span
        className={`logv2-code__n${bad && !isClientCancel(record) ? ' logv2-code__n--bad' : ''}`}
      >
        {code || (isClientCancel(record) ? failureLabel(record, t) : '—')}
      </span>
      {/* Retries that still succeeded are a warning; a failure's are red. */}
      <span
        className={`logv2-code__retry${retries > 0 ? (bad ? ' logv2-code__retry--bad' : ' logv2-code__retry--warn') : ''}`}
      >
        {retries > 0 ? `↻${retries}` : ''}
      </span>
    </span>
  );
}

/** Cache read as a share of the input, from the billed line items. */
const cacheRatio = (record: LogRecord): number | null => {
  if (Number(record.type) !== 2) return null;
  const input = Number(record.prompt_tokens) || 0;
  if (input <= 0) return null;
  const items = parseQuoteBreakdown(record)?.line_items ?? [];
  const read = items.reduce(
    (sum, item) =>
      item.dimension === 'cache_read'
        ? sum + (Number(item.quantity) || 0)
        : sum,
    0,
  );
  return Math.min(100, Math.round((read / input) * 100));
};

/** 输入 → 输出: "104.8K → 412"; input alone when nothing came back
 *  (embeddings); "≈152K" when the gateway estimated it; the billed quantity
 *  for media; "—" for a failure. */
function LogUsage({ record, t }: { record: LogRecord; t: TFunction }) {
  const type = Number(record.type);
  if (![0, 2, 5].includes(type) || isPendingMediaLog(record)) return null;
  /* A failed request used nothing; its estimate is in the detail. */
  if (type === 5) return EMPTY_CELL;
  const estimate = estimatedInput(record);
  if (estimate > 0) {
    return <span className='logv2-soft'>≈{shortTokens(estimate)}</span>;
  }
  if (errorUsageUnknown(record)) return EMPTY_CELL;
  if (isMediaLog(record) && record.otherParsed?.media_job_id) {
    const quantity = buildLedgerRows(record, t)[0]?.quantity;
    return quantity ? <span className='logv2-cjk'>{quantity}</span> : null;
  }
  const input = Number(record.prompt_tokens) || 0;
  const output = Number(record.completion_tokens) || 0;
  if (!input && !output) return EMPTY_CELL;
  return output > 0 ? (
    <>
      {shortTokens(input)} → {shortTokens(output)}
    </>
  ) : (
    <>{shortTokens(input)}</>
  );
}

/** 用时: the total (the speed is in the detail); a job still running shows
 *  how long it has waited. */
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
  return <>{formatDuration(duration)}</>;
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
        {rowTime(record.timestamp2string)}
      </button>
    );
  }
  if (columnId === LOG_COLUMN_KEYS.SESSION) {
    return <SessionLogCell record={record} t={t} />;
  }
  if (columnId === LOG_COLUMN_KEYS.TYPE) {
    return <LogCode admin={isAdminUser} record={record} t={t} />;
  }
  if (columnId === LOG_COLUMN_KEYS.CLIENT) {
    if (!isTokenLog || !record.client_framework) return EMPTY_CELL;
    return (
      <span className='logv2-client'>
        <span className='logv2-client__name'>
          {agentName(String(record.client_framework))}
        </span>
        {record.client_version ? (
          <span className='logv2-client__ver'>
            {String(record.client_version)}
          </span>
        ) : null}
      </span>
    );
  }
  if (columnId === LOG_COLUMN_KEYS.CACHE) {
    const ratio = cacheRatio(record);
    return ratio === null ? (
      <span className='logv2-faint'>{EMPTY_CELL}</span>
    ) : (
      <span className={ratio > 0 ? undefined : 'logv2-faint'}>{ratio}%</span>
    );
  }
  if (columnId === LOG_COLUMN_KEYS.TTFT) {
    const ms = ttftMsOf(record);
    return ms > 0 ? (
      formatTtft(ms)
    ) : (
      <span className='logv2-faint'>{EMPTY_CELL}</span>
    );
  }
  if (columnId === LOG_COLUMN_KEYS.SPEED) {
    const speed = outputSpeed(record);
    return speed > 0 ? (
      `${speed.toLocaleString()} tok/s`
    ) : (
      <span className='logv2-faint'>{EMPTY_CELL}</span>
    );
  }
  if (columnId === LOG_COLUMN_KEYS.REASON) {
    const reason = typeof record.reason === 'string' ? record.reason : '';
    if (type === 5 && !isProjectRejection(reason)) {
      return <span className='logv2-soft'>{failureLabel(record, t)}</span>;
    }
    if (!reason) return EMPTY_CELL;
    return <ReasonChip code={reason} compact />;
  }
  if (columnId === LOG_COLUMN_KEYS.MODEL) {
    if (!record.model_name) return EMPTY_CELL;
    // The upstream model is operator information; customers see the model
    // they asked for.
    const upstream = isAdminUser
      ? record.otherParsed?.upstream_model_name
      : undefined;
    return (
      <span
        className='logv2-model'
        title={
          upstream && upstream !== record.model_name
            ? t('page.console.log.upstreamModel', { model: upstream })
            : record.model_name
        }
      >
        {record.model_name}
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
    /* A failed request was not charged; a failed generation, or a refunded
       one, shows what was given back, struck through. */
    const refundedHold =
      type === 5 && record.otherParsed?.refunded === true
        ? Number(record.otherParsed?.hold_microusd) || 0
        : null;
    if (record.isRefund || refundedHold !== null) {
      const given = Math.abs(Number(record.amount_microusd) || 0);
      const shown = refundedHold
        ? formatCost(refundedHold)
        : given
          ? formatCost(given)
          : record.refundCostDisplay.replace('-', '');
      return (
        <span className='logv2-refund'>
          <span className='logv2-refund__tag'>
            {t('page.console.log.cost.refunded')}
          </span>
          {shown ? <s className='logv2-refund__amount'>{shown}</s> : null}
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
      return (
        <span className='logv2-uncharged'>
          {t('page.console.log.cost.uncharged')}
        </span>
      );
    }
    const tier = logContextTier(record);
    const quote = parseQuoteBreakdown(record);
    const onPlan = Boolean(quote?.discount?.plan);
    // 专属 6折: what this request paid against the official price.
    const charged = Number(record.amount_microusd) || 0;
    const official = Number(quote?.official?.total_microusd) || 0;
    const planZhe =
      onPlan && official > charged && charged > 0 && official <= charged * 20
        ? Math.round((charged / official) * 100) / 10
        : null;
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
        <span className='logv2-amount'>
          {formatCost(record.amount_microusd)}
        </span>
        {onPlan ? (
          <span className='logv2-chip logv2-chip--plan'>
            {planZhe != null
              ? t('page.console.plaza.discount.plan', {
                  defaultValue: '专属 {{zhe}}折',
                  off: Math.round(100 - planZhe * 10),
                  zhe: planZhe,
                })
              : t('page.console.log.m3.planTag', { defaultValue: '专属' })}
          </span>
        ) : null}
      </span>
    ) : (
      <span className='logv2-amount'>{formatCost(record.amount_microusd)}</span>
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
    const lane = logLane(record);
    return lane ? <LaneChip lane={lane} t={t} /> : EMPTY_CELL;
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
 *  reader can multiply by hand. */
function buildLedgerRows(
  record: LogRecord,
  t: TFunction,
  /** Read each line at the vendor's list price the receipt recorded. */
  listPrice = false,
): LedgerRow[] {
  const quote = parseQuoteBreakdown(record);
  const other = record.otherParsed || {};
  const charged = Array.isArray(quote?.line_items) ? quote.line_items : [];
  const list = new Map(
    (listPrice ? (quote?.official?.line_items ?? []) : []).map((item) => [
      String(item?.dimension || ''),
      item,
    ]),
  );
  const lineItems = charged.map((item) => {
    const at = list.get(String(item?.dimension || ''));
    return at
      ? {
          ...item,
          amount_microusd: at.amount_microusd,
          unit_microusd: at.unit_microusd,
        }
      : item;
  });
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
      } else if (dimension === 'web_search' || dimension === 'file_search') {
        // Older receipts recorded multiple calls as one unit at the total.
        const count = Number(other[`${dimension}_call_count`]);
        const price = Number(other[`${dimension}_price`]);
        const legacy =
          quantity === 1 &&
          count > 1 &&
          usdToMicro((price * count) / 1000) === unitMicrousd;
        shown = legacy
          ? perThousand(count, price)
          : perThousand(quantity, unitMicrousd / 1000);
      } else if (dimension === 'claude_web_search') {
        shown = perThousand(
          other.web_search_call_count,
          other.web_search_price,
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

/** "8 折" / "−20%": how much of a price is left, the way each locale says it. */
const rateText = (off: number, t: TFunction) =>
  t('page.console.log.m3.rate', {
    off: Number((off * 100).toFixed(1)),
    rate: Number(((1 - off) * 10).toFixed(1)),
  });

type LedgerAdjustment = {
  amountMicrousd: number;
  /** "Agent 专线 1.8 折", "专属折扣 8 折", "+5%". */
  tag: string;
  /** The same, briefer, where space is short: "Agent 1.8 折". */
  short?: string;
  up: boolean;
};

/** The bill as a column sum: each line at the price it is read at, the
 *  subtotal, the discounts in the order they were taken, and 实扣. A lane
 *  priced under the vendor's list reads from the list price, so its saving
 *  is a line of its own; older receipts without list prices per line read
 *  from what was charged. */
function ledgerPlan(record: LogRecord, t: TFunction) {
  const quote = parseQuoteBreakdown(record);
  const charged = Number(record.amount_microusd) || 0;
  const items = quote?.line_items ?? [];
  const minimum = items.some(
    (item) => String(item?.dimension) === 'minimum_charge',
  );
  const subtotal =
    Number(quote?.subtotal_microusd) ||
    items.reduce((sum, item) => sum + (Number(item?.amount_microusd) || 0), 0);
  const listTotal = Number(quote?.official?.total_microusd) || 0;
  const listLines = (quote?.official?.line_items ?? []).length > 0;
  const pct = Number(quote?.discount?.pct) || 0;
  const orderAdjust = Number(quote?.discount?.amount_microusd) || 0;
  const onPlan = Boolean(quote?.discount?.plan);
  const lane = logLane(record);
  const laneName = lane ? t(`page.console.log.lane.${lane}`) : '';
  // The ledger names the lane in full; the 实扣 figure above it, briefly.
  const laneFull =
    lane === 'agent' ? t('page.console.plaza.lane.agentFull') : laneName;
  // The same honesty gates as the list-price saving: no minimum charge, and
  // nothing over 20× the charge, which is a catalogue price in the wrong unit.
  const fair =
    !minimum && listTotal > 0 && charged > 0 && listTotal <= charged * 20;
  const adjustments: LedgerAdjustment[] = [];
  let base = subtotal;
  let listPrice = false;
  if (onPlan && fair && listTotal > charged) {
    // A 专属折扣 is taken off the list price.
    listPrice = listLines;
    base = listTotal;
    adjustments.push({
      amountMicrousd: listTotal - charged,
      tag: `${t('page.console.log.m3.planDiscount')} ${rateText(1 - charged / listTotal, t)}`,
      up: false,
    });
  } else {
    if (
      fair &&
      listLines &&
      subtotal > 0 &&
      listTotal - subtotal >= listTotal / 100
    ) {
      listPrice = true;
      base = listTotal;
      adjustments.push({
        amountMicrousd: listTotal - subtotal,
        short: [laneName, rateText(1 - subtotal / listTotal, t)]
          .filter(Boolean)
          .join(' '),
        tag: [laneFull, rateText(1 - subtotal / listTotal, t)]
          .filter(Boolean)
          .join(' '),
        up: false,
      });
    }
    if (orderAdjust !== 0) {
      adjustments.push({
        amountMicrousd: Math.abs(orderAdjust),
        tag:
          orderAdjust > 0
            ? rateText(Math.abs(pct) / 100, t)
            : `+${Number(Math.abs(pct).toFixed(2))}%`,
        up: orderAdjust < 0,
      });
    }
  }
  return {
    adjustments,
    base,
    rows: buildLedgerRows(record, t, listPrice),
  };
}

function PriceLedger({
  plan,
  record,
  t,
}: {
  plan: ReturnType<typeof ledgerPlan>;
  record: LogRecord;
  t: TFunction;
}) {
  const quote = parseQuoteBreakdown(record);
  const tier = logContextTier(record);
  const peak = Number(quote?.peak?.multiplier) || 0;
  const M3 = 'page.console.log.m3';
  // Token lines all priced per million: say so once, in the head.
  const perMillion =
    plan.rows.length > 0 && plan.rows.every((row) => row.unit.endsWith('/M'));
  const tagsFor = (row: LedgerRow) => [
    ...(tier && TOKEN_LINE_DIMENSIONS.has(row.dimension)
      ? [t(`${M3}.tagLongContext`)]
      : []),
    ...(peak > 1 && row.tone !== 'min'
      ? [t(`${M3}.tagPeak`, { x: Number(peak.toFixed(2)) })]
      : []),
  ];
  return (
    <div className='logv2-ledger'>
      <div className='logv2-ledger__row logv2-ledger__row--head'>
        <span />
        <span>{t(`${M3}.qty`)}</span>
        <span>
          {t(`${M3}.unitPrice`)}
          {perMillion ? ' /M' : ''}
        </span>
        <span>{t(`${M3}.amount`)}</span>
      </div>
      {plan.rows.map((row) => (
        <div
          className='logv2-ledger__row logv2-ledger__row--item'
          key={row.dimension}
        >
          <span className='logv2-ledger__label'>
            <i aria-hidden='true' data-tone={row.tone} />
            {row.label}
            {tagsFor(row).map((tag) => (
              <span className='logv2-ledger__tag' key={tag}>
                {tag}
              </span>
            ))}
          </span>
          <span>{row.quantity}</span>
          <span className='logv2-ledger__unit'>
            {perMillion ? (
              <>
                {row.unit.slice(0, -2)}
                {/* The head says /M on a wide screen; a phone has no head. */}
                <span className='logv2-ledger__per'>/M</span>
              </>
            ) : (
              row.unit
            )}
          </span>
          <span>{formatCost(row.amountMicrousd)}</span>
        </div>
      ))}
      {plan.adjustments.length > 0 ? (
        <>
          <div className='logv2-ledger__rule' />
          <div className='logv2-ledger__row'>
            <span className='logv2-ledger__label logv2-ledger__label--sum'>
              {t(`${M3}.subtotal`)}
            </span>
            <span />
            <span />
            <span>{formatCost(plan.base)}</span>
          </div>
          {plan.adjustments.map((item) => (
            <div className='logv2-ledger__row' key={item.tag}>
              <span className='logv2-ledger__label logv2-ledger__label--sum'>
                {item.up ? t(`${M3}.surcharge`) : t(`${M3}.discount`)}
                <span className='logv2-ledger__tag'>{item.tag}</span>
              </span>
              <span />
              <span />
              <span className={item.up ? undefined : 'logv2-ledger__off'}>
                {item.up ? '+' : '−'}
                {formatCost(item.amountMicrousd)}
              </span>
            </div>
          ))}
        </>
      ) : null}
      <div className='logv2-ledger__rule logv2-ledger__rule--strong' />
      <div className='logv2-ledger__row logv2-ledger__row--total'>
        <span className='logv2-ledger__label'>{t(`${M3}.charged`)}</span>
        <span />
        <span />
        <span>{formatCost(record.amount_microusd)}</span>
      </div>
    </div>
  );
}

type Procurement = {
  basis: 'estimate' | 'generation' | 'response';
  costMicrousd: number | null;
  feePct: number;
  marginMicrousd: number | null;
  provider: string;
};

// Procurement facts are available on platform logs only. Decode on expansion,
// so the list view never parses an extra document per row.
/** The serving channel's number: on the row, or in its usage fact. */
function channelIdOf(record: LogRecord): string {
  const own = record.channel_id ?? record.channel;
  if (own) return String(own);
  try {
    const id = (
      JSON.parse(String(record.usage_fact || '{}')) as {
        channel_id?: number;
      }
    ).channel_id;
    return id ? String(id) : '';
  } catch {
    return '';
  }
}

/** The channel that served the request: its own number, else the last one
 *  the gateway tried. Operator data. */
export function servingChannelId(record: LogRecord): string {
  const own = channelIdOf(record);
  if (own) return own;
  const trail = channelTrail(record);
  return trail?.length ? trail[trail.length - 1] : '';
}

function procurementOf(record: LogRecord): Procurement | null {
  if (!record.usage_fact) return null;
  try {
    const fact = JSON.parse(record.usage_fact) as {
      provider_receipt?: {
        provider?: string;
        source?: string;
        funding_fee_bps?: number;
      };
      provider_cost_usd?: number;
      gross_margin_usd?: number;
    };
    // No receipt: the cost is the gateway's own, from the cost price sheet.
    const receipt = fact?.provider_receipt ?? {};
    if (!fact?.provider_receipt && typeof fact?.provider_cost_usd !== 'number')
      return null;
    const basis =
      receipt.source === 'generation' || receipt.source === 'response'
        ? receipt.source
        : 'estimate';
    return {
      basis,
      costMicrousd:
        typeof fact.provider_cost_usd === 'number'
          ? Math.round(fact.provider_cost_usd * 1e6)
          : null,
      feePct:
        basis !== 'estimate' && receipt.funding_fee_bps
          ? receipt.funding_fee_bps / 100
          : 0,
      marginMicrousd:
        typeof fact.gross_margin_usd === 'number'
          ? Math.round(fact.gross_margin_usd * 1e6)
          : null,
      provider:
        (typeof receipt.provider === 'string' && receipt.provider) || '',
    };
  } catch {
    return null;
  }
}

/** 采购成本 and 毛利 under the bill, in the bill's own columns. */
function CostLedger({
  procurement: p,
  record,
  t,
}: {
  procurement: Procurement;
  record: LogRecord;
  t: TFunction;
}) {
  if (p.costMicrousd === null) return null;
  const D = 'page.console.log.d';
  const charged = Number(record.amount_microusd) || 0;
  // A real cost is the usual case and carries no tag; only a cost the
  // gateway worked out from the channel's cost price is marked, and the
  // margin built on it with it.
  const estimate =
    p.basis === 'estimate' ? (
      <span className='logv2-ledger__tag'>{t(`${D}.estimated`)}</span>
    ) : null;
  return (
    <div className='logv2-ledger logv2-ledger--cost'>
      <div className='logv2-ledger__row'>
        <span className='logv2-ledger__label'>
          {t(`${D}.cost`)}
          {estimate}
          {p.feePct > 0 ? (
            <span className='logv2-ledger__tag'>
              {t(`${D}.feeIncluded`, { pct: p.feePct })}
            </span>
          ) : null}
        </span>
        <span />
        <span />
        <span>{formatCost(p.costMicrousd)}</span>
      </div>
      {p.marginMicrousd !== null ? (
        <div className='logv2-ledger__row'>
          <span className='logv2-ledger__label'>
            {t(`${D}.grossMargin`)}
            {estimate}
          </span>
          <span />
          <span className='logv2-ledger__unit'>
            {charged > 0
              ? `${((100 * p.marginMicrousd) / charged).toFixed(1)}%`
              : ''}
          </span>
          <span>{formatCost(p.marginMicrousd)}</span>
        </div>
      ) : null}
    </div>
  );
}

function receiptFacts(record: LogRecord, t: TFunction) {
  const p = procurementOf(record);
  if (!p) return [];
  const rows: [string, string][] = [
    [t('page.console.log.d.provider'), p.provider || '—'],
  ];
  if (p.costMicrousd === null) return rows;
  const estimate =
    p.basis === 'estimate' ? t('page.console.log.d.estimated') : '';
  rows.push([
    t('page.console.log.d.cost'),
    [
      formatCost(p.costMicrousd),
      p.feePct ? t('page.console.log.d.feeIncluded', { pct: p.feePct }) : '',
      estimate,
    ]
      .filter(Boolean)
      .join(' · '),
  ]);
  if (p.marginMicrousd !== null) {
    const rate =
      record.amount_microusd && record.amount_microusd > 0
        ? ' · ' +
          ((100 * p.marginMicrousd) / record.amount_microusd).toFixed(1) +
          '%'
        : '';
    rows.push([
      t('page.console.log.d.grossMargin'),
      [formatCost(p.marginMicrousd) + rate, estimate]
        .filter(Boolean)
        .join(' · '),
    ]);
  }
  return rows;
}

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
  actions,
  record,
  t,
  copyText,
  isAdminUser,
  standalone = false,
  hideSession = false,
}: {
  /** Buttons above the detail, at its right. */
  actions?: ReactNode;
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
  const plan = useMemo(
    () =>
      record ? ledgerPlan(record, t) : { adjustments: [], base: 0, rows: [] },
    [record, t],
  );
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
  const firstTokenMs = ttftMsOf(record);
  const hasFirstToken =
    firstTokenMs > 0 && firstTokenMs / 1000 <= (duration ?? 0) + 0.001;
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
  const isMedia = isMediaLog(record);
  const pending = isPendingMediaLog(record);
  const decisionMeta = isUnknownRecord(other.decision) ? other.decision : null;
  const generationId = String(decisionMeta?.generation_request_id || '');
  const parentId = String(other.parent_request_id || '');
  const D = 'page.console.log.d';
  const statusCode = Number(other.client_status || other.status_code) || 0;
  const gatewayStatus = Number(other.gateway_status) || 0;
  const delivery = String(other.delivery_status || '');
  const next = String(
    other.client_action || (pending && mediaJobId ? 'poll' : ''),
  );
  const settlement = record.isRefund
    ? 'refunded'
    : pending
      ? 'pending'
      : isConsume && Number(record.amount_microusd) > 0
        ? 'charged'
        : isConsume && record.amount_microusd === 0
          ? 'zero'
          : '';
  const facts: [string, string][] = [];
  const generation = String(other.generation_status || '');
  if (['pending', 'succeeded', 'failed'].includes(generation))
    facts.push(['generation', t(`${D}.result.job_${generation}`)]);
  if (Number(other.client_status) > 0)
    facts.push(['clientHttp', String(statusCode)]);
  if (gatewayStatus && gatewayStatus !== statusCode)
    facts.push(['gatewayHttp', String(gatewayStatus)]);
  if (['interrupted', 'written', 'failed'].includes(delivery))
    facts.push(['deliveryState', t(`${D}.result.${delivery}`)]);
  if (settlement) facts.push(['settlement', t(`${D}.result.${settlement}`)]);
  if (
    [
      'retry',
      'check_result',
      'poll',
      'check_balance',
      'modify_request',
      'check_credentials',
      'none',
    ].includes(next)
  )
    facts.push(['next', t(`${D}.result.${next}`)]);
  const reason = typeof record.reason === 'string' ? record.reason : '';
  const upstream = String(other.upstream_model_name || '');
  const chargeLabel = record.isRefund
    ? record.refundCostDisplay ||
      formatCost(-Math.abs(record.amount_microusd || 0))
    : formatCost(record.amount_microusd);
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
  const taskFailed = task?.status === 'failed';
  const taskDone = task?.status === 'succeeded';
  const trail = channelTrail(record);
  const notSent = failedBeforeUpstream(record);
  const estimate = estimatedInput(record);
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
    const canceled = isClientCancel(record);
    minis = (
      <>
        <DetailMini
          label={t(`${D}.taskStatus`, { defaultValue: '状态' })}
          tone={canceled ? 'muted' : 'bad'}
          value={
            statusCode ||
            (canceled
              ? failureLabel(record, t)
              : t('page.console.log.status.failed'))
          }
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
        {hasFirstToken && !isMedia ? (
          <DetailMini
            label={t(`${D}.ttft`, { defaultValue: 'TTFT' })}
            value={formatTtft(firstTokenMs)}
          />
        ) : null}
        {speed > 0 ? (
          <DetailMini
            label={t(`${D}.speed`, { defaultValue: '输出速度' })}
            value={`${speed.toLocaleString()} tok/s`}
          />
        ) : null}
        {durationMini}
        <DetailMini
          label={t('page.console.log.m3.charged')}
          sub={
            plan.adjustments
              .map((item) => item.short ?? item.tag)
              .join(' · ') ||
            (saving
              ? t('page.console.log.d.officialSaved', {
                  official: formatCost(saving.official),
                  pct: saving.pct,
                })
              : undefined)
          }
          value={chargeLabel}
        />
      </>
    );
  }

  const total = duration ?? 0;
  // Legacy rows have only a list of candidate channels.
  const attempts =
    isAdminUser &&
    !Array.isArray(other.admin_info?.dispatches) &&
    trail &&
    trail.length > 1 ? (
      <section className='logv2-d__col'>
        <h4 className='logv2-d__h'>
          {t(`${D}.attempts`, { defaultValue: '尝试' })}
        </h4>
        <AttemptList record={record} trail={trail} t={t} />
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
  const keyFact = (
    <span className='logv2-d__fact'>
      <span className='logv2-d__k'>Key</span>
      <span className='logv2-mono'>{String(record.token_name || none)}</span>
    </span>
  );
  const procurement = isAdminUser && !notSent ? receiptFacts(record, t) : [];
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
     the place to go next. Text requests read the bill beside the request. */
  const compact = isFailed || (isMedia && Boolean(mediaJobId || pending));
  // A request that was delivered whole and charged as quoted needs no result
  // line; anything else (interrupted, refunded, a status the gateway changed)
  // keeps it.
  const quietResult =
    !interruptedStream(record) &&
    !['interrupted', 'failed'].includes(delivery) &&
    !(gatewayStatus && gatewayStatus !== statusCode) &&
    (settlement === 'charged' || settlement === 'zero') &&
    !generation &&
    (!next || next === 'none');
  const procurementInfo =
    isAdminUser && !notSent ? procurementOf(record) : null;
  const billShown = isConsume && plan.rows.length > 0;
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
    isAdminUser && isFailed && !notSent && !mediaJobId && record.content
      ? String(record.content)
      : '';

  return (
    <div className='logv2-d'>
      {actions ? <div className='logv2-d__actions'>{actions}</div> : null}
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
          <AttemptList record={record} trail={trail} t={t} />
        </div>
      ) : null}

      {facts.length > 0 && (compact || !quietResult) ? (
        <div className='logv2-d__foot'>
          {facts.map(([label, value]) => (
            <span className='logv2-d__fact' key={label}>
              <span className='logv2-d__k'>{t(`${D}.result.${label}`)}</span>
              {value}
            </span>
          ))}
        </div>
      ) : null}
      {compact ? (
        <div className='logv2-d__foot'>
          {keyFact}
          {isFailed ? requestIdFact : null}
          {isFailed || !mediaJobId ? endpointFact : null}
          {channelFact}
          {procurement.map(([label, value]) => (
            <span className='logv2-d__fact' key={label}>
              <span className='logv2-d__k'>{label}</span>
              <span className='logv2-mono'>{value}</span>
            </span>
          ))}
          {mediaJobId ? (
            <span className='logv2-d__fact'>
              <span className='logv2-d__k'>Task ID</span>
              <span className='logv2-mono'>{mediaJobId}</span>
            </span>
          ) : null}
          {action}
        </div>
      ) : isTokenLog || requestId ? (
        <div
          className={
            'logv2-d__cols' + (billShown ? ' logv2-d__cols--bill' : '')
          }
        >
          {billShown ? (
            <section className='logv2-d__col'>
              <h4 className='logv2-d__h'>
                {t(`${D}.bill`, { defaultValue: '计费明细' })}
              </h4>
              <PriceLedger plan={plan} record={record} t={t} />
              {procurementInfo ? (
                <CostLedger
                  procurement={procurementInfo}
                  record={record}
                  t={t}
                />
              ) : null}
            </section>
          ) : null}
          <section className='logv2-d__col'>
            <h4 className='logv2-d__h'>
              {t(`${D}.request`, { defaultValue: '请求' })}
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
                  <span className='logv2-d__tier-sep' aria-hidden='true' />
                </>
              ) : null}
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
              {isAdminUser && record.ip ? (
                <DetailFact label={t('page.console.log.column.ip')}>
                  <span className='logv2-mono'>{String(record.ip)}</span>
                </DetailFact>
              ) : null}
              {isAdminUser && record.channel_name ? (
                <DetailFact label={t('page.console.log.column.channel')}>
                  {channelIdOf(record)
                    ? `#${channelIdOf(record)} ${String(record.channel_name)}`
                    : String(record.channel_name)}
                </DetailFact>
              ) : null}
              {billShown && procurementInfo?.provider ? (
                <DetailFact label={t(`${D}.provider`)}>
                  {procurementInfo.provider}
                </DetailFact>
              ) : null}
              {/* Without a bill to sit under, the cost reads as facts. */}
              {billShown
                ? null
                : procurement.map(([label, value]) => (
                    <DetailFact label={label} key={label}>
                      <span className='logv2-mono'>{value}</span>
                    </DetailFact>
                  ))}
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
          {attempts}
        </div>
      ) : null}

      {isAdminUser && isTokenLog ? (
        <DispatchDetails
          channelNames={
            record.channel_name && channelIdOf(record)
              ? { [channelIdOf(record)]: String(record.channel_name) }
              : {}
          }
          dispatches={other.admin_info?.dispatches}
          model={String(record.model_name || '')}
          requestId={requestId}
        />
      ) : null}

      {record.session_id && !hideSession ? (
        <SessionReceiptBlock isAdminUser={isAdminUser} record={record} t={t} />
      ) : null}
    </div>
  );
}

/** Each channel the request went through, in order, and how it ended. */
function AttemptList({
  record,
  trail,
  t,
}: {
  record: LogRecord;
  trail: string[];
  t: TFunction;
}) {
  const D = 'page.console.log.d';
  return (
    <ol className='logv2-d__attemptlist'>
      {trail.map((channel, index) => {
        const last = index === trail.length - 1;
        const canceled = last && isClientCancel(record);
        const interrupted = last && interruptedStream(record);
        const failed =
          !last || interrupted || (Number(record.type) === 5 && !canceled);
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
            <span data-tone={failed ? 'bad' : undefined}>
              {interrupted
                ? t('page.console.log.status.interrupted')
                : canceled
                  ? failureLabel(record, t)
                  : failed
                    ? t('page.console.log.status.failed')
                    : t('page.console.log.status.ok')}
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
    type === 5 && !isClientCancel(record) ? (
      [
        t('page.console.log.phone.notCharged', { defaultValue: '未扣费' }),
        isProjectRejection(reason) ? (
          <ReasonChip code={reason} compact key='r' />
        ) : null,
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
        <span className='logv2-modelcell'>
          {renderLogCell(LOG_COLUMN_KEYS.MODEL, record, ctx)}
          <LogStatusNote record={record} t={ctx.t} />
        </span>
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
