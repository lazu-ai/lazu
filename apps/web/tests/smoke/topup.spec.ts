// @ts-nocheck
import { expect, test } from '@playwright/test';
import { expectRouteReady, setupMockedApp } from './helpers/mock-app';

test('wallet route renders with mocked balance and usage data', async ({
  page,
}) => {
  const app = await setupMockedApp(page, {
    status: { enable_stripe_topup: true },
  });
  await expectRouteReady(page, '/console/wallet');
  await expect(page.locator('.wk-balance')).toBeVisible();
  await expect(page.locator('.wk-topup:not(.wk-topup--off)')).toBeVisible();
  await app.expectNoUnexpectedErrors();
});

test('self-hosted wallet keeps the payments when recharge is unavailable', async ({
  page,
}) => {
  const app = await setupMockedApp(page, {
    status: { SidebarModulePreset: 'self-hosted' },
  });
  await expectRouteReady(page, '/console/wallet');
  await expect(page.locator('.wk-topup--off')).toBeVisible();
  await expect(page.locator('.wk-topup:not(.wk-topup--off)')).toHaveCount(0);
  await expect(page.locator('.wk-rec')).toBeVisible();
  await app.expectNoUnexpectedErrors();
});

test('top-up history labels the credited timestamp as effective time', async ({
  page,
}) => {
  const app = await setupMockedApp(page, {
    payloadFor: (url) => {
      const { pathname } = new URL(url);
      if (
        pathname === '/api/user/topup' ||
        pathname === '/api/user/topup/self'
      ) {
        return {
          success: true,
          message: '',
          data: {
            items: [
              {
                amount: 10,
                complete_time: 1_787_000_000,
                money: 10,
                payment_method: 'stripe',
                status: 'success',
                trade_no: 'SMOKE-EFFECTIVE-TIME',
              },
            ],
            page: 1,
            page_size: 10,
            total: 1,
          },
        };
      }
      return undefined;
    },
  });
  await expectRouteReady(page, '/console/wallet');

  await page.getByRole('button', { name: /History|历史记录/ }).click();
  await expect(
    page.getByRole('columnheader', { name: /Effective time|生效时间/ }),
  ).toBeVisible();
  await app.expectNoUnexpectedErrors();
});

test('personal account blocks incomplete statements and exports', async ({
  page,
}) => {
  await setupMockedApp(page, {
    language: 'en',
    user: { role: 1 },
    payloadFor: (url) =>
      new URL(url).pathname === '/api/user/wallet/ledger'
        ? {
            success: true,
            data: { events_truncated: true, items: [], events: [] },
          }
        : undefined,
  });
  await page.goto('/console/wallet/statements');
  await expect(page.getByText(/Too many transactions/)).toBeVisible();
  await expect(page.getByRole('button', { name: 'CSV' })).toHaveCount(0);
  await page.goto('/console/wallet/print?range=d7');
  await expect(page.getByText(/Too many transactions/)).toBeVisible();
  await expect(page.locator('.wk-printbar button').last()).toBeDisabled();
  await expect(page.locator('.wk-ptable')).toHaveCount(0);
});

test('personal wallet confirms a checkout return only after payment', async ({
  page,
}) => {
  let reads = 0;
  await setupMockedApp(page, {
    language: 'en',
    user: { role: 1 },
    payloadFor: (url) => {
      if (new URL(url).pathname === '/api/user/payments/top-review')
        return {
          success: true,
          data: {
            id: 'top-review',
            created_at: 1799999900,
            paid_at: 1800000000,
            order_amount_microusd: 10000000,
            credited_microusd: 10000000,
            payment_method: 'stripe',
            payment_status: ++reads === 1 ? 'pending' : 'paid',
          },
        };
    },
  });
  await page.goto('/payment/success?top_up_id=top-review');
  await expect(page.locator('.wk-band .wk-spin')).toBeVisible();
  await expect(page.locator('.wk-band')).toContainText('+$10.00', {
    timeout: 12000,
  });
  await expect(page.locator('.wk-band')).toContainText('Credited');
});
