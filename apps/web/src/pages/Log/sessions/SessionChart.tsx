/* 活动: when a session worked and what each moment cost. One row per thread,
 * taller strokes cost more, red marks are failed calls, a triangle is a
 * Compact, and the stops between stretches of work are folded. With onPick a
 * stretch can be chosen, which narrows the call table to it. */
import { useId, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { type ChartSegment, sessionChart } from './session-chart';
import {
  SK,
  clockText,
  durationText,
  threadLabel,
  wholeText,
} from './session-format';
import type { AgentSessionRequest } from '../../../hooks/usage-logs/useAgentSessions';
import type { TFunction } from 'i18next';

export const segmentLabel = (segment: { from: number; to: number }) =>
  `${clockText(segment.from)} – ${clockText(segment.to)}`;

export function SessionChart({
  onPick,
  picked,
  requests,
  t,
}: {
  onPick?: (segment: ChartSegment | null) => void;
  picked?: ChartSegment | null;
  requests: AgentSessionRequest[];
  t: TFunction;
}) {
  const box = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  const hatch = useId();
  useLayoutEffect(() => {
    const node = box.current;
    if (!node) return undefined;
    const measure = () => setWidth(Math.floor(node.clientWidth));
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(node);
    return () => observer.disconnect();
  }, []);
  const chart = useMemo(
    () =>
      width > 0 && requests.length > 0
        ? sessionChart(requests, width, (seconds) =>
            t(`${SK}.activity.pause`, { time: durationText(seconds, t) }),
          )
        : null,
    [requests, t, width],
  );
  if (!chart) return <div className='ags-chart' ref={box} />;

  const { baselines, bottom, height, labelColumn, laneHeight, lanes, top } =
    chart;
  const chosen = picked
    ? chart.segments.find((segment) => segment.from === picked.from)
    : undefined;
  return (
    <div className='ags-chart' ref={box}>
      <svg
        aria-label={t(`${SK}.activity.chartAria`, {
          calls: requests.length,
          segments: chart.segments.length,
        })}
        height={height}
        role='img'
        viewBox={`0 0 ${width} ${height}`}
        width={width}
      >
        <defs>
          <pattern
            height='6'
            id={hatch}
            patternTransform='rotate(45)'
            patternUnits='userSpaceOnUse'
            width='6'
          >
            <line className='ags-chart__hatch' x1='0' x2='0' y1='0' y2='6' />
          </pattern>
        </defs>
        {chosen ? (
          <rect
            className='ags-chart__picked'
            height={bottom - top + 8}
            rx='4'
            width={chosen.width + 6}
            x={chosen.x - 3}
            y={top - 2}
          />
        ) : null}
        {chart.folds.map((fold) => (
          <rect
            fill={`url(#${hatch})`}
            height={bottom - top}
            key={fold.x}
            width={fold.width}
            x={fold.x}
            y={top}
          />
        ))}
        {chart.stops.map((stop) => (
          <text
            className='ags-chart__stop'
            key={stop.x}
            textAnchor='middle'
            x={stop.x}
            y='11'
          >
            {stop.text}
          </text>
        ))}
        {lanes.map((lane, index) => {
          const base = baselines[index];
          return (
            <g key={lane.thread ?? 'rest'}>
              {lanes.length > 1 ? (
                <>
                  <text
                    className='ags-chart__lane'
                    x='0'
                    y={base - laneHeight / 2 + 1}
                  >
                    {lane.thread === null
                      ? t(`${SK}.activity.otherThreads`, { n: lane.threads })
                      : threadLabel(lane.thread, t)}
                  </text>
                  <text
                    className='ags-chart__calls'
                    x='0'
                    y={base - laneHeight / 2 + 16}
                  >
                    {t(`${SK}.kpi.times`, { value: wholeText(lane.calls) })}
                  </text>
                </>
              ) : null}
              <path
                className='ags-chart__strokes'
                d={chart.strokes[index]}
                data-sub={index > 0 || undefined}
              />
              <line
                className='ags-chart__base'
                x1={labelColumn}
                x2={width}
                y1={base + 0.5}
                y2={base + 0.5}
              />
            </g>
          );
        })}
        <path
          className='ags-chart__fails'
          d={chart.fails
            .map(({ lane, x }) => `M${x - 1.5} ${baselines[lane] + 3}h3`)
            .join('')}
        />
        {chart.compacts.map((x) => (
          <path
            className='ags-chart__compact'
            d={`M${x - 4} ${baselines[0] + 11}l4-6 4 6Z`}
            key={x}
          />
        ))}
        {chart.ticks.map((tick) => (
          <text
            className='ags-chart__tick'
            key={tick.x}
            x={tick.x}
            y={height - 3}
          >
            {tick.text}
          </text>
        ))}
      </svg>
      {onPick && chart.segments.length > 1
        ? chart.segments.map((segment, index) => {
            /* The target reaches halfway into the stops beside it. */
            const before = chart.segments[index - 1];
            const after = chart.segments[index + 1];
            const left = before
              ? (before.x + before.width + segment.x) / 2
              : labelColumn;
            const right = after
              ? (segment.x + segment.width + after.x) / 2
              : width;
            const active = segment.from === picked?.from;
            const label = `${segmentLabel(segment)} · ${t(`${SK}.kpi.times`, {
              value: wholeText(segment.calls),
            })}`;
            return (
              <button
                aria-label={label}
                aria-pressed={active}
                className='ags-chart__segment'
                data-owns-chrome
                key={segment.from}
                onClick={() => onPick(active ? null : segment)}
                style={{ height: bottom + 4, left, width: right - left }}
                title={label}
                type='button'
              />
            );
          })
        : null}
    </div>
  );
}
