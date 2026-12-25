import { describe, expect, it } from 'vitest';
import {
  durationText,
  sessionNames,
  sessionState,
  sessionWork,
  tokenText,
} from './session-format';
import type { TFunction } from 'i18next';

const t = ((key: string, values: Record<string, unknown> = {}) =>
  `${key.split('.session.')[1]}${Object.keys(values).length ? ` ${Object.values(values).join(' ')}` : ''}`) as unknown as TFunction;

const session = {
  client: '',
  models: [] as { model_name: string }[],
  session_id: 'a1b2c3d4-0000-0000-0000-0000009c41e0',
  source: 'x-session-id',
  token_name: 'laptop',
};
const models = [{ model_name: 'model-a' }, { model_name: 'model-b' }];

describe('sessionNames', () => {
  it('puts the first message first and keeps the rest under it', () => {
    expect(
      sessionNames(
        {
          ...session,
          client: 'claude-code',
          models,
          subagent_count: 2,
          title: 'Fix the export',
        },
        t,
        true,
      ),
    ).toEqual({
      agent: 'claude-code',
      facts: ['Claude Code', 'model-a +1', 'laptop', '9c41e0', 'Subagent 2'],
      title: 'Fix the export',
    });
  });

  it('falls back to the agent, the model, the library, then the id', () => {
    const name = (over: object, withKey = true) =>
      sessionNames({ ...session, ...over }, t, withKey);
    expect(name({ client: 'codex', models })).toMatchObject({
      agent: 'codex',
      title: 'Codex',
    });
    expect(name({ client: 'python-httpx', models })).toEqual({
      agent: '',
      facts: ['laptop', 'Python httpx', '9c41e0'],
      title: 'model-a +1',
    });
    expect(name({ client: 'python-httpx' })).toEqual({
      agent: '',
      facts: ['laptop', '9c41e0'],
      title: 'Python httpx',
    });
    expect(name({}, false)).toEqual({
      agent: '',
      facts: [],
      title: 'list.untitled 9c41e0',
    });
  });
});

describe('sessionWork', () => {
  it('adds up the stretches and measures the span from the first start', () => {
    expect(
      sessionWork({
        last_at: 5_000,
        segments: [
          { end: 1_600, start: 1_000 },
          { end: 5_000, start: 3_800 },
        ],
        started_at: 1_010,
      }),
    ).toMatchObject({
      count: 2,
      parts: [600, 1_200],
      span: 4_000,
      width: 50,
      work: 1_800,
    });
  });

  it('knows only the span when no call can be read', () => {
    expect(
      sessionWork({ last_at: 90_000, segments: [], started_at: 0 }),
    ).toMatchObject({ count: 0, span: 90_000, work: null });
  });

  it('gathers many stretches into six parts without losing any', () => {
    const segments = Array.from({ length: 67 }, (_, i) => ({
      end: i * 1_000 + 60,
      start: i * 1_000,
    }));
    const { parts, work } = sessionWork({
      last_at: 66_060,
      segments,
      started_at: 0,
    });
    expect(parts).toHaveLength(6);
    expect(parts.reduce((a, b) => a + b, 0)).toBe(work);
  });
});

describe('sessionState', () => {
  const state = (error_count: number, last_error_at: number) =>
    sessionState({
      error_count,
      last_at: 100,
      last_error_at,
      request_count: 3,
    });
  it('separates a last failure from an earlier one and from all of them', () => {
    expect(state(0, 0)).toBe('ok');
    expect(state(1, 50)).toBe('some');
    expect(state(1, 100)).toBe('last');
    expect(state(3, 100)).toBe('all');
  });
});

it('writes durations with at most two units', () => {
  expect(durationText(0, t)).toBe('duration.lt1s');
  expect(durationText(24, t)).toBe('duration.s 24');
  expect(durationText(720, t)).toBe('duration.m 12');
  expect(durationText(5_460, t)).toBe('duration.hm 1 31');
  expect(durationText(7_200, t)).toBe('duration.h 2');
  expect(durationText(1_696_631, t)).toBe('duration.dh 19 15');
});

it('shortens token counts', () => {
  expect(
    [879, 71_000, 72_400, 9_400_000, 242_800_000].map((n) => tokenText(n)),
  ).toEqual(['879', '71K', '72.4K', '9.4M', '243M']);
});
