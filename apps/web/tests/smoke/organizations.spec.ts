// @ts-nocheck
import { expect, test } from '@playwright/test';
import { expectRouteReady, setupMockedApp } from './helpers/mock-app';

const orgs = [
  {
    id: 'usr_grace',
    internal_id: 2,
    username: 'grace',
    display_name: 'grace',
    email: 'owner@example.com',
    role: 1,
    status: 1,
    price_plan_id: 0,
    quota: 100_000_000,
    used_quota: 27_460_000,
    token_count: 6,
    recent_spend_microusd: 27_460_000,
    recent_spend_days: 30,
  },
  {
    id: 'usr_demo',
    internal_id: 4,
    username: 'demo_user',
    display_name: 'demo_user',
    email: 'demo@qq.com',
    role: 1,
    status: 1,
    price_plan_id: 3,
    price_plan_name: '合作方案 A',
    quota: 3_200_000,
    used_quota: 5_310_000,
    token_count: 1,
    recent_spend_microusd: 5_310_000,
    recent_spend_days: 30,
  },
  {
    id: 'usr_grace123',
    internal_id: 6,
    username: 'grace123',
    display_name: 'grace123',
    email: 'p123@mail.com',
    role: 1,
    status: 2,
    price_plan_id: 3,
    price_plan_name: '合作方案 A',
    quota: 0,
    used_quota: 0,
    token_count: 0,
    recent_spend_microusd: 0,
    recent_spend_days: 30,
  },
];

const listPayload = (items, total = items.length) => ({
  success: true,
  message: '',
  data: { items, page: 1, page_size: 20, total },
});

function orgPayloadFor(requestedUrls) {
  return (url) => {
    const parsed = new URL(url);
    if (parsed.pathname === '/api/price-plans') {
      return { success: true, message: '', data: [] };
    }
    if (
      parsed.pathname === '/api/user/' ||
      parsed.pathname === '/api/user/search'
    ) {
      requestedUrls.push(`${parsed.pathname}?${parsed.searchParams}`);
      if (parsed.pathname === '/api/user/search') {
        return listPayload(
          orgs.filter((org) =>
            org.username.includes(parsed.searchParams.get('keyword') || ''),
          ),
        );
      }
      // 42 total exercises the pagination footer without 42 fixtures.
      return listPayload(orgs, 42);
    }
    return undefined;
  };
}

test('organizations ledger pages and searches server-side', async ({
  page,
}) => {
  const requestedUrls = [];
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
    payloadFor: orgPayloadFor(requestedUrls),
  });

  await expectRouteReady(page, '/console/organizations');

  const root = page.locator('#root');
  await expect(root).toContainText('owner@example.com');
  // Balance and the trailing-window spend both render as USD.
  await expect(root).toContainText('$100.00');
  await expect(root).toContainText('$27.46');
  // The ledger shows the runway from recent spend; grace123 is frozen.
  await expect(root).toContainText('≈ 18 天');
  await expect(root).toContainText('已冻结');
  // Footer summary reports the real server-side total, not the page length.
  await expect(root).toContainText('42');

  // The first load must be a single paged request — not a 20-page fan-out.
  expect(requestedUrls).toHaveLength(1);
  expect(requestedUrls[0]).toContain('page_size=20');
  expect(requestedUrls[0]).toContain('with_usage=true');

  // Searching goes to the server-side search endpoint.
  await page.getByRole('textbox', { name: '搜索', exact: true }).fill('demo');
  await page.getByRole('textbox', { name: '搜索', exact: true }).press('Enter');
  await expect(root).not.toContainText('owner@example.com');
  await expect(root).toContainText('demo@qq.com');
  expect(
    requestedUrls.some(
      (url) => url.startsWith('/api/user/search') && url.includes('demo'),
    ),
  ).toBe(true);

  await app.expectNoUnexpectedErrors();
});

