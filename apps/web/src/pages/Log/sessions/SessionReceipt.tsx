/* The session a request belongs to: a cell in the API 调用 table and a block
 * in the opened receipt. */
import { useNavigate } from 'react-router-dom';
import {
  SK,
  isUngrouped,
  kindName,
  requestKind,
  sessionNames,
  sessionSourceLabel,
  threadLabel,
  wholeText,
} from './session-format';
import { Bar, SessionBadge, ShortId, sessionDetailHref } from './SessionParts';
import { agentName, isKnownAgent } from '../../../components/ui/agent-badge';
import { useDelayedReveal } from '../../../hooks/common/useDelayedReveal';
import {
  useAgentSessionDetailQuery,
  useAgentSessionLookupQuery,
} from '../../../hooks/usage-logs/useAgentSessions';
import './sessions.css';
import type { TFunction } from 'i18next';

type SessionFields = {
  client_framework?: string;
  created_at?: number;
  parent_thread_id?: string;
  request_id?: string;
  request_kind?: string;
  session_id?: string;
  session_source?: string;
  thread_id?: string;
  user_id?: number | string;
};

/** API 调用 table cell: which agent, which session, and what kind of call
 *  when it was not the main thread's. */
export function SessionLogCell({ record }: { record: SessionFields }) {
  // Requests grouped by Key carried no session id: they belong to no agent
  // session.
  if (!record.session_id || isUngrouped(record.session_source))
    return <span className='logv2-faint'>—</span>;
  const client = record.client_framework || '';
  const kind = kindName(requestKind(record));
  return (
    <span className='ags-logcell'>
      <SessionBadge client={isKnownAgent(client) ? client : ''} />
      <ShortId id={record.session_id} />
      {kind ? <span>{kind}</span> : null}
    </span>
  );
}

/** Receipt block: which session, which thread, where in the session, and
 *  where the id came from. */
export function SessionReceiptBlock({
  isAdminUser,
  record,
  t,
}: {
  isAdminUser: boolean;
  record: SessionFields;
  t: TFunction;
}) {
  const navigate = useNavigate();
  const sessionId = record.session_id || '';
  const lookup = useAgentSessionLookupQuery({
    admin: isAdminUser,
    at: Number(record.created_at) || 0,
    enabled: Boolean(sessionId) && !isUngrouped(record.session_source),
    sessionId,
    userId: isAdminUser ? record.user_id : undefined,
  });
  const session = lookup.data ?? null;
  const detail = useAgentSessionDetailQuery({
    admin: isAdminUser,
    enabled: Boolean(session?.id && record.request_id),
    id: session?.id ?? '',
  });
  const waiting = lookup.isPending || (Boolean(session) && detail.isPending);
  const revealed = useDelayedReveal(waiting);
  if (!sessionId || isUngrouped(record.session_source)) return null;

  const position = (() => {
    if (!detail.data || !record.request_id) return null;
    const index = detail.data.requests.findIndex(
      (request) => request.request_id === record.request_id,
    );
    return index < 0 ? null : index + 1;
  })();
  const positioning =
    lookup.isPending || (Boolean(session) && detail.isPending);
  const client = record.client_framework || '';
  const agent = isKnownAgent(client) ? client : '';
  const name = session
    ? sessionNames({ ...session, title: '' }, t, false).title
    : agentName(client);

  return (
    <div className='ags-rcpt' data-hold={waiting && !revealed ? '' : undefined}>
      <div className='ags-rcpt__head'>
        <strong>{t(`${SK}.tabs.sessions`)}</strong>
        <button
          className='ags-btn'
          data-owns-chrome
          disabled={!session}
          onClick={(event) => {
            event.stopPropagation();
            if (session) navigate(sessionDetailHref(session.id, isAdminUser));
          }}
          type='button'
        >
          {t(`${SK}.receipt.open`)}
        </button>
      </div>
      <div className='ags-rcpt__fact'>
        <span>{t(`${SK}.kpi.count`)}</span>
        <span className='ags-rcpt__who'>
          <SessionBadge client={agent} />
          <b className='ags-clip'>{name}</b>
          <ShortId id={sessionId} />
        </span>
      </div>
      {record.thread_id ? (
        <div className='ags-rcpt__fact'>
          <span>{t(`${SK}.detail.col.thread`)}</span>
          <span title={record.thread_id}>
            {threadLabel(record.thread_id, t)}
          </span>
        </div>
      ) : null}
      {record.request_id && (positioning || position !== null) ? (
        <div className='ags-rcpt__fact'>
          <span>{t(`${SK}.receipt.position`)}</span>
          <span>
            {position === null || !session ? (
              <Bar width={80} />
            ) : (
              t(`${SK}.receipt.positionValue`, {
                n: wholeText(position),
                total: wholeText(session.request_count),
              })
            )}
          </span>
        </div>
      ) : null}
      <div className='ags-rcpt__fact'>
        <span>{t(`${SK}.receipt.source`)}</span>
        <span className='ags-mono'>
          {sessionSourceLabel(record.session_source, t)}
        </span>
      </div>
    </div>
  );
}
