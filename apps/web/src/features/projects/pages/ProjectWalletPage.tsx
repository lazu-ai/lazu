/* R7 / R8 · the wallet with the projects switch on. Same page for an
 * unshared default project (R7) and a shared one (R8): four metrics, three
 * tabs (余额变动 · 充值记录/Invoice · 月账单), the top-up card with the
 * Stripe billing line, and the fixed DUBRIO LLC footnote. Members get the
 * "我的预算" page instead (S7.10). No self-built billing form exists. */
import { useQuery } from '@tanstack/react-query';
import dayjs from 'dayjs';
import { Download } from 'lucide-react';
import { useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Link,
  useLocation,
  useNavigate,
  useSearchParams,
} from 'react-router-dom';
import {
  AutoReloadCard,
  AutoReloadFailureNotice,
  type AutoReloadSettings,
  type AutoReloadState,
} from '../../../components/ui/auto-reload-card';
import { Button } from '../../../components/ui/button';
import ConsolePage from '../../../components/ui/console-page';
import { PaymentAdminTools } from '../../../components/ui/payment-admin-tools';
import { Tabs, TabsList, TabsTrigger } from '../../../components/ui/tabs';
import {
  TOPUP_MAX_DEFAULT,
  TOPUP_MIN_DEFAULT,
  TopupBar,
} from '../../../components/ui/topup-bar';
import { TopupRecord } from '../../../components/ui/topup-record';
import { useStatus } from '../../../context/Status';
import { useTopUpOffer, webExtensions } from '../../../extensions';
import { API } from '../../../helpers/api';
import { getMicroUSDPerUSD } from '../../../helpers/render';
import {
  openReservedWindow,
  reserveExternalWindow,
} from '../../../helpers/utils';
import { errorMessage, unwrap } from '../../../lib/api-error';
import { printRecordHref } from '../../../pages/Wallet/StatementsPage';
import {
  autoStateKey,
  WalletAutoDialog,
} from '../../../pages/Wallet/WalletAuto';
import { useWalletSummary } from '../../../pages/Wallet/walletData';
import {
  useWalletEvents,
  walletEventRow,
} from '../../../pages/Wallet/walletEvents';
import { buildDailyWalletLedger } from '../../../pages/Wallet/walletLedger';
import { useWalletScope } from '../../../pages/Wallet/walletScope';
import {
  WalletAutoFailed,
  WalletBalance,
  WalletCancelDialog,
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
} from '../../../pages/Wallet/WalletView';
import { canManageBilling, canTopUp as roleCanTopUp } from '../access';
import { validateTopUpAmount } from '../budget';
import {
  Card,
  Ledger,
  PjBadge,
  SectionHead,
  TableFoot,
  formatDay,
  formatDayTime,
  formatMonthDay,
} from '../components/atoms';
import { ShareBalanceCard } from '../components/ShareBalanceCard';
import { formatUSD, formatUSDShort } from '../money';
import { paymentDocumentPath } from '../paymentDocument';
import { useProject } from '../ProjectContext';
import {
  useInvalidateProject,
  useMyBudget,
  useMyProjectTokens,
  useProjectAutoReload,
  useProjectDetail,
  useProjectMembers,
  useProjectTopups,
  useProjectWallet,
} from '../queries';
import { projectsQueryRoot } from '../queryKeys';
import { errorReceipt, receipt } from '../receipt';
import { useOperationId } from '../useOperationId';
import type { ProjectAutoReload, ProjectTopup } from '../types';

type Tab = 'ledger' | 'topups' | 'monthly';

export default function ProjectWalletPage() {
  // Loads the wallet namespaces before either view renders.
  useTranslation(['projects', 'translation'], {
    nsMode: 'fallback',
  });
  const project = useProject();
  if (project.current?.isShared && !project.isManager) return <MyBudgetPage />;
  if (!project.current?.isShared) return <OwnWallet />;
  return <OwnerWallet />;
}

function WalletPaymentRecord() {
  const [params, setParams] = useSearchParams();
  const id = params.get('top_up_id')?.trim();
  if (!id) return null;
  return (
    <TopupRecord
      topupId={id}
      className='pj-topup-record'
      documentError={Boolean(params.get('document_error'))}
      onClose={() => {
        const next = new URLSearchParams(params);
        for (const key of [
          'top_up_id',
          'project_id',
          'document',
          'document_error',
        ])
          next.delete(key);
        setParams(next, { replace: true });
      }}
    />
  );
}

/** Paying, withdrawing a pending order and the billing portal, as both
 *  owner wallets use them. */
function useWalletPayments(
  minTopUp: number,
  maxTopUp: number,
  refetchTopups: () => Promise<unknown>,
) {
  const project = useProject();
  const paymentOperation = useOperationId();
  const [paying, setPaying] = useState(false);
  const [portalBusy, setPortalBusy] = useState(false);
  const pay = async (amount: number) => {
    if (
      !project.client ||
      !project.current ||
      validateTopUpAmount(amount, minTopUp, maxTopUp) !== 'ok'
    )
      return;
    setPaying(true);
    try {
      const { pay_link, top_up_id, payment_status } =
        await project.client.startTopup(
          project.current.id,
          amount,
          'stripe',
          paymentOperation.forInput(
            JSON.stringify([project.current.id, amount, 'stripe']),
          ),
        );
      paymentOperation.completed();
      if (payment_status === 'paid') {
        window.location.assign(
          `/console/wallet?project_id=${encodeURIComponent(project.current.id)}&top_up_id=${encodeURIComponent(top_up_id)}`,
        );
        return;
      }
      window.location.assign(pay_link);
    } catch (e) {
      errorReceipt(e);
    } finally {
      setPaying(false);
    }
  };
  /* Withdraws a pending order from the list; the row re-reads as canceled.
     Stripe's checkout page is expired with it, so nothing can land later. */
  const cancelTopup = async (topupId: string) => {
    if (!project.client || !project.current) return;
    try {
      await project.client.cancelTopup(project.current.id, topupId);
      await refetchTopups();
    } catch (e) {
      errorReceipt(e);
    }
  };
  const openPortal = async () => {
    if (!project.client || !project.current) return;
    const pending = reserveExternalWindow();
    setPortalBusy(true);
    try {
      const { url } = await project.client.getPortalUrl(project.current.id);
      openReservedWindow(pending, url);
    } catch (e) {
      pending?.close();
      errorReceipt(e);
    } finally {
      setPortalBusy(false);
    }
  };
  return { cancelTopup, openPortal, pay, paying, portalBusy };
}

