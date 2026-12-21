import { expect, test } from '@playwright/test';
import { setupMockedApp } from './helpers/mock-app';

for (const theme of ['light', 'dark'] as const) {
  test.describe(theme, () => {
    test.beforeEach(async ({ page }) => {
      await setupMockedApp(page, { language: 'en' });
      await page.addInitScript((value) => {
        localStorage.setItem('lazu.theme', value);
      }, theme);
    });

    test('selecting text preserves control labels on inverted fills', async ({
      page,
    }) => {
      await page.goto('/console/personal');
      await expect(page.locator('.set-row').first()).toBeVisible();
      const labels = await page.evaluate(() => {
        const strip = document.createElement('div');
        strip.innerHTML = `
          <button class="lazu-button lazu-button--primary">Print</button>
          <a href="#" class="lazu-button lazu-button--primary"><span>Link</span></a>
          <button class="lazu-button lazu-button--danger">Delete</button>
          <button class="lazu-button lazu-button--success">Done</button>
          <span class="lazu-badge lazu-badge--solid">Badge</span>
        `;
        document.body.append(strip);
        const selection = window.getSelection()!;
        selection.selectAllChildren(strip);
        const result = Array.from(strip.children, (control) => {
          const label = control.firstElementChild ?? control;
          const selected = getComputedStyle(label, '::selection');
          return {
            text: label.textContent,
            included: selection.containsNode(label, true),
            normal: getComputedStyle(label).color,
            foreground: selected.color,
            wash: selected.backgroundColor,
          };
        });
        selection.removeAllRanges();
        strip.remove();
        return result;
      });
      for (const label of labels) {
        expect(label.included, label.text).toBe(true);
        expect(label.foreground, label.text).toBe(label.normal);
        expect(label.wash, label.text).not.toBe('rgba(0, 0, 0, 0)');
      }
    });

    test('personal settings controls retain their appearance in a portal', async ({
      page,
    }) => {
      await page.goto('/console/personal');
      await page
        .locator('.set-row')
        .filter({
          has: page.locator('.set-row__lb', { hasText: 'Low-balance alert' }),
        })
        .getByRole('button', { name: 'Edit', exact: true })
        .click();
      const dialog = page.getByRole('dialog');
      await expect(dialog).toBeVisible();
      const select = dialog.locator('.lazu-select-trigger');
      await expect(select).toHaveCSS('border-top-width', '1px');
      await expect(select).not.toHaveCSS(
        'background-color',
        'rgba(0, 0, 0, 0)',
      );
      await expect(select).toHaveCSS('height', '34px');
      await expect(select).toHaveCSS('border-radius', '6px');
      const cancel = dialog.getByRole('button', {
        name: 'Cancel',
        exact: true,
      });
      await expect(cancel).toHaveCSS('border-radius', '8px');
      await expect(cancel).toHaveCSS('height', '28px');
      // Header and footer are pinned; only the body scrolls.
      await expect(dialog).toHaveCSS('display', 'flex');
      await expect(dialog.locator('.lazu-modal-body')).toHaveCSS(
        'overflow-y',
        'auto',
      );
      await expect(dialog.locator('.lazu-modal-header')).toHaveCSS(
        'flex-shrink',
        '0',
      );
      await select.click();
      await expect(
        page.getByRole('option', { name: 'Webhook', exact: true }),
      ).toBeVisible();
      // The list is portalled to body but keeps the page's control recipe,
      // on one raised sheet at menu radius.
      const list = page.locator('.lazu-select-content');
      await expect(list).toHaveClass(/console-review-controls/);
      await expect(list).toHaveCSS('border-radius', '10px');
      await page.keyboard.press('Escape');
      await cancel.click();
      await expect(dialog).not.toBeVisible();
    });

    test('there is one switch: 36 by 20, ink when on', async ({ page }) => {
      await page.goto('/console/personal');
      const on = page.locator('.lazu-switch[data-checked]').first();
      await expect(on).toBeVisible();
      await expect(on).toHaveCSS('width', '36px');
      await expect(on).toHaveCSS('height', '20px');
      // The track is the evidence token, resolved in this theme.
      const colors = await on.evaluate((node) => {
        const probe = document.createElement('span');
        probe.style.background = 'var(--lazu-evidence)';
        node.parentElement?.append(probe);
        const expected = getComputedStyle(probe).backgroundColor;
        probe.remove();
        return { expected, track: getComputedStyle(node).backgroundColor };
      });
      expect(colors.track).toBe(colors.expected);
      await expect(on.locator('.lazu-switch__thumb')).toHaveCSS(
        'width',
        '16px',
      );
    });

    test('announcement Select owns its surface outside the review page list', async ({
      page,
    }) => {
      await page.goto('/console/announcements');
      const select = page.locator('.ann-editor .lazu-select-trigger').first();
      await expect(select).toBeVisible();
      await expect(select).toHaveCSS('border-top-width', '1px');
      await expect(select).not.toHaveCSS(
        'background-color',
        'rgba(0, 0, 0, 0)',
      );
      await select.click();
      await expect(page.getByRole('listbox')).toBeVisible();
      await page.keyboard.press('Escape');
    });

    test('legacy interaction aliases resolve to current theme tokens', async ({
      page,
    }) => {
      await page.goto('/console/models');
      await expect(page.locator('body')).toHaveAttribute('theme-mode', theme);
      const colors = await page.locator('body').evaluate((body) => {
        const style = getComputedStyle(body);
        const value = (name: string) => style.getPropertyValue(name).trim();
        return {
          hover: value('--app-row-hover'),
          surfaceHover: value('--lazu-surface-hover'),
          active: value('--app-row-active'),
          selected: value('--lazu-surface-selected'),
          focusRing: value('--lazu-focus-ring'),
          ring: value('--app-focus-ring'),
        };
      });
      // Rows hover and select on the neutral fills; the focus ring is the
      // field glow.
      expect(colors.hover).toBe(colors.surfaceHover);
      expect(colors.active).toBe(colors.selected);
      expect(colors.ring).toBe(`0 0 0 3px ${colors.focusRing}`);
    });
  });
}

