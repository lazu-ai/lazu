/* The account's wallet, for a deployment without team projects (with them
 * on, the project wallet draws the same view): balance, top-up and the
 * payments of the last year. The Stripe return and the payment e-mails
 * (?top_up_id=) pin that payment's record above the cards. */
import { useMutation, useQuery } from '@tanstack/react-query';
import { History } from 'lucide-react';
import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { RootTopupHistory } from './RootTopupHistory';
import { printRecordHref } from './StatementsPage';
import {
  resolveTopupCreditUSD,
  resolveTopupEffectiveTimestamp,
  resolveTopupPaidUSD,
} from './walletAmounts';
import { useWalletSummary } from './walletData';
import { useWalletEvents, walletEventRow } from './walletEvents';
import { useWalletScope } from './walletScope';
import {
  WalletBalance,
  WalletMeta,
  WalletPinned,
  WalletRecordDialog,
  WalletRecords,
  WalletStop,
  WalletTopup,
  WalletTopupUnavailable,
  type WalletEventRow,
  type WalletLine,
  type WalletRecordTarget,
  type WalletRow,
} from './WalletView';
import { Button } from '../../components/ui/button';
import ConsolePage from '../../components/ui/console-page';
import { PaymentAdminTools } from '../../components/ui/payment-admin-tools';
import {
  TOPUP_MAX_DEFAULT,
  TOPUP_MIN_DEFAULT,
} from '../../components/ui/topup-bar';
import { useStatus } from '../../context/Status';
import { useSession } from '../../context/User';
import { useTopUpOffer, webExtensions } from '../../extensions';
import { paymentDocumentPath } from '../../features/projects/paymentDocument';
import { API } from '../../helpers/api';
import { getSupportEmail } from '../../helpers/brandUrls';
import { asMicroUSD } from '../../helpers/money';
import { getMicroUSDPerUSD, microUSDToUSD } from '../../helpers/render';
import {
  isRoot,
  openReservedWindow,
  reserveExternalWindow,
} from '../../helpers/utils';
import { useSelfQuery } from '../../hooks/common/useSelfQuery';
import { apiErrorHandler, errorMessage, unwrap } from '../../lib/api-error';
import { queryKeys } from '../../lib/query-keys';

const ns = 'page.console.wallet';
const topupNs = 'page.console.topup';
/* The payments the page lists: the last year, newest first. */
const RECORDS_DAYS = 365;
const RECORDS_PAGE = 100;

type PayMethod = { name: string; status?: string; type: string };

type TopupSource = {
  enable_stripe_topup?: boolean;
  pay_methods?: PayMethod[];
  stripe_max_topup?: number;
  stripe_min_topup?: number;
};

export type WalletTopup = Record<string, unknown> & {
  amount?: number;
  complete_time?: number;
  create_time?: number;
  credited_microusd?: number;
  id?: number | string;
  invoice_number?: string;
  invoice_ready?: boolean;
  payment_method?: string;
  project_id?: string;
  public_id?: string;
  receipt_ready?: boolean;
  status?: string;
  trade_no?: string;
};

/** The amount the reader last took to checkout. It is deliberately not "the
 *  last top-up": a created checkout may be abandoned, and this page never
 *  learns the outcome, so it remembers the choice rather than claiming a
 *  completed payment. */
const LAST_AMOUNT_STORAGE_KEY = 'lazu:wallet:last-selected-amount';

/** Reading a stored amount is a convenience, never a requirement: private
 *  windows and cleared storage must land on the same page. */
const readLastAmount = (minimum: number, maximum: number) => {
  try {
    const stored = Number(localStorage.getItem(LAST_AMOUNT_STORAGE_KEY));
    if (
      Number.isSafeInteger(stored) &&
      stored > 0 &&
      stored >= minimum &&
      stored <= maximum
    )
      return stored;
  } catch {
    /* storage unavailable — fall through to the default */
  }
  return undefined;
};

const normalizeTopupInfo = (
  status: TopupSource | null | undefined,
  data: TopupSource | null | undefined,
) => {
  const enableStripeTopUp =
    data?.enable_stripe_topup ?? status?.enable_stripe_topup ?? false;
  /* The server's range (operator floor, fixed ceiling); the defaults cover a
     status that has not loaded, and the pay endpoint refuses outside its own. */
  const minTopUp =
    Number(data?.stripe_min_topup) ||
    Number(status?.stripe_min_topup) ||
    TOPUP_MIN_DEFAULT;
  const maxTopUp =
    Number(data?.stripe_max_topup) ||
    Number(status?.stripe_max_topup) ||
    TOPUP_MAX_DEFAULT;
  return {
    enableStripeTopUp,
    maxTopUp,
    minTopUp,
    payMethods:
      Array.isArray(data?.pay_methods) && data.pay_methods.length > 0
        ? data.pay_methods
        : enableStripeTopUp
          ? [{ name: 'Stripe', status: 'available', type: 'stripe' }]
          : [],
  };
};

