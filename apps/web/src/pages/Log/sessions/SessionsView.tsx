/* 用量与日志 · Agent 会话: one row per task an agent ran, newest activity
 * first, under the range's totals. A row opens in place to when the session
 * worked and what it cost; on a phone it goes to the session's own page.
 * Requests that carried no session id are not agent sessions; they live only
 * in the API 调用 tab. */
import { Fragment, useEffect } from 'react';
import { Link } from 'react-router-dom';
import {
  SK,
  cacheRatio,
  clockText,
  dayText,
  durationText,
  pct,
  rangeLabel,
  sameDay,
  sessionNames,
  sessionWork,
  tokenText,
  wholeText,
} from './session-format';
import {
  SessionFilters,
  clearFilters,
  stateQuery,
  useSessionListState,
} from './SessionFilters';
import {
  Bar,
  Cost,
  FailedNote,
  KpiStrip,
  LoadFailed,
  SavedPill,
  SessionBadge,
  SessionStatus,
  sessionDetailHref,
} from './SessionParts';
import { SessionPeek } from './SessionPeek';
import { formatMicroUsd } from '../../../components/ui/metric-format';
import { Pagination } from '../../../components/ui/pagination';
import { useDelayedReveal } from '../../../hooks/common/useDelayedReveal';
import { useIsMobile } from '../../../hooks/common/useIsMobile';
import { useUsageRange } from '../../../hooks/usage-logs/usageRange';
import {
  type AgentSessionListItem,
  type AgentSessionListSummary,
  type AgentSessionRange,
  useAgentSessionsQuery,
} from '../../../hooks/usage-logs/useAgentSessions';
import { LogHeadTools } from '../LogHeadTools';
import { SessionsOnboarding } from '../usage-empty';
import '../log-table.css';
import './sessions.css';
import type { TFunction } from 'i18next';

const PAGE_SIZE = 20;
const PENDING_ROWS = 8;

type Props = {
  admin: boolean;
  onScope: (plane: 'platform' | 'self') => void;
  scopeChoice: boolean;
  t: TFunction;
};

const cacheText = (cached: number, prompt: number, t: TFunction) => {
  const hit = cacheRatio(cached, prompt);
  return hit === null ? '' : t(`${SK}.list.cache`, { pct: pct(hit) });
};

const summaryCells = (summary: AgentSessionListSummary, t: TFunction) => [
  {
    label: t(`${SK}.kpi.count`),
    note: <FailedNote count={summary.failed_sessions} t={t} />,
    value: wholeText(summary.sessions),
  },
  {
    label: t(`${SK}.kpi.totalSpend`),
    note: <SavedPill figures={summary} t={t} />,
    value: formatMicroUsd(summary.amount_microusd),
  },
  {
    label: t(`${SK}.kpi.calls`),
    value: wholeText(summary.request_count),
  },
  {
    label: t(`${SK}.kpi.tokens`),
    note: (
      <span>{cacheText(summary.cached_tokens, summary.prompt_tokens, t)}</span>
    ),
    value: tokenText(summary.tokens),
  },
];

/** How long it worked as a bar an hour long, and in words; a session that
 *  stopped in between also says over how long. */
function WorkCell({
  session,
  t,
}: {
  session: AgentSessionListItem;
  t: TFunction;
}) {
  const { count, parts, span, width, work } = sessionWork(session);
  const over = t(`${SK}.work.span`, { span: durationText(span, t) });
  return (
    <div className='ags-work'>
      <div className='ags-work__line'>
        <span aria-hidden='true' className='ags-work__track'>
          {work === null ? null : (
            <span
              className='ags-work__done'
              style={{
                width: `max(${Math.max(4, parts.length * 4)}px, ${width.toFixed(1)}%)`,
              }}
            >
              {parts.map((part, index) => (
                <i key={index} style={{ flexGrow: Math.max(part, 1) }} />
              ))}
            </span>
          )}
        </span>
        <span>{work === null ? '—' : durationText(work, t)}</span>
      </div>
      {count === 1 ? null : (
        <span className='ags-work__note'>
          {count === 0
            ? over
            : `${t(`${SK}.work.segments`, { n: count })} · ${over}`}
        </span>
      )}
    </div>
  );
}

type RowProps = { admin: boolean; session: AgentSessionListItem; t: TFunction };

