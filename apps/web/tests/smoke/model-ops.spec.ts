// @ts-nocheck
import { expect, test } from '@playwright/test';
import { expectRouteReady, setupMockedApp, fail } from './helpers/mock-app';

/* 模型与供应: a 渠道 tab (channels grouped by upstream) and a 模型 tab (one
   row per model with each lane's price and routes), plus the channel, model
   and 待同步 dialogs. The key-reveal path, the admin-only guard and the
   no-$0-listing guard still have to hold. */

const modelRow = (page, name) =>
  page.locator('.mo-table tbody tr', { hasText: name }).first();

const openModel = async (page, name) => {
  await modelRow(page, name).getByRole('button', { name: '编辑' }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog).toContainText(name);
  return dialog;
};

test('模型 tab fetches a channel count without loading the channel ledger', async ({
  page,
}) => {
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
  });
  const listRequests: string[] = [];
  page.on('request', (request) => {
    if (new URL(request.url()).pathname === '/api/model_ops/sources') {
      listRequests.push(request.url());
    }
  });
  const count = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === '/api/model_ops/sources/count' &&
      response.ok(),
  );
  await expectRouteReady(page, '/console/model-ops');
  await count;
  expect(listRequests).toEqual([]);
  await app.expectNoUnexpectedErrors();
});

test('模型 tab shows each lane as a share of the list price with its routes', async ({
  page,
}) => {
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
  });
  await expectRouteReady(page, '/console/model-ops');

  await expect(
    page.getByRole('columnheader', { name: '稳定 · 售价 / 路由' }),
  ).toBeVisible();
  await expect(
    page.getByRole('columnheader', { name: 'Agent · 售价 / 路由' }),
  ).toBeVisible();

  const row = modelRow(page, 'gpt-4o-mini');
  await expect(row).toBeVisible();
  // Routes are counted in words, never by colour alone.
  await expect(row).toContainText('主用');
  await expect(row).toContainText('官价');

  const dialog = await openModel(page, 'gpt-4o-mini');
  await expect(dialog.getByRole('region', { name: '稳定' })).toBeVisible();
  await expect(dialog.getByRole('region', { name: 'Agent' })).toBeVisible();
  await expect(dialog).toContainText('稳定 · 路由');
  await expect(dialog).toContainText('OpenAI smoke channel');
  const infoToggle = dialog.getByRole('button', { name: /模型资料/ });
  await expect(infoToggle).toHaveAttribute('aria-expanded', 'true');
  await infoToggle.click();
  await expect(infoToggle).toHaveAttribute('aria-expanded', 'false');
  await infoToggle.click();
  await expect(infoToggle).toHaveAttribute('aria-expanded', 'true');

  await app.expectNoUnexpectedErrors();
});

test('上架 stays off with a stated reason when no lane has a price', async ({
  page,
}) => {
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
  });
  await expectRouteReady(page, '/console/model-ops');

  const dialog = await openModel(page, 'gemini-image-4');
  const listed = dialog.getByRole('switch');
  await expect(listed).toBeDisabled();
  await expect(dialog).toContainText('上架后请求会按 $0 计费');

  await app.expectNoUnexpectedErrors();
});

test('上架 stays off when the priced stable lane has no enabled channel', async ({
  page,
}) => {
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
  });
  await expectRouteReady(page, '/console/model-ops');

  const dialog = await openModel(page, 'priced-without-stable-pool');
  await expect(dialog.getByRole('switch')).toBeDisabled();
  await expect(dialog).toContainText('没有可接流量的渠道');

  await app.expectNoUnexpectedErrors();
});

