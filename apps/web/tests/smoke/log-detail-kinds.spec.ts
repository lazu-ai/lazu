// @ts-nocheck
import { expect, test } from '@playwright/test';
import { expectRouteReady, setupMockedApp } from './helpers/mock-app';

/* One row per kind of request the log shows: text (streamed, not streamed,
   under a second, embedding, retried), generation tasks and failures. Each
   detail shows only the cards it has values for. */
const now = Math.floor(Date.now() / 1000);
const quote = (items) => JSON.stringify({ line_items: items });

const rows = [
  {
    id: 1,
    type: 2,
    created_at: now - 60,
    username: 'alice',
    model_name: 'gpt-6.1-sol',
    group: 'stable',
    token_name: 'test',
    request_id: 'req_stream',
    channel_name: 'Channel A',
    is_stream: true,
    prompt_tokens: 104800,
    completion_tokens: 412,
    ttft_ms: 2800,
    output_tps: 55.3,
    amount_microusd: 20200,
    line_items: quote([
      {
        dimension: 'cache_read',
        quantity: 102500,
        unit_microusd: 100000,
        amount_microusd: 10250,
      },
      {
        dimension: 'input',
        quantity: 2300,
        unit_microusd: 1250000,
        amount_microusd: 2875,
      },
      {
        dimension: 'output',
        quantity: 412,
        unit_microusd: 10000000,
        amount_microusd: 4120,
      },
    ]),
    other: JSON.stringify({
      duration_ms: 10300,
      ttft_ms: 2800,
      answer_ttft_ms: 2800,
      answer_span_ms: 7450,
      status_code: 200,
      finish_reason: 'stop',
      request_path: '/v1/responses',
      upstream_model_name: 'gpt-6.1-sol',
      admin_info: { use_channel: ['34'] },
    }),
  },
  {
    id: 2,
    type: 2,
    created_at: now - 120,
    username: 'bob',
    model_name: 'gpt-6.2-sol',
    group: 'stable',
    token_name: 'prod',
    request_id: 'req_plain',
    channel_name: 'Channel A',
    is_stream: false,
    prompt_tokens: 3200,
    completion_tokens: 486,
    amount_microusd: 6100,
    usage_fact: JSON.stringify({
      provider_receipt: { provider: 'Example Provider', source: 'response' },
      provider_cost_usd: 0.0024,
      gross_margin_usd: 0.0037,
    }),
    other: JSON.stringify({
      duration_ms: 4600,
      status_code: 200,
      finish_reason: 'stop',
      request_path: '/v1/chat/completions',
      admin_info: {
        use_channel: ['34'],
        dispatches: [
          {
            sequence: 1,
            channel_id: 34,
            model: 'chat-example',
            protocol: 'chat',
            dialect: 'default',
            planned_stream: true,
            format: 'sse',
            body_written: true,
            http_status: 200,
            client_status: 200,
            delivery: 'written',
            input_tokens: 3200,
            output_tokens: 486,
            usage_source: { input: 'provider', output: 'provider' },
            cost_usd: 0.0024,
            cost_state: 'reported',
            debit_usd: 0.0034,
            refund_usd: 0.001,
            route_us: 800,
            capacity_us: 40,
            connect_us: 20000,
            first_byte_us: 71000,
            first_output_ms: 215,
            first_reasoning_ms: 215,
            first_answer_ms: 612,
            last_answer_ms: 4425,
            last_output_ms: 4425,
            max_stall_ms: 170,
            assembly_us: 508,
            write_us: 1102,
            complete_ms: 4600,
          },
        ],
      },
    }),
  },
  {
    id: 3,
    type: 2,
    created_at: now - 180,
    username: 'carol',
    model_name: 'decision-1',
    group: 'stable',
    token_name: 'ci',
    request_id: 'req_decision',
    channel_name: 'Channel D',
    is_stream: false,
    prompt_tokens: 571,
    completion_tokens: 20,
    amount_microusd: 29,
    other: JSON.stringify({
      duration_ms: 82,
      status_code: 200,
      request_path: '/v1/decisions',
      admin_info: { use_channel: ['88'] },
    }),
  },
  {
    id: 4,
    type: 2,
    created_at: now - 240,
    username: 'bob',
    model_name: 'embed-1',
    group: 'stable',
    token_name: 'prod',
    request_id: 'req_embed',
    channel_name: 'Channel E',
    is_stream: false,
    prompt_tokens: 212,
    completion_tokens: 0,
    amount_microusd: 4,
    other: JSON.stringify({
      duration_ms: 900,
      status_code: 200,
      request_path: '/v1/embeddings',
      admin_info: { use_channel: ['101'] },
    }),
  },
  {
    id: 5,
    type: 2,
    created_at: now - 300,
    username: 'bob',
    model_name: 'embed-1',
    group: 'stable',
    token_name: 'prod',
    request_id: 'req_retried',
    channel_name: 'Channel E',
    is_stream: false,
    prompt_tokens: 1800,
    completion_tokens: 0,
    amount_microusd: 37,
    other: JSON.stringify({
      duration_ms: 1800,
      status_code: 200,
      request_path: '/v1/embeddings',
      admin_info: { use_channel: ['101', '104'] },
    }),
  },
  {
    id: 6,
    type: 2,
    created_at: now - 72,
    username: 'dan',
    model_name: 'video-1',
    group: 'stable',
    token_name: 'media',
    request_id: 'req_video_pending',
    amount_microusd: 0,
    other: JSON.stringify({
      media_job_id: 'mjob_pending',
      kind: 'video',
      pending: true,
      hold_microusd: 400000,
    }),
  },
  {
    id: 7,
    type: 2,
    created_at: now - 3600,
    username: 'dan',
    model_name: 'video-1',
    group: 'stable',
    token_name: 'media',
    request_id: 'req_video_done',
    channel_name: 'Channel V',
    amount_microusd: 400000,
    line_items: quote([
      {
        dimension: 'second',
        quantity: 5,
        unit_microusd: 80000,
        amount_microusd: 400000,
      },
    ]),
    other: JSON.stringify({
      media_job_id: 'mjob_done',
      kind: 'video',
      duration_ms: 190000,
      admin_info: { use_channel: ['120'] },
    }),
  },
  {
    id: 8,
    type: 2,
    created_at: now - 7200,
    username: 'erin',
    model_name: 'image-1',
    group: 'stable',
    token_name: 'images',
    request_id: 'req_image_api',
    channel_name: 'Channel A',
    is_stream: false,
    prompt_tokens: 1100,
    completion_tokens: 439,
    amount_microusd: 21500,
    other: JSON.stringify({
      duration_ms: 19300,
      status_code: 200,
      request_path: '/v1/images/edits',
      admin_info: { use_channel: ['34'] },
    }),
  },
  {
    id: 9,
    type: 5,
    created_at: now - 400,
    username: 'frank',
    model_name: 'gpt-6-luna',
    group: 'stable',
    token_name: 'budgeted',
    request_id: 'req_key_budget',
    amount_microusd: 0,
    content: 'key budget exceeded',
    other: JSON.stringify({
      duration_ms: 4,
      status_code: 429,
      error_code: 'key_budget_exceeded',
      usage_unavailable: true,
      request_path: '/v1/chat/completions',
      any_provider_attempted: false,
    }),
  },
  {
    id: 10,
    type: 5,
    created_at: now - 500,
    username: 'grace',
    model_name: 'gpt-6.1-sol',
    group: 'stable',
    token_name: 'batch',
    request_id: 'req_timeout',
    channel_name: 'Channel A',
    prompt_tokens: 152000,
    amount_microusd: 0,
    content: 'upstream did not respond within 90s',
    other: JSON.stringify({
      duration_ms: 90000,
      status_code: 504,
      error_code: 'upstream_timeout',
      usage_unavailable: true,
      any_provider_attempted: true,
      channel_id: 34,
      request_path: '/v1/responses',
      admin_info: { use_channel: ['34'] },
    }),
  },
  {
    id: 11,
    type: 5,
    created_at: now - 600,
    username: 'alice',
    model_name: 'gpt-6.1-sol',
    group: 'stable',
    token_name: 'test',
    request_id: 'req_retry_failed',
    channel_name: 'Channel B',
    amount_microusd: 0,
    content: 'rate limited',
    other: JSON.stringify({
      duration_ms: 6400,
      status_code: 429,
      error_code: 'upstream_rate_limited',
      usage_unavailable: true,
      any_provider_attempted: true,
      request_path: '/v1/responses',
      admin_info: { use_channel: ['34', '93', '12'] },
    }),
  },
  {
    id: 12,
    type: 5,
    created_at: now - 700,
    username: 'henry',
    model_name: 'gemini-3.8-flash',
    group: 'stable',
    token_name: 'cron',
    request_id: 'req_client_canceled',
    channel_name: 'Channel C',
    amount_microusd: 0,
    content: '',
    other: JSON.stringify({
      client_cancelled: true,
      duration_ms: 10700,
      status_code: 499,
      error_code: 'client_canceled',
      usage_unavailable: true,
      any_provider_attempted: true,
      upstream_ttfb_ms: 3010,
    }),
  },
  {
    id: 13,
    type: 2,
    created_at: now - 800,
    username: 'ivy',
    model_name: 'gpt-6.1-sol',
    group: 'stable',
    token_name: 'prod',
    request_id: 'req_two_sends',
    channel_name: 'Channel B',
    channel_id: 93,
    prompt_tokens: 900,
    completion_tokens: 60,
    amount_microusd: 1700,
    other: JSON.stringify({
      duration_ms: 5200,
      status_code: 200,
      request_path: '/v1/responses',
      admin_info: {
        use_channel: ['34', '93'],
        dispatches: [
          {
            sequence: 1,
            channel_id: 34,
            model: 'chat-example',
            planned_stream: true,
            body_written: true,
            http_status: 429,
            error_code: 'upstream_rate_limited',
            cost_state: 'none',
            first_byte_us: 210000,
            complete_ms: 300,
          },
          {
            sequence: 2,
            channel_id: 93,
            model: 'chat-example',
            planned_stream: true,
            body_written: true,
            http_status: 200,
            delivery: 'written',
            usage_source: { input: 'provider', output: 'provider' },
            cost_state: 'reported',
            first_byte_us: 620000,
            first_output_ms: 1800,
            complete_ms: 4900,
          },
        ],
      },
    }),
  },
];

