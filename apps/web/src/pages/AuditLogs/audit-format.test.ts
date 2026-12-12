import { describe, expect, it } from 'vitest';
import {
  auditActionSummary,
  auditStatusMeta,
  auditTargetDestination,
  formatAuditActor,
  formatAuditShortTime,
} from './audit-format';
import type { TFunction } from 'i18next';

const mockT = ((key: string) => key) as unknown as TFunction;

describe('audit-format', () => {
  it('omits the current year in short audit timestamps and keeps older years', () => {
    const currentYearDate = new Date(2026, 11, 9, 10, 14, 22);
    expect(
      formatAuditShortTime(Math.floor(currentYearDate.getTime() / 1000), 2026),
    ).toBe('12-09 10:14:22');

    const prevYearDate = new Date(2025, 0, 5, 8, 3, 9);
    expect(
      formatAuditShortTime(Math.floor(prevYearDate.getTime() / 1000), 2026),
    ).toBe('2025-01-05 08:03:09');
  });

  it('derives actor roles for system, unauthenticated, root, and member actors', () => {
    expect(
      formatAuditActor(
        {
          action: 'system.channel.auto_bypass',
          actor_role: 0,
          actor_username: 'system',
          category: 'system',
        },
        mockT,
      ),
    ).toEqual({
      name: 'page.console.audit.actor.system',
      role: 'page.console.audit.actorRole.routeProbe',
    });

    expect(
      formatAuditActor(
        {
          action: 'auth.login.failed',
          actor_role: 0,
          actor_username: 'unknown',
          category: 'security',
        },
        mockT,
      ),
    ).toEqual({
      name: 'unknown',
      role: 'page.console.audit.actorRole.unauthenticated',
    });

    expect(
      formatAuditActor(
        {
          action: 'user.quota.adjust',
          actor_role: 100,
          actor_username: 'jessy',
          category: 'admin',
        },
        mockT,
      ),
    ).toEqual({
      name: 'jessy',
      role: 'page.console.audit.actorRole.root',
    });
  });

  it('maps statuses to neutral dot tones and target types to console destinations', () => {
    expect(auditStatusMeta('ok', mockT).dotTone).toBe('ok');
    expect(auditStatusMeta('warning', mockT).dotTone).toBe('warn');
    expect(auditStatusMeta('sensitive', mockT).textTone).toBe('warn');
    expect(auditStatusMeta('blocked', mockT).dotTone).toBe('danger');

    expect(
      auditTargetDestination(
        { action: 'system.channel.auto_bypass', target_type: 'channel' },
        mockT,
      )?.to,
    ).toBe('/console/health');
    expect(
      auditTargetDestination(
        { action: 'pricing.sell_price.upsert', target_type: 'pricing' },
        mockT,
      )?.to,
    ).toBe('/console/model-ops');
    expect(
      auditTargetDestination(
        { action: 'user.quota.adjust', target_type: 'user' },
        mockT,
      )?.to,
    ).toBe('/console/organizations');
  });

  it('resolves known action summaries and falls back cleanly for custom slugs', () => {
    expect(
      auditActionSummary(
        { action: 'channel.key.reveal', diffs: [], target_name: 'Anthropic' },
        mockT,
      ),
    ).toBe('page.console.audit.action.channelKeyReveal');
    expect(
      auditActionSummary(
        { action: 'user.manage.disable', diffs: [], target_name: 'acme' },
        mockT,
      ),
    ).toBe('page.console.audit.action.userDisable');
    expect(
      auditActionSummary(
        { action: 'custom.plugin.sync', diffs: [], target_name: 'x' },
        mockT,
      ),
    ).toBe('custom plugin sync');
  });
});