function SessionRow({
  admin,
  onToggle,
  open,
  session,
  t,
}: RowProps & { onToggle: () => void; open: boolean }) {
  const { agent, facts, title } = sessionNames(session, t, !admin);
  const cache = cacheText(session.cached_tokens, session.prompt_tokens, t);
  return (
    // The row is a pointer shortcut; the time button is its keyboard handle.
    // eslint-disable-next-line jsx-a11y/click-events-have-key-events, jsx-a11y/no-static-element-interactions
    <div
      className='ags-row'
      data-admin={admin || undefined}
      data-open={open || undefined}
      onClick={onToggle}
    >
      <button
        aria-expanded={open}
        className='ags-time'
        data-owns-chrome
        onClick={(event) => {
          event.stopPropagation();
          onToggle();
        }}
        type='button'
      >
        {clockText(session.last_at)}
      </button>
      <div className='ags-two'>
        <span className='ags-name'>
          <SessionBadge client={agent} />
          <b className='ags-clip' title={title}>
            {title}
          </b>
          <SessionStatus session={session} t={t} />
        </span>
        <span className='ags-sub' title={session.session_id}>
          {facts.join(' · ')}
        </span>
      </div>
      {admin ? (
        <div className='ags-two'>
          <span className='ags-clip' title={session.username}>
            {session.username ||
              (session.user_id ? `#${session.user_id}` : '—')}
          </span>
          <span className='ags-sub' title={session.token_name}>
            {session.token_name || '—'}
          </span>
        </div>
      ) : null}
      <WorkCell session={session} t={t} />
      <span className='ags-num'>{wholeText(session.request_count)}</span>
      <div className='ags-two ags-num'>
        {session.tokens > 0 ? (
          <>
            <span>{tokenText(session.tokens)}</span>
            {cache ? <span className='ags-sub'>{cache}</span> : null}
          </>
        ) : (
          <span className='ags-none'>—</span>
        )}
      </div>
      <Cost
        failed={session.error_count >= session.request_count}
        microUsd={session.amount_microusd}
        t={t}
      />
    </div>
  );
}

function PhoneRow({ admin, session, t }: RowProps) {
  const { agent, facts, title } = sessionNames(session, t, true);
  const { span, work } = sessionWork(session);
  return (
    <Link className='ags-prow' to={sessionDetailHref(session.id, admin)}>
      <span className='ags-prow__top'>
        <SessionBadge client={agent} />
        <b className='ags-clip'>{title}</b>
        <SessionStatus session={session} t={t} />
        <Cost
          failed={session.error_count >= session.request_count}
          microUsd={session.amount_microusd}
          t={t}
        />
      </span>
      <span className='ags-sub'>
        {[admin ? session.username : '', ...facts].filter(Boolean).join(' · ')}
      </span>
      <span className='ags-prow__use'>
        <span className='ags-mono'>{clockText(session.last_at)}</span>
        <span className='ags-clip'>
          {[
            work === null
              ? t(`${SK}.work.span`, { span: durationText(span, t) })
              : durationText(work, t),
            t(`${SK}.kpi.times`, { value: wholeText(session.request_count) }),
            session.tokens > 0 ? tokenText(session.tokens) : '',
            cacheText(session.cached_tokens, session.prompt_tokens, t),
          ]
            .filter(Boolean)
            .join(' · ')}
        </span>
      </span>
    </Link>
  );
}

function PendingRow({ admin }: { admin: boolean }) {
  return (
    <div aria-hidden='true' className='ags-row' data-admin={admin || undefined}>
      <Bar width={36} />
      <div className='ags-two ags-two--wait'>
        <Bar width={150} />
        <Bar height={8} width='min(240px, 100%)' />
      </div>
      {admin ? <Bar width={80} /> : null}
      <Bar width='90%' />
      <Bar width={30} />
      <Bar width={44} />
      <Bar width={50} />
    </div>
  );
}

const WIDER: Record<string, AgentSessionRange | undefined> = {
  '1h': '24h',
  '24h': '7d',
  '7d': '30d',
  '30d': '90d',
};

