/* 活动: how a session's work unfolded. One row per thread — the main thread,
 * then each subagent — with a bar per call (taller costs more), the stops
 * over two minutes hatched across every row, Compact marked under the main
 * thread, and what each thread spent on the right. On the session's own page
 * the work segments and stops follow as cards that filter the call table. */
import { useMemo } from 'react';
import { requestInterval } from './request-intervals';
import {
  SK,
  cacheRatio,
  clockSecondsText,
  clockText,
  officialSaving,
  pct,
  shortThreadId,
} from './session-format';
import {
  formatCount,
  formatMicroUsd,
} from '../../../components/ui/metric-format';
import { PendingValue } from '../../../components/ui/pending';
import type {
  AgentSessionDetail,
  AgentSessionRequest,
} from '../../../hooks/usage-logs/useAgentSessions';
import type { TFunction } from 'i18next';

/** A stop longer than this splits the work into segments. */
const IDLE_GAP_SECONDS = 120;
const AXIS_TICKS = 7;

export type ActivityCall = { key: string; request: AgentSessionRequest };

export type CallRange = { from: number; label: string; to: number };

type Props = {
  calls: ActivityCall[];
  detail: AgentSessionDetail;
  onPickCall: (key: string) => void;
  onPickRange?: (range: CallRange) => void;
  /** The segment cards under the chart (the session's own page). */
  segments?: boolean;
  t: TFunction;
};

type Segment = { calls: ActivityCall[]; end: number; start: number };

function segmentsOf(calls: ActivityCall[]): Segment[] {
  const out: Segment[] = [];
  for (const call of [...calls].sort(
    (a, b) => requestInterval(a.request).from - requestInterval(b.request).from,
  )) {
    const { from, to: at } = requestInterval(call.request);
    const last = out[out.length - 1];
    if (last && from - last.end <= IDLE_GAP_SECONDS) {
      last.calls.push(call);
      last.end = Math.max(last.end, at);
    } else {
      out.push({ calls: [call], end: at, start: from });
    }
  }
  return out;
}

const minutes = (seconds: number, t: TFunction) =>
  t(`${SK}.activity.minutes`, {
    defaultValue: '{{n}} 分钟',
    n: Math.max(1, Math.round(seconds / 60)),
  });

const callTitle = (request: AgentSessionRequest, t: TFunction) =>
  [
    clockSecondsText(request.created_at),
    request.thread_id ? shortThreadId(request.thread_id) : 'main',
    request.model_name,
    request.failed
      ? t(`${SK}.status.failed`, { defaultValue: '失败' })
      : `${formatCount(request.prompt_tokens)} → ${formatCount(request.completion_tokens)}`,
    formatMicroUsd(request.amount_microusd),
  ]
    .filter(Boolean)
    .join(' · ');