test('listing and shares exclude stopped, observing and disabled routes', async ({
  page,
}) => {
  const route = (id, name, weight, role = 'primary', status = 1) => ({
    channel_id: id,
    name,
    lane: 'stable',
    weight,
    role,
    priority: 1,
    enabled: true,
    channel_status: status,
    health: { request_count: 0 },
  });
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
    payloadFor: (url) =>
      new URL(url).pathname === '/api/model_ops/pools'
        ? {
            success: true,
            data: {
              items: {
                'priced-without-stable-pool': {
                  stable: [
                    route('1', 'Stopped', 0),
                    route('2', 'Observing', 40, 'inventory'),
                  ],
                },
                'gpt-4o-mini': {
                  stable: [
                    route('1', 'Primary A', 60),
                    route('2', 'Primary B', 40),
                    route('3', 'Disabled', 100, 'primary', 2),
                  ],
                },
              },
            },
          }
        : undefined,
  });
  await expectRouteReady(page, '/console/model-ops');
  const blocked = modelRow(page, 'priced-without-stable-pool');
  await expect(blocked).toContainText('停止分流 1');
  await expect(blocked).toContainText('观察中 1');
  await expect(blocked).not.toContainText('主用');
  const blockedDialog = await openModel(page, 'priced-without-stable-pool');
  await expect(blockedDialog.getByRole('switch')).toBeDisabled();
  await page.keyboard.press('Escape');
  await expect(blockedDialog).not.toBeVisible();

  const dialog = await openModel(page, 'gpt-4o-mini');
  await expect(dialog.getByLabel('Primary A 占比')).toHaveValue('60');
  await expect(dialog.getByLabel('Primary B 占比')).toHaveValue('40');
  await expect(dialog.getByLabel('Disabled 占比')).toHaveCount(0);
  await expect(
    dialog.locator('.md-route', { hasText: 'Disabled' }),
  ).toContainText('已停用');
  await test.info().attach('route-shares', {
    body: await page.screenshot({ animations: 'disabled' }),
    contentType: 'image/png',
  });
  await app.expectNoUnexpectedErrors();
});

test('a price change is confirmed first, then saved in one request', async ({
  page,
}) => {
  const requests = [];
  page.on('request', (request) => {
    const pathname = new URL(request.url()).pathname;
    if (
      request.method() !== 'GET' &&
      [
        '/api/model_ops/models/tier_config',
        '/api/model_ops/pool_weight',
        '/api/pricing/sell_prices',
      ].includes(pathname)
    ) {
      requests.push({ pathname, payload: request.postDataJSON() });
    }
  });
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
  });
  await expectRouteReady(page, '/console/model-ops');

  const dialog = await openModel(page, 'gpt-4o-mini');
  // The mock has no list price, so the lane is priced in dollars.
  const stable = dialog.getByRole('region', { name: '稳定' });
  await expect(stable.getByRole('radio', { name: '固定价' })).toBeChecked();
  await expect(stable.getByRole('radio', { name: '按官价' })).toBeDisabled();
  await stable.getByRole('textbox', { name: '输入', exact: true }).fill('0.16');
  await stable.getByRole('button', { name: '更多价格' }).click();
  await stable.getByRole('combobox', { name: '长上下文' }).click();
  await page.getByRole('option', { name: '自定义长上下文价格' }).click();
  await stable
    .getByRole('textbox', { name: '输入 token 阈值（留空关闭）' })
    .fill('200000');
  await stable
    .getByRole('textbox', { name: '输入 $/M', exact: true })
    .fill('0.32');
  await test.info().attach('long-context-price-editor', {
    body: await dialog.screenshot(),
    contentType: 'image/png',
  });
  await dialog.getByRole('button', { name: '保存', exact: true }).click();

  expect(requests).toHaveLength(0);
  await expect(page.getByText('200000', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: '确认保存' }).click();
  await expect.poll(() => requests.length).toBe(1);
  expect(requests[0].pathname).toBe('/api/model_ops/models/tier_config');
  expect(requests[0].payload).toMatchObject({ model: 'gpt-4o-mini' });
  expect(requests[0].payload.tiers).toEqual(
    expect.arrayContaining([
      expect.objectContaining({
        lane: 'stable',
        price: expect.objectContaining({
          context_tier_threshold: 200000,
          context_tier_input_per_mtok: 0.32,
        }),
      }),
    ]),
  );
  await app.expectNoUnexpectedErrors();
});

