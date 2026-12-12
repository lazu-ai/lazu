import { expect, test, type Page } from '@playwright/test';
import {
  catalogFromPricingRows,
  expectRouteReady,
  setupMockedApp,
} from './helpers/mock-app';

/** The catalog rows the dialog reads, with the lane shapes that decide what a
 *  model's lane control may offer:
 *  - claude-fable-5-1: an agent lane anyone can use.
 *  - gpt-6-astra / gpt-5.6-luna: an agent lane only Codex may use.
 *  - gemini-flash-3.8: no agent lane at all. */
const models = [
  {
    model_name: 'gemini-flash-3.8',
    vendor_id: 3,
    supported_endpoint_types: ['gemini', 'openai'],
    input_per_mtok: 0.75,
    output_per_mtok: 3.75,
    lanes: [
      {
        channel_group: 'stable',
        available: true,
        input_per_mtok: 0.75,
        output_per_mtok: 3.75,
      },
    ],
  },
  {
    model_name: 'claude-fable-5-1',
    vendor_id: 1,
    supported_endpoint_types: ['anthropic'],
    input_per_mtok: 5,
    output_per_mtok: 25,
    lanes: [
      {
        channel_group: 'stable',
        available: true,
        input_per_mtok: 5,
        output_per_mtok: 25,
      },
      {
        channel_group: 'agent',
        available: true,
        input_per_mtok: 0.9,
        output_per_mtok: 4.5,
      },
    ],
  },
  {
    model_name: 'gpt-6-astra',
    vendor_id: 2,
    supported_endpoint_types: ['openai', 'openai-response'],
    input_per_mtok: 10,
    output_per_mtok: 50,
    lanes: [
      {
        channel_group: 'stable',
        available: true,
        input_per_mtok: 10,
        output_per_mtok: 50,
      },
      {
        channel_group: 'agent',
        available: true,
        client_only: 'codex',
        input_per_mtok: 1.8,
        output_per_mtok: 9,
      },
    ],
  },
  {
    model_name: 'gpt-5.6-luna',
    vendor_id: 2,
    supported_endpoint_types: ['openai', 'openai-response'],
    input_per_mtok: 0.2,
    output_per_mtok: 1.2,
    lanes: [
      {
        channel_group: 'stable',
        available: true,
        input_per_mtok: 0.2,
        output_per_mtok: 1.2,
      },
      {
        channel_group: 'agent',
        available: true,
        client_only: 'codex',
        input_per_mtok: 0.036,
        output_per_mtok: 0.216,
      },
    ],
  },
];

async function setupConnection(
  page: Page,
  empty = false,
  chatURL?: string,
  access?: { secret_available: boolean; can_reveal_key: boolean },
  record: Record<string, unknown> = {},
) {
  await setupMockedApp(page, {
    status: { chats: chatURL ? [{ Chat: chatURL }] : [] },
    payloadFor: (url: string) => {
      const path = new URL(url).pathname;
      if (path === '/api/user/models/catalog')
        return catalogFromPricingRows(empty ? [] : models, [
          { id: 1, name: 'Anthropic' },
          { id: 2, name: 'OpenAI' },
          { id: 3, name: 'Google' },
        ]);
      if (path.endsWith('/reveal'))
        return { success: true, data: { key: 'sk-fake-connection' } };
      if (path === '/api/token/')
        return {
          success: true,
          data: {
            items: [
              {
                id: 1,
                name: 'Connection regression',
                product: 'claude-code',
                key: 'sk-fake',
                status: 1,
                status_code: 1,
                version: 7,
                expired_time: -1,
                remain_quota: 1000000,
                secret_available: true,
                can_reveal_key: true,
                vendor_groups: {},
                model_lanes: {},
                capabilities: { can_update: true },
                ...access,
                ...record,
              },
            ],
            total: 1,
            page: 1,
            page_size: 10,
          },
        };
      return undefined;
    },
  });
  await expectRouteReady(page, '/console/token');
  if (access) return;
  await page.locator('.tok-rowmore').first().click();
  await page.getByRole('menuitem', { name: '接入', exact: true }).click();
  await expect(page.locator('.tok-connect')).toBeVisible();
}

