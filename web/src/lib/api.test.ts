import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  ApiError,
  askUpdate,
  deleteFile,
  describeUpdate,
  downloadHref,
  getSettings,
  listFiles,
  setDefaultKeep,
  setKeep,
  updateState,
  uploadFile,
} from './api';

const answer = (status: number, body = '{}') =>
  (async () => new Response(body, { status })) as typeof fetch;

describe('updates', () => {
  const on = { installed: true, pending: false };
  it('says what the watcher said', () => {
    expect(describeUpdate({ installed: false, pending: false })).toBe(
      'The updater is not installed.',
    );
    expect(describeUpdate({ ...on, pending: true })).toBe('An update is waiting to run.');
    expect(describeUpdate({ ...on, result: { status: 'failed', detail: 'no disk' } })).toBe(
      'The last update failed: no disk',
    );
    expect(describeUpdate({ ...on, available: { update_available: true, latest: 'b' } })).toBe(
      'A new version is available.',
    );
    expect(describeUpdate(on)).toBe('Not checked yet.');
  });

  it('reads the state and reports a refusal', async () => {
    await expect(updateState(answer(200, '{"installed":true}'))).resolves.toEqual({
      installed: true,
    });
    await expect(updateState(answer(500))).rejects.toThrow('500');
    await expect(askUpdate('check', answer(202, ''))).resolves.toBeUndefined();
    await expect(askUpdate('apply', answer(403))).rejects.toThrow('403');
  });
});

describe('files client', () => {
  it('reads the list and the settings', async () => {
    const file = { id: 'a', name: 'a.txt', size: 2, addedAt: 1, expiresAt: null };
    await expect(
      listFiles(answer(200, JSON.stringify({ files: [file], now: 10 }))),
    ).resolves.toEqual({
      files: [file],
      now: 10,
    });
    await expect(
      getSettings(
        answer(
          200,
          JSON.stringify({
            defaultKeep: '7',
            maxFileBytes: 2,
            totalBytes: 35,
            usedBytes: 0,
            now: 10,
          }),
        ),
      ),
    ).resolves.toMatchObject({ defaultKeep: '7', totalBytes: 35 });
  });

  it('sends keep changes as JSON and the delete as DELETE', async () => {
    const calls: { url: string; init?: RequestInit }[] = [];
    const get = (async (url: string, init?: RequestInit) => {
      calls.push({ url, init });
      return new Response(url.includes('settings') ? '{"defaultKeep":"30"}' : '{"id":"a"}', {
        status: 200,
      });
    }) as unknown as typeof fetch;
    await setKeep('a/b', '30', get);
    await setDefaultKeep('30', get);
    const del = (async () => new Response(null, { status: 204 })) as unknown as typeof fetch;
    await expect(deleteFile('a b', del)).resolves.toBeUndefined();
    expect(calls[0].url).toBe('/api/files/a%2Fb');
    expect(calls[0].init?.method).toBe('PATCH');
    expect(calls[0].init?.body).toBe('{"keep":"30"}');
    expect(calls[1].url).toBe('/api/settings');
    expect(calls[1].init?.body).toBe('{"defaultKeep":"30"}');
    expect(downloadHref('a b')).toBe('/api/files/a%20b/download');
  });

  it('turns an error body into an ApiError with its code', async () => {
    await expect(listFiles(answer(413, '{"error":"too_large"}'))).rejects.toMatchObject({
      status: 413,
      code: 'too_large',
    });
    await expect(listFiles(answer(500, 'not json'))).rejects.toMatchObject({
      status: 500,
      code: 'failed',
    });
    const offline = (async () => {
      throw new TypeError('offline');
    }) as unknown as typeof fetch;
    await expect(listFiles(offline)).rejects.toMatchObject({ status: 0, code: 'offline' });
  });
});

class FakeXHR {
  static last: FakeXHR;
  upload: { onprogress?: (e: { loaded: number }) => void } = {};
  responseType = '';
  status = 0;
  responseText = '';
  method = '';
  url = '';
  sent: unknown = undefined;
  onload?: () => void;
  onerror?: () => void;
  onabort?: () => void;
  ontimeout?: () => void;

  open(method: string, url: string) {
    this.method = method;
    this.url = url;
  }
  send(body: unknown) {
    this.sent = body;
    FakeXHR.last = this;
  }
  abort() {
    this.onabort?.();
  }
  reply(status: number, text: string) {
    this.status = status;
    this.responseText = text;
    this.onload?.();
  }
}

describe('uploadFile', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('uploads multipart, reports progress and resolves the record', async () => {
    vi.stubGlobal('XMLHttpRequest', FakeXHR);
    const file = new File(['hello'], 'notes.txt', { type: 'text/plain' });
    const progress: number[] = [];
    const handle = uploadFile(file, '', (loaded) => progress.push(loaded));
    const xhr = FakeXHR.last;
    expect(xhr.method).toBe('POST');
    expect(xhr.url).toBe('/api/files');
    expect(xhr.sent).toBeInstanceOf(FormData);
    xhr.upload.onprogress?.({ loaded: 3 });
    xhr.reply(201, '{"id":"a","name":"notes.txt"}');
    await expect(handle.promise).resolves.toMatchObject({ id: 'a' });
    expect(progress).toEqual([3]);
  });

  it('adds the keep choice to the query', () => {
    vi.stubGlobal('XMLHttpRequest', FakeXHR);
    uploadFile(new File(['x'], 'a.txt'), '30', () => undefined);
    expect(FakeXHR.last.url).toBe('/api/files?keep=30');
  });

  it('surfaces the server code, an abort and a dropped connection', async () => {
    vi.stubGlobal('XMLHttpRequest', FakeXHR);
    const big = uploadFile(new File(['x'], 'big.bin'), '', () => undefined);
    FakeXHR.last.reply(413, '{"error":"too_large"}');
    await expect(big.promise).rejects.toBeInstanceOf(ApiError);
    await expect(big.promise).rejects.toMatchObject({ status: 413, code: 'too_large' });

    const stop = uploadFile(new File(['x'], 'stop.bin'), '', () => undefined);
    stop.abort();
    await expect(stop.promise).rejects.toMatchObject({ code: 'aborted' });

    const dropped = uploadFile(new File(['x'], 'drop.bin'), '', () => undefined);
    FakeXHR.last.onerror?.();
    await expect(dropped.promise).rejects.toMatchObject({ code: 'offline' });
  });
});