function OwnerWallet() {
  const { t } = useTranslation(['projects', 'translation'], {
    nsMode: 'fallback',
  });
  const project = useProject();
  const statusState = useStatus();
  const wallet = useProjectWallet();
  const topups = useProjectTopups();
  const detail = useProjectDetail();
  const members = useProjectMembers({
    enabled: Boolean(project.current?.isShared),
  });
  const personalKeys = useMyProjectTokens({
    enabled: !project.current?.isShared,
  });
  const [period, setPeriod] = useState<'current' | 'previous'>('current');
  const [tab, setTab] = useState<Tab>('topups');
  const shared = Boolean(project.current?.isShared);
  const [searchParams] = useSearchParams();
  /* The Stripe return and both payment e-mails land here with the order id;
     the record card is pinned above the ledger until the reader closes it. */
  const recordId = searchParams.get('top_up_id')?.trim() || '';
  /* The owner's auto-reload: the one setting, read once here and shared by
     the notice at the top and the row under the top-up bar. */
  const autoReload = useOwnerAutoReload(project.isOwner);
  const [autoReloadEditor, setAutoReloadEditor] = useState(
    searchParams.get('auto_reload') === 'card',
  );

  const anchor = period === 'current' ? dayjs() : dayjs().subtract(1, 'month');
  const rangeFrom = anchor.startOf('month');
  const rangeTo =
    period === 'current' ? dayjs().endOf('day') : anchor.endOf('month');
  const historicalWallet = useQuery({
    queryKey: [
      ...projectsQueryRoot(project.current?.id),
      'wallet-period',
      rangeFrom.unix(),
      rangeTo.unix(),
    ],
    queryFn: () =>
      project.client!.getWallet(project.current!.id, {
        start_timestamp: rangeFrom.unix(),
        end_timestamp: rangeTo.unix() + 1,
      }),
    enabled: Boolean(
      project.client && project.current && period === 'previous',
    ),
  });
  const browserTimezone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  const ledgerQuery = useQuery({
    queryKey: [
      ...projectsQueryRoot(project.current?.id),
      'wallet-ledger',
      rangeFrom.unix(),
      rangeTo.unix(),
      browserTimezone,
    ],
    queryFn: async () => {
      const res = await API.get('/api/user/wallet/ledger', {
        params: {
          start_timestamp: rangeFrom.unix(),
          end_timestamp: rangeTo.add(1, 'second').unix(),
          timezone: browserTimezone,
          timezone_offset_minutes: new Date().getTimezoneOffset(),
          project_id: project.current?.id,
        },
        skipErrorHandler: true,
      } as never);
      return (
        unwrap<{ items?: Parameters<typeof buildDailyWalletLedger>[0] }>(res) ??
        {}
      );
    },
    enabled: tab === 'ledger',
  });
  const ledgerRows = useMemo(
    () =>
      buildDailyWalletLedger(
        ledgerQuery.data?.items || [],
        getMicroUSDPerUSD(),
      ),
    [ledgerQuery.data],
  );

  const w = wallet.data;
  /* The range the server will accept: /api/status carries the operator's
     floor and the fixed ceiling; the defaults only cover a status that has
     not loaded, and the server refuses anything outside its own range. */
  const minTopUp =
    Number(statusState?.status?.stripe_min_topup) || TOPUP_MIN_DEFAULT;
  const maxTopUp =
    Number(statusState?.status?.stripe_max_topup) || TOPUP_MAX_DEFAULT;
  const projectSettings = detail.data?.settings;
  const canTopUp =
    w?.capabilities?.can_topup ??
    (projectSettings
      ? roleCanTopUp(project.role, projectSettings)
      : project.isOwner);
  // A top-up offer follows the wallet owner's payments, and what extensions
  // show beside the wallet belongs to the owner, so both are owner-only.
  const firstTopup = useTopUpOffer(canTopUp && project.isOwner);
  const canPortal =
    (w?.capabilities?.can_manage_billing ?? canManageBilling(project.role)) &&
    project.isOwner;
  const monthTopups = (topups.data?.items ?? []).filter(
    (x) => x.created_at >= rangeFrom.unix() && x.created_at <= rangeTo.unix(),
  );

  const { cancelTopup, openPortal, pay, paying, portalBusy } =
    useWalletPayments(minTopUp, maxTopUp, topups.refetch);

  const exportCsv = () => {
    const rows = topups.data?.items ?? [];
    const header = [
      'date',
      'amount_usd',
      'paid_by',
      'method',
      'invoice',
      'bill_to',
      'status',
    ];
    const body = rows.map((x) =>
      [
        formatDay(x.created_at),
        (x.paid_amount_microusd / 1e6).toFixed(2),
        x.paid_by?.username ?? '',
        x.method,
        x.invoice?.number ?? '',
        x.invoice?.bill_to?.name ?? '',
        x.payment_status,
      ].join(','),
    );
    const blob = new Blob([[header.join(','), ...body].join('\n')], {
      type: 'text/csv;charset=utf-8;',
    });
    const link = document.createElement('a');
    link.href = URL.createObjectURL(blob);
    link.download = `${project.currentName}-topups.csv`;
    link.click();
    URL.revokeObjectURL(link.href);
  };

  const cap = w?.project_cap;
  const capPct =
    cap && cap.cap_microusd
      ? Math.round((cap.spent_microusd / cap.cap_microusd) * 100)
      : null;
  const allocation = detail.data?.allocation.member_caps_microusd ?? 0;

  return (
    <ConsolePage
      appearance='review'
      className='pj-page pj-wallet-page'
      title={t('projects.wallet.title')}
      description={
        shared
          ? t('projects.wallet.ledeShared', { project: project.currentName })
          : t('projects.wallet.ledeOwn', { project: project.currentName })
      }
      actions={
        <>
          <Tabs
            onValueChange={(v) => setPeriod(v as 'current' | 'previous')}
            value={period}
          >
            <TabsList>
              <TabsTrigger value='current'>
                {t('projects.wallet.thisMonth')}
              </TabsTrigger>
              <TabsTrigger value='previous'>
                {t('projects.wallet.lastMonth')}
              </TabsTrigger>
            </TabsList>
          </Tabs>
          <PaymentAdminTools />
          <Button onClick={exportCsv} size='sm' variant='secondary'>
            <Download aria-hidden='true' size={14} />
            {t('projects.wallet.exportCsv')}
          </Button>
        </>
      }
    >
      <WalletPaymentRecord />
      <Ledger
        items={[
          {
            key: 'balance',
            label: shared
              ? t('projects.wallet.projectBalance')
              : t('projects.wallet.balance'),
            value: formatUSD(w?.balance_microusd),
            hint:
              w?.days_left !== null && w?.days_left !== undefined
                ? t('projects.wallet.balanceHint', {
                    daily: formatUSD(w.daily_avg_microusd ?? 0),
                    days: w.days_left,
                    date: formatMonthDay(
                      Math.floor(Date.now() / 1000) + w.days_left * 86_400,
                    ),
                  })
                : t('projects.wallet.balanceHintFlat', {
                    daily: formatUSD(w?.daily_avg_microusd ?? 0),
                  }),
          },
          {
            key: 'spent',
            label: t('projects.wallet.monthSpent'),
            value: formatUSD(
              period === 'previous'
                ? historicalWallet.data?.period_spend_microusd
                : w?.month_spend_microusd,
            ),
            hint: shared
              ? t('projects.wallet.monthSpentHintShared', {
                  people: members.data?.length ?? 0,
                })
              : t('projects.wallet.monthSpentHintOwn', {
                  keys: personalKeys.data?.length ?? '—',
                }),
          },
          {
            key: 'topup',
            label: t('projects.wallet.monthTopup'),
            value: formatUSD(
              period === 'previous'
                ? historicalWallet.data?.period_topup_microusd
                : w?.month_topup_microusd,
            ),
            hint: monthTopups.length
              ? t('projects.wallet.monthTopupHint', {
                  count: monthTopups.length,
                  dates: monthTopups
                    .map((x) => formatMonthDay(x.created_at))
                    .join('、'),
                  who: shared
                    ? t('projects.wallet.you')
                    : t('projects.wallet.yourself'),
                })
              : t('projects.wallet.monthTopupNone'),
          },
          shared
            ? {
                key: 'cap',
                label: t('projects.members.ledger.cap'),
                value:
                  cap?.cap_microusd != null
                    ? formatUSD(cap.cap_microusd)
                    : t('projects.budget.notSet'),
                hint:
                  cap?.cap_microusd != null
                    ? t('projects.wallet.capHint', {
                        pct: capPct ?? 0,
                        allocation: formatUSDShort(allocation),
                      })
                    : t('projects.members.ledger.capNone'),
              }
            : {
                key: 'keys',
                label: t('projects.member.myKeys'),
                value: personalKeys.data
                  ? String(personalKeys.data.length)
                  : '—',
                hint: t('projects.wallet.ownKeysHint'),
              },
        ]}
      />
      <ShareBalanceCard />
      {project.isOwner ? (
        <AutoReloadFailureNoticeSlot
          autoReload={autoReload}
          balanceUSD={
            w?.balance_microusd == null
              ? null
              : w.balance_microusd / getMicroUSDPerUSD()
          }
          onChangeCard={() => setAutoReloadEditor(true)}
          onTopUp={(amount) => void pay(amount)}
        />
      ) : null}
      {canTopUp ? (
        <TopupBar
          balancePending={wallet.isPending}
          balanceUSD={
            w?.balance_microusd == null
              ? null
              : w.balance_microusd / getMicroUSDPerUSD()
          }
          bonusLabel={firstTopup.bonusLabel}
          bonusUSD={firstTopup.bonusUSD}
          className='pj-topup-bar'
          dailyAvgUSD={
            w?.daily_avg_microusd
              ? w.daily_avg_microusd / getMicroUSDPerUSD()
              : null
          }
          max={maxTopUp}
          method={t('page.console.wallet.topupBar.methodStripe')}
          min={minTopUp}
          note={
            <>
              {firstTopup.note}
              {firstTopup.note && (shared || canPortal) ? ' · ' : null}
              {shared ? t('projects.wallet.topUpSubShared') : null}
              {canPortal ? (
                <>
                  {shared ? ' · ' : null}
                  <button
                    className='pj-linkbtn'
                    disabled={portalBusy}
                    onClick={() => void openPortal()}
                    type='button'
                  >
                    {t('projects.wallet.portalLink')}
                  </button>
                </>
              ) : null}
            </>
          }
          onPay={(value) => void pay(value)}
          paying={paying}
          title={t('projects.wallet.topUpTitle')}
        />
      ) : (
        <p className='pj-sub pj-topup-restricted'>
          {t('projects.wallet.topUpRestricted')}
        </p>
      )}
      {project.isOwner ? (
        <OwnerAutoReload
          autoReload={autoReload}
          openEditor={autoReloadEditor}
        />
      ) : null}
      {project.isOwner
        ? webExtensions().map((extension) =>
            extension.WalletAside ? (
              <extension.WalletAside key={extension.name} />
            ) : null,
          )
        : null}
      <div>
        <div>
          <div className='pj-tabs'>
            {(['ledger', 'topups', 'monthly'] as Tab[]).map((value) => (
              <button
                className='pj-tabs__btn'
                data-on={tab === value || undefined}
                data-owns-chrome=''
                key={value}
                onClick={() => setTab(value)}
                type='button'
              >
                {t(
                  `projects.wallet.tab.${value}${shared && value !== 'ledger' ? 'Shared' : ''}`,
                )}
              </button>
            ))}
          </div>
          {tab === 'topups' ? (
            <TopupTable
              rows={monthTopups}
              loading={topups.isLoading}
              own={!shared}
              projectId={project.current?.id ?? ''}
              highlightId={recordId}
              canTopUp={Boolean(canTopUp)}
              onCancel={cancelTopup}
            />
          ) : null}
          {tab === 'ledger' ? (
            <Card className='pj-table-card' pad={false}>
              <table className='pj-table'>
                <thead>
                  <tr>
                    <th>{t('projects.wallet.ledger.date')}</th>
                    <th className='pj-r'>
                      {t('projects.wallet.ledger.spend')}
                    </th>
                    <th className='pj-r'>
                      {t('projects.wallet.ledger.credit')}
                    </th>
                    <th className='pj-r'>
                      {t('projects.wallet.ledger.balance')}
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {ledgerRows.map((row) => (
                    <tr key={row.id}>
                      <td className='pj-mono pj-small'>
                        <Link
                          to={`/console/usage?tab=logs&project_id=${project.current?.id ?? ''}&start_timestamp=${dayjs(row.date).startOf('day').unix()}&end_timestamp=${dayjs(row.date).endOf('day').unix()}`}
                        >
                          {dayjs(row.date).format('MM-DD')}
                        </Link>
                      </td>
                      <td className='pj-r pj-num'>
                        {row.spend ? `−${row.spend.toFixed(2)}` : '—'}
                      </td>
                      <td className='pj-r pj-num'>
                        {row.credit ? `+${row.credit.toFixed(2)}` : '—'}
                      </td>
                      <td className='pj-r pj-num'>{row.balance.toFixed(2)}</td>
                    </tr>
                  ))}
                  {!ledgerRows.length ? (
                    <tr>
                      <td className='pj-muted' colSpan={4}>
                        {ledgerQuery.isLoading
                          ? t('projects.common.loading')
                          : ledgerQuery.isError
                            ? errorMessage(ledgerQuery.error)
                            : t('projects.wallet.ledger.empty')}
                      </td>
                    </tr>
                  ) : null}
                </tbody>
              </table>
            </Card>
          ) : null}
          {tab === 'monthly' ? (
            <Card className='pj-table-card' pad={false}>
              <table className='pj-table'>
                <thead>
                  <tr>
                    <th>
                      {shared
                        ? t('projects.wallet.monthly.person')
                        : t('projects.wallet.monthly.key')}
                    </th>
                    <th className='pj-r'>
                      {t('projects.wallet.monthly.spent')}
                    </th>
                    <th>{t('projects.wallet.monthly.budget')}</th>
                  </tr>
                </thead>
                <tbody>
                  {shared ? (
                    (members.data ?? []).map((m) => (
                      <tr key={m.user_id}>
                        <td>{m.username}</td>
                        <td className='pj-r pj-num'>
                          {formatUSD(m.month_spend_microusd)}
                        </td>
                        <td className='pj-muted'>
                          {m.budget_microusd === null
                            ? t('projects.budget.unlimited')
                            : formatUSDShort(m.budget_microusd)}
                        </td>
                      </tr>
                    ))
                  ) : (
                    <tr>
                      <td className='pj-muted' colSpan={3}>
                        {t('projects.wallet.monthly.ownHint')}
                      </td>
                    </tr>
                  )}
                </tbody>
              </table>
              <TableFoot
                left={t('projects.wallet.monthly.foot')}
                right={t('projects.wallet.usd')}
              />
            </Card>
          ) : null}
          <Card className='pj-footnote'>
            <strong>{t('projects.wallet.footnoteTitle')}</strong>
            <p>{t('projects.wallet.footnoteBody')}</p>
          </Card>
        </div>
      </div>
    </ConsolePage>
  );
}

