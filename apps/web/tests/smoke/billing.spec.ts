// @ts-nocheck
import { expect, test } from '@playwright/test';
import { expectRouteReady, setupMockedApp } from './helpers/mock-app';

const ok = (data) => ({ success: true, message: '', data });
/* The ledger is asked by local calendar day. */
const localDay = (unix) => {
  const date = new Date(unix * 1000);
  const pad = (value) => String(value).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
};
const topupOn = { enable_stripe_topup: true, stripe_min_topup: 10 };

test('the wallet shows the balance, the top-up and the payments on one page', async ({
  page,
}) => {
  const app = await setupMockedApp(page, { status: topupOn });
  await expectRouteReady(page, '/console/wallet');

  await expect(page.locator('.wl-balance__value')).toHaveText('$5.00');
  await expect(page.locator('.wl-balance')).toContainText('近 7 天每日消耗');
  await expect(
    page.getByRole('button', { name: '$20', exact: true }),
  ).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('.wl-topup__after')).toContainText('$25.00');
  await expect(
    page.getByRole('button', { name: '去支付 $20.00' }),
  ).toBeEnabled();
  await expect(page.locator('.wl-records')).toBeVisible();

  await app.expectNoUnexpectedErrors();
});

test('wallet reflows on mobile without horizontal page overflow', async ({
  page,
}) => {
  await page.setViewportSize({ width: 375, height: 812 });
  const app = await setupMockedApp(page);
  await expectRouteReady(page, '/console/wallet');
  await expect(page.locator('.wl-balance')).toBeVisible();
  await expect
    .poll(() =>
      page.evaluate(
        () =>
          document.documentElement.scrollWidth -
          document.documentElement.clientWidth,
      ),
    )
    .toBeLessThanOrEqual(1);

  await app.expectNoUnexpectedErrors();
});

test('a spent balance stops the page and an unpaid order is never credited', async ({
  page,
}) => {
  const now = Math.floor(Date.now() / 1000);
  const app = await setupMockedApp(page, {
    status: topupOn,
    user: { quota: 0 },
    payloadFor: (url) => {
      const path = new URL(url).pathname;
      if (path === '/api/user/wallet/ledger')
        return ok({
          opening_balance_microusd: 0,
          items: [
            {
              closing_balance_microusd: 0,
              credit_microusd: 0,
              date: localDay(now),
              spend_microusd: 14_000_000,
            },
          ],
        });
      if (path === '/api/user/topup/self')
        return ok({
          items: [
            {
              amount: 50,
              create_time: now - 3600,
              payment_method: 'wechat_pay',
              public_id: 'expired-order',
              status: 'expired',
            },
            {
              amount: 10,
              complete_time: now - 86_400,
              create_time: now - 86_400,
              credited_microusd: 10_000_000,
              paid_amount: 10,
              payment_method: 'Visa ···· 4242',
              public_id: 'paid-order',
              status: 'success',
            },
          ],
          page: 1,
          page_size: 100,
          total: 2,
        });
      return undefined;
    },
  });
  await expectRouteReady(page, '/console/wallet');

  await expect(page.locator('.wl-stop')).toContainText('余额已用完');
  await expect(page.locator('.wl-balance__value')).toHaveAttribute(
    'data-empty',
    'true',
  );
  await expect(page.locator('.wl-balance')).toContainText('已暂停扣费');
  await expect(page.getByRole('heading', { name: '立即充值' })).toBeVisible();
  const expired = page.locator('.wl-table tbody tr', { hasText: '微信支付' });
  await expect(expired).toContainText('已过期 · 未扣款');
  await expect(expired).not.toContainText('+$50.00');
  const paid = page.locator('.wl-table tbody tr', {
    hasText: 'Visa •••• 4242',
  });
  await expect(paid).toContainText('+$10.00');
  await expect(paid).toContainText('这笔没有 Invoice');
  await app.expectNoUnexpectedErrors();
});

