import { expect, test } from '@playwright/test';
import { expectRouteReady, setupMockedApp } from './helpers/mock-app';
import { reviewPayload } from './helpers/review-fixtures';

test('each key keeps its menu in view on a wide table', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 960 });
  await setupMockedApp(page, {
    consoleScope: 'platform:operations',
    payloadFor: reviewPayload,
  });
  await expectRouteReady(page, '/console/token');
  const more = page.getByRole('button', {
    name: 'production 的更多操作',
    exact: true,
  });
  await expect(more).toBeInViewport();
  await more.click();
  await expect(
    page.getByRole('menuitem', { name: '删除', exact: true }),
  ).toBeVisible();
});

test('wallet amount choices keep their surface and selected border after the global button reset', async ({
  page,
}) => {
  await setupMockedApp(page, {
    consoleScope: 'platform:operations',
    payloadFor: reviewPayload,
  });
  await expectRouteReady(page, '/console/wallet');
  const choices = page.locator('.wk-tile');
  await expect(choices.first()).toHaveCSS('border-top-width', '1px');
  await choices.nth(2).click();
  await expect(choices.nth(2)).toHaveAttribute('aria-pressed', 'true');
  // 1.5px on the board; a 1× screen draws it as one device pixel.
  await expect(choices.nth(2)).not.toHaveCSS('border-top-width', '0px');
  await expect(choices.nth(2)).not.toHaveCSS(
    'border-top-color',
    await choices.first().evaluate((el) => getComputedStyle(el).borderTopColor),
  );
  await expect(choices.nth(2)).not.toHaveCSS(
    'background-color',
    'rgba(0, 0, 0, 0)',
  );
});

// KNOWN PRODUCT BUG, expected to fail: the overview's own charts replaced the
// shared ComboChart, and its screen-reader list of values went with it. The
// chart is one `img` holding a button per bucket that names only the time
// (src/pages/Dashboard/overview/ModelDistributionCharts.tsx). Drop `.fail`
// once the values can be read again.
test.fail(
  'overview charts expose every bucket and its values',
  async ({ page }) => {
    await setupMockedApp(page, { consoleScope: 'platform:operations' });
    await expectRouteReady(page, '/console');
    const chart = page.locator('.ovm-chart').first();
    await expect(chart).toBeVisible();
    // One entry per bucket, named by its time and what it holds.
    const values = chart.locator('button, [role="listitem"], li');
    expect(await values.count()).toBeGreaterThan(1);
    await expect(chart).not.toHaveAttribute('role', 'img');
    await expect(values.first()).toHaveAccessibleName(/\d.*\$\d/);
  },
);
