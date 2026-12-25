import { expect, test } from '@playwright/test';

/* The home page is the darkroom design: a photographed hero, the agent and
 * ledger sections, works-with, the comparison table, two ways to run it, an
 * open FAQ and the final call. These checks keep the sections from quietly
 * disappearing and keep the page black in either theme. */

test('home keeps its sections, all in the page', async ({ page }) => {
  await page.goto('/');

  await expect(page.locator('.lazu-home__headline')).toBeVisible();
  await expect(page.locator('.lazu-home__uptime-item')).toHaveCount(5);
  await expect(page.locator('.lazu-home__card')).toHaveCount(2);

  // Every ledger panel is in the HTML; one shows at a time.
  await expect(page.locator('.lazu-home__deck-panel')).toHaveCount(3);
  await expect(page.locator('.lazu-home__deck-panel:visible')).toHaveCount(1);
  // The tabs are prerendered: a click before hydration has no effect yet.
  await expect(async () => {
    await page.locator('.lazu-home__deck-tab').nth(1).click();
    await expect(page.locator('#lazu-home-deck-1')).toBeVisible({
      timeout: 500,
    });
  }).toPass({ timeout: 10_000 });
  await expect(page.locator('#lazu-home-deck-0')).toBeHidden();

  await expect(page.locator('.lazu-home__tool')).toHaveCount(8);
  await expect(page.locator('.lazu-home__table tbody tr')).toHaveCount(9);
  await expect(page.locator('.lazu-home__faq-item')).toHaveCount(6);

  const height = await page.evaluate(() => document.body.scrollHeight);
  expect(height).toBeGreaterThan(4000);
});

test('home stays black in the light theme', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('lazu.theme', 'light'));
  await page.goto('/');
  await expect(page.locator('.lazu-home__headline')).toBeVisible();

  const look = await page.evaluate(() => ({
    body: getComputedStyle(document.body).backgroundColor,
    footer: getComputedStyle(
      document.querySelector('.lazu-public-footer') as Element,
    ).backgroundColor,
    toggle: getComputedStyle(
      document.querySelector('.lazu-theme-toggle') as Element,
    ).display,
  }));
  expect(look.body).toBe('rgb(0, 0, 0)');
  expect(look.footer).toBe('rgb(0, 0, 0)');
  expect(look.toggle).toBe('none');
});

test('cold English landing hydrates after delayed translations without errors', async ({
  page,
}) => {
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.message));
  await page.addInitScript(() => localStorage.setItem('i18nextLng', 'en'));
  await page.route('**/assets/en-*.js', async (route) => {
    await new Promise((resolve) => setTimeout(resolve, 500));
    await route.continue();
  });
  await page.goto('/', { waitUntil: 'networkidle' });
  await expect(page.locator('.lazu-home__headline')).toBeVisible();
  await expect(
    page.getByRole('button', { name: 'Change language' }),
  ).toBeVisible();
  await page.getByRole('button', { name: 'Change language' }).click();
  await expect(
    page.getByRole('button', { name: 'Change language' }),
  ).toHaveAttribute('aria-expanded', 'true');
  expect(errors).toEqual([]);
});

test('mobile marketing hydration completes without synchronous shell updates', async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.message));
  await page.addInitScript(() => localStorage.setItem('i18nextLng', 'en'));
  await page.goto('/', { waitUntil: 'networkidle' });
  await page.getByRole('button', { name: 'Change language' }).click();
  await expect(
    page.getByRole('button', { name: 'Change language' }),
  ).toHaveAttribute('aria-expanded', 'true');
  expect(errors).toEqual([]);
  const overflow = await page.evaluate(
    () =>
      document.documentElement.scrollWidth -
      document.documentElement.clientWidth,
  );
  expect(overflow).toBe(0);
});