test('a model route can save zero and a canceled toggle keeps its weight', async ({
  page,
}) => {
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
  });
  await expectRouteReady(page, '/console/model-ops');
  const dialog = await openModel(page, 'gpt-4o-mini');
  const route = dialog
    .locator('.md-route', { hasText: 'OpenAI smoke channel' })
    .first();
  const stop = route.getByRole('button', { name: '停止分流', exact: true });
  await stop.click();
  await route.getByRole('button', { name: '恢复分流', exact: true }).click();
  await dialog.getByRole('button', { name: '保存', exact: true }).click();
  await expect(dialog.getByText('尚未修改任何设置')).toBeVisible();

  await stop.click();
  await dialog.getByRole('button', { name: '保存', exact: true }).click();
  const saved = page.waitForRequest(
    (request) =>
      new URL(request.url()).pathname === '/api/model_ops/models/tier_config' &&
      request.method() !== 'GET',
  );
  await page.getByRole('button', { name: '确认保存' }).click();
  expect((await saved).postDataJSON().tiers).toEqual([
    expect.objectContaining({
      lane: 'stable',
      weights: [{ channel_id: '1', weight: 0 }],
    }),
  ]);
  await app.expectNoUnexpectedErrors();
});

test('the model dialog opens before the sell prices, then shows each lane', async ({
  page,
}) => {
  let release = () => {};
  const pending = new Promise<void>((resolve) => {
    release = resolve;
  });
  await setupMockedApp(page, { consoleScope: 'platform:operations' });
  await page.route('**/api/pricing/sell_prices*', async (route) => {
    await pending;
    await route.fallback();
  });
  try {
    await expectRouteReady(page, '/console/model-ops');
    const dialog = await openModel(page, 'gpt-4o-mini');
    await expect(dialog.locator('.md-prices .lazu-skeleton')).toHaveCount(2);
    await expect(dialog.getByRole('button', { name: '保存' })).toBeDisabled();
    release();
    await expect(dialog.locator('.md-prices .lazu-skeleton')).toHaveCount(0);
    await expect(dialog.getByRole('region', { name: '稳定' })).toBeVisible();
    await expect(dialog.getByRole('region', { name: 'Agent' })).toBeVisible();
  } finally {
    release();
  }
});

test('on a phone the model dialog is a full-screen sheet and the page never scrolls sideways', async ({
  page,
}) => {
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await expectRouteReady(page, '/console/model-ops');
  // The wide table scrolls inside its card, not the page.
  await expect
    .poll(() => page.evaluate(() => document.documentElement.scrollWidth))
    .toBeLessThanOrEqual(390);
  const dialog = await openModel(page, 'gpt-4o-mini');
  await expect
    .poll(async () => (await dialog.boundingBox())?.width)
    .toBeLessThanOrEqual(390);
  await expect
    .poll(async () => (await dialog.boundingBox())?.height)
    .toBeLessThanOrEqual(844);
  await app.expectNoUnexpectedErrors();
});

test('model deletion runs behind an undo and puts the row back when it fails', async ({
  page,
}) => {
  let deletions = 0;
  await setupMockedApp(page, {
    consoleScope: 'platform:operations',
    payloadFor: (url, request) => {
      if (
        request.method() === 'DELETE' &&
        new URL(url).pathname.startsWith('/api/models/')
      ) {
        deletions++;
        return fail(500, 'internal_error');
      }
    },
  });
  await expectRouteReady(page, '/console/model-ops?model=1&panel=info');
  await page.getByRole('button', { name: '删除模型', exact: true }).click();
  // No confirmation: the row reads 删除中 and the toast offers 撤销.
  await expect(page.getByRole('dialog')).toHaveCount(0);
  const row = modelRow(page, 'gpt-4o-mini');
  await expect(row).toContainText('删除中');
  await expect(
    page.getByRole('button', { name: '撤销', exact: true }),
  ).toBeVisible();
  expect(deletions).toBe(0);
  // Nothing is sent until the countdown ends; a failure puts the row back.
  await expect.poll(() => deletions, { timeout: 15_000 }).toBe(1);
  await expect(row).not.toContainText('删除中');
  await expect(
    page.getByRole('button', { name: '重试', exact: true }),
  ).toBeVisible();
});

