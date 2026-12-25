/* The layout of a session's activity chart. Work is drawn to one scale; the
 * stops between stretches of work are folded to a fixed width, so a session
 * left open for weeks still shows what it did. Pure geometry in CSS pixels:
 * SessionChart.tsx draws it. */
import type { AgentSessionRequest } from '../../../hooks/usage-logs/useAgentSessions';

/** A stop longer than this splits the work, as on the server
 *  (agentSessionSegmentGap). */
const IDLE_GAP_SECONDS = 120;
/** Rows of threads drawn on their own; the rest share the last row. */
const MAX_LANES = 6;
const BIN = 3;
const NARROW = 600;

type Call = Pick<
  AgentSessionRequest,
  | 'amount_microusd'
  | 'created_at'
  | 'duration_seconds'
  | 'failed'
  | 'kind'
  | 'thread_id'
>;

export type ChartSegment = { calls: number; from: number; to: number };
type ChartLane = {
  calls: number;
  /** null for the row that gathers the remaining threads. */
  thread: string | null;
  threads: number;
};
type Label = { text: string; x: number };

type ChartLayout = {
  baselines: number[];
  /** Compact marks, by x, under the first row. */
  compacts: number[];
  fails: { lane: number; x: number }[];
  folds: { width: number; x: number }[];
  height: number;
  labelColumn: number;
  laneHeight: number;
  lanes: ChartLane[];
  /** One path of vertical strokes per lane. */
  strokes: string[];
  segments: (ChartSegment & { width: number; x: number })[];
  stops: Label[];
  ticks: Label[];
  top: number;
  bottom: number;
};

/* Log timestamps mark completion; durations are whole seconds. */
const interval = (call: Call) => ({
  from: call.created_at - Math.max(0, call.duration_seconds),
  to: call.created_at,
});

export function segmentsOf(calls: Call[]): ChartSegment[] {
  const out: ChartSegment[] = [];
  for (const call of [...calls].sort((a, b) => a.created_at - b.created_at)) {
    const { from, to } = interval(call);
    const last = out[out.length - 1];
    if (last && from - last.to <= IDLE_GAP_SECONDS) {
      last.calls += 1;
      last.from = Math.min(last.from, from);
      last.to = Math.max(last.to, to);
    } else {
      out.push({ calls: 1, from, to });
    }
  }
  return out;
}

function lanesOf(calls: Call[]) {
  const counts = new Map<string, number>();
  for (const call of calls)
    counts.set(call.thread_id, (counts.get(call.thread_id) ?? 0) + 1);
  const subs = [...counts.keys()].filter(Boolean);
  const own =
    subs.length < MAX_LANES
      ? subs
      : [...subs]
          .sort((a, b) => counts.get(b)! - counts.get(a)!)
          .slice(0, MAX_LANES - 2);
  const shown = new Set(own);
  const lanes: ChartLane[] = [
    { calls: counts.get('') ?? 0, thread: '', threads: 1 },
    ...subs
      .filter((id) => shown.has(id))
      .map((id) => ({ calls: counts.get(id) ?? 0, thread: id, threads: 1 })),
  ];
  const rest = subs.filter((id) => !shown.has(id));
  if (rest.length)
    lanes.push({
      calls: rest.reduce((sum, id) => sum + (counts.get(id) ?? 0), 0),
      thread: null,
      threads: rest.length,
    });
  const index = new Map(lanes.map((lane, i) => [lane.thread, i]));
  return {
    laneOf: (call: Call) => index.get(call.thread_id) ?? index.get(null) ?? 0,
    lanes,
  };
}

/** Wide enough for the text at the chart's 11px: a CJK glyph is square. */
const textWidth = (text: string) =>
  [...text].reduce((sum, ch) => sum + (ch.charCodeAt(0) > 255 ? 12 : 6.7), 0);

const pad = (n: number) => String(n).padStart(2, '0');

function clock(unix: number, dated: boolean) {
  const date = new Date(unix * 1000);
  const time = `${pad(date.getHours())}:${pad(date.getMinutes())}`;
  return dated
    ? `${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${time}`
    : time;
}

const TICK_STEPS = [300, 600, 1_200, 1_800, 3_600, 7_200];

