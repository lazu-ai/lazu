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
import { StatementEquation, StatementTable } from './StatementTable';
import {
  SNS,
  monthFull,
  statementPeriod,
  statementZone,
} from './statementText';
import { useLedger, useStatementSpan, zoneLabel } from './walletData';
import { eventRowFromMovement, useWalletScope } from './walletScope';
import { summarizeRows } from './walletStatement';
import {
  NS,
  WalletReceipt,
  stamp,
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
        <div className='wk-paper__brand'>
          {brand === 'Lazu' ? (
            <img
              src='/lazu-logo-graphite.svg'
              alt='Lazu'
              width={108}
              height={30}
            />
          ) : (
            brand
          )}
        </div>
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

  const snapshot = dayjs(statement.updated || now * 1000);
  const liveNote = {
    day: snapshot.format('YYYY-MM-DD'),
    time: snapshot.format('HH:mm'),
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
    const cutoff = live ? liveNote : null;
    paper = (
      <Paper
        sub={`${title}${mode === 'month' && live ? ` · ${t(`${SNS}.print.open`)}` : ''}`}
        title={t('page.console.wallet.statement.title')}
      >
        <Meta
          pairs={[
            [t(`${SNS}.print.account`), scope.account.name || '—'],
            [t(`${NS}.record.provider`), t(`${NS}.record.providerName`)],
            [
              t(`${NS}.accountId`),
              <span className='wk-mono' key='id'>
                {scope.account.id}
              </span>,
            ],
            [t(`${SNS}.print.currency`), 'USD'],
            [t(`${SNS}.print.period`), statementPeriod(t, from, to, cutoff)],
            [t(`${SNS}.timeZone`), statementZone(t, from, live ? today : to)],
          ]}
        />
        {sums ? (
          <StatementEquation month={sums} live={live} />
        ) : error ? null : (
          <PendingValue chars={20} />
        )}
        {rows && rows.length ? (
          <section className='wk-pitems'>
            <div className='wk-pheading'>
              <h2>{t(`${SNS}.details`)}</h2>
              <span>
                {t(`${SNS}.total`, { n: rows.length })} ·{' '}
                {t(`${SNS}.ascending`)}
              </span>
            </div>
            <StatementTable rows={rows} live={cutoff} />
          </section>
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
            {made[0]} {made[1]}
            {only === 'credits' ? ` · ${t(`${SNS}.print.onlyNote`)}` : ''}
          </span>
          <span>{host}</span>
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