test('渠道 tab groups channels by upstream and opens a row to its models', async ({
  page,
}) => {
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
  });
  await expectRouteReady(page, '/console/model-ops/sources');

  await expect(page.getByRole('columnheader')).toContainText([
    '渠道',
    '类型 · 线路',
    '成本',
    '模型',
    '需要处理',
    '7 天花费',
  ]);
  const official = page.getByRole('row', { name: /OpenAI smoke channel/ });
  await expect(official).toContainText('官方');
  await expect(official).toContainText('稳定');
  await expect(
    page.getByRole('row', { name: /Budget smoke channel/ }),
  ).toContainText('Agent');
  // A channel whose kind was never set says so in words.
  await expect(page.getByRole('row', { name: /google-2/ })).toContainText(
    '类型未填',
  );

  await official.getByText('OpenAI smoke channel').click();
  await expect(page.getByRole('button', { name: '全部测试' })).toBeVisible();
  await expect(page.locator('.sp-detail')).toContainText('gpt-4o-mini');

  await official.getByRole('button', { name: '编辑' }).click();
  await expect(page).toHaveURL(/\/console\/model-ops\/sources\/1$/);
  const dialog = page.getByRole('dialog');
  await expect(dialog).toContainText('编辑渠道');
  await expect(page.locator('body')).not.toContainText('sk-smoke-channel-key');

  await app.expectNoUnexpectedErrors();
});

test('a watched channel names its observing routes in the 需要处理 column', async ({
  page,
}) => {
  const watched = {
    id: '9',
    internal_id: 9,
    name: 'Watched smoke channel',
    type: 14,
    type_name: 'Anthropic',
    source_type: 'reverse',
    needs_classification: false,
    lane: 'agent',
    status: 1,
    endpoint: 'watch.example',
    key_fingerprint: 'w9w9',
    model_count: 4,
    cost_input_per_mtok: null,
    cost_output_per_mtok: null,
    model_names: ['claude-opus-4-8'],
    health: {
      source: 'probe',
      request_count: 194,
      error_count: 0,
      success_rate: 1,
      avg_latency_ms: 1200,
      buckets: [],
    },
    observation: {
      checks: [],
      complete: false,
      day: 3,
      days_required: 7,
      live_routes: 0,
      models: 4,
      ready: false,
      routes: 4,
      samples: 194,
      failures: 0,
      started_at: new Date(Date.now() - 2 * 86400_000).toISOString(),
      success_rate: 1,
      success_state: 'pass',
    },
  };
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
    payloadFor: (url) =>
      new URL(url).pathname === '/api/model_ops/sources'
        ? {
            success: true,
            message: '',
            data: { items: [watched], rules: null },
          }
        : undefined,
  });
  await expectRouteReady(page, '/console/model-ops/sources');

  const row = page.getByRole('row', { name: /Watched smoke channel/ });
  await expect(row).toContainText('转售');
  await expect(row).toContainText('4 个观察中');
  await expect(page.locator('.sp-stats')).toContainText('观察中 4');

  await app.expectNoUnexpectedErrors();
});

test('渠道 dialog: header kind sets the lane, and 稳定 for 转售 only warns', async ({
  page,
}) => {
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
  });
  await expectRouteReady(page, '/console/model-ops/sources/1');

  const dialog = page.getByRole('dialog');
  await expect(dialog).toContainText('编辑渠道');
  await expect(
    dialog.getByRole('checkbox', { name: 'gpt-4o-mini' }),
  ).toBeVisible();

  await dialog.getByRole('combobox', { name: '类型' }).click();
  await page.getByRole('option', { name: '转售' }).click();
  await expect(dialog.getByRole('combobox', { name: '线路' })).toContainText(
    'Agent',
  );
  await dialog.getByRole('combobox', { name: '线路' }).click();
  await page.getByRole('option', { name: '稳定' }).click();
  await expect(dialog).toContainText('转售进稳定线路');
  await expect(dialog.getByRole('button', { name: '保存' })).toBeEnabled();
  // Removed from this dialog: they live behind 全部设置.
  await expect(dialog).not.toContainText('会话粘性');
  await expect(dialog).not.toContainText('超时');

  await app.expectNoUnexpectedErrors();
});

