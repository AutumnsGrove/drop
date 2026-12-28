// The one typed client. Components never call fetch, XHR or a socket; everything goes through here.
export class ApiError extends Error {
  constructor(
    public readonly status: number,
    public readonly code: string,
  ) {
    super(code);
    this.name = 'ApiError';
  }
}

export type Keep = '1' | '7' | '30' | 'keep';

export type ShareInfo = {
  id: string;
  url: string;
  hasPassword: boolean;
  createdAt: number;
};

export type FileRecord = {
  id: string;
  name: string;
  size: number;
  addedAt: number;
  expiresAt: number | null;
  share: ShareInfo | null;
};

export type FileList = { files: FileRecord[]; now: number };

export type Settings = {
  defaultKeep: Keep;
  maxFileBytes: number;
  totalBytes: number;
  usedBytes: number;
  now: number;
  sharing: boolean;
};

export type UpdateState = {
  installed: boolean;
  pending: boolean;
  available?: { update_available: boolean; latest: string };
  result?: { status: 'ok' | 'failed' | 'skipped'; detail: string };
};

async function answer<T>(pending: Promise<Response>): Promise<T> {
  let res: Response;
  try {
    res = await pending;
  } catch {
    throw new ApiError(0, 'offline');
  }
  if (!res.ok) {
    let code = 'failed';
    try {
      const body = (await res.json()) as { error?: string };
      if (body.error) code = body.error;
    } catch {
      // not JSON: keep the generic code
    }
    throw new ApiError(res.status, code);
  }
  if (res.status === 204) return undefined as T;
  return (await res.json()) as T;
}

const json = (method: string, body: unknown): RequestInit => ({
  method,
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify(body),
});

export function listFiles(get: typeof fetch = fetch): Promise<FileList> {
  return answer(get('/api/files'));
}

export function getSettings(get: typeof fetch = fetch): Promise<Settings> {
  return answer(get('/api/settings'));
}

export function setDefaultKeep(keep: Keep, get: typeof fetch = fetch): Promise<Settings> {
  return answer(get('/api/settings', json('PATCH', { defaultKeep: keep })));
}

export function setKeep(id: string, keep: Keep, get: typeof fetch = fetch): Promise<FileRecord> {
  return answer(get(`/api/files/${encodeURIComponent(id)}`, json('PATCH', { keep })));
}

export function deleteFile(id: string, get: typeof fetch = fetch): Promise<void> {
  return answer(get(`/api/files/${encodeURIComponent(id)}`, { method: 'DELETE' }));
}

export function createShare(id: string, get: typeof fetch = fetch): Promise<ShareInfo> {
  return answer(get(`/api/files/${encodeURIComponent(id)}/share`, json('POST', {})));
}

export function setSharePassword(
  id: string,
  password: string,
  get: typeof fetch = fetch,
): Promise<ShareInfo> {
  return answer(get(`/api/files/${encodeURIComponent(id)}/share`, json('PATCH', { password })));
}

export function stopSharing(id: string, get: typeof fetch = fetch): Promise<void> {
  return answer(get(`/api/files/${encodeURIComponent(id)}/share`, { method: 'DELETE' }));
}

// Without the leading slash, so the screen resolves it as a pathname beside its app routes; with the
// base path unset that is /api/files/<id>/download.
export function downloadHref(id: string): string {
  return `/api/files/${encodeURIComponent(id)}/download`;
}

export type Upload = { promise: Promise<FileRecord>; abort: () => void };

/**
 * Uploads one file as multipart form data, reporting progress as it goes. XMLHttpRequest is the only
 * browser API that reports upload progress, which is why it lives here and nowhere else (D18).
 */
export function uploadFile(
  file: File,
  keep: Keep | '',
  onProgress: (loaded: number) => void,
): Upload {
  const xhr = new XMLHttpRequest();
  const promise = new Promise<FileRecord>((resolve, reject) => {
    const form = new FormData();
    form.append('file', file, file.name);
    xhr.open('POST', keep ? `/api/files?keep=${encodeURIComponent(keep)}` : '/api/files');
    xhr.responseType = 'text';
    xhr.upload.onprogress = (e) => onProgress(e.loaded);
    xhr.onload = () => {
      let body: unknown;
      try {
        body = JSON.parse(xhr.responseText);
      } catch {
        body = undefined;
      }
      if (xhr.status >= 200 && xhr.status < 300 && body) {
        resolve(body as FileRecord);
        return;
      }
      const code = (body as { error?: string } | undefined)?.error ?? 'failed';
      reject(new ApiError(xhr.status, code));
    };
    xhr.onerror = () => reject(new ApiError(0, 'offline'));
    xhr.onabort = () => reject(new ApiError(0, 'aborted'));
    xhr.ontimeout = () => reject(new ApiError(0, 'timeout'));
    xhr.send(form);
  });
  return { promise, abort: () => xhr.abort() };
}

export async function updateState(get: typeof fetch = fetch): Promise<UpdateState> {
  const res = await get('/api/update');
  if (!res.ok) throw new Error(`The server answered ${res.status}.`);
  return (await res.json()) as UpdateState;
}

export async function askUpdate(what: 'check' | 'apply', get: typeof fetch = fetch): Promise<void> {
  const res = await get(`/api/update/${what}`, { method: 'POST' });
  if (!res.ok) throw new Error(`The server answered ${res.status}.`);
}

export function describeUpdate(s: UpdateState): string {
  if (!s.installed) return 'The updater is not installed.';
  if (s.pending) return 'An update is waiting to run.';
  if (s.result?.status === 'failed') return `The last update failed: ${s.result.detail}`;
  if (s.available?.update_available) return 'A new version is available.';
  if (s.available) return 'You have the newest version.';
  return 'Not checked yet.';
}
