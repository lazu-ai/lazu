import { describe, expect, it } from 'vitest';
import {
  convertDraftMode,
  costRowFromDraft,
  detectSeriesPrefixes,
  draftFromCostRow,
  effectiveCostOf,
  emptyCostDraft,
  formatContextThreshold,
  formatMarginPct,
  formatUsdShort,
  headlineMarginRatio,
  isDraftValid,
  officialDetailOf,
  sellPriceForModel,
  type CatalogModelRecord,
} from './channelCost';

const gptModelPerMtok: CatalogModelRecord = {
  model_name: 'gpt-6.1-sol',
  official_cache_read_per_mtok: 0.2,
  official_cache_write_per_mtok: 2.5,
  official_context_tier: {
    cache_read_per_mtok: 0.4,
    cache_write_5m_per_mtok: 5,
    input_per_mtok: 4,
    output_per_mtok: 20,
    threshold: 200_000,
  },
  // Returned as USD per million tokens from /api/models/search
  official_input_price: 2,
  official_output_price: 10,
};

const claudeModelPerToken: CatalogModelRecord = {
  model_name: 'claude-opus-5-5',
  official_cache_read_per_mtok: 0.4,
  official_cache_write_per_mtok: 5,
  // Stored in LiteLLM USD per token
  official_input_price: 0.000004,
  official_output_price: 0.00002,
};

describe('officialDetailOf — fixes 1,000,000x conversion bug', () => {
  it('keeps per-million catalog prices unchanged instead of multiplying by 1e6', () => {
    const official = officialDetailOf(gptModelPerMtok);
    expect(official?.input).toBe(2);
    expect(official?.output).toBe(10);
    expect(official?.cacheRead).toBe(0.2);
    expect(official?.cacheWrite5m).toBe(2.5);
    expect(official?.tierThreshold).toBe(200_000);
    expect(official?.tierInput).toBe(4);
    expect(official?.tierOutput).toBe(20);
  });

  it('converts per-token (< 0.001) catalog prices to USD per million', () => {
    const official = officialDetailOf(claudeModelPerToken);
    expect(official?.input).toBe(4);
    expect(official?.output).toBe(20);
    expect(official?.cacheRead).toBe(0.4);
    expect(official?.cacheWrite5m).toBe(5);
  });
});

describe('costRowFromDraft & draftFromCostRow round-trip', () => {
  it('scales input, output, cache, and long-context tier in ratio mode without 1e6 inflation', () => {
    const official = officialDetailOf(gptModelPerMtok);
    const row = costRowFromDraft(
      'gpt-6.1-sol',
      { ...emptyCostDraft('ratio'), percent: '58' },
      official,
    );
    expect(row).toEqual({
      cache_read_per_mtok: 0.116,
      cache_write_5m_per_mtok: 1.45,
      context_tier_cache_read_per_mtok: 0.232,
      context_tier_cache_write_5m_per_mtok: 2.9,
      context_tier_input_per_mtok: 2.32,
      context_tier_output_per_mtok: 11.6,
      context_tier_threshold: 200_000,
      input_per_mtok: 1.16,
      model_name: 'gpt-6.1-sol',
      output_per_mtok: 5.8,
      source: 'ratio',
    });

    const restored = draftFromCostRow(row!, official);
    expect(restored.mode).toBe('ratio');
    expect(restored.percent).toBe('58');
  });

  it('persists all fixed-rate fields including 1h cache write, long context, and per-call/second', () => {
    const official = officialDetailOf(gptModelPerMtok);
    const row = costRowFromDraft(
      'gpt-6.1-sol',
      {
        ...emptyCostDraft('fixed'),
        cacheRead: '0.1',
        cacheWrite1h: '2.1',
        cacheWrite5m: '1.4',
        input: '1.1',
        longInput: '2.2',
        longOutput: '11',
        output: '5.5',
      },
      official,
    );
    expect(row).toEqual({
      cache_read_per_mtok: 0.1,
      cache_write_1h_per_mtok: 2.1,
      cache_write_5m_per_mtok: 1.4,
      context_tier_input_per_mtok: 2.2,
      context_tier_output_per_mtok: 11,
      context_tier_threshold: 200_000,
      input_per_mtok: 1.1,
      model_name: 'gpt-6.1-sol',
      output_per_mtok: 5.5,
      source: 'manual',
    });

    const restored = draftFromCostRow(row!, official);
    expect(restored.mode).toBe('fixed');
    expect(restored.input).toBe('1.1');
    expect(restored.output).toBe('5.5');
    expect(restored.cacheRead).toBe('0.1');
    expect(restored.cacheWrite5m).toBe('1.4');
    expect(restored.cacheWrite1h).toBe('2.1');
    expect(restored.longInput).toBe('2.2');
    expect(restored.longOutput).toBe('11');
  });

  it('returns null when reset to inherit channel default discount', () => {
    const official = officialDetailOf(gptModelPerMtok);
    expect(
      costRowFromDraft('gpt-6.1-sol', emptyCostDraft('inherit'), official),
    ).toBeNull();
  });
});

