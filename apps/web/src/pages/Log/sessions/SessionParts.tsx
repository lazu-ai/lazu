/* The pieces the session list, the session's page and the places that link
 * to a session share. */
import {
  SK,
  type SessionLane,
  officialSaving,
  sessionState,
  shortSessionId,
} from './session-format';
import { AgentBadge } from '../../../components/ui/agent-badge';
import { formatMicroUsd } from '../../../components/ui/metric-format';
import { readApiError } from '../../../lib/api-error';
import { cn } from '../../../lib/cn';
import type { AgentSessionRequest } from '../../../hooks/usage-logs/useAgentSessions';
import type { TFunction } from 'i18next';
import type { ReactNode } from 'react';

export const sessionDetailHref = (id: string, admin: boolean) =>
  `/console/usage/sessions/${encodeURIComponent(id)}?scope=${admin ? 'platform' : 'self'}`;

/** 最后失败 / 全部失败 in red, 失败过 N 次 in grey, nothing when all went
 *  through. */
export function SessionStatus({
  session,
  t,
}: {
  session: {
    error_count: number;
    last_at: number;
    last_error_at?: number;
    request_count: number;
  };
  t: TFunction;
}) {
  const state = sessionState(session);
  if (state === 'ok') return null;
  if (state === 'some')
    return (
      <span className='ags-status'>
        {t(`${SK}.status.some`, { n: session.error_count })}
      </span>
    );
  return (
    <span className='ags-status' data-failed>
      <i aria-hidden='true' className='ags-dot' />
      {t(`${SK}.status.${state}`)}
    </span>
  );
}

/** One call costs cents, so calls line up on four decimals. */
const callUsd = (microUsd: number) =>
  microUsd > 0 && microUsd < 1_000_000
    ? `$${(microUsd / 1_000_000).toFixed(4)}`
    : formatMicroUsd(microUsd);

/** What a session or a call cost; a failure that cost nothing says so. */
export function Cost({
  call = false,
  className,
  failed,
  microUsd,
  t,
}: {
  /** One call's cost, not a session's. */
  call?: boolean;
  className?: string;
  failed: boolean;
  microUsd: number;
  t: TFunction;
}) {
  const free = failed && microUsd <= 0;
  return (
    <span className={cn('ags-cost', className)} data-free={free || undefined}>
      {free
        ? t('page.console.log.cost.uncharged')
        : (call ? callUsd : formatMicroUsd)(Math.max(0, microUsd))}
    </span>
  );
}

export function SessionLaneChip({
  lane,
  t,
}: {
  lane: SessionLane;
  t: TFunction;
}) {
  return (
    <span
      className={`logv2-lane logv2-lane--${lane}`}
      title={
        lane === 'fallback'
          ? t('page.console.log.lane.fallbackHint')
          : undefined
      }
    >
      {t(`page.console.log.lane.${lane}`)}
    </span>
  );
}

export function SavedPill({
  figures,
  t,
}: {
  figures: { compared_microusd?: number; official_microusd?: number };
  t: TFunction;
}) {
  const saving = officialSaving(figures);
  return saving ? (
    <span className='ags-saved'>
      {t(`${SK}.list.savedPct`, { pct: saving.pct })}
    </span>
  ) : null;
}

export type Kpi = {
  label: string;
  note?: ReactNode;
  /** A figure is mono; a length of time is words. */
  text?: boolean;
  value: string;
};

export function KpiStrip({ cells, count }: { cells?: Kpi[]; count: number }) {
  return (
    <div
      className='ags-kpis'
      style={{ '--ags-kpis': cells?.length ?? count } as React.CSSProperties}
    >
      {cells
        ? cells.map((cell) => (
            <div className='ags-kpi' key={cell.label}>
              <span className='ags-kpi__label'>{cell.label}</span>
              <span className='ags-kpi__line'>
                <strong className='ags-kpi__value' data-text={cell.text}>
                  {cell.value}
                </strong>
                {cell.note}
              </span>
            </div>
          ))
        : Array.from({ length: count }, (_, index) => (
            <div aria-hidden='true' className='ags-kpi' key={index}>
              <Bar height={8} width={40} />
              <Bar height={16} width={90} />
            </div>
          ))}
    </div>
  );
}

export function FailedNote({ count, t }: { count: number; t: TFunction }) {
  return count > 0 ? (
    <span className='ags-kpi__bad'>
      {t(`${SK}.kpi.failed`, { n: count.toLocaleString('en-US') })}
    </span>
  ) : null;
}

/** A grey bar where text is on its way. */
export function Bar({
  height = 10,
  width,
}: {
  height?: number;
  width: number | string;
}) {
  return <span className='ags-bar' style={{ height, width }} />;
}

/** One line for a read that failed: what, the id to quote, and 重试. */
export function LoadFailed({
  className,
  error,
  onRetry,
  t,
  title,
}: {
  className: string;
  error: unknown;
  onRetry: () => void;
  t: TFunction;
  title: string;
}) {
  const info = readApiError(error);
  const reference = info.requestId || info.lazu || info.code;
  return (
    <div className={className} role='alert'>
      <i aria-hidden='true' className='ags-dot' />
      <span className='ags-failed__text'>
        <b>{title}</b>
        {reference ? <span className='ags-mono'>{reference}</span> : null}
      </span>
      <button
        className='ags-btn'
        data-owns-chrome
        onClick={onRetry}
        type='button'
      >
        {t(`${SK}.retry`)}
      </button>
    </div>
  );
}

export function SessionBadge({ client }: { client: string }) {
  return client ? (
    <AgentBadge className='ags-badge' client={client} size='sm' />
  ) : null;
}

export function ShortId({ id }: { id: string }) {
  return (
    <span className='ags-mono' title={id}>
      {shortSessionId(id)}
    </span>
  );
}

/** "529 overloaded" → "529": the status code says enough in a row. */
export const errorCode = (request: AgentSessionRequest, t: TFunction) =>
  /^\d{3}\b/.exec(request.error ?? '')?.[0] ||
  request.error ||
  t(`${SK}.detail.failed`);

export const callSeconds = (request: AgentSessionRequest) =>
  request.duration_seconds > 0 ? `${request.duration_seconds}s` : '<1s';
