import { describe, expect, it } from 'vitest';
import {
  accountKeyOperationalState,
  adjacentAccountTarget,
  buildDailyUsage,
  isDeleted,
  textCapacityPatch,
  toAccount,
} from './account-model';

describe('account text limits', () => {
  it('keeps permanent and temporary fields separate', () => {
    expect(textCapacityPatch('0', '', '4,000', 100)).toEqual({
      concurrency: 0,
      rpm: 4000,
    });
    expect(textCapacityPatch('24', '120', '', 100)).toEqual({
      boost_concurrency: 120,
      boost_rpm: 0,
      boost_until: 86500,
    });
    expect(textCapacityPatch('end', '120', '4000', 100)).toEqual({
      boost_concurrency: 0,
      boost_rpm: 0,
      boost_until: 0,
    });
  });
  it('rejects invalid limits and empty boosts', () => {
    for (const value of ['-1', '1.5', '1000001', 'error'])
      expect(textCapacityPatch('0', value, '', 0)).toBeNull();
    expect(textCapacityPatch('1', '', '', 0)).toBeNull();
  });
});

describe('customer account daily usage', () => {
  it('keeps a fixed 30-day timeline and pads missing buckets with zero', () => {
    const end = new Date('2026-09-02T00:00:00Z');
    const yesterday = new Date('2026-09-01T00:00:00Z').getTime() / 1000;
    const days = buildDailyUsage(
      [{ amount_microusd: 2_500_000, bucket: yesterday, request_count: 4 }],
      end.getTime() / 1000,
    );

    expect(days).toHaveLength(30);
    expect(days.slice(-3).map((day) => day.amount_microusd)).toEqual([
      0, 2_500_000, 0,
    ]);
    expect(days[28].request_count).toBe(4);
    expect(days[29].start).toBe(end.getTime() / 1000);
  });

  it('merges duplicate day buckets without changing the timeline', () => {
    const end = new Date('2026-09-02T00:00:00Z');
    const today = end.getTime() / 1000;
    const days = buildDailyUsage(
      [
        { amount_microusd: 400_000, bucket: today, error_count: 1 },
        { amount_microusd: 600_000, bucket: today + 60, error_count: 2 },
      ],
      today,
    );

    expect(days[days.length - 1]).toMatchObject({
      amount_microusd: 1_000_000,
      error_count: 3,
    });
  });
});

describe('customer account key state', () => {
  it('gives account suspension precedence over an enabled key', () => {
    expect(
      accountKeyOperationalState(
        { status: 2 },
        { status: 1, expired_time: 0 },
        1_800_000_000,
      ),
    ).toBe('account_disabled');
  });

  it('keeps expiry ahead of the persisted enabled state', () => {
    expect(
      accountKeyOperationalState(
        { status: 1 },
        { status: 1, expired_time: 1_700_000_000 },
        1_800_000_000,
      ),
    ).toBe('expired');
  });
});

describe('customer account adjacent navigation', () => {
  const rows = [
    { id: 'acct-21', name: 'Twenty one' },
    { id: 'acct-22', name: 'Twenty two' },
  ];

  it('returns the adjacent row while it is loaded', () => {
    expect(adjacentAccountTarget(rows, 'acct-21', 2, 20, 43, 'next')).toEqual({
      account: rows[1],
      kind: 'row',
    });
  });

  it('continues next navigation on the following page', () => {
    expect(adjacentAccountTarget(rows, 'acct-22', 2, 20, 43, 'next')).toEqual({
      kind: 'page',
      page: 3,
      pick: 'first',
    });
  });

  it('continues previous navigation on the preceding page', () => {
    expect(
      adjacentAccountTarget(rows, 'acct-21', 2, 20, 43, 'previous'),
    ).toEqual({ kind: 'page', page: 1, pick: 'last' });
  });

  it('stops only at the true first and last customers', () => {
    expect(adjacentAccountTarget(rows, 'acct-21', 1, 20, 2, 'previous')).toBe(
      null,
    );
    expect(adjacentAccountTarget(rows, 'acct-22', 1, 20, 2, 'next')).toBe(null);
  });
});

describe('deleted accounts in the list', () => {
  it('reads the deletion time and restore deadline from a list row', () => {
    const account = toAccount({
      id: 'usr_1',
      username: 'gone',
      DeletedAt: '2026-11-01T08:00:00Z',
      restore_until: 1_794_384_000,
    });
    expect(account.deleted_at).toBe(Date.parse('2026-11-01T08:00:00Z') / 1000);
    expect(account.restore_until).toBe(1_794_384_000);
    expect(isDeleted(account)).toBe(true);
  });

  it('treats a null DeletedAt as a live account', () => {
    const account = toAccount({
      id: 'usr_2',
      username: 'here',
      DeletedAt: null,
    });
    expect(account.deleted_at).toBeUndefined();
    expect(isDeleted(account)).toBe(false);
  });
});
