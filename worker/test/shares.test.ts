import { env, exports } from 'cloudflare:workers';
import { expect, test } from 'vitest';
import { FILE, ID, meta, sha256, signedHeaders, signedRequest } from './helpers';

const putMeta = (body = meta(), id = ID) =>
	signedRequest('PUT', `/api/shares/${id}`, body, { type: 'application/json' }).then((r) =>
		exports.default.fetch(r)
	);
const putFile = (body: Uint8Array | string = FILE, opts: { type?: string; id?: string; extra?: Record<string, string> } = {}) => {
	const id = opts.id ?? ID;
	return signedRequest('PUT', `/api/shares/${id}/file`, body, {
		type: opts.type ?? 'application/octet-stream',
		extra: { 'Content-Length': String(typeof body === 'string' ? new TextEncoder().encode(body).length : body.length), ...opts.extra }
	}).then((r) => exports.default.fetch(r));
};

test('stores the record and the file under shares/<id>/ and reads them back', async () => {
	expect((await putMeta()).status).toBe(200);
	expect((await putFile()).status).toBe(200);
	const m = await env.SHARES.get(`shares/${ID}/meta.json`);
	expect(await m!.json()).toMatchObject({ v: 1, name: 'lease-signed.pdf', size: 9 });
	expect(m!.httpMetadata?.contentType).toBe('application/json');
	const f = await env.SHARES.get(`shares/${ID}/file`);
	expect(new Uint8Array(await f!.arrayBuffer())).toEqual(FILE);
	expect(f!.httpMetadata?.contentType).toBe('application/octet-stream');
});

test('updating the record replaces it, so a password or expiry can change', async () => {
	const id = 'aaaaaaaaaaaaaaaaaaaaaaaaaa';
	expect((await putMeta(meta(), id)).status).toBe(200);
	expect((await putMeta(meta({ name: 'renamed.txt', size: 4 }), id)).status).toBe(200);
	const m = (await (await env.SHARES.get(`shares/${id}/meta.json`))!.json()) as { name: string };
	expect(m.name).toBe('renamed.txt');
});

test('unsigned, stale and forged requests are refused', async () => {
	const unsigned = await exports.default.fetch(
		new Request(`https://x.test/api/shares/${ID}`, { method: 'PUT', body: meta() })
	);
	expect(unsigned.status).toBe(401);
	const stale = await signedRequest('PUT', `/api/shares/${ID}`, meta(), { type: 'application/json' });
	stale.headers.set('X-PS-Timestamp', '1000000000');
	expect((await exports.default.fetch(stale)).status).toBe(401);
	const forged = await signedRequest('PUT', `/api/shares/${ID}`, meta(), { type: 'application/json' });
	forged.headers.set('X-PS-Signature', '0'.repeat(64));
	expect((await exports.default.fetch(forged)).status).toBe(401);
});

test('a bad id is 400', async () => {
	expect((await putMeta(meta(), 'NOPE')).status).toBe(400);
	expect((await putMeta(meta(), 'abcdefghijklmnopqrstuvwxy1')).status).toBe(400);
});

test('a record that is not a link record is 400', async () => {
	expect((await putMeta('not json')).status).toBe(400);
	expect((await putMeta(JSON.stringify({ v: 2 }))).status).toBe(400);
	expect((await putMeta(meta({ size: -1 }))).status).toBe(400);
	expect((await putMeta(meta({ size: 2 ** 31 + 1 }))).status).toBe(400);
	expect((await putMeta(meta({ name: '' }))).status).toBe(400);
	expect((await putMeta(meta({ expires: 'soon' }))).status).toBe(400);
	expect((await putMeta(meta({ password: { salt: 'AAECAwQFBgcICQoLDA0ODw==', hash: 'short', iterations: 1000 } }))).status).toBe(400);
	expect((await putMeta('x'.repeat(9000))).status).toBe(413);
});

test('a file must be octet-stream with a length, a valid hash, and an existing record', async () => {
	const id = 'cccccccccccccccccccccccccc';
	// No record yet: a file with no record is refused rather than left orphaned.
	expect((await putFile(FILE, { id })).status).toBe(409);
	expect((await putMeta(meta(), id)).status).toBe(200);
	expect((await putFile(FILE, { id, type: 'image/png' })).status).toBe(415);
	const stream = new ReadableStream({
		start(c) {
			c.enqueue(FILE);
			c.close();
		}
	});
	const noLengthHeaders = await signedHeaders('PUT', `/api/shares/${id}/file`, FILE);
	noLengthHeaders.set('Content-Type', 'application/octet-stream');
	const noLength = new Request(`https://x.test/api/shares/${id}/file`, {
		method: 'PUT',
		headers: noLengthHeaders,
		body: stream,
		duplex: 'half'
	} as RequestInit);
	expect(noLength.headers.get('Content-Length')).toBeNull();
	expect((await exports.default.fetch(noLength)).status).toBe(411);
	// A declared length past the cap is refused before any body is read.
	const tooBigHeaders = await signedHeaders('PUT', `/api/shares/${id}/file`, '');
	tooBigHeaders.set('Content-Type', 'application/octet-stream');
	tooBigHeaders.set('Content-Length', String(2 ** 31 + 1));
	expect((await exports.default.fetch(new Request(`https://x.test/api/shares/${id}/file`, { method: 'PUT', headers: tooBigHeaders }))).status).toBe(413);
	// A signed request may declare any hash; the bytes must match it. Sign "other" but send FILE.
	const wrongSha = await sha256('other');
	const mismatch = await signedRequest('PUT', `/api/shares/${id}/file`, FILE, {
		type: 'application/octet-stream',
		declaredSha: wrongSha,
		extra: { 'Content-Length': String(FILE.length) }
	});
	const res = await exports.default.fetch(mismatch);
	expect(res.status).toBe(400);
	expect(await res.json()).toMatchObject({ error: 'hash_mismatch' });
	expect(await env.SHARES.head(`shares/${id}/file`)).toBeNull();
});

test('delete removes every object under the prefix and is idempotent', async () => {
	const id = 'dddddddddddddddddddddddddd';
	expect((await putMeta(meta(), id)).status).toBe(200);
	expect((await putFile(FILE, { id })).status).toBe(200);
	const del = await exports.default.fetch(await signedRequest('DELETE', `/api/shares/${id}`));
	expect(del.status).toBe(204);
	expect(await env.SHARES.list({ prefix: `shares/${id}/` })).toMatchObject({ objects: [] });
	const again = await exports.default.fetch(await signedRequest('DELETE', `/api/shares/${id}`));
	expect(again.status).toBe(204);
});

test('an unknown signed route is 404', async () => {
	const res = await exports.default.fetch(await signedRequest('GET', `/api/other`));
	expect(res.status).toBe(404);
});
