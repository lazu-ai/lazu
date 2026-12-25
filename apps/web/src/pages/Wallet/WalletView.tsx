/* 钱包 (brand/console.md, wallet): the balance and the top-up side by side,
 * the recent balance records under them, and the statements on their own
 * page. Both wallets (the account's and a project's) draw it; each brings
 * its own data, payments and auto top-up. Every record opens one centered
 * dialog that stands alone as evidence: who, when, how much, the balance
 * before and after, and the document numbers. */
import { useQuery } from '@tanstack/react-query';
import { FileText, X } from 'lucide-react';
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import { useMovementBalance, zoneLabel } from './walletData';
import { localDay, localTime, type Ledger } from './walletStatement';
import { useSwitchAccount } from '../../components/layout/useSignOut';
import { Button } from '../../components/ui/button';
import { Modal } from '../../components/ui/modal';
import { PendingValue } from '../../components/ui/pending';
import { topupPresetsWithin } from '../../components/ui/topup-bar';
import { paymentDocumentPath } from '../../features/projects/paymentDocument';
import {
  accountPaymentQueryOptions,
  type TopupRecordData,
} from '../../features/projects/paymentRecord';
import type { TFunction } from 'i18next';
import type { ReactNode } from 'react';
import './wallet.css';

export const NS = 'page.console.wallet.view';
const PRESETS = [10, 20, 50, 100, 500] as const;
const DEFAULT_AMOUNT = 20;

export const usd = (value: number) =>
  `$${Math.abs(value).toLocaleString('en-US', {
    maximumFractionDigits: value !== 0 && Math.abs(value) < 0.01 ? 6 : 2,
    minimumFractionDigits: 2,
  })}`;
const signed = (value: number) => `${value < 0 ? '−' : '+'}${usd(value)}`;
const whole = (value: number) => `$${value.toLocaleString('en-US')}`;

export const stamp = (unix: number) =>
  unix ? `${localDay(unix)} ${localTime(unix)}` : '—';

/** "Visa •••• 4242", 支付宝, 微信支付; a card label keeps its own words. */
const methodLabel = (raw: string, t: TFunction) => {
  const value = raw.trim();
  const key = value.toLowerCase();
  if (key === 'alipay') return t(`${NS}.methodName.alipay`);
  if (key === 'wechat_pay' || key === 'wxpay' || key === 'wechat')
    return t(`${NS}.methodName.wechat`);
  if (key === 'card') return t(`${NS}.methodName.card`);
  if (key === 'promotion') return t(`${NS}.methodName.promotion`);
  if (key === 'auto_reload') return t(`${NS}.auto.short`);
  if (!value || key === 'stripe') return 'Stripe';
  return value.replace(/·{3,4}|\.{3,4}|\*{3,4}/g, '••••');
};

/** Who the evidence is about: the name and the account ID. */
export type WalletAccount = { name: string; id: string };

/** "北辰实验室 · 账户 ID 1234567 · 截至 2026-12-21 14:32 UTC+8 · USD". */
export function WalletMeta({
  account,
  asOf,
}: {
  account: WalletAccount;
  /** Unix seconds; absent for a closed period. */
  asOf?: number;
}) {
  const { t } = useTranslation();
  return (
    <span className='wk-meta'>
      {account.name ? `${account.name} · ` : ''}
      {t(`${NS}.accountId`)} <span className='wk-mono'>{account.id}</span>
      {asOf ? (
        <>
          {' · '}
          {t(`${NS}.asOf`)} <span className='wk-mono'>{stamp(asOf)}</span>{' '}
          {zoneLabel()}
        </>
      ) : (
        ` · ${zoneLabel()}`
      )}
      {' · USD'}
    </span>
  );
}

/* --------------------------------------------------------------- notices */

export function WalletStop({ action }: { action?: ReactNode }) {
  const { t } = useTranslation();
  return (
    <div className='wk-band wk-band--alarm' role='alert'>
      <span className='wk-stop-tag'>STOP</span>
      <span className='wk-grow'>{t(`${NS}.stop`)}</span>
      {action}
    </div>
  );
}

/** The declined-card notice: what happened, then the two ways out. */
export function WalletAutoFailed({
  actions,
  body,
  title,
}: {
  actions: ReactNode;
  body: ReactNode;
  title: ReactNode;
}) {
  return (
    <div className='wk-band wk-band--alarm' role='alert'>
      <div className='wk-grow'>
        <b>{title}</b>
        <div className='wk-band__sub'>{body}</div>
      </div>
      <div className='wk-acts'>{actions}</div>
    </div>
  );
}

/* ------------------------------------------------------------ balance card */

type BalanceProps = {
  balanceUSD: number | null;
  pending: boolean;
  /** Paid before and now at zero. A new account's $0.00 stays neutral. */
  spent: boolean;
  /** Seven days of usage and this month's sums; null while they load. */
  summary: {
    week: Array<{ date: string; usage: number }>;
    monthTopups: number;
    monthUsage: number;
  } | null;
};

