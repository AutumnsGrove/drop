import { expect, test } from '@playwright/test';
import { WORKER_URL, expectAccessible, reset, sameOrigin, seed, seedShare } from './helpers';

// The sharing frames from mockups/: phone-shared, phone-shared-password, and the Worker pages the
// link opens (the report is checked against the real Worker running beside the server).

test.beforeEach(async ({ request }) => {
  await reset(request);
});

test('shared: a link is made, copied and stopped, and the chip shows in the list', async ({
  page,
  request,
}) => {
  const file = await seed(request, 'lease-signed.pdf', 'pdf bytes', 'keep');
  await page.goto(`/f/${file.id}`);
  const detail = page.locator('.file-view');

  await expect(
    detail.getByText('Puts a copy online for someone outside your network.'),
  ).toBeVisible();
  await detail.getByRole('button', { name: 'Share with a link' }).click();

  const shared = detail.locator('.shared');
  await expect(shared.getByRole('heading', { name: 'Shared by link' })).toBeVisible();
  await expect(shared.locator('.link')).toHaveText(/^http.*\/d\/[a-z2-7]{26}$/);
  await expect(shared).toContainText(
    'Anyone with this link can download the file. It is not private. It stops working when the file expires.',
  );
  await expect(shared.getByRole('switch', { name: 'Ask for a password' })).toHaveAttribute(
    'aria-checked',
    'false',
  );
  await expect(shared.getByRole('button', { name: 'Stop sharing' })).toBeVisible();
  await expectAccessible(page);

  // Copy link says so.
  await shared.getByRole('button', { name: 'Copy link' }).click();
  await expect(shared.getByRole('button', { name: 'Copied' })).toBeVisible();

  // The link opens on the real Worker.
  const url = (await shared.locator('.link').textContent())!.trim();
  expect(url.startsWith(WORKER_URL)).toBe(true);
  const open = await request.get(url);
  expect(open.status()).toBe(200);
  const html = await open.text();
  expect(html).toContain('lease-signed.pdf');
  expect(html).toContain('Download');

  // The file row carries the Shared chip.
  await page.getByRole('link', { name: 'Files' }).click();
  const row = page.getByRole('link', { name: /lease-signed\.pdf/ });
  await expect(row.getByText('Shared')).toBeVisible();

  // Stop sharing: the section goes back, the chip goes, and the link is gone on the Worker.
  await row.click();
  await detail.getByRole('button', { name: 'Stop sharing' }).click();
  await expect(detail.getByRole('button', { name: 'Share with a link' })).toBeVisible();
  expect((await request.get(url)).status()).toBe(404);
  await page.getByRole('link', { name: 'Files' }).click();
  await expect(
    page.getByRole('link', { name: /lease-signed\.pdf/ }).getByText('Shared'),
  ).toHaveCount(0);
});

test('shared with a password: the switch sets and clears it, and the Worker asks', async ({
  page,
  request,
}) => {
  const file = await seed(request, 'lease-signed.pdf', 'pdf bytes', 'keep');
  const share = await seedShare(request, file.id);
  await page.goto(`/f/${file.id}`);
  const detail = page.locator('.file-view');

  const shared = detail.locator('.shared');
  await expect(shared.locator('.link')).toHaveText(share.url);
  const sw = shared.getByRole('switch', { name: 'Ask for a password' });
  await expect(sw).toHaveAttribute('aria-checked', 'false');
  await expect(shared.locator('.pw-state')).toHaveText('off');

  // With no password the Worker serves the download page.
  expect(await (await request.get(share.url)).text()).toContain(`href="/d/${share.id}/file"`);

  await sw.click();
  await expect(sw).toHaveAttribute('aria-checked', 'true');
  const input = shared.getByLabel('Link password');
  await expect(input).toBeFocused();
  await expect(shared.getByText('Send the password to them separately.')).toBeVisible();
  await expectAccessible(page);

  await input.fill('correct horse');
  await shared.getByRole('button', { name: 'Save' }).click();
  await expect(shared.locator('.pw-state')).toHaveText('on');
  await expect(input).toHaveValue('');

  // The real Worker now asks for the password and hides the download.
  const locked = await (await request.get(share.url)).text();
  expect(locked).toContain('This file has a password');
  expect(locked).not.toContain('Download');

  // Toggling off clears it and the link opens again.
  await sw.click();
  await expect(shared.locator('.pw-state')).toHaveText('off');
  await expect(sw).toHaveAttribute('aria-checked', 'false');
  expect(await (await request.get(share.url)).text()).toContain('Download');

  // The link survives a reload.
  await page.reload();
  await expect(detail.locator('.shared .link')).toHaveText(share.url);
});

test('the link pages: download, password needed, wrong guess and expired', async ({
  page,
  request,
}) => {
  const file = await seed(request, 'lease-signed.pdf', 'pdf bytes', '7');
  const share = await seedShare(request, file.id);

  // What they see: the file card, its expiry and a Download button.
  await page.goto(share.url);
  await expect(page.getByRole('heading', { name: 'lease-signed.pdf' })).toBeVisible();
  await expect(page.getByText('9 B. Available for 7 more days.')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Download' })).toHaveAttribute(
    'href',
    `/d/${share.id}/file`,
  );
  await expectAccessible(page);

  // The download carries the bytes.
  const download = await request.get(`${WORKER_URL}/d/${share.id}/file`);
  expect(download.status()).toBe(200);
  expect(await download.text()).toBe('pdf bytes');

  // A link that never existed is the same expired page.
  await page.goto(`${WORKER_URL}/d/${'a'.repeat(26)}`);
  await expect(page.getByRole('heading', { name: 'This link has expired' })).toBeVisible();
  await expect(
    page.getByText('The file is no longer available. Ask the person who sent it for a new link.'),
  ).toBeVisible();
  await expectAccessible(page);

  // With a password: the prompt, a wrong guess, then the file.
  const patched = await request.patch(`/api/files/${file.id}/share`, {
    headers: sameOrigin,
    data: { password: 'correct horse' },
  });
  expect(patched.status()).toBe(200);
  await page.goto(share.url);
  await expect(page.getByRole('heading', { name: 'This file has a password' })).toBeVisible();
  await expect(page.getByText('Ask the person who sent the link for it.')).toBeVisible();
  await expectAccessible(page);

  await page.getByLabel('Password').fill('wrong pony');
  await page.getByRole('button', { name: 'Open' }).click();
  await expect(page.getByText('That password is not right.')).toBeVisible();
  await expectAccessible(page);

  await page.getByLabel('Password').fill('correct horse');
  await page.getByRole('button', { name: 'Open' }).click();
  await expect(page.getByRole('heading', { name: 'lease-signed.pdf' })).toBeVisible();
  const unlocked = await page.request.get(`${WORKER_URL}/d/${share.id}/file`);
  expect(await unlocked.text()).toBe('pdf bytes');
});
