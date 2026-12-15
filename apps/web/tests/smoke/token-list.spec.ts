// @ts-nocheck
import { expect, test } from '@playwright/test';
import { expectRouteReady, setupMockedApp } from './helpers/mock-app';

/** Each row ends in one ⋯ menu; this opens it and picks an item. */
async function rowAction(page, name, item) {
  await page
    .getByRole('button', { name: `${name} 的更多操作` })
    .first()
    .click();
  await page.getByRole('menuitem', { name: item, exact: true }).click();
}

test('token management route renders with mocked token data', async ({
  page,
}) => {
  const app = await setupMockedApp(page);
  await expectRouteReady(page, '/console/token');
  // 已用 / 额度 reads the period cap first, with its period as a pill; a Key
  // with no budget reads 不限 and has no bar.
  const capped = page
    .locator('tbody tr', {
      has: page.locator('.tok-keyname__text', { hasText: /^Smoke token$/ }),
    })
    .locator('.tok-q');
  await expect(capped.locator('.tok-q__used')).toHaveText('$1.40');
  await expect(capped.locator('.tok-q__total')).toHaveText('/ $20');
  await expect(capped.locator('.tok-pill')).toHaveText('每天');
  await expect(capped.locator('.tok-q__bar')).toBeVisible();
  const open = page.locator('.tok-q.tok-q--open').first();
  await expect(open.locator('.tok-q__used')).toHaveText('$2.50');
  await expect(open.locator('.tok-q__total')).toHaveText('/ 不限');
  await expect(open.locator('.tok-q__bar')).toHaveCount(0);
  await expect(page.locator('.tok-count')).toHaveText('2 把 Key');
  await app.expectNoUnexpectedErrors();
});

for (const role of ['owner', 'member']) {
  test(`shared text limits follow the payer for a project ${role}`, async ({
    page,
  }) => {
    const app = await setupMockedApp(page, {
      consoleScope: 'workspace:p_home',
      user: {
        id: 'usr_tester',
        role: 1,
        features: { projects: true },
        projects: [
          {
            id: 'p_home',
            name: 'Home',
            is_default: role === 'owner',
            role,
            status: 'active',
            owner: { id: 'usr_owner', username: 'owner' },
            member_count: 2,
            upgraded_at: 1788566400,
          },
        ],
        text_limits: { concurrency: 60, rpm: 2000, burst: 100 },
      },
    });
    await expectRouteReady(page, '/console/token');
    await expect(page.locator('.pj-keys-page')).toBeVisible();
    await expect(page.locator('.tok-capacity')).toHaveCount(
      role === 'owner' ? 1 : 0,
    );
    await app.expectNoUnexpectedErrors();
  });
}

