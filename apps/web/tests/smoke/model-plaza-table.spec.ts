import { mkdir } from 'node:fs/promises';
import { resolve } from 'node:path';
import { expect, test } from '@playwright/test';
import { expectRouteReady, setupMockedApp } from './helpers/mock-app';

const SCREENSHOT_DIR = resolve(
  process.cwd(),
  '../../.local-results/screenshots/model-plaza-latest',
);

test.beforeAll(async () => {
  await mkdir(SCREENSHOT_DIR, { recursive: true });
});

/* S1 board 05: the plaza is one table, a row per model; a row opens the
   model's dialog. */
test('model plaza lists models as table rows that open the detail', async ({
  page,
}) => {
  const app = await setupMockedApp(page);
  await expectRouteReady(page, '/console/models');

  const rows = page.locator('.plaza-table tbody tr');
  await expect(rows).toHaveCount(4);
  await expect(page.locator('.plaza-table th').first()).toHaveText('模型名称');
  await expect(page.locator('[data-plaza-view]')).toHaveCount(0);

  const claudeRow = rows.filter({ hasText: 'Anthropic' });
  await expect(claudeRow).toHaveCount(1);
  await expect(
    claudeRow.locator('[data-provider-logo="anthropic"] svg'),
  ).toBeVisible();

  await page.evaluate(() => {
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: {
        writeText: async (value: string) => {
          sessionStorage.setItem('test.clipboard', value);
        },
      },
    });
  });
  await claudeRow.locator('.plaza-table__link').click();
  const dialog = page.getByRole('dialog');
  const titleCopy = dialog.locator('.plaza-copy--title');
  await expect(titleCopy).toBeVisible();
  const detailLane = dialog.locator('.plaza-laneblock--detail').first();
  await expect(detailLane).toBeVisible();
  await expect(detailLane.locator('.lazu-status-dot')).toBeVisible();
  await expect(detailLane.locator('.plaza-laneblock__now')).toBeVisible();
  // This mock sends no buckets: an unrecorded week draws no empty bars.
  await expect(detailLane.locator('.lazu-status-bars__row')).toHaveCount(0);
  await titleCopy.click();
  await expect
    .poll(() => page.evaluate(() => sessionStorage.getItem('test.clipboard')))
    .toBe('claude-sonnet-4-6');
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await app.expectNoUnexpectedErrors();
});

test('model table stays inside the page in dark and narrow layouts', async ({
  page,
}) => {
  await page.setViewportSize({ height: 940, width: 1440 });
  const app = await setupMockedApp(page);
  await page.addInitScript(() => {
    localStorage.setItem('lazu.theme', 'dark');
  });
  await expectRouteReady(page, '/console/models');

  await expect(page.locator('body')).toHaveAttribute('theme-mode', 'dark');
  await expect(page.locator('.plaza-table tbody tr')).toHaveCount(4);
  await page.screenshot({
    path: resolve(SCREENSHOT_DIR, 'models-dark.png'),
  });

  await page.setViewportSize({ height: 900, width: 430 });
  await expect(page.locator('.plaza-table tbody tr')).toHaveCount(4);
  // The sidebar and the shell margin transition when crossing the breakpoint.
  await expect
    .poll(() =>
      page.evaluate(
        () =>
          document.documentElement.scrollWidth -
          document.documentElement.clientWidth,
      ),
    )
    .toBeLessThanOrEqual(0);
  await page.screenshot({
    fullPage: true,
    path: resolve(SCREENSHOT_DIR, 'models-dark-narrow.png'),
  });
  await app.expectNoUnexpectedErrors();
});

test('developer links to the localized guide and keeps SDK and HTTP on chat completions', async ({
  page,
}) => {
  await setupMockedApp(page);
  await expectRouteReady(page, '/console/developer');
  await expect(page.locator('.dev-gateway__head a')).toHaveAttribute(
    'href',
    /\/zh\/quickstart$/,
  );
  await page.getByRole('tab', { name: 'SDK 接入' }).click();
  await expect(page.locator('.dev-steps:visible')).toContainText(
    'chat.completions.create',
  );
  await page.screenshot({ path: test.info().outputPath('developer.png') });
  await page.getByRole('tab', { name: 'HTTP API' }).click();
  await expect(page.locator('.dev-steps:visible')).toContainText(
    '/v1/chat/completions',
  );
  await expect(page.locator('.dev-steps:visible')).toContainText(
    '$LAZU_API_KEY',
  );
});