test('each model slot carries its own lane, and only where there is one', async ({
  page,
}) => {
  await setupConnection(page);
  const dialog = page.locator('.tok-connect');
  const slot = (id: string) =>
    dialog.locator(`.tok-connect__field:has(#${id}-label)`);

  // The default model is Anthropic's, whose agent lane takes any client: both
  // sides of the switch are live and both quote their own rate.
  const main = slot('tok-connect-model');
  await expect(main.getByRole('radio', { name: /稳定/ })).toHaveAttribute(
    'aria-checked',
    'true',
  );
  await expect(main.getByRole('radio', { name: /Agent/ })).toContainText(
    '$0.9 / $4.5',
  );
  await main.getByRole('radio', { name: /Agent/ }).click();
  await expect(main.getByRole('radio', { name: /Agent/ })).toHaveAttribute(
    'aria-checked',
    'true',
  );

  // The flagship slot holds an OpenAI model whose agent lane is Codex-only.
  // Claude Code cannot reach it, so the price shows and the switch does not.
  const opus = slot('tok-connect-opus');
  await opus.getByRole('button', { name: /gpt-6-astra|claude|gemini/ }).click();
  await page
    .getByRole('option', { name: /gpt-6-astra/ })
    .first()
    .click();
  await expect(opus.getByRole('radio', { name: /Agent/ })).toBeDisabled();
  await expect(opus).toContainText('Agent 专线只接受 Codex 客户端');
  await expect(opus.getByRole('radio', { name: /Agent/ })).toContainText(
    '$1.8 / $9',
  );

  // A model with no agent lane says so in one line instead of a dead switch.
  const light = slot('tok-connect-light');
  await light.getByRole('button', { name: /claude|gemini|gpt/ }).click();
  await page
    .getByRole('option', { name: /gemini-flash-3\.8/ })
    .first()
    .click();
  await expect(light.getByRole('radio')).toHaveCount(0);
  await expect(light).toContainText('仅稳定线路');

  // Lanes belong to models, so one slot's choice never moves another's.
  await expect(main.getByRole('radio', { name: /Agent/ })).toHaveAttribute(
    'aria-checked',
    'true',
  );
});

test('a lane the Key kept but this tool cannot use warns instead of hiding', async ({
  page,
}) => {
  // The Key routes gpt-6-astra on the agent lane, which only Codex reaches.
  // Claude Code has to say the request would be refused rather than quietly
  // showing a lane that works — that silence is what made a whole afternoon of
  // 404s look like a gateway fault.
  await setupConnection(page, false, undefined, undefined, {
    model_lanes: { 'gpt-6-astra': 'agent' },
  });
  const dialog = page.locator('.tok-connect');
  const opus = dialog.locator(
    '.tok-connect__field:has(#tok-connect-opus-label)',
  );
  await opus.getByRole('button', { name: /gpt|claude|gemini/ }).click();
  await page
    .getByRole('option', { name: /gpt-6-astra/ })
    .first()
    .click();
  await expect(opus.getByRole('radio', { name: /Agent/ })).toHaveAttribute(
    'aria-checked',
    'true',
  );
  await expect(opus).toContainText('这个工具的请求会被拒绝，请改为稳定');

  // The same model in Codex is simply usable.
  await dialog.getByRole('button', { name: 'Codex CLI', exact: true }).click();
  await expect(dialog).not.toContainText('这个工具的请求会被拒绝');
});

test('a tool with no model field lists the lanes on the Key instead', async ({
  page,
}) => {
  await setupConnection(page);
  const dialog = page.locator('.tok-connect');
  await dialog
    .getByRole('button', { name: 'Cherry Studio', exact: true })
    .click();
  const rows = dialog.locator('.tok-model__row');
  // Only models with a lane worth choosing are listed.
  await expect(rows.filter({ hasText: 'claude-fable-5-1' })).toHaveCount(1);
  await expect(rows.filter({ hasText: 'gemini-flash-3.8' })).toHaveCount(0);
  await expect(dialog.locator('.tok-model__group-head').first()).toContainText(
    '厂商默认',
  );
});

test('empty model catalog blocks chat configuration and import', async ({
  page,
}) => {
  await setupConnection(page, true);
  const dialog = page.locator('.tok-connect');
  for (const name of ['Cherry Studio', 'OpenCat', 'LobeChat']) {
    await dialog.getByRole('button', { name, exact: true }).click();
    await expect(
      dialog.locator('.tok-modal-foot .lazu-button--primary'),
    ).toBeDisabled();
    const quick = dialog.locator('.tok-connect__quick button');
    if (await quick.count()) await expect(quick).toBeDisabled();
  }
});

