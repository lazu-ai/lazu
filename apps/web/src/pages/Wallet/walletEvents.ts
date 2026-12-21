/* Adjustments, bonuses and reversed payments: the balance movements that
 * are not payments, as both wallets list them beside the payments. */
import { useQuery } from '@tanstack/react-query';
import { NS, type WalletEventRow } from './WalletView';
import { API } from '../../helpers/api';
import { asMicroUSD } from '../../helpers/money';
import { microUSDToUSD } from '../../helpers/render';
import { unwrap } from '../../lib/api-error';
import { queryKeys } from '../../lib/query-keys';
import type { TFunction } from 'i18next';

type WalletEventItem = {
  created_at?: number;
  delta_microusd?: number;
  id?: string;
  kind?: string;
  note?: string;
  reversed_top_up_time?: number;
  source?: string;
};

const EVENT_KINDS = ['adjustment', 'bonus', 'payment_reversal'] as const;

/** One non-payment movement as the records table shows it: the operator's
 *  note on an adjustment, where a bonus came from, which payment a reversal
 *  took back. */
export const walletEventRow = (
  item: WalletEventItem,
  t: TFunction,
): WalletEventRow | null => {
  const kind = EVENT_KINDS.find((value) => value === item.kind);
  if (!kind || !item.id) return null;
  let note = String(item.note || '').trim();
  if (kind === 'bonus') {
    const source = String(item.source || '');
    note = ['signup', 'topup', 'referral'].includes(source)
      ? t(`${NS}.bonus.${source}`)
      : '';
  }
  if (kind === 'payment_reversal')
    note = item.reversed_top_up_time
      ? t(`${NS}.reversal.of`, {
          day: new Date(item.reversed_top_up_time * 1000).getDate(),
          month: new Date(item.reversed_top_up_time * 1000).getMonth() + 1,
        })
      : t(`${NS}.reversal.plain`);
  return {
    deltaUSD: microUSDToUSD(asMicroUSD(Number(item.delta_microusd || 0))),
    id: item.id,
    kind,
    note,
    when: Number(item.created_at || 0),
  };
};

/** The account's adjustments, bonuses and reversals since `start`. */
export function useWalletEvents(start: number, enabled = true) {
  return useQuery({
    enabled,
    queryKey: [...queryKeys.console.detail('wallet', 'events'), 'self', start],
    queryFn: async () => {
      const res = await API.get('/api/user/wallet/events', {
        params: {
          end_timestamp: Math.floor(Date.now() / 1000) + 60,
          start_timestamp: start,
        },
        skipErrorHandler: true,
      });
      const data = unwrap<{ items?: unknown }>(res);
      return (
        Array.isArray(data?.items) ? data.items : []
      ) as WalletEventItem[];
    },
  });
}
