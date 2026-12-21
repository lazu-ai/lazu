/* The print view: a sheet of paper over the console, which the browser
 * prints or saves as PDF. Either one record (充值凭证 / 余额变动凭证) or a
 * span of the ledger (对账单): a whole month, the last 7 or 30 days, or
 * any days picked, with every movement or only top-ups and adjustments.
 * Opening and closing balances are those of the span itself. */
import dayjs from 'dayjs';
import { ChevronLeft, Download, Printer } from 'lucide-react';
import { useEffect, useMemo } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { statementCsv } from './statementCsv';
import {
  SNS,
  monthFull,
  movementText,
  rowKind,
  usageNote,
} from './statementText';
import { useLedger, useStatementSpan, zoneLabel } from './walletData';
import { eventRowFromMovement, useWalletScope } from './walletScope';
import { summarizeRows } from './walletStatement';
import {
  NS,
  WalletReceipt,
  signed,
  stamp,
  usd,
  type WalletRecordTarget,
} from './WalletView';
import { Button } from '../../components/ui/button';
import { PendingValue } from '../../components/ui/pending';
import { useStatus } from '../../context/Status';
import './wallet.css';

type Mode = 'month' | 'd7' | 'd30' | 'custom';
const MODES: Mode[] = ['month', 'd7', 'd30', 'custom'];
const ISO = /^\d{4}-\d{2}-\d{2}$/;

const useBrand = () => {
  const status = useStatus()?.status as { system_name?: string } | undefined;
  return status?.system_name || 'Lazu';
};

function Paper({
  children,
  small,
  title,
  sub,
}: {
  children: React.ReactNode;
  small?: boolean;
  title: string;
  sub?: string;
}) {
  const brand = useBrand();
  return (
    <article className='wk-paper' data-small={small || undefined}>
      <header>
        <div className='wk-paper__brand'>{brand}</div>
        <div className='wk-paper__title'>
          <h1>{title}</h1>
          {sub ? <div className='wk-paper__sub'>{sub}</div> : null}
        </div>
      </header>
      {children}
    </article>
  );
}

function Meta({ pairs }: { pairs: Array<[string, React.ReactNode]> }) {
  return (
    <div className='wk-pmeta'>
      {pairs.map(([key, value]) => (
        <div key={key}>
          <div className='wk-pmeta__k'>{key}</div>
          <div className='wk-pmeta__v'>{value}</div>
        </div>
      ))}
    </div>
  );
}

function Seg<T extends string>({
  label,
  onPick,
  options,
  value,
}: {
  label: string;
  onPick: (value: T) => void;
  options: Array<[T, string]>;
  value: T;
}) {
  return (
    <span aria-label={label} className='wk-seg' role='group'>
      {options.map(([key, text]) => (
        <button
          aria-pressed={value === key}
          data-owns-chrome=''
          key={key}
          onClick={() => onPick(key)}
          type='button'
        >
          {text}
        </button>
      ))}
    </span>
  );
}