/* ------------------------------------------- the owner's unshared wallet */

const NS_VIEW = 'page.console.wallet.view';

/** A project order as a row of 付款记录. */
const walletRowFromProject = (
  row: ProjectTopup,
  projectId: string,
  highlightId: string,
): WalletRow => {
  const perUSD = getMicroUSDPerUSD();
  const paid = row.payment_status === 'paid';
  return {
    creditUSD: paid ? row.credited_microusd / perUSD : null,
    highlight: Boolean(highlightId) && row.id === highlightId,
    id: row.id,
    invoice: !paid
      ? null
      : row.invoice_status === 'ready' && row.invoice?.number
        ? {
            href: paymentDocumentPath(projectId, row.id, 'invoice_page'),
            number: row.invoice.number,
          }
        : row.invoice_status === 'pending'
          ? 'pending'
          : 'none',
    auto: row.method === 'auto_reload',
    method: row.method,
    paidUSD: (row.paid_amount_microusd || row.credited_microusd) / perUSD,
    receiptHref: row.receipt_url
      ? paymentDocumentPath(projectId, row.id, 'receipt')
      : null,
    status: row.payment_status,
    when: row.created_at,
  };
};

/** The wallet of the owner's own (unshared) project: the board's one page.
 *  A shared project keeps the team wallet below. */