export function WalletBalance({
  balanceUSD,
  pending,
  spent,
  summary,
}: BalanceProps) {
  const { t } = useTranslation();
  const week = summary?.week ?? [];
  const max = Math.max(...week.map((day) => day.usage), 0);
  const total = week.reduce((sum, day) => sum + day.usage, 0);
  const last = week.length - 1;
  return (
    <section aria-labelledby='wk-balance-label' className='wk-card wk-balance'>
      <div>
        <div className='wk-label' id='wk-balance-label'>
          {t(`${NS}.balance`)}
        </div>
        <div className='wk-balance__value' data-spent={spent || undefined}>
          {pending || balanceUSD === null ? (
            <PendingValue chars={7} />
          ) : (
            <span className='js-wallet-balance'>
              {usd(Math.max(0, balanceUSD))}
            </span>
          )}
        </div>
        {spent ? (
          <div className='wk-balance__note'>{t(`${NS}.paused`)}</div>
        ) : null}
      </div>
      <div className='wk-hr' />
      <div className='wk-week'>
        <div className='wk-kv'>
          <div className='wk-kv__k'>{t(`${NS}.weekTotal`)}</div>
          <div className='wk-kv__v'>
            {summary === null ? (
              <PendingValue chars={8} />
            ) : total > 0 ? (
              usd(total)
            ) : (
              t(`${NS}.noSpend`)
            )}
          </div>
        </div>
        <div aria-label={t(`${NS}.week`)} className='wk-bars' role='group'>
          {week.map((day, index) => {
            const label = `${day.date.slice(5)}　${usd(day.usage)}`;
            return (
              <button
                aria-label={t(`${NS}.dayUsage`, {
                  amount: usd(day.usage),
                  day: day.date.slice(5),
                })}
                className='wk-bar'
                data-owns-chrome=''
                data-today={
                  index === last && day.usage > 0 ? 'true' : undefined
                }
                key={day.date}
                style={{
                  height: `${Math.max(4, max > 0 ? Math.round((day.usage / max) * 46) : 4)}px`,
                }}
                type='button'
              >
                <span className='wk-bar__tip'>{label}</span>
              </button>
            );
          })}
        </div>
      </div>
      <div className='wk-hr' />
      <div className='wk-kvs'>
        <div className='wk-kv'>
          <div className='wk-kv__k'>{t(`${NS}.monthTopups`)}</div>
          <div className='wk-kv__v'>
            {summary === null ? (
              <PendingValue chars={7} />
            ) : (
              usd(summary.monthTopups)
            )}
          </div>
        </div>
        <div className='wk-vr' />
        <div className='wk-kv'>
          <div className='wk-kv__k'>{t(`${NS}.monthUsage`)}</div>
          <div className='wk-kv__v'>
            {summary === null ? (
              <PendingValue chars={7} />
            ) : (
              usd(summary.monthUsage)
            )}
          </div>
        </div>
      </div>
    </section>
  );
}

/* -------------------------------------------------------------- top-up card */

type TopupProps = {
  balanceUSD: number | null;
  /* The extension's offer: a bonus on an amount, its line, a note. */
  bonusLabel?: (bonusUSD: number) => ReactNode;
  bonusUSD?: (amountUSD: number) => number;
  note?: ReactNode;
  /** No payment yet: the head says where the range starts. */
  first: boolean;
  /** Paid before and now at zero: the title asks for it now. */
  spent: boolean;
  max: number;
  min: number;
  /** A second payment method to pick; one method shows as text. */
  methods?: ReactNode;
  /** 账单信息 · 管理, where the wallet has a billing portal. */
  billing?: ReactNode;
  /** 自动充值 · …, where the wallet has auto top-up. */
  auto?: { label: ReactNode; value: ReactNode } | null;
  onPay: (amountUSD: number) => void;
  paying: boolean;
  /** The amount last taken to checkout, when one is remembered. */
  remembered?: number;
};

