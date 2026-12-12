/* 用量与日志 · Agent 会话: one row per task an agent ran, with the range's
 * totals above it; a row opens in place to the session's figures and
 * activity. Requests that carried no session id are not agent sessions;
 * they live only in the API 调用 tab. */
import { RefreshCw } from 'lucide-react';
import { useContext, useEffect, useMemo, useState } from 'react';
import { createPortal } from 'react-dom';
import { Link, useNavigate } from 'react-router-dom';
import {
  SK,
  type SessionLane,
  cacheRatio,
  durationText,
  officialSaving,
  pct,
  rangeLabel,
  sessionClient,
  sessionLanes,
  sessionState,
  sessionTimeline,
  shortSessionId,
  spanText,
  startText,
} from './session-format';
import SessionActivity, {
  type ActivityCall,
  SessionKpis,
} from './SessionActivity';
import { AgentBadge, agentName } from '../../../components/ui/agent-badge';
import { Button, buttonVariants } from '../../../components/ui/button';
import { ErrorState } from '../../../components/ui/error-state';
import {
  formatCount,
  formatMicroUsd,
} from '../../../components/ui/metric-format';
import { Pagination } from '../../../components/ui/pagination';
import { PendingValue } from '../../../components/ui/pending';
import { Select, SelectItem } from '../../../components/ui/select';
import { useDelayedReveal } from '../../../hooks/common/useDelayedReveal';
import { useIsMobile } from '../../../hooks/common/useIsMobile';
import { useUsageRange } from '../../../hooks/usage-logs/usageRange';
import {
  type AgentSessionListItem,
  type AgentSessionListSummary,
  type AgentSessionRange,
  useAgentSessionDetailQuery,
  useAgentSessionsQuery,
} from '../../../hooks/usage-logs/useAgentSessions';
import { UsageHeadSlotContext } from '../../Usage/headSlot';
import { FilteredEmpty, SessionsOnboarding } from '../usage-empty';
import '../log-table.css';
import './sessions.css';
import type { TFunction } from 'i18next';

const PAGE_SIZE = 20;
const PENDING_ROWS = 8;

export const sessionDetailHref = (id: string, admin: boolean) =>
  `/console/usage/sessions/${encodeURIComponent(id)}?scope=${admin ? 'platform' : 'self'}`;

type Props = {
  admin: boolean;
  t: TFunction;
};

function SearchIcon() {
  return (
    <svg aria-hidden='true' height='14' viewBox='0 0 16 16' width='14'>
      <path
        d='M7 2.5a4.5 4.5 0 1 0 0 9 4.5 4.5 0 0 0 0-9zM10.4 10.4l3.1 3.1'
        fill='none'
        stroke='currentColor'
        strokeLinecap='round'
        strokeWidth='1.5'
      />
    </svg>
  );
}

/** 成功 / 重试过 N 次 / 失败, with the tone the row paints it in. */
export function sessionStatus(
  session: { error_count: number; last_at: number; last_error_at?: number },
  t: TFunction,
): { label: string; hint?: string; tone: 'ok' | 'warn' | 'danger' } {
  const state = sessionState(session);
  if (state === 'failed')
    return {
      hint: t(`${SK}.status.failedHint`, {
        defaultValue: '这个会话的最后一次调用失败了',
      }),
      label: t(`${SK}.status.failed`, { defaultValue: '失败' }),
      tone: 'danger',
    };
  if (state === 'retried')
    return {
      hint: t(`${SK}.status.retriedHint`, {
        defaultValue:
          '有 {{n}} 次调用把错误返回给了 agent，它重新发送后接着跑了（网关自己的重试不算在内）',
        n: session.error_count,
      }),
      label: t(`${SK}.status.retried`, {
        defaultValue: '重试过 {{n}} 次',
        n: session.error_count,
      }),
      tone: 'warn',
    };
  return {
    label: t(`${SK}.status.ok`, { defaultValue: '成功' }),
    tone: 'ok',
  };
}

/** The title of a session row: its first message. */
export function sessionTitle(session: { title: string }, t: TFunction) {
  return (
    session.title ||
    t(`${SK}.list.noTitle`, { defaultValue: '（没有记录到首条消息）' })
  );
}

