import { deleteShare, metaKey, sharePrefix } from './storage';
import { isShareId, parseMeta } from './validate';

// Nightly sweep: removes links whose expiry has passed and leftover files that never got a record.
// Bounded work per run (200 links); the next run continues. A malformed record is skipped, never thrown.

const MAX_PER_RUN = 200;
const DAY_MS = 24 * 3600 * 1000;

export async function sweep(env: { SHARES: R2Bucket }, nowMs: number = Date.now()): Promise<{ checked: number; deleted: number }> {
	const now = Math.floor(nowMs / 1000);
	let checked = 0;
	let deleted = 0;
	let cursor: string | undefined;
	do {
		const page = await env.SHARES.list({ prefix: 'shares/', delimiter: '/', cursor, limit: 1000 });
		for (const prefix of page.delimitedPrefixes) {
			if (checked >= MAX_PER_RUN) return { checked, deleted };
			checked++;
			const id = prefix.slice('shares/'.length, -1);
			if (!isShareId(id)) continue;
			const obj = await env.SHARES.get(metaKey(id));
			if (obj) {
				let text: string;
				try {
					text = await obj.text();
				} catch {
					continue;
				}
				const meta = parseMeta(text);
				if (meta && meta.expires !== null && meta.expires <= now) {
					await deleteShare(env.SHARES, id);
					deleted++;
				}
				continue;
			}
			// No record: an upload interrupted before its record landed. Leave anything fresh alone.
			const listing = await env.SHARES.list({ prefix: sharePrefix(id), limit: 2 });
			if (listing.objects.length === 0) continue;
			const oldest = Math.min(...listing.objects.map((o) => o.uploaded.getTime()));
			if (oldest < nowMs - DAY_MS) {
				await deleteShare(env.SHARES, id);
				deleted++;
			}
		}
		cursor = page.truncated ? page.cursor : undefined;
	} while (cursor && checked < MAX_PER_RUN);
	return { checked, deleted };
}
