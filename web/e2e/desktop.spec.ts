import { expect, test } from '@playwright/test';
import { BASE_URL, expectAccessible, reset, seed } from './helpers';

// The desktop frames from mockups/: desktop (two panes, the selected file in the aside) and
// desktop-drag (the drop overlay).

test.beforeEach(async ({ request }) => {
  await reset(request);
});

test('two panes: the list on the left, the selected file on the right', async ({
  page,
  request,
}) => {
  await seed(request, 'holiday-photos.zip', 'a'.repeat(64), '30');
  await seed(request, 'lease-signed.pdf', 'b'.repeat(32), 'keep');
  await seed(request, 'bike-ride.mp4', 'c'.repeat(16), '1');
  await seed(request, 'notes-for-mum.txt', 'hello', '7');

  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Your files' })).toBeVisible();
  await expect(page.getByText(/of 35 GB used\. Drag files anywhere to upload\./)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Add a file' })).toBeVisible();
  await expect(page.getByRole('textbox', { name: 'Search files' })).toBeVisible();
  // No search pill or floating plus button on a computer.
  await expect(page.getByRole('button', { name: 'Upload a file' })).toHaveCount(0);

  const aside = page.getByRole('complementary', { name: 'Selected file' });
  // Newest upload first, and it is in the aside until another is picked.
  await expect(aside.getByRole('heading', { name: 'notes-for-mum.txt' })).toBeVisible();
  await expect(aside.getByText('Expires in 7 days')).toBeVisible();
  await expectAccessible(page);

  // Click a card: the aside follows and the address names the file.
  await page.getByRole('link', { name: /lease-signed\.pdf/ }).click();
  await expect(page).toHaveURL(new RegExp(`^${BASE_URL}/f/[a-z2-7]+$`));
  await expect(aside.getByRole('heading', { name: 'lease-signed.pdf' })).toBeVisible();
  await expect(aside.getByText('Kept until you delete it')).toBeVisible();
  await expectAccessible(page);

  // Keep changes from the aside.
  const keep = aside.getByRole('group', { name: 'Keep for' });
  await keep.getByRole('button', { name: '30 days' }).click();
  await expect(keep.getByRole('button', { name: '30 days' })).toHaveAttribute(
    'aria-pressed',
    'true',
  );

  // Delete confirms in a centred dialog, then the screen is the bare list again.
  await aside.getByRole('button', { name: 'Delete file' }).click();
  const dialog = page.getByRole('dialog', { name: 'Delete this file?' });
  await expect(dialog).toBeVisible();
  await expectAccessible(page);
  await dialog.getByRole('button', { name: 'Delete', exact: true }).click();
  await expect(dialog).toHaveCount(0);
  await expect(page).toHaveURL(`${BASE_URL}/`);
  await expect(page.getByRole('link', { name: /lease-signed\.pdf/ })).toHaveCount(0);
  await expect(aside.getByRole('heading', { name: 'notes-for-mum.txt' })).toBeVisible();
});

test('search in the header filters the grid', async ({ page, request }) => {
  await seed(request, 'holiday-photos.zip', 'zip', '7');
  await seed(request, 'lease-signed.pdf', 'pdf', '7');
  await page.goto('/');
  await page.getByRole('textbox', { name: 'Search files' }).fill('lease');
  await expect(page.getByRole('link', { name: /lease-signed\.pdf/ })).toBeVisible();
  await expect(page.getByRole('link', { name: /holiday-photos\.zip/ })).toHaveCount(0);
  await page.getByRole('textbox', { name: 'Search files' }).fill('');
  await expect(page.getByRole('link', { name: /holiday-photos\.zip/ })).toBeVisible();
});

test('dragging files shows the drop overlay, and dropping uploads them', async ({ page }) => {
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Nothing here yet' })).toBeVisible();

  const dataTransfer = await page.evaluateHandle(() => {
    const dt = new DataTransfer();
    dt.items.add(new File(['dropped bytes'], 'dropped-notes.txt', { type: 'text/plain' }));
    return dt;
  });
  await page.dispatchEvent('body', 'dragenter', { dataTransfer });
  const overlay = page.locator('.drop');
  await expect(overlay).toBeVisible();
  await expect(overlay).toContainText('Drop to upload');
  await expect(overlay).toContainText('1 file, kept for 7 days');
  await expectAccessible(page);

  await page.dispatchEvent('body', 'drop', { dataTransfer });
  await expect(page.locator('.drop')).toHaveCount(0);
  await expect(page.getByRole('link', { name: /dropped-notes\.txt/ })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Nothing here yet' })).toHaveCount(0);
});

test('Add a file opens the picker and uploads', async ({ page }) => {
  await page.goto('/');
  const [chooser] = await Promise.all([
    page.waitForEvent('filechooser'),
    page.getByRole('button', { name: 'Add a file' }).click(),
  ]);
  await chooser.setFiles({
    name: 'picked.pdf',
    mimeType: 'application/pdf',
    buffer: Buffer.from('pdf bytes'),
  });
  await expect(page.getByRole('link', { name: /picked\.pdf/ })).toBeVisible();
  await expect(page.locator('.list').getByText('Expires in 7 days')).toBeVisible();
});

test('sharing in the aside: a link and its warning, with no sideways overflow', async ({
  page,
  request,
}) => {
  await seed(request, 'lease-signed.pdf', 'pdf bytes', 'keep');
  await page.goto('/');
  const aside = page.getByRole('complementary', { name: 'Selected file' });
  await aside.getByRole('button', { name: 'Share with a link' }).click();
  await expect(aside.getByRole('heading', { name: 'Shared by link' })).toBeVisible();
  await expect(aside.locator('.link')).toHaveText(/^http.*\/d\/[a-z2-7]{26}$/);
  await expect(aside).toContainText('Anyone with this link can download the file.');
  await expect(aside.getByRole('button', { name: 'Copy link' })).toBeVisible();
  await expect(aside.getByRole('button', { name: 'Stop sharing' })).toBeVisible();
  const overflow = await page.evaluate(
    () => document.documentElement.scrollWidth - window.innerWidth,
  );
  expect(overflow).toBeLessThanOrEqual(0);
  await expectAccessible(page);
});