test('account usage carries platform scope despite a saved personal selection', async ({
  page,
}) => {
  const logRequests = [];
  const orgPayload = orgPayloadFor([]);
  await setupMockedApp(page, {
    consoleScope: 'workspace:default',
    payloadFor: (raw) => {
      const url = new URL(raw);
      if (url.pathname.startsWith('/api/log/')) logRequests.push(url);
      return orgPayload(raw);
    },
  });
  await expectRouteReady(page, '/console/organizations');
  await page
    .locator('tbody tr', { hasText: 'owner@example.com' })
    .first()
    .click();
  const usage = page
    .getByRole('dialog')
    .locator('a[href^="/console/usage?"]')
    .first();
  await expect(usage).toHaveAttribute('href', /scope=platform/);
  await page.goto(await usage.getAttribute('href'));
  await expect
    .poll(() =>
      logRequests.some(
        (url) =>
          url.pathname === '/api/log/' &&
          url.searchParams.get('username') === 'grace' &&
          url.searchParams.get('user_id') === '2',
      ),
    )
    .toBe(true);
  expect(
    logRequests.some((url) => url.pathname.startsWith('/api/log/self/')),
  ).toBe(false);
});

test('organizations ledger exposes create and delete', async ({ page }) => {
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
    payloadFor: orgPayloadFor([]),
  });

  await expectRouteReady(page, '/console/organizations');

  await page.getByRole('button', { name: '新建用户' }).click();
  await expect(page.getByText('登录名')).toBeVisible();
  await page.getByRole('button', { name: '取消' }).click();

  // Deleting an account is a hard delete: the dialog's 删除账户 opens a gate
  // that stays shut until the username is typed exactly.
  await page
    .locator('tbody tr', { hasText: 'owner@example.com' })
    .first()
    .click();
  await page
    .locator('.acd-dialog')
    .getByRole('button', { name: '删除账户', exact: true })
    .click();
  const gate = page.getByRole('dialog', { name: /删除账户/ });
  const field = gate.getByRole('textbox');
  const confirm = gate.getByRole('button', { name: '删除账户', exact: true });
  await expect(field).toBeFocused();
  await expect(confirm).toBeDisabled();
  await field.fill('gra');
  await expect(confirm).toBeDisabled();
  await field.fill(' grace ');
  await expect(confirm).toBeEnabled();
  await gate.getByRole('button', { name: '取消', exact: true }).click();
  await expect(gate).toHaveCount(0);

  await app.expectNoUnexpectedErrors();
});

test('organization balance adjustments submit an atomic signed delta', async ({
  page,
}) => {
  const requests = [];
  const detailReads = [];
  const basePayload = orgPayloadFor([]);
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
    payloadFor: (url, request) => {
      const parsed = new URL(url);
      if (parsed.pathname === '/api/user/usr_grace/quota/adjust') {
        requests.push({
          body: request.postDataJSON(),
          method: request.method(),
        });
        return {
          success: true,
          message: '',
          data: { delta_microusd: -1_250_000 },
        };
      }
      if (
        request.method() === 'GET' &&
        parsed.pathname === '/api/user/usr_grace'
      ) {
        detailReads.push(parsed.pathname);
      }
      return basePayload(url, request);
    },
  });

  await expectRouteReady(page, '/console/organizations');

  const row = page
    .locator('tbody tr', { hasText: 'owner@example.com' })
    .first();
  await row.click();
  const detail = page.locator('.acd-dialog');
  await detail.getByRole('button', { name: '调整余额', exact: true }).click();
  await detail.getByRole('button', { name: '扣款', exact: true }).click();
  await page.getByPlaceholder('100.00').fill('1.25');
  await page.getByPlaceholder('内部备注').fill('并发安全扣减');
  await page.getByPlaceholder('给用户的说明').fill('撤回误加的测试额度');
  const preview = detail.locator('.acd-inline__preview');
  await expect(preview).toContainText('平台调整');
  await expect(preview).toContainText('−$1.25');
  await expect(preview).toContainText('撤回误加的测试额度');
  await detail.screenshot({
    path: '.local-results/wallet-records/admin-adjust.png',
  });
  await page.getByRole('button', { name: '确认扣款 $1.25' }).click();

  await expect.poll(() => requests.length).toBe(1);
  expect(requests[0]).toEqual({
    body: {
      customer_note: '撤回误加的测试额度',
      delta_microusd: -1_250_000,
      reason: '并发安全扣减',
    },
    method: 'POST',
  });
  expect(detailReads).toHaveLength(0);

  await app.expectNoUnexpectedErrors();
});

