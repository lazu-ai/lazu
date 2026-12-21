/* The words a statement row says, shared by the statement page, the print
 * view and the CSV: the kind, the note of a movement, and where a day's
 * usage row sits around the movements of that day. */
import { movementNote } from './walletScope';
import { usageAnchorTime, type StatementRow } from './walletStatement';
import { NS } from './WalletView';
import type { TFunction } from 'i18next';

export const SNS = 'page.console.wallet.statement';

const monthName = (key: string, month: 'long' | 'short') =>
  new Date(Number(key.slice(0, 4)), Number(key.slice(5)) - 1, 1).toLocaleString(
    'en-US',
    { month },
  );

export const monthShort = (t: TFunction, key: string) =>
  t(`${SNS}.month`, {
    month: Number(key.slice(5)),
    monthName: monthName(key, 'short'),
  });
export const monthFull = (t: TFunction, key: string) =>
  t('page.console.wallet.bill.monthFull', {
    month: Number(key.slice(5)),
    monthName: monthName(key, 'long'),
    year: Number(key.slice(0, 4)),
  });

/** "当日合计", "截至 14:32", "10:26 之前", "23:41 之后". */
export const usageNote = (
  t: TFunction,
  rows: StatementRow[],
  row: StatementRow,
  live: { day: string; time: string } | null,
) => {
  const anchor = usageAnchorTime(rows, row);
  if (row.part === 'before') return t(`${SNS}.usageBefore`, { time: anchor });
  if (row.part === 'after' || row.part === 'between')
    return t(`${SNS}.usageAfter`, { time: anchor });
  if (live && row.day === live.day)
    return t(`${SNS}.usageUntil`, { time: live.time });
  return t(`${SNS}.usageDay`);
};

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
