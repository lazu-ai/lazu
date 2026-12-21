/* A statement as CSV: the rows of a month or a printed span, oldest first,
 * with the balance after each, as finance pastes it into a spreadsheet. */
import { movementText, rowKind, usageNote } from './statementText';
import { statementTime, type StatementRow } from './walletStatement';
import type { TFunction } from 'i18next';

const csvCell = (value: string) =>
  /[",\n]/.test(value) ? `"${value.replace(/"/g, '""')}"` : value;

const walletCsv = (header: string[], rows: Array<Array<string | number>>) =>
  [header, ...rows]
    .map((row) => row.map((cell) => csvCell(String(cell))).join(','))
    .join('\n');

/* The byte-order mark tells Excel the file is UTF-8, or Chinese text opens
   garbled; the URL is released after Safari has started the download. */
const downloadCsv = (name: string, body: string) => {
  const blob = new Blob(['\uFEFF', body], { type: 'text/csv;charset=utf-8;' });
  const link = document.createElement('a');
  link.href = URL.createObjectURL(blob);
  link.download = name;
  document.body.append(link);
  link.click();
  link.remove();
  window.setTimeout(() => URL.revokeObjectURL(link.href), 1000);
};

const money = (value: number) => value.toFixed(6);

export const statementCsv = (
  name: string,
  rows: StatementRow[],
  t: TFunction,
  live: { day: string; time: string } | null,
) => {
  const csv = 'page.console.wallet.statement.csv';
  downloadCsv(
    name,
    walletCsv(
      [
        t(`${csv}.time`) +
          ' (' +
          Intl.DateTimeFormat().resolvedOptions().timeZone +
          ')',
        t(`${csv}.type`),
        t(`${csv}.note`),
        t(`${csv}.change`),
        t(`${csv}.balance`),
        'Invoice',
      ],
      rows.map((row) => [
        statementTime(row, live),
        rowKind(t, row.kind),
        row.movement ? movementText(t, row) : usageNote(t, row, live),
        money(row.delta),
        money(row.balance),
        row.movement?.invoice ?? '',
      ]),
    ),
  );
};
