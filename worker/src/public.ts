import { constantTimeEqual, hex } from './auth';
import { gonePage, linkPage, passwordPage } from './pages';
import { passwordMatches } from './password';
import { deleteShare, fileKey, metaKey } from './storage';
import { isShareId, MAX_PASSWORD_BYTES, parseMeta, type Meta } from './validate';
import type { Env } from './shares';

// The public link routes under /d/. No signature: this is what the person with the link sees.

const enc = new TextEncoder();
const COOKIE = 'parcel_share';
const MAX_COOKIE_AGE = 30 * 86_400;

const HTML_HEADERS = {
	'Content-Type': 'text/html; charset=utf-8',
	'Content-Security-Policy':
		"default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'",
	'X-Content-Type-Options': 'nosniff',
	'Referrer-Policy': 'no-referrer',
	'Cache-Control': 'no-store'
};

const html = (status: number, body: string): Response => new Response(body, { status, headers: HTML_HEADERS });
const gone = (): Response => html(404, gonePage());
const redirect = (location: string, status = 302): Response =>
	new Response(null, { status, headers: { Location: location, 'Cache-Control': 'no-store' } });

async function loadLiveMeta(env: Env, id: string, ctx: ExecutionContext): Promise<Meta | null> {
	const obj = await env.SHARES.get(metaKey(id));
	if (!obj) return null;
	const meta = parseMeta(await obj.text());
	if (!meta) return null;
	if (meta.expires !== null && meta.expires <= Math.floor(Date.now() / 1000)) {
		ctx.waitUntil(deleteShare(env.SHARES, id));
		return null;
	}
	return meta;
}

/** The cookie's value: an HMAC over this link and this password hash, so changing the password voids it. */
async function cookieValue(secret: string, id: string, password: NonNullable<Meta['password']>): Promise<string> {
	const key = await crypto.subtle.importKey('raw', enc.encode(secret), { name: 'HMAC', hash: 'SHA-256' }, false, ['sign']);
	const mac = await crypto.subtle.sign('HMAC', key, enc.encode(`share-cookie\n${id}\n${password.salt}\n${password.hash}`));
	return hex(mac);
}

async function cookieValid(request: Request, env: Env, id: string, password: NonNullable<Meta['password']>): Promise<boolean> {
	for (const part of (request.headers.get('Cookie') ?? '').split(';')) {
		const [name, ...rest] = part.trim().split('=');
		if (name !== COOKIE) continue;
		if (constantTimeEqual(rest.join('='), await cookieValue(env.SHARED_SECRET, id, password))) return true;
	}
	return false;
}

/** The public routes: GET/HEAD the page and the file, POST the password. */
export async function handlePublic(request: Request, env: Env, ctx: ExecutionContext): Promise<Response> {
	const method = request.method;
	if (method !== 'GET' && method !== 'HEAD' && method !== 'POST') {
		return new Response('method not allowed', {
			status: 405,
			headers: { Allow: 'GET, HEAD, POST', 'Content-Type': 'text/plain; charset=utf-8' }
		});
	}
	const parts = new URL(request.url).pathname.split('/'); // ['', 'd', id, ...rest]
	const id = parts[2] ?? '';
	if (!isShareId(id)) return gone();
	const rest = parts.slice(3);

	if (method === 'POST') {
		if (rest.length !== 0) return gone();
		const length = Number(request.headers.get('Content-Length') ?? 0);
		if (length > 2048) return new Response('too large', { status: 413 });
		const text = await request.text();
		if (text.length > 2048) return new Response('too large', { status: 413 });
		const meta = await loadLiveMeta(env, id, ctx);
		if (!meta) return gone();
		if (!meta.password) return redirect(`/d/${id}`, 303);
		const password = new URLSearchParams(text).get('password') ?? '';
		if (password.length > MAX_PASSWORD_BYTES || !(await passwordMatches(password, meta.password))) {
			return html(401, passwordPage(id, true));
		}
		const now = Math.floor(Date.now() / 1000);
		const maxAge = meta.expires === null ? MAX_COOKIE_AGE : Math.min(MAX_COOKIE_AGE, Math.max(0, meta.expires - now));
		// Secure only on https: the deployed Worker is always https, while `wrangler dev --local`
		// is plain http on loopback and WebKit will not keep a Secure cookie there.
		const parts = [
			`${COOKIE}=${await cookieValue(env.SHARED_SECRET, id, meta.password)}`,
			`Path=/d/${id}`,
			'HttpOnly'
		];
		if (new URL(request.url).protocol === 'https:') parts.push('Secure');
		parts.push('SameSite=Lax', `Max-Age=${maxAge}`);
		const cookie = parts.join('; ');
		return new Response(null, {
			status: 303,
			headers: { Location: `/d/${id}`, 'Set-Cookie': cookie, 'Cache-Control': 'no-store' }
		});
	}

	const meta = await loadLiveMeta(env, id, ctx);
	if (!meta) return gone();
	const unlocked = !meta.password || (await cookieValid(request, env, id, meta.password));

	if (rest.length === 0) {
		if (!unlocked) return html(200, passwordPage(id, false));
		return html(200, linkPage(meta, id, Math.floor(Date.now() / 1000)));
	}
	if (rest.length === 1 && rest[0] === 'file') {
		if (!unlocked) return redirect(`/d/${id}`);
		const obj = await env.SHARES.get(fileKey(id));
		if (!obj) return gone();
		const headers = new Headers({
			'Content-Type': 'application/octet-stream',
			'Content-Disposition': contentDisposition(meta.name),
			'Content-Length': String(obj.size),
			'Cache-Control': 'no-store',
			'X-Content-Type-Options': 'nosniff',
			'Referrer-Policy': 'no-referrer'
		});
		return new Response(method === 'HEAD' ? null : obj.body, { status: 200, headers });
	}
	return new Response('not found', { status: 404, headers: { 'Content-Type': 'text/plain; charset=utf-8' } });
}

/** Plain ASCII fallback plus the RFC 5987 UTF-8 form, matching the server's download header. */
export function contentDisposition(name: string): string {
	let fallback = '';
	for (const ch of name) {
		const code = ch.codePointAt(0) ?? 0;
		fallback += code >= 0x20 && code < 0x7f && ch !== '"' && ch !== '\\' ? ch : '_';
	}
	let encoded = '';
	for (const byte of enc.encode(name)) {
		if (
			(byte >= 0x61 && byte <= 0x7a) ||
			(byte >= 0x41 && byte <= 0x5a) ||
			(byte >= 0x30 && byte <= 0x39) ||
			"!#$&+-.^_`|~".includes(String.fromCharCode(byte))
		) {
			encoded += String.fromCharCode(byte);
		} else {
			encoded += `%${byte.toString(16).toUpperCase().padStart(2, '0')}`;
		}
	}
	return `attachment; filename="${fallback}"; filename*=UTF-8''${encoded}`;
}
