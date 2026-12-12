import { describe, expect, it } from 'vitest';
import { logMatchScore, logMatchSegments } from './log-match';
import fixture from '../../../../../internal/model/testdata/log_match_cases.json';

describe('logMatchScore', () => {
  it('ranks like the server', () => {
    for (const c of fixture.cases) {
      expect([
        c.query,
        c.candidate,
        logMatchScore(c.query, c.candidate),
      ]).toEqual([c.query, c.candidate, c.score]);
    }
  });
});

describe('logMatchSegments', () => {
  const bold = (q: string, c: string) =>
    logMatchSegments(q, c)
      .filter((s) => s.hit)
      .map((s) => s.text)
      .join('|');
  it('marks a substring', () => {
    expect(bold('son', 'claude-sonnet-5-5')).toBe('son');
  });
  it('marks initials', () => {
    expect(bold('cs', 'claude-sonnet-5-5')).toBe('c|s');
  });
});
