/* 钱包 (brand/console.md, wallet): one page of three cards. The balance with
 * how long it lasts at the last seven days' pace, those seven days as a line
 * and the auto top-up state; the amount tiles with the balance after paying;
 * the payments with their Invoice and Receipt and a month's statement as
 * CSV. With the balance spent, a STOP notice sits above all three. Both
 * wallets (the account's and a project's) draw it; each brings its own data
 * and its own auto top-up control. */
import { ChevronDown } from 'lucide-react';
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Badge } from '../../components/ui/badge';
import { Button } from '../../components/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '../../components/ui/dropdown-menu';
import { PendingValue } from '../../components/ui/pending';
import { topupPresetsWithin } from '../../components/ui/topup-bar';
import { useIsMobile } from '../../hooks/common/useIsMobile';
import type { TFunction } from 'i18next';
import type { ReactNode } from 'react';
import './wallet.css';

const NS = 'page.console.wallet.view';
const PRESETS = [10, 20, 50, 100, 500] as const;
const DEFAULT_AMOUNT = 20;

const usd = (value: number) =>
  `$${value.toLocaleString('en-US', {
    maximumFractionDigits: 2,
    minimumFractionDigits: 2,
  })}`;
const whole = (value: number) => `$${value.toLocaleString('en-US')}`;

/* ------------------------------------------------------------- the numbers */

/** Average daily spend over the seven days, zero days included. */
const weekAverage = (week: number[]) =>
  week.length ? week.reduce((sum, value) => sum + value, 0) / 7 : 0;

/** Whole days the balance lasts at that pace; null without a pace. */
const daysLeft = (balance: number | null, average: number) =>
  balance !== null && balance > 0 && average > 0
    ? Math.floor(balance / average)
    : null;

/** "2–3" for 2.45 days, "4" for exactly four. */
const daySpan = (days: number) => {
  const low = Math.floor(days);
  const high = Math.ceil(days);
  return low === high ? String(low) : `${low}–${high}`;
};

/** "Visa •••• 4242", 支付宝, 微信支付; a card label keeps its own words. */
const methodLabel = (raw: string, t: TFunction) => {
  const value = raw.trim();
  const key = value.toLowerCase();
  if (key === 'alipay') return t(`${NS}.methodName.alipay`);
  if (key === 'wechat_pay' || key === 'wxpay' || key === 'wechat')
    return t(`${NS}.methodName.wechat`);
  if (key === 'card') return t(`${NS}.methodName.card`);
  if (!value || key === 'stripe' || key === 'auto_reload') return 'Stripe';
  return value.replace(/·{3,4}|\.{3,4}|\*{3,4}/g, '••••');
};

/* --------------------------------------------------------------- STOP band */

export function WalletStop({ action }: { action?: ReactNode }) {
  const { t } = useTranslation();
  return (
    <div className='wl-stop' role='alert'>
      <span className='wl-stop__tag'>STOP</span>
      <span className='wl-stop__text'>{t(`${NS}.stop`)}</span>
      {action}
    </div>
  );
}

/* ------------------------------------------------------------ balance card */

/** A seven-day line on a 280 × 42 box; a dashed rule before any spend. */
function WeekLine({ alarm, week }: { alarm: boolean; week: number[] }) {
  const max = Math.max(...week, 0);
  if (!week.length || max <= 0)
    return (
      <svg aria-hidden='true' className='wl-line' viewBox='0 0 280 42'>
        <line className='wl-line__none' x1='0' x2='280' y1='32' y2='32' />
      </svg>
    );
  const step = 272 / Math.max(1, week.length - 1);
  const points = week.map((value, index) => ({
    x: 4 + index * step,
    y: 36 - (value / max) * 28,
  }));
  /* A smooth line through the days: each joint's control points sit a
     third of the way to its neighbours, at the joint's own height. */
  const path = points
    .map((point, index) => {
      if (index === 0) return `M${point.x},${point.y}`;
      const previous = points[index - 1];
      const dx = (point.x - previous.x) / 3;
      return `C${previous.x + dx},${previous.y} ${point.x - dx},${point.y} ${point.x},${point.y}`;
    })
    .join(' ');
  const last = points[points.length - 1];
  return (
    <svg aria-hidden='true' className='wl-line' viewBox='0 0 280 42'>
      <path className='wl-line__path' d={path} />
      {alarm ? (
        <circle className='wl-line__dot' cx={last.x} cy={last.y} r='3' />
      ) : null}
    </svg>
  );
}

