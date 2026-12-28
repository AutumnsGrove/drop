import { env } from 'cloudflare:workers';
import { expect, test } from 'vitest';
import { sweep } from '../src/scheduled';
import { meta } from './helpers';

const NOW = Date.now();
const secs = (offset: number) => Math.floor(NOW / 1000) + offset;
const letter = (n: number) => String.fromCharCode(97 + n);
const id = (n: number) => `bulk${letter(Math.floor(n / 26))}${letter(n % 26)}`.padEnd(26, 'a');

async function share(name: string, expires: number | null | 'bad') {
	const body = expires === 'bad' ? 'not json' : meta({ expires });
	await env.SHARES.put(`shares/${name}/meta.json`, body);
	await env.SHARES.put(`shares/${name}/file`, 'x');
}
const exists = async (name: string) => (await env.SHARES.head(`shares/${name}/meta.json`)) !== null;

test('expired is deleted; future, forever and malformed are kept', async () => {
	await share('expiredaaaaaaaaaaaaaaaaaaa', secs(-5));
	await share('futureaaaaaaaaaaaaaaaaaaaa', secs(3600));
	await share('foreveraaaaaaaaaaaaaaaaaaa', null);
	await share('brokenaaaaaaaaaaaaaaaaaaaa', 'bad');
	const r = await sweep(env, NOW);
	expect(r.deleted).toBe(1);
	expect(await exists('expiredaaaaaaaaaaaaaaaaaaa')).toBe(false);
	expect(await exists('futureaaaaaaaaaaaaaaaaaaaa')).toBe(true);
	expect(await exists('foreveraaaaaaaaaaaaaaaaaaa')).toBe(true);
	expect(await exists('brokenaaaaaaaaaaaaaaaaaaaa')).toBe(true);
});

test('a file with no record is deleted only once it is a day old', async () => {
	await env.SHARES.put('shares/halfdoneaaaaaaaaaaaaaaaaaa/file', 'x');
	expect((await sweep(env, NOW)).deleted).toBe(0);
	expect((await sweep(env, NOW + 25 * 3600 * 1000)).deleted).toBeGreaterThanOrEqual(1);
	expect(await env.SHARES.head('shares/halfdoneaaaaaaaaaaaaaaaaaa/file')).toBeNull();
});

test('210 expired shares need two runs, 200 at a time', async () => {
	for (let i = 0; i < 210; i += 42) {
		await Promise.all(Array.from({ length: 42 }, (_, j) => share(id(i + j), secs(-10))));
	}
	const first = await sweep(env, NOW);
	expect(first.checked).toBe(200);
	expect(first.deleted).toBeGreaterThan(0);
	const second = await sweep(env, NOW);
	expect(first.deleted + second.deleted).toBe(210);
	const left = (await env.SHARES.list({ prefix: 'shares/bulk', delimiter: '/' })).delimitedPrefixes;
	expect(left).toHaveLength(0);
});
