import { describe, expect, it } from 'vitest';
import {
  auditActionSummary,
  auditActionTag,
  auditDiffPreview,
  auditSourceIsInternal,
  auditStatusMeta,
  buildAuditDisplayRows,
  auditTargetDestination,
  formatAuditActor,
} from './audit-format';
import type { AuditLogItem } from './auditApi';
import type { TFunction } from 'i18next';

const mockT = ((key: string) => key) as unknown as TFunction;

describe('audit-format', () => {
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
    ).toEqual({ name: 'jessy', role: '' });
  });

  it('maps statuses to neutral dot tones and target types to console destinations', () => {
    expect(auditStatusMeta('ok', mockT).dotTone).toBe('ok');
    expect(auditStatusMeta('warning', mockT).dotTone).toBe('warn');
    expect(auditStatusMeta('sensitive', mockT).textTone).toBe('warn');
    expect(auditStatusMeta('blocked', mockT).dotTone).toBe('danger');

    expect(
      auditTargetDestination(
        {
          action: 'system.channel.auto_bypass',
          target_id: 'ch_1',
          target_name: 'ch',
          target_type: 'channel',
        },
        mockT,
      )?.to,
    ).toBe('/console/health');
    expect(
      auditTargetDestination(
        {
          action: 'pricing.sell_price.upsert',
          target_id: '',
          target_name: '',
          target_type: 'pricing',
        },
        mockT,
      )?.to,
    ).toBe('/console/model-ops');
    expect(
      auditTargetDestination(
        {
          action: 'user.quota.adjust',
          target_id: 'usr_1',
          target_name: 'acme',
          target_type: 'user',
        },
        mockT,
      )?.to,
    ).toBe('/console/organizations?account=acme');
    expect(
      auditTargetDestination(
        {
          action: 'session.view',
          target_id: 'ses_01',
          target_name: 'acme',
          target_type: 'session',
        },
        mockT,
      )?.to,
    ).toBe('/console/usage/sessions/ses_01?scope=platform');
    expect(
      auditTargetDestination(
        {
          action: 'channel.update',
          target_id: 'ch_9',
          target_name: 'Main',
          target_type: 'channel',
        },
        mockT,
      )?.to,
    ).toBe('/console/model-ops/sources/ch_9');
    expect(
      auditTargetDestination(
        {
          action: 'channel.create',
          target_id: 'batch',
          target_name: 'Main',
          target_type: 'channel',
        },
        mockT,
      )?.to,
    ).toBe('/console/model-ops/sources');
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

  it('tags sensitive and warning acts instead of reporting them as results', () => {
    expect(auditActionTag('sensitive', mockT)?.label).toBe(
      'page.console.audit.status.sensitive',
    );
    expect(auditActionTag('warning', mockT)?.label).toBe(
      'page.console.audit.status.warning',
    );
    expect(auditActionTag('ok', mockT)).toBeNull();
    expect(auditActionTag('blocked', mockT)).toBeNull();
  });

  it('treats the loopback placeholder on system events as internal', () => {
    expect(
      auditSourceIsInternal({ category: 'system', source_ip: '127.0.0.1' }),
    ).toBe(true);
    expect(
      auditSourceIsInternal({ category: 'admin', source_ip: '127.0.0.1' }),
    ).toBe(false);
    expect(
      auditSourceIsInternal({ category: 'system', source_ip: '10.0.0.2' }),
    ).toBe(false);
  });

  it('previews the first changed field and counts the rest', () => {
    expect(auditDiffPreview([])).toBeNull();
    expect(
      auditDiffPreview([
        { after: '30', before: '20', field: 'weight' },
        { after: '1', before: '0', field: 'priority' },
      ]),
    ).toEqual({ more: 1, text: 'weight 20 → 30' });
  });

  it('folds runs of the same act into one row and breaks days', () => {
    const at = (hour: number, minute: number, day = 11) =>
      Math.floor(new Date(2026, 11, day, hour, minute).getTime() / 1000);
    const item = (
      id: string,
      created_at: number,
      action = 'channel.update',
    ): AuditLogItem => ({
      action,
      actor_id: 1,
      actor_role: 100,
      actor_username: 'root',
      audit_id: id,
      category: 'admin',
      created_at,
      diffs: [],
      raw_target_type: 'channel',
      route: '',
      source_ip: '172.28.0.1',
      status: 'ok',
      target_id: id,
      target_name: id,
      target_type: 'channel',
      user_agent: '',
    });
    const rows = buildAuditDisplayRows([
      item('a', at(5, 4), 'session.view'),
      item('b', at(4, 25)),
      item('c', at(4, 20)),
      item('d', at(4, 12)),
      item('e', at(3, 40)),
      item('f', at(23, 0, 10)),
    ]);
    expect(rows.map((row) => row.kind)).toEqual([
      'day',
      'item',
      'group',
      'item',
      'day',
      'item',
    ]);
    const group = rows[2];
    expect(
      group.kind === 'group' ? group.items.map((x) => x.audit_id) : [],
    ).toEqual(['b', 'c', 'd']);
  });
});