type BalanceProps = {
  balanceUSD: number | null;
  pending: boolean;
  /** Spend per day, oldest first; null while it loads. */
  week: number[] | null;
  /** The auto top-up state and its link; absent where there is none. */
  auto?: ReactNode;
  /** Paid before and now at zero. A new account's $0.00 stays neutral. */
  spent: boolean;
};

export function WalletBalance({
  auto,
  balanceUSD,
  pending,
  spent,
  week,
}: BalanceProps) {
  const { t } = useTranslation();
  const phone = useIsMobile();
  const average = weekAverage(week ?? []);
  const empty = balanceUSD !== null && balanceUSD <= 0;
  const left = daysLeft(balanceUSD, average);
  /* The phone has no room for the line, so its numbers join the sentence. */
  const sub =
    empty && average > 0
      ? t(`${NS}.paused`, { avg: usd(average) })
      : left !== null
        ? phone
          ? t(`${NS}.lastsPhone`, { avg: usd(average), n: left })
          : t(`${NS}.lasts`, { n: left })
        : t(`${NS}.forever`);
  return (
    <section
      aria-labelledby='wl-balance-label'
      className='wl-card wl-balance'
      data-auto={auto ? 'true' : undefined}
    >
      <div className='wl-balance__main'>
        <span className='wl-label' id='wl-balance-label'>
          {t(`${NS}.balance`)}
        </span>
        <p
          className='wl-balance__value'
          data-empty={spent ? 'true' : undefined}
        >
          {pending || balanceUSD === null ? (
            <PendingValue chars={7} />
          ) : (
            usd(Math.max(0, balanceUSD))
          )}
        </p>
        <p className='wl-cap'>{pending ? <PendingValue chars={14} /> : sub}</p>
      </div>
      <div className='wl-balance__week'>
        <div className='wl-balance__week-head'>
          <span>{t(`${NS}.week`)}</span>
          <span className='wl-mono'>
            {week === null ? (
              <PendingValue chars={8} />
            ) : average > 0 ? (
              t(`${NS}.average`, { avg: usd(average) })
            ) : (
              t(`${NS}.noSpend`)
            )}
          </span>
        </div>
        <WeekLine alarm={spent} week={week ?? []} />
      </div>
      {auto ? <div className='wl-balance__auto'>{auto}</div> : null}
    </section>
  );
}

/** 自动充值 · 关闭 and its link, for the balance card's right column. */
export function WalletAutoSummary({
  action,
  state,
}: {
  action?: ReactNode;
  state: 'off' | 'on' | 'paused' | 'unset';
}) {
  const { t } = useTranslation();
  return (
    <>
      <span className='wl-auto__state' data-state={state}>
        {t(`${NS}.auto.${state}`)}
      </span>
      {state === 'unset' && !action ? (
        <span className='wl-auto__hint'>{t(`${NS}.auto.afterFirst`)}</span>
      ) : (
        action
      )}
    </>
  );
}

/* -------------------------------------------------------------- top-up card */

type TopupProps = {
  balanceUSD: number | null;
  /* The extension's offer: a bonus on an amount, its line, a note. */
  bonusLabel?: (bonusUSD: number) => ReactNode;
  bonusUSD?: (amountUSD: number) => number;
  note?: ReactNode;
  /** Spend per day, oldest first, for "$50 约可用 2–3 天". */
  week: number[] | null;
  /** No payment yet: the head says where the range starts. */
  first: boolean;
  max: number;
  min: number;
  /** A second payment method to pick; one method shows as text. */
  methods?: ReactNode;
  /** A link beside the method, such as the billing portal. */
  methodExtra?: ReactNode;
  onPay: (amountUSD: number) => void;
  paying: boolean;
  /** The amount last taken to checkout, when one is remembered. */
  remembered?: number;
};