test('personal accounts can check text capacity and request an increase', async ({
  page,
}, testInfo) => {
  const status = { active: 12, waiting: 0, started_this_minute: 350 };
  const app = await setupMockedApp(page, {
    user: {
      text_limits: { concurrency: 60, rpm: 2000, burst: 100 },
      text_status: status,
    },
  });
  await expectRouteReady(page, '/console/token');
  const capacity = page.locator('.tok-capacity');
  await expect(capacity).toContainText('60 并发');
  await expect(capacity).toContainText('12 个处理中');
  await expect(capacity.getByRole('link')).toHaveAttribute(
    'href',
    /^mailto:.+\?subject=/,
  );
  status.active = 60;
  status.waiting = 7;
  await capacity.getByRole('button', { name: '刷新账户用量' }).click();
  await expect(capacity).toContainText('7 个排队');
  await page.screenshot({
    animations: 'disabled',
    path: testInfo.outputPath('keys.png'),
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(capacity.getByRole('link')).toBeInViewport();
  await page.screenshot({
    animations: 'disabled',
    path: testInfo.outputPath('keys-mobile.png'),
  });
  await app.expectNoUnexpectedErrors();
});

test('token editor remains dismissible while token details load', async ({
  page,
}) => {
  const app = await setupMockedApp(page, {
    payloadFor: async (url) => {
      if (new URL(url).pathname === '/api/token/1') {
        await new Promise((resolve) => setTimeout(resolve, 1_000));
        return {
          success: true,
          message: '',
          data: {
            id: 1,
            name: 'Smoke token',
            key: 'sk-smoke',
            status: 1,
          },
        };
      }
      return undefined;
    },
  });
  await expectRouteReady(page, '/console/token');

  await rowAction(page, 'Smoke token', '编辑');
  const modal = page.locator('.lazu-modal-content');
  await expect(modal).toBeVisible();
  await expect(modal.locator('.lazu-modal-close')).toBeEnabled();
  await page.keyboard.press('Escape');
  await expect(modal).toHaveCount(0);
  await app.expectNoUnexpectedErrors();
});

test('a phone lists one card per key with its key, scope and spend', async ({
  page,
}) => {
  const app = await setupMockedApp(page);
  await expectRouteReady(page, '/console/token');
  await expect(page.getByRole('columnheader', { name: '密钥' })).toBeVisible();

  await page.setViewportSize({ width: 390, height: 844 });
  await page.reload({ waitUntil: 'domcontentloaded' });
  const card = page.locator('.tok-card').first();
  await expect(card).toContainText('Smoke token');
  await expect(card.locator('.tok-key')).toBeVisible();
  await expect(card).toContainText('全部模型');
  await expect(card).toContainText('$1.40');
  await app.expectNoUnexpectedErrors();
});

test('column visibility stays hidden while the table uses mobile cards', async ({
  page,
}) => {
  await page.setViewportSize({ width: 700, height: 844 });
  const app = await setupMockedApp(page);
  await expectRouteReady(page, '/console/token');

  await expect(page.getByRole('button', { name: /列|Columns/ })).toBeHidden();
  await app.expectNoUnexpectedErrors();
});

test('selecting the page never keeps a key the search has hidden', async ({
  page,
}) => {
  const enabled = {
    id: 1,
    name: 'Enabled token',
    key: 'sk-enabled',
    status: 1,
    unlimited_quota: true,
    used_quota: 0,
    remain_quota: 0,
    created_time: 1735689600,
  };
  const other = { ...enabled, id: 2, name: 'Other token', key: 'sk-other' };
  const app = await setupMockedApp(page, {
    payloadFor: (url) => {
      const requestUrl = new URL(url);
      if (
        !['/api/token', '/api/token/', '/api/token/search'].includes(
          requestUrl.pathname,
        )
      )
        return undefined;
      const keyword = requestUrl.searchParams.get('keyword') || '';
      const items = [enabled, other].filter((item) =>
        item.name.toLowerCase().includes(keyword.toLowerCase()),
      );
      // The search answers a bare list; the plain list answers a page.
      return {
        success: true,
        message: '',
        data:
          requestUrl.pathname === '/api/token/search'
            ? items
            : { items, page: 1, page_size: 10, total: items.length },
      };
    },
  });
  await expectRouteReady(page, '/console/token');

  await page.getByRole('checkbox', { name: /选择当前页/ }).click();
  await expect(page.locator('.tok-selection__count')).toHaveText('已选 2 把');
  await page.getByRole('button', { name: '取消选择', exact: true }).click();

  await page.getByRole('textbox', { name: '关键词' }).fill('Other');
  await expect(page.getByRole('row', { name: /Enabled token/ })).toHaveCount(0);
  await page.getByRole('checkbox', { name: /选择当前页/ }).click();
  await expect(page.locator('.tok-selection__count')).toHaveText('已选 1 把');
  await app.expectNoUnexpectedErrors();
});

function recordDeletes(deletes) {
  return (url, request) => {
    if (request.method() === 'DELETE') {
      deletes.push(new URL(url).pathname);
      return { success: true, message: '', data: null };
    }
    return undefined;
  };
}

test('deleting a key waits out the undo countdown before sending', async ({
  page,
}) => {
  const deletes = [];
  await page.clock.install();
  const app = await setupMockedApp(page, {
    payloadFor: recordDeletes(deletes),
  });
  await expectRouteReady(page, '/console/token');

  // 撤销 inside the countdown: the row comes back and nothing is sent.
  await rowAction(page, 'Smoke token', '删除');
  await expect(page.locator('.is-undo-pending').first()).toBeVisible();
  await expect(page.locator('.lazu-undo-toast')).toContainText(
    '已删除 Smoke token',
  );
  await page.getByRole('button', { name: '撤销', exact: true }).click();
  await expect(page.locator('.is-undo-pending')).toHaveCount(0);
  await page.clock.runFor(12_000);
  expect(deletes).toHaveLength(0);

  // Left alone, the countdown ends and the deletion goes out once.
  await rowAction(page, 'Smoke token', '删除');
  await page.clock.runFor(11_000);
  await expect.poll(() => deletes.length).toBe(1);
  expect(deletes[0]).toMatch(/\/api\/token\/1\/?$/);
  await page.clock.runFor(12_000);
  expect(deletes).toHaveLength(1);
  await app.expectNoUnexpectedErrors();
});