test('an operator can raise text capacity without overwriting profile or regular limits', async ({
  page,
}, testInfo) => {
  const base = orgPayloadFor([]);
  const edits = [];
  const defaults = { concurrency: 60, rpm: 2000, burst: 100 };
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
    payloadFor: (raw, req) => {
      const path = new URL(raw).pathname;
      if (path === '/api/user/' && req.method() === 'PUT') {
        edits.push(req.postDataJSON());
        return { success: true };
      }
      if (path === '/api/user/usr_grace/summary')
        return {
          success: true,
          data: {
            ...orgs[0],
            text_limits: defaults,
            text_defaults: defaults,
            text_capacity: {
              rpm: 0,
              concurrency: 0,
              boost_rpm: 0,
              boost_concurrency: 0,
              boost_until: 0,
            },
            text_status: {
              active: 60,
              waiting: 5,
              queued_this_hour: 156,
              rejected_this_hour: 12,
              timeouts_this_hour: 3,
            },
            rate_limit: { enabled: false },
          },
        };
      return base(raw);
    },
  });
  await expectRouteReady(page, '/console/organizations');
  await page.locator('.orgs__who-open').first().click();
  const row = page.locator('.acd-row').filter({ hasText: '文本请求' });
  await expect(row).toContainText('处理中 60');
  await expect(row).toContainText('其中超时 3');
  await page.screenshot({
    animations: 'disabled',
    path: testInfo.outputPath('account.png'),
  });
  await row.getByRole('button', { name: '修改' }).click();
  await row.getByRole('combobox', { name: '有效期' }).click();
  await page.getByRole('option', { name: '临时提额 24 小时' }).click();
  const save = row.getByRole('button', { name: '保存' });
  await expect(save).toBeDisabled();
  await row.getByRole('textbox', { name: '并发' }).fill('120');
  await row.getByRole('textbox', { name: 'RPM' }).fill('4000');
  await page.screenshot({
    animations: 'disabled',
    path: testInfo.outputPath('boost.png'),
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await save.scrollIntoViewIfNeeded();
  await expect(save).toBeInViewport();
  await page.screenshot({
    animations: 'disabled',
    path: testInfo.outputPath('boost-mobile.png'),
  });
  const now = Math.floor(Date.now() / 1000);
  await save.click();
  await expect.poll(() => edits.length).toBe(1);
  expect(edits[0]).toEqual({
    id: orgs[0].id,
    text_capacity: {
      boost_concurrency: 120,
      boost_rpm: 4000,
      boost_until: expect.any(Number),
    },
  });
  expect(edits[0].text_capacity.boost_until).toBeGreaterThanOrEqual(
    now + 86400,
  );
  expect(edits[0].text_capacity.boost_until).toBeLessThanOrEqual(
    Math.floor(Date.now() / 1000) + 86400,
  );
  await app.expectNoUnexpectedErrors();
});

test('an account opens from the keyboard, not only by clicking its row', async ({
  page,
}) => {
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
    payloadFor: orgPayloadFor([]),
  });
  await expectRouteReady(page, '/console/organizations');

  const open = page.locator('.orgs__who-open').first();
  await open.focus();
  await page.keyboard.press('Enter');
  // It opens as a centred dialog, never a drawer from the edge.
  const detail = page.getByRole('dialog');
  await expect(detail).toBeVisible();
  await expect(detail).toHaveClass(/acd-dialog/);
  await expect(page.locator('.lazu-drawer-content')).toHaveCount(0);
  await expect(
    detail.getByRole('button', { name: '关闭', exact: true }),
  ).toBeVisible();
  await app.expectNoUnexpectedErrors();
});

for (const [name, totals, requests, rate] of [
  [
    'mixed',
    { request_count: 6, outcome_count: 8, error_count: 2 },
    '8',
    '25.0%',
  ],
  [
    'all failed',
    { request_count: 0, outcome_count: 3, error_count: 3 },
    '3',
    '100.0%',
  ],
  ['no errors', { request_count: 4, outcome_count: 4 }, '4', '0.0%'],
  ['missing outcomes', { request_count: 5 }, '5', '—'],
]) {
  test(`account reports the error rate across all outcomes (${name})`, async ({
    page,
  }) => {
    const base = orgPayloadFor([]);
    await setupMockedApp(page, {
      consoleScope: 'platform:operations',
      payloadFor: (url) =>
        new URL(url).pathname === '/api/user/usr_grace/dashboard'
          ? { success: true, data: { totals } }
          : base(url),
    });
    await expectRouteReady(page, '/console/organizations');
    await page.locator('.orgs__who-open').first().click();
    const stats = page.locator('.acd-dialog .acd-stat__value');
    await expect(stats.nth(1)).toHaveText(requests);
    await expect(stats.nth(2)).toHaveText(rate);
  });
}