function OwnWallet() {
  const { t } = useTranslation(['projects', 'translation'], {
    nsMode: 'fallback',
  });
  const navigate = useNavigate();
  const project = useProject();
  const statusState = useStatus();
  const scope = useWalletScope();
  const wallet = useProjectWallet();
  const topups = useProjectTopups();
  const detail = useProjectDetail();
  const [searchParams, setSearchParams] = useSearchParams();
  const location = useLocation();
  const recordId = searchParams.get('top_up_id')?.trim() || '';
  const projectId = project.current?.id ?? '';
  const summary = useWalletSummary(projectId || undefined);
  const [eventsStart] = useState(
    () => Math.floor(Date.now() / 1000) - 365 * 86_400,
  );
  const events = useWalletEvents(eventsStart, project.isOwner);
  const autoReload = useOwnerAutoReload(project.isOwner);
  /* 设置, the overview's 开启自动充值 (#auto-reload) and the failure
     notice's 更换卡 all open the same dialog. */
  const [autoOpen, setAutoOpen] = useState(
    searchParams.get('auto_reload') === 'card' ||
      location.hash === '#auto-reload',
  );
  const [record, setRecord] = useState<WalletRecordTarget | null>(null);
  const [canceling, setCanceling] = useState<string | null>(null);
  const [cancelBusy, setCancelBusy] = useState(false);
  const minTopUp =
    Number(statusState?.status?.stripe_min_topup) || TOPUP_MIN_DEFAULT;
  const maxTopUp =
    Number(statusState?.status?.stripe_max_topup) || TOPUP_MAX_DEFAULT;
  const w = wallet.data;
  const projectSettings = detail.data?.settings;
  const canTopUp =
    w?.capabilities?.can_topup ??
    (projectSettings
      ? roleCanTopUp(project.role, projectSettings)
      : project.isOwner);
  const firstTopup = useTopUpOffer(canTopUp && project.isOwner);
  const canPortal =
    (w?.capabilities?.can_manage_billing ?? canManageBilling(project.role)) &&
    project.isOwner;
  const { cancelTopup, openPortal, pay, paying, portalBusy } =
    useWalletPayments(minTopUp, maxTopUp, topups.refetch);

  const balance =
    w?.balance_microusd == null
      ? null
      : w.balance_microusd / getMicroUSDPerUSD();
  const items = topups.data?.items ?? [];
  const paidBefore = items.some((row) => row.payment_status === 'paid');
  const spent = balance !== null && balance <= 0 && paidBefore;
  const state = autoReload.state;
  const openAuto = () => setAutoOpen(true);
  const closeRecord = () => {
    const next = new URLSearchParams(searchParams);
    for (const key of ['top_up_id', 'project_id', 'document', 'document_error'])
      next.delete(key);
    setSearchParams(next, { replace: true });
  };

  /* A pending order keeps its own checkout page: paying it later credits
     this row. Past its deadline only the withdrawal is left. */
  const payLinkOf = (id: string) => {
    const row = items.find((item) => item.id === id);
    return row?.pay_link && (!row.pay_by || row.pay_by * 1000 > Date.now())
      ? row.pay_link
      : null;
  };
  const resume = (id: string) => {
    const link = payLinkOf(id);
    if (link) window.location.assign(link);
  };
  const pendingActions = canTopUp
    ? {
        cancel: (id: string) => setCanceling(id),
        resume: (id: string) => (payLinkOf(id) ? resume(id) : undefined),
      }
    : undefined;
  const lines: WalletLine[] = [
    ...items.map((row) => ({
      row: walletRowFromProject(row, projectId, recordId),
      type: 'topup' as const,
    })),
    ...(events.data ?? [])
      .map((item) => walletEventRow(item, t))
      .filter((row): row is WalletEventRow => row !== null)
      .map((row) => ({ row, type: 'event' as const })),
  ];
  const cancelRow = items.find((item) => item.id === canceling);

  return (
    <ConsolePage
      actions={
        <>
          <WalletMeta
            account={scope.account}
            asOf={Math.floor(Date.now() / 1000)}
          />
          <PaymentAdminTools />
        </>
      }
      appearance='review'
      className='pj-page wk-page'
      title={t('page.console.wallet.title')}
    >
      {spent ? (
        <WalletStop
          action={
            project.isOwner && state && !state.enabled ? (
              <Button onClick={openAuto} size='sm' variant='secondary'>
                {t(`${NS_VIEW}.stopAuto`)}
              </Button>
            ) : null
          }
        />
      ) : null}
      {project.isOwner &&
      state?.enabled &&
      state.pausedReason === 'card_declined' ? (
        <WalletAutoFailed
          actions={
            <>
              <Button
                disabled={autoReload.busy}
                onClick={() => void autoReload.changeCard()}
                size='sm'
                variant='secondary'
              >
                {t('page.console.wallet.autoReload.failChangeCard')}
              </Button>
              <Button
                disabled={paying}
                onClick={() => void pay(state.amountUSD)}
                size='sm'
                variant='secondary'
              >
                {t('page.console.wallet.autoReload.failTopUp', {
                  amount: `$${state.amountUSD.toLocaleString('en-US')}`,
                })}
              </Button>
            </>
          }
          body={
            balance === null
              ? t('page.console.wallet.autoReload.failBodyShort', {
                  card: state.cardLabel ?? '',
                  date: formatDayTime(autoReload.failedAt),
                })
              : t('page.console.wallet.autoReload.failBody', {
                  balance: `$${balance.toLocaleString('en-US', { maximumFractionDigits: 2, minimumFractionDigits: 2 })}`,
                  card: state.cardLabel ?? '',
                  date: formatDayTime(autoReload.failedAt),
                  threshold: `$${state.thresholdUSD.toLocaleString('en-US')}`,
                })
          }
          title={t('page.console.wallet.autoReload.failTitle')}
        />
      ) : null}
      {recordId ? (
        <WalletPinned
          onCancel={canTopUp ? (id) => setCanceling(id) : undefined}
          onClose={closeRecord}
          onOpen={(id) => setRecord({ id, type: 'topup' })}
          onResume={
            canTopUp && payLinkOf(recordId) ? (id) => resume(id) : undefined
          }
          projectId={projectId || undefined}
          topupId={recordId}
        />
      ) : null}
      <div className='wk-toprow'>
        <WalletBalance
          balanceUSD={balance}
          pending={wallet.isPending}
          spent={spent}
          summary={summary}
        />
        {canTopUp ? (
          <WalletTopup
            auto={
              project.isOwner && state
                ? {
                    label: `${t('page.console.wallet.autoReload.title')} · ${t(
                      `page.console.wallet.autoReload.${autoStateKey(state, paidBefore)}`,
                    )}`,
                    value:
                      !state.configured && !paidBefore ? (
                        t(`${NS_VIEW}.auto.afterFirst`)
                      ) : (
                        <>
                          {state.enabled && !state.pausedReason
                            ? `${t(`${NS_VIEW}.auto.rule`, {
                                amount: `$${state.amountUSD.toLocaleString('en-US')}`,
                                threshold: `$${state.thresholdUSD.toLocaleString('en-US')}`,
                              })}　`
                            : ''}
                          <button
                            className='wk-link'
                            data-owns-chrome=''
                            onClick={openAuto}
                            type='button'
                          >
                            {t(`${NS_VIEW}.auto.settings`)}
                          </button>
                        </>
                      ),
                  }
                : null
            }
            balanceUSD={balance}
            billing={
              canPortal ? (
                <button
                  className='wk-link'
                  data-owns-chrome=''
                  disabled={portalBusy}
                  onClick={() => void openPortal()}
                  type='button'
                >
                  {t(`${NS_VIEW}.manage`)} ↗
                </button>
              ) : undefined
            }
            bonusLabel={firstTopup.bonusLabel}
            bonusUSD={firstTopup.bonusUSD}
            first={!topups.isPending && !paidBefore}
            key={`${minTopUp}-${maxTopUp}`}
            max={maxTopUp}
            min={minTopUp}
            note={firstTopup.note}
            onPay={(amount) => void pay(amount)}
            paying={paying}
            spent={spent}
          />
        ) : (
          <WalletTopupUnavailable
            action={
              <p className='pj-sub pj-topup-restricted'>
                {t('projects.wallet.topUpRestricted')}
              </p>
            }
          />
        )}
      </div>
      <WalletRecords
        error={topups.isError ? errorMessage(topups.error) : undefined}
        lines={lines}
        loading={topups.isPending || (project.isOwner && events.isPending)}
        onOpen={(line) =>
          setRecord(
            line.type === 'topup'
              ? { id: line.row.id, type: 'topup' }
              : { row: line.row, type: 'event' },
          )
        }
        onRetry={() => void topups.refetch()}
        pendingActions={pendingActions}
        statementsHref='/console/wallet/statements'
      />
      {project.isOwner
        ? webExtensions().map((extension) =>
            extension.WalletAside ? (
              <extension.WalletAside
                className='wk-aside'
                key={extension.name}
              />
            ) : null,
          )
        : null}
      <WalletRecordDialog
        account={scope.account}
        onCancelOrder={
          canTopUp
            ? (id) => {
                setRecord(null);
                setCanceling(id);
              }
            : undefined
        }
        onClose={() => setRecord(null)}
        onPrint={(target) => navigate(printRecordHref(target, 'wallet'))}
        onResume={
          canTopUp && record?.type === 'topup' && payLinkOf(record.id)
            ? (id) => resume(id)
            : undefined
        }
        projectId={projectId || undefined}
        target={record}
      />
      <WalletCancelDialog
        amountUSD={
          cancelRow
            ? (cancelRow.paid_amount_microusd || cancelRow.credited_microusd) /
              getMicroUSDPerUSD()
            : null
        }
        busy={cancelBusy}
        onClose={() => setCanceling(null)}
        onConfirm={async () => {
          if (!canceling) return;
          setCancelBusy(true);
          try {
            await cancelTopup(canceling);
            receipt(t(`${NS_VIEW}.canceled`));
            if (canceling === recordId) closeRecord();
          } finally {
            setCancelBusy(false);
            setCanceling(null);
          }
        }}
        open={canceling !== null}
      />
      {project.isOwner ? (
        <WalletAutoDialog
          handlers={autoReload}
          onClose={() => {
            setAutoOpen(false);
            if (location.hash || searchParams.get('auto_reload')) {
              const next = new URLSearchParams(searchParams);
              next.delete('auto_reload');
              setSearchParams(next, { replace: true });
            }
          }}
          open={autoOpen}
          state={state}
        />
      ) : null}
    </ConsolePage>
  );
}