export default function PrintPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [params, setParams] = useSearchParams();
  const scope = useWalletScope();
  const projectId = scope.loading ? undefined : scope.projectId;
  const back = params.get('back') === 'wallet' ? 'wallet' : 'statements';
  const recordId = params.get('record') || '';
  const movementId = params.get('movement') || '';
  const movementAt = Number(params.get('at') || 0);
  const isRecord = Boolean(recordId || movementId);
  const now = Math.floor(Date.now() / 1000);
  const today = dayjs.unix(now).format('YYYY-MM-DD');
  const mode = (MODES.find((value) => value === params.get('range')) ??
    'month') as Mode;
  const only = params.get('only') === 'credits' ? 'credits' : 'all';
  const monthKey = /^\d{4}-\d{2}$/.test(params.get('month') || '')
    ? params.get('month')!
    : dayjs.unix(now).format('YYYY-MM');
  const set = (patch: Record<string, string>) => {
    const next = new URLSearchParams(params);
    for (const [key, value] of Object.entries(patch)) next.set(key, value);
    setParams(next, { replace: true });
  };

  /* The span: a month runs to its last day or to today. */
  let from =
    params.get('from') ||
    dayjs.unix(now).subtract(6, 'day').format('YYYY-MM-DD');
  let to = params.get('to') || today;
  if (mode === 'month') {
    from = `${monthKey}-01`;
    const end = dayjs(from).endOf('month').format('YYYY-MM-DD');
    to = end > today ? today : end;
  }
  if (mode === 'd7') {
    from = dayjs.unix(now).subtract(6, 'day').format('YYYY-MM-DD');
    to = today;
  }
  if (mode === 'd30') {
    from = dayjs.unix(now).subtract(29, 'day').format('YYYY-MM-DD');
    to = today;
  }
  const rangeError =
    !ISO.test(from) || !ISO.test(to)
      ? t(`${SNS}.print.errorEmpty`)
      : from > to
        ? t(`${SNS}.print.errorOrder`)
        : dayjs(to).diff(dayjs(from), 'day') > 365
          ? t(`${SNS}.print.errorLong`)
          : '';
  const span = useMemo(
    () => (isRecord || rangeError ? null : { from, to }),
    [rangeError, from, isRecord, to],
  );
  const statement = useStatementSpan(span, projectId);
  const error =
    rangeError ||
    (statement.ledger?.truncated
      ? t(`${SNS}.truncated`)
      : statement.error
        ? t('common.error')
        : '');
  const live = to >= today;

  /* A movement printed alone: read its day to find it. */
  const movementDay = useMemo(
    () =>
      movementId && movementAt
        ? {
            end: dayjs.unix(movementAt).startOf('day').add(1, 'day').unix(),
            start: dayjs.unix(movementAt).startOf('day').unix(),
          }
        : null,
    [movementAt, movementId],
  );
  const movementLedger = useLedger(movementDay, projectId);
  const movement = movementLedger.data?.movements.find(
    (item) => item.id === movementId,
  );
  const target: WalletRecordTarget | null = recordId
    ? { id: recordId, type: 'topup' }
    : movement && eventRowFromMovement(movement, t)
      ? { row: eventRowFromMovement(movement, t)!, type: 'event' }
      : null;

  useEffect(() => {
    const root = document.documentElement;
    root.dataset.walletPrint = 'true';
    // Paper always prints light, whatever the console theme.
    let dark = false;
    const before = () => {
      dark = root.classList.contains('dark');
      root.classList.remove('dark');
    };
    const after = () => {
      if (dark) root.classList.add('dark');
    };
    window.addEventListener('beforeprint', before);
    window.addEventListener('afterprint', after);
    return () => {
      window.removeEventListener('beforeprint', before);
      window.removeEventListener('afterprint', after);
      delete root.dataset.walletPrint;
    };
  }, []);

  const liveNote = {
    day: today,
    time: dayjs.unix(now).format('HH:mm'),
  };
  const rows =
    statement.rows === null
      ? null
      : only === 'credits'
        ? statement.rows.filter((row) => row.kind !== 'spend')
        : statement.rows;
  const sums =
    statement.rows && statement.ledger
      ? summarizeRows(statement.rows, statement.ledger.opening)
      : null;
  const made: [string, React.ReactNode] = [
    t(`${SNS}.print.made`),
    <>
      <span className='wk-mono'>{stamp(now)}</span> {zoneLabel()}
    </>,
  ];
  const host = window.location.host;

  const bar = (
    <div className='wk-printbar'>
      <Button
        onClick={() =>
          navigate(
            back === 'wallet'
              ? '/console/wallet'
              : `/console/wallet/statements${mode === 'month' ? `?month=${monthKey}` : ''}`,
          )
        }
        variant='secondary'
      >
        <ChevronLeft aria-hidden='true' size={15} />
        {back === 'wallet'
          ? t('page.console.wallet.title')
          : t('page.console.wallet.statement.title')}
      </Button>
      <div className='wk-acts'>
        {isRecord || !statement.rows ? null : (
          <Button
            onClick={() =>
              statementCsv(
                `lazu-statement-${from}-${to}.csv`,
                rows ?? [],
                t,
                live ? liveNote : null,
              )
            }
            variant='secondary'
          >
            <Download aria-hidden='true' size={15} />
            CSV
          </Button>
        )}
        <Button
          disabled={isRecord ? !target : !!error || !statement.rows}
          onClick={() => window.print()}
          variant='primary'
        >
          <Printer aria-hidden='true' size={15} />
          {t(`${NS}.print`)}
        </Button>
      </div>
    </div>
  );

  let paper;
  if (isRecord) {
    paper = target ? (
      <Paper
        small
        title={t(
          target.type === 'topup'
            ? `${SNS}.print.topupVoucher`
            : `${SNS}.print.changeVoucher`,
        )}
      >
        <Meta
          pairs={[
            [t(`${SNS}.print.account`), scope.account.name || '—'],
            [
              t(`${NS}.accountId`),
              <span className='wk-mono' key='id'>
                {scope.account.id}
              </span>,
            ],
            made,
          ]}
        />
        <WalletReceipt
          account={scope.account}
          forPrint
          projectId={projectId}
          target={target}
        />
        <footer>
          <span>{t(`${SNS}.print.footer`, { host })}</span>
          <span>{t(`${SNS}.print.currency`)} USD</span>
        </footer>
      </Paper>
    ) : (
      <Paper small title={t(`${SNS}.print.changeVoucher`)}>
        {movementLedger.isPending ? (
          <PendingValue chars={12} />
        ) : (
          <p className='wk-muted'>{t('page.console.wallet.record.missing')}</p>
        )}
      </Paper>
    );
  } else {
    const title =
      mode === 'month'
        ? monthFull(t, monthKey)
        : t(`${SNS}.print.span`, { from, to });
    const opening = sums?.opening ?? statement.ledger?.opening ?? 0;
    const closing = sums?.closing ?? opening;
    paper = (
      <Paper
        sub={`${title}${mode === 'month' && live ? ` · ${t(`${SNS}.print.open`)}` : ''}`}
        title={t('page.console.wallet.statement.title')}
      >
        <Meta
          pairs={[
            [t(`${SNS}.print.account`), scope.account.name || '—'],
            [
              t(`${NS}.accountId`),
              <span className='wk-mono' key='id'>
                {scope.account.id}
              </span>,
            ],
            [t(`${SNS}.print.currency`), 'USD'],
            [
              t(`${SNS}.print.period`),
              <span key='period'>
                <span className='wk-mono'>{from}</span> {t(`${SNS}.print.to`)}{' '}
                <span className='wk-mono'>{to}</span>
              </span>,
            ],
            made,
            [t(`${NS}.record.provider`), t(`${NS}.record.providerName`)],
          ]}
        />
        {sums ? (
          <div className='wk-psum'>
            {(
              [
                [t(`${SNS}.opening`), `${from.slice(5)} 00:00`, usd(opening)],
                [
                  t(`${SNS}.topups`),
                  [
                    t(`${SNS}.count`, { n: sums.topupCount }),
                    sums.reversals
                      ? t(`${SNS}.reversed`, { n: sums.reversals })
                      : '',
                  ]
                    .filter(Boolean)
                    .join(' · '),
                  signed(sums.topups),
                ],
                [
                  t(`${SNS}.others`),
                  t(`${SNS}.count`, { n: sums.otherCount }),
                  signed(sums.others),
                ],
                [
                  t(`${SNS}.usage`),
                  t(`${SNS}.days`, { n: sums.usageDays }),
                  signed(-sums.usage),
                ],
              ] as const
            ).map(([key, sub, value]) => (
              <div key={key}>
                <span>
                  {key}
                  <span className='wk-muted'>　{sub}</span>
                </span>
                <span className='wk-mono'>{value}</span>
              </div>
            ))}
            <div className='wk-psum__total'>
              <span>
                {t(live ? `${SNS}.current` : `${SNS}.closing`)}
                <span className='wk-muted'>
                  {'　'}
                  {live
                    ? t(`${SNS}.print.until`, {
                        time: dayjs.unix(now).format('MM-DD HH:mm'),
                      })
                    : `${to.slice(5)} 24:00`}
                </span>
              </span>
              <span className='wk-mono'>{usd(closing)}</span>
            </div>
          </div>
        ) : error ? null : (
          <PendingValue chars={20} />
        )}
        {rows && rows.length ? (
          <table className='wk-table wk-ptable'>
            <thead>
              <tr>
                <th scope='col' style={{ width: '17%' }}>
                  {t(`${NS}.col.time`)}
                </th>
                <th scope='col' style={{ width: '13%' }}>
                  {t(`${NS}.col.type`)}
                </th>
                <th scope='col' style={{ width: '27%' }}>
                  {t(`${NS}.col.note`)}
                </th>
                <th className='wk-r' scope='col' style={{ width: '13%' }}>
                  {t(`${SNS}.col.change`)}
                </th>
                <th className='wk-r' scope='col' style={{ width: '15%' }}>
                  {t(`${SNS}.col.balance`)}
                </th>
                <th className='wk-r' scope='col' style={{ width: '15%' }}>
                  Invoice
                </th>
              </tr>
            </thead>
            <tbody>
              {rows.map((row) => (
                <tr
                  data-event={row.movement ? 'true' : undefined}
                  key={row.key}
                >
                  <td>
                    <span className='wk-mono wk-muted'>
                      {row.day.slice(5)}
                      {row.time ? ` ${row.time}` : ''}
                    </span>
                  </td>
                  <td>
                    {row.movement ? (
                      <b className='wk-strong'>{rowKind(t, row.kind)}</b>
                    ) : (
                      rowKind(t, row.kind)
                    )}
                  </td>
                  <td>
                    {row.movement ? (
                      movementText(t, row)
                    ) : (
                      <span className='wk-muted'>
                        {usageNote(
                          t,
                          statement.rows ?? [],
                          row,
                          live ? liveNote : null,
                        )}
                      </span>
                    )}
                  </td>
                  <td className='wk-r'>
                    <span className='wk-amt'>{signed(row.delta)}</span>
                  </td>
                  <td className='wk-r'>
                    <span className='wk-amt wk-ink'>{usd(row.balance)}</span>
                  </td>
                  <td className='wk-r'>
                    {row.movement?.invoice ? (
                      <span className='wk-mono'>{row.movement.invoice}</span>
                    ) : null}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        ) : rows ? (
          <p className='wk-muted wk-paper__empty'>
            {t(
              only === 'credits'
                ? `${SNS}.print.noCredits`
                : `${SNS}.print.noRows`,
            )}
          </p>
        ) : null}
        <footer>
          <span>
            {t(`${SNS}.print.footer`, { host })}
            {only === 'credits' ? ` · ${t(`${SNS}.print.onlyNote`)}` : ''}
          </span>
          <span>{t(`${SNS}.print.rows`, { n: rows?.length ?? 0 })}</span>
        </footer>
      </Paper>
    );
  }

  const options = isRecord ? null : (
    <div className='wk-printopts'>
      <div className='wk-acts'>
        <span className='wk-muted'>{t(`${SNS}.print.range`)}</span>
        <Seg<Mode>
          label={t(`${SNS}.print.range`)}
          onPick={(value) =>
            set(
              value === 'custom'
                ? { from, range: value, to }
                : { range: value },
            )
          }
          options={MODES.map((value) => [
            value,
            t(`${SNS}.print.mode.${value}`),
          ])}
          value={mode}
        />
        {mode === 'custom' ? (
          <>
            <label className='wk-date'>
              <span className='wk-muted'>{t(`${SNS}.print.from`)}</span>
              <input
                id='wallet-print-from'
                max={today}
                onChange={(event) => set({ from: event.target.value })}
                type='date'
                value={params.get('from') || ''}
              />
            </label>
            <label className='wk-date'>
              <span className='wk-muted'>{t(`${SNS}.print.to`)}</span>
              <input
                id='wallet-print-to'
                max={today}
                onChange={(event) => set({ to: event.target.value })}
                type='date'
                value={params.get('to') || ''}
              />
            </label>
          </>
        ) : null}
      </div>
      <div className='wk-acts'>
        <span className='wk-muted'>{t(`${SNS}.print.content`)}</span>
        <Seg<'all' | 'credits'>
          label={t(`${SNS}.print.content`)}
          onPick={(value) => set({ only: value })}
          options={[
            ['all', t(`${SNS}.print.all`)],
            ['credits', t(`${SNS}.print.credits`)],
          ]}
          value={only}
        />
      </div>
    </div>
  );

  return createPortal(
    <div className='wk-printwrap'>
      {bar}
      {options}
      {error && !isRecord ? (
        <p className='wk-error wk-print-error' role='alert'>
          {error}
        </p>
      ) : null}
      {isRecord || (!error && statement.rows) ? paper : null}
    </div>,
    document.body,
  );
}
