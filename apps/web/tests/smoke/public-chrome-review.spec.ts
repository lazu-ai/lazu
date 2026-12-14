import { readFileSync } from 'node:fs';
import { expect, test } from '@playwright/test';
import { setupMockedApp } from './helpers/mock-app';

for (const path of ['/invite', '/invite/a/b', '/login/typo', '/payment/typo']) {
  test(`${path} has only public chrome`, async ({ page }) => {
    await page.goto(path);
    await expect(page.locator('.lazu-status-page__title')).toBeVisible();
    await expect(page.locator('.lazu-public-header')).toHaveCount(1);
    await expect(page.locator('.app-shell-header')).toHaveCount(0);
    await expect(page.locator('.app-shell-sidebar')).toHaveCount(0);
  });
}
test('a signed-in permission failure retains account navigation', async ({
  page,
}) => {
  await setupMockedApp(page, { user: { role: 1 } });
  await page.goto('/console/model-ops');
  await expect(page).toHaveURL(/\/forbidden/);
  await expect(page.locator('.lazu-status-page__title')).toBeVisible();
  // The public header, with the way back to the console for a signed-in
  // visitor instead of sign-in.
  await expect(page.locator('.lazu-public-header')).toHaveCount(1);
  await expect(
    page.locator('.lazu-public-header [data-chrome-account="member"]'),
  ).toBeVisible();
  await expect(
    page.locator('.lazu-public-header [data-chrome-account="guest"]').first(),
  ).toBeHidden();
});
test('platform admin links sit in the sidebar beside workspace navigation', async ({
  page,
}) => {
  await setupMockedApp(page);
  await page.goto('/console');
  const nav = page.locator('.sidebar-v2__content');
  await expect(nav.getByText('平台管理', { exact: true })).toBeVisible();
  await expect(
    nav.getByRole('link', { name: 'API Keys', exact: true }),
  ).toBeVisible();
  await expect(
    nav.getByRole('link', { name: '模型与供应', exact: true }),
  ).toBeVisible();
  await expect(page.getByRole('button', { name: '平台管理' })).toHaveCount(0);
});
test('members never receive the platform section', async ({ page }) => {
  await setupMockedApp(page, { user: { role: 1 } });
  await page.goto('/console');
  await expect(page.locator('.console-topbar')).toBeVisible();
  const nav = page.locator('.sidebar-v2__content');
  await expect(
    nav.getByRole('link', { name: 'API Keys', exact: true }),
  ).toBeVisible();
  await expect(nav.getByText('平台管理', { exact: true })).toHaveCount(0);
  await expect(
    nav.getByRole('link', { name: '模型与供应', exact: true }),
  ).toHaveCount(0);
});

test('public chrome paints while the cold 404 chunk is held back', async ({
  page,
}) => {
  const manifest: Record<string, { file: string }> = JSON.parse(
    readFileSync('dist/.vite/manifest.json', 'utf8'),
  );
  const file = manifest['src/pages/NotFound/index.tsx'].file;
  let release = () => {};
  const blocked = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(`**/${file}`, async (route) => {
    await blocked;
    await route.continue();
  });
  try {
    await page.goto('/not-a-route', { waitUntil: 'domcontentloaded' });
    await expect(page.locator('.lazu-public-header')).toBeVisible();
    await expect(page.locator('.lazu-status-page__title')).toHaveCount(0);
  } finally {
    release();
  }
  await expect(page.locator('.lazu-status-page__title')).toBeVisible();
});

test('the cold door frame carries its layout before auth CSS arrives', async ({
  page,
}) => {
  let release = () => {};
  const blocked = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(/\/assets\/AuthLayout-.*\.css/, async (route) => {
    await blocked;
    await route.continue();
  });
  await page.route('**/api/auth/oidc/status', (route) =>
    route.fulfill({
      json: {
        success: true,
        data: {
          enabled: false,
          email_code_auth: true,
          password_login: true,
          providers: [],
        },
      },
    }),
  );
  await page.route('**/api/status', (route) =>
    route.fulfill({
      json: { success: true, data: { email_code_auth: true } },
    }),
  );
  try {
    await page.goto('/login', { waitUntil: 'domcontentloaded' });
    // The split and the outline are styled by the global sheet, so the frame
    // is already in place while the door's own stylesheet is still on its way.
    await expect(page.locator('.auth-split')).toHaveCSS('display', 'grid');
    const body = page.locator('.auth-split__body');
    await expect(body).toBeVisible();
    const box = await body.boundingBox();
    expect(box?.width).toBeGreaterThan(300);
  } finally {
    release();
  }
  await expect(page.locator('.auth-column')).toBeVisible();
});

for (const width of [768, 900, 1100, 1280]) {
  test(`Japanese console controls do not collide at ${width}px`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height: 900 });
    await setupMockedApp(page, { language: 'ja' });
    await page.goto('/console/model-ops');
    const account = page.locator('.console-topbar__avatar');
    const search = page.locator('.console-topbar__search');
    const right = page.locator('.console-topbar__right');
    for (const part of [account, search, right])
      await expect(part).toBeVisible();
    const boxes = await Promise.all(
      [account, search, right].map((part) => part.boundingBox()),
    );
    for (let i = 1; i < boxes.length; i++) {
      expect(boxes[i - 1]!.x + boxes[i - 1]!.width).toBeLessThanOrEqual(
        boxes[i]!.x,
      );
    }
    expect(boxes[2]!.x + boxes[2]!.width).toBeLessThanOrEqual(width);
  });
}

test('catalog views share the active price facet and a full filter reset', async ({
  page,
}) => {
  const head = readFileSync('dist/__chrome/head.html', 'utf8');
  await page.route('**/models', (r) =>
    r.fulfill({
      contentType: 'text/html',
      body: `<!doctype html><head>${head}</head>
 <body class="lazu-site"><main class="lazu-plaza" data-catalog data-lane="agent" data-view="list">
 <button data-vendor-chip="a">Maker</button><button data-view-toggle="table">Table</button>
 <button data-lane-toggle="stable">Stable</button><button data-catalog-reset>Reset</button>
 <div data-facet="in"><input type="checkbox" data-facet-value="lt1"></div>
 <table data-view-only="table"><tbody data-rows>
 <tr data-model-row data-vendor="a" data-f-in-agent="lt1" data-f-in-stable="gt5"><td>A</td></tr>
 <tr data-model-row data-vendor="b" data-f-in-agent="lt1" data-f-in-stable="lt1"><td>B</td></tr>
 </tbody></table></main></body>`,
    }),
  );
  await page.goto('/models');
  await page.getByText('Maker').click();
  await page.getByRole('checkbox').check();
  await page.getByText('Table', { exact: true }).click();
  const rows = page.locator('tr:visible');
  await expect(rows).toHaveCount(1);
  await page.getByText('Stable').click();
  await expect(rows).toHaveCount(0);
  await page.getByText('Reset').click();
  await expect(rows).toHaveCount(2);
  await expect(page.getByText('Maker')).toHaveAttribute(
    'aria-pressed',
    'false',
  );
});