function TopupTable({
  rows,
  loading,
  own,
  projectId,
  highlightId = '',
  canTopUp = false,
  onCancel,
}: {
  rows: ProjectTopup[];
  loading: boolean;
  own: boolean;
  projectId: string;
  highlightId?: string;
  /* Whether the reader may pay: a pending row then offers its checkout
     page back and a way to withdraw the order. */
  canTopUp?: boolean;
  onCancel?: (topupId: string) => void | Promise<void>;
}) {
  const { t } = useTranslation(['projects', 'translation'], {
    nsMode: 'fallback',
  });
  const [canceling, setCanceling] = useState<string | null>(null);
  const statusBadge = (row: ProjectTopup) => {
    if (row.payment_status === 'paid')
      return <PjBadge>{t('projects.wallet.status.paid')}</PjBadge>;
    if (row.payment_status === 'pending')
      return (
        <>
          <PjBadge tone='warn'>{t('projects.wallet.status.pending')}</PjBadge>
          {row.pay_by ? (
            <span className='pj-sub'>
              {t('projects.wallet.payBy', { time: formatDayTime(row.pay_by) })}
            </span>
          ) : null}
        </>
      );
    if (row.payment_status === 'canceled')
      return <PjBadge>{t('projects.wallet.status.canceled')}</PjBadge>;
    return (
      <PjBadge tone='bad'>
        {t(`projects.wallet.status.${row.payment_status}`)}
      </PjBadge>
    );
  };
  const cancel = async (topupId: string) => {
    if (!onCancel) return;
    setCanceling(topupId);
    try {
      await onCancel(topupId);
    } finally {
      setCanceling(null);
    }
  };
  return (
    <Card className='pj-table-card' pad={false}>
      <table className='pj-table'>
        <thead>
          <tr>
            <th>{t('projects.wallet.col.date')}</th>
            <th className='pj-r'>{t('projects.wallet.col.amount')}</th>
            <th>{t('projects.wallet.col.payer')}</th>
            <th>{t('projects.wallet.col.method')}</th>
            <th>{t('projects.wallet.doc.invoice')}</th>
            <th>{t('projects.wallet.col.status')}</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => (
            <tr
              className='pj-row'
              data-highlight={row.id === highlightId || undefined}
              key={row.id}
            >
              <td className='pj-mono pj-small pj-nowrap'>
                {formatDay(row.created_at)}
              </td>
              <td className='pj-r pj-num pj-strong'>
                {formatUSD(row.paid_amount_microusd)}
              </td>
              <td className='pj-nowrap'>
                {row.paid_by?.username ?? '—'}
                {own ? `（${t('projects.wallet.yourself')}）` : ''}
              </td>
              <td className='pj-muted pj-small pj-nowrap'>{row.method}</td>
              <td>
                {row.invoice_status === 'ready' && row.invoice ? (
                  <>
                    <span className='pj-mono pj-small'>
                      {row.invoice.number}
                    </span>
                    <span className='pj-sub'>
                      Bill to {row.invoice.bill_to?.name ?? '—'}
                    </span>
                  </>
                ) : row.invoice_status === 'pending' ? (
                  <span className='pj-sub'>
                    {t('projects.wallet.invoicePending')}
                  </span>
                ) : row.invoice_status === 'failed' ? (
                  <span className='pj-errt'>
                    {t('projects.wallet.invoiceFailed')}
                  </span>
                ) : (
                  <span className='pj-sub'>
                    {t('projects.wallet.invoiceLegacy')}
                  </span>
                )}
              </td>
              <td>{statusBadge(row)}</td>
              <td className='pj-r'>
                {row.payment_status === 'pending' && canTopUp ? (
                  /* The order's own checkout page, not a new order: paying it
                     later credits this row. Past its deadline only the
                     withdrawal is left; Stripe's own expiry closes it soon. */
                  <span className='pj-ra'>
                    {row.pay_link &&
                    (!row.pay_by || row.pay_by * 1000 > Date.now()) ? (
                      <Button
                        render={
                          <a
                            aria-label={t('projects.wallet.continuePay')}
                            href={row.pay_link}
                            rel='noreferrer'
                          />
                        }
                        size='sm'
                        variant='primary'
                      >
                        {t('projects.wallet.continuePay')}
                      </Button>
                    ) : null}
                    <Button
                      disabled={canceling === row.id}
                      loading={canceling === row.id}
                      onClick={() => void cancel(row.id)}
                      size='sm'
                      variant='ghost'
                    >
                      {t('projects.wallet.cancelOrder')}
                    </Button>
                  </span>
                ) : (
                  <span className='pj-ra'>
                    {/* The hosted Invoice page, not the PDF: Stripe prints
                      "Pay online" on the PDF of a paid Checkout Invoice. */}
                    <Button
                      disabled={
                        row.invoice_status !== 'ready' ||
                        !row.invoice?.hosted_url
                      }
                      render={
                        <a
                          aria-label={t('projects.wallet.doc.invoice')}
                          href={paymentDocumentPath(
                            projectId,
                            row.id,
                            'invoice_page',
                          )}
                          rel='noreferrer'
                          target='_blank'
                        />
                      }
                      size='sm'
                      variant='ghost'
                    >
                      {t('projects.wallet.doc.invoice')}
                    </Button>
                    <Button
                      disabled={!row.receipt_url}
                      render={
                        <a
                          aria-label={t('projects.wallet.doc.receipt')}
                          href={paymentDocumentPath(
                            projectId,
                            row.id,
                            'receipt',
                          )}
                          rel='noreferrer'
                          target='_blank'
                        />
                      }
                      size='sm'
                      variant='ghost'
                    >
                      {t('projects.wallet.doc.receipt')}
                    </Button>
                  </span>
                )}
              </td>
            </tr>
          ))}
          {!rows.length ? (
            <tr>
              <td className='pj-muted' colSpan={7}>
                {loading
                  ? t('projects.common.loading')
                  : t('projects.wallet.noTopups')}
              </td>
            </tr>
          ) : null}
        </tbody>
      </table>
      <TableFoot
        left={
          own
            ? t('projects.wallet.topupFootOwn')
            : t('projects.wallet.topupFoot')
        }
        right={t('projects.wallet.usd')}
      />
    </Card>
  );
}

