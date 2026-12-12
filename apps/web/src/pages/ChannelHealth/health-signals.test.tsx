import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';
import { HealthAdminSignals } from './status-board';
import type { ChannelHealthRow } from '../../hooks/health/useChannelHealthQuery';

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, options?: { count?: number }) =>
      `${key}${options?.count ? ` ${options.count}` : ''}`,
    i18n: { language: 'en' },
  }),
}));

const row: ChannelHealthRow = {
  model_name: 'test-model',
  lane: 'stable',
  status: 'operational',
  source: 'traffic',
  request_count: 10,
  error_count: 0,
  success_rate: 1,
  channel_count: 2,
  buckets: [],
  rejected_count: 7,
  rejected_top: [{ error_code: 'bad_request_body', count: 7 }],
  redundancy_degraded: true,
};

describe('admin channel health signals', () => {
  it('shows neutral diagnostics and rejection details without changing health', () => {
    const html = renderToStaticMarkup(<HealthAdminSignals row={row} isAdmin />);
    expect(html).toContain('redundancyDegraded');
    expect(html).toContain('rejected 7');
    expect(html).toContain('bad_request_body · 7');
    expect(html).toContain('lazu-badge--neutral');
    expect(html).not.toContain('lazu-badge--danger');
    expect(row.status).toBe('operational');
    expect(row.success_rate).toBe(1);
  });

  it('does not render diagnostics for members even when provided', () => {
    expect(
      renderToStaticMarkup(<HealthAdminSignals row={row} isAdmin={false} />),
    ).toBe('');
  });
});