const rowStatus = (status: string): WalletRow['status'] => {
  if (status === 'success') return 'paid';
  if (status === 'pending') return 'pending';
  if (status === 'expired') return 'expired';
  if (status === 'canceled' || status === 'cancelled') return 'canceled';
  return 'failed';
};

export const walletRowFromTopup = (
  item: WalletTopup,
  highlightId = '',
): WalletRow => {
  const status = rowStatus(String(item.status || 'pending'));
  const id = String(item.public_id || item.id || '');
  const project = String(item.project_id || '');
  return {
    creditUSD:
      status === 'paid'
        ? resolveTopupCreditUSD(item, getMicroUSDPerUSD())
        : null,
    highlight: Boolean(highlightId) && id === highlightId,
    id,
    invoice:
      status !== 'paid'
        ? null
        : item.invoice_ready && project && item.invoice_number
          ? {
              href: paymentDocumentPath(project, id, 'invoice_page'),
              number: String(item.invoice_number),
            }
          : 'none',
    auto: String(item.payment_method || '') === 'auto_reload',
    method: String(item.payment_method || ''),
    paidUSD: resolveTopupPaidUSD(item),
    receiptHref:
      status === 'paid' && item.receipt_ready && project
        ? paymentDocumentPath(project, id, 'receipt')
        : null,
    status,
    when: resolveTopupEffectiveTimestamp(item),
  };
};

