import { expect, test } from '@playwright/test';
import {
  expectRouteReady,
  setupMockedApp,
  fail,
  openAccountMenu,
} from './helpers/mock-app';
import { reviewPayload } from './helpers/review-fixtures';

test('copying a key fetches it on demand and never puts it on the page', async ({
  context,
  page,
}) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  let reveals = 0;
  await setupMockedApp(page, {
    payloadFor: (url: string) => {
      if (url.endsWith('/api/token/1/reveal')) {
        reveals++;
        return {
          success: true,
          data: { key: 'sk-lazu-review-fixture-1234567890' },
        };
      }
      return undefined;
    },
  });
  await expectRouteReady(page, '/console/token');
  const secret = page.locator('.tok-key').first();
  await expect(secret).toBeVisible();
  expect(reveals).toBe(0);
  const before = await secret.boundingBox();
  await secret.getByRole('button', { name: /^复制 / }).click();
  await expect
    .poll(() => page.evaluate(() => navigator.clipboard.readText()))
    .toBe('sk-lazu-review-fixture-1234567890');
  expect(reveals).toBe(1);
  expect(await secret.boundingBox()).toEqual(before);
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page.locator('body')).not.toContainText(
    'sk-lazu-review-fixture-1234567890',
  );
});

test('a refused clipboard reveals the key in its own cell, then hides it again', async ({
  page,
}) => {
  await page.clock.install();
  await page.addInitScript(() => {
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: undefined,
    });
    document.execCommand = () => false;
  });
  await setupMockedApp(page, {
    payloadFor: (url: string) => {
      if (url.endsWith('/api/token/1/reveal'))
        return {
          success: true,
          data: { key: 'sk-lazu-review-fixture-1234567890' },
        };
      // The list masks a key as its prefix and last four characters.
      if (new URL(url).pathname === '/api/token/') {
        const list = reviewPayload(url);
        for (const item of list?.data.items ?? [])
          item.masked_key = 'sk-lazu-972y...XlMg';
        return list;
      }
      return undefined;
    },
  });
  await page.setViewportSize({ width: 1440, height: 960 });
  await expectRouteReady(page, '/console/token');
  const secret = page.locator('.tok-key').first();
  await expect(secret).toBeVisible();
  const row = page.locator('tbody tr').first();
  const cells = () =>
    row
      .locator('td')
      .evaluateAll((all) =>
        all.map((cell) => Math.round(cell.getBoundingClientRect().left)),
      );
  const before = await cells();
  const size = await row.boundingBox();
  const value = secret.locator('.tok-key__value');
  await secret.getByRole('button', { name: /^复制 / }).click();
  await expect(value).toHaveText('sk-lazu-review-fixture-1234567890');
  // The value scrolls inside its cell: no column moves and no row grows.
  expect(await cells()).toEqual(before);
  expect(await row.boundingBox()).toEqual(size);
  expect(await value.evaluate((el) => el.clientWidth < el.scrollWidth)).toBe(
    true,
  );
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await page.clock.fastForward(61_000);
  await expect(value).not.toHaveText('sk-lazu-review-fixture-1234567890');
});

test('logout asks once, then signs out', async ({ page }) => {
  let logouts = 0;
  await setupMockedApp(page, {
    payloadFor: (raw: string) => {
      if (new URL(raw).pathname === '/api/user/logout') {
        logouts++;
        return { success: true };
      }
      return undefined;
    },
  });
  await expectRouteReady(page, '/console/token');
  await openAccountMenu(page);
  await page.getByRole('menuitem', { name: '退出', exact: true }).click();
  expect(logouts).toBe(0);
  await page
    .getByRole('dialog', { name: '退出登录？' })
    .getByRole('button', { name: '退出', exact: true })
    .click();
  await expect.poll(() => logouts).toBe(1);
  await expect(page).toHaveURL(/\/login/);
});

for (const [name, route] of Object.entries({
  keys: 'token',
  usage: 'usage',
  users: 'organizations',
  health: 'health',
  models: 'model-ops',
  wallet: 'wallet',
  settings: 'setting',
  overview: '',
  personal: 'personal',
  announcements: 'ops/notices',
})) {
  test(`capture approved ${name} layout`, async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 960 });
    const app = await setupMockedApp(page, {
      consoleScope: 'platform:operations',
      payloadFor: (url: string) => {
        const path = new URL(url).pathname;
        if (path === '/api/user/self/identities')
          return {
            success: true,
            data: { has_password: true, identities: [] },
          };
        if (name === 'overview' && path === '/api/user/summary')
          return {
            success: true,
            data: { total_users: 28, low_balance_active: 2 },
          };
        if (name === 'overview' && path === '/api/data/dashboard')
          return {
            success: true,
            data: {
              totals: {
                amount_microusd: 125000000,
                request_count: 12400,
                outcome_count: 12500,
                error_count: 100,
                active_users: 12,
                p95_ttft_ms: 850,
                ttft_sample_count: 5000,
              },
              by_user: [
                {
                  id: 7,
                  name: 'Orbit demo',
                  amount_microusd: 75000000,
                  request_count: 7400,
                },
                {
                  id: 8,
                  name: 'Review fixture',
                  amount_microusd: 50000000,
                  request_count: 5000,
                },
              ],
              time_series: Array.from({ length: 7 }, (_, i) => ({
                bucket: Math.floor(Date.now() / 1000) - (6 - i) * 86400,
                amount_microusd: [
                  12000000, 17000000, 14000000, 20000000, 16000000, 21000000,
                  25000000,
                ][i],
              })),
            },
          };
        return undefined;
      },
    });
    await expectRouteReady(page, `/console/${route}`);
    await page.screenshot({
      path: `../../.local-results/screenshots/implementation/${name}.png`,
      fullPage: true,
    });
    await app.expectNoUnexpectedErrors();
  });
}