/* ------------------------------------------------------- auto-reload (G2) */

/* An answer that is not the auto-reload shape (a stub, a proxy page) is no
   answer: the row then draws nothing rather than an invented "off". */
const toAutoReloadState = (
  data: ProjectAutoReload | undefined,
): AutoReloadState | null => {
  if (!data || typeof data.enabled !== 'boolean') return null;
  return {
    configured: Boolean(data.configured),
    enabled: data.enabled,
    thresholdUSD: Number(data.threshold_usd) || 0,
    amountUSD: Number(data.amount_usd) || 0,
    monthlyCapUSD: Number(data.monthly_cap_usd) || 0,
    cardLabel: data.card?.label ?? null,
    setupPending: Boolean(data.setup_pending),
    pausedReason: data.paused_reason || '',
    lastReload: data.last_reload
      ? {
          amountUSD: Number(data.last_reload.amount_usd) || 0,
          completedAt: Number(data.last_reload.completed_at) || 0,
        }
      : null,
    monthSpentUSD: Number(data.month_spent_usd) || 0,
    minAmountUSD: Number(data.min_amount_usd) || TOPUP_MIN_DEFAULT,
    maxAmountUSD: Number(data.max_amount_usd) || TOPUP_MAX_DEFAULT,
  };
};

const toSettingsBody = (settings: AutoReloadSettings) => ({
  threshold_usd: settings.thresholdUSD,
  amount_usd: settings.amountUSD,
  monthly_cap_usd: settings.monthlyCapUSD,
});

