// @ts-nocheck
import { expect, test } from '@playwright/test';
import { expectRouteReady, setupMockedApp } from './helpers/mock-app';

const now = Math.floor(Date.now() / 1000);

const tasks = {
  items: [
    {
      id: 'mjob_running',
      kind: 'video',
      model: 'seedance-2.5',
      status: 'running',
      source: 'media_job',
      created_at: now - 102,
      started_at: now - 99,
      request_id: 'req_lazu_running',
      token_name: 'video-prod',
      prompt: '海边日落延时，镜头缓慢右移',
      progress: 40,
      spec: { seconds: 5, resolution: '720p', aspect_ratio: '16:9' },
      hold_microusd: 1155000,
      charge_microusd: 0,
      refund_microusd: 0,
    },
    {
      id: 'mjob_done',
      kind: 'video',
      model: 'seedance-2.5',
      status: 'succeeded',
      source: 'media_job',
      created_at: now - 3600,
      started_at: now - 3598,
      completed_at: now - 3430,
      request_id: 'req_lazu_done',
      token_name: 'video-prod',
      prompt: '按参考视频的运镜，纸船漂过池塘',
      spec: {
        seconds: 4,
        resolution: '480p',
        aspect_ratio: 'adaptive',
        reference_videos: 1,
        audio: false,
      },
      hold_microusd: 3502000,
      charge_microusd: 491235,
      refund_microusd: 3010765,
      artifact: {
        file_id: 'file-lazu-done',
        url: '/__test__/clip.mp4',
        mime_type: 'video/mp4',
        bytes: 2031309,
        expires_at: now + 18 * 3600 + 1800,
      },
    },
    {
      id: 'mjob_failed',
      kind: 'video',
      model: 'seedance-2.5',
      status: 'failed',
      source: 'media_job',
      created_at: now - 7200,
      completed_at: now - 7112,
      key_deleted: true,
      prompt: '舞者跟着鼓点转身',
      reference_urls: ['https://example.test/ref.png'],
      spec: { seconds: 10, resolution: '720p', reference_images: 1 },
      hold_microusd: 2310000,
      charge_microusd: 0,
      refund_microusd: 2310000,
      error: { code: 'video_provider_failed', message: 'rejected' },
    },
  ],
  total: 3,
  page: 1,
  page_size: 20,
  summary: {
    tasks: 3,
    spend_microusd: 491235,
    active: 1,
    active_hold_microusd: 1155000,
    failed: 1,
    refunded_microusd: 5320765,
    expiring_soon: 1,
  },
};

// A 1×1 PNG for the reference thumbnails.
const pixel = (route) =>
  route.fulfill({
    body: Buffer.from(
      'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=',
      'base64',
    ),
    contentType: 'image/png',
  });
const clip = (route) =>
  route.fulfill({ status: 200, contentType: 'video/mp4', body: '' });

test('生成任务 lists each job with its result, status and cost, and opens it under its row', async ({
  page,
}) => {
  const app = await setupMockedApp(page, {
    user: { id: 7, username: 'member', display_name: 'Member', role: 1 },
    payloadFor: (url) =>
      new URL(url).pathname === '/api/log/self/tasks'
        ? { data: tasks, message: '', success: true }
        : undefined,
  });
  await page.route('**/__test__/clip.mp4', clip);
  await page.route('https://example.test/**', pixel);
  await expectRouteReady(page, '/console/tasks');

  const rows = page.locator('tr.tk-row');
  await expect(rows).toHaveCount(3);
  await expect(rows.nth(0)).toContainText('生成中 40%');
  await expect(rows.nth(0)).toContainText('$1.155');
  await expect(rows.nth(0)).toContainText('预扣');
  await expect(rows.nth(1)).toContainText('参考视频 1');
  await expect(rows.nth(1)).toContainText('18 小时后过期');
  await expect(rows.nth(1).getByRole('link', { name: '下载' })).toBeVisible();
  await expect(rows.nth(2)).toContainText('已删除的 Key');
  await expect(rows.nth(2)).toContainText('已退回 $2.31');
  await expect(rows.nth(2).locator('img.tk-ref')).toHaveCount(1);

  await rows.nth(1).click();
  await expect(page).toHaveURL(/task=mjob_done/);
  const detail = page.locator('tr.tk-xp');
  await expect(detail).toContainText('$3.0108');
  await expect(detail).toContainText('mjob_done'.slice(0, 9));
  await expect(detail.locator('video')).toHaveCount(1);
  await expect(
    detail.getByRole('link', { name: '查看调用日志' }),
  ).toHaveAttribute('href', /request=req_lazu_done/);

  // The result opens in the viewer and Esc closes it.
  await detail.getByRole('button', { name: '查看结果' }).click();
  const viewer = page.getByRole('dialog', { name: '结果' });
  await expect(viewer).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(viewer).toHaveCount(0);

  await app.expectNoUnexpectedErrors();
});

test('administrators see every account in the platform view, with the user', async ({
  page,
}) => {
  const paths = [];
  const withUsers = {
    ...tasks,
    items: tasks.items.map((item, index) => ({
      ...item,
      user_id: 10 + index,
      username: ['alice', 'bob', 'carol'][index],
    })),
  };
  const app = await setupMockedApp(page, {
    consoleScope: 'platform:operations',
    payloadFor: (url) => {
      const { pathname } = new URL(url);
      if (pathname.startsWith('/api/log/')) paths.push(pathname);
      return pathname === '/api/log/tasks'
        ? { data: withUsers, message: '', success: true }
        : undefined;
    },
  });
  await page.route('**/__test__/clip.mp4', clip);
  await page.route('https://example.test/**', pixel);
  await expectRouteReady(page, '/console/tasks');

  await expect.poll(() => paths).toContain('/api/log/tasks');
  expect(paths).not.toContain('/api/log/self/tasks');
  await expect(page.getByRole('columnheader', { name: '用户' })).toBeVisible();
  const rows = page.locator('tr.tk-row');
  await expect(rows.nth(1)).toContainText('bob');
  await expect(rows.nth(1)).toContainText('#11');

  await rows.nth(1).click();
  const facts = page.locator('tr.tk-xp .tk-facts');
  await expect(facts).toContainText('bob #11');
  await expect(facts).toContainText('$0.4912');

  await app.expectNoUnexpectedErrors();
});

test('phones list jobs as cards and open one as a sheet', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const app = await setupMockedApp(page, {
    user: { id: 7, username: 'member', display_name: 'Member', role: 1 },
    payloadFor: (url) =>
      new URL(url).pathname === '/api/log/self/tasks'
        ? { data: tasks, message: '', success: true }
        : undefined,
  });
  await page.route('**/__test__/clip.mp4', clip);
  await page.route('https://example.test/**', pixel);
  await expectRouteReady(page, '/console/tasks');

  const cards = page.locator('.tk-pcard');
  await expect(cards).toHaveCount(3);
  await expect(cards.nth(0)).toContainText('无文件');
  await expect(cards.nth(1).getByRole('link', { name: '下载' })).toBeVisible();
  await cards.nth(1).locator('.tk-pcard__body').click();
  const sheet = page.getByRole('dialog', { name: 'seedance-2.5' });
  await expect(sheet).toContainText('纸船');
  await expect(sheet).toContainText('Task ID');
  await app.expectNoUnexpectedErrors();
});