export function WalletTopup({
  balanceUSD,
  bonusLabel,
  bonusUSD,
  first,
  max,
  methodExtra,
  methods,
  min,
  note,
  onPay,
  paying,
  remembered,
  week,
}: TopupProps) {
  const { t } = useTranslation();
  const phone = useIsMobile();
  const presets = topupPresetsWithin(PRESETS, min, max);
  const fallback = presets.includes(DEFAULT_AMOUNT)
    ? DEFAULT_AMOUNT
    : presets[0];
  const opensTyped = remembered !== undefined && !presets.includes(remembered);
  /* null = 其他金额 is picked and its field is in charge. */
  const [preset, setPreset] = useState<number | null>(
    opensTyped ? null : (remembered ?? fallback),
  );
  const [typed, setTyped] = useState(opensTyped ? String(remembered) : '');
  const field = useRef<HTMLInputElement>(null);
  const custom = preset === null;
  const chosen = custom ? Number(typed) : preset;
  const error = !custom
    ? ''
    : typed === ''
      ? ''
      : !/^\d+$/.test(typed) || !Number.isSafeInteger(chosen)
        ? t('page.console.wallet.topup.errorWhole')
        : chosen < min
          ? t('page.console.wallet.topup.errorMin', { min: whole(min) })
          : chosen > max
            ? t('page.console.wallet.topup.errorMax', { max: whole(max) })
            : '';
  const amount = (custom && (typed === '' || error)) || !chosen ? null : chosen;
  const bonus = amount !== null && bonusUSD ? Math.max(0, bonusUSD(amount)) : 0;
  const empty = balanceUSD !== null && balanceUSD <= 0;
  const average = weekAverage(week ?? []);
  const after =
    amount === null || balanceUSD === null
      ? null
      : Math.max(0, balanceUSD) + amount + bonus;
  const hint = phone
    ? t(`${NS}.methodValue`)
    : first
      ? t(`${NS}.min`, { min: whole(min) })
      : empty && average > 0 && amount !== null
        ? t(`${NS}.amountLasts`, {
            amount: whole(amount),
            days: daySpan(amount / average),
          })
        : '';

  return (
    <section aria-labelledby='wl-topup-title' className='wl-card wl-topup'>
      <div className='wl-topup__head'>
        <h2 className='wl-h2' id='wl-topup-title'>
          {empty && !first ? t(`${NS}.topupNow`) : t(`${NS}.topup`)}
        </h2>
        {hint ? <span className='wl-cap'>{hint}</span> : null}
      </div>
      <div aria-labelledby='wl-topup-title' className='wl-tiles' role='group'>
        {presets.map((value) => (
          <button
            aria-pressed={preset === value}
            className='wl-tile'
            data-owns-chrome=''
            key={value}
            onClick={() => setPreset(value)}
            type='button'
          >
            {whole(value)}
          </button>
        ))}
        {custom ? (
          <label className='wl-tile wl-tile--field' data-on='true'>
            <span aria-hidden='true'>$</span>
            <input
              aria-describedby={error ? 'wl-topup-error' : undefined}
              aria-invalid={error ? true : undefined}
              aria-label={t('page.console.wallet.topup.customField')}
              autoComplete='off'
              id='wallet-custom-amount'
              inputMode='numeric'
              onChange={(event) => setTyped(event.target.value.trim())}
              placeholder={`${min}–${max}`}
              ref={field}
              value={typed}
            />
          </label>
        ) : (
          <button
            aria-pressed={false}
            className='wl-tile wl-tile--other'
            data-owns-chrome=''
            onClick={() => {
              setPreset(null);
              requestAnimationFrame(() => field.current?.focus());
            }}
            type='button'
          >
            {t(`${NS}.other`)}
          </button>
        )}
      </div>
      {error ? (
        <p className='wl-topup__error' id='wl-topup-error' role='alert'>
          {error}
        </p>
      ) : null}
      {bonus > 0 && bonusLabel ? (
        <p className='wl-cap'>{bonusLabel(bonus)}</p>
      ) : null}
      {note ? <p className='wl-cap'>{note}</p> : null}
      <div className='wl-topup__foot'>
        <div
          className='wl-topup__method'
          data-plain={methods || methodExtra ? undefined : 'true'}
        >
          <span className='wl-topup__method-label'>{t(`${NS}.method`)}</span>
          {methods ?? <span>{t(`${NS}.methodValue`)}</span>}
          {methodExtra}
        </div>
        <div className='wl-topup__pay'>
          <div className='wl-topup__after'>
            <span>{t(`${NS}.after`)}</span>
            <b className='wl-mono'>{after === null ? '—' : usd(after)}</b>
          </div>
          <Button
            className='wl-topup__button'
            disabled={amount === null}
            loading={paying}
            onClick={() => {
              if (amount !== null) onPay(amount);
            }}
            size='lg'
            variant='primary'
          >
            {amount === null
              ? t('page.console.wallet.topup.payEmpty')
              : t(`${NS}.pay`, { amount: usd(amount) })}
          </Button>
        </div>
      </div>
    </section>
  );
}