/** Reads the owner's auto-reload and settles a return from Stripe: the
 *  `session_id` the card-save page came back with is confirmed server-side,
 *  the parameters are stripped, and the row shows the card at once. */
function useOwnerAutoReload(enabled: boolean) {
  const { t } = useTranslation();
  const project = useProject();
  const query = useProjectAutoReload({ enabled });
  const invalidate = useInvalidateProject();
  const [params, setParams] = useSearchParams();
  const [busy, setBusy] = useState(false);
  const returned = params.get('auto_reload');
  const sessionId = params.get('session_id') || '';
  const confirmed = useRef('');
  useEffect(() => {
    if (!enabled || !project.client || !project.current) return;
    if (returned !== 'saved' && returned !== 'canceled') return;
    const key = `${returned}:${sessionId}`;
    if (confirmed.current === key) return;
    confirmed.current = key;
    const client = project.client;
    const projectId = project.current.id;
    const finish = () => {
      const next = new URLSearchParams(params);
      next.delete('auto_reload');
      next.delete('session_id');
      setParams(next, { replace: true });
    };
    if (returned === 'canceled') {
      receipt(t('page.console.wallet.autoReload.receiptCanceled'));
      finish();
      return;
    }
    if (!sessionId) {
      finish();
      return;
    }
    void (async () => {
      try {
        const data = await client.confirmAutoReloadSetup(projectId, sessionId);
        if (data.card) {
          receipt(t('page.console.wallet.autoReload.receiptCardSaved'));
        }
      } catch (e) {
        errorReceipt(e);
      } finally {
        void invalidate('wallet');
        finish();
      }
    })();
  }, [
    enabled,
    project.client,
    project.current,
    returned,
    sessionId,
    params,
    setParams,
    invalidate,
    t,
  ]);

  const run = async (
    work: (
      client: NonNullable<typeof project.client>,
      id: string,
    ) => Promise<void>,
  ) => {
    if (!project.client || !project.current) return false;
    setBusy(true);
    try {
      await work(project.client, project.current.id);
      return true;
    } catch (e) {
      errorReceipt(e);
      return false;
    } finally {
      setBusy(false);
    }
  };
  const saveCard = (settings: AutoReloadSettings) =>
    run(async (client, id) => {
      const { setup_link } = await client.startAutoReloadSetup(
        id,
        toSettingsBody(settings),
      );
      receipt(t('page.console.wallet.autoReload.receiptOpening'));
      window.location.assign(setup_link);
    });
  const turnOn = (settings: AutoReloadSettings) =>
    run(async (client, id) => {
      await client.updateAutoReload(id, {
        ...toSettingsBody(settings),
        enabled: true,
      });
      receipt(t('page.console.wallet.autoReload.receiptOn'));
      await invalidate('wallet');
    });
  const save = (settings: AutoReloadSettings) =>
    run(async (client, id) => {
      await client.updateAutoReload(id, toSettingsBody(settings));
      receipt(t('page.console.wallet.autoReload.receiptSaved'));
      await invalidate('wallet');
    });
  const turnOff = () =>
    run(async (client, id) => {
      await client.disableAutoReload(id);
      receipt(t('page.console.wallet.autoReload.receiptOff'));
      await invalidate('wallet');
    });
  const changeCard = () =>
    run(async (client, id) => {
      const { setup_link } = await client.startAutoReloadSetup(id, {});
      receipt(t('page.console.wallet.autoReload.receiptOpening'));
      window.location.assign(setup_link);
    });

  return {
    pending: query.isPending,
    state: toAutoReloadState(query.data),
    failedAt: query.data?.last_failed_at ?? 0,
    busy,
    saveCard,
    turnOn,
    save,
    turnOff,
    changeCard,
  };
}

