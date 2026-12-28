import { verify } from './auth';
import { handlePublic } from './public';
import { sweep } from './scheduled';
import { handleShares, json, type Env } from './shares';

export type { Env };

export default {
	async fetch(request: Request, env: Env, ctx: ExecutionContext): Promise<Response> {
		const path = new URL(request.url).pathname;
		if (path.startsWith('/d/')) return handlePublic(request, env, ctx);
		// Everything under /api needs the server's signature; nothing is written or read without it.
		if (path.startsWith('/api/')) {
			const verdict = await verify(request, env.SHARED_SECRET, Math.floor(Date.now() / 1000));
			if (verdict !== 'ok') return json(401, { error: verdict });
			return (await handleShares(request, env, path)) ?? json(404, { error: 'not_found' });
		}
		return new Response('not found', { status: 404, headers: { 'Content-Type': 'text/plain; charset=utf-8' } });
	},
	async scheduled(_event: ScheduledController, env: Env, ctx: ExecutionContext): Promise<void> {
		ctx.waitUntil(sweep(env));
	}
} satisfies ExportedHandler<Env>;