export default function SessionActivity({
  calls,
  detail,
  onPickCall,
  onPickRange,
  segments: withSegments = false,
  t,
}: Props) {
  const view = useMemo(() => {
    const segments = segmentsOf(calls);
    const start = segments[0]?.start ?? detail.session.started_at;
    const end = Math.max(
      segments[segments.length - 1]?.end ?? detail.session.last_at,
      start + 1,
    );
    const span = end - start;
    const toX = (at: number) => ((at - start) / span) * 100;
    const total = calls.reduce(
      (sum, call) => sum + call.request.amount_microusd,
      0,
    );
    const peak = Math.max(1, ...calls.map((c) => c.request.amount_microusd));
    /* The main thread first, then the subagents in the order they started. */
    const order = new Map<string, ActivityCall[]>([['', []]]);
    for (const call of [...calls].sort(
      (a, b) => a.request.created_at - b.request.created_at,
    )) {
      const id = call.request.thread_id || '';
      if (!order.has(id)) order.set(id, []);
      order.get(id)?.push(call);
    }
    const lanes = [...order.entries()]
      .filter(([id, laneCalls]) => id === '' || laneCalls.length > 0)
      .map(([id, laneCalls]) => {
        const cost = laneCalls.reduce(
          (sum, call) => sum + call.request.amount_microusd,
          0,
        );
        return {
          calls: laneCalls,
          cost,
          id,
          share: total > 0 ? Math.round((cost / total) * 100) : 0,
        };
      });
    const pauses = segments.slice(1).map((segment, index) => ({
      from: segments[index].end,
      to: segment.start,
    }));
    const fmt = span < 600 ? clockSecondsText : clockText;
    /* Without stops, even ticks; with them, each segment's edges and middle,
       so the stop's own label sits alone between its two edges. */
    const ticks =
      pauses.length === 0
        ? Array.from(
            { length: AXIS_TICKS },
            (_, i) => start + (span * i) / (AXIS_TICKS - 1),
          )
        : segments.flatMap((segment) =>
            (segment.end - segment.start) / span > 0.12
              ? [segment.start, (segment.start + segment.end) / 2, segment.end]
              : [segment.start, segment.end],
          );
    return { end, fmt, lanes, pauses, peak, segments, start, ticks, toX };
  }, [calls, detail.session.last_at, detail.session.started_at]);

  if (calls.length === 0 || !detail.requests_complete) return null;
  const { fmt, lanes, pauses, peak, segments, ticks, toX } = view;
  const laneName = (id: string) =>
    id
      ? t(`${SK}.activity.subagent`, {
          defaultValue: 'Subagent · {{name}}',
          name: shortThreadId(id),
        })
      : t(`${SK}.activity.main`, { defaultValue: '主线程' });

  /* Segments and the stops between them, in time order, for the cards. */
  const cards = segments.flatMap((segment, index) => {
    const cost = segment.calls.reduce(
      (sum, call) => sum + call.request.amount_microusd,
      0,
    );
    const compacts = segment.calls.filter(
      (call) => call.request.kind === 'compact',
    ).length;
    const label = t(`${SK}.activity.segment`, {
      defaultValue: '第 {{n}} 段 · {{from}} – {{to}}',
      from: fmt(segment.start),
      n: index + 1,
      to: fmt(segment.end),
    });
    const work = {
      key: `seg-${index}`,
      label,
      range: { from: segment.start, label, to: segment.end },
      sub: [
        minutes(segment.end - segment.start, t),
        t(`${SK}.activity.calls`, {
          count: segment.calls.length,
          defaultValue: '{{count}} 次',
        }),
        formatMicroUsd(cost),
        compacts
          ? t(`${SK}.activity.compacts`, {
              count: compacts,
              defaultValue: 'Compact {{count}} 次',
            })
          : '',
      ]
        .filter(Boolean)
        .join(' · '),
    };
    const pause = pauses[index];
    return pause
      ? [
          work,
          {
            key: `pause-${index}`,
            label: t(`${SK}.activity.pause`, {
              defaultValue: '停 {{time}}',
              time: minutes(pause.to - pause.from, t),
            }),
            range: null,
            sub: t(`${SK}.activity.pauseSpan`, {
              defaultValue: '{{from}} – {{to}}，没有调用',
              from: fmt(pause.from),
              to: fmt(pause.to),
            }),
          },
        ]
      : [work];
  });

  return (
    <section className='ses-panel sa'>
      <div className='sa-head'>
        <h3 className='sa-title'>
          {t(`${SK}.activity.title`, { defaultValue: '活动' })}
        </h3>
        <span className='sa-legend' aria-hidden='true'>
          <span>
            <i data-tone='main' />
            {t(`${SK}.activity.legendMain`, { defaultValue: '主线程调用' })}
          </span>
          <span>
            <i data-tone='sub' />
            {t(`${SK}.activity.legendSub`, { defaultValue: 'Subagent 调用' })}
          </span>
          <span>
            <i data-tone='failed' />
            {t(`${SK}.activity.legendFailed`, { defaultValue: '失败' })}
          </span>
          <span>
            <b>▲</b>
            Compact
          </span>
          <span>
            <i data-tone='pause' />
            {t(`${SK}.activity.legendPause`, { defaultValue: '停顿' })}
          </span>
        </span>
      </div>
      <div className='sa-grid'>
        {lanes.map((lane) => (
          <div className='sa-lane' key={lane.id || 'main'}>
            <span className='sa-lane__name'>
              <b>{laneName(lane.id)}</b>
              <span>
                {t(`${SK}.activity.calls`, {
                  count: lane.calls.length,
                  defaultValue: '{{count}} 次',
                })}
              </span>
            </span>
            <span className='sa-track'>
              {pauses.map((pause) => (
                <i
                  className='sa-pause'
                  key={pause.from}
                  style={{
                    left: `${toX(pause.from)}%`,
                    width: `${toX(pause.to) - toX(pause.from)}%`,
                  }}
                />
              ))}
              {lane.calls.map((call) => (
                <button
                  aria-label={callTitle(call.request, t)}
                  className='sa-bar'
                  data-owns-chrome
                  data-tone={
                    call.request.failed ? 'failed' : lane.id ? 'sub' : 'main'
                  }
                  key={call.key}
                  onClick={() => onPickCall(call.key)}
                  style={{
                    height: `max(4px, ${(call.request.amount_microusd / peak) * 92}%)`,
                    left: `${toX(call.request.created_at)}%`,
                  }}
                  title={callTitle(call.request, t)}
                  type='button'
                />
              ))}
              {lane.id
                ? null
                : lane.calls
                    .filter((call) => call.request.kind === 'compact')
                    .map((call) => (
                      <b
                        aria-hidden='true'
                        className='sa-compact'
                        key={`c-${call.key}`}
                        style={{ left: `${toX(call.request.created_at)}%` }}
                      >
                        ▲
                      </b>
                    ))}
            </span>
            <span className='sa-lane__cost'>
              <b>{formatMicroUsd(lane.cost)}</b>
              <span>{lane.share}%</span>
            </span>
          </div>
        ))}
        <div className='sa-axis' aria-hidden='true'>
          <span />
          <span className='sa-axis__ticks'>
            {ticks.map((tick, index) => (
              <span
                data-edge={
                  index === 0
                    ? 'start'
                    : index === ticks.length - 1
                      ? 'end'
                      : undefined
                }
                key={tick}
                style={{ left: `${toX(tick)}%` }}
              >
                {fmt(tick)}
              </span>
            ))}
            {pauses.map((pause) => (
              <span
                className='sa-axis__pause'
                key={pause.from}
                style={{ left: `${(toX(pause.from) + toX(pause.to)) / 2}%` }}
              >
                {t(`${SK}.activity.pause`, {
                  defaultValue: '停 {{time}}',
                  time: minutes(pause.to - pause.from, t),
                })}
              </span>
            ))}
          </span>
          <span />
        </div>
      </div>
      {withSegments && cards.length > 1 ? (
        <div className='sa-cards'>
          {cards.map((card) =>
            card.range && onPickRange ? (
              <button
                className='sa-card'
                data-owns-chrome
                key={card.key}
                onClick={() => card.range && onPickRange(card.range)}
                type='button'
              >
                <b>{card.label}</b>
                <span>{card.sub}</span>
              </button>
            ) : (
              <div className='sa-card' key={card.key}>
                <b>{card.label}</b>
                <span>{card.sub}</span>
              </div>
            ),
          )}
        </div>
      ) : null}
    </section>
  );
}

