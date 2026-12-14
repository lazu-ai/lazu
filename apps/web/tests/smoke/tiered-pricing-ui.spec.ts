import { expect, test } from '@playwright/test';
import {
  catalogFromPricingRows,
  expectRouteReady,
  setupMockedApp,
} from './helpers/mock-app';

const okBuckets = Array.from({ length: 84 }, (_, index) => ({
  index,
  start_at: new Date(Date.now() - (84 - index) * 7200_000).toISOString(),
  source: 'sample',
  success_rate: 1,
  tone: 'ok',
}));

const tieredModels = [
  {
    model_name: 'claude-haiku-5-5',
    maker: 'anthropic',
    maker_rank: 0,
    vendor_id: 1,
    context_length: 1_000_000,
    released_at: 1791590400,
    supported_endpoint_types: ['anthropic', 'openai'],
    input_per_mtok: 0.1,
    output_per_mtok: 0.5,
    lanes: [
      {
        channel_group: 'stable',
        available: true,
        input_per_mtok: 0.1,
        output_per_mtok: 0.5,
        context_tier: { threshold: 100_000, input: 0.5, output: 2.5 },
        health: {
          status: 'available',
          availability: 0.998,
          latency_p95_ms: 920,
          output_tps: 164,
          buckets: okBuckets,
        },
      },
    ],
  },
  {
    model_name: 'claude-sonnet-5-5',
    maker: 'anthropic',
    maker_rank: 0,
    vendor_id: 1,
    context_length: 1_000_000,
    released_at: 1793491200,
    supported_endpoint_types: ['anthropic', 'openai'],
    input_per_mtok: 2,
    output_per_mtok: 10,
    lanes: [
      {
        channel_group: 'stable',
        available: true,
        input_per_mtok: 2,
        output_per_mtok: 10,
        health: {
          status: 'available',
          availability: 0.999,
          latency_p95_ms: 1400,
          output_tps: 96,
          buckets: okBuckets,
        },
      },
    ],
  },
  {
    model_name: 'claude-opus-5-5',
    maker: 'anthropic',
    maker_rank: 0,
    vendor_id: 1,
    context_length: 1_000_000,
    released_at: 1793491200,
    supported_endpoint_types: ['anthropic', 'openai'],
    input_per_mtok: 4,
    output_per_mtok: 20,
    lanes: [
      {
        channel_group: 'stable',
        available: true,
        input_per_mtok: 4,
        output_per_mtok: 20,
        health: {
          status: 'available',
          availability: 0.999,
          latency_p95_ms: 2050,
          output_tps: 82,
          buckets: okBuckets,
        },
      },
      {
        channel_group: 'agent',
        available: true,
        input_per_mtok: 1.72,
        output_per_mtok: 8.6,
        health: {
          status: 'available',
          availability: 0.992,
          buckets: okBuckets,
        },
      },
    ],
  },
  {
    model_name: 'gemini-3.1-pro-preview',
    maker: 'google',
    maker_rank: 1,
    vendor_id: 3,
    context_length: 1_000_000,
    released_at: 1786752000,
    supported_endpoint_types: ['gemini', 'openai'],
    input_per_mtok: 2,
    output_per_mtok: 12,
    lanes: [
      {
        channel_group: 'stable',
        available: true,
        input_per_mtok: 2,
        output_per_mtok: 12,
        context_tier: { threshold: 200_000, input: 4, output: 18 },
        health: {
          status: 'available',
          availability: 0.999,
          latency_p95_ms: 2410,
          output_tps: 74,
          buckets: okBuckets,
        },
      },
    ],
  },
  {
    model_name: 'gpt-6-sol',
    maker: 'openai',
    maker_rank: 2,
    vendor_id: 2,
    context_length: 1_050_000,
    released_at: 1790812800,
    supported_endpoint_types: ['openai', 'openai-response'],
    input_per_mtok: 2,
    output_per_mtok: 10,
    lanes: [
      {
        channel_group: 'stable',
        available: true,
        input_per_mtok: 2,
        output_per_mtok: 10,
        context_tier: { threshold: 272_000, input: 4, output: 15 },
        health: {
          status: 'available',
          availability: 0.999,
          latency_p95_ms: 1840,
          output_tps: 112,
          buckets: okBuckets,
        },
      },
      {
        channel_group: 'agent',
        available: true,
        input_per_mtok: 0.36,
        output_per_mtok: 1.8,
        health: {
          status: 'available',
          availability: 0.991,
          buckets: okBuckets,
        },
      },
    ],
  },
  {
    model_name: 'gemini-4-carbon',
    maker: 'google',
    maker_rank: 1,
    vendor_id: 3,
    context_length: 1_000_000,
    released_at: 1793491200,
    supported_endpoint_types: ['gemini', 'openai'],
    input_per_mtok: 4,
    output_per_mtok: 20,
    lanes: [
      {
        channel_group: 'stable',
        available: true,
        input_per_mtok: 4,
        output_per_mtok: 20,
        health: {
          status: 'available',
          availability: 0.999,
          latency_p95_ms: 3120,
          output_tps: 68,
          buckets: okBuckets,
        },
      },
    ],
  },
];