/** A lane chip in the 请求 table's look; a fallback also says how often. */
export function SessionLaneChip({
  count,
  lane,
  t,
}: {
  count?: number;
  lane: SessionLane;
  t: TFunction;
}) {
  if (lane === 'fallback') {
    return (
      <span
        className='logv2-lane logv2-lane--fallback'
        title={t('page.console.log.lane.fallbackHint')}
      >
        {count
          ? t(`${SK}.lane.fallbackCount`, {
              defaultValue: '改走稳定 {{n}} 次',
              n: count,
            })
          : t('page.console.log.lane.fallback')}
      </span>
    );
  }
  return (
    <span className={`logv2-lane logv2-lane--${lane}`}>
      <span aria-hidden='true' className='logv2-lane__dot' />
      {t(`page.console.log.lane.${lane}`)}
    </span>
  );
}

function SpendCell({
  narrow,
  pending,
  summary,
  t,
}: {
  narrow: boolean;
  pending: boolean;
  summary?: AgentSessionListSummary;
  t: TFunction;
}) {
  const saving = summary ? officialSaving(summary) : null;
  const paidShare = saving
    ? Math.max(0, Math.min(100, 100 - saving.pct))
    : null;
  return (
    <div className='sv-kpi'>
      <span className='sv-kpi__top'>
        <span className='sv-kpi__label'>
          {t(`${SK}.kpi.spend`, { defaultValue: '花费' })}
        </span>
        {saving && !narrow ? (
          <span className='sv-kpi__saved'>
            {t(`${SK}.kpi.saved`, {
              amount: formatMicroUsd(saving.saved),
              defaultValue: '比官方价省 {{amount}}（{{pct}}%）',
              pct: saving.pct,
            })}
          </span>
        ) : null}
      </span>
      <strong className='sv-kpi__value'>
        {pending || !summary ? (
          <PendingValue chars={6} />
        ) : (
          formatMicroUsd(summary.amount_microusd)
        )}
      </strong>
      {narrow ? (
        <span className='sv-kpi__note'>
          {saving
            ? t(`${SK}.kpi.savedShort`, {
                defaultValue: '比官方省 {{pct}}%',
                pct: saving.pct,
              })
            : null}
        </span>
      ) : paidShare !== null ? (
        <span
          aria-hidden='true'
          className='sv-savebar'
          style={{
            gridTemplateColumns: `${paidShare}fr ${100 - paidShare}fr`,
          }}
        >
          <i />
          <i />
        </span>
      ) : null}
    </div>
  );
}

function PendingRow({ admin }: { admin: boolean }) {
  return (
    <div aria-hidden='true' className='sv-row' data-admin={admin || undefined}>
      <span className='sv-two'>
        <PendingValue chars={5} />
        <span className='sv-sub'>
          <PendingValue chars={5} />
        </span>
      </span>
      <span className='sv-two'>
        <PendingValue chars={26} />
        <span className='sv-sub'>
          <PendingValue chars={15} />
        </span>
      </span>
      {admin ? (
        <span className='sv-two'>
          <PendingValue chars={6} />
          <span className='sv-sub'>
            <PendingValue chars={6} />
          </span>
        </span>
      ) : null}
      <span className='sv-agent'>
        <PendingValue chars={10} />
      </span>
      <span className='sv-track' />
      <span className='sv-two sv-right'>
        <PendingValue chars={5} />
        <span className='sv-sub'>
          <PendingValue chars={11} />
        </span>
      </span>
      <PendingValue chars={4} />
      <span className='sv-two sv-right'>
        <PendingValue chars={5} />
        <span className='sv-sub'>
          <PendingValue chars={5} />
        </span>
      </span>
    </div>
  );
}

