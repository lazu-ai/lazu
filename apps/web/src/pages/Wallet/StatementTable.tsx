import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import { SNS, movementText, rowKind, usageNote } from './statementText';
import { eventRowFromMovement } from './walletScope';
import {
  statementTime,
  type StatementRow,
  type StatementMonth,
  type StatementCutoff,
} from './walletStatement';
import { NS, usd, type WalletRecordTarget } from './WalletView';

const money = new Intl.NumberFormat('en-US', {
  minimumFractionDigits: 2,
  maximumFractionDigits: 6,
});
export function StatementEquation({
  month,
  live,
}: {
  month: Omit<StatementMonth, 'key' | 'rows' | 'live'>;
  live: boolean;
}) {
  const { t } = useTranslation();
  const term = (label: string, n: number, op?: string) => (
    <>
      {op && (
        <span aria-hidden='true' className='wk-eq__op'>
          {op}
        </span>
      )}
      <div className='wk-eq__t'>
        <div className='wk-eq__k'>{label}</div>
        <div className='wk-eq__v'>
          {n < 0 && <span className={op ? 'wk-eq-sign' : undefined}>−</span>}
          {usd(n)}
        </div>
      </div>
    </>
  );
  return (
    <div className='wk-eq'>
      {term(t(`${SNS}.opening`), month.opening)}
      {term(t(`${SNS}.topups`), month.topups, month.topups < 0 ? '−' : '+')}
      {term(t(`${SNS}.others`), month.others, month.others < 0 ? '−' : '+')}
      {term(t(`${NS}.kind.spend`), month.usage, month.usage < 0 ? '+' : '−')}
      <span aria-hidden='true' className='wk-eq__op'>
        =
      </span>
      {term(t(live ? `${SNS}.current` : `${SNS}.closing`), month.closing)}
    </div>
  );
}

export function StatementTable({
  rows,
  live,
  onRecord,
}: {
  rows: StatementRow[];
  live: StatementCutoff;
  onRecord?: (target: WalletRecordTarget) => void;
}) {
  const { t } = useTranslation();
  return (
    <>
      <table
        className={
          onRecord ? 'wk-table wk-ledger' : 'wk-table wk-ledger wk-ptable'
        }
      >
        <thead>
          <tr>
            <th scope='col'>{t(`${NS}.col.time`)}</th>
            <th scope='col'>{t(`${NS}.col.type`)}</th>
            <th scope='col'>{t(`${NS}.col.note`)}</th>
            <th className='wk-r' scope='col'>
              {t(`${SNS}.col.change`)} (USD)
            </th>
            <th className='wk-r' scope='col'>
              {t(`${SNS}.col.balance`)}
            </th>
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => {
            const m = row.movement;
            const event = m && eventRowFromMovement(m, t);
            const target: WalletRecordTarget | null =
              m?.topUpId && m.kind === 'topup'
                ? { type: 'topup', id: m.topUpId }
                : event
                  ? { type: 'event', row: event }
                  : null;
            const name = rowKind(t, row.kind);
            const [date, time] = statementTime(row, live).split(' ');
            return (
              <tr key={row.key}>
                <td className='wk-ledger-time'>
                  <span className='wk-mono'>
                    {date} <span>{time}</span>
                  </span>
                </td>
                <td>
                  {onRecord && target ? (
                    <button
                      type='button'
                      data-owns-chrome=''
                      className='wk-typebtn'
                      onClick={() => onRecord(target)}
                    >
                      {name}
                    </button>
                  ) : onRecord && !m ? (
                    <Link className='wk-link' to='/console/usage'>
                      {name}
                    </Link>
                  ) : (
                    name
                  )}
                </td>
                <td>
                  {m ? movementText(t, row) : usageNote(t, row, live)}
                  {m?.invoice && <div className='wk-mono'>{m.invoice}</div>}
                </td>
                <td className='wk-r wk-mono'>
                  {row.delta < 0 ? '−' : '+'}
                  {money.format(Math.abs(row.delta))}
                </td>
                <td className='wk-r wk-mono'>
                  <span className='wk-ledger-balance'>
                    {t(`${SNS}.balance`)}{' '}
                  </span>
                  {money.format(row.balance)}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
      <p className='wk-time-note'>{t(`${SNS}.timeNote`)}</p>
    </>
  );
}
