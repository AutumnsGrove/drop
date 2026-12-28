import { expect, test } from '@playwright/test';
import { expectAccessible, reset, seed } from './helpers';

// The desktop layout starts at 900 px (D19). Every screen is reachable at each width, and the
// boundary itself is checked, not only the pretty sizes: 899 is the phone and 900 is the computer.
for (const width of [390, 767, 768, 899, 900, 1280]) {
  test(`every screen is reachable and fits at ${width} px`, async ({ page, request }) => {
    await reset(request);
    await seed(request, 'notes-for-mum.txt', 'hello', '7');
    await page.setViewportSize({ width, height: 800 });

    await page.goto('/');
    await expect(page.getByRole('link', { name: /notes-for-mum\.txt/ })).toBeVisible();

    // Settings is reachable from the header at every width.
    await page.getByRole('link', { name: 'Settings' }).click();
    await expect(page.getByRole('heading', { name: 'Settings' })).toBeVisible();
    await expect(page.getByRole('button', { name: '7 days' })).toBeVisible();

    // And the files are reachable back from it.
    await page.getByRole('link', { name: 'Files' }).click();
    await expect(page.getByRole('link', { name: /notes-for-mum\.txt/ })).toBeVisible();

    // A file's own screen is reachable too, and offers its download.
    await page.getByRole('link', { name: /notes-for-mum\.txt/ }).click();
    await expect(page.getByRole('link', { name: 'Download' })).toBeVisible();
    await expect(page.getByRole('group', { name: 'Keep for' })).toBeVisible();

    // Nothing sticks out sideways.
    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth - window.innerWidth,
    );
    expect(overflow).toBeLessThanOrEqual(0);
    await expectAccessible(page);
  });
}