export default function SessionsView({ admin, t }: Props) {
  /* The range is the one the usage tabs share; a preset goes to the server
     by name so its window matches the summary's own. */
  const { range: shared, setPreset } = useUsageRange();
  /* 1 小时 has no server preset; it goes as a window like a custom range. */
  const byWindow = shared.preset === 'custom' || shared.preset === '1h';
  const range: AgentSessionRange =
    shared.preset === 'custom' || shared.preset === '1h'
      ? '30d'
      : shared.preset;
  const windowParams = byWindow
    ? { endTimestamp: shared.end, startTimestamp: shared.start }
    : {};
  const narrow = useIsMobile();
  const headSlot = useContext(UsageHeadSlotContext);
  const [client, setClient] = useState('');
  const [tokenName, setTokenName] = useState('');
  const [userId, setUserId] = useState('');
  const [draft, setDraft] = useState('');
  const [keyword, setKeyword] = useState('');
  const [page, setPage] = useState(1);
  const [open, setOpen] = useState<string | null>(null);

  useEffect(() => {
    const timer = setTimeout(() => setKeyword(draft.trim()), 300);
    return () => clearTimeout(timer);
  }, [draft]);

  useEffect(() => {
    setPage(1);
  }, [shared.start, shared.end, client, tokenName, userId, keyword, admin]);

  const list = useAgentSessionsQuery({
    admin,
    client,
    keyword,
    page,
    pageSize: PAGE_SIZE,
    range,
    ...windowParams,
    tokenName,
    userId: admin && userId ? userId : undefined,
  });
  /* The menus list what the range contains, not what the current filters
     left over, so picking one value never hides the others. */
  const options = useAgentSessionsQuery({
    admin,
    page: 1,
    pageSize: 100,
    range,
    ...windowParams,
  });
  const optionItems = options.data?.items;
  const clientOptions = useMemo(() => {
    const seen = new Set<string>();
    for (const item of optionItems ?? []) {
      const value = sessionClient(item);
      if (value) seen.add(value);
    }
    if (client) seen.add(client);
    return [...seen]
      .sort()
      .map((value) => ({ label: agentName(value), value }));
  }, [client, optionItems]);
  const keyOptions = useMemo(() => {
    const seen = new Set<string>();
    for (const item of optionItems ?? []) {
      if (item.token_name) seen.add(item.token_name);
    }
    if (tokenName) seen.add(tokenName);
    return [...seen].sort().map((value) => ({ label: value, value }));
  }, [optionItems, tokenName]);
  const userOptions = useMemo(() => {
    const seen = new Map<string, string>();
    for (const item of optionItems ?? []) {
      if (item.user_id)
        seen.set(String(item.user_id), item.username || `#${item.user_id}`);
    }
    return [...seen.entries()]
      .map(([value, label]) => ({ label, value }))
      .sort((a, b) => a.label.localeCompare(b.label));
  }, [optionItems]);

  const pending = list.isPending;
  const revealed = useDelayedReveal(pending);
  const summary = list.data?.summary;
  const items = list.data?.items ?? [];
  const total = list.data?.total ?? 0;
  const hit = summary
    ? cacheRatio(summary.cached_tokens, summary.prompt_tokens)
    : null;

  /* Agent and Key (and the operator's user) sit in the row as menus. A phone
     keeps the search alone, as the board has it. */
  const allValue = '__all';
  const choice = (
    label: string,
    value: string,
    options: { label: string; value: string }[],
    allLabel: string,
    onPick: (value: string) => void,
  ) => (
    <Select
      aria-label={label}
      className='sv-select'
      onValueChange={(next) =>
        onPick(String(next) === allValue ? '' : String(next))
      }
      value={value || allValue}
    >
      <SelectItem value={allValue}>{allLabel}</SelectItem>
      {options.map((option) => (
        <SelectItem key={option.value} value={option.value}>
          {option.label}
        </SelectItem>
      ))}
    </Select>
  );
  const agentChoice = choice(
    'Agent',
    client,
    clientOptions,
    t(`${SK}.list.allClients`, { defaultValue: '全部 Agent' }),
    setClient,
  );
  const userChoice = admin
    ? choice(
        t('page.console.log.column.user'),
        userId,
        userOptions,
        t(`${SK}.list.allUsers`, { defaultValue: '全部用户' }),
        setUserId,
      )
    : null;
  const keyChoice = choice(
    'Key',
    tokenName,
    keyOptions,
    t(`${SK}.list.allKeys`, { defaultValue: '全部 Key' }),
    setTokenName,
  );
  const search = (
    <label className='ses-search'>
      <SearchIcon />
      <input
        aria-label={t(`${SK}.list.searchAria`, { defaultValue: '搜索会话' })}
        onChange={(event) => setDraft(event.target.value)}
        placeholder={t(`${SK}.list.searchPlaceholder`, {
          defaultValue: '搜索首条消息或 Session ID',
        })}
        type='search'
        value={draft}
      />
    </label>
  );
  const refresh = headSlot
    ? createPortal(
        <Button
          aria-label={t('page.console.log.action.refresh', {
            defaultValue: '刷新',
          })}
          className='usage-head-refresh'
          onClick={() => void list.refetch()}
          size='sm'
          variant='ghost'
        >
          <RefreshCw aria-hidden='true' size={15} />
        </Button>,
        headSlot,
      )
    : null;

  /* Nothing in the range and nothing filtered: show how to connect an
     agent, unless there were sessions before the range; then the table says
     the range is empty and offers a wider one. A search or a menu with no
     matches says so in the table too. */
  const filtered = Boolean(client || tokenName || userId || keyword);
  const idle = !pending && !list.isError && items.length === 0 && !filtered;
  /* The connect card is for a person's own sessions; the platform view and
     a probe that failed show the empty range instead. */
  const probe = !admin && idle && range !== '90d';
  const ever = useAgentSessionsQuery({
    admin,
    enabled: probe,
    page: 1,
    pageSize: 1,
    range: '90d',
  });
  const probing = probe && ever.isPending;
  const neverUsed =
    !admin && (range === '90d' || (probe && ever.data?.total === 0));
  const widerPreset = (
    { '24h': '7d', '7d': '30d', '30d': narrow ? undefined : '90d' } as Record<
      string,
      AgentSessionRange | undefined
    >
  )[shared.preset];
  if (idle && neverUsed) {
    return (
      <div className='ses'>
        {refresh}
        <SessionsOnboarding />
      </div>
    );
  }
  const clearAll = () => {
    setClient('');
    setTokenName('');
    setUserId('');
    setDraft('');
    setKeyword('');
  };

  const kpiValue = (chars: number, value: () => string) =>
    pending || !summary ? <PendingValue chars={chars} /> : value();

  return (
    <div className='ses' data-hold={pending && !revealed ? '' : undefined}>
      {refresh}
      <div className='sv-summary'>
        <div className='sv-kpi'>
          <span className='sv-kpi__label'>
            {t(`${SK}.kpi.sessions`, { defaultValue: 'Agent 会话' })}
          </span>
          <strong className='sv-kpi__value'>
            {kpiValue(2, () => formatCount(summary?.sessions))}
          </strong>
          <span className='sv-kpi__note'>
            {kpiValue(8, () =>
              t(`${SK}.kpi.subagents`, {
                defaultValue: 'Subagent {{n}} 个',
                n: summary?.subagents ?? 0,
              }),
            )}
          </span>
        </div>
        {narrow ? null : (
          <>
            <div className='sv-kpi'>
              <span className='sv-kpi__label'>
                {t(`${SK}.kpi.calls`, { defaultValue: 'API 调用' })}
              </span>
              <strong className='sv-kpi__value'>
                {kpiValue(5, () =>
                  (summary?.request_count ?? 0).toLocaleString('en-US'),
                )}
              </strong>
              <span className='sv-kpi__note'>
                {kpiValue(10, () =>
                  summary?.median_requests == null
                    ? '—'
                    : t(`${SK}.kpi.medianCalls`, {
                        defaultValue: '每个会话中位 {{n}} 次',
                        n: formatCount(summary.median_requests),
                      }),
                )}
              </span>
            </div>
            <div className='sv-kpi'>
              <span className='sv-kpi__label'>
                {t(`${SK}.kpi.tokens`, { defaultValue: 'Token' })}
              </span>
              <strong className='sv-kpi__value'>
                {kpiValue(5, () => formatCount(summary?.tokens))}
              </strong>
              <span className='sv-kpi__note'>
                {kpiValue(8, () =>
                  hit === null
                    ? '—'
                    : t(`${SK}.list.cacheHit`, {
                        defaultValue: '缓存命中 {{pct}}',
                        pct: pct(hit),
                      }),
                )}
              </span>
            </div>
          </>
        )}
        <SpendCell narrow={narrow} pending={pending} summary={summary} t={t} />
      </div>

      {narrow ? (
        <div className='ses-filters'>{search}</div>
      ) : (
        <div className='ses-filters'>
          {agentChoice}
          {userChoice}
          {keyChoice}
          <span className='ses-filters__gap' />
          {search}
        </div>
      )}

      {narrow && !pending && !list.isError && items.length > 0 ? (
        <div className='sv-pcards'>
          {items.map((session) => (
            <SessionCard
              admin={admin}
              key={session.id}
              session={session}
              t={t}
            />
          ))}
          {total > PAGE_SIZE ? (
            <div className='sv-pcards__pager'>
              <Pagination
                currentPage={page}
                onPageChange={setPage}
                pageSize={PAGE_SIZE}
                showTotal={false}
                total={total}
              />
            </div>
          ) : null}
        </div>
      ) : null}
      <div
        className='sv-table'
        hidden={narrow && !pending && !list.isError && items.length > 0}
      >
        <div className='sv-scroll'>
          <div className='sv-row sv-row--head' data-admin={admin || undefined}>
            <span>{t(`${SK}.list.col.start`)}</span>
            <span
              title={t(`${SK}.list.col.sessionHint`, {
                defaultValue: '取这个会话的第一条消息',
              })}
            >
              {t(`${SK}.list.col.firstMessage`, { defaultValue: '首条消息' })}
            </span>
            {admin ? (
              <span>
                {t(`${SK}.list.col.userKey`, { defaultValue: '用户 · Key' })}
              </span>
            ) : null}
            <span>{t(`${SK}.list.col.agent`, { defaultValue: 'Agent' })}</span>
            <span>
              {t(`${SK}.list.col.activity`, { defaultValue: '活动' })}
            </span>
            <span className='sv-right'>
              {t(`${SK}.list.col.usage`, { defaultValue: '用量' })}
            </span>
            <span>{t(`${SK}.list.col.status`, { defaultValue: '状态' })}</span>
            <span className='sv-right'>
              {t(`${SK}.kpi.spend`, { defaultValue: '花费' })}
            </span>
          </div>
          {pending || probing ? (
            Array.from({ length: PENDING_ROWS }, (_, index) => (
              <PendingRow admin={admin} key={index} />
            ))
          ) : list.isError ? (
            <div className='ses-state'>
              <ErrorState
                action={
                  <button
                    data-owns-chrome
                    className='ses-btn ses-btn--sm'
                    onClick={() => list.refetch()}
                    type='button'
                  >
                    {t(`${SK}.retry`, { defaultValue: '重试' })}
                  </button>
                }
                error={list.error}
              />
            </div>
          ) : items.length === 0 && !filtered ? (
            <div className='ses-state'>
              <FilteredEmpty
                actions={
                  widerPreset ? (
                    <Button
                      onClick={() => setPreset(widerPreset)}
                      size='sm'
                      type='button'
                      variant='secondary'
                    >
                      {t('page.console.usage.empty.widen', {
                        defaultValue: '切到过去 {{range}}',
                        range: t(`${SK}.range.${widerPreset}`),
                      })}
                    </Button>
                  ) : null
                }
                title={
                  shared.preset === 'custom'
                    ? t(`${SK}.list.noneInWindow`, {
                        defaultValue: '这段时间没有 Agent 会话',
                      })
                    : t(`${SK}.list.noneInRange`, {
                        defaultValue: '过去 {{range}}没有 Agent 会话',
                        range: t(`${SK}.range.${shared.preset}`),
                      })
                }
              />
            </div>
          ) : items.length === 0 ? (
            <div className='ses-state'>
              <FilteredEmpty
                actions={
                  <Button
                    onClick={clearAll}
                    size='sm'
                    type='button'
                    variant='secondary'
                  >
                    {t(`${SK}.list.clearAll`, {
                      defaultValue: '清空搜索与筛选',
                    })}
                  </Button>
                }
                title={t(`${SK}.list.noMatch`, {
                  defaultValue: '没有匹配的 Agent 会话',
                })}
              />
            </div>
          ) : (
            items.map((session) => (
              <SessionRow
                admin={admin}
                isOpen={open === session.id}
                key={session.id}
                onToggle={() =>
                  setOpen((value) => (value === session.id ? null : session.id))
                }
                session={session}
                t={t}
              />
            ))
          )}
        </div>
        {total > PAGE_SIZE ? (
          <div className='sv-foot'>
            <span>
              {pending || !summary ? (
                <PendingValue chars={16} />
              ) : (
                t(`${SK}.list.footer`, {
                  defaultValue: '最近 {{range}} · {{sessions}} 个会话',
                  range:
                    shared.preset === 'custom'
                      ? shared.label
                      : rangeLabel(range, t),
                  sessions: summary.sessions,
                })
              )}
            </span>
            <Pagination
              currentPage={page}
              onPageChange={setPage}
              pageSize={PAGE_SIZE}
              showTotal={false}
              total={total}
            />
          </div>
        ) : null}
      </div>
    </div>
  );
}