test('wallet separates paid and credited amounts and links the documents', async ({
  page,
}) => {
  const completedAt = Math.floor(
    new Date('2026-08-02T12:00:00Z').getTime() / 1000,
  );
  const app = await setupMockedApp(page, {
    payloadFor: (url) => {
      const requestUrl = new URL(url);
      if (
        requestUrl.pathname === '/api/user/topup/self' ||
        requestUrl.pathname === '/api/user/topup'
      ) {
        return ok({
          items: [
            {
              amount: 100,
              complete_time: completedAt,
              credited_microusd: 110_000_000,
              create_time: Math.floor(
                new Date('2026-07-01T12:00:00Z').getTime() / 1000,
              ),
              invoice_number: 'INV-SMOKE-1',
              invoice_ready: true,
              money: 110,
              paid_amount: 100,
              payment_method: 'stripe',
              project_id: 'p_own',
              public_id: 'wallet-ledger-smoke',
              receipt_ready: true,
              status: 'success',
              trade_no: 'wallet-ledger-smoke',
            },
          ],
          page: 1,
          page_size: 100,
          total: 1,
        });
      }
      return undefined;
    },
  });
  await expectRouteReady(page, '/console/wallet');

  const row = page.locator('.wl-table tbody tr').first();
  await expect(row).toContainText('$100.00');
  await expect(row).toContainText('+$110.00');
  await expect(row).toContainText('2026-08-02');
  await expect(row.getByRole('link', { name: /INV-SMOKE-1/ })).toHaveAttribute(
    'href',
    /\/payment\/document\?project_id=p_own&top_up_id=wallet-ledger-smoke&document=invoice_page/,
  );
  await expect(row.getByRole('link', { name: /查看/ })).toHaveAttribute(
    'href',
    /document=receipt/,
  );
  await expect(page.locator('.wl-records')).toContainText('共 1 笔');

  const download = page.waitForEvent('download');
  await page.getByRole('button', { name: /导出对账单/ }).click();
  await page.getByRole('menuitem').first().click();
  expect((await download).suggestedFilename()).toMatch(
    /^lazu-statement-\d{4}-\d{2}\.csv$/,
  );

  await page.getByRole('button', { name: '历史记录' }).click();
  const historyDialog = page.getByRole('dialog', { name: '充值记录' });
  await expect(historyDialog).toContainText('$110.00');
  await expect(historyDialog).toContainText('$100.00');
  await expect(historyDialog).toContainText('2026-08-02');
  await page.keyboard.press('Escape');
  await app.expectNoUnexpectedErrors();
});

test('manual top-up completion uses a cancelable confirmation', async ({
  page,
}) => {
  let completions = 0;
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
    payloadFor: (url, request) => {
      const path = new URL(url).pathname;
      if (path === '/api/user/topup/complete') {
        completions++;
        expect(request.postDataJSON()).toEqual({
          trade_no: 'review-pending-topup',
        });
        return { success: true };
      }
      if (path === '/api/user/topup')
        return {
          success: true,
          data: {
            items: [
              {
                id: 1,
                trade_no: 'review-pending-topup',
                status: 'pending',
                amount: 10,
                create_time: 1788624000,
              },
            ],
            total: 1,
          },
        };
      return undefined;
    },
  });
  await expectRouteReady(page, '/console/wallet');
  await page.getByRole('button', { name: '历史记录' }).click();
  const history = page.getByRole('dialog', { name: '充值记录' });
  const complete = history.getByRole('button', {
    name: '确认到账',
    exact: true,
  });
  const confirm = page.getByRole('dialog', { name: '确认到账', exact: true });
  await complete.click();
  // Escape before the confirmation opens (and takes focus) would reach the
  // history dialog instead.
  await expect(confirm).toBeVisible();
  await expect
    .poll(() =>
      confirm.evaluate((dialog) => dialog.contains(document.activeElement)),
    )
    .toBe(true);
  await page.keyboard.press('Escape');
  await expect(confirm).toBeHidden();
  await expect(history).toBeVisible();
  expect(completions).toBe(0);
  await complete.click();
  await confirm.getByRole('button', { name: '确认到账', exact: true }).click();
  await expect.poll(() => completions).toBe(1);
  await app.expectNoUnexpectedErrors();
});
