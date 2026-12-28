import { exports } from 'cloudflare:workers';
import { expect, test } from 'vitest';

test('the root is 404', async () => {
	const res = await exports.default.fetch(new Request('https://x.test/'));
	expect(res.status).toBe(404);
});

test('an unsigned write is 401', async () => {
	const res = await exports.default.fetch(
		new Request('https://x.test/api/shares/abcdefghijklmnopqrstuvwxyz', { method: 'PUT', body: '{}' })
	);
	expect(res.status).toBe(401);
});

test('a link that was never stored is the gone page, 404', async () => {
	const res = await exports.default.fetch(new Request('https://x.test/d/abcdefghijklmnopqrstuvwxyz'));
	expect(res.status).toBe(404);
	expect(await res.text()).toContain('This link has expired');
});

test('a malformed share id is the gone page too', async () => {
	const res = await exports.default.fetch(new Request('https://x.test/d/NOPE'));
	expect(res.status).toBe(404);
	expect(await res.text()).toContain('This link has expired');
});
