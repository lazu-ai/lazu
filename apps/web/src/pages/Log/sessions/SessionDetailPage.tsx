/* /console/usage/sessions/:id — one task an agent ran: what it cost against
 * the list price, when it worked, which models did the work, and every API
 * call it made. */
import { ChevronDown, ChevronLeft, Copy, Download } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useParams } from 'react-router-dom';
import { type ChartSegment, segmentsOf } from './session-chart';
import {
  SK,
  cacheRatio,
  durationText,
  pct,
  sessionNames,
  shortSessionId,
  spanText,
  tokenText,
  wholeText,
} from './session-format';
import { SessionCalls } from './SessionCalls';
import { SessionChart } from './SessionChart';
import {
  Bar,
  FailedNote,
  type Kpi,
  KpiStrip,
  LoadFailed,
  SavedPill,
  SessionBadge,
} from './SessionParts';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '../../../components/ui/dropdown-menu';
import { formatMicroUsd } from '../../../components/ui/metric-format';
import { notify } from '../../../components/ui/toast';
import { copy, showError } from '../../../helpers/utils';
import { useDelayedReveal } from '../../../hooks/common/useDelayedReveal';
import { useIsMobile } from '../../../hooks/common/useIsMobile';
import {
  type AgentSessionDetail,
  useAgentSessionDetailQuery,
} from '../../../hooks/usage-logs/useAgentSessions';
import { useUsageScope } from '../../../hooks/usage-logs/useUsageScope';
import { readApiError } from '../../../lib/api-error';
import '../log-table.css';
import './sessions.css';
import type { TFunction } from 'i18next';
import type { ReactNode } from 'react';

function downloadFile(name: string, type: string, content: string) {
  const blob = new Blob([content], { type });
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = name;
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  URL.revokeObjectURL(url);
}

