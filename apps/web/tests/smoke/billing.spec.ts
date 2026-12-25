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

  await expect(page.locator('.wk-balance__value')).toHaveText('$5.00');
  await expect(
    page.locator('.wk-balance').getByRole('group', { name: '近 7 天每日消耗' }),
  ).toBeVisible();
  await expect(
    page.getByRole('button', { name: '$20', exact: true }),
  ).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('.wk-after__v')).toHaveText('$25.00');
  await expect(
    page.getByRole('button', { name: '去支付 $20.00' }),
  ).toBeEnabled();
  await expect(page.locator('.wk-rec')).toBeVisible();

  await app.expectNoUnexpectedErrors();
});

test('wallet reflows on mobile without horizontal page overflow', async ({
  page,
}) => {
  await page.setViewportSize({ width: 375, height: 812 });
  const app = await setupMockedApp(page);
  await expectRouteReady(page, '/console/wallet');
  await expect(page.locator('.wk-balance')).toBeVisible();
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

  await expect(
    page.getByRole('alert').filter({ hasText: 'STOP' }),
  ).toContainText('余额已用完');
  await expect(page.locator('.wk-balance__value')).toHaveAttribute(
    'data-spent',
    'true',
  );
  await expect(page.locator('.wk-balance')).toContainText('API 请求已暂停');
  await expect(page.getByRole('heading', { name: '立即充值' })).toBeVisible();
  const expired = page.locator('.wk-table--records tbody tr', {
    hasText: '微信支付',
  });
  await expect(expired).toContainText('已过期 · 未扣款');
  await expect(expired).not.toContainText('+$50.00');
  const paid = page.locator('.wk-table--records tbody tr', {
    hasText: 'Visa •••• 4242',
  });
  await expect(paid).toContainText('+$10.00');
  await expect(paid).toContainText('没有 Invoice');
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
      if (requestUrl.pathname === '/api/user/payments/wallet-ledger-smoke')
        return ok({
          id: 'wallet-ledger-smoke',
          project_id: 'p_own',
          project_name: '',
          project_shared: false,
          paid_at: completedAt,
          created_at: completedAt - 60,
          order_amount_microusd: 100_000_000,
          paid_amount_microusd: 100_000_000,
          credited_microusd: 110_000_000,
          payment_status: 'paid',
          payment_method: 'stripe',
          invoice_status: 'ready',
          invoice_number: 'INV-SMOKE-1',
          invoice_ready: true,
          receipt_ready: true,
        });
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

  // The row says what reached the balance; its record says what was paid.
  const row = page.locator('.wk-table--records tbody tr').first();
  await expect(row).toContainText('+$110.00');
  await expect(row).toContainText('08-02');
  await expect(row.getByRole('link', { name: /INV-SMOKE-1/ })).toHaveAttribute(
    'href',
    /\/payment\/document\?project_id=p_own&top_up_id=wallet-ledger-smoke&document=invoice_page/,
  );
  await expect(row.getByRole('link', { name: /Receipt/ })).toHaveAttribute(
    'href',
    /document=receipt/,
  );
  await expect(page.locator('.wk-table--records tbody tr')).toHaveCount(1);
  await row.getByRole('button', { name: /充值 · Stripe/ }).click();
  const record = page.getByRole('dialog', { name: '充值记录' });
  await expect(record).toContainText('+$110.00');
  await expect(
    record.locator('.wk-row', { hasText: '付款金额' }),
  ).toContainText('$100.00');
  await expect(
    record.locator('.wk-row', { hasText: '到账时间' }),
  ).toContainText('2026-08-02');
  await page.keyboard.press('Escape');
  await expect(record).toHaveCount(0);

  await page.getByRole('button', { name: '历史记录' }).click();
  const historyDialog = page.getByRole('dialog', { name: '充值记录' });
  await expect(historyDialog).toContainText('$110.00');
  await expect(historyDialog).toContainText('$100.00');
  await expect(historyDialog).toContainText('2026-08-02');
  await page.keyboard.press('Escape');

  // The statement and its CSV are on their own page.
  await page.getByRole('link', { name: '对账单' }).click();
  await expect(page).toHaveURL(/\/console\/wallet\/statements/);
  const download = page.waitForEvent('download');
  await page.getByRole('button', { name: 'CSV' }).click();
  expect((await download).suggestedFilename()).toMatch(
    /^lazu-statement-\d{4}-\d{2}\.csv$/,
  );
  await app.expectNoUnexpectedErrors();
});