export function WalletTopup({
  auto,
  balanceUSD,
  billing,
  bonusLabel,
  bonusUSD,
  first,
  max,
  methods,
  min,
  note,
  onPay,
  paying,
  remembered,
  spent,
}: TopupProps) {
  const { t } = useTranslation();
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
  const after =
    amount === null || balanceUSD === null
      ? null
      : Math.max(0, balanceUSD) + amount + bonus;
  const pay = () => {
    if (amount !== null && !paying) onPay(amount);
  };

  return (
    <section aria-labelledby='wk-topup-title' className='wk-card wk-topup'>
      <div className='wk-topup__head'>
        <h2 className='wk-h2' id='wk-topup-title'>
          {spent ? t(`${NS}.topupNow`) : t(`${NS}.topup`)}
        </h2>
        {first ? (
          <span className='wk-topup__min'>
            {t(`${NS}.min`, { min: whole(min) })}
          </span>
        ) : null}
      </div>
      <div aria-labelledby='wk-topup-title' className='wk-tiles' role='group'>
        {presets.map((value) => (
          <button
            aria-pressed={preset === value}
            className='wk-tile'
            data-owns-chrome=''
            key={value}
            onClick={() => setPreset(value)}
            type='button'
          >
            {whole(value)}
          </button>
        ))}
        {custom ? (
          <label className='wk-tilefield' data-invalid={Boolean(error)}>
            <span aria-hidden='true'>$</span>
            <input
              aria-describedby={error ? 'wk-topup-error' : undefined}
              aria-invalid={error ? true : undefined}
              aria-label={t('page.console.wallet.topup.customField')}
              autoComplete='off'
              id='wallet-custom-amount'
              inputMode='numeric'
              onChange={(event) => setTyped(event.target.value.trim())}
              onKeyDown={(event) => {
                if (event.key === 'Enter') pay();
              }}
              placeholder={`${min}–${max}`}
              ref={field}
              value={typed}
            />
          </label>
        ) : (
          <button
            aria-pressed={false}
            className='wk-tile wk-tile--other'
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
        <p className='wk-error' id='wk-topup-error' role='alert'>
          {error}
        </p>
      ) : null}
      {bonusLabel && bonus > 0 ? (
        <p className='wk-offer'>{bonusLabel(bonus)}</p>
      ) : null}
      {note ? <p className='wk-offer'>{note}</p> : null}
      <div className='wk-rows'>
        <div className='wk-row'>
          <span>{t(`${NS}.method`)}</span>
          <span>{methods ?? t(`${NS}.methodValue`)}</span>
        </div>
        {billing ? (
          <div className='wk-row'>
            <span>{t(`${NS}.billing`)}</span>
            <span>{billing}</span>
          </div>
        ) : null}
        {auto ? (
          <div className='wk-row'>
            <span>{auto.label}</span>
            <span>{auto.value}</span>
          </div>
        ) : null}
      </div>
      <div className='wk-payfoot'>
        <div className='wk-hr' />
        <div className='wk-payfoot__line'>
          <div>
            <div className='wk-after__k'>{t(`${NS}.after`)}</div>
            <div className='wk-after__v'>
              {after === null ? '—' : usd(after)}
            </div>
          </div>
          <Button
            className='wk-pay'
            disabled={amount === null}
            loading={paying}
            onClick={pay}
            size='lg'
            variant='primary'
          >
            {paying
              ? t(`${NS}.paying`)
              : amount === null
                ? t('page.console.wallet.topup.payEmpty')
                : t(`${NS}.pay`, { amount: usd(amount) })}
          </Button>
        </div>
      </div>
    </section>
  );
}

/** The card that stands in for top-up where this deployment sells none. */
export function WalletTopupUnavailable({ action }: { action: ReactNode }) {
  const { t } = useTranslation();
  return (
    <section className='wk-card wk-topup wk-topup--off'>
      <h2 className='wk-h2'>
        {t('page.console.topup.recharge.unavailableTitle', {
          defaultValue: '在线充值还没开通',
        })}
      </h2>
      <p>
        {t('page.console.topup.recharge.unavailableBody', {
          defaultValue:
            '这个站点还没有配置支付方式。联系我们，确认后会为你的账户开通，余额照常可用。',
        })}
      </p>
      {action}
    </section>
  );
}

/* ----------------------------------------------------------------- records */

export type WalletRow = {
  id: string;
  /** Unix seconds: paid at, or opened at while unpaid. */
  when: number;
  method: string;
  /** An auto top-up, said in the type. */
  auto?: boolean;
  /** What the order asked for. */
  paidUSD: number;
  /** What reached the balance; null when nothing did. */
  creditUSD: number | null;
  status: 'paid' | 'pending' | 'expired' | 'canceled' | 'failed';
  /** A ready invoice, a paid one without, or nothing to say. */
  invoice: { number: string; href: string } | 'none' | 'pending' | null;
  receiptHref: string | null;
  highlight?: boolean;
};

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

export type WalletLine =
  | { type: 'topup'; row: WalletRow }
  | { type: 'event'; row: WalletEventRow };

type RecordFilter = 'all' | 'topup' | 'other';

const STATUS_DOT: Record<WalletRow['status'], string> = {
  canceled: '',
  expired: '',
  failed: 'bad',
  paid: 'ok',
  pending: 'warn',
};

/* One external document link, opened in a new tab. */
function DocLink({ children, href }: { children: ReactNode; href: string }) {
  return (
    <a className='wk-link' href={href} rel='noreferrer' target='_blank'>
      {children} ↗
    </a>
  );
}

function InvoiceCell({ row }: { row: WalletRow }) {
  const { t } = useTranslation();
  const invoice = row.invoice;
  if (invoice && typeof invoice === 'object')
    return (
      <DocLink href={invoice.href}>
        <span className='wk-mono'>{invoice.number}</span>
      </DocLink>
    );
  if (invoice === 'pending')
    return <span className='wk-faint'>{t(`${NS}.invoicePending`)}</span>;
  if (invoice === 'none')
    return <span className='wk-faint'>{t(`${NS}.noInvoice`)}</span>;
  return null;
}

type PendingActions = {
  /** The order's own checkout, when it can still be paid. */
  resume?: (id: string) => void;
  /** Asks before withdrawing the order. */
  cancel?: (id: string) => void;
};