/* ----------------------------------------------------------------- records */

export type WalletRow = {
  id: string;
  /** Unix seconds: paid at, or opened at while unpaid. */
  when: number;
  method: string;
  /** What the order asked for. */
  paidUSD: number;
  /** What reached the balance; null when nothing did. */
  creditUSD: number | null;
  status: 'paid' | 'pending' | 'expired' | 'canceled' | 'failed';
  /** A ready invoice, a paid one without, or nothing to say. */
  invoice: { number: string; href: string } | 'none' | 'pending' | null;
  receiptHref: string | null;
  highlight?: boolean;
  /** A pending order's own buttons (continue paying, cancel). */
  actions?: ReactNode;
};

const stamp = (unix: number) => {
  if (!unix) return '—';
  const date = new Date(unix * 1000);
  const two = (value: number) => String(value).padStart(2, '0');
  return `${date.getFullYear()}-${two(date.getMonth() + 1)}-${two(date.getDate())} ${two(date.getHours())}:${two(date.getMinutes())}`;
};

function StatusText({ row }: { row: WalletRow }) {
  const { t } = useTranslation();
  return (
    <span className='wl-status' data-status={row.status}>
      {t(`${NS}.status.${row.status}`)}
    </span>
  );
}

function InvoiceCell({ row }: { row: WalletRow }) {
  const { t } = useTranslation();
  const invoice = row.invoice;
  if (invoice && typeof invoice === 'object')
    return (
      <a
        className='wl-doc'
        href={invoice.href}
        rel='noreferrer'
        target='_blank'
      >
        <span className='wl-mono'>{invoice.number}</span>
      </a>
    );
  if (invoice === 'none')
    return <span className='wl-faint'>{t(`${NS}.noInvoice`)}</span>;
  if (invoice === 'pending')
    return <span className='wl-faint'>{t(`${NS}.invoicePending`)}</span>;
  return <span className='wl-faint'>—</span>;
}

export type ExportMonth = { key: string; label: string };