const WalletPage = () => {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const userSession = useSession();
  const statusState = useStatus();
  const scope = useWalletScope();
  const [selectedMethod, setSelectedMethod] = useState('stripe');
  const [record, setRecord] = useState<WalletRecordTarget | null>(null);
  const recordId = searchParams.get('top_up_id')?.trim() || '';
  const closeRecord = () => {
    const next = new URLSearchParams(searchParams);
    for (const key of ['document', 'document_error', 'project_id', 'top_up_id'])
      next.delete(key);
    setSearchParams(next, { replace: true });
  };

  const ownerParam = isRoot() ? searchParams.get('owner')?.trim() || '' : '';
  const [historyOpen, setHistoryOpen] = useState(Boolean(ownerParam));
  useEffect(() => {
    setHistoryOpen(Boolean(ownerParam));
  }, [ownerParam]);

  const userQuery = useSelfQuery(Boolean(userSession.user?.id));
  useEffect(() => {
    const data = userQuery.data;
    if (data) userSession.signIn(data);
  }, [userQuery.data, userSession.signIn]);

  const topupInfoQuery = useQuery({
    queryKey: [...queryKeys.console.detail('wallet', 'info')],
    queryFn: async () => {
      const res = await API.get('/api/user/topup/info');
      return normalizeTopupInfo(statusState?.status, unwrap(res) ?? {});
    },
  });

  /* The window starts a year back and ends at each read, so a payment made
     after the page opened still shows on the next refetch. */
  const [recordsStart] = useState(
    () => Math.floor(Date.now() / 1000) - RECORDS_DAYS * 86_400,
  );
  const records = useQuery({
    queryKey: [
      ...queryKeys.console.detail('wallet', 'history'),
      'self',
      recordsStart,
    ],
    queryFn: async () => {
      const res = await API.get('/api/user/topup/self', {
        params: {
          end_timestamp: Math.floor(Date.now() / 1000) + 60,
          p: 1,
          page_size: RECORDS_PAGE,
          start_timestamp: recordsStart,
        },
        skipErrorHandler: true,
      });
      const data = unwrap<{ items?: unknown; total?: number }>(res);
      return {
        items: (Array.isArray(data?.items) ? data.items : []) as WalletTopup[],
        total: Number(data?.total || 0),
      };
    },
  });
  /* Adjustments, bonuses and reversals over the same year, listed beside
     the payments. */
  const events = useWalletEvents(recordsStart);
  const summary = useWalletSummary();

  const paymentMutation = useMutation<
    string | undefined,
    Error,
    { amount: number; method: string; pending: Window | null }
  >({
    mutationFn: async ({ amount, method }) => {
      const res = await API.post('/api/user/stripe/pay', {
        amount: Math.trunc(amount),
        payment_method: method,
      });
      return unwrap<{ pay_link?: string } | null>(res)?.pay_link;
    },
    onSuccess: (payLink, { amount, pending }) => {
      try {
        // Only once the checkout actually exists, and only as the amount the
        // reader chose — a rejected request must not become their default.
        localStorage.setItem(
          LAST_AMOUNT_STORAGE_KEY,
          String(Math.trunc(amount)),
        );
      } catch {
        /* remembering the amount is a convenience, never a precondition */
      }
      if (payLink) openReservedWindow(pending, payLink);
      else pending?.close();
    },
    onError: (err, { pending }) => {
      pending?.close();
      apiErrorHandler(err);
    },
  });

  const info =
    topupInfoQuery.data || normalizeTopupInfo(statusState?.status, {});
  const user = userQuery.data || userSession.user;
  const balance =
    user?.quota === undefined || user?.quota === null
      ? null
      : microUSDToUSD(asMicroUSD(user.quota));
  const balancePending =
    userQuery.isPending || (userQuery.isFetching && balance === null);
  /* No configured payment method means this deployment does not sell credit;
     the top-up card then says so and offers the way to get it switched on. */
  const canRecharge = info.enableStripeTopUp && info.payMethods.length > 0;
  const firstTopup = useTopUpOffer(canRecharge);
  const remembered = useMemo(
    () => readLastAmount(info.minTopUp, info.maxTopUp),
    [info.minTopUp, info.maxTopUp],
  );
  const rows = (records.data?.items ?? []).map((item) =>
    walletRowFromTopup(item, recordId),
  );
  const eventRows = (events.data ?? [])
    .map((item) => walletEventRow(item, t))
    .filter((row): row is WalletEventRow => row !== null);
  const lines: WalletLine[] = [
    ...rows.map((row) => ({ row, type: 'topup' as const })),
    ...eventRows.map((row) => ({ row, type: 'event' as const })),
  ];
  const paidBefore = rows.some((row) => row.status === 'paid');
  const spent = balance !== null && balance <= 0 && paidBefore;
  const openLine = (line: WalletLine) =>
    setRecord(
      line.type === 'topup'
        ? { id: line.row.id, type: 'topup' }
        : { row: line.row, type: 'event' },
    );

  const actions = (
    <>
      <WalletMeta
        account={scope.account}
        asOf={Math.floor(Date.now() / 1000)}
      />
      {isRoot() ? (
        <>
          <Button onClick={() => setHistoryOpen(true)} variant='secondary'>
            <History aria-hidden='true' size={14} />
            {t(`${topupNs}.action.history`)}
          </Button>
          <PaymentAdminTools />
        </>
      ) : null}
    </>
  );

  return (
    <ConsolePage
      actions={actions}
      appearance='review'
      className='wallet-page wk-page'
      title={t(`${ns}.title`, { defaultValue: '钱包' })}
    >
      {spent ? <WalletStop /> : null}
      {recordId ? (
        <WalletPinned
          onClose={closeRecord}
          onOpen={(id) => setRecord({ id, type: 'topup' })}
          topupId={recordId}
        />
      ) : null}
      <div className='wk-toprow'>
        <WalletBalance
          balanceUSD={balance}
          pending={balancePending}
          spent={spent}
          summary={summary}
        />
        {canRecharge ? (
          <WalletTopup
            balanceUSD={balance}
            bonusLabel={firstTopup.bonusLabel}
            bonusUSD={firstTopup.bonusUSD}
            first={!records.isPending && !paidBefore}
            key={`${info.minTopUp}-${info.maxTopUp}`}
            max={info.maxTopUp}
            methods={
              info.payMethods.length > 1 ? (
                <span className='wk-seg' role='group'>
                  {info.payMethods.map((item) => (
                    <button
                      aria-pressed={selectedMethod === item.type}
                      data-owns-chrome=''
                      key={item.type}
                      onClick={() => setSelectedMethod(item.type)}
                      type='button'
                    >
                      {item.name || item.type}
                    </button>
                  ))}
                </span>
              ) : undefined
            }
            min={info.minTopUp}
            note={firstTopup.note}
            onPay={(amount) =>
              paymentMutation.mutate({
                amount,
                method: selectedMethod,
                pending: reserveExternalWindow(),
              })
            }
            paying={paymentMutation.isPending}
            remembered={remembered}
            spent={spent}
          />
        ) : (
          <WalletTopupUnavailable
            action={
              <Button
                nativeButton={false}
                render={
                  <a
                    aria-label={t(`${topupNs}.recharge.contact`, {
                      defaultValue: '联系我们开通',
                    })}
                    href={`mailto:${getSupportEmail()}`}
                  />
                }
                variant='secondary'
              >
                {t(`${topupNs}.recharge.contact`, {
                  defaultValue: '联系我们开通',
                })}
              </Button>
            }
          />
        )}
      </div>
      <WalletRecords
        error={
          records.isError
            ? errorMessage(records.error) ||
              t('page.console.wallet.bill.recordsError')
            : undefined
        }
        lines={lines}
        loading={records.isPending || events.isPending}
        onOpen={openLine}
        onRetry={() => void records.refetch()}
        statementsHref='/console/wallet/statements'
      />
      {webExtensions().map((extension) =>
        extension.WalletAside ? (
          <extension.WalletAside className='wk-aside' key={extension.name} />
        ) : null,
      )}
      <WalletRecordDialog
        account={scope.account}
        onClose={() => setRecord(null)}
        onPrint={(target) => navigate(printRecordHref(target, 'wallet'))}
        target={record}
      />
      {isRoot() ? (
        <RootTopupHistory
          key={ownerParam}
          onOpenChange={setHistoryOpen}
          open={historyOpen}
          owner={ownerParam}
        />
      ) : null}
    </ConsolePage>
  );
};

export default WalletPage;