test('新建渠道 detects upstream models and lets the operator add them to the channel', async ({
  page,
}) => {
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
    payloadFor: (url) =>
      new URL(url).pathname === '/api/channel/fetch_models'
        ? {
            success: true,
            message: '',
            data: ['gpt-4o-mini', 'gpt-5-preview'],
          }
        : undefined,
  });
  await expectRouteReady(page, '/console/model-ops/sources/new');

  const dialog = page.getByRole('dialog');
  await expect(dialog).toContainText('新建渠道');
  await dialog.getByLabel('地址').fill('https://api.example.com');
  await dialog.getByLabel('API Key').fill('sk-smoke-new');
  await dialog.getByRole('button', { name: '检测模型' }).click();
  await expect(dialog).toContainText('检测到 2 个新模型');
  await dialog.getByRole('button', { name: '全部加入' }).click();
  await expect(
    dialog.getByRole('checkbox', { name: 'gpt-4o-mini' }),
  ).toBeVisible();

  await app.expectNoUnexpectedErrors();
});

test('渠道 dialog edits single-model fixed rate, batch list discount, and channel note without 1e6 bug', async ({
  page,
}) => {
  const puts: Array<Record<string, unknown>> = [];
  const detail = {
    id: 1,
    name: 'Acme OpenAI 稳定',
    tag: 'Acme',
    type: 1,
    status: 1,
    group: 'stable',
    source_type: 'aggregator',
    models: 'gpt-6.1-sol,gpt-6-luna,gpt-6-sol,gpt-4o-mini',
    priority: 1,
    weight: 100,
    base_url: 'https://api.example.com',
    remark: 'USDT 预付，月满 $2,000 返 3%',
    settings: '{"protocol_dialect":"openai"}',
    provider_cost_prices: [
      {
        model_name: 'gpt-4o-mini',
        input_per_mtok: 0.105,
        output_per_mtok: 0.4200000007,
        cache_write_1h_per_mtok: 0.75,
        context_tier_threshold: 200000,
        context_tier_output_per_mtok: 0.84,
        context_tier_cache_write_12h_per_mtok: 1.5,
        source: 'manual',
      },
    ],
  };
  const catalogItems = [
    {
      model_name: 'gpt-6.1-sol',
      official_input_price: 2,
      official_output_price: 10,
      official_cache_read_per_mtok: 0.2,
      official_cache_write_per_mtok: 2.5,
      official_context_tier: {
        threshold: 200000,
        input_per_mtok: 4,
        output_per_mtok: 20,
      },
    },
    {
      model_name: 'gpt-6-luna',
      official_input_price: 0.1,
      official_output_price: 0.5,
    },
    {
      model_name: 'gpt-6-sol',
      official_input_price: 2,
      official_output_price: 10,
    },
    {
      model_name: 'gpt-4o-mini',
      official_input_price: 0.15,
      official_output_price: 0.6,
    },
  ];
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
    payloadFor: (url, request) => {
      const { pathname } = new URL(url);
      if (pathname === '/api/channel/1' && request.method() === 'GET') {
        return { success: true, message: '', data: detail };
      }
      if (pathname === '/api/models/search' && request.method() === 'GET') {
        return {
          success: true,
          message: '',
          data: { items: catalogItems, total: catalogItems.length },
        };
      }
      if (pathname.startsWith('/api/channel') && request.method() === 'PUT') {
        puts.push(request.postDataJSON());
        return { success: true, message: '', data: detail };
      }
      return undefined;
    },
  });
  await expectRouteReady(page, '/console/model-ops/sources/1');

  const dialog = page.getByRole('dialog');
  await expect(dialog).toContainText('编辑渠道');
  await expect(dialog.getByLabel('渠道备注')).toHaveValue(
    'USDT 预付，月满 $2,000 返 3%',
  );
  // 1. Open inline editor for gpt-6.1-sol and switch to fixed rate.
  const firstRow = dialog.locator('.cd-rowgroup', { hasText: 'gpt-6.1-sol' });
  await firstRow.locator('.cd-cbtn').click();
  await firstRow.getByRole('radio', { name: '固定单价' }).click();
  await firstRow
    .getByRole('textbox', { name: '输入', exact: true })
    .fill('1.10');
  await firstRow
    .getByRole('textbox', { name: '输出', exact: true })
    .fill('5.50');
  await firstRow
    .getByRole('textbox', { name: '缓存读取', exact: true })
    .fill('0.10');
  await firstRow
    .getByRole('textbox', { name: '缓存写入 5 分钟', exact: true })
    .fill('1.40');
  await expect(firstRow).toContainText('+45.0%');
  await firstRow.getByRole('button', { name: '确定' }).click();

  // 2. Select remaining missing-cost models via quick chip and batch-apply 58%.
  await dialog.getByRole('button', { name: /缺少成本 \(2\)/ }).click();
  const batchBar = dialog.locator('.cd-batch');
  await expect(batchBar).toContainText('已选 2 项');
  await batchBar.getByRole('textbox', { name: '按官价折扣' }).fill('58');
  await batchBar.getByRole('button', { name: '应用' }).click();
  await expect(batchBar).toHaveCount(0);

  // Update only the input cost of a model with an existing price row.
  const existingRow = dialog.locator('.cd-rowgroup', {
    hasText: 'gpt-4o-mini',
  });
  await existingRow.getByRole('checkbox', { name: 'gpt-4o-mini' }).click();
  await batchBar.getByRole('radio', { name: '固定单价' }).click();
  await batchBar.getByRole('textbox', { name: /输入/ }).fill('0');
  await batchBar.getByRole('button', { name: '应用' }).click();
  await expect(batchBar).toHaveCount(0);

  // 3. Save and verify payload: no 1,000,000x inflation, exact cache & ratio rows + remark.
  await dialog.getByRole('button', { name: '保存' }).click();
  await expect.poll(() => puts.length).toBe(1);
  expect(puts[0].remark).toBe('USDT 预付，月满 $2,000 返 3%');
  const savedCosts = puts[0].provider_cost_prices as Array<
    Record<string, unknown>
  >;
  const solFixed = savedCosts.find((r) => r.model_name === 'gpt-6.1-sol');
  expect(solFixed).toMatchObject({
    input_per_mtok: 1.1,
    output_per_mtok: 5.5,
    cache_read_per_mtok: 0.1,
    cache_write_5m_per_mtok: 1.4,
    source: 'manual',
  });
  const solRatio = savedCosts.find((r) => r.model_name === 'gpt-6-sol');
  expect(solRatio).toMatchObject({
    input_per_mtok: 1.16,
    output_per_mtok: 5.8,
    source: 'ratio',
  });
  expect(savedCosts.find((r) => r.model_name === 'gpt-4o-mini')).toMatchObject({
    input_per_mtok: 0,
    output_per_mtok: 0.4200000007,
    cache_write_1h_per_mtok: 0.75,
    context_tier_threshold: 200000,
    context_tier_output_per_mtok: 0.84,
    context_tier_cache_write_12h_per_mtok: 1.5,
  });
  await app.expectNoUnexpectedErrors();
});

