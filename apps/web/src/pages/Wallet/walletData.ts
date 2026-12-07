/* What both wallets read the same way: the last seven days of spend for the
 * balance card, and a month's statement as CSV. Both come from the daily
 * wallet ledger, the account's own or a project's. */
import { useQuery } from '@tanstack/react-query';
import dayjs from 'dayjs';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import {
  billMonthKeys,
  downloadCsv,
  monthRange,
  summarizeMonth,
  walletCsv,
  type WalletLedgerRange,
} from './billMonths';
import { API } from '../../helpers/api';
import { getMicroUSDPerUSD } from '../../helpers/render';
import { unwrap } from '../../lib/api-error';
import { queryKeys } from '../../lib/query-keys';
import type { ExportMonth } from './WalletView';

const timezone = () => Intl.DateTimeFormat().resolvedOptions().timeZone;

const readLedger = async (start: number, end: number, projectId?: string) => {
  const res = await API.get('/api/user/wallet/ledger', {
    params: {
      end_timestamp: end,
      start_timestamp: start,
      timezone: timezone(),
      timezone_offset_minutes: new Date().getTimezoneOffset(),
      ...(projectId ? { project_id: projectId } : {}),
    },
    skipErrorHandler: true,
  } as never);
  return (unwrap<WalletLedgerRange>(res) || {}) as WalletLedgerRange;
};

/** Spend per day for the last seven days, oldest first, days without a
 *  movement as zero; null until the ledger answers. */
export function useWeekSpend(projectId?: string) {
  const today = dayjs().format('YYYY-MM-DD');
  const query = useQuery({
    queryKey: [
      ...queryKeys.console.detail('wallet', 'week'),
      projectId ?? '',
      today,
    ],
    queryFn: async () => {
      const first = dayjs(today).subtract(6, 'day');
      const data = await readLedger(
        first.unix(),
        dayjs(today).endOf('day').add(1, 'second').unix(),
        projectId,
      );
      const perUSD = getMicroUSDPerUSD();
      const byDay = new Map(
        (data.items || []).map((item) => [
          String(item.date || ''),
          Number(item.spend_microusd) / perUSD || 0,
        ]),
      );
      return Array.from(
        { length: 7 },
        (_, index) =>
          byDay.get(first.add(index, 'day').format('YYYY-MM-DD')) ?? 0,
      );
    },
    staleTime: 60_000,
  });
  return query.data ?? null;
}

/** The statement months, newest first, and the export of one of them. */
export function useStatement(projectId?: string) {
  const { t } = useTranslation();
  const months: ExportMonth[] = useMemo(
    () =>
      billMonthKeys(dayjs()).map((key) => {
        const date = dayjs(`${key}-01`);
        return {
          key,
          label: t('page.console.wallet.bill.monthFull', {
            month: date.month() + 1,
            year: date.year(),
          }),
        };
      }),
    [t],
  );
  const exportMonth = async (key: string) => {
    const range = monthRange(key, dayjs());
    const month = summarizeMonth(
      key,
      await readLedger(range.start, range.end, projectId),
      getMicroUSDPerUSD(),
    );
    const csv = 'page.console.wallet.bill.csv';
    downloadCsv(
      `lazu-statement-${key}.csv`,
      walletCsv(
        [
          t(`${csv}.date`),
          t(`${csv}.credit`),
          t(`${csv}.spend`),
          t(`${csv}.balance`),
        ],
        [
          [t(`${csv}.opening`), '', '', month.opening.toFixed(2)],
          ...[...month.days]
            .reverse()
            .map((day) => [
              day.date,
              day.credit.toFixed(2),
              day.spend.toFixed(2),
              day.balance.toFixed(2),
            ]),
          [
            t(`${csv}.closing`),
            month.credit.toFixed(2),
            month.spend.toFixed(2),
            month.closing.toFixed(2),
          ],
        ],
      ),
    );
  };
  return { exportMonth, months };
}