function SessionRow({
  admin,
  isOpen,
  onToggle,
  session,
  t,
}: {
  admin: boolean;
  isOpen: boolean;
  onToggle: () => void;
  session: AgentSessionListItem;
  t: TFunction;
}) {
  const client = sessionClient(session);
  const status = sessionStatus(session, t);
  const hit = cacheRatio(session.cached_tokens, session.prompt_tokens);
  const saving = officialSaving(session);
  const stableOnly =
    session.models.length > 0 &&
    sessionLanes(session.models).every(({ lane }) => lane === 'stable');
  const timeline = sessionTimeline(session, t);
  const meta = [
    shortSessionId(session.session_id) || session.id,
    session.subagent_count > 0 ? `Subagent ${session.subagent_count}` : '',
    session.compact_count > 0 ? `Compact ${session.compact_count}` : '',
  ].filter(Boolean);
  return (
    <>
      {/* The whole row is a pointer shortcut; the time button is its
          keyboard handle, as in the API 调用 table. */}
      {/* eslint-disable-next-line jsx-a11y/click-events-have-key-events, jsx-a11y/no-static-element-interactions */}
      <div
        className='sv-row'
        data-admin={admin || undefined}
        data-open={isOpen || undefined}
        onClick={onToggle}
      >
        <span className='sv-two'>
          <button
            aria-expanded={isOpen}
            className='sv-time'
            data-owns-chrome
            onClick={(event) => {
              event.stopPropagation();
              onToggle();
            }}
            title={spanText(session.started_at, session.last_at)}
            type='button'
          >
            {startText(session.started_at, t)}
          </button>
          <span className='sv-sub'>
            {durationText(session.last_at - session.started_at, t)}
          </span>
        </span>
        <span className='sv-two'>
          <span className='sv-ellipsis' title={sessionTitle(session, t)}>
            {sessionTitle(session, t)}
          </span>
          <span className='sv-meta sv-mono sv-ellipsis'>
            {meta.join(' · ')}
          </span>
        </span>
        {admin ? (
          <span className='sv-two'>
            <span className='sv-ellipsis'>{session.username || '—'}</span>
            <span className='sv-sub sv-ellipsis'>
              {session.token_name || '—'}
            </span>
          </span>
        ) : null}
        <span>
          <span className='sv-agent'>
            <AgentBadge client={client} size='sm' />
            <span className='sv-ellipsis'>
              {client ? agentName(client) : '—'}
            </span>
          </span>
        </span>
        <span
          aria-label={timeline.caption}
          className='sv-track'
          role='img'
          title={timeline.detail}
        >
          {timeline.bars.map((bar, index) => (
            <span
              className='sv-track__seg'
              key={index}
              style={{ left: `${bar.left}%`, width: `${bar.width}%` }}
            />
          ))}
        </span>
        <span className='sv-two sv-right'>
          <span className='sv-mono'>{formatCount(session.tokens)}</span>
          <span className='sv-sub'>
            {t(`${SK}.list.callsCacheShort`, {
              defaultValue: '{{n}} 次 · 缓存 {{pct}}',
              n: formatCount(session.request_count),
              pct: pct(hit),
            })}
          </span>
        </span>
        <span>
          <span
            className='sv-state'
            data-tone={status.tone}
            title={status.hint}
          >
            <i aria-hidden='true' />
            {status.label}
          </span>
        </span>
        <span className='sv-two sv-right'>
          <span className='sv-money'>
            {formatMicroUsd(session.amount_microusd)}
          </span>
          <span className='sv-sub'>
            {saving
              ? t(`${SK}.list.savedPct`, {
                  defaultValue: '省 {{pct}}%',
                  pct: saving.pct,
                })
              : stableOnly
                ? t(`${SK}.list.stableLane`, { defaultValue: '稳定线路' })
                : t(`${SK}.list.noOfficial`, { defaultValue: '无官方价' })}
          </span>
        </span>
      </div>
      {isOpen ? <SessionPeek admin={admin} session={session} t={t} /> : null}
    </>
  );
}