for (const viewport of [
  { width: 1280, height: 720 },
  { width: 390, height: 844 },
]) {
  test(`connection actions stay visible at ${viewport.width}px`, async ({
    page,
  }) => {
    await page.setViewportSize(viewport);
    await setupConnection(page);
    const dialog = page.locator('.tok-connect');
    const footer = dialog.locator('.tok-modal-foot');
    // On a phone the dialog slides up as a sheet; measure once it has landed.
    await expect
      .poll(async () => {
        const box = await footer.boundingBox();
        return box ? box.y + box.height : Infinity;
      })
      .toBeLessThanOrEqual(viewport.height);
    await expect(footer.getByRole('button').last()).toBeInViewport();
    if (viewport.width < 760) {
      await expect(dialog.locator('.tok-connect__rail')).toBeHidden();
      await expect(dialog.locator('.tok-connect__mobile-tool')).toBeVisible();
    }
    await page.screenshot({
      animations: 'disabled',
      path: `../../.local-results/pr228-review/fixed-connect-${viewport.width}.png`,
    });
  });
}

test('connection saves only changed fields with the opened version', async ({
  page,
}) => {
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write']);
  await setupConnection(page);
  const requestPromise = page.waitForRequest(
    (request) =>
      request.method() === 'PUT' && request.url().includes('connect_only=true'),
  );
  await page
    .locator('.tok-connect .tok-connect__field:has(#tok-connect-model-label)')
    .getByRole('radio', { name: /Agent/ })
    .click();
  await page
    .locator('.tok-connect .tok-modal-foot')
    .getByRole('button', { name: '复制并完成' })
    .click();
  const request = await requestPromise;
  expect(request.postDataJSON()).toEqual({
    id: 1,
    expected_version: 7,
    // Only the model that was moved is pinned; the rest keep reading their
    // vendor default rather than being frozen at today's value.
    model_lanes: { 'claude-fable-5-1': 'agent' },
  });
  await expect(page.locator('.tok-connect')).toHaveCount(0);
});

test('default create form fits a laptop viewport and keeps 580px width on scope expand', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 720 });
  await setupConnection(page);
  await page.keyboard.press('Escape');
  await page.getByRole('button', { name: '+ 创建 Key', exact: true }).click();
  const modal = page.locator('.tok-create-modal');
  await expect(
    modal.getByRole('button', { name: '创建并接入', exact: true }),
  ).toBeInViewport();
  await expect(modal.locator('#token-quota')).toHaveValue('100');
  await expect(
    modal.getByRole('button', { name: '$100', exact: true }),
  ).toHaveAttribute('aria-pressed', 'true');
  await expect(
    modal.getByRole('button', { name: '$10', exact: true }),
  ).toBeVisible();
  await expect(
    modal.getByRole('button', { name: '不限', exact: true }),
  ).toBeVisible();

  await expect
    .poll(async () => Math.round((await modal.boundingBox())?.width ?? 0))
    .toBe(580);
  const box = await modal.boundingBox();
  if (!box) throw new Error('create dialog has no box');
  expect(box.y).toBeGreaterThanOrEqual(0);
  expect(box.y + box.height).toBeLessThanOrEqual(720 + 1);
  const more = modal.locator('[aria-controls="token-create-advanced"]');
  await more.scrollIntoViewIfNeeded();
  await expect(more).toBeInViewport();

  await modal.getByRole('switch', { name: '模型范围' }).click();
  await expect(modal.locator('.tok-scope3')).toBeVisible();
  const expandedBox = await modal.boundingBox();
  expect(Math.round(expandedBox!.width)).toBe(580);
});

/* The chat entry point was one item of the row's "…" menu, and that menu is
 * gone: copying a Key lives on the key cell, disabling on the batch bar, and
 * the row ends in 接入 · 编辑 · delete. The tests that guarded the menu's
 * chat item guarded a surface that no longer exists. The link builder and its
 * key-safety rules are still covered by chatTemplate.test.ts, so the moment
 * chat gets an entry point again, its safety is already asserted. */

/* 可用模型 is off by default (every model). Switching it on ticks every model;
 * unticking takes one away. It reaches the server as `*` followed by the
 * excluded names, so models added later stay usable. */
test('unticking a model sends the everything-except scope', async ({
  page,
}) => {
  await setupConnection(page);
  await page.keyboard.press('Escape');
  await page.getByRole('button', { name: '+ 创建 Key', exact: true }).click();
  const modal = page.locator('.tok-create-modal');
  await modal.locator('#token-name').fill('Except scope');
  await modal.getByRole('switch', { name: '模型范围' }).click();
  const scope = modal.locator('.tok-scope3');
  await scope.getByRole('searchbox', { name: '搜索模型' }).fill('gpt-6-astra');
  const astra = scope.getByRole('checkbox', { name: 'gpt-6-astra' });
  await expect(astra).toBeChecked();
  await astra.click();
  await expect(astra).not.toBeChecked();

  const requestPromise = page.waitForRequest(
    (request) =>
      request.method() === 'POST' &&
      new URL(request.url()).pathname === '/api/token/',
  );
  await modal.getByRole('button', { name: '创建并接入', exact: true }).click();
  const payload = (await requestPromise).postDataJSON();
  expect(payload.model_limits_enabled).toBe(true);
  expect(payload.model_limits).toBe('*,-gpt-6-astra');
  expect(payload.model_scope_vendors ?? []).toEqual([]);
});