function DocsCell({
  actions,
  line,
}: {
  actions?: PendingActions;
  line: WalletLine;
}) {
  const { t } = useTranslation();
  if (line.type === 'event') return <span className='wk-faint'>—</span>;
  const row = line.row;
  if (row.status === 'pending' && (actions?.resume || actions?.cancel))
    return (
      <span className='wk-docs wk-docs--pending'>
        {actions.resume ? (
          <button
            className='wk-link'
            data-owns-chrome=''
            onClick={() => actions.resume?.(row.id)}
            type='button'
          >
            {t(`${NS}.continuePay`)}
          </button>
        ) : null}
        {actions.cancel ? (
          <button
            className='wk-link'
            data-owns-chrome=''
            onClick={() => actions.cancel?.(row.id)}
            type='button'
          >
            {t(`${NS}.cancel`)}
          </button>
        ) : null}
      </span>
    );
  if (row.status !== 'paid' || (!row.invoice && !row.receiptHref))
    return <span className='wk-faint'>—</span>;
  return (
    <span className='wk-docs'>
      <InvoiceCell row={row} />
      {row.receiptHref ? (
        <DocLink href={row.receiptHref}>Receipt</DocLink>
      ) : null}
    </span>
  );
}

const kindLabel = (t: TFunction, kind: string) => t(`${NS}.kind.${kind}`);

const topupType = (t: TFunction, row: WalletRow) =>
  `${t(`${NS}.kind.topup`)} · ${
    row.auto ? t(`${NS}.auto.short`) : methodLabel(row.method, t)
  }`;

function lineCells(
  line: WalletLine,
  t: TFunction,
  onOpen: (line: WalletLine) => void,
) {
  const when = (
    <span className='wk-mono wk-muted'>{stamp(line.row.when).slice(5)}</span>
  );
  if (line.type === 'event') {
    const row = line.row;
    return {
      amount: (
        <span className='wk-amt wk-amt--pos'>{signed(row.deltaUSD)}</span>
      ),
      status: (
        <span className='wk-dot' data-tone={row.deltaUSD < 0 ? '' : 'ok'}>
          {t(row.deltaUSD < 0 ? `${NS}.status.debited` : `${NS}.status.paid`)}
        </span>
      ),
      type: (
        <button
          className='wk-typebtn'
          data-owns-chrome=''
          onClick={() => onOpen(line)}
          type='button'
        >
          <span className='wk-chip'>{kindLabel(t, row.kind)}</span> {row.note}
        </button>
      ),
      when,
    };
  }
  const row = line.row;
  return {
    amount:
      row.creditUSD === null ? (
        <span className='wk-amt wk-amt--none'>{usd(row.paidUSD)}</span>
      ) : (
        <span className='wk-amt wk-amt--pos'>+{usd(row.creditUSD)}</span>
      ),
    status: (
      <span className='wk-dot' data-tone={STATUS_DOT[row.status]}>
        {t(`${NS}.status.${row.status}`)}
      </span>
    ),
    type: (
      <button
        className='wk-typebtn'
        data-owns-chrome=''
        onClick={() => onOpen(line)}
        type='button'
      >
        {topupType(t, row)}
      </button>
    ),
    when,
  };
}

type RecordsProps = {
  lines: WalletLine[];
  /** The list could not be read; retry reads it again. */
  error?: string;
  loading: boolean;
  onRetry?: () => void;
  onOpen: (line: WalletLine) => void;
  pendingActions?: PendingActions;
  /** Where 对账单 goes. */
  statementsHref: string;
};

const RECENT = 5;