const catalogVendors = [
  { id: 1, name: 'Anthropic' },
  { id: 2, name: 'OpenAI' },
  { id: 3, name: 'Google' },
];

test('C1 model plaza shows dual micro-price cells for tiered lanes and leaves flat models unchanged', async ({
  page,
}) => {
  const app = await setupMockedApp(page, {
    plazaView: 'cards',
    payloadFor: (url: string) => {
      const { pathname } = new URL(url);
      if (pathname === '/api/user/models/catalog') {
        return catalogFromPricingRows(tieredModels, catalogVendors);
      }
      return undefined;
    },
  });
  await expectRouteReady(page, '/console/models');

  const haikuCard = page.locator('.plaza-card', {
    hasText: 'claude-haiku-5-5',
  });
  await expect(haikuCard.locator('.plaza-tier-chip')).toContainText('>100K 5×');
  await expect(haikuCard.locator('.plaza-tierpair')).toContainText('≤100K');
  await expect(haikuCard.locator('.plaza-tierpair')).toContainText(
    '$0.10 / $0.50',
  );
  await expect(haikuCard.locator('.plaza-tierpair')).toContainText('>100K');
  await expect(haikuCard.locator('.plaza-tierpair')).toContainText(
    '$0.50 / $2.50',
  );

  const geminiCard = page.locator('.plaza-card', {
    hasText: 'gemini-3.1-pro-preview',
  });
  await expect(geminiCard.locator('.plaza-tier-chip')).toContainText(
    '>200K 2×',
  );
  await expect(geminiCard.locator('.plaza-tierpair')).toContainText('2×/1.5×');
  await expect(geminiCard.locator('.plaza-tierpair')).toContainText(
    '$4.00 / $18.00',
  );

  const flatCard = page.locator('.plaza-card', { hasText: 'gemini-4-carbon' });
  await expect(flatCard.locator('.plaza-tier-chip')).toHaveCount(0);
  await expect(flatCard.locator('.plaza-tierpair')).toHaveCount(0);
  await app.expectNoUnexpectedErrors();
});

test('U3 usage log shows quiet threshold prefix and Model-column tiered facts without extra banners', async ({
  page,
}) => {
  const app = await setupMockedApp(page, {
    user: { id: 7, username: 'jessy', display_name: 'Jessy', role: 1 },
    payloadFor: (url: string) => {
      const { pathname } = new URL(url);
      if (pathname === '/api/log/' || pathname === '/api/log/self/') {
        return {
          success: true,
          message: '',
          data: {
            items: [
              {
                id: 101,
                type: 2,
                created_at: Math.floor(Date.now() / 1000) - 180,
                model_name: 'claude-sonnet-5-5',
                token_name: 'cc-work',
                prompt_tokens: 118400,
                completion_tokens: 2600,
                use_time: 2,
                is_stream: true,
                group: 'stable',
                amount_microusd: 89400,
                request_id: 'req_flat_101',
                other: JSON.stringify({
                  duration_ms: 2100,
                  ttft_ms: 820,
                  status_code: 200,
                  request_path: '/v1/messages',
                }),
                line_items: JSON.stringify({
                  line_items: [
                    {
                      dimension: 'input',
                      quantity: 118400,
                      unit_microusd: 2000000,
                      amount_microusd: 63400,
                    },
                    {
                      dimension: 'output',
                      quantity: 2600,
                      unit_microusd: 10000000,
                      amount_microusd: 26000,
                    },
                  ],
                }),
              },
              {
                id: 102,
                type: 2,
                created_at: Math.floor(Date.now() / 1000) - 360,
                model_name: 'claude-haiku-5-5',
                token_name: 'cc-work',
                prompt_tokens: 165400,
                completion_tokens: 3900,
                use_time: 2,
                is_stream: true,
                group: 'stable',
                amount_microusd: 25800,
                request_id: 'req_tiered_102',
                other: JSON.stringify({
                  duration_ms: 1940,
                  ttft_ms: 520,
                  status_code: 200,
                  request_path: '/v1/messages',
                }),
                line_items: JSON.stringify({
                  context_tier: { threshold: 100000, input_tokens: 165400 },
                  line_items: [
                    {
                      dimension: 'input',
                      quantity: 14200,
                      unit_microusd: 500000,
                      amount_microusd: 7100,
                    },
                    {
                      dimension: 'cache_read',
                      quantity: 148800,
                      unit_microusd: 50000,
                      amount_microusd: 7440,
                    },
                    {
                      dimension: 'cache_write_5m',
                      quantity: 2400,
                      unit_microusd: 625000,
                      amount_microusd: 1500,
                    },
                    {
                      dimension: 'output',
                      quantity: 3900,
                      unit_microusd: 2500000,
                      amount_microusd: 9750,
                    },
                  ],
                }),
              },
            ],
            page: 1,
            page_size: 20,
            total: 2,
          },
        };
      }
      return undefined;
    },
  });
  await expectRouteReady(page, '/console/usage?tab=logs');

  const tieredRow = page.locator('.logv2-desktop-master tbody tr.logv2-row', {
    hasText: 'claude-haiku-5-5',
  });
  await expect(tieredRow.locator('.logv2-cost__tier')).toHaveText('>100K');
  await tieredRow.click();

  const detail = page.locator('.logv2-desktop-master .logv2-d');
  await expect(detail).toBeVisible();
  await expect(detail.locator('.logv2-d__tierval')).toContainText('>100K');
  await expect(detail.locator('.logv2-d__rates')).toContainText('$0.50');
  await expect(detail.locator('.logv2-d__rates')).toContainText('$0.05');
  await expect(detail.locator('.logv2-d__rates')).toContainText('$2.50');
  await app.expectNoUnexpectedErrors();
});