const tasks = {
  mjob_pending: {
    id: 'mjob_pending',
    kind: 'video',
    model: 'video-1',
    status: 'running',
    created_at: now - 72,
    started_at: now - 70,
    spec: { seconds: 5, resolution: '768p', aspect_ratio: '16:9', audio: true },
    hold_microusd: 400000,
    charge_microusd: 0,
    refund_microusd: 0,
  },
  mjob_done: {
    id: 'mjob_done',
    kind: 'video',
    model: 'video-1',
    status: 'succeeded',
    created_at: now - 3600,
    started_at: now - 3600,
    completed_at: now - 3600 + 190,
    spec: { seconds: 5, resolution: '768p', aspect_ratio: '16:9', audio: true },
    hold_microusd: 400000,
    charge_microusd: 400000,
    refund_microusd: 0,
  },
};

const setup = (page) =>
  setupMockedApp(page, {
    payloadFor: (url) => {
      const parsed = new URL(url);
      if (parsed.pathname === '/api/log/') {
        return {
          data: { items: rows, page: 1, page_size: 20, total: rows.length },
          message: '',
          success: true,
        };
      }
      if (parsed.pathname === '/api/log/tasks') {
        const task = tasks[parsed.searchParams.get('q') || ''];
        return {
          data: { items: task ? [task] : [], page: 1, page_size: 10, total: 1 },
          message: '',
          success: true,
        };
      }
      return undefined;
    },
  });

