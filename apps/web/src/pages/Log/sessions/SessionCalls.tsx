/* The calls of one session, newest first, narrowed by thread, by failure or
 * by a stretch picked on the chart. A row opens the same receipt as in API
 * 调用. */
import { X } from 'lucide-react';
import { useState } from 'react';
import {
  SK,
  callTimeText,
  kindName,
  threadLabel,
  tokenText,
  wholeText,
} from './session-format';
import { segmentLabel } from './SessionChart';
import { Cost, SessionLaneChip, callSeconds, errorCode } from './SessionParts';
import { Pagination } from '../../../components/ui/pagination';
import { PendingBlock } from '../../../components/ui/pending';
import { useDelayedReveal } from '../../../hooks/common/useDelayedReveal';
import { useUsageLogRequestQuery } from '../../../hooks/usage-logs/useUsageLogsQuery';
import { FilterPill } from '../FilterPill';
import { LogDetailPanel, type LogRecord } from '../log-support';
import type { ChartSegment } from './session-chart';
import type {
  AgentSessionDetail,
  AgentSessionRequest,
} from '../../../hooks/usage-logs/useAgentSessions';
import type { TFunction } from 'i18next';

const CALL_PAGE = 50;
/** The main thread's id is empty; the filter needs a word for it. */
const MAIN = 'main';

const failText = (count: number, t: TFunction) =>
  t(`${SK}.detail.failedTitle`, { n: wholeText(count) });