test('K4 connect modal shows trigger tier dot and interactive ≤100K / >200K popover switch', async ({
  page,
}) => {
  const app = await setupMockedApp(page, {
    payloadFor: (url: string) => {
      const { pathname } = new URL(url);
      if (pathname === '/api/user/models/catalog') {
        return catalogFromPricingRows(tieredModels, catalogVendors);
      }
      if (pathname.endsWith('/reveal')) {
        return { success: true, data: { key: 'sk-fake-k4' } };
      }
      if (pathname === '/api/token/') {
        return {
          success: true,
          data: {
            items: [
              {
                id: 1,
                name: 'cc-work',
                product: 'claude-code',
                key: 'sk-fake-k4',
                status: 1,
                status_code: 1,
                version: 3,
                expired_time: -1,
                remain_quota: 1000000,
                secret_available: true,
                can_reveal_key: true,
                vendor_groups: {},
                model_lanes: {},
                capabilities: { can_update: true },
              },
            ],
            total: 1,
            page: 1,
            page_size: 10,
          },
        };
      }
      return undefined;
    },
  });
  await expectRouteReady(page, '/console/token');
  await page.locator('.tok-rowmore').first().click();
  await page.getByRole('menuitem', { name: '接入', exact: true }).click();

  const dialog = page.locator('.tok-connect');
  await expect(dialog).toBeVisible();
  const haikuSlot = dialog.locator(
    '.tok-connect__field:has(#tok-connect-light-label)',
  );
  await expect(haikuSlot.locator('.tok-model__ctier')).toHaveText('>100K 5×');

  await haikuSlot.locator('.tok-model__trigger').click();
  const pop = page.locator('.tok-model__pop--tiered');
  await expect(pop).toBeVisible();
  await expect(pop.locator('.tok-model__colhead')).toContainText('≤100K');

  await pop.getByRole('button', { name: '>200K 价' }).click();
  await expect(pop.locator('.tok-model__colhead')).toContainText('>200K');
  const haikuOption = pop.getByRole('option', { name: /claude-haiku-5-5/ });
  await expect(haikuOption).toContainText('$0.5 / $2.5');
  await expect(haikuOption).toContainText('5×');

  const sonnetOption = pop.getByRole('option', { name: /claude-sonnet-5-5/ });
  await expect(sonnetOption).toContainText('$2 / $10');
  await expect(sonnetOption).toContainText('平价');
  await app.expectNoUnexpectedErrors();
});

