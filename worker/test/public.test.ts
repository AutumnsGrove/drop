import { createExecutionContext, waitOnExecutionContext } from 'cloudflare:test';
import { env } from 'cloudflare:workers';
import { expect, test } from 'vitest';
import { derivePassword } from '../src/password';
import worker from '../src/index';
import { FILE, ID, meta, signedRequest } from './helpers';

/** Calls the Worker directly, so a redirect is returned as-is instead of being followed. */
async function call(request: Request): Promise<Response> {
	const ctx = createExecutionContext();
	const res = await worker.fetch(request, env, ctx);
	await waitOnExecutionContext(ctx);
	return res;
}

const OTHER = 'bbbbbbbbbbbbbbbbbbbbbbbbbb';
const MISSING = 'cccccccccccccccccccccccccc';

async function seed(id = ID, over: object = {}, file: Uint8Array = FILE) {
	const body = meta({ size: file.length, ...over });
	expect((await call(await signedRequest('PUT', `/api/shares/${id}`, body, { type: 'application/json' }))).status).toBe(200);
	expect(
		(
			await call(
				await signedRequest('PUT', `/api/shares/${id}/file`, file, {
					type: 'application/octet-stream',
					extra: { 'Content-Length': String(file.length) }
				})
			)
		).status
	).toBe(200);
}

const get = (path: string, headers: Record<string, string> = {}) =>
	call(new Request('https://x.test' + path, { headers }));

test('the link page shows the name, size, expiry line and a download link', async () => {
	const now = Math.floor(Date.now() / 1000);
	await seed(ID, { name: 'lease-signed.pdf', expires: now + 6 * 86400 - 60 });
	const res = await get(`/d/${ID}`);
	expect(res.status).toBe(200);
	expect(res.headers.get('Content-Type')).toContain('text/html');
	expect(res.headers.get('X-Content-Type-Options')).toBe('nosniff');
	expect(res.headers.get('Content-Security-Policy')).toContain("default-src 'none'");
	expect(res.headers.get('Cache-Control')).toBe('no-store');
	const html = await res.text();
	expect(html).toContain('lease-signed.pdf');
	expect(html).toContain('Available for 6 more days.');
	// The brand mark is the app's own balloon-and-parcel icon, not the old placeholder drop.
	expect(html).toContain('M256 36C168 36 112 96 112 170');
	expect(html).not.toContain('M12 3s6 6.5');
	expect(html).toContain(`href="/d/${ID}/file"`);
	expect(html).toContain('Someone shared this with you. Only download files from people you know.');
});

test('a file kept until deleted says so', async () => {
	await seed(ID, { expires: null });
	const html = await (await get(`/d/${ID}`)).text();
	expect(html).toContain('Available until the sender stops sharing.');
});

test('the download carries the bytes as an attachment with a plain and RFC 5987 name', async () => {
	await seed(ID, { name: 'résumé 2026.pdf' });
	const res = await get(`/d/${ID}/file`);
	expect(res.status).toBe(200);
	expect(res.headers.get('Content-Type')).toBe('application/octet-stream');
	expect(res.headers.get('Content-Disposition')).toBe(
		`attachment; filename="r_sum_ 2026.pdf"; filename*=UTF-8''r%C3%A9sum%C3%A9%202026.pdf`
	);
	expect(res.headers.get('Cache-Control')).toBe('no-store');
	expect(new Uint8Array(await res.arrayBuffer())).toEqual(FILE);
});

test('HEAD answers without a body', async () => {
	await seed();
	const res = await call(new Request(`https://x.test/d/${ID}/file`, { method: 'HEAD' }));
	expect(res.status).toBe(200);
	expect(await res.text()).toBe('');
});

test('the file name is escaped in the page', async () => {
	await seed(ID, { name: '<img src=x onerror=alert(1)>.pdf' });
	const html = await (await get(`/d/${ID}`)).text();
	expect(html).not.toContain('<img src=x onerror=alert(1)>');
	expect(html).toContain('&lt;img src=x onerror=alert(1)&gt;.pdf');
});

test('expired, missing and malformed links all get the same gone page', async () => {
	const now = Math.floor(Date.now() / 1000);
	await seed(ID, { expires: now - 5 });
	const expired = await get(`/d/${ID}`);
	expect(expired.status).toBe(404);
	const expiredHtml = await expired.text();
	const missing = await get(`/d/${OTHER}`);
	expect(missing.status).toBe(404);
	expect(await missing.text()).toBe(expiredHtml);
	expect(expiredHtml).toContain('This link has expired');
	expect(expiredHtml).toContain('The file is no longer available. Ask the person who sent it for a new link.');
	// The expired copy is removed in the background, so a stopped box cannot extend it.
	for (let i = 0; i < 50; i++) {
		const left = await env.SHARES.list({ prefix: `shares/${ID}/` });
		if (left.objects.length === 0) break;
		await new Promise((r) => setTimeout(r, 20));
	}
	expect(await env.SHARES.list({ prefix: `shares/${ID}/` })).toMatchObject({ objects: [] });
});