export function WalletRecords({
  error,
  lines,
  loading,
  onOpen,
  onRetry,
  pendingActions,
  statementsHref,
}: RecordsProps) {
  const { t } = useTranslation();
  const [filter, setFilter] = useState<RecordFilter>('all');
  const [showAll, setShowAll] = useState(false);
  const sorted = [...lines].sort((a, b) => b.row.when - a.row.when);
  const all = sorted.filter((line) =>
    filter === 'all'
      ? true
      : filter === 'topup'
        ? line.type === 'topup' || line.row.kind === 'payment_reversal'
        : line.type === 'event' && line.row.kind !== 'payment_reversal',
  );
  const list = showAll ? all : all.slice(0, RECENT);
  const rows = list.map((line) => ({
    cells: lineCells(line, t, onOpen),
    line,
  }));

  let body: ReactNode;
  if (loading)
    body = (
      <div aria-busy='true' className='wk-skeleton'>
        {[62, 48, 55].map((width) => (
          <div className='wk-skel' key={width} style={{ width: `${width}%` }} />
        ))}
      </div>
    );
  else if (error)
    body = (
      <div className='wk-empty'>
        {error}{' '}
        {onRetry ? (
          <button className='wk-link' onClick={onRetry} type='button'>
            {t('common.retry', { defaultValue: '重试' })}
          </button>
        ) : null}
      </div>
    );
  else if (!all.length)
    body = (
      <div className='wk-empty'>
        <b>{t(lines.length ? `${NS}.emptyFilter` : `${NS}.empty`)}</b>
      </div>
    );
  else
    body = (
      <>
        <table className='wk-table wk-table--records'>
          <thead>
            <tr>
              <th scope='col' style={{ width: '14%' }}>
                {t(`${NS}.col.time`)}
              </th>
              <th scope='col' style={{ width: '34%' }}>
                {t(`${NS}.col.type`)}
              </th>
              <th className='wk-r' scope='col' style={{ width: '14%' }}>
                {t(`${NS}.col.amount`)}
              </th>
              <th scope='col' style={{ width: '15%' }}>
                {t(`${NS}.col.status`)}
              </th>
              <th className='wk-r' scope='col' style={{ width: '23%' }}>
                {t(`${NS}.col.docs`)}
              </th>
            </tr>
          </thead>
          <tbody>
            {rows.map(({ cells, line }) => (
              <tr
                data-highlight={
                  line.type === 'topup' && line.row.highlight
                    ? 'true'
                    : undefined
                }
                key={`${line.type}:${line.row.id}`}
              >
                <td>{cells.when}</td>
                <td>{cells.type}</td>
                <td className='wk-r'>{cells.amount}</td>
                <td>{cells.status}</td>
                <td className='wk-r'>
                  <DocsCell actions={pendingActions} line={line} />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        <div className='wk-pcards'>
          {rows.map(({ cells, line }) => (
            <div
              className='wk-pcard'
              data-highlight={
                line.type === 'topup' && line.row.highlight ? 'true' : undefined
              }
              key={`${line.type}:${line.row.id}`}
            >
              <div>
                <b>
                  {line.type === 'topup' ? (
                    cells.type
                  ) : (
                    <button
                      className='wk-typebtn'
                      data-owns-chrome=''
                      onClick={() => onOpen(line)}
                      type='button'
                    >
                      {kindLabel(t, line.row.kind)}
                    </button>
                  )}
                </b>
                {cells.amount}
              </div>
              <div>
                {cells.when}
                {cells.status}
              </div>
              {line.type === 'event' && line.row.note ? (
                <div className='wk-muted'>{line.row.note}</div>
              ) : null}
              {line.type === 'topup' &&
              (line.row.status === 'pending' ||
                (line.row.status === 'paid' &&
                  (line.row.invoice || line.row.receiptHref))) ? (
                <div>
                  <DocsCell actions={pendingActions} line={line} />
                </div>
              ) : null}
            </div>
          ))}
        </div>
        {all.length > RECENT ? (
          <div className='wk-recfoot'>
            <span>{t(`${NS}.span`, { n: all.length })}</span>
            {showAll ? null : (
              <button
                className='wk-link'
                onClick={() => setShowAll(true)}
                type='button'
              >
                {t(`${NS}.showAll`, { n: all.length })}
              </button>
            )}
          </div>
        ) : null}
      </>
    );

  return (
    <section aria-labelledby='wk-records-title' className='wk-card wk-rec'>
      <div className='wk-rechead'>
        <div>
          <h2 className='wk-h2' id='wk-records-title'>
            {t(`${NS}.records`)}
          </h2>
          {lines.length ? (
            <span
              aria-label={t(`${NS}.filter.label`)}
              className='wk-seg'
              role='group'
            >
              {(['all', 'topup', 'other'] as const).map((key) => (
                <button
                  aria-pressed={filter === key}
                  data-owns-chrome=''
                  key={key}
                  onClick={() => setFilter(key)}
                  type='button'
                >
                  {t(`${NS}.filter.${key}`)}
                </button>
              ))}
            </span>
          ) : null}
        </div>
        <Button
          nativeButton={false}
          render={<Link to={statementsHref} />}
          variant='secondary'
        >
          <FileText aria-hidden='true' size={15} />
          {t(`${NS}.statements`)}
        </Button>
      </div>
      {body}
    </section>
  );
}

/* ------------------------------------------------------- pinned payment */

const POLL_MS = 3_000;
/* After this long the band stops asking and says the order is unpaid. */
const POLL_BUDGET_S = 120;

const isFinal = (record: TopupRecordData | undefined) =>
  Boolean(record) && record!.payment_status !== 'pending';

const lookupStatus = (error: unknown) => {
  const status = (error as { response?: { status?: number } } | null)?.response
    ?.status;
  return typeof status === 'number' ? status : undefined;
};

const perUSD = (micro: number | undefined | null) =>
  Number(micro || 0) / 1_000_000;

/** The payment the Stripe return or a payment e-mail points at, pinned
 *  above the cards: confirming, landed (with the balance before and
 *  after), or not paid. */
export function WalletPinned({
  onCancel,
  onClose,
  onOpen,
  onResume,
  projectId,
  topupId,
}: {
  topupId: string;
  /** Whose ledger the balance before and after is read from. */
  projectId?: string;
  onClose: () => void;
  onOpen: (id: string) => void;
  onCancel?: (id: string) => void;
  onResume?: (id: string) => void;
}) {
  const { t } = useTranslation();
  const [startedAt] = useState(() => Date.now());
  const { switchAccount, switching } = useSwitchAccount();
  const payment = useQuery({
    ...accountPaymentQueryOptions(topupId),
    refetchInterval: (query) => {
      if ((Date.now() - startedAt) / 1000 >= POLL_BUDGET_S) return false;
      if (query.state.error)
        return lookupStatus(query.state.error) === 404 ? false : POLL_MS;
      return isFinal(query.state.data) ? false : POLL_MS;
    },
  });
  const landed =
    payment.data?.payment_status === 'paid'
      ? payment.data.paid_at || payment.data.created_at
      : null;
  const change = useMovementBalance(landed, topupBalance(topupId), projectId);
  const close = (
    <button
      aria-label={t('page.console.wallet.record.close')}
      className='wk-iconbtn'
      data-owns-chrome=''
      onClick={onClose}
      type='button'
    >
      <X aria-hidden='true' size={16} />
    </button>
  );
  if (payment.isError) {
    const missing = lookupStatus(payment.error) === 404;
    return (
      <div className='wk-band' role='status'>
        <div className='wk-grow'>
          {t(
            missing
              ? 'page.console.wallet.record.missing'
              : 'page.console.wallet.record.unavailable',
          )}
        </div>
        <div className='wk-acts'>
          {missing ? (
            <Button
              disabled={switching}
              onClick={() => void switchAccount()}
              size='sm'
              variant='secondary'
            >
              {t(
                switching
                  ? 'page.console.wallet.record.switching'
                  : 'page.console.wallet.record.switchAccount',
              )}
            </Button>
          ) : (
            <Button
              onClick={() => void payment.refetch()}
              size='sm'
              variant='secondary'
            >
              {t('page.console.wallet.record.retry')}
            </Button>
          )}
          {close}
        </div>
      </div>
    );
  }
  const record = payment.data;
  const exhausted = (Date.now() - startedAt) / 1000 >= POLL_BUDGET_S;
  if (!record || (record.payment_status === 'pending' && !exhausted))
    return (
      <div aria-live='polite' className='wk-band' role='status'>
        <span className='wk-spin' />
        <div className='wk-grow'>
          <b>{t('page.console.wallet.record.confirming')}</b>
          <div className='wk-band__sub'>
            {t('page.console.wallet.record.confirmingHint')}
          </div>
        </div>
        {record ? (
          <span className='wk-band__amt'>
            {usd(perUSD(record.order_amount_microusd))}
          </span>
        ) : null}
      </div>
    );
  if (record.payment_status === 'paid') {
    return (
      <div aria-live='polite' className='wk-band' role='status'>
        <span className='wk-dot' data-tone='ok' />
        <div className='wk-grow'>
          <span className='wk-band__amt'>
            +{usd(perUSD(record.credited_microusd))}
          </span>
          {'　'}
          {t(`${NS}.status.paid`)}
          {change ? (
            <div className='wk-band__sub'>
              {t(`${NS}.pinned.balance`)}{' '}
              <span className='wk-mono'>{usd(change.before)}</span> →{' '}
              <span className='wk-mono wk-ink'>{usd(change.after)}</span>
            </div>
          ) : null}
        </div>
        <div className='wk-acts'>
          <Button
            onClick={() => onOpen(record.id)}
            size='sm'
            variant='secondary'
          >
            {t(`${NS}.pinned.view`)}
          </Button>
          {close}
        </div>
      </div>
    );
  }
  const amount = usd(perUSD(record.order_amount_microusd));
  if (record.payment_status === 'pending')
    return (
      <div className='wk-band' role='status'>
        <span className='wk-dot' data-tone='warn' />
        <div className='wk-grow'>
          <b>{t(`${NS}.pinned.unpaid`)}</b>
          <div className='wk-band__sub'>
            {t(`${NS}.pinned.unpaidSub`, { amount })}
          </div>
        </div>
        <div className='wk-acts'>
          {onCancel ? (
            <Button
              onClick={() => onCancel(record.id)}
              size='sm'
              variant='secondary'
            >
              {t(`${NS}.cancelOrder`)}
            </Button>
          ) : null}
          {onResume ? (
            <Button
              onClick={() => onResume(record.id)}
              size='sm'
              variant='secondary'
            >
              {t(`${NS}.continuePay`)}
            </Button>
          ) : null}
          {close}
        </div>
      </div>
    );
  return (
    <div className='wk-band' role='status'>
      <span className='wk-dot' />
      <div className='wk-grow'>
        <b>{t(`${NS}.status.${statusOf(record.payment_status)}`)}</b>
        <div className='wk-band__sub'>
          <span className='wk-mono'>{amount}</span>
        </div>
      </div>
      {close}
    </div>
  );
}

const statusOf = (status: string): WalletRow['status'] =>
  status === 'paid'
    ? 'paid'
    : status === 'pending'
      ? 'pending'
      : status === 'expired'
        ? 'expired'
        : status === 'canceled' || status === 'cancelled'
          ? 'canceled'
          : 'failed';

/* ------------------------------------------------------------ the record */

/** What one record dialog shows: a payment by id, or a movement. */
export type WalletRecordTarget =
  | { type: 'topup'; id: string }
  | { type: 'event'; row: WalletEventRow };

/** The balance before and after a payment, from the ledger of its day. */
const topupBalance =
  (topupId: string) =>
  (ledger: Ledger): { before: number; after: number } | null => {
    const move = ledger.movements.find(
      (item) => item.kind === 'topup' && item.topUpId === topupId,
    );
    return move ? { after: move.after, before: move.after - move.delta } : null;
  };

const eventBalance =
  (id: string) =>
  (ledger: Ledger): { before: number; after: number } | null => {
    const move = ledger.movements.find((item) => item.id === id);
    return move ? { after: move.after, before: move.after - move.delta } : null;
  };

function Fact({ k, v }: { k: ReactNode; v: ReactNode }) {
  return (
    <div className='wk-row'>
      <span>{k}</span>
      <span>{v}</span>
    </div>
  );
}

function BalanceChange({
  change,
  word,
}: {
  change: { before: number; after: number } | null;
  word: 'topup' | 'change';
}) {
  const { t } = useTranslation();
  if (!change) return null;
  return (
    <div className='wk-change'>
      <div className='wk-kv'>
        <div className='wk-kv__k'>{t(`${NS}.record.before.${word}`)}</div>
        <div className='wk-kv__v'>{usd(change.before)}</div>
      </div>
      <span aria-hidden='true' className='wk-change__arrow'>
        →
      </span>
      <div className='wk-kv'>
        <div className='wk-kv__k'>{t(`${NS}.record.after.${word}`)}</div>
        <div className='wk-kv__v'>{usd(change.after)}</div>
      </div>
    </div>
  );
}

type ReceiptProps = {
  account: WalletAccount;
  target: WalletRecordTarget;
  /** The printed page leaves out the account line and the links. */
  forPrint?: boolean;
  projectId?: string;
};

/** The body of one record, as the dialog and the printed page draw it. */
export function WalletReceipt({
  account,
  forPrint = false,
  projectId,
  target,
}: ReceiptProps) {
  const { t } = useTranslation();
  const payment = useQuery({
    ...accountPaymentQueryOptions(target.type === 'topup' ? target.id : ''),
    enabled: target.type === 'topup',
  });
  const record = payment.data;
  const paid = record?.payment_status === 'paid';
  const at =
    target.type === 'event'
      ? target.row.when
      : paid
        ? record?.paid_at || record?.created_at || 0
        : 0;
  const change = useMovementBalance(
    at || null,
    target.type === 'event'
      ? eventBalance(target.row.id)
      : topupBalance(target.type === 'topup' ? target.id : ''),
    projectId,
  );
  const accountLine = forPrint ? null : (
    <div className='wk-receipt__who'>
      {account.name ? `${account.name} · ` : ''}
      {t(`${NS}.accountId`)} <span className='wk-mono'>{account.id}</span>
    </div>
  );

  if (target.type === 'event') {
    const row = target.row;
    return (
      <div className='wk-receipt'>
        {accountLine}
        <div className='wk-receipt__head'>
          <div className='wk-big'>{signed(row.deltaUSD)}</div>
          <span className='wk-dot' data-tone={row.deltaUSD < 0 ? '' : 'ok'}>
            {t(row.deltaUSD < 0 ? `${NS}.status.debited` : `${NS}.status.paid`)}
          </span>
        </div>
        <BalanceChange change={change} word='change' />
        <div className='wk-facts'>
          <Fact
            k={t(`${NS}.record.time`)}
            v={
              <>
                <span className='wk-mono'>{stamp(row.when)}</span>{' '}
                {zoneLabel(new Date(row.when * 1000))}
              </>
            }
          />
          <Fact k={t(`${NS}.record.type`)} v={kindLabel(t, row.kind)} />
          {row.note ? <Fact k={t(`${NS}.record.note`)} v={row.note} /> : null}
          <Fact
            k={t(`${NS}.record.id`)}
            v={<span className='wk-mono'>{row.id}</span>}
          />
        </div>
      </div>
    );
  }

  if (payment.isError)
    return (
      <div className='wk-receipt'>
        <p className='wk-muted'>
          {t(
            lookupStatus(payment.error) === 404
              ? 'page.console.wallet.record.missing'
              : 'page.console.wallet.record.unavailable',
          )}
        </p>
      </div>
    );
  if (!record)
    return (
      <div aria-busy='true' className='wk-receipt'>
        {accountLine}
        <PendingValue chars={10} />
      </div>
    );
  const postedAt = at || record.created_at;
  const status = statusOf(record.payment_status);
  const invoiceReady = record.invoice_ready && Boolean(record.invoice_number);
  const invoicePending = record.invoice_status === 'pending';
  const project = record.project_id || projectId || '';
  const message =
    status === 'expired' || status === 'canceled' || status === 'failed'
      ? t(`page.console.wallet.record.${status}`)
      : '';
  return (
    <div className='wk-receipt'>
      {accountLine}
      <div className='wk-receipt__head'>
        <div className='wk-big'>
          {paid
            ? signed(perUSD(record.credited_microusd))
            : usd(perUSD(record.order_amount_microusd))}
        </div>
        <span className='wk-dot' data-tone={STATUS_DOT[status]}>
          {t(`${NS}.status.${status}`)}
        </span>
      </div>
      {message ? <p className='wk-receipt__msg'>{message}</p> : null}
      {paid ? <BalanceChange change={change} word='topup' /> : null}
      <div className='wk-facts'>
        <Fact
          k={t(`${NS}.record.${paid ? 'paidAt' : 'orderedAt'}`)}
          v={
            <>
              <span className='wk-mono'>{stamp(postedAt)}</span>{' '}
              {zoneLabel(new Date(postedAt * 1000))}
            </>
          }
        />
        <Fact
          k={t('page.console.wallet.record.paymentMethod')}
          v={methodLabel(record.payment_method, t)}
        />
        <Fact
          k={t(`${NS}.record.${paid ? 'paidAmount' : 'requested'}`)}
          v={
            <>
              <span className='wk-mono'>
                {usd(
                  perUSD(
                    paid
                      ? record.paid_amount_microusd
                      : record.order_amount_microusd,
                  ),
                )}
              </span>{' '}
              USD
            </>
          }
        />
        <Fact
          k={t('page.console.wallet.record.reference')}
          v={<span className='wk-mono'>{record.id}</span>}
        />
        {paid ? (
          <>
            <Fact
              k={t(`${NS}.record.invoiceNumber`)}
              v={
                invoiceReady ? (
                  <span className='wk-mono'>{record.invoice_number}</span>
                ) : invoicePending ? (
                  t(`${NS}.record.generating`)
                ) : (
                  t(`${NS}.record.noInvoice`)
                )
              }
            />
            <Fact
              k={t('page.console.wallet.record.billTo')}
              v={record.bill_to?.name || account.name || '—'}
            />
            <Fact
              k={t(`${NS}.record.provider`)}
              v={t(`${NS}.record.providerName`)}
            />
          </>
        ) : null}
      </div>
      {paid && !forPrint && project ? (
        <div className='wk-facts'>
          <Fact
            k='Receipt'
            v={
              record.receipt_ready ? (
                <DocLink
                  href={paymentDocumentPath(project, record.id, 'receipt')}
                >
                  {t(`${NS}.record.view`)}
                </DocLink>
              ) : (
                <span className='wk-muted'>
                  {t('page.console.wallet.record.receiptPending')}
                </span>
              )
            }
          />
          <Fact
            k='Invoice'
            v={
              invoiceReady ? (
                <span className='wk-docs'>
                  <DocLink
                    href={paymentDocumentPath(project, record.id, 'invoice')}
                  >
                    PDF
                  </DocLink>
                  <DocLink
                    href={paymentDocumentPath(
                      project,
                      record.id,
                      'invoice_page',
                    )}
                  >
                    {t(`${NS}.record.viewOnline`)}
                  </DocLink>
                </span>
              ) : (
                <span className='wk-muted'>
                  {invoicePending
                    ? t('page.console.wallet.record.invoicePending')
                    : t('page.console.wallet.record.invoiceLegacy')}
                </span>
              )
            }
          />
        </div>
      ) : null}
    </div>
  );
}

/** One record in a centered dialog; a full-screen sheet on a phone. */
export function WalletRecordDialog({
  account,
  onCancelOrder,
  onClose,
  onPrint,
  onResume,
  projectId,
  target,
}: {
  account: WalletAccount;
  target: WalletRecordTarget | null;
  onClose: () => void;
  onPrint: (target: WalletRecordTarget) => void;
  onCancelOrder?: (id: string) => void;
  onResume?: (id: string) => void;
  projectId?: string;
}) {
  const { t } = useTranslation();
  const payment = useQuery({
    ...accountPaymentQueryOptions(target?.type === 'topup' ? target.id : ''),
    enabled: target?.type === 'topup',
  });
  const pending = payment.data?.payment_status === 'pending';
  const done =
    target?.type === 'event' || payment.data?.payment_status === 'paid';
  const title = !target
    ? ''
    : target.type === 'topup'
      ? t('page.console.wallet.view.record.title')
      : kindLabel(t, target.row.kind);
  return (
    <Modal
      body={
        target ? (
          <WalletReceipt
            account={account}
            projectId={projectId}
            target={target}
          />
        ) : null
      }
      className='wk-dialog'
      footer={
        target ? (
          pending && target.type === 'topup' && (onCancelOrder || onResume) ? (
            <>
              {onCancelOrder ? (
                <Button
                  onClick={() => onCancelOrder(target.id)}
                  variant='secondary'
                >
                  {t(`${NS}.cancelOrder`)}
                </Button>
              ) : null}
              {onResume ? (
                <Button onClick={() => onResume(target.id)} variant='primary'>
                  {t(`${NS}.continuePay`)}
                </Button>
              ) : null}
            </>
          ) : (
            <>
              {done ? (
                <Button onClick={() => onPrint(target)} variant='secondary'>
                  {t(`${NS}.print`)}
                </Button>
              ) : null}
              <Button onClick={onClose} variant='secondary'>
                {t('page.console.wallet.record.close')}
              </Button>
            </>
          )
        ) : null
      }
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      open={target !== null}
      sheet='full'
      title={title}
    />
  );
}

/** Asks before withdrawing an unpaid order. */
export function WalletCancelDialog({
  amountUSD,
  busy,
  onClose,
  onConfirm,
  open,
}: {
  amountUSD: number | null;
  busy: boolean;
  onClose: () => void;
  onConfirm: () => void;
  open: boolean;
}) {
  const { t } = useTranslation();
  return (
    <Modal
      body={
        <p className='wk-confirm'>
          {t(`${NS}.cancelBody`, {
            amount: amountUSD === null ? '' : usd(amountUSD),
          })}
        </p>
      }
      busy={busy}
      className='wk-dialog wk-dialog--sm'
      footer={
        <>
          <Button disabled={busy} onClick={onClose} variant='secondary'>
            {t(`${NS}.keep`)}
          </Button>
          <Button loading={busy} onClick={onConfirm} variant='danger'>
            {t(`${NS}.cancelOrder`)}
          </Button>
        </>
      }
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
      open={open}
      sheet='full'
      title={t(`${NS}.cancelTitle`)}
    />
  );
}