const open = async (page, index) => {
  const row = page
    .locator('.logv2-desktop-master tbody tr:not(.logv2-detail-row)')
    .nth(index);
  await row.click();
  await expect(row).toHaveAttribute('data-selected', 'true');
  const detail = page.locator('.logv2-detail-row .logv2-d');
  await expect(detail).toHaveCount(1);
  if (process.env.LOG_SCREENSHOT_DIR) {
    await page.waitForTimeout(300);
    const box = await row.boundingBox();
    const dbox = await detail.boundingBox();
    await page.screenshot({
      path: `${process.env.LOG_SCREENSHOT_DIR}/${rows[index].request_id}.png`,
      clip: {
        x: box.x,
        y: box.y,
        width: box.width,
        height: dbox.y + dbox.height - box.y + 24,
      },
    });
  }
  return { detail, row };
};

test.use({ viewport: { width: 1600, height: 1400 } });

test('the list merges usage and gives TTFT, speed and time their own columns', async ({
  page,
}) => {
  const app = await setup(page);
  await expectRouteReady(page, '/console/usage?tab=logs');
  // 用时 is off by default; the column menu brings it back.
  const header = page.locator('.logv2-desktop-master thead');
  await expect(header).toContainText('TTFT');
  await expect(header).not.toContainText('用时');
  await page.getByRole('button', { name: '列', exact: true }).click();
  await page.getByRole('checkbox', { name: '用时' }).click();
  await page.keyboard.press('Escape');
  await expect(header).toContainText('用时');
  const names = await header.locator('th').allTextContents();
  const cell = (row, name) =>
    page
      .locator('.logv2-desktop-master tbody tr')
      .nth(row)
      .locator('td')
      .nth(names.indexOf(name));
  await expect(cell(0, '输入 → 输出')).toHaveText('104.8K → 412');
  await expect(cell(0, 'TTFT')).toHaveText('2.8s');
  await expect(cell(0, '输出速度')).toHaveText('55 tok/s');
  await expect(cell(0, '用时')).toHaveText('10.3s');
  // A figure the request does not have is a dash, never a number.
  await expect(cell(1, 'TTFT')).toHaveText('—');
  await expect(cell(1, '输出速度')).toHaveText('—');
  await expect(cell(1, '用时')).toHaveText('4.6s');
  await expect(cell(2, '用时')).toHaveText('82ms');
  // An image request sent over the API keeps its token counts.
  await expect(cell(7, '输入 → 输出')).toHaveText('1.1K → 439');
  // Failures show the code, with the reason on hover, and claim no usage.
  await expect(cell(8, '状态')).toHaveText('429');
  await expect(cell(8, '状态').locator('.logv2-code')).toHaveAttribute(
    'title',
    '429 Key 预算用完',
  );
  await expect(cell(9, '输入 → 输出')).toHaveText('—');
  if (process.env.LOG_SCREENSHOT_DIR) {
    await page
      .locator('.logv2-desktop-master')
      .screenshot({ path: `${process.env.LOG_SCREENSHOT_DIR}/list.png` });
  }
  await app.expectNoUnexpectedErrors();
});

