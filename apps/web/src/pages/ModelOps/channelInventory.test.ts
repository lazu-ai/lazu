import { describe, expect, it } from 'vitest';
import {
  channelCostLabel,
  coverage,
  logChannelId,
  matchesChannel,
  usagePressure,
} from './channelInventory';
import type { QuotaRuntimeSummary } from './quotaPacing';
import type {
  ModelOpsPoolEntry,
  ModelOpsSource,
} from '../../hooks/models/useModelOpsQuery';

describe('channel lookup and display', () => {
  const source = {
    id: 'ch_demo',
    internal_id: 128,
    name: 'Example',
    tag: 'Lab',
    model_names: ['alpha-instruct'],
    cost_input_per_mtok: 0.14500000000000002,
  } as ModelOpsSource;
  it('keeps public IDs and exact numeric log identifiers distinct', () => {
    for (const query of [
      '128',
      '#128',
      'channel_id=128',
      'HTTP 429 {"channel_id": "128"}',
      '渠道 ID：128',
    ]) {
      expect(logChannelId(query)).toBe('128');
      expect(matchesChannel(source, query)).toBe(true);
    }
    expect(matchesChannel(source, '12')).toBe(false);
    expect(logChannelId('other_channel_id=2')).toBeUndefined();
    for (const query of ['ch_demo', 'lab', 'ALPHA', 'Example'])
      expect(matchesChannel(source, query)).toBe(true);
  });
  it('removes binary float noise without inventing output costs', () => {
    expect(channelCostLabel(source)).toBe('$0.145 / —');
    expect(channelCostLabel({ ...source, cost_output_per_mtok: 0 })).toBe(
      '$0.145 / $0',
    );
    expect(channelCostLabel({ ...source, cost_multiplier: 0.58 })).toBe('58%');
    expect(channelCostLabel({ ...source, cost_request_usd: 0.000001 })).toBe(
      '$0.000001',
    );
  });
  it('compares usage against configured limits', () => {
    expect(usagePressure(undefined)).toBeNull();
    expect(
      usagePressure({
        effective_max_rpm: 20,
        current_rpm: 10,
        effective_max_in_flight: 4,
        in_flight: 3,
      } as QuotaRuntimeSummary),
    ).toBe(0.75);
  });
});

describe('estimated route coverage', () => {
  const primary = {
    channel_id: 'one',
    channel_status: 1,
    enabled: true,
    role: 'primary',
    weight: 10,
  } as ModelOpsPoolEntry;
  const backup: ModelOpsPoolEntry = {
    ...primary,
    channel_id: 'two',
    role: 'backup',
  };
  it('simulates removal without changing the pool or relying on past errors', () => {
    const entries = [primary, backup];
    expect(coverage(entries, [])).toBe('primary');
    expect(coverage(entries, ['one'])).toBe('backup');
    expect(coverage(entries, ['one', 'two'])).toBe('none');
    expect(coverage(entries, [])).toBe('primary');
  });
  it('excludes disabled, parked, observing and paused candidates', () => {
    for (const patch of [
      { enabled: false },
      { channel_status: 2 },
      { channel_status: 3 },
      { weight: 0 },
      { role: 'inventory' },
      { observation: { ready: false } },
      { quota_runtime: { pacing_state: 'paused' } },
      { quota_runtime: { cooldown_until: Date.now() / 1000 + 60 } },
    ]) {
      expect(coverage([{ ...backup, ...patch } as ModelOpsPoolEntry], [])).toBe(
        'none',
      );
    }
  });
});