type OwnerAutoReloadHandle = ReturnType<typeof useOwnerAutoReload>;

function OwnerAutoReload({
  autoReload,
  onCancel,
  openEditor,
}: {
  autoReload: OwnerAutoReloadHandle;
  onCancel?: () => void;
  openEditor: boolean;
}) {
  return (
    <AutoReloadCard
      busy={autoReload.busy}
      className='pj-auto-reload'
      onSave={(settings) => void autoReload.save(settings)}
      onSaveCard={(settings) => void autoReload.saveCard(settings)}
      onTurnOff={() => void autoReload.turnOff()}
      onCancel={onCancel}
      onTurnOn={(settings) => void autoReload.turnOn(settings)}
      openEditor={openEditor}
      pending={autoReload.pending}
      state={autoReload.state}
    />
  );
}

/* The notice shows only for a declined card, and only once the setting has
   answered: an unanswered query is not "nothing failed". */
function AutoReloadFailureNoticeSlot({
  autoReload,
  balanceUSD,
  onChangeCard,
  onTopUp,
}: {
  autoReload: OwnerAutoReloadHandle;
  balanceUSD: number | null;
  onChangeCard: () => void;
  onTopUp: (amountUSD: number) => void;
}) {
  const state = autoReload.state;
  if (!state || !state.enabled || state.pausedReason !== 'card_declined')
    return null;
  return (
    <AutoReloadFailureNotice
      amountUSD={state.amountUSD}
      balanceUSD={balanceUSD}
      busy={autoReload.busy}
      cardLabel={state.cardLabel}
      className='pj-auto-reload-notice'
      failedAt={autoReload.failedAt}
      onChangeCard={() => {
        onChangeCard();
        void autoReload.changeCard();
      }}
      onTopUp={onTopUp}
      thresholdUSD={state.thresholdUSD}
    />
  );
}

/* --------------------------------------------------------- member wallet */

export function MyBudgetPage() {
  const { t } = useTranslation(['projects', 'translation'], {
    nsMode: 'fallback',
  });
  const project = useProject();
  const budget = useMyBudget();
  const wallet = useProjectWallet({
    enabled: project.current?.status === 'active',
  });
  const b = budget.data;
  const remaining = b?.remaining_microusd ?? null;
  const pct =
    b && b.budget_microusd
      ? Math.round((b.spent_microusd / b.budget_microusd) * 100)
      : null;
  return (
    <ConsolePage
      appearance='review'
      className='pj-page pj-mybudget-page'
      title={t('projects.nav.myBudget')}
      description={t('projects.myBudget.lede', {
        project: project.currentName,
        owner: project.current?.ownerName ?? '',
      })}
    >
      <WalletPaymentRecord />
      <Ledger
        items={[
          {
            key: 'budget',
            label: t('projects.myBudget.budget'),
            value: b
              ? b.budget_microusd === null
                ? t('projects.budget.unlimited')
                : formatUSD(b.budget_microusd)
              : '—',
            hint: b
              ? t('projects.myBudget.resets', {
                  date: formatMonthDay(b.resets_at),
                })
              : '',
          },
          {
            key: 'spent',
            label: t('projects.member.spent'),
            value: formatUSD(b?.spent_microusd ?? 0),
            hint: b
              ? t('projects.member.spentHint', {
                  pct: pct ?? 0,
                  daily: formatUSD(b.daily_avg_microusd),
                })
              : '',
            tone:
              pct !== null && pct >= 100
                ? 'bad'
                : pct !== null && b && pct >= b.warning_pct
                  ? 'warn'
                  : undefined,
          },
          {
            key: 'left',
            label: t('projects.member.canSpend'),
            value: b
              ? b.budget_microusd === null
                ? '∞'
                : formatUSD(remaining)
              : '—',
            hint:
              b && b.budget_microusd !== null
                ? t('projects.myBudget.leftHint', { pct: b.warning_pct })
                : '',
          },
          {
            key: 'balance',
            label: t('projects.wallet.projectBalance'),
            value: formatUSD(wallet.data?.balance_microusd),
            hint: t('projects.myBudget.balanceHint', {
              owner: project.current?.ownerName ?? '',
              days: wallet.data?.days_left ?? '—',
            }),
          },
        ]}
      />
      <Card>
        <SectionHead
          sub={t('projects.myBudget.noTopupSub')}
          title={t('projects.myBudget.noTopupTitle')}
        />
        <p className='pj-muted'>{t('projects.myBudget.noTopupBody')}</p>
        <div className='pj-mt-s'>
          <Button render={<Link to='/console' />} size='sm' variant='secondary'>
            {t('projects.myBudget.toOverview')}
          </Button>
        </div>
      </Card>
    </ConsolePage>
  );
}
