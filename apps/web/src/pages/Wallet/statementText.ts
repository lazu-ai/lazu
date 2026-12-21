/* The words a statement row says, shared by the statement page, the print
 * view and the CSV: the kind, the note of a movement, and where a day's
 * usage row sits around the movements of that day. */
import { zoneLabel } from './walletData';
import { movementNote } from './walletScope';
import { NS } from './WalletView';
import type { StatementCutoff, StatementRow } from './walletStatement';
import type { TFunction } from 'i18next';

export const SNS = 'page.console.wallet.statement';

const monthName = (key: string) =>
  new Date(Number(key.slice(0, 4)), Number(key.slice(5)) - 1, 1).toLocaleString(
    'en-US',
    { month: 'long' },
  );

export const monthFull = (t: TFunction, key: string) =>
  t('page.console.wallet.bill.monthFull', {
    month: Number(key.slice(5)),
    monthName: monthName(key),
    year: Number(key.slice(0, 4)),
  });

export const usageNote = (
  t: TFunction,
  row: StatementRow,
  live: StatementCutoff,
) => {
  if (row.part === 'before') return t(`${SNS}.usageBefore`);
  if (row.part === 'after') return t(`${SNS}.usageAfter`);
  if (row.part === 'between') return t(`${SNS}.usageBetween`);
  return t(row.day === live?.day ? `${SNS}.usageUntil` : `${SNS}.usageDay`);
};

export const statementZone = (t: TFunction, from: string, to: string) => {
  const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  const start = new Date(from + 'T00:00:00');
  const end = new Date(to + 'T23:59:59');
  const offsets = new Set<string>();
  for (
    const date = new Date(start);
    date <= end;
    date.setDate(date.getDate() + 1)
  )
    offsets.add(zoneLabel(date));
  offsets.add(zoneLabel(end));
  const name = zone === 'America/Los_Angeles' ? t(`${SNS}.pacific`) : zone;
  return t(`${SNS}.zone`, { name, offset: [...offsets].join(' / ') });
};

export const statementPeriod = (
  t: TFunction,
  from: string,
  to: string,
  live: StatementCutoff,
) =>
  t(`${SNS}.print.span`, {
    from: from + ' 00:00',
    to: live ? `${live.day} ${live.time}` : `${to} 24:00`,
  });

export const rowKind = (t: TFunction, kind: StatementRow['kind']) =>
  kind === 'spend' ? t(`${NS}.kind.spend`) : t(`${NS}.kind.${kind}`);

/** What the 说明 column says for a movement row. */
export const movementText = (t: TFunction, row: StatementRow) => {
  const move = row.movement;
  if (!move) return '';
  if (move.kind === 'topup')
    return move.method
      ? move.method === 'auto_reload'
        ? t(`${NS}.auto.short`)
        : t(`${NS}.methodName.${move.method}`, {
            defaultValue: move.method === 'stripe' ? 'Stripe' : move.method,
          })
      : 'Stripe';
  return movementNote(move, t);
};