export function SessionCalls({
  admin,
  copyText,
  detail,
  narrow,
  onSegment,
  segment,
  t,
}: {
  admin: boolean;
  copyText: (value: unknown) => void;
  detail: AgentSessionDetail;
  narrow: boolean;
  onSegment: (segment: ChartSegment | null) => void;
  segment: ChartSegment | null;
  t: TFunction;
}) {
  const [failed, setFailed] = useState(false);
  const [thread, setThread] = useState('');
  const [open, setOpen] = useState<string | null>(null);
  /* The page belongs to the filters it was turned under. */
  const scope = `${failed}|${thread}|${segment?.from ?? ''}`;
  const [turned, setTurned] = useState({ page: 1, scope });
  const page = turned.scope === scope ? turned.page : 1;
  const setPage = (next: number) => setTurned({ page: next, scope });

  const { session, threads } = detail;
  const threaded = threads.some((item) => item.thread_id);
  const dated =
    new Date(session.started_at * 1000).toDateString() !==
    new Date(session.last_at * 1000).toDateString();
  const calls = detail.requests
    .map((request, index) => ({
      key: request.request_id || `${request.created_at}-${index}`,
      request,
    }))
    .filter(
      ({ request }) =>
        (!failed || request.failed) &&
        (!thread || (request.thread_id || MAIN) === thread) &&
        (!segment ||
          (request.created_at >= segment.from &&
            request.created_at <= segment.to)),
    )
    .reverse();
  const narrowed = failed || thread || segment;
  /* A phone reads on under what it has read; a desktop turns pages. */
  const shown = calls.slice(
    narrow ? 0 : (page - 1) * CALL_PAGE,
    page * CALL_PAGE,
  );
  const count = narrowed ? calls.length : session.request_count;

  return (
    <section
      className='ags-card ags-calls'
      data-dated={dated || undefined}
      data-threads={threaded || undefined}
      id='requests'
    >
      <div className='ags-head'>
        <h2>
          {failed
            ? failText(count, t)
            : t(`${SK}.detail.callsTitle`, { n: wholeText(count) })}
        </h2>
        <span className='ags-head__tools'>
          {segment ? (
            <button
              aria-label={t(`${SK}.activity.clearRange`)}
              className='logv3-pill'
              data-owns-chrome
              data-set
              onClick={() => onSegment(null)}
              type='button'
            >
              {segmentLabel(segment)}
              <X aria-hidden='true' size={11} />
            </button>
          ) : null}
          {threaded ? (
            <FilterPill
              all={{ count: session.request_count }}
              label={t(`${SK}.detail.col.thread`)}
              loading={false}
              menuClass='ags-menu'
              onClear={() => setThread('')}
              onPick={setThread}
              options={threads.map((item) => ({
                count: item.request_count,
                label: threadLabel(item.thread_id, t),
                value: item.thread_id || MAIN,
              }))}
              sheet={narrow}
              value={thread}
              valueLabel={threadLabel(thread === MAIN ? '' : thread, t)}
            />
          ) : null}
          <span className='logv2-seg logv3-seg ags-seg' role='group'>
            {[false, true].map((value) => (
              <button
                aria-pressed={failed === value}
                className='logv2-seg__button'
                data-active={failed === value ? 'true' : undefined}
                data-owns-chrome
                key={String(value)}
                onClick={() => setFailed(value)}
                type='button'
              >
                {value
                  ? t(`${SK}.detail.filterFailed`)
                  : t(`${SK}.detail.filterAll`)}
              </button>
            ))}
          </span>
        </span>
      </div>
      {calls.length === 0 ? (
        <p className='ags-calls__none'>
          {failed ? t(`${SK}.detail.noFailed`) : t(`${SK}.detail.noRequests`)}
        </p>
      ) : (
        <>
          {narrow ? null : (
            <div className='ags-call ags-call--head'>
              <span>{t(`${SK}.list.col.time`)}</span>
              {threaded ? <span>{t(`${SK}.detail.col.thread`)}</span> : null}
              <span>{t(`${SK}.list.col.modelLane`)}</span>
              <span>{t(`${SK}.detail.col.io`)}</span>
              <span>{t(`${SK}.detail.col.duration`)}</span>
              <span>{t(`${SK}.list.col.status`)}</span>
              <span>{t(`${SK}.kpi.spend`)}</span>
            </div>
          )}
          {shown.map(({ key, request }) => {
            const isOpen = open === key;
            const Row = narrow ? PhoneCall : CallRow;
            return (
              <div key={key}>
                <Row
                  dated={dated}
                  onToggle={
                    request.request_id
                      ? () => setOpen(isOpen ? null : key)
                      : undefined
                  }
                  open={isOpen}
                  request={request}
                  t={t}
                  threaded={threaded}
                />
                {isOpen ? (
                  <CallReceipt
                    admin={admin}
                    copyText={copyText}
                    requestId={request.request_id}
                    t={t}
                  />
                ) : null}
              </div>
            );
          })}
          {narrow ? (
            shown.length < calls.length ? (
              <div className='ags-calls__more'>
                <button
                  className='ags-btn'
                  data-owns-chrome
                  onClick={() => setPage(page + 1)}
                  type='button'
                >
                  {t(`${SK}.detail.showMore`)}
                </button>
              </div>
            ) : null
          ) : failed && calls.length <= CALL_PAGE ? null : (
            <Pagination
              className='ags-pager'
              currentPage={page}
              onPageChange={(next) => {
                setPage(next);
                document
                  .getElementById('requests')
                  ?.scrollIntoView({ block: 'start' });
              }}
              pageSize={CALL_PAGE}
              showTotal={(total: number, [from, to]: [number, number]) =>
                t(`${SK}.detail.count`, {
                  from: wholeText(from),
                  to: wholeText(to),
                  total: wholeText(total),
                })
              }
              total={calls.length}
            />
          )}
        </>
      )}
    </section>
  );
}

type CallProps = {
  dated: boolean;
  onToggle?: () => void;
  open: boolean;
  request: AgentSessionRequest;
  t: TFunction;
  threaded: boolean;
};

function TimeButton({ dated, onToggle, open, request }: CallProps) {
  const text = callTimeText(request.created_at, dated);
  return onToggle ? (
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
      {text}
    </button>
  ) : (
    <span className='ags-time'>{text}</span>
  );
}