export function WalletExport({
  months,
  onExport,
}: {
  months: ExportMonth[];
  onExport: (key: string) => void;
}) {
  const { t } = useTranslation();
  return (
    <DropdownMenu>
      <DropdownMenuTrigger>
        <Button
          className='wl-export'
          size='sm'
          type='button'
          variant='secondary'
        >
          {t(`${NS}.export`)}
          <ChevronDown aria-hidden='true' size={13} />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align='end' className='wl-export__menu'>
        <div className='wl-export__label'>{t(`${NS}.exportPick`)}</div>
        {months.map((month) => (
          <DropdownMenuItem
            className='wl-export__item'
            key={month.key}
            onSelect={() => onExport(month.key)}
          >
            <span>{month.label}</span>
            <span className='wl-export__csv'>CSV</span>
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** A balance movement that is not a payment: a platform adjustment, a
 *  bonus, or a reversed payment. */
export type WalletEventRow = {
  id: string;
  kind: 'adjustment' | 'bonus' | 'payment_reversal';
  /** Unix seconds. */
  when: number;
  /** Signed: what it added to or took from the balance. */
  deltaUSD: number;
  /** The sentence the row explains itself with; empty says nothing. */
  note: string;
};

type RecordFilter = 'all' | 'topup' | 'other';

type RecordLine =
  | { type: 'topup'; row: WalletRow }
  | { type: 'event'; row: WalletEventRow };

const signed = (value: number) =>
  `${value < 0 ? '−' : '+'}${usd(Math.abs(value))}`;

type RecordsProps = {
  rows: WalletRow[];
  /** Non-payment movements; given, the filter shows. */
  events?: WalletEventRow[];
  /** The list could not be read; retry reads it again. */
  error?: string;
  exporter?: ReactNode;
  loading: boolean;
  onRetry?: () => void;
  phone: boolean;
  total: number;
};

function TopupDocs({ row }: { row: WalletRow }) {
  if (row.actions) return <span className='wl-actions'>{row.actions}</span>;
  if (!row.invoice && !row.receiptHref)
    return <span className='wl-faint'>—</span>;
  return (
    <span className='wl-docs'>
      {row.invoice ? <InvoiceCell row={row} /> : null}
      {row.receiptHref ? (
        <a
          className='wl-doc'
          href={row.receiptHref}
          rel='noreferrer'
          target='_blank'
        >
          Receipt ↗
        </a>
      ) : null}
    </span>
  );
}

export function WalletRecords({
  error,
  events,
  exporter,
  loading,
  onRetry,
  phone,
  rows,
  total,
}: RecordsProps) {
  const { t } = useTranslation();
  const [filter, setFilter] = useState<RecordFilter>('all');
  const kindLabel = (kind: WalletEventRow['kind']) => t(`${NS}.kind.${kind}`);
  const eventStatus = (row: WalletEventRow) =>
    t(row.deltaUSD < 0 ? `${NS}.status.debited` : `${NS}.status.paid`);

  const lines: RecordLine[] = [
    ...(filter === 'other'
      ? []
      : rows.map((row) => ({ row, type: 'topup' as const }))),
    ...(events ?? [])
      .filter((row) =>
        filter === 'all'
          ? true
          : filter === 'topup'
            ? row.kind === 'payment_reversal'
            : row.kind !== 'payment_reversal',
      )
      .map((row) => ({ row, type: 'event' as const })),
  ].sort((a, b) => b.row.when - a.row.when);
  const reversals = (events ?? []).filter(
    (row) => row.kind === 'payment_reversal',
  ).length;
  const shown =
    filter === 'all'
      ? total + (events?.length ?? 0)
      : filter === 'topup'
        ? total + reversals
        : (events?.length ?? 0) - reversals;

  const count = loading ? (
    <PendingValue chars={5} />
  ) : (
    t(`${NS}.count`, { n: shown })
  );
  const filters = events ? (
    <span
      aria-label={t(`${NS}.filter.label`)}
      className='wl-seg wl-records__filter'
      role='group'
    >
      {(['all', 'topup', 'other'] as const).map((key) => (
        <button
          aria-pressed={filter === key}
          className='wl-seg__item'
          key={key}
          onClick={() => setFilter(key)}
          type='button'
        >
          {t(`${NS}.filter.${key}`)}
        </button>
      ))}
    </span>
  ) : null;
  const body = error ? (
    <p className='wl-records__note'>
      {error}{' '}
      {onRetry ? (
        <button className='wl-link' onClick={onRetry} type='button'>
          {t('common.retry', { defaultValue: '重试' })}
        </button>
      ) : null}
    </p>
  ) : loading ? (
    <p className='wl-records__note'>
      <PendingValue chars={18} />
    </p>
  ) : !lines.length ? (
    <div className='wl-records__empty'>
      <strong>{t(`${NS}.empty`)}</strong>
    </div>
  ) : null;

  if (phone)
    return (
      <section aria-labelledby='wl-records-title' className='wl-precords'>
        <div className='wl-precords__head'>
          <h2 className='wl-h2' id='wl-records-title'>
            {t(`${NS}.records`)}
          </h2>
          <span className='wl-cap wl-mono'>{count}</span>
        </div>
        {filters}
        {body ? <div className='wl-card'>{body}</div> : null}
        {lines.map((line) =>
          line.type === 'event' ? (
            <article className='wl-pcard' key={line.row.id}>
              <div className='wl-pcard__line'>
                <Badge variant='neutral'>{kindLabel(line.row.kind)}</Badge>
                <b className='wl-mono'>{signed(line.row.deltaUSD)}</b>
              </div>
              <div className='wl-pcard__line wl-pcard__sub'>
                <span className='wl-mono'>{stamp(line.row.when)}</span>
                <span>{eventStatus(line.row)}</span>
              </div>
              {line.row.note ? (
                <p className='wl-pcard__note'>{line.row.note}</p>
              ) : null}
            </article>
          ) : (
            <article
              className='wl-pcard'
              data-highlight={line.row.highlight ? 'true' : undefined}
              key={line.row.id}
            >
              <div className='wl-pcard__line'>
                <b>
                  {t(`${NS}.kind.topup`)} · {methodLabel(line.row.method, t)}
                </b>
                <b
                  className='wl-mono'
                  data-muted={line.row.creditUSD === null || undefined}
                >
                  {line.row.creditUSD === null
                    ? usd(line.row.paidUSD)
                    : `+${usd(line.row.creditUSD)}`}
                </b>
              </div>
              <div className='wl-pcard__line wl-pcard__sub'>
                <span className='wl-mono'>{stamp(line.row.when)}</span>
                <StatusText row={line.row} />
              </div>
              {line.row.actions ? (
                <div className='wl-pcard__actions'>{line.row.actions}</div>
              ) : line.row.invoice || line.row.receiptHref ? (
                <div className='wl-pcard__line wl-pcard__docs'>
                  <TopupDocs row={line.row} />
                </div>
              ) : null}
            </article>
          ),
        )}
      </section>
    );

  return (
    <section aria-labelledby='wl-records-title' className='wl-card wl-records'>
      <div className='wl-records__head'>
        <div className='wl-records__title'>
          <h2 className='wl-h2' id='wl-records-title'>
            {t(`${NS}.records`)}
          </h2>
          {filters}
        </div>
        <div className='wl-records__tools'>
          <span className='wl-cap wl-mono'>{count}</span>
          {lines.length ? exporter : null}
        </div>
      </div>
      {body ?? (
        <div className='wl-records__scroll'>
          <table className='wl-table'>
            <colgroup>
              {['time', 'type', 'amount', 'note', 'status', 'docs'].map(
                (key) => (
                  <col className={`wl-col wl-col--${key}`} key={key} />
                ),
              )}
            </colgroup>
            <thead>
              <tr>
                <th>{t(`${NS}.col.time`)}</th>
                <th>{t(`${NS}.col.type`)}</th>
                <th className='wl-r'>{t(`${NS}.col.amount`)}</th>
                <th>{t(`${NS}.col.note`)}</th>
                <th>{t(`${NS}.col.status`)}</th>
                <th className='wl-r'>{t(`${NS}.col.docs`)}</th>
              </tr>
            </thead>
            <tbody>
              {lines.map((line) =>
                line.type === 'event' ? (
                  <tr data-kind={line.row.kind} key={line.row.id}>
                    <td className='wl-mono wl-muted'>{stamp(line.row.when)}</td>
                    <td>
                      <Badge variant='neutral'>
                        {kindLabel(line.row.kind)}
                      </Badge>
                    </td>
                    <td className='wl-r wl-mono wl-amount'>
                      {signed(line.row.deltaUSD)}
                    </td>
                    <td className='wl-note wl-ink'>
                      {line.row.note || <span className='wl-faint'>—</span>}
                    </td>
                    <td>{eventStatus(line.row)}</td>
                    <td className='wl-r'>
                      <span className='wl-faint'>—</span>
                    </td>
                  </tr>
                ) : (
                  <tr
                    data-highlight={line.row.highlight ? 'true' : undefined}
                    data-kind='topup'
                    data-status={line.row.status}
                    key={line.row.id}
                  >
                    <td className='wl-mono wl-muted'>{stamp(line.row.when)}</td>
                    <td className='wl-ink'>
                      {t(`${NS}.kind.topup`)} ·{' '}
                      {methodLabel(line.row.method, t)}
                    </td>
                    <td className='wl-r wl-mono wl-amount'>
                      {line.row.creditUSD === null ? (
                        <span className='wl-faint'>
                          {usd(line.row.paidUSD)}
                        </span>
                      ) : (
                        `+${usd(line.row.creditUSD)}`
                      )}
                    </td>
                    <td className='wl-note wl-muted'>
                      {t(`${NS}.paidNote`, { amount: usd(line.row.paidUSD) })}
                    </td>
                    <td>
                      <StatusText row={line.row} />
                    </td>
                    <td className='wl-r'>
                      <TopupDocs row={line.row} />
                    </td>
                  </tr>
                ),
              )}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
