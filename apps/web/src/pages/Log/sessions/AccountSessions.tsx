/* 平台管理 · 客户账户 → 会话: what this customer's agents have been doing,
 * so a complaint can be read against the actual tasks. Operator view. */
import { Link } from 'react-router-dom';
import {
  SK,
  rangeLabel,
  sessionNames,
  tokenText,
  whenText,
  wholeText,
} from './session-format';
import {
  Bar,
  Cost,
  LoadFailed,
  SessionBadge,
  SessionStatus,
  sessionDetailHref,
} from './SessionParts';
import { agentName } from '../../../components/ui/agent-badge';
import { formatMicroUsd } from '../../../components/ui/metric-format';
import { useDelayedReveal } from '../../../hooks/common/useDelayedReveal';
import { useAgentSessionsQuery } from '../../../hooks/usage-logs/useAgentSessions';
import './sessions.css';
import type { TFunction } from 'i18next';

const ROWS = 8;
const RANGE = '7d';

type Props = {
  clientBreakdown?: { count: number; framework: string }[];
  /** Internal user id the admin endpoint narrows by. */
  userId?: number;
  t: TFunction;
};

export default function AccountSessions({ clientBreakdown, t, userId }: Props) {
  const query = useAgentSessionsQuery({
    admin: true,
    enabled: Boolean(userId),
    page: 1,
    pageSize: ROWS,
    range: RANGE,
    userId,
  });
  const pending = query.isPending;
  const revealed = useDelayedReveal(pending);
  const summary = query.data?.summary;
  const items = query.data?.items ?? [];
  const known = (clientBreakdown ?? []).filter((entry) => entry.count > 0);
  const calls = known.reduce((sum, entry) => sum + entry.count, 0);
  const clients = known
    .filter((entry) => entry.framework)
    .sort((a, b) => b.count - a.count)
    .slice(0, 3);

  return (
    <div className='ags-acct' data-hold={pending && !revealed ? '' : undefined}>
      <div className='ags-acct__head'>
        {clients.length ? (
          <>
            <span className='ags-none'>{t(`${SK}.account.clients`)}</span>
            {clients.map((entry) => (
              <span key={entry.framework}>
                {`${agentName(entry.framework)} ${Math.round((entry.count / calls) * 100)}%`}
              </span>
            ))}
          </>
        ) : null}
        <span className='ags-acct__sum'>
          {summary ? (
            [
              rangeLabel(RANGE, t),
              t(`${SK}.account.count`, { n: wholeText(summary.sessions) }),
              tokenText(summary.tokens),
              formatMicroUsd(summary.amount_microusd),
            ].join(' · ')
          ) : pending ? (
            <Bar width={200} />
          ) : null}
        </span>
      </div>
      {pending ? (
        Array.from({ length: 4 }, (_, index) => (
          <div aria-hidden='true' className='ags-acct__row' key={index}>
            <span className='ags-two ags-two--wait'>
              <Bar width={150} />
              <Bar height={8} width={220} />
            </span>
            <Bar width={70} />
            <Bar width={90} />
            <Bar width={50} />
          </div>
        ))
      ) : !query.data ? (
        <LoadFailed
          className='ags-failed'
          error={query.error}
          onRetry={() => void query.refetch()}
          t={t}
          title={t(`${SK}.account.failed`)}
        />
      ) : items.length === 0 ? (
        <p className='ags-expired'>
          {t(`${SK}.list.noneInRange`, { range: rangeLabel(RANGE, t) })}
        </p>
      ) : (
        items.map((session) => {
          const { agent, facts, title } = sessionNames(session, t, true);
          return (
            <Link
              className='ags-acct__row'
              key={session.id}
              to={sessionDetailHref(session.id, true)}
            >
              <span className='ags-two'>
                <span className='ags-name'>
                  <SessionBadge client={agent} />
                  <b className='ags-clip' title={title}>
                    {title}
                  </b>
                  <SessionStatus session={session} t={t} />
                </span>
                <span className='ags-sub'>{facts.join(' · ')}</span>
              </span>
              <span className='ags-mono'>{whenText(session.last_at)}</span>
              <span>
                {[
                  session.tokens > 0 ? tokenText(session.tokens) : '—',
                  t(`${SK}.kpi.times`, {
                    value: wholeText(session.request_count),
                  }),
                ].join(' · ')}
              </span>
              <Cost
                failed={session.error_count >= session.request_count}
                microUsd={session.amount_microusd}
                t={t}
              />
            </Link>
          );
        })
      )}
    </div>
  );
}