test('待同步 joins a model an upstream started listing and leaves it unlisted in the catalog', async ({
  page,
}) => {
  const writes = [];
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
    payloadFor: (url, request) => {
      const { pathname } = new URL(url);
      const method = request.method();
      if (pathname.startsWith('/api/channel/fetch_models/')) {
        return {
          success: true,
          message: '',
          data: ['gpt-4o-mini', 'gpt-new-smoke'],
        };
      }
      if (/^\/api\/channel\/\d+$/.test(pathname) && method === 'GET') {
        return {
          success: true,
          message: '',
          data: {
            id: Number(pathname.split('/').pop()),
            name: 'smoke',
            models: 'gpt-4o-mini',
            model_mapping: '',
            status: 1,
          },
        };
      }
      if (method !== 'GET' && pathname.startsWith('/api/')) {
        writes.push({ method, pathname, payload: request.postDataJSON() });
        if (pathname === '/api/models/' && method === 'POST') {
          return { success: true, message: '', data: { id: 77 } };
        }
        return { success: true, message: '', data: {} };
      }
      return undefined;
    },
  });
  await expectRouteReady(page, '/console/model-ops');
  await page.evaluate(() =>
    window.localStorage.removeItem('lazu.modelOps.upstreamCheck'),
  );
  await page.getByRole('button', { name: '检查', exact: true }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog).toContainText('待同步');
  await dialog.getByRole('button', { name: '立即检查' }).click();
  const added = dialog.getByRole('row', { name: /gpt-new-smoke/ });
  await expect(added).toBeVisible();
  // The Models tab behind the modal updates to show the pending upstream count.
  await expect(page.locator('nav.mo-pagenav')).toContainText(/待同步\s*1/);
  // A name the catalog lacks waits for a person to tick it.
  await expect(added.getByRole('checkbox')).not.toBeChecked();
  await added.getByRole('checkbox').check();
  await dialog.getByRole('button', { name: /应用 \d+ 项/ }).click();

  await expect
    .poll(() => writes.filter((w) => w.pathname === '/api/channel/').length)
    .toBeGreaterThan(0);
  await expect(
    page.getByRole('navigation', { name: '模型与供应页面' }),
  ).not.toContainText('待同步');
  const create = writes.find(
    (w) => w.pathname === '/api/models/' && w.method === 'POST',
  );
  expect(create.payload).toMatchObject({ model_name: 'gpt-new-smoke' });
  expect(
    writes.find((w) => w.pathname === '/api/model_ops/models/status').payload,
  ).toMatchObject({ ids: [77], status: 0 });
  const put = writes.find((w) => w.pathname === '/api/channel/');
  expect(put.payload.models).toBe('gpt-4o-mini,gpt-new-smoke');
  expect(put.payload).not.toHaveProperty('key');

  await app.expectNoUnexpectedErrors();
});