/* Switched on with nothing unticked is every model, saved as off; unticking
 * every model is the one state that must not save. */
for (const untickAll of [false, true]) {
  test(`switched-on scope ${untickAll ? 'with no model left blocks saving' : 'with every model saves as all'}`, async ({
    page,
  }) => {
    await setupConnection(page);
    await page.keyboard.press('Escape');
    await page.getByRole('button', { name: '+ 创建 Key', exact: true }).click();
    const modal = page.locator('.tok-create-modal');
    await modal.locator('#token-name').fill('Scope regression');
    await modal.getByRole('switch', { name: '模型范围' }).click();
    const scope = modal.locator('.tok-scope3');
    const create = modal.getByRole('button', {
      name: '创建并接入',
      exact: true,
    });
    const writes: string[] = [];
    page.on('request', (request) => {
      if (
        request.method() === 'POST' &&
        new URL(request.url()).pathname === '/api/token/'
      )
        writes.push(request.postData() || '');
    });

    if (untickAll) {
      // Untick every model, maker by maker.
      const makers = scope.locator('.tok-scope3__maker');
      const count = await makers.count();
      for (let index = 0; index < count; index += 1) {
        await makers.nth(index).click();
        const ticked = scope.locator(
          '.tok-scope3__models [role="checkbox"][aria-checked="true"]',
        );
        while ((await ticked.count()) > 0) await ticked.first().click();
      }
      await create.click();
      await expect(scope.getByRole('alert')).toBeVisible();
      expect(writes).toHaveLength(0);
      return;
    }

    const requestPromise = page.waitForRequest(
      (request) =>
        request.method() === 'POST' &&
        new URL(request.url()).pathname === '/api/token/',
    );
    await create.click();
    const payload = (await requestPromise).postDataJSON();
    expect(payload.model_limits_enabled).toBe(false);
    expect(payload.model_limits).toBe('');
  });
}

test('external import keeps the dialog open and retries without stale saves', async ({
  page,
}) => {
  await setupConnection(page);
  const writes: Array<{
    expected_version: number;
    product?: string;
    model_lanes?: Record<string, string>;
  }> = [];
  let saved = { product: 'claude-code', model_lanes: {}, version: 7 };
  await page.route('**/api/token/?connect_only=true', async (route) => {
    const body = route.request().postDataJSON();
    writes.push(body);
    expect(body.expected_version).toBe(saved.version);
    saved = { ...saved, ...body, version: saved.version + 1 };
    await route.fulfill({ json: { success: true, data: saved } });
  });
  const dialog = page.locator('.tok-connect');
  await dialog.getByRole('button', { name: 'Codex CLI', exact: true }).click();
  await dialog
    .getByRole('button', { name: '在 CC Switch 里导入', exact: true })
    .click();
  const retry = dialog.getByRole('button', {
    name: '重新发送导入',
    exact: true,
  });
  await expect(retry).toBeEnabled();
  await expect(
    dialog.getByText('请在 CC Switch 中确认导入。', { exact: false }),
  ).toBeVisible();
  expect(writes).toHaveLength(1);
  await retry.click();
  await expect(dialog).toBeVisible();
  expect(writes).toHaveLength(1);
  await page.screenshot({
    path: '../../.local-results/screenshots/ccswitch-retry-desktop.png',
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(retry).toBeInViewport();
  await expect(dialog.locator('.tok-modal-foot')).toBeInViewport();
  await page.screenshot({
    path: '../../.local-results/screenshots/ccswitch-retry-mobile.png',
  });
  await page.setViewportSize({ width: 1280, height: 720 });

  await dialog
    .getByRole('button', { name: 'Claude Code', exact: true })
    .click();
  await dialog
    .getByRole('button', { name: '在 CC Switch 里导入', exact: true })
    .click();
  await expect(retry).toBeEnabled();
  expect(writes).toHaveLength(2);
  expect(writes[1]).toMatchObject({
    expected_version: 8,
    product: 'claude-code',
  });
  await page.keyboard.press('Escape');
  await page.locator('.tok-rowmore').first().click();
  await page.getByRole('menuitem', { name: '接入', exact: true }).click();
  await expect(
    dialog.getByRole('button', { name: '在 CC Switch 里导入', exact: true }),
  ).toBeVisible();
});
