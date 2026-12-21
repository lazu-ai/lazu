/* What the wallet pages read from the daily wallet ledger, the account's
 * own or a project's: the last seven days and this month for the balance
 * card, six months for the statement page, any span for the print view,
 * and one day around a single movement for its balance before and after. */
import { useQuery } from '@tanstack/react-query';
import dayjs, { type Dayjs } from 'dayjs';
import { useMemo } from 'react';
import {
  activeMonths,
  parseLedger,
  splitMonths,
  statementRows,
  type Ledger,
  type StatementRow,
  type WalletLedgerResponse,
} from './walletStatement';
import { API } from '../../helpers/api';
import { getMicroUSDPerUSD } from '../../helpers/render';
import { unwrap } from '../../lib/api-error';
import { queryKeys } from '../../lib/query-keys';

const timezone = () => Intl.DateTimeFormat().resolvedOptions().timeZone;

/** "UTC+8", "UTC−5", "UTC+5:30": the zone every time on the page is in. */
export const zoneLabel = (at = new Date()) => {
  const offset = -at.getTimezoneOffset();
  const hours = Math.floor(Math.abs(offset) / 60);
  const minutes = Math.abs(offset) % 60;
  return `UTC${offset < 0 ? '−' : '+'}${hours}${minutes ? `:${String(minutes).padStart(2, '0')}` : ''}`;
};

const readLedger = async (start: number, end: number, projectId?: string) => {
  const res = await API.get('/api/user/wallet/ledger', {
    params: {
      end_timestamp: end,
      start_timestamp: start,
      timezone: timezone(),
      timezone_offset_minutes: new Date().getTimezoneOffset(),
      ...(projectId ? { project_id: projectId } : {}),
    },
    skipErrorHandler: true,
  } as never);
  return parseLedger(
    (unwrap<WalletLedgerResponse>(res) || {}) as WalletLedgerResponse,
    getMicroUSDPerUSD(),
  );
};

/** One ledger read over [start, end), in Unix seconds. */
export function useLedger(
  range: { start: number; end: number } | null,
  projectId?: string,
) {
  return useQuery({
    enabled: range !== null,
    queryFn: () => readLedger(range!.start, range!.end, projectId),
    queryKey: [
      ...queryKeys.console.detail('wallet', 'ledger'),
      projectId ?? '',
      range?.start ?? 0,
      range?.end ?? 0,
    ],
    staleTime: 30_000,
  });
}

/* The end of today plus one second: the newest movement of the day is in. */
const endOfToday = (now: Dayjs) => now.endOf('day').add(1, 'second').unix();

type WalletSummary = {
  /** Usage per day for the last seven days, oldest first. */
  week: Array<{ date: string; usage: number }>;
  monthTopups: number;
  monthUsage: number;
};

/** The balance card's numbers: seven days of usage and this month's
 *  top-ups and usage, from one read. Null until it answers. */
export function useWalletSummary(projectId?: string): WalletSummary | null {
  const today = dayjs().format('YYYY-MM-DD');
  const range = useMemo(() => {
    const now = dayjs(today);
    const weekStart = now.subtract(6, 'day');
    const monthStart = now.startOf('month');
    const start = weekStart.isBefore(monthStart) ? weekStart : monthStart;
    return { end: endOfToday(now), start: start.unix() };
  }, [today]);
  const query = useLedger(range, projectId);
  return useMemo(() => {
    if (!query.data || query.data.truncated) return null;
    const rows = statementRows(query.data);
    const now = dayjs(today);
    const month = now.format('YYYY-MM-');
    const usageOn = new Map(
      query.data.days.map((day) => [day.date, day.usage] as const),
    );
    return {
      monthTopups: rows
        .filter(
          (row) =>
            row.day.startsWith(month) &&
            (row.kind === 'topup' || row.kind === 'payment_reversal'),
        )
        .reduce((total, row) => total + row.delta, 0),
      monthUsage: query.data.days
        .filter((day) => day.date.startsWith(month))
        .reduce((total, day) => total + day.usage, 0),
      week: Array.from({ length: 7 }, (_, index) => {
        const date = now.subtract(6 - index, 'day').format('YYYY-MM-DD');
        return { date, usage: usageOn.get(date) ?? 0 };
      }),
    };
  }, [query.data, today]);
}

/** How many months the statement page shows, the current one included. */
const STATEMENT_MONTHS = 6;

/** The statement page's months, oldest first, with their rows. */
export function useStatementMonths(projectId?: string) {
  const today = dayjs().format('YYYY-MM-DD');
  const keys = useMemo(
    () =>
      Array.from({ length: STATEMENT_MONTHS }, (_, index) =>
        dayjs(today)
          .startOf('month')
          .subtract(STATEMENT_MONTHS - 1 - index, 'month')
          .format('YYYY-MM'),
      ),
    [today],
  );
  const range = useMemo(
    () => ({
      end: endOfToday(dayjs(today)),
      start: dayjs(`${keys[0]}-01`).unix(),
    }),
    [keys, today],
  );
  const query = useLedger(range, projectId);
  const months = useMemo(
    () =>
      query.data && !query.data.truncated
        ? activeMonths(
            splitMonths(query.data, keys, dayjs(today).format('YYYY-MM')),
          )
        : null,
    [keys, query.data, today],
  );
  return {
    truncated: query.data?.truncated,
    error: query.error,
    months,
    refetch: query.refetch,
  };
}

/** A span of whole days, [from 00:00, to 24:00), in the reader's zone. */
const dayRange = (from: string, to: string) => ({
  end: Math.min(
    dayjs(to).add(1, 'day').startOf('day').unix(),
    endOfToday(dayjs()),
  ),
  start: dayjs(from).startOf('day').unix(),
});

/** The rows of a span, oldest first; null until it answers. */
export function useStatementSpan(
  span: { from: string; to: string } | null,
  projectId?: string,
) {
  const range = useMemo(
    () => (span ? dayRange(span.from, span.to) : null),
    [span],
  );
  const query = useLedger(range, projectId);
  const rows = useMemo<StatementRow[] | null>(
    () =>
      query.data && !query.data.truncated ? statementRows(query.data) : null,
    [query.data],
  );
  return { error: query.error, ledger: query.data ?? null, rows };
}

/** The balance before and after one movement, read from the ledger of
 *  the day it happened. `match` picks the movement in that day. */
export function useMovementBalance(
  at: number | null,
  match: (ledger: Ledger) => { before: number; after: number } | null,
  projectId?: string,
) {
  const range = useMemo(() => {
    if (!at) return null;
    const day = dayjs.unix(at).startOf('day');
    return { end: day.add(1, 'day').unix(), start: day.unix() };
  }, [at]);
  const query = useLedger(range, projectId);
  return query.data ? match(query.data) : null;
}