test('failed upstream checks report the failure instead of claiming no changes', async ({
  page,
}) => {
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
    payloadFor: (url) => {
      const { pathname } = new URL(url);
      if (pathname.startsWith('/api/channel/fetch_models/')) {
        return { success: true, message: '', data: [] };
      }
      return undefined;
    },
  });
  await expectRouteReady(page, '/console/model-ops');
  await page.evaluate(() =>
    window.localStorage.removeItem('lazu.modelOps.upstreamCheck'),
  );
  await page.getByRole('button', { name: '检查', exact: true }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByRole('button', { name: '立即检查' }).click();
  await expect(dialog).toContainText('没有返回模型列表');
  await expect(dialog).not.toContainText('上游模型没有变化');
  await dialog.getByRole('button', { name: '取消' }).click();

  const banner = page.locator('.mo-sync');
  await expect(banner).toContainText('上游检查未完成');
  await expect(banner).not.toContainText('上游模型没有变化');

  await app.expectNoUnexpectedErrors();
});

test('bookmarked model, pricing and channel URLs resolve to their current owners', async ({
  page,
}) => {
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
  });

  // expectRouteReady asserts the URL is unchanged, so redirects are checked
  // with a plain navigation.
  for (const [from, to] of [
    ['/console/models', /\/console\/models$/],
    ['/console/pricing', /\/console\/model-ops$/],
    ['/console/channel', /\/console\/model-ops\/sources$/],
  ]) {
    await page.goto(from, { waitUntil: 'domcontentloaded' });
    await expect(page).toHaveURL(to);
    await expect(page.locator('#root')).toContainText(/\S/);
  }

  await app.expectNoUnexpectedErrors();
});

test('来源表单 edits request overrides and keeps the stored ones on save', async ({
  page,
}) => {
  const saved = [];
  const detail = {
    id: 1,
    name: 'OpenAI smoke channel',
    type: 1,
    status: 1,
    group: 'stable',
    source_type: 'official',
    models: 'gpt-4o-mini',
    priority: 1,
    weight: 70,
    base_url: 'https://api.openai.com',
    settings: '{"protocol_dialect":"openai"}',
    param_override: '{"temperature":0.2}',
    header_override: '{"X-Org":"lazu"}',
    status_code_mapping: '',
  };
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
    payloadFor: (url, request) => {
      const { pathname } = new URL(url);
      if (pathname === '/api/channel/1' && request.method() === 'GET') {
        return { success: true, message: '', data: detail };
      }
      if (pathname.startsWith('/api/channel') && request.method() === 'PUT') {
        saved.push(request.postDataJSON());
        return { success: true, message: '', data: detail };
      }
      return undefined;
    },
  });
  await expectRouteReady(page, '/console/model-ops/sources/1?tab=routing');
  await page
    .getByRole('navigation', { name: '线路设置分段' })
    .getByRole('button', { name: '上游高级设置' })
    .click();

  await expect(page.locator('#channel-param-override')).toHaveValue(
    /"temperature": 0.2/,
  );
  await expect(page.locator('#channel-header-override')).toHaveValue(
    /"X-Org": "lazu"/,
  );

  const mapping = page.locator('#channel-status-code-mapping');
  await mapping.fill('{"400": 500}');
  await page.locator('button[form="source-form"]').click();
  await expect(page.locator('#source-sect-advanced')).toContainText(
    '状态码映射必须是状态码对状态码',
  );
  expect(saved).toHaveLength(0);

  await mapping.fill('{"400": "503"}');
  await page.locator('button[form="source-form"]').click();
  await expect.poll(() => saved.length).toBe(1);
  expect(saved[0]).toMatchObject({
    param_override: '{"temperature":0.2}',
    header_override: '{"X-Org":"lazu"}',
    status_code_mapping: '{"400":"503"}',
  });
  await app.expectNoUnexpectedErrors();
});