test('text requests show only the cards they have', async ({ page }) => {
  const app = await setup(page);
  await expectRouteReady(page, '/console/usage?tab=logs');

  let { detail } = await open(page, 0);
  await expect(detail.locator('.logv2-d__mini')).toHaveCount(4);
  const minis = detail.locator('.logv2-d__minis');
  await expect(minis).toContainText('TTFT');
  await expect(minis).toContainText('55 tok/s');
  await expect(
    detail.locator('.logv2-ledger__row', { hasText: '缓存读取' }),
  ).toContainText('102,500');
  await expect(detail).toContainText('结束原因');

  ({ detail } = await open(page, 1));
  await expect(detail.locator('.logv2-d__mini')).toHaveCount(2);
  await expect(detail).toContainText('用时4.6s');
  await expect(detail).not.toContainText('tok/s');
  await expect(detail.getByText('TTFT', { exact: true })).toHaveCount(0);

  ({ detail } = await open(page, 2));
  await expect(detail.locator('.logv2-d__mini')).toHaveCount(2);
  await expect(detail).not.toContainText('输出速度');

  ({ detail } = await open(page, 3));
  await expect(detail.locator('.logv2-d__mini')).toHaveCount(2);
  await expect(detail).not.toContainText('未命中缓存');
  await expect(detail).not.toContainText('→');

  ({ detail } = await open(page, 4));
  const attempts = detail.locator('.logv2-d__attemptlist li');
  await expect(attempts).toHaveCount(2);
  await expect(attempts.nth(0)).toHaveText('第 1 次渠道 101失败');
  await expect(attempts.nth(1)).toHaveText('第 2 次渠道 104成功');
  await app.expectNoUnexpectedErrors();
});

