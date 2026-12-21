import dayjs from 'dayjs';
import { ChevronDown } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useSearchParams } from 'react-router-dom';
import { statementCsv } from './statementCsv';
import { StatementEquation, StatementTable } from './StatementTable';
import {
  SNS,
  monthFull,
  statementPeriod,
  statementZone,
} from './statementText';
import { useStatementMonths } from './walletData';
import { useWalletScope } from './walletScope';
import { isOtherKind, isTopupKind, type StatementRow } from './walletStatement';
import {
  NS,
  WalletRecordDialog,
  usd,
  type WalletRecordTarget,
} from './WalletView';
import { Button } from '../../components/ui/button';
import ConsolePage from '../../components/ui/console-page';
import { errorMessage } from '../../lib/api-error';
import './wallet.css';

type Filter = 'all' | 'topup' | 'spend' | 'other';
const FIRST_ROWS = 10;

const matchFilter = (filter: Filter, row: StatementRow) =>
  filter === 'all'
    ? true
    : filter === 'spend'
      ? row.kind === 'spend'
      : filter === 'topup'
        ? isTopupKind(row.kind)
        : isOtherKind(row.kind);

export default function StatementsPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [params, setParams] = useSearchParams();
  const scope = useWalletScope();
  const statement = useStatementMonths(
    scope.loading ? undefined : scope.projectId,
  );
  const [filter, setFilter] = useState<Filter>('all');
  const [showAll, setShowAll] = useState(false);
  const [record, setRecord] = useState<WalletRecordTarget | null>(null);
  const months = statement.months;
  const picked = params.get('month') || '';
  const month =
    months?.find((item) => item.key === picked) ??
    (months ? months[months.length - 1] : null) ??
    null;
  const now = dayjs(statement.updated);
  const live = { day: now.format('YYYY-MM-DD'), time: now.format('HH:mm') };
  const pick = (key: string) => {
    const next = new URLSearchParams(params);
    next.set('month', key);
    setParams(next, { replace: true });
    setFilter('all');
    setShowAll(false);
  };
  const printHref = (key: string) =>
    `/console/wallet/print?range=month&month=${key}&back=statements`;

  const actions =
    month && month.rows.length ? (
      <>
        <Button
          onClick={() =>
            statementCsv(
              `lazu-statement-${month.key}.csv`,
              month.rows,
              t,
              month.live ? live : null,
            )
          }
          variant='secondary'
        >
          {t('page.console.wallet.action.export')}
        </Button>
        <Button
          onClick={() => navigate(printHref(month.key))}
          variant='primary'
        >
          {' '}
          {t(`${SNS}.pdf`)}
        </Button>
      </>
    ) : null;

  let body;
  if (statement.truncated)
    body = (
      <section className='wk-card'>
        <div className='wk-empty wk-empty--flat' role='alert'>
          {t(`${SNS}.truncated`)}{' '}
          <Link
            className='wk-link'
            to='/console/wallet/print?range=d7&back=statements'
          >
            {t(`${NS}.print`)}
          </Link>
        </div>
      </section>
    );
  else if (statement.error)
    body = (
      <section className='wk-card'>
        <div className='wk-empty wk-empty--flat'>
          {errorMessage(statement.error)}{' '}
          <button
            className='wk-link'
            onClick={() => void statement.refetch()}
            type='button'
          >
            {t('common.retry', { defaultValue: '重试' })}
          </button>
        </div>
      </section>
    );
  else if (!months || !month)
    body = months ? (
      <section className='wk-card'>
        <div className='wk-empty wk-empty--flat'>
          <b>{t(`${SNS}.none`)}</b>
          {t(`${SNS}.noneBody`)}
        </div>
      </section>
    ) : (
      <section aria-busy='true' className='wk-card wk-strip'>
        <div className='wk-skeleton'>
          {[62, 48, 55].map((width) => (
            <div
              className='wk-skel'
              key={width}
              style={{ width: `${width}%` }}
            />
          ))}
        </div>
      </section>
    );
  else {
    const newestFirst = [...month.rows].reverse();
    const all = newestFirst.filter((row) => matchFilter(filter, row));
    const list = showAll ? all : all.slice(0, FIRST_ROWS);
    const from = month.key + '-01';
    const to = month.live
      ? live.day
      : dayjs(from).endOf('month').format('YYYY-MM-DD');
    const cutoff = month.live ? live : null;
    body = (
      <section aria-label={monthFull(t, month.key)} className='wk-card wk-st'>
        <div className='wk-sthead'>
          <div className='wk-stline'>
            <div className='wk-stmonth'>
              <h2>{monthFull(t, month.key)}</h2>
              {months.length > 1 && (
                <>
                  <ChevronDown size={15} aria-hidden='true' />
                  <select
                    aria-label={t(`${SNS}.closings`)}
                    value={month.key}
                    onChange={(e) => pick(e.target.value)}
                  >
                    {[...months].reverse().map((item) => (
                      <option key={item.key} value={item.key}>
                        {monthFull(t, item.key)} ·{' '}
                        {item.live ? t(`${SNS}.live`) : usd(item.closing)}
                      </option>
                    ))}
                  </select>
                </>
              )}
            </div>
            {month.live && (
              <span className='wk-stbadge'>{t(`${SNS}.print.open`)}</span>
            )}
            <details className='wk-staccount' key={scope.account.id}>
              <summary>
                <span>{scope.account.name}</span>
                <span>••• {scope.account.id.slice(-4)}</span>
                <ChevronDown size={14} aria-hidden='true' />
              </summary>
              <div>
                {t(`${NS}.accountId`)}
                <code>{scope.account.id}</code>
              </div>
            </details>
          </div>
          <div className='wk-stinfo'>
            <span className={cutoff ? 'wk-range-full' : undefined}>
              {statementPeriod(t, from, to, cutoff)}
            </span>
            {cutoff && (
              <span className='wk-range-short'>
                {t(`${NS}.asOf`)} {cutoff.day} {cutoff.time}
                {' · '}　{t(`${SNS}.print.open`)}
              </span>
            )}
            <span>{statementZone(t, from, to)}　·　USD</span>
          </div>
        </div>
        <StatementEquation month={month} live={month.live} />
        <span
          aria-label={t(`${SNS}.filterLabel`)}
          className='wk-seg'
          role='group'
        >
          {(['all', 'topup', 'spend', 'other'] as const).map((key) => (
            <button
              aria-pressed={filter === key}
              data-owns-chrome=''
              key={key}
              onClick={() => setFilter(key)}
              type='button'
            >
              {t(`${SNS}.filter.${key}`)}{' '}
              {newestFirst.filter((row) => matchFilter(key, row)).length}
            </button>
          ))}
        </span>
        {all.length ? (
          <>
            <StatementTable rows={list} live={cutoff} onRecord={setRecord} />
            {all.length > list.length && (
              <div className='wk-recfoot'>
                <button
                  className='wk-link'
                  onClick={() => setShowAll(true)}
                  type='button'
                >
                  {t(`${SNS}.showEarlier`, { n: all.length - list.length })}
                </button>
              </div>
            )}
          </>
        ) : (
          <div className='wk-empty'>
            <b>{t(`${SNS}.emptyFilter`)}</b>
          </div>
        )}
      </section>
    );
  }

  return (
    <ConsolePage
      actions={actions}
      appearance='review'
      className='wk-page wk-statements'
      title={t('page.console.wallet.statement.title')}
    >
      {body}
      <WalletRecordDialog
        account={scope.account}
        onClose={() => setRecord(null)}
        onPrint={(target) => {
          setRecord(null);
          navigate(printRecordHref(target, 'statements'));
        }}
        projectId={scope.projectId}
        target={record}
      />
    </ConsolePage>
  );
}

/** The print view of one record. */
export const printRecordHref = (
  target: WalletRecordTarget,
  back: 'wallet' | 'statements',
) =>
  target.type === 'topup'
    ? `/console/wallet/print?record=${encodeURIComponent(target.id)}&back=${back}`
    : `/console/wallet/print?movement=${encodeURIComponent(target.row.id)}&at=${target.row.when}&back=${back}`;
