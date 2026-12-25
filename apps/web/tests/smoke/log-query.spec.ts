// @ts-nocheck
import { expect, test } from '@playwright/test';
import { expectRouteReady, setupMockedApp } from './helpers/mock-app';

test('usage log route renders with mocked query results', async ({ page }) => {
  const app = await setupMockedApp(page);
  await page.addInitScript(() => {
    localStorage.setItem(
      'page-console-log-columns-user-v6',
      JSON.stringify({ ip: false }),
    );
  });
  await expectRouteReady(page, '/console/usage?tab=logs');
  await expect(
    page.getByRole('columnheader', { name: '输入 → 输出' }),
  ).toBeVisible();
  await app.expectNoUnexpectedErrors();
});

test('platform-scope admin queries the platform-wide log endpoints', async ({
  page,
}) => {
  const requestedLogPaths: string[] = [];
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
    payloadFor: (url) => {
      const { pathname } = new URL(url);
      if (pathname.startsWith('/api/log')) requestedLogPaths.push(pathname);
      return undefined;
    },
  });
  await expectRouteReady(page, '/console/usage?tab=logs');

  // The admin routes are the genuinely global ones; /api/log/self/* is
  // scoped to the caller and must not be what root sees.
  await expect.poll(() => requestedLogPaths).toContain('/api/log/');
  expect(
    requestedLogPaths.some((path) => path.startsWith('/api/log/self')),
  ).toBe(false);

  await expect(page.getByRole('columnheader', { name: '用户' })).toBeVisible();
  const userCell = page.locator('.logv2-desktop-master .logv2-user').first();
  await expect(userCell).toContainText('admin');
  await expect(userCell).toHaveAttribute('title', '#1');
  await app.expectNoUnexpectedErrors();
});

test('workspace-scope user still queries the self log endpoints', async ({
  page,
}) => {
  const requestedLogPaths: string[] = [];
  const app = await setupMockedApp(page, {
    user: { id: 7, username: 'member', display_name: 'Member', role: 1 },
    payloadFor: (url) => {
      const { pathname } = new URL(url);
      if (pathname.startsWith('/api/log')) requestedLogPaths.push(pathname);
      return undefined;
    },
  });
  await expectRouteReady(page, '/console/usage?tab=logs');

  await expect.poll(() => requestedLogPaths).toContain('/api/log/self/');
  expect(requestedLogPaths).not.toContain('/api/log/');
  await expect(page.getByRole('columnheader', { name: '用户' })).toHaveCount(0);
  await app.expectNoUnexpectedErrors();
});

test('usage user view ranks accounts and drills back into the detail view', async ({
  page,
}) => {
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
    payloadFor: (url) => {
      const { pathname, searchParams } = new URL(url);
      if (pathname !== '/api/data/dashboard') return undefined;
      // The aggregate must not downgrade itself to the caller's own rows.
      expect(searchParams.get('scope')).toBe('platform');
      return {
        success: true,
        message: '',
        data: {
          scope: 'global',
          totals: { amount_microusd: 300000, request_count: 30 },
          by_user: [
            {
              id: 7,
              name: 'grace',
              request_count: 20,
              amount_microusd: 200000,
              prompt_tokens: 1200,
              completion_tokens: 400,
              error_count: 1,
            },
            {
              id: 1,
              name: 'admin',
              request_count: 10,
              amount_microusd: 100000,
              prompt_tokens: 600,
              completion_tokens: 200,
            },
          ],
          time_series: [],
        },
      };
    },
  });
  await expectRouteReady(page, '/console/usage?tab=logs');

  await page.getByRole('button', { name: '用户消费', exact: true }).click();
  await page.keyboard.press('Escape');
  await expect(page).toHaveURL(/view=users/);
  const ranking = page.locator('.logv2-card table').first();
  await expect(ranking.getByText('grace')).toBeVisible();
  await expect(ranking.getByText('5.0%')).toBeVisible();
  await expect(page.getByText(/2 个活跃用户/)).toBeVisible();

  await page
    .getByRole('button', { name: /查看明细/ })
    .first()
    .click();
  await expect(page).not.toHaveURL(/view=users/);
  await expect(page.locator('.logv2-search__chip')).toContainText('grace');
  await app.expectNoUnexpectedErrors();
});

