import { expect, test, type Request } from '@playwright/test';
import { expectRouteReady, setupMockedApp } from './helpers/mock-app';

for (const width of [1280, 390]) {
  test(
    'dispatch preview is isolated from publishing at ' + width,
    async ({ page }) => {
      await page.setViewportSize({ width, height: 844 });
      const cfg = {
        revision: 8,
        pools: [
          {
            name: 'group-a',
            channels: ['alpha'],
            max_in_flight: 8,
            max_rpm: 72,
            rolling_rpm: true,
            adaptive: true,
          },
        ],
        policies: [
          {
            name: 'interactive',
            preferred: ['group-a'],
            soft_concurrency: 90,
            soft_rpm: 95,
            wait_ms: 2000,
          },
        ],
        bindings: [
          {
            lane: 'stable',
            model: 'chat-small',
            policy: 'interactive',
            mode: 'shadow',
          },
        ],
      };
      const writes: string[] = [];
      const reads: string[] = [];
      await setupMockedApp(page, {
        consoleScope: 'platform:operations',
        payloadFor: (url: string, req: Request) => {
          const path = new URL(url).pathname;
          if (path === '/api/model_ops/dispatch/preview') {
            writes.push(req.postData() || '');
            return {
              success: true,
              data: [
                {
                  preferred: ['alpha'],
                  backups: [],
                  inactive: ['beta'],
                  reasons: { beta: 'unavailable' },
                },
              ],
            };
          }
          if (path !== '/api/model_ops/dispatch') return undefined;
          if (req.method() === 'PUT') {
            writes.push(req.postData() || '');
            return { success: true, data: { revision: 9 } };
          }
          reads.push(url);
          return {
            success: true,
            data: {
              config: cfg,
              previous: { ...cfg, revision: 7, bindings: [] },
              runtime: {
                since: 1700000000,
                counts: [
                  { shadow_preferred: 33, shadow_overflow: 3, shadow_busy: 1 },
                ],
                pools: {
                  'group-a': {
                    in_flight: 4,
                    held: 1,
                    peak: 7,
                    rps: 2,
                    burst: 3,
                    remaining: 1,
                    probing: false,
                    limit: 8,
                    current_rpm: 32,
                    rolling_rpm: 56,
                    rpm: 72,
                    queued: 0,
                    observed_at: 1700000000,
                    paused: false,
                    stale: false,
                    rejections: 1,
                    pool: {
                      available: 2,
                      primary: {
                        samples: 2,
                        used_percent: 35,
                        reset_at: 1700001234,
                      },
                      unknown: 1,
                      exhausted: 1,
                      unavailable: 0,
                    },
                  },
                },
              },
            },
          };
        },
      });
      await expectRouteReady(page, '/console/model-ops');
      expect(reads).toEqual([]);
      await page
        .getByRole('button', { name: '更多', exact: true })
        .first()
        .click();
      await page.getByRole('menuitem', { name: '调度策略' }).click();
      const dialog = page.getByRole('dialog');
      await expect(dialog.getByText('33 / 3 / 1')).toBeVisible();
      await expect(dialog.getByText('4 / 8', { exact: true })).toBeVisible();
      await expect(
        dialog.getByText(/过去 60 秒已用 56 \/ 72 次/),
      ).toBeVisible();
      const fits = async () =>
        expect(
          await dialog.evaluate(
            (el) =>
              el.scrollWidth <= el.clientWidth + 1 &&
              el.getBoundingClientRect().width <= window.innerWidth + 1,
          ),
        ).toBe(true);
      await fits();
      if (process.env.DISPATCH_SCREENSHOTS)
        await page.screenshot({
          animations: 'disabled',
          path: process.env.DISPATCH_SCREENSHOTS + '/monitor-' + width + '.png',
        });
      await dialog.getByRole('button', { name: '共享组', exact: true }).click();
      const rolling = dialog.getByRole('switch', {
        name: '同时限制滚动 60 秒请求量',
      });
      await expect(rolling).toBeChecked();
      await rolling.click();
      await dialog.getByLabel('并发硬上限').fill('6');
      await rolling.scrollIntoViewIfNeeded();
      await expect(rolling).not.toBeChecked();
      await fits();
      if (process.env.DISPATCH_SCREENSHOTS)
        await page.screenshot({
          animations: 'disabled',
          path: process.env.DISPATCH_SCREENSHOTS + '/edit-' + width + '.png',
        });
      await dialog
        .getByRole('button', { name: '模型绑定', exact: true })
        .click();
      await dialog.getByRole('switch', { name: '按会话灰度' }).click();
      await dialog.getByRole('combobox', { name: '状态', exact: true }).click();
      await page.getByRole('option', { name: '启用', exact: true }).click();
      await expect(dialog.getByLabel('灰度比例 %')).toHaveValue('1');
      await dialog.getByLabel('灰度比例 %').fill('5');
      await fits();
      if (process.env.DISPATCH_SCREENSHOTS)
        await page.screenshot({
          animations: 'disabled',
          path: process.env.DISPATCH_SCREENSHOTS + '/binding-' + width + '.png',
        });
      await dialog.getByRole('button', { name: '预览变更' }).click();
      await expect(dialog.getByText(/按会话 5%/)).toBeVisible();
      await expect(dialog.getByText(/无独立备用/)).toBeVisible();
      await expect(dialog.getByText(/无可用模型路由/)).toBeVisible();
      await fits();
      expect(writes).toHaveLength(1);
      expect(JSON.parse(writes[0])).toEqual({
        ...cfg,
        revision: 9,
        pools: [{ ...cfg.pools[0], max_in_flight: 6, rolling_rpm: false }],
        bindings: [
          {
            ...cfg.bindings[0],
            mode: 'active',
            percent: 5,
            session_rollout: true,
          },
        ],
      });
      if (process.env.DISPATCH_SCREENSHOTS)
        await page.screenshot({
          animations: 'disabled',
          path: process.env.DISPATCH_SCREENSHOTS + '/preview-' + width + '.png',
        });
      await dialog.getByRole('button', { name: '发布版本 9' }).click();
      await expect(dialog).toHaveCount(0);
      expect(writes).toEqual([writes[0], writes[0]]);
    },
  );
}
