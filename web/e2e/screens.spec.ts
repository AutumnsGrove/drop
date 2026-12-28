import fs from 'node:fs';
import { expect, test } from '@playwright/test';
import { SIGNAL_DIR } from '../playwright.config';
import { BASE_URL, expectAccessible, reset, seed } from './helpers';

// The phone frames from mockups/: empty, the list, uploading, too big, a file, the delete confirm
// and settings, each a named state with axe run on it.

test.beforeEach(async ({ request }) => {
  await reset(request);
});

test('empty: nothing here yet, then an upload appears', async ({ page }) => {
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Nothing here yet' })).toBeVisible();
  // The header carries the app's own icon, not a placeholder.
  await expect(page.locator('.brand img')).toHaveAttribute('src', '/icon-192.png');
  await expect(page.locator('.brand img')).toBeVisible();
  await expect(
    page.getByText('Add a file and it waits on your server until you pick it up somewhere else.'),
  ).toBeVisible();
  await expect(page.getByText('0 B of 35 GB used').filter({ visible: true })).toBeVisible();
  await expectAccessible(page);

  await page.locator('input[type=file]').setInputFiles({
    name: 'notes-for-mum.txt',
    mimeType: 'text/plain',
    buffer: Buffer.from('hello there'),
  });
  await expect(page.getByRole('link', { name: /notes-for-mum\.txt/ })).toBeVisible();
  await expect(page.getByText('Expires in 7 days').filter({ visible: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Nothing here yet' })).toHaveCount(0);
  await expect(page.getByText(/of 35 GB used/).filter({ visible: true })).toBeVisible();
  await expectAccessible(page);
});

test('files: list, search, open, change keep, delete with a confirm', async ({ page, request }) => {
  await seed(request, 'holiday-photos.zip', 'zip bytes', '30');
  const pdf = await seed(request, 'lease-signed.pdf', 'pdf bytes', 'keep');
  await seed(request, 'notes-for-mum.txt', 'text bytes', '1');

  await page.goto('/');
  await expect(page.getByRole('link', { name: /holiday-photos\.zip/ })).toBeVisible();
  await expect(page.getByText('Expires in 30 days').filter({ visible: true })).toBeVisible();
  await expect(page.getByText('Kept until you delete it').filter({ visible: true })).toBeVisible();
  await expect(page.getByText('Expires tomorrow').filter({ visible: true })).toBeVisible();
  await expectAccessible(page);

  // Search narrows the list to what matches, and says so when nothing does.
  const search = page.getByRole('textbox', { name: 'Search files' });
  await search.fill('lease');
  await expect(page.getByRole('link', { name: /lease-signed\.pdf/ })).toBeVisible();
  await expect(page.getByRole('link', { name: /holiday-photos\.zip/ })).toHaveCount(0);
  await search.fill('zzzz');
  await expect(page.getByText('No files match that search.')).toBeVisible();
  await search.fill('');

  // Open a file.
  await page.getByRole('link', { name: /lease-signed\.pdf/ }).click();
  await expect(page).toHaveURL(new RegExp(`^${BASE_URL}/f/[a-z2-7]+$`));
  await expect(page.getByRole('heading', { name: 'lease-signed.pdf' })).toBeVisible();
  await expect(page.getByText(/added today/).filter({ visible: true })).toBeVisible();

  const keep = page.getByRole('group', { name: 'Keep for' });
  await expect(keep.getByRole('button', { name: 'Keep', exact: true })).toHaveAttribute(
    'aria-pressed',
    'true',
  );

  // Download is the file's own bytes through the API.
  const href = await page.getByRole('link', { name: 'Download' }).getAttribute('href');
  expect(href).toBe(`/api/files/${pdf.id}/download`);
  const download = await request.get(href!);
  expect(download.status()).toBe(200);
  expect(await download.text()).toBe('pdf bytes');
  await expectAccessible(page);

  // Change keep: the chip moves, and the choice survives a reload.
  await keep.getByRole('button', { name: '30 days' }).click();
  await expect(keep.getByRole('button', { name: '30 days' })).toHaveAttribute(
    'aria-pressed',
    'true',
  );
  await expect(keep.getByRole('button', { name: 'Keep', exact: true })).toHaveAttribute(
    'aria-pressed',
    'false',
  );
  await page.reload();
  await expect(keep.getByRole('button', { name: '30 days' })).toHaveAttribute(
    'aria-pressed',
    'true',
  );

  // Delete confirms first: "Keep it" leaves the file alone, focused by default.
  await page.getByRole('button', { name: 'Delete file' }).click();
  const dialog = page.getByRole('dialog', { name: 'Delete this file?' });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByText(/lease-signed\.pdf is removed from your server/)).toBeVisible();
  await expect(dialog.getByText('You cannot undo this.')).toBeVisible();
  await expect(dialog.getByRole('button', { name: 'Keep it' })).toBeFocused();
  await expectAccessible(page);
  await dialog.getByRole('button', { name: 'Keep it' }).click();
  await expect(dialog).toHaveCount(0);
  await expect(page.getByRole('heading', { name: 'lease-signed.pdf' })).toBeVisible();

  // Escape closes the sheet as well.
  await page.getByRole('button', { name: 'Delete file' }).click();
  await expect(dialog).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);

  // And confirming deletes: back to the list, the file gone.
  await page.getByRole('button', { name: 'Delete file' }).click();
  await dialog.getByRole('button', { name: 'Delete', exact: true }).click();
  await expect(dialog).toHaveCount(0);
  await expect(page).toHaveURL(`${BASE_URL}/`);
  await expect(page.getByRole('link', { name: /lease-signed\.pdf/ })).toHaveCount(0);
  await expect(page.getByRole('link', { name: /holiday-photos\.zip/ })).toBeVisible();
});

test('uploading: a progress row with Stop while it runs', async ({ page }) => {
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Nothing here yet' })).toBeVisible();

  let release!: () => void;
  const gate = new Promise<void>((resolve) => (release = resolve));
  await page.route('**/api/files', async (route) => {
    if (route.request().method() === 'POST') await gate;
    await route.continue();
  });

  await page.locator('input[type=file]').setInputFiles({
    name: 'garden-timelapse.mov',
    mimeType: 'video/quicktime',
    buffer: Buffer.alloc(64 * 1024, 1),
  });

  await expect(page.getByText('garden-timelapse.mov')).toBeVisible();
  await expect(page.getByRole('progressbar', { name: 'Upload progress' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Stop' })).toBeVisible();
  await expect(page.getByText('Keep this page open until it finishes.')).toBeVisible();
  await expect(page.getByText(/Uploading, .* of 64 KB/)).toBeVisible();
  await expectAccessible(page);

  release();
  await expect(page.getByRole('progressbar')).toHaveCount(0);
  await expect(page.getByRole('link', { name: /garden-timelapse\.mov/ })).toBeVisible();
});

test('uploading: Stop cancels it, and anything queued behind it, leaving nothing', async ({
  page,
  request,
}) => {
  await page.goto('/');
  let release!: () => void;
  const gate = new Promise<void>((resolve) => (release = resolve));
  await page.route('**/api/files', async (route) => {
    if (route.request().method() !== 'POST') return route.continue();
    await gate;
    await route.abort().catch(() => undefined);
  });

  const input = page.locator('input[type=file]');
  await input.setInputFiles({
    name: 'stop-me.bin',
    mimeType: 'application/octet-stream',
    buffer: Buffer.alloc(32 * 1024, 2),
  });
  await expect(page.getByRole('button', { name: 'Stop' })).toBeVisible();
  const progress = await page.getByRole('progressbar').getAttribute('aria-valuenow');
  expect(Number(progress)).toBeGreaterThanOrEqual(0);

  // A second pick waits its turn; Stop drops it along with the upload in flight.
  await input.setInputFiles({
    name: 'queued-behind.bin',
    mimeType: 'application/octet-stream',
    buffer: Buffer.alloc(8 * 1024, 3),
  });
  await expect(page.getByText('queued-behind.bin')).toHaveCount(0);

  await page.getByRole('button', { name: 'Stop' }).click();
  await expect(page.getByRole('progressbar')).toHaveCount(0);
  await expect(page.getByRole('alert')).toHaveCount(0);
  release();

  const res = await request.get('/api/files');
  expect(((await res.json()) as { files: unknown[] }).files).toHaveLength(0);
  await expect(page.getByRole('heading', { name: 'Nothing here yet' })).toBeVisible();
});

test('uploading: a second file waits its turn behind the first and both land', async ({
  page,
  request,
}) => {
  await page.goto('/');
  let release!: () => void;
  const gate = new Promise<void>((resolve) => (release = resolve));
  let posts = 0;
  await page.route('**/api/files', async (route) => {
    if (route.request().method() === 'POST') {
      posts += 1;
      if (posts === 1) await gate;
    }
    await route.continue();
  });

  const input = page.locator('input[type=file]');
  await input.setInputFiles({
    name: 'first-file.bin',
    mimeType: 'application/octet-stream',
    buffer: Buffer.alloc(16 * 1024, 1),
  });
  await expect(page.getByRole('progressbar')).toBeVisible();
  await input.setInputFiles({
    name: 'second-file.bin',
    mimeType: 'application/octet-stream',
    buffer: Buffer.alloc(8 * 1024, 2),
  });

  // Exactly one row and one request while the first is held; the second is still queued.
  await expect(page.getByText('first-file.bin')).toBeVisible();
  await expect(page.getByText('second-file.bin')).toHaveCount(0);
  await expect(page.getByRole('progressbar')).toHaveCount(1);
  expect(posts).toBe(1);

  release();
  await expect(page.getByRole('link', { name: /first-file\.bin/ })).toBeVisible();
  await expect(page.getByRole('link', { name: /second-file\.bin/ })).toBeVisible();
  await expect(page.getByRole('progressbar')).toHaveCount(0);
  expect(posts).toBe(2);
  const res = await request.get('/api/files');
  expect(((await res.json()) as { files: unknown[] }).files).toHaveLength(2);
});

test('too big: a file over 2 GB is refused before it leaves the browser', async ({ page }) => {
  const big = '/tmp/parcel-e2e-big.mov';
  fs.writeFileSync(big, '');
  fs.truncateSync(big, 3 * 1024 ** 3);
  try {
    await page.goto('/');
    await page.locator('input[type=file]').setInputFiles(big);
    const alert = page.getByRole('alert');
    await expect(alert).toContainText('That file is too big');
    await expect(alert).toContainText(
      'parcel-e2e-big.mov is 3 GB. You can upload files up to 2 GB.',
    );
    await expectAccessible(page);
    await alert.getByRole('button', { name: 'OK' }).click();
    await expect(alert).toHaveCount(0);
    await expect(page.getByRole('heading', { name: 'Nothing here yet' })).toBeVisible();
  } finally {
    fs.rmSync(big, { force: true });
  }
});

test('settings: default keep, space, updates and back', async ({ page, request }) => {
  await seed(request, 'notes.txt', 'hello', '7');
  await page.goto('/settings');
  await expect(page.getByRole('heading', { name: 'Settings' })).toBeVisible();
  const chips = page.getByRole('group', { name: 'New files are kept for' });
  await expect(chips.getByRole('button', { name: '7 days' })).toHaveAttribute(
    'aria-pressed',
    'true',
  );

  await chips.getByRole('button', { name: '30 days' }).click();
  await expect(chips.getByRole('button', { name: '30 days' })).toHaveAttribute(
    'aria-pressed',
    'true',
  );
  // A change that fails says so on this screen, and the old choice stays selected.
  await page.route('**/api/settings', async (route) => {
    if (route.request().method() === 'PATCH') {
      await route.fulfill({
        status: 500,
        contentType: 'application/json',
        body: '{"error":"failed"}',
      });
    } else {
      await route.continue();
    }
  });
  await chips.getByRole('button', { name: '1 day' }).click();
  const alert = page.getByRole('alert');
  await expect(alert).toContainText('That did not work');
  await expect(alert).toContainText('That change did not save. Try again.');
  await expect(chips.getByRole('button', { name: '30 days' })).toHaveAttribute(
    'aria-pressed',
    'true',
  );
  await expectAccessible(page);
  await page.unroute('**/api/settings');
  await alert.getByRole('button', { name: 'OK' }).click();
  await expect(alert).toHaveCount(0);

  await expect(page.getByText(/5 B of 35 GB used\. 2 GB per file\./)).toBeVisible();
  await expect(page.getByText('You have the newest version.')).toBeVisible();
  await expect(page.getByText(/^Build /)).toBeVisible();
  await expectAccessible(page);

  // The new default applies to the next upload.
  await page.goto('/');
  await page.locator('input[type=file]').setInputFiles({
    name: 'later.txt',
    mimeType: 'text/plain',
    buffer: Buffer.from('x'),
  });
  await expect(page.getByRole('link', { name: /later\.txt/ })).toBeVisible();
  await expect(page.getByText('Expires in 30 days').filter({ visible: true })).toBeVisible();

  // A missing watcher heartbeat is said out loud and disables the buttons.
  await page.goto('/settings');
  const beat = `${SIGNAL_DIR}/heartbeat`;
  fs.rmSync(beat);
  try {
    await page.reload();
    await expect(page.getByText('The updater is not installed.')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Check' })).toBeDisabled();
    await expectAccessible(page);
  } finally {
    fs.writeFileSync(beat, `${new Date().toISOString()}\n`);
  }
  await page.reload();
  await expect(page.getByText('You have the newest version.')).toBeVisible();

  // Check asks the watcher and the answer comes back as a status line.
  await page.getByRole('button', { name: 'Check' }).click();
  await expect(page.getByText('You have the newest version.')).toBeVisible();

  await page.getByRole('link', { name: 'Files' }).click();
  await expect(page).toHaveURL(`${BASE_URL}/`);
  await expect(page.getByRole('link', { name: /notes\.txt/ })).toBeVisible();
});