test('a password link asks for the password and refuses without it', async () => {
	const salt = 'AAECAwQFBgcICQoLDA0ODw==';
	const hash = await derivePassword('correct horse', salt, 1000);
	await seed(ID, { password: { salt, hash, iterations: 1000 } });
	const page = await get(`/d/${ID}`);
	expect(page.status).toBe(200);
	const html = await page.text();
	expect(html).toContain('This file has a password');
	expect(html).toContain('Ask the person who sent the link for it.');
	expect(html).not.toContain('Available for');
	expect(html).not.toContain(`href="/d/${ID}/file"`);
	// No password, no bytes.
	const file = await get(`/d/${ID}/file`);
	expect(file.status).toBe(302);
	expect(file.headers.get('Location')).toBe(`/d/${ID}`);
	expect(await file.text()).toBe('');
});

test('the right password sets a cookie and opens the page and file; the wrong one does not', async () => {
	const salt = 'AAECAwQFBgcICQoLDA0ODw==';
	const hash = await derivePassword('correct horse', salt, 1000);
	await seed(ID, { password: { salt, hash, iterations: 1000 } });
	const wrong = await call(
		new Request(`https://x.test/d/${ID}`, {
			method: 'POST',
			headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
			body: 'password=wrong+pony'
		})
	);
	expect(wrong.status).toBe(401);
	expect(wrong.headers.get('Set-Cookie')).toBeNull();
	expect(await wrong.text()).toContain('That password is not right.');
	const right = await call(
		new Request(`https://x.test/d/${ID}`, {
			method: 'POST',
			headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
			body: 'password=correct+horse'
		})
	);
	expect(right.status).toBe(303);
	expect(right.headers.get('Location')).toBe(`/d/${ID}`);
	const cookie = right.headers.get('Set-Cookie')!;
	expect(cookie).toMatch(/^parcel_share=/);
	expect(cookie).toContain('HttpOnly');
	expect(cookie).toContain('Secure');
	expect(cookie).toContain('SameSite=Lax');
	expect(cookie).toContain(`Path=/d/${ID}`);
	const pair = cookie.split(';')[0];
	const page = await get(`/d/${ID}`, { Cookie: pair });
	expect(page.status).toBe(200);
	expect(await page.text()).toContain(`href="/d/${ID}/file"`);
	const file = await get(`/d/${ID}/file`, { Cookie: pair });
	expect(file.status).toBe(200);
	expect(new Uint8Array(await file.arrayBuffer())).toEqual(FILE);
	// A cookie that is not the one this link issued does not open it, nor does one minted for
	// another link with the same password.
	expect((await get(`/d/${ID}/file`, { Cookie: `parcel_share=${'0'.repeat(64)}` })).status).toBe(302);
	await seed(OTHER, { password: { salt, hash, iterations: 1000 } });
	const otherRight = await call(
		new Request(`https://x.test/d/${OTHER}`, {
			method: 'POST',
			headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
			body: 'password=correct+horse'
		})
	);
	expect(otherRight.status).toBe(303);
	expect(otherRight.headers.get('Set-Cookie')).toBeTruthy();
	const otherPair = otherRight.headers.get('Set-Cookie')!.split(';')[0];
	expect(otherPair).not.toBe(pair);
	expect((await get(`/d/${ID}/file`, { Cookie: otherPair })).status).toBe(302);
	// Over plain http (local development) the cookie stays usable, so it drops Secure.
	await seed(ID, { password: { salt, hash, iterations: 1000 } });
	const local = await call(
		new Request(`http://127.0.0.1/d/${ID}`, {
			method: 'POST',
			headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
			body: 'password=correct+horse'
		})
	);
	expect(local.status).toBe(303);
	expect(local.headers.get('Set-Cookie')).not.toContain('Secure');
	// Changing the password invalidates the old cookie.
	const changed = await derivePassword('new secret', salt, 1000);
	expect(
		(
			await call(
				await signedRequest('PUT', `/api/shares/${ID}`, meta({ size: FILE.length, password: { salt, hash: changed, iterations: 1000 } }), {
					type: 'application/json'
				})
			)
		).status
	).toBe(200);
	expect((await get(`/d/${ID}/file`, { Cookie: pair })).status).toBe(302);
});

test('a form post to an unknown or expired link is the gone page', async () => {
	const res = await call(
		new Request(`https://x.test/d/${MISSING}`, {
			method: 'POST',
			headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
			body: 'password=x'
		})
	);
	expect(res.status).toBe(404);
	expect(await res.text()).toContain('This link has expired');
});

test('a POST to an expired link is gone too, and a wrong method is 405', async () => {
	const res = await get(`/d/${MISSING}/file`);
	expect(res.status).toBe(404);
	const put = await call(new Request(`https://x.test/d/${ID}`, { method: 'PUT' }));
	expect(put.status).toBe(405);
});

test('the scheduled handler sweeps in the background', async () => {
	const now = Math.floor(Date.now() / 1000);
	await seed(ID, { expires: now - 10 });
	const ctx = createExecutionContext();
	await worker.scheduled({ cron: '23 3 * * *', scheduledTime: Date.now(), noRetry: () => {} } as ScheduledController, env, ctx);
	await waitOnExecutionContext(ctx);
	expect(await env.SHARES.list({ prefix: `shares/${ID}/` })).toMatchObject({ objects: [] });
});
