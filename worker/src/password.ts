import { constantTimeEqual } from './auth';

// Link passwords: PBKDF2-SHA256 via WebCrypto, computed by the server and only checked here. The
// plaintext is never stored, sent back or logged (D26).
export type PasswordHash = { salt: string; hash: string; iterations: number };

const enc = new TextEncoder();

export function toBase64(bytes: Uint8Array): string {
	let s = '';
	for (const b of bytes) s += String.fromCharCode(b);
	return btoa(s);
}

export function fromBase64(text: string): Uint8Array | null {
	try {
		const bin = atob(text);
		const out = new Uint8Array(bin.length);
		for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
		return out;
	} catch {
		return null;
	}
}

export async function derivePassword(password: string, saltB64: string, iterations: number): Promise<string> {
	const salt = fromBase64(saltB64);
	if (!salt) throw new Error('bad salt');
	const key = await crypto.subtle.importKey('raw', enc.encode(password), 'PBKDF2', false, ['deriveBits']);
	const bits = await crypto.subtle.deriveBits({ name: 'PBKDF2', salt, iterations, hash: 'SHA-256' }, key, 256);
	return toBase64(new Uint8Array(bits));
}

export async function passwordMatches(password: string, stored: PasswordHash): Promise<boolean> {
	try {
		const derived = await derivePassword(password, stored.salt, stored.iterations);
		return constantTimeEqual(derived, stored.hash);
	} catch {
		return false;
	}
}