test('below 768px a dialog is a bottom sheet with a 44px close', async ({
  page,
}) => {
  await page.setViewportSize({ width: 740, height: 900 });
  await setupMockedApp(page, { language: 'en' });
  await page.goto('/console/personal');
  await page
    .locator('.set-row')
    .filter({
      has: page.locator('.set-row__lb', { hasText: 'Low-balance alert' }),
    })
    .getByRole('button', { name: 'Edit', exact: true })
    .click();
  const dialog = page.getByRole('dialog');
  await expect(dialog).toHaveClass(/lazu-modal-content--sheet/);
  // Pinned to the bottom edge across the full width.
  await expect(dialog).toHaveCSS('bottom', '0px');
  await expect(dialog).toHaveCSS('left', '0px');
  await expect(dialog).toHaveCSS('width', '740px');
  const close = dialog.getByRole('button', { name: 'Close', exact: true });
  await expect(close).toHaveCSS('width', '44px');
  await expect(close).toHaveCSS('height', '44px');
  await expect(page.locator('.lazu-modal-grabber')).toHaveCount(0);
});

test('mobile sign-out asks once from the navigation sheet', async ({
  page,
}) => {
  let logouts = 0;
  await page.setViewportSize({ width: 390, height: 844 });
  await setupMockedApp(page, {
    language: 'en',
    payloadFor: (raw: string) => {
      if (new URL(raw).pathname === '/api/user/logout') {
        logouts++;
        return { success: true };
      }
      return undefined;
    },
  });
  await page.goto('/console/models');
  await page.locator('.mobile-console-menu-trigger').click();
  await page.getByRole('button', { name: 'Sign out', exact: true }).click();
  const confirm = page.getByRole('dialog', { name: 'Sign out?' });
  await expect(confirm).toBeVisible();
  expect(logouts).toBe(0);
  await confirm.getByRole('button', { name: 'Sign out', exact: true }).click();
  await expect.poll(() => logouts).toBe(1);
  await expect(page).toHaveURL(/\/login/);
});
