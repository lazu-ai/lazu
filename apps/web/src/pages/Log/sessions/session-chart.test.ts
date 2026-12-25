import { describe, expect, it } from 'vitest';
import { segmentsOf, sessionChart } from './session-chart';

const call = (created_at: number, over: object = {}) => ({
  amount_microusd: 1_000,
  created_at,
  duration_seconds: 5,
  failed: false,
  kind: 'main',
  thread_id: '',
  ...over,
});
const T0 = 1_798_000_000;
const stop = (seconds: number) => `stop ${seconds}`;

describe('segmentsOf', () => {
  it('splits where nothing ran for more than two minutes', () => {
    expect(
      segmentsOf([
        call(T0 + 1_000),
        call(T0),
        call(T0 + 125),
        call(T0 + 1_120, { duration_seconds: 5 }),
      ]),
    ).toEqual([
      { calls: 2, from: T0 - 5, to: T0 + 125 },
      { calls: 2, from: T0 + 995, to: T0 + 1_120 },
    ]);
  });

  it('counts a long call as work, not as a stop', () => {
    expect(
      segmentsOf([call(T0), call(T0 + 900, { duration_seconds: 880 })]),
    ).toHaveLength(1);
  });
});

describe('sessionChart', () => {
  const weeks = Array.from({ length: 60 }, (_, day) =>
    [0, 40, 80].map((s) => call(T0 + day * 30_000 + s)),
  ).flat();

  it.each([300, 960])('keeps a long session inside %i pixels', (width) => {
    const chart = sessionChart(weeks, width, stop);
    expect(chart.segments).toHaveLength(60);
    for (const part of chart.segments) {
      expect(part.x).toBeGreaterThanOrEqual(0);
      expect(part.x + part.width).toBeLessThanOrEqual(width + 0.5);
    }
    chart.segments.slice(1).forEach((part, index) => {
      const before = chart.segments[index];
      expect(part.x).toBeGreaterThanOrEqual(before.x + before.width);
    });
  });

  it('draws each thread on its own row and gathers those past the sixth', () => {
    const calls = [
      call(T0),
      ...Array.from({ length: 9 }, (_, i) =>
        call(T0 + i + 1, { kind: 'subagent', thread_id: `thread-${i}` }),
      ),
    ];
    const { lanes } = sessionChart(calls, 960, stop);
    expect(lanes).toHaveLength(6);
    expect(lanes[0]).toMatchObject({ calls: 1, thread: '' });
    expect(lanes[5].thread).toBeNull();
    expect(lanes.reduce((sum, lane) => sum + lane.calls, 0)).toBe(10);
  });

  it('marks failures apart from the spending', () => {
    const chart = sessionChart(
      [call(T0), call(T0 + 60, { amount_microusd: 0, failed: true })],
      960,
      stop,
    );
    expect(chart.fails).toHaveLength(1);
  });

  it('draws one call without dividing by zero', () => {
    const chart = sessionChart(
      [call(T0, { amount_microusd: 0, duration_seconds: 0 })],
      960,
      stop,
    );
    expect(JSON.stringify(chart)).not.toMatch(/null|NaN/);
  });
});
