import { describe, expect, it } from 'vitest';
import {
  activeMonths,
  parseLedger,
  splitMonths,
  statementRows,
  summarizeRows,
  statementTime,
} from './walletStatement';

const M = 1_000_000;
const utcDay = (unix: number) =>
  new Date(unix * 1000).toISOString().slice(0, 10);
const utcTime = (unix: number) =>
  new Date(unix * 1000).toISOString().slice(11, 16);
const at = (iso: string) => Date.parse(`${iso}Z`) / 1000;

/* Opening $100. 12-01: $10 used. 12-02: $5 used, a $50 top-up at 10:26,
   $3 used, a $2 bonus at 14:00, $1 used. 12-03: nothing. */
const raw = {
  closing_balance_microusd: 133 * M,
  events: [
    {
      balance_after_microusd: 135 * M,
      created_at: at('2026-12-02T10:26:00'),
      delta_microusd: 50 * M,
      id: 'wallet:7',
      invoice_number: 'INV-0007',
      kind: 'topup',
      payment_method: 'card',
      top_up_id: 'tu_7',
    },
    {
      balance_after_microusd: 134 * M,
      created_at: at('2026-12-02T14:00:00'),
      delta_microusd: 2 * M,
      id: 'wallet:8',
      kind: 'bonus',
      source: 'topup',
    },
    { id: 'wallet:9', kind: 'spend' },
  ],
  items: [
    {
      closing_balance_microusd: 90 * M,
      date: '2026-12-01',
      usage_microusd: 10 * M,
    },
    {
      closing_balance_microusd: 133 * M,
      date: '2026-12-02',
      usage_microusd: 9 * M,
    },
    { date: 'not-a-day' },
  ],
  opening_balance_microusd: 100 * M,
  other_count: 1,
  other_microusd: 2 * M,
  topup_count: 1,
  topup_microusd: 50 * M,
  usage_days: 2,
  usage_microusd: 19 * M,
};