describe('convertDraftMode & margins', () => {
  it('converts ratio -> fixed with scaled cache/long-context defaults and back', () => {
    const official = officialDetailOf(gptModelPerMtok);
    const fixed = convertDraftMode(
      { ...emptyCostDraft('ratio'), percent: '55' },
      'fixed',
      official,
      70,
    );
    expect(fixed.mode).toBe('fixed');
    expect(fixed.input).toBe('1.1');
    expect(fixed.output).toBe('5.5');
    expect(fixed.cacheRead).toBe('0.11');
    expect(fixed.cacheWrite5m).toBe('1.375');

    const backToRatio = convertDraftMode(
      { ...fixed, percent: '' },
      'ratio',
      official,
      70,
    );
    expect(backToRatio.mode).toBe('ratio');
    expect(backToRatio.percent).toBe('55');
  });

  it('computes effective cost and headline margin for inherited, ratio, fixed, and negative cases', () => {
    const official = officialDetailOf(gptModelPerMtok);
    const sell = sellPriceForModel(undefined, official, 100);
    expect(sell.input).toBe(2);
    expect(sell.output).toBe(10);

    const inherited = effectiveCostOf(emptyCostDraft('inherit'), official, 70);
    expect(inherited.configured).toBe(true);
    expect(inherited.inherited).toBe(true);
    expect(inherited.input).toBe(1.4);
    expect(inherited.output).toBe(7);
    expect(formatMarginPct(headlineMarginRatio(sell, inherited))).toBe(
      '+30.0%',
    );

    const unset = effectiveCostOf(emptyCostDraft('inherit'), official, null);
    expect(unset.configured).toBe(false);
    expect(headlineMarginRatio(sell, unset)).toBeNull();

    const underwater = effectiveCostOf(
      { ...emptyCostDraft('ratio'), percent: '105.5' },
      official,
      null,
    );
    expect(formatMarginPct(headlineMarginRatio(sell, underwater))).toBe(
      '▼ -5.5%',
    );
  });

  it('validates drafts and detects series prefixes', () => {
    const official = officialDetailOf(gptModelPerMtok);
    expect(
      isDraftValid({ ...emptyCostDraft('fixed'), input: '-1' }, official),
    ).toBe(false);
    expect(
      isDraftValid({ ...emptyCostDraft('fixed'), input: '0' }, official),
    ).toBe(true);
    expect(formatUsdShort(0.105)).toBe('$0.11');
    expect(formatContextThreshold(200_000)).toBe('>200K');

    const groups = detectSeriesPrefixes([
      'gpt-6.1-sol',
      'gpt-6-luna',
      'gpt-6-sol',
      'gpt-6.1-terra',
      'gpt-4o-mini',
    ]);
    expect(groups).toEqual([
      {
        label: 'gpt-6*',
        models: ['gpt-6.1-sol', 'gpt-6-luna', 'gpt-6-sol', 'gpt-6.1-terra'],
        prefix: 'gpt-6',
      },
    ]);
  });
});