test('编辑资料 sends the facts and the fields in one save', async ({
  page,
}) => {
  const puts: Array<Record<string, unknown>> = [];
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
    payloadFor: (url, request) => {
      const { pathname } = new URL(url);
      if (pathname === '/api/models/' && request.method() === 'PUT') {
        puts.push(request.postDataJSON());
        return { success: true, message: '', data: {} };
      }
      if (pathname === '/api/models/1' && request.method() === 'GET') {
        return {
          success: true,
          message: '',
          data: {
            capabilities: { supports_function_calling: true },
            context_length: 128000,
            endpoints: '["openai"]',
            id: 1,
            lifecycle_status: 'active',
            maker: 'openai',
            max_output_tokens: 16384,
            modalities: { input: ['text'], output: ['text'] },
            model_name: 'gpt-4o-mini',
            release_date: '2024-07-18',
            status: 1,
            sync_official: 1,
            vendor_id: 1,
          },
        };
      }
      return undefined;
    },
  });
  await expectRouteReady(page, '/console/model-ops?model=1&panel=info');
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('发布日期').fill('2024-07-19');
  await dialog.getByLabel('最大输出').fill('32,768');
  await dialog
    .getByRole('group', { name: '输入', exact: true })
    .getByRole('button', { name: '图片', exact: true })
    .click();
  await expect(dialog.locator('.mdl-changes li')).toHaveCount(3);
  await dialog
    .getByRole('button', { name: '保存 3 处修改', exact: true })
    .click();

  await expect.poll(() => puts.length).toBe(1);
  expect(puts[0]).toMatchObject({
    // The derived interface list is not stored back as an override.
    endpoints: '',
    max_output_tokens: 32768,
    modalities: { input: ['text', 'image'], output: ['text'] },
    release_date: '2024-07-19',
  });
  await app.expectNoUnexpectedErrors();
});

// The undo toast sits outside the dialog; pressing it must neither be
// blocked by the dialog nor count as dismissing it.
test('undoing a lane deletion from its toast keeps the lanes dialog open', async ({
  page,
}) => {
  const deletes = [];
  await setupMockedApp(page, {
    consoleScope: 'platform:operations',
    payloadFor: (url, request) => {
      const p = new URL(url).pathname;
      if (request.method() === 'DELETE') {
        deletes.push(p);
        return { success: true, data: null };
      }
      if (p === '/api/model_ops/lanes')
        return {
          success: true,
          message: '',
          data: {
            items: [
              {
                slug: 'stable',
                name: '稳定档',
                enabled: true,
                builtin: true,
                ever_enabled: true,
                sort: 0,
                sources: 2,
                priced: 2,
              },
              {
                slug: 'trial',
                name: '试用档',
                enabled: false,
                builtin: false,
                ever_enabled: false,
                sort: 5,
                sources: 0,
                priced: 0,
              },
            ],
          },
        };
      return undefined;
    },
  });
  await expectRouteReady(page, '/console/model-ops');
  await page.getByRole('button', { name: '更多', exact: true }).click();
  await page.getByRole('menuitem', { name: '线路', exact: true }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByRole('button', { name: '试用档' }).click();
  await dialog.getByRole('button', { name: '删除', exact: true }).click();
  await expect(page.locator('.lazu-undo-toast')).toBeVisible();
  await page
    .locator('.lazu-undo-toast')
    .getByRole('button', { name: '撤销' })
    .click();
  await expect(dialog).toBeVisible();
  await expect(dialog).toContainText('试用档');
  expect(deletes).toHaveLength(0);
});
