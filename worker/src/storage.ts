import { parseMeta, type Meta } from './validate';

export const metaKey = (id: string): string => `shares/${id}/meta.json`;
export const fileKey = (id: string): string => `shares/${id}/file`;
export const sharePrefix = (id: string): string => `shares/${id}/`;

/** Deletes every object under shares/{id}/ (R2 lists at most 1000 keys per call, so it loops). */
export async function deleteShare(bucket: R2Bucket, id: string): Promise<void> {
	let cursor: string | undefined;
	do {
		const page = await bucket.list({ prefix: sharePrefix(id), cursor, limit: 1000 });
		if (page.objects.length) await bucket.delete(page.objects.map((o) => o.key));
		cursor = page.truncated ? page.cursor : undefined;
	} while (cursor);
}

/** The link record for id, or null when it is missing or unreadable. */
export async function readMeta(bucket: R2Bucket, id: string): Promise<Meta | null> {
	const obj = await bucket.get(metaKey(id));
	if (!obj) return null;
	return parseMeta(await obj.text());
}
