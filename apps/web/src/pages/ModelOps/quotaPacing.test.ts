import { describe, expect, it } from 'vitest';
import {
  DEFAULT_QUOTA_PACING,
  formatRuntimeRates,
  formatShortTokens,
  hasConfiguredLimits,
  normalizeQuotaPacing,
  pacingStateForPercent,
  serializeQuotaPacing,
} from './quotaPacing';

describe('quotaPacing helpers', () => {
  it('normalizes defaults and serializes token safely', () => {
    const cfg = normalizeQuotaPacing({
      enabled: true,
      source: 'status_url',
      status_url: 'https://api.example.com/quota',
      status_token_configured: true,
    });
    expect(cfg.paced_threshold_pct).toBe(60);
    expect(cfg.trickle_threshold_pct).toBe(90);
    expect(cfg.paused_threshold_pct).toBe(99);
    expect(cfg.recovery_buffer_pct).toBe(5);
    expect(cfg.status_token).toBe('');
    expect(cfg.status_token_configured).toBe(true);

    // Omitting status_token preserves backend secret (neither sets nor clears)
    const out = serializeQuotaPacing(cfg);
    expect(out?.status_token).toBeUndefined();
    expect(out?.clear_status_token).toBeUndefined();

    // Explicit clear sends clear_status_token
    const cleared = serializeQuotaPacing({ ...cfg, clear_status_token: true });
    expect(cleared?.clear_status_token).toBe(true);
  });

  it('maps percentages into 4 pacing states', () => {
    expect(pacingStateForPercent(19, DEFAULT_QUOTA_PACING)).toBe('normal');
    expect(pacingStateForPercent(60, DEFAULT_QUOTA_PACING)).toBe('paced');
    expect(pacingStateForPercent(89, DEFAULT_QUOTA_PACING)).toBe('paced');
    expect(pacingStateForPercent(90, DEFAULT_QUOTA_PACING)).toBe('trickle');
    expect(pacingStateForPercent(98, DEFAULT_QUOTA_PACING)).toBe('trickle');
    expect(pacingStateForPercent(99, DEFAULT_QUOTA_PACING)).toBe('paused');
  });

  it('formats short tokens and compact runtime rates', () => {
    expect(formatShortTokens(58_000)).toBe('58k');
    expect(formatShortTokens(300_000)).toBe('300k');
    expect(formatShortTokens(1_500_000)).toBe('1.5M');
    expect(
      formatRuntimeRates({
        current_rpm: 6,
        current_tpm: 58_000,
        effective_max_in_flight: 4,
        effective_max_rpm: 20,
        effective_max_tpm: 300_000,
        in_flight: 2,
        pacing_enabled: true,
        pacing_state: 'normal',
        used_percent: 19,
      }),
    ).toBe('2/4 · 6/20 · 58k/300k');
    expect(hasConfiguredLimits(undefined)).toBe(false);
  });
});
