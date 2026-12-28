import type { Policy } from '@autumnsgrove/shell';

export const policy: Policy = {
  cachePrefix: 'drop-shell-',
  // Always data, never cache.
  dataPaths: ['/api', '/healthz'],
};