/** 花费 · 用量 · 结果 · Subagent: the four figures over a session, on its
 *  own page and in the list's open row. */
export function SessionKpis({
  detail,
  t,
}: {
  detail?: AgentSessionDetail;
  t: TFunction;
}) {
  const session = detail?.session;
  const saving = session ? officialSaving(session) : null;
  const hit = session
    ? cacheRatio(session.cached_tokens, session.prompt_tokens)
    : null;
  const subagentAmount = (detail?.threads ?? [])
    .filter((thread) => thread.thread_id)
    .reduce((sum, thread) => sum + thread.amount_microusd, 0);
  const subagentShare =
    session && session.amount_microusd > 0
      ? subagentAmount / session.amount_microusd
      : null;
  const value = (chars: number, render: () => string) =>
    session ? render() : <PendingValue chars={chars} />;
  return (
    <div className='sv-summary'>
      <div className='sv-kpi'>
        <span className='sv-kpi__label'>
          {t(`${SK}.kpi.spend`, { defaultValue: '花费' })}
        </span>
        <strong className='sv-kpi__value'>
          {value(6, () => formatMicroUsd(session?.amount_microusd))}
        </strong>
        <span className='sv-kpi__note'>
          {saving
            ? t(`${SK}.detail.officialSaved`, {
                defaultValue: '官方价 {{official}} · 省 {{pct}}%',
                official: formatMicroUsd(saving.official),
                pct: saving.pct,
              })
            : null}
        </span>
      </div>
      <div className='sv-kpi'>
        <span className='sv-kpi__label'>
          {t(`${SK}.list.col.usage`, { defaultValue: '用量' })}
        </span>
        <strong className='sv-kpi__value'>
          {value(5, () =>
            formatCount(
              (session?.prompt_tokens ?? 0) + (session?.completion_tokens ?? 0),
            ),
          )}
        </strong>
        <span className='sv-kpi__note'>
          {value(14, () =>
            t(`${SK}.list.callsCache`, {
              defaultValue: '{{n}} 次调用 · 缓存 {{pct}}',
              n: formatCount(session?.request_count),
              pct: pct(hit),
            }),
          )}
        </span>
      </div>
      <div className='sv-kpi'>
        <span className='sv-kpi__label'>
          {t(`${SK}.detail.result`, { defaultValue: '结果' })}
        </span>
        <strong className='sv-kpi__value'>
          {value(8, () =>
            t(`${SK}.detail.resultOk`, {
              defaultValue: '{{ok}} 次成功',
              ok: formatCount(
                (session?.request_count ?? 0) - (session?.error_count ?? 0),
              ),
            }),
          )}
        </strong>
        <span className='sv-kpi__note'>
          {value(8, () =>
            session?.error_count
              ? t(`${SK}.detail.resultFailed`, {
                  count: session.error_count,
                  defaultValue: '失败 {{count}} 次',
                })
              : t(`${SK}.detail.resultNoFail`, { defaultValue: '没有失败' }),
          )}
        </span>
      </div>
      <div className='sv-kpi'>
        <span className='sv-kpi__label'>
          {t(`${SK}.detail.subagents`, { defaultValue: 'Subagent' })}
        </span>
        <strong className='sv-kpi__value'>
          {value(3, () =>
            t(`${SK}.detail.subagentCount`, {
              defaultValue: '{{n}} 个',
              n: session?.subagent_count ?? 0,
            }),
          )}
        </strong>
        <span className='sv-kpi__note'>
          {value(10, () =>
            subagentShare && subagentShare > 0
              ? t(`${SK}.detail.subagentShare`, {
                  defaultValue: '花掉会话的 {{pct}}',
                  pct: pct(subagentShare),
                })
              : /* A count without priced threads says nothing more. */
                session?.subagent_count
                ? ''
                : t(`${SK}.detail.noSubagent`, {
                    defaultValue: '没有用到子代理',
                  }),
          )}
        </span>
      </div>
    </div>
  );
}