export function sessionChart(
  calls: Call[],
  width: number,
  stopText: (seconds: number) => string,
): ChartLayout {
  const wide = width > NARROW;
  const segments = segmentsOf(calls);
  const { laneOf, lanes } = lanesOf(calls);
  const single = lanes.length === 1;
  const labelColumn = single ? 0 : wide ? 128 : 84;
  const laneHeight = single ? 76 : 44;

  const gaps = segments
    .slice(1)
    .map((segment, i) => segment.from - segments[i].to);
  const longest = gaps
    .map((_, i) => i)
    .sort((a, b) => gaps[b] - gaps[a] || a - b);
  /* Many stops cannot all be drawn wide: the longest ones are hatched, the
     others are a sliver. */
  const folded = new Set(longest.slice(0, wide ? 8 : 3));
  const sliver = Math.min(5, (width - labelColumn) / (3 * segments.length));
  const gapWidth = gaps.map((_, i) =>
    folded.has(i) ? (wide ? 34 : 22) : sliver,
  );
  const minimum = Math.min(4, sliver);
  const lengths = segments.map((s) => Math.max(s.to - s.from, 1));
  const room =
    width -
    labelColumn -
    4 -
    gapWidth.reduce((sum, w) => sum + w, 0) -
    minimum * segments.length;
  const scale =
    Math.max(0, room) / lengths.reduce((sum, length) => sum + length, 0);
  let cursor = labelColumn + 2;
  const placed = segments.map((segment, i) => {
    const w = minimum + lengths[i] * scale;
    const x = cursor;
    cursor += w + (gapWidth[i] ?? 0);
    return { ...segment, width: w, x };
  });
  const xAt = (unix: number, i: number) =>
    placed[i].x + ((unix - placed[i].from) / lengths[i]) * placed[i].width;

  const top = gaps.length ? 18 : 4;
  const baselines = lanes.map(
    (_, lane) => top + laneHeight * (lane + 1) + 12 * lane,
  );
  const bottom = baselines[baselines.length - 1];

  const bins = lanes.map(() => new Map<number, number>());
  const failBins = new Map<string, { lane: number; x: number }>();
  const compactBins = new Set<number>();
  for (const call of calls) {
    const i = Math.max(
      0,
      placed.findIndex(
        (s) => call.created_at >= s.from && call.created_at <= s.to,
      ),
    );
    const x = Math.round(xAt(call.created_at, i) / BIN) * BIN;
    const lane = laneOf(call);
    if (call.failed) failBins.set(`${lane}:${x}`, { lane, x });
    else
      bins[lane].set(
        x,
        (bins[lane].get(x) ?? 0) + Math.max(0, call.amount_microusd),
      );
    if (call.kind === 'compact') compactBins.add(x);
  }
  const peak = Math.max(1, ...bins.flatMap((lane) => [...lane.values()]));
  const strokes = bins.map((lane, i) =>
    [...lane]
      .sort(([a], [b]) => a - b)
      .map(([x, amount]) => {
        const h = Math.max(3, (amount / peak) * (laneHeight - 4));
        return `M${x} ${baselines[i]}V${(baselines[i] - h).toFixed(1)}`;
      })
      .join(''),
  );

  /* The longest stop is named first; one that would touch it goes unnamed. */
  const stops: (Label & { half: number })[] = [];
  for (const i of longest) {
    if (!folded.has(i)) continue;
    const text = stopText(gaps[i]);
    const half = textWidth(text) / 2;
    const middle = placed[i].x + placed[i].width + gapWidth[i] / 2;
    const x = Math.min(Math.max(middle, labelColumn + half), width - half);
    if (stops.every((s) => Math.abs(x - s.x) > half + s.half + 10))
      stops.push({ half, text, x });
  }

  const first = segments[0].from;
  const end = segments[segments.length - 1].to;
  const dated =
    new Date(first * 1000).toDateString() !==
    new Date(end * 1000).toDateString();
  type Tick = { at: 'end' | 'middle' | 'start'; i: number; unix: number };
  const candidates: Tick[] = [
    { at: 'start', i: 0, unix: first },
    { at: 'end', i: segments.length - 1, unix: end },
    ...[...folded]
      .sort((a, b) => a - b)
      .map(
        (i): Tick => ({
          at: 'start',
          i: i + 1,
          unix: segments[i + 1].from,
        }),
      ),
  ];
  const offset = -new Date(first * 1000).getTimezoneOffset() * 60;
  for (const i of placed
    .map((_, index) => index)
    .sort((a, b) => placed[b].width - placed[a].width)) {
    const { from, to } = segments[i];
    const fits = Math.max(1, placed[i].width / 150);
    const step =
      TICK_STEPS.find((s) => (to - from) / s <= fits) ??
      TICK_STEPS[TICK_STEPS.length - 1] *
        Math.ceil((to - from) / (TICK_STEPS[TICK_STEPS.length - 1] * fits));
    for (
      let unix = (Math.floor((from + offset) / step) + 1) * step - offset;
      unix < to;
      unix += step
    )
      candidates.push({ at: 'middle', i, unix });
  }
  const taken: { from: number; to: number }[] = [];
  const ticks: Label[] = [];
  for (const { at, i, unix } of candidates) {
    const text = clock(unix, dated);
    const w = textWidth(text) + 2;
    const x = xAt(unix, i);
    const left = Math.max(
      labelColumn,
      Math.min(
        width - w,
        at === 'start' ? x : at === 'end' ? x - w : x - w / 2,
      ),
    );
    if (taken.some((t) => left < t.to + 14 && left + w > t.from - 14)) continue;
    taken.push({ from: left, to: left + w });
    ticks.push({ text, x: left });
  }

  const compacts = [...compactBins].sort((a, b) => a - b);
  return {
    baselines,
    bottom,
    compacts,
    fails: [...failBins.values()],
    folds: [...folded]
      .sort((a, b) => a - b)
      .map((i) => ({
        width: gapWidth[i] - 6,
        x: placed[i].x + placed[i].width + 3,
      })),
    height: bottom + 20 + (compacts.length ? 12 : 0),
    labelColumn,
    laneHeight,
    lanes,
    segments: placed,
    stops: stops.map(({ text, x }) => ({ text, x })),
    strokes,
    ticks,
    top,
  };
}