test('generation tasks and failures show a summary and the next step', async ({
  page,
}) => {
  const app = await setup(page);
  await expectRouteReady(page, '/console/usage?tab=logs');

  let { detail } = await open(page, 5);
  await expect(detail).toContainText('执行中');
  await expect(detail).toContainText('预扣');
  await expect(detail).toContainText('在生成任务里查看');

  ({ detail } = await open(page, 6));
  await expect(detail).toContainText('完成');
  await expect(detail).toContainText('768p');
  await expect(detail).toContainText('3 分 10 秒');

  ({ detail } = await open(page, 7));
  await expect(detail).toContainText('完成');
  await expect(detail).not.toContainText('在生成任务里查看');

  ({ detail } = await open(page, 8));
  await expect(detail).toContainText('Key 预算用完，请求未发出');
  await expect(
    detail.getByRole('link', { name: '调整 Key 预算' }),
  ).toBeVisible();

  ({ detail } = await open(page, 9));
  await expect(detail).toContainText('504');
  await expect(detail).toContainText('≈152K估算');

  ({ detail } = await open(page, 10));
  await expect(detail).toContainText('2 次');
  await expect(detail.locator('.logv2-d__attemptlist li')).toHaveCount(3);

  // A client that hung up after dispatch: neutral, never "not sent".
  ({ detail } = await open(page, 11));
  await expect(detail).toContainText('客户端已断开');
  await expect(detail).not.toContainText('未发出');
  await expect(detail.locator('[data-tone="bad"]')).toHaveCount(0);
  const code = page
    .locator('.logv2-desktop-master tbody tr:not(.logv2-detail-row)')
    .nth(11)
    .locator('.logv2-code');
  await expect(code).toHaveText('499');
  await expect(code).toHaveAttribute('title', '499 客户端已断开');
  await expect(code.locator('.logv2-code__n--bad')).toHaveCount(0);
  await app.expectNoUnexpectedErrors();
});

test('a retried request lists every send, its timing and how it ended', async ({
  page,
}) => {
  const app = await setup(page);
  await expectRouteReady(page, '/console/usage?tab=logs');
  const { detail, row } = await open(page, 12);
  await expect(row.locator('.logv2-code__retry')).toHaveText('↻1');
  await expect(detail).toContainText('发送记录');
  const sends = detail.locator('.logv2-sends tbody tr');
  await expect(sends).toHaveCount(2);
  await expect(sends.nth(0).locator('td')).toHaveText([
    '#1',
    /^34/,
    '429',
    '0.21s',
    '—',
    '0.30s',
    '模型限流',
  ]);
  await expect(sends.nth(1).locator('td')).toHaveText([
    '#2',
    '93 · Channel B',
    '200',
    '0.62s',
    '1.8s',
    '4.9s',
    '成功',
  ]);
  await app.expectNoUnexpectedErrors();
});