const inOut = (request: AgentSessionRequest) =>
  request.failed
    ? '—'
    : `${tokenText(request.prompt_tokens)} → ${wholeText(request.completion_tokens)}`;

/** 成功, a kind worth naming, or the failure's code. */
function CallStatus({
  request,
  t,
}: {
  request: AgentSessionRequest;
  t: TFunction;
}) {
  if (request.failed)
    return (
      <span className='ags-callstate' data-failed title={request.error}>
        <i aria-hidden='true' className='ags-dot' />
        <span className='ags-clip'>{errorCode(request, t)}</span>
      </span>
    );
  /* The thread column already says whose call it was. */
  const kind = request.kind === 'subagent' ? '' : kindName(request.kind);
  return kind ? (
    <span className='ags-callstate' data-kind>
      {kind}
    </span>
  ) : (
    <span className='ags-callstate'>{t(`${SK}.status.ok`)}</span>
  );
}

function CallRow(props: CallProps) {
  const { onToggle, open, request, t, threaded } = props;
  return (
    // The row is a pointer shortcut; the time button is its keyboard handle.
    // eslint-disable-next-line jsx-a11y/click-events-have-key-events, jsx-a11y/no-static-element-interactions
    <div
      className='ags-call'
      data-open={open || undefined}
      data-openable={Boolean(onToggle) || undefined}
      onClick={onToggle}
    >
      <TimeButton {...props} />
      {threaded ? (
        <span className='ags-clip' title={request.thread_id || undefined}>
          {threadLabel(request.thread_id, t)}
        </span>
      ) : null}
      <span className='ags-call__model'>
        <span className='ags-clip' title={request.model_name}>
          {request.model_name || '—'}
        </span>
        {request.lane ? <SessionLaneChip lane={request.lane} t={t} /> : null}
      </span>
      <span className='ags-num'>{inOut(request)}</span>
      <span className='ags-num'>{callSeconds(request)}</span>
      <CallStatus request={request} t={t} />
      <Cost
        call
        failed={request.failed}
        microUsd={request.amount_microusd}
        t={t}
      />
    </div>
  );
}

function PhoneCall(props: CallProps) {
  const { onToggle, request, t, threaded } = props;
  return (
    // eslint-disable-next-line jsx-a11y/click-events-have-key-events, jsx-a11y/no-static-element-interactions
    <div className='ags-pcallrow' onClick={onToggle}>
      <span className='ags-pcallrow__top'>
        <TimeButton {...props} />
        {request.failed || request.kind === 'compact' ? (
          <CallStatus request={request} t={t} />
        ) : null}
        <Cost
          call
          failed={request.failed}
          microUsd={request.amount_microusd}
          t={t}
        />
      </span>
      <span className='ags-sub ags-mono'>
        {[
          threaded && request.thread_id
            ? threadLabel(request.thread_id, t)
            : '',
          request.model_name,
          request.failed ? '' : inOut(request),
        ]
          .filter(Boolean)
          .join(' · ')}
      </span>
    </div>
  );
}

/** The same receipt a row opens in API 调用, fetched on demand. */
function CallReceipt({
  admin,
  copyText,
  requestId,
  t,
}: {
  admin: boolean;
  copyText: (value: unknown) => void;
  requestId: string;
  t: TFunction;
}) {
  const query = useUsageLogRequestQuery({ admin, requestId });
  const revealed = useDelayedReveal(query.isPending);
  return (
    <div className='ags-receipt' data-hold={revealed ? undefined : ''}>
      {query.isPending ? (
        <PendingBlock height={180} />
      ) : query.data ? (
        <LogDetailPanel
          copyText={copyText}
          hideSession
          isAdminUser={admin}
          record={query.data as LogRecord}
          t={t}
        />
      ) : (
        <span className='ags-none'>{t(`${SK}.detail.receiptMissing`)}</span>
      )}
    </div>
  );
}
