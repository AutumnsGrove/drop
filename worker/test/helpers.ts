import { sign } from '../src/auth';

export const SECRET = 'test-secret';
export const ID = 'abcdefghijklmnopqrstuvwxyz';

export async function sha256(data: Uint8Array | string): Promise<string> {
	const bytes = typeof data === 'string' ? new TextEncoder().encode(data) : data;
	return [...new Uint8Array(await crypto.subtle.digest('SHA-256', bytes))]
		.map((b) => b.toString(16).padStart(2, '0'))
		.join('');
}

export async function signedHeaders(
	method: string,
	path: string,
	body: Uint8Array | string,
	opts: { secret?: string; ts?: string; declaredSha?: string } = {}
): Promise<Headers> {
	const sha = opts.declaredSha ?? (await sha256(body));
	const ts = opts.ts ?? String(Math.floor(Date.now() / 1000));
	const headers = new Headers();
	headers.set('X-PS-Timestamp', ts);
	headers.set('X-PS-Content-SHA256', sha);
	headers.set('X-PS-Signature', await sign(opts.secret ?? SECRET, method, path, ts, sha));
	return headers;
}

export async function signedRequest(
	method: string,
	path: string,
	body?: Uint8Array | string,
	opts: { type?: string; extra?: Record<string, string>; declaredSha?: string } = {}
): Promise<Request> {
	const bytes = body === undefined ? new Uint8Array() : typeof body === 'string' ? new TextEncoder().encode(body) : body;
	const headers = await signedHeaders(method, path, bytes, { declaredSha: opts.declaredSha });
	if (opts.type) headers.set('Content-Type', opts.type);
	for (const [k, v] of Object.entries(opts.extra ?? {})) headers.set(k, v);
	return new Request('https://x.test' + path, { method, headers, body: body === undefined ? undefined : bytes });
}

export const meta = (over: object = {}): string =>
	JSON.stringify({
		v: 1,
		name: 'lease-signed.pdf',
		size: 9,
		created: 1700000000,
		expires: null,
		...over
	});

export const FILE = new TextEncoder().encode('pdf bytes');