test('plaza cards, connect modal, and overview stay within horizontal bounds on desktop and mobile', async ({
  page,
}) => {
  const stressModels = [
    {
      ...tieredModels[0],
      lanes: [
        {
          ...tieredModels[0].lanes[0],
          health: {
            ...tieredModels[0].lanes[0].health,
            status: 'unavailable',
            availability: 0.74,
          },
        },
      ],
    },
    {
      model_name: 'gpt-6.2-astra',
      maker: 'openai',
      maker_rank: 1,
      vendor_id: 2,
      context_length: 1_050_000,
      released_at: 1795046400,
      is_new_release: true,
      supported_endpoint_types: ['openai', 'openai-response'],
      input_per_mtok: 8,
      output_per_mtok: 40,
      lanes: [
        {
          channel_group: 'stable',
          available: true,
          input_per_mtok: 8,
          output_per_mtok: 40,
          context_tier: { threshold: 272_000, input: 16, output: 80 },
          health: {
            status: 'available',
            availability: 0.999,
            latency_p95_ms: 1840,
            output_tps: 112,
            buckets: okBuckets,
          },
        },
      ],
    },
    ...tieredModels.slice(1),
  ];

  const app = await setupMockedApp(page, {
    plazaView: 'cards',
    payloadFor: (url: string) => {
      const { pathname } = new URL(url);
      if (pathname === '/api/user/models/catalog') {
        return catalogFromPricingRows(stressModels, catalogVendors);
      }
      if (pathname.endsWith('/reveal')) {
        return { success: true, data: { key: 'sk-fake-k4' } };
      }
      if (pathname === '/api/token/') {
        return {
          success: true,
          data: {
            items: [
              {
                id: 1,
                name: 'cc-work',
                product: 'claude-code',
                key: 'sk-fake-k4',
                status: 1,
                status_code: 1,
                version: 3,
                expired_time: -1,
                remain_quota: 1000000,
                secret_available: true,
                can_reveal_key: true,
                vendor_groups: {},
                model_lanes: {},
                capabilities: { can_update: true },
              },
            ],
            total: 1,
            page: 1,
            page_size: 10,
          },
        };
      }
      return undefined;
    },
  });

  // Model Plaza on desktop (1280px) and mobile (375px): no card or tier cell overflows.
  for (const viewport of [
    { width: 1280, height: 800 },
    { width: 375, height: 812 },
  ]) {
    await page.setViewportSize(viewport);
    await expectRouteReady(page, '/console/models');
    const plazaIssues = await page.evaluate(() => {
      const problems: string[] = [];
      if (
        document.documentElement.scrollWidth >
        document.documentElement.clientWidth + 1
      ) {
        problems.push(
          `doc overflow: ${document.documentElement.scrollWidth} > ${document.documentElement.clientWidth}`,
        );
      }
      document.querySelectorAll('.plaza-card').forEach((card) => {
        const cr = card.getBoundingClientRect();
        if (card.scrollWidth > card.clientWidth + 2) {
          problems.push(
            `card scrollWidth ${card.scrollWidth} > ${card.clientWidth}`,
          );
        }
        card
          .querySelectorAll(
            '.plaza-card__top, .plaza-card__meta, .plaza-card__lanes, .plaza-tierpair__cell, .plaza-tierpair__val',
          )
          .forEach((child) => {
            const r = child.getBoundingClientRect();
            if (r.right > cr.right + 2) {
              problems.push(
                `${child.className} escapes card right by ${Math.round(r.right - cr.right)}px`,
              );
            }
          });
      });
      document.querySelectorAll('.plaza-tierpair__cell').forEach((cell) => {
        if (cell.scrollWidth > cell.clientWidth + 2) {
          problems.push(
            `tier cell overflow: ${cell.scrollWidth} > ${cell.clientWidth}`,
          );
        }
      });
      return problems;
    });
    expect(plazaIssues).toEqual([]);
  }

  // Platform Overview on 375px mobile: zero horizontal overflow.
  await page.setViewportSize({ width: 375, height: 812 });
  await expectRouteReady(page, '/console');
  const overviewOverflow = await page.evaluate(
    () =>
      document.documentElement.scrollWidth -
      document.documentElement.clientWidth,
  );
  expect(overviewOverflow).toBeLessThanOrEqual(1);

  // ConnectModal on 375px mobile: hidden price column also hides preview toggle + footer.
  await expectRouteReady(page, '/console/token');
  await page.locator('.tok-card .tok-rowmore').first().click();
  await page.getByRole('menuitem', { name: '接入', exact: true }).click();
  const haikuTrigger = page.locator(
    '.tok-connect__field:has(#tok-connect-light-label) .tok-model__trigger',
  );
  await haikuTrigger.click();
  const mobilePop = page.locator('.tok-model__pop--tiered');
  await expect(mobilePop).toBeVisible();
  await expect(mobilePop.locator('.tok-model__ctx-seg')).toBeHidden();
  await expect(mobilePop.locator('.tok-model__foot')).toBeHidden();

  await app.expectNoUnexpectedErrors();
});
