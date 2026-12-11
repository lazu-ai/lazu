// @ts-nocheck
import { expect, test } from '@playwright/test';
import { expectRouteReady, setupMockedApp } from './helpers/mock-app';

const at = (hoursAgo: number) =>
  Math.floor(Date.now() / 1000) - Math.round(hoursAgo * 3600);

const base = {
  actor_id: 1,
  actor_role: 100,
  actor_username: 'root',
  category: 'admin',
  diffs: [],
  raw_target_type: 'channel',
  route: '',
  source_ip: '172.28.0.1',
  status: 'ok',
  target_type: 'channel',
  user_agent: 'curl/8.7.1',
};

const items = [
  {
    ...base,
    action: 'session.view',
    audit_id: 'aud_view',
    category: 'security',
    created_at: at(0.1),
    raw_target_type: 'agent_session',
    source_ip: '198.51.100.7',
    status: 'sensitive',
    target_id: 'ses_01',
    target_name: 'acme',
    target_type: 'session',
    user_agent:
      'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36',
  },
  ...[0.3, 0.35, 0.4].map((hoursAgo, index) => ({
    ...base,
    action: 'channel.update',
    audit_id: `aud_run_${index}`,
    created_at: at(hoursAgo),
    diffs: [{ after: String(30 + index), before: '20', field: 'weight' }],
    target_id: `ch_${index % 2}`,
    target_name: index % 2 ? 'Pool B' : 'Pool A',
  })),
  {
    ...base,
    action: 'system.channel.auto_bypass',
    actor_role: 0,
    actor_username: 'system',
    audit_id: 'aud_bypass',
    category: 'system',
    created_at: at(1.5),
    source_ip: '127.0.0.1',
    status: 'warning',
    target_id: 'ch_9',
    target_name: 'Pool C',
    user_agent: '',
  },
  {
    ...base,
    action: 'auth.login.failed',
    actor_role: 0,
    actor_username: 'unknown',
    audit_id: 'aud_login',
    category: 'security',
    created_at: at(2),
    raw_target_type: 'account',
    source_ip: '203.0.113.24',
    status: 'blocked',
    target_id: '',
    target_name: 'root',
    target_type: 'account',
  },
];

test('audit log splits result from kind, folds runs and opens the right well', async ({
  page,
}) => {
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
    payloadFor: (url) => {
      const { pathname } = new URL(url);
      if (pathname !== '/api/admin/audit-logs') return undefined;
      return {
        success: true,
        message: '',
        data: {
          counts: { admin: 3, all: 6, security: 2, system: 1 },
          facets: { actors: ['root', 'system', 'unknown'], target_types: [] },
          items,
          page: 1,
          page_size: 20,
          total: items.length,
        },
      };
    },
  });
  await page.setViewportSize({ width: 1440, height: 900 });
  await expectRouteReady(page, '/console/audit');

  const table = page.locator('.audit-desktop-card');
  // Category is a visible segment with counts.
  await expect(
    page.getByRole('button', { name: /密钥与安全\s*2/ }),
  ).toBeVisible();
  // A sensitive act succeeded: the tag says sensitive, the result says ok.
  const viewRow = table.locator('tr.audit-row', { hasText: '查看会话' });
  await expect(viewRow).toContainText('敏感');
  await expect(viewRow.locator('td').last()).toHaveText('成功');
  // System rows show "internal" instead of the loopback placeholder.
  await expect(table).not.toContainText('127.0.0.1');
  // Three updates in a row fold into one row.
  await expect(table.locator('tr.audit-row', { hasText: '× 3' })).toHaveCount(
    1,
  );

  // A read event opens to its facts alone, with a link to the session itself.
  await viewRow.click();
  const well = table.locator('.audit-well');
  await expect(well.locator('.audit-diff-table')).toHaveCount(0);
  await expect(well.getByRole('link')).toHaveAttribute(
    'href',
    '/console/usage/sessions/ses_01?scope=platform',
  );
  await page.screenshot({
    path: '../../.local-results/audit-logs/read-event.png',
    fullPage: true,
  });

  // Opening the run, then one change, shows its fields.
  await table.locator('tr.audit-row', { hasText: '× 3' }).click();
  await table.locator('tr.audit-row[data-nested="true"]').first().click();
  await expect(table.locator('.audit-diff-table')).toBeVisible();
  await page.screenshot({
    path: '../../.local-results/audit-logs/change-event.png',
    fullPage: true,
  });

  // On a phone the same rows become cards, with nothing wider than the screen.
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(page.locator('.audit-mobile-list')).toBeVisible();
  const overflow = await page.evaluate(
    () => document.documentElement.scrollWidth - window.innerWidth,
  );
  expect(overflow).toBeLessThanOrEqual(0);
  await page.screenshot({
    path: '../../.local-results/audit-logs/phone.png',
    fullPage: true,
  });

  await app.expectNoUnexpectedErrors();
});