test('usage user ranking carries active group and channel filters', async ({
  page,
}) => {
  const aggregateQueries: URLSearchParams[] = [];
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
    payloadFor: (url) => {
      const parsed = new URL(url);
      if (parsed.pathname === '/api/log/facets')
        return {
          success: true,
          message: '',
          data: {
            channels: [{ id: '1', name: 'OpenAI smoke channel', count: 3 }],
            clients: [],
            keys: [],
            models: [],
            users: [],
          },
        };
      if (parsed.pathname !== '/api/data/dashboard') return undefined;
      aggregateQueries.push(parsed.searchParams);
      return {
        success: true,
        message: '',
        data: { by_user: [], time_series: [], totals: {} },
      };
    },
  });
  await expectRouteReady(page, '/console/usage?tab=logs');

  // Typed channel matching and the lane pill feed the aggregate. The search
  // box offers the text as typed first, then the names it matches.
  await page.locator('.logv2-search__input').fill('c:1');
  await page.getByRole('option', { name: /搜索「1」/ }).click();
  await page.getByRole('button', { name: /^线路/ }).click();
  await page.getByRole('option', { name: '稳定', exact: true }).click();
  await page.getByRole('button', { name: '用户消费', exact: true }).click();
  await page.keyboard.press('Escape');

  await expect
    .poll(() =>
      aggregateQueries.some(
        (query) =>
          query.get('group') === 'stable' && query.get('channel_match') === '1',
      ),
    )
    .toBe(true);
  await app.expectNoUnexpectedErrors();
});

test('usage log deep link fetches a receipt outside the current page', async ({
  page,
}) => {
  // A customer's receipt lookup; an operator's goes to the platform search.
  const app = await setupMockedApp(page, {
    user: { id: 7, username: 'member', display_name: 'Member', role: 1 },
  });
  let requestedReceipt = false;
  await page.route('**/api/log/self/search?**', async (route) => {
    const url = new URL(route.request().url());
    requestedReceipt =
      url.searchParams.get('keyword') === 'req-health-deep-link';
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({
        success: true,
        data: [
          {
            id: 999,
            request_id: 'req-health-deep-link',
            model_name: 'deep-link-model',
            type: 2,
            created_at: 1735689500,
          },
        ],
      }),
    });
  });

  await expectRouteReady(
    page,
    '/console/usage?tab=logs&request=req-health-deep-link',
  );
  await expect(
    page
      .getByLabel('Selected request receipt')
      .getByText('deep-link-model')
      .first(),
  ).toBeVisible();
  expect(requestedReceipt).toBe(true);
  await app.expectNoUnexpectedErrors();
});

test('usage receipt inspector is keyboard accessible and revealed on mobile', async ({
  page,
}) => {
  await page.setViewportSize({ width: 800, height: 900 });
  const app = await setupMockedApp(page);
  await expectRouteReady(page, '/console/usage?tab=logs');

  // The row opens by pointer; its time cell is the keyboard handle and says
  // whether the detail is open.
  const inspectButton = page.locator('tr.logv2-row .logv2-time').first();
  await expect(inspectButton).toHaveAttribute('aria-expanded', 'false');
  await inspectButton.focus();
  await inspectButton.press('Enter');

  const detail = page.getByLabel('Selected request receipt');
  await expect(detail).toBeFocused();
  // The row above already names the model; the detail carries the request
  // id a customer quotes to support.
  await expect(detail).toContainText('req-smoke-usage');
  await expect(page).toHaveURL(/request=req-smoke-usage/);
  await expect
    .poll(async () =>
      detail.evaluate((element) => {
        const rect = element.getBoundingClientRect();
        return rect.top >= 0 && rect.top < window.innerHeight;
      }),
    )
    .toBe(true);

  // The same control closes it again, and the address forgets it, so a
  // refetch does not open it once more.
  await expect(inspectButton).toHaveAttribute('aria-expanded', 'true');
  await inspectButton.click();
  await expect(detail).toHaveCount(0);
  await expect(page).not.toHaveURL(/request=/);
  await page.waitForTimeout(300);
  await expect(detail).toHaveCount(0);
  await app.expectNoUnexpectedErrors();
});