const csvCell = (value: unknown) => {
  const text = String(value ?? '');
  return /[",\n]/.test(text) ? `"${text.replace(/"/g, '""')}"` : text;
};

function requestsCsv(detail: AgentSessionDetail) {
  const header = [
    'created_at',
    'request_id',
    'thread_id',
    'kind',
    'model',
    'lane',
    'prompt_tokens',
    'completion_tokens',
    'cached_tokens',
    'amount_usd',
    'official_usd',
    'duration_seconds',
    'failed',
    'error',
  ];
  const rows = detail.requests.map((request) =>
    [
      new Date(request.created_at * 1000).toISOString(),
      request.request_id,
      request.thread_id,
      request.kind,
      request.model_name,
      request.lane ?? '',
      request.prompt_tokens,
      request.completion_tokens,
      request.cached_tokens,
      (request.amount_microusd / 1_000_000).toFixed(6),
      request.official_microusd
        ? (request.official_microusd / 1_000_000).toFixed(6)
        : '',
      request.duration_seconds,
      request.failed ? 'true' : 'false',
      request.error ?? '',
    ]
      .map(csvCell)
      .join(','),
  );
  return [header.join(','), ...rows].join('\n');
}

export default function SessionDetailPage() {
  const { t } = useTranslation();
  const { id = '' } = useParams();
  const { admin } = useUsageScope();
  const narrow = useIsMobile();
  const usageHref = `/console/usage?scope=${admin ? 'platform' : 'self'}`;
  const sessionsHref = `${usageHref}&view=sessions`;
  const query = useAgentSessionDetailQuery({ admin, id });
  const pending = query.isPending;
  const revealed = useDelayedReveal(pending);
  const detail = query.data;
  const [segment, setSegment] = useState<ChartSegment | null>(null);

  const copyText = async (value: unknown) => {
    if (await copy(String(value ?? ''))) {
      notify.success(t('page.console.tables.copied'));
    } else {
      showError(t('page.console.tables.copyFailed'));
    }
  };

  const actions = detail ? (
    <HeadActions copyText={copyText} detail={detail} narrow={narrow} t={t} />
  ) : null;

  const content = () => {
    if (pending)
      return (
        <>
          <div className='ags-title'>
            <div className='ags-two ags-two--wait'>
              <Bar height={22} width={220} />
              <Bar width={320} />
            </div>
          </div>
          <div className='ags-card'>
            <KpiStrip count={4} />
          </div>
          <div className='ags-card ags-wait'>
            <Bar height={76} width='100%' />
          </div>
        </>
      );
    if (!detail) {
      if (readApiError(query.error).status === 404)
        return (
          <div className='ags-card ags-empty ags-empty--gone'>
            <b>{t(`${SK}.detail.gone`)}</b>
            <Link className='ags-btn' to={sessionsHref}>
              {t(`${SK}.detail.backToList`)}
            </Link>
          </div>
        );
      return (
        <LoadFailed
          className='ags-card ags-failed'
          error={query.error}
          onRetry={() => void query.refetch()}
          t={t}
          title={t(`${SK}.account.failed`)}
        />
      );
    }
    const complete = detail.requests_complete && detail.requests.length > 0;
    return (
      <>
        <DetailTitle admin={admin} detail={detail} narrow={narrow} t={t}>
          {narrow ? null : actions}
        </DetailTitle>
        <div className='ags-card'>
          <KpiStrip cells={detailCells(detail, t)} count={4} />
        </div>
        {detail.requests.length > 0 && !detail.requests_complete ? (
          <Coverage detail={detail} query={query} t={t} />
        ) : null}
        {complete ? (
          <section className='ags-card'>
            {narrow ? null : (
              <div className='ags-head'>
                <h2>{t(`${SK}.activity.title`)}</h2>
              </div>
            )}
            <div className='ags-activity'>
              <SessionChart
                onPick={setSegment}
                picked={segment}
                requests={detail.requests}
                t={t}
              />
            </div>
          </section>
        ) : null}
        {detail.models.length > 1 ? (
          <Models complete={complete} detail={detail} t={t} />
        ) : null}
        {detail.requests.length > 0 ? (
          <SessionCalls
            admin={admin}
            copyText={copyText}
            detail={detail}
            narrow={narrow}
            onSegment={setSegment}
            segment={segment}
            t={t}
          />
        ) : (
          <div className='ags-card ags-expired'>
            {t(`${SK}.detail.noDetail`)}
          </div>
        )}
      </>
    );
  };

  return (
    <div
      className='ags ags-detail'
      data-hold={pending && !revealed ? '' : undefined}
    >
      {narrow ? (
        <div className='ags-phonebar'>
          <Link to={sessionsHref}>
            <ChevronLeft aria-hidden='true' size={18} />
            {t(`${SK}.tabs.sessions`)}
          </Link>
          {actions}
        </div>
      ) : (
        <nav
          aria-label={t(`${SK}.detail.breadcrumbAria`)}
          className='ags-crumbs'
        >
          <Link to={usageHref}>{t(`${SK}.detail.crumbUsage`)}</Link>
          <span aria-hidden='true'>›</span>
          <Link to={sessionsHref}>{t(`${SK}.tabs.sessions`)}</Link>
          <span aria-hidden='true'>›</span>
          <span className='ags-crumbs__here'>
            {detail ? shortSessionId(detail.session.session_id) : id.slice(-6)}
          </span>
        </nav>
      )}
      {content()}
    </div>
  );
}

function HeadActions({
  copyText,
  detail,
  narrow,
  t,
}: {
  copyText: (value: unknown) => void;
  detail: AgentSessionDetail;
  narrow: boolean;
  t: TFunction;
}) {
  const { session } = detail;
  const exportName = `session-${shortSessionId(session.session_id) || session.id}`;
  const copyLabel = t(`${SK}.detail.copyId`);
  const exportLabel = t(`${SK}.detail.export`);
  const className = narrow ? 'ags-iconbtn' : 'ags-btn';
  const size = narrow ? 18 : 14;
  return (
    <span className='ags-actions'>
      <button
        aria-label={copyLabel}
        className={className}
        data-owns-chrome
        onClick={() => copyText(session.session_id)}
        type='button'
      >
        <Copy aria-hidden='true' size={size} />
        {narrow ? null : copyLabel}
      </button>
      <DropdownMenu>
        <DropdownMenuTrigger>
          <button
            aria-label={exportLabel}
            className={className}
            data-owns-chrome
            type='button'
          >
            <Download aria-hidden='true' size={size} />
            {narrow ? null : (
              <>
                {exportLabel}
                <ChevronDown aria-hidden='true' size={13} />
              </>
            )}
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align='end'>
          <DropdownMenuItem
            onSelect={() =>
              downloadFile(
                `${exportName}.json`,
                'application/json',
                JSON.stringify(detail, null, 2),
              )
            }
          >
            {t(`${SK}.detail.exportJson`)}
          </DropdownMenuItem>
          <DropdownMenuItem
            disabled={!detail.requests_complete}
            onSelect={() =>
              downloadFile(
                `${exportName}-calls.csv`,
                'text/csv;charset=utf-8',
                requestsCsv(detail),
              )
            }
          >
            {t(`${SK}.detail.exportCsv`)}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </span>
  );
}

function DetailTitle({
  admin,
  children,
  detail,
  narrow,
  t,
}: {
  admin: boolean;
  children: ReactNode;
  detail: AgentSessionDetail;
  narrow: boolean;
  t: TFunction;
}) {
  const { session } = detail;
  const opening = detail.first_message.split('\n').find((line) => line.trim());
  const { agent, facts, title } = sessionNames(
    {
      ...session,
      /* Subagents have their own figure below. */
      compact_count: 0,
      models: detail.models,
      subagent_count: 0,
      title: opening || session.title,
    },
    t,
    true,
  );
  const id = shortSessionId(session.session_id);
  /* A log is stamped when the call ends; with every call here the first
     one's start is known, and the chart opens on it. */
  const began =
    (detail.requests_complete && segmentsOf(detail.requests)[0]?.from) ||
    session.started_at;
  const line = [
    /* The trail above ends in the id; a phone has no trail. */
    ...(narrow ? facts : facts.filter((fact) => fact !== id)),
    spanText(began, session.last_at),
    session.compact_count ? `Compact ${session.compact_count}` : '',
    session.client_version,
  ].filter(Boolean);
  return (
    <header className='ags-title'>
      <div>
        <span className='ags-title__name'>
          <SessionBadge client={agent} />
          <h1 title={title}>{title}</h1>
        </span>
        <span className='ags-sub'>
          {admin && detail.username ? (
            <>
              <Link
                to={`/console/organizations?account=${encodeURIComponent(detail.username)}`}
              >
                {detail.username}
              </Link>
              {' · '}
            </>
          ) : null}
          {line.join(' · ')}
        </span>
      </div>
      {children}
    </header>
  );
}

function detailCells(detail: AgentSessionDetail, t: TFunction): Kpi[] {
  const { session, threads } = detail;
  const hit = cacheRatio(session.cached_tokens, session.prompt_tokens);
  /* Work time comes from the calls themselves. When some cannot be read,
     only the time from first to last is known, and it is called that. */
  const segments =
    detail.requests_complete && detail.requests.length > 0
      ? segmentsOf(detail.requests)
      : null;
  const subs = threads.filter((thread) => thread.thread_id);
  const subSpend = subs.reduce((sum, item) => sum + item.amount_microusd, 0);
  const cells: Kpi[] = [
    {
      label: t(`${SK}.kpi.spend`),
      note: <SavedPill figures={session} t={t} />,
      value: formatMicroUsd(session.amount_microusd),
    },
    {
      label: t(`${SK}.kpi.calls`),
      note: <FailedNote count={session.error_count} t={t} />,
      value: wholeText(session.request_count),
    },
    {
      label: t(`${SK}.kpi.tokens`),
      note:
        hit === null ? null : (
          <span>{t(`${SK}.list.cache`, { pct: pct(hit) })}</span>
        ),
      value: tokenText(session.prompt_tokens + session.completion_tokens),
    },
    segments
      ? {
          label: t(`${SK}.kpi.work`),
          note:
            segments.length > 1 ? (
              <span>{t(`${SK}.work.segments`, { n: segments.length })}</span>
            ) : null,
          text: true,
          value: durationText(
            segments.reduce((sum, part) => sum + part.to - part.from, 0),
            t,
          ),
        }
      : {
          label: t(`${SK}.kpi.span`),
          text: true,
          value: durationText(session.last_at - session.started_at, t),
        },
  ];
  if (subs.length)
    cells.push({
      label: 'Subagent',
      note:
        session.amount_microusd > 0 ? (
          <span>
            {t(`${SK}.detail.subagentShare`, {
              pct: pct(Math.min(1, subSpend / session.amount_microusd)),
            })}
          </span>
        ) : null,
      value: wholeText(subs.length),
    });
  return cells;
}

/** Some of the session's calls are not here: how many are, and the rest of
 *  what can still be read. */
function Coverage({
  detail,
  query,
  t,
}: {
  detail: AgentSessionDetail;
  query: ReturnType<typeof useAgentSessionDetailQuery>;
  t: TFunction;
}) {
  return (
    <div className='ags-card ags-coverage'>
      <span>
        {query.isFetchNextPageError
          ? t(`${SK}.detail.pageFailed`)
          : t(`${SK}.detail.coverage`, {
              available: wholeText(detail.requests_available),
              loaded: wholeText(detail.requests.length),
              total: wholeText(detail.session.request_count),
            })}
      </span>
      {query.hasNextPage ? (
        <button
          className='ags-btn'
          data-owns-chrome
          disabled={query.isFetchingNextPage}
          onClick={() => void query.fetchNextPage()}
          type='button'
        >
          {t(`${SK}.detail.loadMore`)}
        </button>
      ) : null}
    </div>
  );
}

function Models({
  complete,
  detail,
  t,
}: {
  complete: boolean;
  detail: AgentSessionDetail;
  t: TFunction;
}) {
  const hits = new Map<string, { cached: number; prompt: number }>();
  if (complete)
    for (const request of detail.requests) {
      const sum = hits.get(request.model_name) ?? { cached: 0, prompt: 0 };
      sum.cached += request.cached_tokens;
      sum.prompt += request.prompt_tokens;
      hits.set(request.model_name, sum);
    }
  return (
    <section className='ags-card'>
      <div className='ags-head'>
        <h2>{t(`${SK}.detail.colModel`)}</h2>
      </div>
      <div className='ags-model ags-model--head'>
        <span>{t(`${SK}.detail.colModel`)}</span>
        <span>{t(`${SK}.kpi.calls`)}</span>
        <span>{t(`${SK}.kpi.tokens`)}</span>
        <span>{t(`${SK}.detail.col.cache`)}</span>
        <span>{t(`${SK}.kpi.spend`)}</span>
      </div>
      {detail.models.map((model) => {
        const hit = hits.get(model.model_name);
        return (
          <div className='ags-model' key={model.model_name}>
            <span className='ags-clip' title={model.model_name}>
              {model.model_name}
            </span>
            <span>{wholeText(model.request_count)}</span>
            <span>{tokenText(model.tokens)}</span>
            <span>{pct(hit ? cacheRatio(hit.cached, hit.prompt) : null)}</span>
            <span>{formatMicroUsd(model.amount_microusd)}</span>
          </div>
        );
      })}
    </section>
  );
}
