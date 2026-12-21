/* The statement's arithmetic, kept apart from the pages so it can be
 * tested: one ledger response (/api/user/wallet/ledger) becomes the rows a
 * statement lists, oldest first, each with the balance after it.
 *
 * Every non-usage movement (top-up, bonus, adjustment, reversed payment)
 * is its own row at its own time. API usage is one row per day, cut at each
 * movement inside that day, so the balance column chains row to row: a
 * row's balance before is the previous row's balance after. */

export type MovementKind =
  | 'topup'
  | 'bonus'
  | 'adjustment'
  | 'payment_reversal';
export type StatementKind = MovementKind | 'spend';

type RawEvent = {
  id?: unknown;
  kind?: unknown;
  created_at?: unknown;
  delta_microusd?: unknown;
  balance_after_microusd?: unknown;
  source?: unknown;
  note?: unknown;
  top_up_id?: unknown;
  payment_method?: unknown;
  invoice_number?: unknown;
};

type RawDay = {
  date?: unknown;
  credit_microusd?: unknown;
  spend_microusd?: unknown;
  closing_balance_microusd?: unknown;
  usage_microusd?: unknown;
};

export type WalletLedgerResponse = {
  opening_balance_microusd?: unknown;
  closing_balance_microusd?: unknown;
  topup_microusd?: unknown;
  topup_count?: unknown;
  reversal_count?: unknown;
  other_microusd?: unknown;
  other_count?: unknown;
  usage_microusd?: unknown;
  usage_days?: unknown;
  events_truncated?: unknown;
  items?: RawDay[];
  events?: RawEvent[];
};

export type LedgerMovement = {
  id: string;
  kind: MovementKind;
  /** Unix seconds. */
  at: number;
  /** Signed USD. */
  delta: number;
  /** Balance right after this movement, USD. */
  after: number;
  source: string;
  note: string;
  topUpId: string;
  method: string;
  invoice: string;
};

export type LedgerDay = {
  date: string;
  usage: number;
  closing: number;
};

export type Ledger = {
  opening: number;
  closing: number;
  topups: number;
  topupCount: number;
  reversals: number;
  others: number;
  otherCount: number;
  usage: number;
  usageDays: number;
  truncated: boolean;
  days: LedgerDay[];
  movements: LedgerMovement[];
};

export type StatementRow = {
  key: string;
  kind: StatementKind;
  /** YYYY-MM-DD in the reader's zone. */
  day: string;
  /** HH:mm for a movement; '' for a usage row. */
  time: string;
  /** Signed USD. */
  delta: number;
  before: number;
  balance: number;
  /** A usage row's place in its day. */
  part: 'day' | 'before' | 'after' | 'between';
  interval?: { start: string; end: string };
  movement?: LedgerMovement;
};

const KINDS: MovementKind[] = [
  'topup',
  'bonus',
  'adjustment',
  'payment_reversal',
];

const num = (value: unknown) => {
  const parsed = Number(value);
  return Number.isFinite(parsed) ? parsed : 0;
};
const text = (value: unknown) => (typeof value === 'string' ? value : '');

/* Sums stay in whole micro-dollars until the end, so a long statement
   does not drift by float rounding. */
export const parseLedger = (
  raw: WalletLedgerResponse | undefined,
  perUSD = 1_000_000,
): Ledger => {
  const usd = (micro: unknown) => num(micro) / perUSD;
  const days = (raw?.items ?? [])
    .map((item) => ({
      closing: usd(item.closing_balance_microusd),
      date: text(item.date),
      usage: usd(item.usage_microusd),
    }))
    .filter((day) => /^\d{4}-\d{2}-\d{2}$/.test(day.date))
    .sort((a, b) => (a.date < b.date ? -1 : a.date > b.date ? 1 : 0));
  const movements = (raw?.events ?? [])
    .map((event): LedgerMovement | null => {
      const kind = KINDS.find((value) => value === event.kind);
      if (!kind) return null;
      return {
        after: usd(event.balance_after_microusd),
        at: num(event.created_at),
        delta: usd(event.delta_microusd),
        id: text(event.id),
        invoice: text(event.invoice_number),
        kind,
        method: text(event.payment_method),
        note: text(event.note).trim(),
        source: text(event.source),
        topUpId: text(event.top_up_id),
      };
    })
    .filter((event): event is LedgerMovement => event !== null);
  const opening = usd(raw?.opening_balance_microusd);
  return {
    closing:
      raw?.closing_balance_microusd === undefined
        ? (days[days.length - 1]?.closing ?? opening)
        : usd(raw.closing_balance_microusd),
    days,
    movements,
    opening,
    otherCount: num(raw?.other_count),
    others: usd(raw?.other_microusd),
    reversals: num(raw?.reversal_count),
    topupCount: num(raw?.topup_count),
    topups: usd(raw?.topup_microusd),
    truncated: raw?.events_truncated === true,
    usage: usd(raw?.usage_microusd),
    usageDays: num(raw?.usage_days),
  };
};