for (const mobile of [false, true]) {
  test(`inspects a request and exports only on explicit request, ${mobile ? 'phone' : 'desktop'}`, async ({
    page,
  }) => {
    const app = await setup(page);
    if (mobile) await page.setViewportSize({ width: 390, height: 844 });
    await page.addInitScript(
      (theme) => localStorage.setItem('lazu.theme', theme),
      mobile ? 'dark' : 'light',
    );
    const operations = [];
    await page.route('**/api/log/capture/**', async (route) => {
      operations.push(route.request().method());
      if (route.request().method() === 'POST')
        return route.fulfill({
          body: new URL(route.request().url()).pathname.endsWith('/export/1')
            ? '{}'
            : 'abc',
          contentType: 'application/octet-stream',
        });
      return route.fulfill({
        json: {
          state: 'verified',
          part: 0,
          parts: [0, 2],
          bodies: [
            {
              side: 'client_request',
              send: 0,
              bytes: 3,
              complete: true,
              sha256:
                'ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad',
            },
            {
              side: 'upstream_response',
              representation: 'folded_json',
              send: 1,
              bytes: 2,
              observed_bytes: 540,
              complete: false,
              sha256:
                '44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a',
            },
            {
              side: 'fault_fragment',
              representation: 'raw_fragment',
              send: 1,
              bytes: 3,
              complete: false,
              sha256:
                'ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad',
            },
          ],
        },
      });
    });
    await expectRouteReady(page, '/console/usage?tab=logs');
    if (mobile) await page.locator('.logv2-pcards .logv2-pcard').nth(1).click();
    else await open(page, 1);
    const panel = page.locator(
      mobile ? '.logv2-psheet .logv2-d' : '.logv2-detail-row .logv2-d',
    );
    // One clean send adds nothing; what it cost sits with the request.
    await expect(panel.locator('.logv2-sends')).toHaveCount(0);
    for (const [label, amount] of [
      ['实际上游', 'Example Provider'],
      ['采购成本', '$0.0024'],
      ['毛利', '$0.0037 · 60.7%'],
    ]) {
      const term = panel.getByText(label, { exact: true });
      await expect(term).toBeVisible();
      await expect(term.locator('xpath=following-sibling::*[1]')).toHaveText(
        amount,
      );
    }
    expect(operations).toEqual([]);
    await panel.getByRole('button', { name: '查看归档' }).click();
    await expect(panel).toContainText('远端已校验');
    await expect(panel).toContainText('SSE 540 B → 合并后的 JSON');
    await expect(panel).toContainText('原始故障片段');
    await expect(panel.getByRole('button', { name: '导出内容' })).toHaveCount(
      2,
    );
    expect(operations).toEqual(['GET']);
    const download = page.waitForEvent('download');
    await panel.getByRole('button', { name: '导出原文' }).click();
    expect((await download).suggestedFilename()).toBe('capture-0-0.bin');
    expect(operations).toEqual(['GET', 'POST']);
    for (const index of [1, 2]) {
      const content = page.waitForEvent('download');
      await panel
        .getByRole('button', { name: '导出内容' })
        .nth(index - 1)
        .click();
      expect((await content).suggestedFilename()).toBe(
        `capture-0-${index}.bin`,
      );
    }
    expect(operations).toEqual(['GET', 'POST', 'POST', 'POST']);
    expect(
      await panel.evaluate((el) => el.scrollWidth <= el.clientWidth + 1),
    ).toBe(true);
    if (process.env.LOG_SCREENSHOT_DIR) {
      const prefix = process.env.LOG_SCREENSHOT_DIR;
      if (mobile)
        await page.screenshot({ path: `${prefix}/dispatch-mobile.png` });
      else await panel.screenshot({ path: `${prefix}/dispatch.png` });
    }
    await app.expectNoUnexpectedErrors();
  });
}
