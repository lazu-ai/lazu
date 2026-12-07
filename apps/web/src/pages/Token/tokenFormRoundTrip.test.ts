import { describe, expect, it, vi } from 'vitest';
import { tokenFormSchema } from './token-support';
import {
  getDefaultTokenFormValues,
  normalizeTokenDetail,
  normalizeTokenPayload,
} from '../../hooks/tokens/useTokensQuery';

/* The full edit writes every field below from what the form sends, so a field
   the form schema drops is a field an unrelated edit erases. */
const WRITTEN_BY_EDIT = [
  'name',
  'product',
  'metadata',
  'expired_time',
  'remain_quota',
  'unlimited_quota',
  'rate_limits_enabled',
  'rpm_limit',
  'tpm_limit',
  'model_limits_enabled',
  'model_limits',
  'allow_ips',
  'ip_whitelist_enabled',
  'ip_blacklist',
  'ip_blacklist_enabled',
  'vendor_limits_enabled',
  'vendor_limits',
  'vendor_groups',
  'model_lanes',
  'decision_question_generation',
  'model_scope_vendors',
  'usage_alert_percent',
  'note',
  'reasoning_effort_cap',
];

vi.stubGlobal('localStorage', { getItem: () => null });

describe('Key edit round trip', () => {
  const detail = normalizeTokenDetail({
    id: 7,
    name: 'ci-review-bot',
    product: 'claude-code',
    remain_quota: 20_000_000,
    model_lanes: { 'claude-sonnet-5-5': 'cheap' },
    vendor_groups: { '3': 'cheap' },
    note: 'nightly',
  });
  const parsed = tokenFormSchema.parse({
    ...getDefaultTokenFormValues(),
    ...detail,
  });
  const payload = normalizeTokenPayload(parsed);

  it('sends back every field the edit writes', () => {
    for (const field of WRITTEN_BY_EDIT) {
      expect(payload, field).toHaveProperty(field);
    }
  });

  it('keeps the lanes the connect dialog saved', () => {
    expect(payload.model_lanes).toEqual({ 'claude-sonnet-5-5': 'cheap' });
    expect(payload.product).toBe('claude-code');
  });
});
