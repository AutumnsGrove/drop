import { fromBase64, type PasswordHash } from './password';

// The limits mirror the server (D9, docs/API.md): what is stored here is a copy of a file the library
// already accepted.
export const MAX_FILE_BYTES = 2_147_483_648;
export const MAX_META_BYTES = 4096;
export const MAX_PASSWORD_BYTES = 256;

const ID_RE = /^[a-z2-7]{26}$/;
const enc = new TextEncoder();

export const isShareId = (s: string): boolean => ID_RE.test(s);

export type Meta = {
	v: 1;
	name: string;
	size: number;
	created: number;
	expires: number | null;
	password?: PasswordHash;
};

const isInt = (v: unknown): v is number => typeof v === 'number' && Number.isInteger(v);

/** Reads a link record, or null when it is not one this Worker wrote. */
export function parseMeta(text: string): Meta | null {
	if (enc.encode(text).length > MAX_META_BYTES) return null;
	let raw: unknown;
	try {
		raw = JSON.parse(text);
	} catch {
		return null;
	}
	if (typeof raw !== 'object' || raw === null || Array.isArray(raw)) return null;
	const m = raw as Record<string, unknown>;
	if (m.v !== 1) return null;
	if (typeof m.name !== 'string') return null;
	const nameBytes = enc.encode(m.name).length;
	if (nameBytes < 1 || nameBytes > 255) return null;
	if (/[\u0000-\u001f\u007f]/.test(m.name)) return null;
	if (!isInt(m.size) || m.size < 0 || m.size > MAX_FILE_BYTES) return null;
	if (!isInt(m.created) || m.created < 0) return null;
	if (m.expires !== null && (!isInt(m.expires) || m.expires < 0)) return null;
	const meta: Meta = { v: 1, name: m.name, size: m.size, created: m.created, expires: m.expires as number | null };
	if (m.password !== undefined) {
		const pw = parsePassword(m.password);
		if (!pw) return null;
		meta.password = pw;
	}
	return meta;
}

function parsePassword(raw: unknown): PasswordHash | null {
	if (typeof raw !== 'object' || raw === null || Array.isArray(raw)) return null;
	const p = raw as Record<string, unknown>;
	if (typeof p.salt !== 'string' || typeof p.hash !== 'string') return null;
	if (!isInt(p.iterations) || p.iterations < 1000 || p.iterations > 2_000_000) return null;
	const salt = fromBase64(p.salt);
	const hash = fromBase64(p.hash);
	if (!salt || salt.length < 16 || salt.length > 64) return null;
	if (!hash || hash.length !== 32) return null;
	return { salt: p.salt, hash: p.hash, iterations: p.iterations };
}
