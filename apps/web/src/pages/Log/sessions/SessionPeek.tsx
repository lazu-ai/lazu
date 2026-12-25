/* What an open row shows: when the session worked, its dearest calls and the
 * reasons it failed. The rest is on the session's own page. */
import { useMemo } from 'react';
import { Link } from 'react-router-dom';
import {
  SK,
  callTimeText,
  sameDay,
  tokenText,
  wholeText,
} from './session-format';
import { SessionChart } from './SessionChart';
import {
  Bar,
  Cost,
  LoadFailed,
  callSeconds,
  sessionDetailHref,
} from './SessionParts';
import { useDelayedReveal } from '../../../hooks/common/useDelayedReveal';
import {
  type AgentSessionListItem,
  type AgentSessionRequest,
  useAgentSessionDetailQuery,
} from '../../../hooks/usage-logs/useAgentSessions';
import type { TFunction } from 'i18next';

/** A session this short is shown whole, without a chart. */
const SHORT = 5;
const DEAREST = 3;
const REASONS = 5;

type Reason = { at: number; count: number; reason: string };

function reasonsOf(requests: AgentSessionRequest[], fallback: string) {
  const byReason = new Map<string, Reason>();
  for (const request of requests) {
    if (!request.failed) continue;
    const reason = request.error || fallback;
    const known = byReason.get(reason);
    if (known) {
      known.count += 1;
      known.at = Math.max(known.at, request.created_at);
    } else {
      byReason.set(reason, { at: request.created_at, count: 1, reason });
    }
  }
  return [...byReason.values()]
    .sort((a, b) => b.count - a.count || b.at - a.at)
    .slice(0, REASONS);
}

function CallHead({ t, title }: { t: TFunction; title: string }) {
  return (
    <div className='ags-pcall ags-pcall--head'>
      <b>{title}</b>
      <span>{t(`${SK}.detail.col.input`)}</span>
      <span>{t(`${SK}.detail.col.output`)}</span>
      <span>{t(`${SK}.detail.col.duration`)}</span>
      <span>{t(`${SK}.kpi.spend`)}</span>
    </div>
  );
}

function CallLine({
  dated,
  request,
  t,
}: {
  dated: boolean;
  request: AgentSessionRequest;
  t: TFunction;
}) {
  return (
    <div className='ags-pcall'>
      <span>{callTimeText(request.created_at, dated)}</span>
      <span className='ags-clip' title={request.model_name}>
        {request.model_name}
      </span>
      <span>{tokenText(request.prompt_tokens)}</span>
      <span>{wholeText(request.completion_tokens)}</span>
      <span>{callSeconds(request)}</span>
      <Cost call failed={false} microUsd={request.amount_microusd} t={t} />
    </div>
  );
}

function FailLine({
  dated,
  item,
  t,
}: {
  dated: boolean;
  item: Reason;
  t: TFunction;
}) {
  return (
    <div className='ags-pfail'>
      <span>{callTimeText(item.at, dated)}</span>
      <span className='ags-pfail__why'>
        <i aria-hidden='true' className='ags-dot' />
        <span className='ags-clip' title={item.reason}>
          {item.reason}
        </span>
      </span>
      <span>{t(`${SK}.kpi.times`, { value: wholeText(item.count) })}</span>
      <Cost call failed microUsd={0} t={t} />
    </div>
  );
}

export function SessionPeek({
  admin,
  session,
  t,
}: {
  admin: boolean;
  session: AgentSessionListItem;
  t: TFunction;
}) {
  const query = useAgentSessionDetailQuery({ admin, id: session.id });
  const revealed = useDelayedReveal(query.isPending);
  const detail = query.data;
  const requests = useMemo(() => detail?.requests ?? [], [detail?.requests]);
  const reasons = useMemo(
    () => reasonsOf(requests, t(`${SK}.detail.failed`)),
    [requests, t],
  );
  const dated = !sameDay(session.started_at, session.last_at);

  if (query.isPending) {
    return (
      <div
        className='ags-peek ags-peek--wait'
        data-hold={revealed ? undefined : ''}
      >
        <Bar height={76} width='100%' />
        {[180, 220].map((width) => (
          <span className='ags-peek__waitrow' key={width}>
            <Bar width={width} />
            <Bar width={80} />
          </span>
        ))}
      </div>
    );
  }
  if (!detail) {
    return (
      <LoadFailed
        className='ags-peek ags-peek--failed'
        error={query.error}
        onRetry={() => void query.refetch()}
        t={t}
        title={t(`${SK}.peek.failed`)}
      />
    );
  }

  const total = detail.session.request_count;
  const allFailed = detail.session.error_count >= total;
  const body = () => {
    if (requests.length === 0)
      return <p className='ags-peek__none'>{t(`${SK}.detail.noDetail`)}</p>;
    if (allFailed)
      return reasons.map((item) => (
        <FailLine dated={dated} item={item} key={item.reason} t={t} />
      ));
    if (!detail.requests_complete)
      return (
        <p className='ags-peek__none'>
          {t(`${SK}.peek.partial`, {
            available: wholeText(detail.requests_available),
            total: wholeText(total),
          })}
        </p>
      );
    if (requests.length <= SHORT)
      return (
        <>
          <CallHead t={t} title={t(`${SK}.kpi.calls`)} />
          {requests.map((request, index) =>
            request.failed ? (
              <FailLine
                dated={dated}
                item={{
                  at: request.created_at,
                  count: 1,
                  reason: request.error || t(`${SK}.detail.failed`),
                }}
                key={request.request_id || index}
                t={t}
              />
            ) : (
              <CallLine
                dated={dated}
                key={request.request_id || index}
                request={request}
                t={t}
              />
            ),
          )}
        </>
      );
    const dearest = requests
      .filter((request) => !request.failed && request.amount_microusd > 0)
      .sort((a, b) => b.amount_microusd - a.amount_microusd)
      .slice(0, DEAREST);
    return (
      <>
        <div className='ags-peek__chart'>
          <SessionChart requests={requests} t={t} />
        </div>
        {dearest.length ? (
          <>
            <CallHead
              t={t}
              title={t(`${SK}.peek.dearest`, { n: dearest.length })}
            />
            {dearest.map((request, index) => (
              <CallLine
                dated={dated}
                key={request.request_id || index}
                request={request}
                t={t}
              />
            ))}
          </>
        ) : null}
        {reasons.length ? (
          <>
            <div className='ags-peek__sub'>{t(`${SK}.detail.failed`)}</div>
            {reasons.map((item) => (
              <FailLine dated={dated} item={item} key={item.reason} t={t} />
            ))}
          </>
        ) : null}
      </>
    );
  };

  return (
    <div className='ags-peek'>
      {body()}
      <div className='ags-peek__foot'>
        <span>{t(`${SK}.peek.total`, { n: wholeText(total) })}</span>
        <Link className='ags-btn' to={sessionDetailHref(session.id, admin)}>
          {t(`${SK}.list.openFull`)}
        </Link>
      </div>
    </div>
  );
}