describe('wallet statement', () => {
  it('parses the ledger, dropping unknown kinds and malformed days', () => {
    const ledger = parseLedger(raw);
    expect(ledger.opening).toBe(100);
    expect(ledger.closing).toBe(133);
    expect(ledger.days.map((day) => day.date)).toEqual([
      '2026-12-01',
      '2026-12-02',
    ]);
    expect(ledger.movements.map((move) => move.id)).toEqual([
      'wallet:7',
      'wallet:8',
    ]);
    expect(ledger.movements[0]).toMatchObject({
      after: 135,
      invoice: 'INV-0007',
      method: 'card',
      topUpId: 'tu_7',
    });
  });

  it('splits a day of usage around its movements so the balance chains', () => {
    const rows = statementRows(parseLedger(raw), utcDay, utcTime);
    expect(
      rows.map((row) => [row.day, row.kind, row.part, row.delta, row.balance]),
    ).toEqual([
      ['2026-12-01', 'spend', 'day', -10, 90],
      ['2026-12-02', 'spend', 'before', -5, 85],
      ['2026-12-02', 'topup', 'day', 50, 135],
      ['2026-12-02', 'spend', 'between', -3, 132],
      ['2026-12-02', 'bonus', 'day', 2, 134],
      ['2026-12-02', 'spend', 'after', -1, 133],
    ]);
    for (let index = 1; index < rows.length; index += 1)
      expect(rows[index].before).toBeCloseTo(rows[index - 1].balance, 9);
    expect(rows.map((row) => statementTime(row, null))).toEqual([
      '2026-12-01 00:00–24:00',
      '2026-12-02 00:00–10:26',
      '2026-12-02 10:26',
      '2026-12-02 10:26–14:00',
      '2026-12-02 14:00',
      '2026-12-02 14:00–24:00',
    ]);
    const live = { day: '2026-12-02', time: '15:30' };
    expect(statementTime(rows[5], live)).toBe('2026-12-02 14:00–15:30');
    expect(statementTime(rows[0], live)).toBe('2026-12-01 00:00–24:00');
    expect(statementTime(rows[3], live)).toBe('2026-12-02 10:26–14:00');
  });

  it('keeps the true interval when two entries have no spend between them', () => {
    const ledger = parseLedger(raw);
    ledger.movements[1].after = 137;
    const rows = statementRows(ledger, utcDay, utcTime);
    expect(rows.filter((r) => r.part === 'between')).toHaveLength(0);
    expect(statementTime(rows[rows.length - 1], null)).toBe(
      '2026-12-02 14:00–24:00',
    );
  });

  it('keeps the month equation: opening + top-ups + others − usage = closing', () => {
    const rows = statementRows(parseLedger(raw), utcDay, utcTime);
    const sum = summarizeRows(rows, 100);
    expect(sum).toMatchObject({
      closing: 133,
      opening: 100,
      otherCount: 1,
      others: 2,
      reversals: 0,
      topupCount: 1,
      topups: 50,
      usageDays: 2,
    });
    expect(sum.usage).toBeCloseTo(19, 9);
    expect(sum.opening + sum.topups + sum.others - sum.usage).toBeCloseTo(
      sum.closing,
      9,
    );
  });

  it('preserves usage under half a cent', () => {
    const rows = statementRows(
      parseLedger({
        items: [
          {
            closing_balance_microusd: 9_999_000,
            date: '2026-12-01',
            usage_microusd: 1000,
          },
        ],
        opening_balance_microusd: 10 * M,
      }),
      utcDay,
      utcTime,
    );
    expect(rows[0].delta).toBe(-0.001);
  });

  it('preserves monthly microdollar totals and rejects incomplete history', () => {
    const ledger = parseLedger({
      opening_balance_microusd: 10 * M,
      items: Array.from({ length: 30 }, (_, i) => ({
        date: '2026-11-' + String(i + 1).padStart(2, '0'),
        usage_microusd: 3000,
        closing_balance_microusd: 10 * M - (i + 1) * 3000,
      })),
    });
    expect(splitMonths(ledger, ['2026-11'], '2026-11')[0]).toMatchObject({
      closing: 9.91,
      usage: 0.09,
      usageDays: 30,
    });
    expect(() => statementRows({ ...ledger, truncated: true })).toThrow();
  });

  it('preserves ledger order within the same second', () => {
    const ledger = parseLedger({
      events: ['z', 'a'].map((id, i) => ({
        id,
        kind: 'topup',
        created_at: 1,
        delta_microusd: M,
        balance_after_microusd: (i + 1) * M,
      })),
    });
    expect(statementRows(ledger).map((row) => row.key)).toEqual(['z', 'a']);
  });

  it('carries each month into the next and drops empty leading months', () => {
    const ledger = parseLedger({
      items: [
        {
          closing_balance_microusd: 80 * M,
          date: '2026-11-20',
          usage_microusd: 20 * M,
        },
        {
          closing_balance_microusd: 70 * M,
          date: '2026-12-05',
          usage_microusd: 10 * M,
        },
      ],
      opening_balance_microusd: 100 * M,
    });
    const months = splitMonths(
      ledger,
      ['2026-12', '2026-10', '2026-11'],
      '2026-12',
      statementRows(ledger, utcDay, utcTime),
    );
    expect(
      months.map((month) => [month.key, month.opening, month.closing]),
    ).toEqual([
      ['2026-10', 100, 100],
      ['2026-11', 100, 80],
      ['2026-12', 80, 70],
    ]);
    expect(months[2].live).toBe(true);
    expect(activeMonths(months).map((month) => month.key)).toEqual([
      '2026-10',
      '2026-11',
      '2026-12',
    ]);
    const fresh = splitMonths(
      parseLedger({}),
      ['2026-11', '2026-12'],
      '2026-12',
    );
    expect(activeMonths(fresh)).toEqual([]);
  });
});