/** The open row: the session's four figures and its activity, with the way
 *  to its own page. */
function SessionPeek({
  admin,
  session,
  t,
}: {
  admin: boolean;
  session: AgentSessionListItem;
  t: TFunction;
}) {
  const navigate = useNavigate();
  const href = sessionDetailHref(session.id, admin);
  const query = useAgentSessionDetailQuery({ admin, id: session.id });
  const detail = query.data;
  const calls = useMemo<ActivityCall[]>(
    () =>
      (detail?.requests ?? []).map((request, index) => ({
        key: request.request_id || `${request.created_at}-${index}`,
        request,
      })),
    [detail?.requests],
  );
  return (
    <div className='sv-peek'>
      <div className='sv-peek__head'>
        <span className='sv-peek__title'>{sessionTitle(session, t)}</span>
        <Link
          className={buttonVariants({ size: 'sm', variant: 'secondary' })}
          to={href}
        >
          {t(`${SK}.list.openFull`, { defaultValue: '打开完整会话 →' })}
        </Link>
      </div>
      <SessionKpis detail={detail} t={t} />
      {detail ? (
        <SessionActivity
          calls={calls}
          detail={detail}
          onPickCall={() => navigate(href)}
          t={t}
        />
      ) : null}
    </div>
  );
}

/** A session on a phone: its first message, the agent and what it spawned,
 *  the activity track with the status, then usage and spend. It opens the
 *  session's own page. */