export default function SessionsView({
  admin,
  onScope,
  scopeChoice,
  t,
}: Props) {
  /* The range is the one the usage tabs share; a preset goes to the server
     by name so its window matches the summary's own. 1 小时 has no server
     preset, so it goes as a window like a custom range. */
  const { range: shared, setPreset } = useUsageRange();
  const window =
    shared.preset === 'custom' || shared.preset === '1h'
      ? {
          endTimestamp: shared.end,
          range: '30d' as const,
          startTimestamp: shared.start,
        }
      : { range: shared.preset };
  const narrow = useIsMobile();
  const state = useSessionListState();
  const { client, keyword, open, page, tokenName, userId, write } = state;
  const list = useAgentSessionsQuery({
    admin,
    client,
    keyword,
    page,
    pageSize: PAGE_SIZE,
    ...window,
    ...stateQuery(state.state),
    tokenName,
    userId: admin && userId ? userId : undefined,
  });
  const items = list.data?.items ?? [];
  const total = list.data?.total ?? 0;
  const filtered = Boolean(
    client || tokenName || (admin && userId) || keyword || state.state,
  );

  /* Nothing in the range and nothing filtered: show how to connect an
     agent, unless there were sessions before the range. The connect card is
     for a person's own sessions; the platform view and a probe that failed
     say the range is empty instead. */
  const idle = list.isSuccess && total === 0 && !filtered;
  const probe = !admin && idle && window.range !== '90d';
  const ever = useAgentSessionsQuery({
    admin,
    enabled: probe,
    page: 1,
    pageSize: 1,
    range: '90d',
  });
  const neverUsed =
    !admin &&
    idle &&
    (window.range === '90d' || (probe && ever.data?.total === 0));
  const pending = list.isPending || (probe && ever.isPending);
  const revealed = useDelayedReveal(pending);
  const wider = WIDER[shared.preset];

  /* A page past the end, from an old link or a shrunken range. */
  const beyond = page > 1 && list.isSuccess && total > 0 && !items.length;
  useEffect(() => {
    if (beyond) write({ page: '' });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [beyond]);

  const head = (
    <LogHeadTools
      admin={admin}
      isFetching={list.isFetching}
      onRefresh={() => void list.refetch()}
      onScope={onScope}
      scopeChoice={scopeChoice}
    />
  );
  const filters = (
    <SessionFilters
      admin={admin}
      narrow={narrow}
      query={window}
      state={state}
      t={t}
    />
  );
  const widen = wider ? (
    <button
      className='ags-btn'
      data-owns-chrome
      onClick={() => setPreset(wider)}
      type='button'
    >
      {t('page.console.usage.empty.widen', { range: rangeLabel(wider, t) })}
    </button>
  ) : null;

  const card = () => {
    if (pending)
      return (
        <div className='ags-card'>
          <KpiStrip count={4} />
          {Array.from({ length: PENDING_ROWS }, (_, index) => (
            <PendingRow admin={admin} key={index} />
          ))}
        </div>
      );
    if (!list.data)
      return (
        <LoadFailed
          className='ags-card ags-failed'
          error={list.error}
          onRetry={() => void list.refetch()}
          t={t}
          title={t(`${SK}.account.failed`)}
        />
      );
    if (neverUsed) return <SessionsOnboarding />;
    if (total === 0)
      return (
        <div className='ags-card ags-empty'>
          <b>
            {filtered
              ? t(`${SK}.list.noMatch`)
              : shared.preset === 'custom'
                ? t(`${SK}.list.noneInWindow`)
                : t(`${SK}.list.noneInRange`, {
                    range: t(`${SK}.range.${shared.preset}`),
                  })}
          </b>
          <span className='ags-empty__ways'>
            {filtered ? (
              <button
                className='ags-btn'
                data-owns-chrome
                onClick={() => clearFilters(state)}
                type='button'
              >
                {t(`${SK}.list.clearFilters`)}
              </button>
            ) : null}
            {widen}
          </span>
        </div>
      );
    return (
      <div
        aria-busy={list.isPlaceholderData || undefined}
        className='ags-card'
        data-stale={list.isPlaceholderData || undefined}
      >
        <KpiStrip cells={summaryCells(list.data.summary, t)} count={4} />
        {narrow ? null : (
          <div
            className='ags-row ags-row--head'
            data-admin={admin || undefined}
          >
            <span>{t(`${SK}.list.col.time`)}</span>
            <span>{t(`${SK}.kpi.count`)}</span>
            {admin ? <span>{t('page.console.log.pill.user')}</span> : null}
            <span className='ags-work'>{t(`${SK}.kpi.work`)}</span>
            <span>{t(`${SK}.kpi.calls`)}</span>
            <span>{t(`${SK}.kpi.tokens`)}</span>
            <span>{t(`${SK}.kpi.spend`)}</span>
          </div>
        )}
        {items.map((session, index) => {
          const previous = items[index - 1];
          const isOpen = !narrow && open === session.id;
          return (
            <Fragment key={session.id}>
              {previous && sameDay(previous.last_at, session.last_at) ? null : (
                <div className='ags-day'>{dayText(session.last_at, t)}</div>
              )}
              {narrow ? (
                <PhoneRow admin={admin} session={session} t={t} />
              ) : (
                <SessionRow
                  admin={admin}
                  onToggle={() => write({ open: isOpen ? '' : session.id })}
                  open={isOpen}
                  session={session}
                  t={t}
                />
              )}
              {isOpen ? (
                <SessionPeek admin={admin} session={session} t={t} />
              ) : null}
            </Fragment>
          );
        })}
        <Pagination
          className='ags-pager'
          currentPage={page}
          onPageChange={(next) =>
            write({ open: '', page: next > 1 ? String(next) : '' })
          }
          pageSize={PAGE_SIZE}
          showTotal={(count: number, [from, to]: [number, number]) =>
            t(`${SK}.list.count`, {
              from: wholeText(from),
              to: wholeText(to),
              total: wholeText(count),
            })
          }
          total={total}
        />
      </div>
    );
  };

  return (
    <div className='ags' data-hold={pending && !revealed ? '' : undefined}>
      {head}
      {filters}
      {card()}
    </div>
  );
}