test('opening a request detail does not move the reader', async ({ page }) => {
  const app = await setupMockedApp(page);
  await expectRouteReady(page, '/console/usage?tab=logs');

  // The panel used to render after the table and its pagination and then call
  // scrollIntoView, which threw the reader to the bottom of the page and cost
  // them their position in the list. It now expands under its own row.
  await page.evaluate(() => {
    window.__lazuScrolled = false;
    window.addEventListener('scroll', () => {
      window.__lazuScrolled = true;
    });
  });

  const trigger = page.locator('tr.logv2-row .logv2-time').first();
  const rowBoxBefore = await trigger.boundingBox();
  await trigger.click();

  const detail = page.getByLabel('Selected request receipt');
  await expect(detail).toBeVisible();
  await expect(detail).toBeFocused();

  // The trigger has not moved on screen, and nothing scrolled.
  const rowBoxAfter = await trigger.boundingBox();
  expect(Math.abs((rowBoxAfter?.y ?? 0) - (rowBoxBefore?.y ?? 0))).toBeLessThan(
    2,
  );
  expect(await page.evaluate(() => window.__lazuScrolled)).toBe(false);

  // The detail sits immediately beneath the row it belongs to.
  const adjacent = await detail.evaluate((el) => {
    const detailRow = el.closest('tr');
    const previous = detailRow?.previousElementSibling;
    return previous?.classList.contains('logv2-row') ?? false;
  });
  expect(adjacent).toBe(true);

  await app.expectNoUnexpectedErrors();
});

test('a phone request card opens its detail as a sheet', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const app = await setupMockedApp(page);
  await expectRouteReady(page, '/console/usage?tab=logs');
  const card = page.locator('button.logv2-pcard').first();
  await expect(card).toContainText('Smoke token');
  await card.click();
  const sheet = page.getByRole('dialog');
  await expect(sheet.getByRole('heading', { name: '请求' })).toBeVisible();
  await expect(sheet).toContainText('req-smoke-usage');
  await expect(
    sheet.getByRole('button', { name: /复制 Request ID/ }),
  ).toBeVisible();
  await app.expectNoUnexpectedErrors();
});

test('mobile request log keeps pagination available', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const requestedPages: number[] = [];
  const app = await setupMockedApp(page, {
    user: { id: 7, username: 'member', display_name: 'Member', role: 1 },
    payloadFor: (url) => {
      const requestUrl = new URL(url);
      if (requestUrl.pathname !== '/api/log/self/') return undefined;
      const requestedPage = Number(requestUrl.searchParams.get('p') || 1);
      requestedPages.push(requestedPage);
      return {
        success: true,
        message: '',
        data: {
          items: [
            {
              id: requestedPage,
              request_id: `req-mobile-page-${requestedPage}`,
              username: 'admin',
              token_name: 'Smoke token',
              model_name: `mobile-page-${requestedPage}`,
              prompt_tokens: 12,
              completion_tokens: 24,
              amount_microusd: 36,
              created_at: 1735689600 + requestedPage,
            },
          ],
          page: requestedPage,
          page_size: 10,
          total: 21,
        },
      };
    },
  });
  await expectRouteReady(page, '/console/usage?tab=logs');

  const mobileMaster = page.locator('.logv2-mobile-master');
  await expect(mobileMaster.getByText('mobile-page-1')).toBeVisible();
  await expect(mobileMaster.locator('.logv2-mpager')).toContainText('第 1 页');
  await mobileMaster.getByRole('button', { name: '下一页' }).click();
  await expect(mobileMaster.locator('.logv2-mpager')).toContainText('第 2 页');
  await expect(mobileMaster.getByText('mobile-page-2')).toBeVisible();
  expect(requestedPages).toContain(2);
  await app.expectNoUnexpectedErrors();
});

test('deep links carry their scope into the request the log page sends', async ({
  page,
}) => {
  // The overview's failure notice links with ?type=5 and a model card with
  // ?model=…; both are promises about what the destination shows, so the
  // query the page issues has to carry them.
  const queries: string[] = [];
  const app = await setupMockedApp(page, {
    user: { id: 7, username: 'member', display_name: 'Member', role: 1 },
    payloadFor: (url) => {
      const parsed = new URL(url);
      if (parsed.pathname.startsWith('/api/log/self/'))
        queries.push(parsed.search);
      return undefined;
    },
  });
  await expectRouteReady(
    page,
    '/console/usage?tab=logs&type=5&model=gpt-4o-mini',
  );

  await expect
    .poll(() => queries.some((query) => query.includes('type=5')))
    .toBe(true);
  await expect
    .poll(() =>
      queries.some((query) => query.includes('model_name=gpt-4o-mini')),
    )
    .toBe(true);

  await app.expectNoUnexpectedErrors();
});