function SessionCard({
  admin,
  session,
  t,
}: {
  admin: boolean;
  session: AgentSessionListItem;
  t: TFunction;
}) {
  const client = sessionClient(session);
  const status = sessionStatus(session, t);
  const hit = cacheRatio(session.cached_tokens, session.prompt_tokens);
  const saving = officialSaving(session);
  const timeline = sessionTimeline(session, t);
  const spawned = [
    session.subagent_count > 0 ? `Subagent ${session.subagent_count}` : '',
    session.compact_count > 0 ? `Compact ${session.compact_count}` : '',
  ].filter(Boolean);
  return (
    <Link className='sv-pcard' to={sessionDetailHref(session.id, admin)}>
      <span className='sv-pcard__title'>{sessionTitle(session, t)}</span>
      <span className='sv-pcard__line'>
        <span className='sv-agent'>
          <AgentBadge client={client} size='sm' />
          <span className='sv-ellipsis'>
            {client ? agentName(client) : '—'}
          </span>
        </span>
        <span className='sv-mono sv-sub'>
          {spawned.length
            ? spawned.join(' · ')
            : durationText(session.last_at - session.started_at, t)}
        </span>
      </span>
      <span className='sv-pcard__line'>
        <span aria-label={timeline.caption} className='sv-track' role='img'>
          {timeline.bars.map((bar, index) => (
            <span
              className='sv-track__seg'
              key={index}
              style={{ left: `${bar.left}%`, width: `${bar.width}%` }}
            />
          ))}
        </span>
        <span className='sv-state' data-tone={status.tone}>
          <i aria-hidden='true' />
          {status.label}
        </span>
      </span>
      <span className='sv-pcard__line'>
        <span className='sv-mono sv-sub'>
          {[
            formatCount(session.tokens),
            t(`${SK}.activity.calls`, {
              count: session.request_count,
              defaultValue: '{{count}} 次',
            }),
            pct(hit),
          ].join(' · ')}
        </span>
        <span>
          <span className='sv-money'>
            {formatMicroUsd(session.amount_microusd)}
          </span>
          {saving ? (
            <span className='sv-sub'>
              {' '}
              {t(`${SK}.list.savedPct`, {
                defaultValue: '省 {{pct}}%',
                pct: saving.pct,
              })}
            </span>
          ) : null}
        </span>
      </span>
    </Link>
  );
}