test('wallet lists platform adjustments, bonuses and reversals beside payments', async ({
  page,
}) => {
  const at = (iso) => Math.floor(new Date(iso).getTime() / 1000);
  const app = await setupMockedApp(page, {
    status: topupOn,
    user: { quota: 62_400_000 },
    payloadFor: (url) => {
      const path = new URL(url).pathname;
      if (path === '/api/user/wallet/events')
        return ok({
          items: [
            {
              created_at: at('2026-12-11T10:20:00'),
              delta_microusd: 50_000_000,
              id: 'wallet:4',
              kind: 'adjustment',
              note: '补偿 12 月 3 日服务中断',
            },
            {
              created_at: at('2026-12-05T16:02:00'),
              delta_microusd: -5_000_000,
              id: 'wallet:3',
              kind: 'adjustment',
              note: '撤回误加的测试额度',
            },
            {
              created_at: at('2026-11-28T09:12:00'),
              delta_microusd: 1_000_000,
              id: 'wallet:2',
              kind: 'bonus',
              source: 'signup',
            },
            {
              created_at: at('2026-11-20T14:30:00'),
              delta_microusd: -20_000_000,
              id: 'wallet:1',
              kind: 'payment_reversal',
              reversed_top_up_time: at('2026-11-18T12:00:00'),
            },
          ],
        });
      if (path === '/api/user/topup/self')
        return ok({
          items: [
            {
              amount: 50,
              complete_time: at('2026-12-09T05:43:00'),
              create_time: at('2026-12-09T05:40:00'),
              credited_microusd: 50_000_000,
              invoice_number: 'INV-0003',
              invoice_ready: true,
              paid_amount: 50,
              payment_method: 'stripe',
              project_id: 'p_own',
              public_id: 'paid-stripe',
              receipt_ready: true,
              status: 'success',
            },
            {
              amount: 20,
              complete_time: at('2026-12-02T05:43:00'),
              create_time: at('2026-12-02T05:40:00'),
              credited_microusd: 20_000_000,
              paid_amount: 20,
              payment_method: 'alipay',
              public_id: 'paid-alipay',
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

  const records = page.locator('.wk-rec');
  await expect(
    records.getByRole('heading', { name: '最近记录' }),
  ).toBeVisible();
  // Five rows at first, the rest on request.
  const rows = records.locator('tbody tr');
  await expect(rows).toHaveCount(5);
  await expect(records).toContainText('共 6 条');
  await records.getByRole('button', { name: '显示全部 6 条' }).click();
  await expect(rows).toHaveCount(6);
  await expect(rows.nth(0)).toContainText('平台调整');
  await expect(rows.nth(0)).toContainText('+$50.00');
  await expect(rows.nth(0)).toContainText('补偿 12 月 3 日服务中断');
  await expect(rows.nth(1)).toContainText('充值 · Stripe');
  await expect(rows.nth(1)).toContainText('+$50.00');
  await expect(rows.nth(2)).toContainText('−$5.00');
  await expect(rows.nth(2)).toContainText('已扣除');
  await expect(rows.nth(3)).toContainText('充值 · 支付宝');
  await expect(rows.nth(4)).toContainText('新用户注册赠送');
  await expect(rows.nth(5)).toContainText('付款撤回');
  await expect(rows.nth(5)).toContainText('撤回 11 月 18 日的充值');
  await page.screenshot({
    fullPage: true,
    path: '.local-results/wallet-records/desktop.png',
  });

  await records.getByRole('button', { name: '平台调整与赠送' }).click();
  await expect(rows).toHaveCount(3);
  await expect(records).not.toContainText('充值 · Stripe');
  await records.getByRole('button', { name: '充值', exact: true }).click();
  await expect(rows).toHaveCount(3);
  await expect(records).not.toContainText('新用户注册赠送');
  await records.getByRole('button', { name: '全部' }).click();

  await page.setViewportSize({ width: 390, height: 844 });
  await expect(page.locator('.wk-pcard').first()).toContainText('平台调整');
  await page.screenshot({
    fullPage: true,
    path: '.local-results/wallet-records/phone.png',
  });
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
