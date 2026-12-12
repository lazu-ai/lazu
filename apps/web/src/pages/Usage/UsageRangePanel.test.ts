import { describe, expect, it } from 'vitest';
import { parseRangeInput } from './UsageRangePanel';

const now = new Date(2026, 11, 11, 18, 40);
const at = (...parts: [number, number, number, number, number, number?]) =>
  Math.floor(new Date(...parts).getTime() / 1000);

describe('parseRangeInput', () => {
  it('reads a date alone as the start or end of that day', () => {
    expect(parseRangeInput('12-05', 'start', now)).toBe(at(2026, 11, 5, 0, 0));
    expect(parseRangeInput('12-05', 'end', now)).toBe(
      at(2026, 11, 5, 23, 59, 59),
    );
  });
  it('reads a time, slashes and a full year', () => {
    expect(parseRangeInput('12-05 9:30', 'start', now)).toBe(
      at(2026, 11, 5, 9, 30),
    );
    expect(parseRangeInput('12/05', 'start', now)).toBe(at(2026, 11, 5, 0, 0));
    expect(parseRangeInput('2026-12-05 09:30', 'end', now)).toBe(
      at(2026, 11, 5, 9, 30),
    );
  });
  it('reads 现在 as now', () => {
    expect(parseRangeInput('现在', 'end', now)).toBe(
      Math.floor(now.getTime() / 1000),
    );
  });
  it('refuses what it cannot read', () => {
    for (const bad of [
      '12-32',
      '13-01',
      '02-30',
      '12-05 25:00',
      'yesterday',
      '',
    ])
      expect(parseRangeInput(bad, 'start', now)).toBeNull();
  });
});