test('a log list that stopped counting shows its total as a lower bound', async ({
  page,
}) => {
  const now = Math.floor(Date.now() / 1000);
  const row = {
    id: 1,
    type: 2,
    created_at: now - 60,
    model_name: 'gpt-5.4',
    token_name: 'prod',
    request_id: 'req_capped_count',
    amount_microusd: 1200,
    prompt_tokens: 10,
    completion_tokens: 5,
    content: '',
    other: '{}',
  };
  const app = await setupMockedApp(page, {
    user: { id: 7, username: 'member', display_name: 'Member', role: 1 },
    payloadFor: (url) => {
      if (new URL(url).pathname !== '/api/log/self/') return undefined;
      return {
        data: {
          items: [row],
          page: 1,
          page_size: 10,
          total: 10000,
          total_at_least: true,
        },
        message: '',
        success: true,
      };
    },
  });
  await expectRouteReady(page, '/console/usage?tab=logs');
  await expect(
    page.locator('.logv2-desktop-master .logv2-foot').first(),
  ).toContainText('10,000+ 条');
  await app.expectNoUnexpectedErrors();
});

/** Opens the log at `address`, narrows it with `narrow`, starts one export and
 *  returns the list's last query beside the job the page asked the server for. */
const exportFrom = async (page, address, format, narrow?) => {
  const lists: URLSearchParams[] = [];
  page.on('request', (r) => {
    const url = new URL(r.url());
    if (url.pathname === '/api/log/self/') lists.push(url.searchParams);
  });
  await expectRouteReady(page, '/console/usage?tab=logs&' + address);
  await expect.poll(() => lists.at(-1)?.get('project_id')).toBe('proj_sample');
  await narrow?.(() => lists.at(-1));
  const list = lists.at(-1)!;
  await page.getByRole('button', { name: '导出', exact: true }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByRole('button', { name: format, exact: true }).click();
  const created = page.waitForRequest(
    (r) =>
      new URL(r.url()).pathname === '/api/usage/exports' &&
      r.method() === 'POST',
  );
  await dialog.getByRole('button', { name: '开始导出' }).click();
  return { job: (await created).postDataJSON(), list };
};

for (const [format, expected] of [
  ['CSV', 'csv'],
  ['Excel', 'xlsx'],
]) {
  test(`the ${format} export uses the window, project and filters shown in the list`, async ({
    page,
  }) => {
    await setupMockedApp(page, {
      user: { id: 7, username: 'member', role: 1 },
    });
    const now = Math.floor(Date.now() / 1000);
    const address = new URLSearchParams({
      project_id: 'proj_sample',
      model: 'gpt-5.4',
      key: 'prod',
      start_timestamp: String(now - 90_000),
      end_timestamp: String(now - 86_400),
    });
    const { job, list } = await exportFrom(
      page,
      address,
      format,
      async (last) => {
        await page.getByRole('button', { name: '线路', exact: true }).click();
        await page.getByRole('option', { name: '稳定', exact: true }).click();
        await expect.poll(() => last()?.get('group')).toBe('stable');
      },
    );
    expect(Object.fromEntries(list)).toMatchObject({
      project_id: 'proj_sample',
      model_name: 'gpt-5.4',
      token_name: 'prod',
      group: 'stable',
      start_timestamp: String(now - 90_000),
      end_timestamp: String(now - 86_400),
    });
    expect(job).toMatchObject({
      start_at: now - 90_000,
      end_at: now - 86_400,
      format: expected,
      scope: 'self',
    });
    expect(job.filters).toEqual({
      project_id: 'proj_sample',
      model_name: 'gpt-5.4',
      token_name: 'prod',
      group: 'stable',
    });
  });
}

test('an export keeps the member, Key and rejection the list was opened with', async ({
  page,
}) => {
  await setupMockedApp(page, {
    user: { id: 7, username: 'member', role: 1 },
  });
  const now = Math.floor(Date.now() / 1000);
  const filters = new URLSearchParams({
    project_id: 'proj_sample',
    user_id: 'usr_sample',
    token_id: 'key_sample',
    result: 'rejected',
    reason: 'rate_limit',
    start_timestamp: String(now - 90_000),
    end_timestamp: String(now - 86_400),
  });
  const { job, list } = await exportFrom(page, filters, 'CSV');
  for (const [key, value] of filters) expect(list.get(key)).toBe(value);
  expect(job.filters).toMatchObject({
    project_id: 'proj_sample',
    user_id: 'usr_sample',
    token_id: 'key_sample',
    result: 'rejected',
    reason: 'rate_limit',
  });
  // The dialog names each of them, and none of them is 全部请求.
  const chips = page.getByRole('dialog').locator('.logv3-chip');
  await expect(chips).toHaveCount(4);
  await expect(chips.first()).toContainText('usr_sample');
  // The opening motion once left the time and the filters above the screen.
  await page
    .getByRole('dialog')
    .evaluate((node) =>
      Promise.all(node.getAnimations().map((motion) => motion.finished)),
    );
  await expect(chips.first()).toBeInViewport();
});

test('an operator opens on the platform log until the address asks for self', async ({
  page,
}) => {
  const requestedLogPaths: string[] = [];
  const app = await setupMockedApp(page, {
    payloadFor: (url) => {
      const { pathname } = new URL(url);
      if (pathname.startsWith('/api/log')) requestedLogPaths.push(pathname);
      return undefined;
    },
  });
  // No stored scope: the operator's own project must not narrow the log.
  await expectRouteReady(page, '/console/usage?tab=logs');
  await expect.poll(() => requestedLogPaths).toContain('/api/log/');
  await expect.poll(() => requestedLogPaths).toContain('/api/log/stat');
  await expect(page.locator('.logv2-filter-chip')).toHaveCount(0);
  // Nothing on the page reads the operator's own rows: list, stat, search.
  expect(
    requestedLogPaths.filter((path) => path.startsWith('/api/log/self')),
  ).toEqual([]);

  // The Agent 会话 view opens platform-wide as well.
  requestedLogPaths.length = 0;
  await page.goto('/console/usage?tab=logs&view=sessions');
  await expect.poll(() => requestedLogPaths).toContain('/api/log/sessions');
  expect(
    requestedLogPaths.filter((path) => path.startsWith('/api/log/self')),
  ).toEqual([]);
  await page.goto('/console/usage?tab=logs');

  // The table is as tall as its rows once they arrive.
  const scroll = page.locator('.logv2-desktop-master .logv2-scroll');
  await expect
    .poll(() =>
      scroll.evaluate(
        (node) =>
          node.getBoundingClientRect().height -
          node.querySelector('table')!.getBoundingClientRect().height,
      ),
    )
    .toBeLessThan(4);

  requestedLogPaths.length = 0;
  await page.goto('/console/usage?tab=logs&scope=self');
  await expect.poll(() => requestedLogPaths).toContain('/api/log/self/');
  const scope = page.getByRole('group', { name: '范围' });
  await expect(
    scope.getByRole('button', { name: '仅我自己', exact: true }),
  ).toHaveAttribute('aria-pressed', 'true');
  await scope.getByRole('button', { name: '平台全局', exact: true }).click();
  await expect(page).not.toHaveURL(/scope=self/);

  // 仅我自己 does not stick to the next visit.
  requestedLogPaths.length = 0;
  await page.goto('/console/usage?tab=logs');
  await expect.poll(() => requestedLogPaths).toContain('/api/log/');
  await app.expectNoUnexpectedErrors();
});

test('clearing one filter preserves the independently chosen lane and user view', async ({
  page,
}) => {
  const app = await setupMockedApp(page);
  const lists: URLSearchParams[] = [];
  page.on('request', (request) => {
    const url = new URL(request.url());
    if (url.pathname === '/api/log/') lists.push(url.searchParams);
  });
  await expectRouteReady(
    page,
    '/console/usage?tab=logs&model_name=claude&view=users',
  );
  await page.getByRole('button', { name: '线路', exact: true }).click();
  await page.getByRole('option', { name: '稳定', exact: true }).click();
  const lane = page.getByRole('button', { name: '清除线路：稳定' });
  await expect(lane).toBeVisible();
  const model = page.getByRole('button', { name: '清除模型：claude' });
  await model.click();
  await expect(model).toHaveCount(0);
  await expect
    .poll(() => {
      const last = lists.at(-1);
      return [last?.get('group'), last?.get('model_name') || ''];
    })
    .toEqual(['stable', '']);
  await expect(lane).toBeVisible();
  await expect(page).toHaveURL(/view=users/);
  await page.getByRole('button', { name: '请求记录', exact: true }).click();
  await expect(page).not.toHaveURL(/view=users/);
  await expect(lane).toBeVisible();
  await lane.click();
  await expect(lane).toHaveCount(0);
  await expect(
    page.getByRole('button', { name: '线路', exact: true }),
  ).toBeVisible();
  await app.expectNoUnexpectedErrors();
});
