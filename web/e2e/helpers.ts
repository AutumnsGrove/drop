import AxeBuilder from '@axe-core/playwright';
import { expect, type APIRequestContext, type Page } from '@playwright/test';

export const BASE_URL = 'http://localhost:18904';
export const WORKER_URL = process.env.PARCEL_E2E_WORKER_URL ?? 'http://127.0.0.1:18787';
const ORIGIN = { Origin: BASE_URL };

/** Every request that changes state needs the Origin header the server's guard checks. */
export const sameOrigin = { ...ORIGIN };

export async function clearFiles(request: APIRequestContext) {
  const res = await request.get('/api/files');
  const { files } = (await res.json()) as { files: { id: string }[] };
  for (const f of files) {
    const gone = await request.delete(`/api/files/${f.id}`, { headers: ORIGIN });
    expect(gone.status(), `clear ${f.id}`).toBe(204);
  }
}

/** Back to a known start: no files, the default keep at 7 days. */
export async function reset(request: APIRequestContext) {
  await clearFiles(request);
  const res = await request.patch('/api/settings', {
    headers: ORIGIN,
    data: { defaultKeep: '7' },
  });
  expect(res.status()).toBe(200);
}

export type ShareInfo = { id: string; url: string; hasPassword: boolean; createdAt: number };

/** Share a file through the same route the screen uses. */
export async function seedShare(
  request: APIRequestContext,
  id: string,
  password?: string,
): Promise<ShareInfo> {
  const res = await request.post(`/api/files/${id}/share`, {
    headers: ORIGIN,
    data: password ? { password } : {},
  });
  expect(res.status(), `share ${id}: ${await res.text()}`).toBe(201);
  return (await res.json()) as ShareInfo;
}

/** Put a file in the library through the same door the upload does. */
export async function seed(
  request: APIRequestContext,
  name: string,
  content: string,
  keep?: '1' | '7' | '30' | 'keep',
) {
  const res = await request.post(keep ? `/api/files?keep=${keep}` : '/api/files', {
    headers: ORIGIN,
    multipart: {
      file: { name, mimeType: 'application/octet-stream', buffer: Buffer.from(content) },
    },
  });
  expect(res.status(), `seed ${name}: ${await res.text()}`).toBe(201);
  return (await res.json()) as { id: string; name: string };
}

/** Axe with no violations at all: the house rule is accessibility is part of done. */
export async function expectAccessible(page: Page) {
  const results = await new AxeBuilder({ page }).analyze();
  const bad = results.violations.map(
    (v) =>
      `${v.id} (${v.impact}): ${v.nodes
        .map((n) => `${n.target.join(' ')} ${n.failureSummary ?? ''}`)
        .join(' | ')}`,
  );
  expect(bad, bad.join('\n')).toEqual([]);
}