test('personal settings offer no IP switch and editors dismiss without writing', async ({
  page,
}) => {
  const writes: unknown[] = [];
  await setupMockedApp(page, {
    payloadFor: (url: string, request: import('@playwright/test').Request) => {
      if (url.includes('/api/user/self/identities'))
        return { success: true, data: { has_password: true, identities: [] } };
      if (
        new URL(url).pathname === '/api/user/setting' &&
        request.method() === 'PUT'
      ) {
        writes.push(request.postDataJSON());
        return { success: true };
      }
      return undefined;
    },
  });
  await expectRouteReady(page, '/console/personal');
  // Every request records the caller's IP; there is no switch to offer.
  await expect(page.getByRole('switch', { name: '记录请求 IP' })).toHaveCount(
    0,
  );
  await expect(page.locator('.personal-preferences-save')).toHaveCount(0);
  const passwordRow = page
    .locator('.set-row')
    .filter({ has: page.getByText('密码', { exact: true }) });
  await passwordRow.getByRole('button').click();
  await expect(page.getByRole('dialog')).toBeVisible();
  await expect(page.locator('#old-password')).toHaveAttribute(
    'autocomplete',
    'current-password',
  );
  await expect(page.locator('#new-password')).toHaveAttribute(
    'autocomplete',
    'new-password',
  );
  await expect(page.locator('#confirm-password')).toHaveAttribute(
    'autocomplete',
    'new-password',
  );
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog')).toHaveCount(0);
  expect(writes).toHaveLength(0);
});

test('announcement publication needs explicit confirmation and retains a rejected draft', async ({
  page,
}) => {
  let writes = 0;
  await setupMockedApp(page, {
    consoleScope: 'platform:operations',
    payloadFor: (url: string, request: import('@playwright/test').Request) => {
      if (
        new URL(url).pathname === '/api/admin/announcements' &&
        request.method() === 'POST'
      ) {
        writes++;
        return fail(500, 'internal_error');
      }
      return undefined;
    },
  });
  await expectRouteReady(page, '/console/ops/notices');
  await page.getByPlaceholder('一句话说明这次更新').fill('模型更新审核');
  await page.locator('.ann-md__input').fill('测试公告内容');
  await page.getByRole('button', { name: '发布', exact: true }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog).toContainText('模型更新审核');
  expect(writes).toBe(0);
  await page.mouse.click(4, 4);
  await expect(dialog).toHaveCount(0);
  await page.getByRole('button', { name: '发布', exact: true }).click();
  await dialog.getByRole('button', { name: '发布', exact: true }).click();
  await expect.poll(() => writes).toBe(1);
  await expect(dialog).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.getByPlaceholder('一句话说明这次更新')).toHaveValue(
    '模型更新审核',
  );
});

test('editing a key opens one dialog that neither shows the key nor writes', async ({
  page,
}) => {
  let reveals = 0;
  let writes = 0;
  await setupMockedApp(page, {
    payloadFor: (url: string, request: import('@playwright/test').Request) => {
      if (url.endsWith('/api/token/1/reveal')) {
        reveals++;
        return {
          success: true,
          data: { key: 'sk-example-edit-dialog-fixture-1234567890' },
        };
      }
      if (
        new URL(url).pathname === '/api/token/1' &&
        request.method() === 'GET'
      )
        return {
          success: true,
          data: {
            id: 1,
            name: 'Review API Key',
            remain_quota: 5000000,
            unlimited_quota: false,
            status: 1,
          },
        };
      if (new URL(url).pathname === '/api/token/' && request.method() === 'PUT')
        writes++;
      return undefined;
    },
  });
  await expectRouteReady(page, '/console/token');
  await page
    .getByRole('button', { name: / 的更多操作$/ })
    .first()
    .click();
  await page.getByRole('menuitem', { name: '编辑', exact: true }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog).toHaveCount(1);
  await expect(dialog.locator('input').first()).toHaveValue('Review API Key');
  await expect(dialog).not.toContainText('sk-example-edit-dialog-fixture');
  expect(reveals).toBe(0);
  await expect(dialog.locator('.lazu-modal-header')).toBeInViewport({
    ratio: 1,
  });
  await expect(dialog.locator('.lazu-modal-footer')).toBeInViewport({
    ratio: 1,
  });
  await page.screenshot({
    path: '../../.local-results/screenshots/implementation/keys-edit.png',
    animations: 'disabled',
  });
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  expect(writes).toBe(0);
});
