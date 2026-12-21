/* 对账单: the wallet's months on their own page. A strip of month tiles
 * with each month's closing balance, the chosen month as one equation
 * (opening + top-ups + bonuses and adjustments − usage = closing) and its
 * ledger, newest first, every row with the balance after it. CSV and the
 * print view take the same month. */
import { ChevronLeft, ChevronRight, Download, Printer } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useSearchParams } from 'react-router-dom';
import { statementCsv } from './statementCsv';
import {
  SNS,
  monthFull,
  monthShort,
  movementText,
  rowKind,
  usageNote,
} from './statementText';
import { useStatementMonths } from './walletData';
import { eventRowFromMovement, useWalletScope } from './walletScope';
import {
  isOtherKind,
  isTopupKind,
  type StatementMonth,
  type StatementRow,
} from './walletStatement';
import {
  NS,
  WalletMeta,
  WalletRecordDialog,
  signed,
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

function StatementEquation({
  closingLabel,
  month,
  openingLabel,
}: {
  month: Pick<
    StatementMonth,
    | 'opening'
    | 'topups'
    | 'topupCount'
    | 'reversals'
    | 'others'
    | 'otherCount'
    | 'usage'
    | 'usageDays'
    | 'closing'
  >;
  openingLabel: string;
  closingLabel: string;
}) {
  const { t } = useTranslation();
  const term = (label: string, value: string, sub?: string) => (
    <div className='wk-eq__t'>
      <div className='wk-eq__k'>{label}</div>
      <div className='wk-eq__v'>{value}</div>
      {sub ? <div className='wk-eq__s'>{sub}</div> : null}
    </div>
  );
  const op = (sign: string) => (
    <div aria-hidden='true' className='wk-eq__op'>
      {sign}
    </div>
  );
  return (
    <div className='wk-eq'>
      {term(openingLabel, usd(month.opening))}
      {op(month.topups < 0 ? '−' : '+')}
      {term(
        t(`${SNS}.topups`),
        usd(month.topups),
        [
          t(`${SNS}.count`, { n: month.topupCount }),
          month.reversals ? t(`${SNS}.reversed`, { n: month.reversals }) : '',
        ]
          .filter(Boolean)
          .join(' · '),
      )}
      {op(month.others < 0 ? '−' : '+')}
      {term(
        t(`${SNS}.others`),
        usd(month.others),
        t(`${SNS}.count`, { n: month.otherCount }),
      )}
      {op(month.usage < 0 ? '+' : '−')}
      {term(
        t(`${SNS}.usage`),
        usd(month.usage),
        t(`${SNS}.days`, { n: month.usageDays }),
      )}
      {op('=')}
      {term(closingLabel, usd(month.closing))}
    </div>
  );
}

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
  const now = Math.floor(Date.now() / 1000);
  const live = useMemo(() => {
    const date = new Date(now * 1000);
    const two = (value: number) => String(value).padStart(2, '0');
    return {
      day: `${date.getFullYear()}-${two(date.getMonth() + 1)}-${two(date.getDate())}`,
      time: `${two(date.getHours())}:${two(date.getMinutes())}`,
    };
  }, [now]);

  const pick = (key: string) => {
    const next = new URLSearchParams(params);
    next.set('month', key);
    setParams(next, { replace: true });
    setFilter('all');
    setShowAll(false);
  };
  const printHref = (key: string) =>
    `/console/wallet/print?range=month&month=${key}&back=statements`;

  const crumb = (
    <div className='wk-crumb'>
      <Link to='/console/wallet'>{t('page.console.wallet.title')}</Link>
      <span className='wk-faint'>/</span>
      <span className='wk-ink'>{t('page.console.wallet.statement.title')}</span>
    </div>
  );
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
          <Download aria-hidden='true' size={15} />
          CSV
        </Button>
        <Button
          onClick={() => navigate(printHref(month.key))}
          variant='secondary'
        >
          <Printer aria-hidden='true' size={15} />
          {t(`${NS}.print`)}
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
    const span =
      months.length > 1
        ? `${monthFull(t, months[0].key)} — ${monthShort(t, months[months.length - 1]!.key)}`
        : monthFull(t, months[0].key);
    body = (
      <>
        <section className='wk-card wk-strip'>
          <div className='wk-striphead'>
            <span>{t(`${SNS}.closings`)}</span>
            <span>
              {span}
              <Button
                aria-label={t(`${SNS}.earlier`)}
                disabled
                size='sm'
                variant='secondary'
              >
                <ChevronLeft aria-hidden='true' size={15} />
              </Button>
              <Button
                aria-label={t(`${SNS}.later`)}
                disabled
                size='sm'
                variant='secondary'
              >
                <ChevronRight aria-hidden='true' size={15} />
              </Button>
            </span>
          </div>
          <div className='wk-months'>
            {months.map((item) => (
              <button
                aria-pressed={item.key === month.key}
                className='wk-month'
                data-owns-chrome=''
                key={item.key}
                onClick={() => pick(item.key)}
                type='button'
              >
                <span className='wk-month__m'>{monthShort(t, item.key)}</span>
                <span
                  className='wk-month__c'
                  data-live={item.live || undefined}
                >
                  {item.live ? t(`${SNS}.live`) : usd(item.closing)}
                </span>
                <span className='wk-month__d'>
                  {signed(item.topups + item.others)}
                  <br />
                  {signed(-item.usage)}
                </span>
              </button>
            ))}
          </div>
        </section>
        <section
          aria-label={monthFull(t, month.key)}
          className='wk-card wk-rec wk-st'
        >
          <div className='wk-sthead'>
            <div>
              <h2 className='wk-h2'>{monthFull(t, month.key)}</h2>
              <WalletMeta
                account={scope.account}
                asOf={month.live ? now : undefined}
              />
            </div>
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
                  {t(`${SNS}.filter.${key}`)}
                </button>
              ))}
            </span>
          </div>
          <StatementEquation
            closingLabel={t(month.live ? `${SNS}.current` : `${SNS}.closing`)}
            month={month}
            openingLabel={t(`${SNS}.openingOn`, {
              date: `${month.key.slice(5)}-01`,
            })}
          />
          {all.length ? (
            <>
              <table className='wk-table'>
                <thead>
                  <tr>
                    <th scope='col' style={{ width: '15%' }}>
                      {t(`${NS}.col.time`)}
                    </th>
                    <th scope='col' style={{ width: '13%' }}>
                      {t(`${NS}.col.type`)}
                    </th>
                    <th scope='col' style={{ width: '30%' }}>
                      {t(`${NS}.col.note`)}
                    </th>
                    <th className='wk-r' scope='col' style={{ width: '14%' }}>
                      {t(`${SNS}.col.change`)}
                    </th>
                    <th className='wk-r' scope='col' style={{ width: '15%' }}>
                      {t(`${SNS}.col.balance`)}
                    </th>
                    <th className='wk-r' scope='col' style={{ width: '13%' }}>
                      {t(`${NS}.col.docs`)}
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {list.map((row) => {
                    const move = row.movement;
                    const open = move
                      ? () => {
                          if (move.kind === 'topup' && move.topUpId)
                            setRecord({ id: move.topUpId, type: 'topup' });
                          else {
                            const event = eventRowFromMovement(move, t);
                            if (event) setRecord({ row: event, type: 'event' });
                          }
                        }
                      : null;
                    return (
                      <tr data-event={move ? 'true' : undefined} key={row.key}>
                        <td>
                          <span className='wk-mono wk-muted'>
                            {row.day.slice(5)}
                            {row.time ? ` ${row.time}` : ''}
                          </span>
                        </td>
                        <td>
                          {open && (move!.kind !== 'topup' || move!.topUpId) ? (
                            <button
                              className='wk-typebtn wk-strong'
                              data-owns-chrome=''
                              onClick={open}
                              type='button'
                            >
                              {rowKind(t, row.kind)}
                            </button>
                          ) : move ? (
                            <b className='wk-strong'>{rowKind(t, row.kind)}</b>
                          ) : (
                            rowKind(t, row.kind)
                          )}
                        </td>
                        <td>
                          {move ? (
                            movementText(t, row)
                          ) : (
                            <span className='wk-muted'>
                              {usageNote(
                                t,
                                month.rows,
                                row,
                                month.live ? live : null,
                              )}
                            </span>
                          )}
                        </td>
                        <td className='wk-r'>
                          <span
                            className={move ? 'wk-amt wk-amt--pos' : 'wk-amt'}
                          >
                            {signed(row.delta)}
                          </span>
                        </td>
                        <td className='wk-r'>
                          <span className='wk-amt wk-ink'>
                            {usd(row.balance)}
                          </span>
                        </td>
                        <td className='wk-r'>
                          {move ? (
                            move.invoice ? (
                              <span className='wk-mono'>{move.invoice}</span>
                            ) : (
                              <span className='wk-faint'>—</span>
                            )
                          ) : (
                            <Link className='wk-link' to='/console/usage'>
                              {t(`${SNS}.usageLink`)}
                            </Link>
                          )}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
              <div className='wk-recfoot'>
                <span>{t(`${SNS}.total`, { n: all.length })}</span>
                {all.length > list.length ? (
                  <button
                    className='wk-link'
                    onClick={() => setShowAll(true)}
                    type='button'
                  >
                    {t(`${SNS}.showEarlier`, { n: all.length - list.length })}
                  </button>
                ) : null}
              </div>
            </>
          ) : (
            <div className='wk-empty'>
              <b>{t(`${SNS}.emptyFilter`)}</b>
            </div>
          )}
        </section>
      </>
    );
  }

  return (
    <ConsolePage
      actions={actions}
      appearance='review'
      className='wk-page'
      eyebrow={crumb}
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
