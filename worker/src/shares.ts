import { deleteShare, metaKey, fileKey } from './storage';
import { isShareId, MAX_FILE_BYTES, MAX_META_BYTES, parseMeta } from './validate';

// The signed routes: PUT a link's record, PUT its file, DELETE both. The caller has checked the signature.

export interface Env {
	SHARES: R2Bucket;
	SHARED_SECRET: string;
}

export const json = (status: number, body: object): Response =>
	new Response(JSON.stringify(body), {
		status,
		headers: { 'Content-Type': 'application/json', 'Cache-Control': 'no-store' }
	});

async function sha256Hex(bytes: ArrayBuffer): Promise<string> {
	const digest = await crypto.subtle.digest('SHA-256', bytes);
	return [...new Uint8Array(digest)].map((b) => b.toString(16).padStart(2, '0')).join('');
}

export async function handleShares(request: Request, env: Env, path: string): Promise<Response | null> {
	const parts = path.split('/'); // ['', 'api', 'shares', id, ...rest]
	if (parts[1] !== 'api' || parts[2] !== 'shares') return null;
	const id = parts[3] ?? '';
	if (!isShareId(id)) return json(400, { error: 'bad_id' });
	const rest = parts.slice(4);

	if (rest.length === 0) {
		if (request.method === 'PUT') return putMeta(request, env, id);
		if (request.method === 'DELETE') {
			await deleteShare(env.SHARES, id);
			return new Response(null, { status: 204 });
		}
		return json(405, { error: 'method_not_allowed' });
	}
	if (rest.length === 1 && rest[0] === 'file') {
		if (request.method !== 'PUT') return json(405, { error: 'method_not_allowed' });
		return putFile(request, env, id);
	}
	return null;
}

async function putMeta(request: Request, env: Env, id: string): Promise<Response> {
	const declaredLength = Number(request.headers.get('Content-Length') ?? 0);
	if (declaredLength > MAX_META_BYTES) return json(413, { error: 'too_large' });
	const bytes = await request.arrayBuffer();
	if (bytes.byteLength > MAX_META_BYTES) return json(413, { error: 'too_large' });
	const sha = request.headers.get('X-PS-Content-SHA256') ?? '';
	if ((await sha256Hex(bytes)) !== sha) return json(400, { error: 'hash_mismatch' });
	const meta = parseMeta(new TextDecoder().decode(bytes));
	if (!meta) return json(400, { error: 'bad_meta' });
	await env.SHARES.put(metaKey(id), bytes, { httpMetadata: { contentType: 'application/json' } });
	return json(200, { ok: true });
}

async function putFile(request: Request, env: Env, id: string): Promise<Response> {
	const type = (request.headers.get('Content-Type') ?? '').split(';')[0].trim().toLowerCase();
	if (type !== 'application/octet-stream') return json(415, { error: 'unsupported_type' });
	const rawLength = request.headers.get('Content-Length');
	if (rawLength === null || !/^\d+$/.test(rawLength)) return json(411, { error: 'length_required' });
	const length = Number(rawLength);
	if (length > MAX_FILE_BYTES) return json(413, { error: 'too_large' });
	const sha = request.headers.get('X-PS-Content-SHA256') ?? '';
	if (!/^[0-9a-f]{64}$/.test(sha)) return json(400, { error: 'bad_hash' });
	if ((await env.SHARES.head(metaKey(id))) === null) return json(409, { error: 'no_meta' });
	const body = request.body;
	if (!body) return json(400, { error: 'bad_body' });

	try {
		// R2 checks the declared SHA-256 itself and refuses the write when the bytes differ.
		const stored = await env.SHARES.put(fileKey(id), body, {
			sha256: sha,
			httpMetadata: { contentType: 'application/octet-stream' }
		});
		if (!stored || stored.size !== length) {
			await env.SHARES.delete(fileKey(id));
			return json(400, { error: 'bad_length' });
		}
	} catch (e) {
		if (/checksum|did not match|10037/i.test(String(e))) return json(400, { error: 'hash_mismatch' });
		throw e;
	}
	return json(200, { ok: true });
}