const two = (value: number) => String(value).padStart(2, '0');
export const localDay = (unix: number) => {
  const date = new Date(unix * 1000);
  return `${date.getFullYear()}-${two(date.getMonth() + 1)}-${two(date.getDate())}`;
};
export const localTime = (unix: number) => {
  const date = new Date(unix * 1000);
  return `${two(date.getHours())}:${two(date.getMinutes())}`;
};

/* Below a cent nothing is listed: a statement in cents has no row for it. */
const MICRO = 1_000_000;
const micros = (value: number) => Math.round(value * MICRO);

/** The statement rows of one ledger, oldest first. `day` maps a movement's
 *  time to the ledger's day (the reader's zone by default). */
export const statementRows = (
  ledger: Ledger,
  day: (unix: number) => string = localDay,
  time: (unix: number) => string = localTime,
): StatementRow[] => {
  if (ledger.truncated) throw new Error('Incomplete wallet statement');
  const rows: StatementRow[] = [];
  const byDay = new Map<string, LedgerMovement[]>();
  for (const movement of ledger.movements) {
    const key = day(movement.at);
    byDay.set(key, [...(byDay.get(key) ?? []), movement]);
  }
  const dates = [
    ...new Set([...ledger.days.map((item) => item.date), ...byDay.keys()]),
  ].sort();
  const closingOf = new Map(ledger.days.map((item) => [item.date, item]));
  let balance = ledger.opening;
  for (const date of dates) {
    const moves = (byDay.get(date) ?? []).sort((a, b) => a.at - b.at);
    const close =
      closingOf.get(date)?.closing ?? moves[moves.length - 1]?.after ?? balance;
    let start = '00:00';
    const usage = (to: number, part: StatementRow['part'], end: string) => {
      const delta = (micros(to) - micros(balance)) / MICRO;
      if (delta !== 0)
        rows.push({
          interval: { start, end },
          balance: to,
          before: balance,
          day: date,
          delta,
          key: `spend:${date}:${rows.length}`,
          kind: 'spend',
          part,
          time: '',
        });
      start = end;
      balance = to;
    };
    moves.forEach((movement, index) => {
      const before = (micros(movement.after) - micros(movement.delta)) / MICRO;
      usage(before, index === 0 ? 'before' : 'between', time(movement.at));
      rows.push({
        balance: movement.after,
        before,
        day: date,
        delta: movement.delta,
        key: movement.id || `move:${rows.length}`,
        kind: movement.kind,
        movement,
        part: 'day',
        time: time(movement.at),
      });
      balance = movement.after;
    });
    usage(close, moves.length ? 'after' : 'day', '24:00');
  }
  return rows;
};

export type StatementCutoff = { day: string; time: string } | null;

export const statementTime = (row: StatementRow, live: StatementCutoff) => {
  if (!row.interval) return `${row.day} ${row.time}`;
  const { start, end } = row.interval;
  const until = end === '24:00' && live?.day === row.day ? live.time : end;
  return `${row.day} ${start}–${until}`;
};

export const isTopupKind = (kind: StatementKind) =>
  kind === 'topup' || kind === 'payment_reversal';
export const isOtherKind = (kind: StatementKind) =>
  kind === 'bonus' || kind === 'adjustment';

/** Totals over a slice of rows, for a print range cut inside a ledger. */
export const summarizeRows = (rows: StatementRow[], opening: number) => {
  const sum = (pick: (row: StatementRow) => boolean) =>
    rows.filter(pick).reduce((total, row) => total + micros(row.delta), 0) /
    MICRO;
  return {
    closing: rows[rows.length - 1]?.balance ?? opening,
    opening: rows[0]?.before ?? opening,
    otherCount: rows.filter((row) => isOtherKind(row.kind)).length,
    others: sum((row) => isOtherKind(row.kind)),
    reversals: rows.filter((row) => row.kind === 'payment_reversal').length,
    topupCount: rows.filter((row) => row.kind === 'topup').length,
    topups: sum((row) => isTopupKind(row.kind)),
    usage: -sum((row) => row.kind === 'spend'),
    usageDays: new Set(
      rows.filter((row) => row.kind === 'spend').map((row) => row.day),
    ).size,
  };
};

/* ------------------------------------------------------------ the months */

export type StatementMonth = {
  key: string;
  opening: number;
  closing: number;
  topups: number;
  topupCount: number;
  reversals: number;
  others: number;
  otherCount: number;
  usage: number;
  usageDays: number;
  rows: StatementRow[];
  live: boolean;
};

/** Cuts a ledger that spans several months into those months, oldest
 *  first. Months before the first movement are dropped. */
export const splitMonths = (
  ledger: Ledger,
  months: string[],
  current: string,
  rows = statementRows(ledger),
): StatementMonth[] => {
  let opening = ledger.opening;
  return [...months].sort().map((key) => {
    const own = rows.filter((row) => row.day.startsWith(`${key}-`));
    const summary = summarizeRows(own, opening);
    const month = { ...summary, key, live: key === current, rows: own };
    opening = summary.closing;
    return month;
  });
};

/** Drops leading months in which nothing ever happened (a new account). */
export const activeMonths = (months: StatementMonth[]) => {
  const first = months.findIndex(
    (month) => month.rows.length > 0 || month.opening !== 0,
  );
  return first < 0 ? [] : months.slice(first);
};
