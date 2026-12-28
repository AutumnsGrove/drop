import { expect, test } from 'vitest';
import { constantTimeEqual, sign, verify, verifiedBody } from '../src/auth';
import { derivePassword, passwordMatches } from '../src/password';
import password from './password.json';
import vectors from './vectors.json';

const SECRET = 'test-secret';

function signed(v: (typeof vectors)[number], over: Partial<Record<string, string>> = {}): Request {
	const headers = new Headers({
		'X-PS-Timestamp': over.timestamp ?? v.timestamp,
		'X-PS-Content-SHA256': over.bodySha ?? v.bodySha,
		'X-PS-Signature': over.signature ?? v.signature
	});
	return new Request('https://x.test' + (over.path ?? v.path), { method: over.method ?? v.method, headers });
}
const flip = (s: string) => s.slice(0, -1) + (s.endsWith('0') ? '1' : '0');

for (const v of vectors) {
	test(`vector "${v.name}": signs to the recorded value`, async () => {
		expect(await sign(SECRET, v.method, v.path, v.timestamp, v.bodySha)).toBe(v.signature);
	});
	test(`vector "${v.name}": accepted`, async () => {
		expect(await verify(signed(v), SECRET, Number(v.timestamp))).toBe('ok');
	});
	test(`vector "${v.name}": any one-character change is rejected`, async () => {
		const now = Number(v.timestamp);
		expect(await verify(signed(v, { method: v.method === 'GET' ? 'PUT' : 'GET' }), SECRET, now)).toBe('bad-signature');
		expect(await verify(signed(v, { path: v.path + 'x' }), SECRET, now)).toBe('bad-signature');
		expect(await verify(signed(v, { timestamp: flip(v.timestamp) }), SECRET, now)).toBe('bad-signature');
		expect(await verify(signed(v, { bodySha: flip(v.bodySha) }), SECRET, now)).toBe('bad-signature');
		expect(await verify(signed(v, { signature: flip(v.signature) }), SECRET, now)).toBe('bad-signature');
	});
}

test('missing headers and a wrong secret', async () => {
	const v = vectors[0];
	expect(await verify(new Request('https://x.test' + v.path, { method: v.method }), SECRET, Number(v.timestamp))).toBe(
		'missing'
	);
	expect(await verify(signed(v), 'another-secret', Number(v.timestamp))).toBe('bad-signature');
	expect(await verify(signed(v), SECRET, Number(v.timestamp) + 301)).toBe('stale');
	expect(await verify(signed(v), SECRET, Number(v.timestamp) + 299)).toBe('ok');
	expect(await verify(signed(v, { timestamp: 'not-a-number' }), SECRET, Number(v.timestamp))).toBe('bad-signature');
});

test('constantTimeEqual compares equal-length strings', () => {
	expect(constantTimeEqual('abcdef', 'abcdef')).toBe(true);
	expect(constantTimeEqual('abcdef', 'abcdeg')).toBe(false);
	expect(constantTimeEqual('abc', 'abcdef')).toBe(false);
});

test('a body whose hash differs from the declared one errors', async () => {
	const body = new ReadableStream({
		start(c) {
			c.enqueue(new TextEncoder().encode('hello'));
			c.close();
		}
	});
	const out = verifiedBody(body, '0'.repeat(64)).getReader();
	await expect(
		(async () => {
			for (;;) {
				const { done } = await out.read();
				if (done) break;
			}
		})()
	).rejects.toThrow(/hash_mismatch/);
});

test('PBKDF2-SHA256 matches the shared Go vector', async () => {
	expect(await derivePassword(password.password, password.salt, password.iterations)).toBe(password.hash);
	expect(await passwordMatches(password.password, { salt: password.salt, hash: password.hash, iterations: password.iterations })).toBe(true);
	expect(await passwordMatches('wrong pony', { salt: password.salt, hash: password.hash, iterations: password.iterations })).toBe(false);
});
