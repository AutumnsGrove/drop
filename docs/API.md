# API

Every route answers JSON, except a download, which is the file's own bytes. Every reply carries
`Cache-Control: no-store`, and the shell worker never caches `/api` or `/healthz` (`web/src/lib/shell.ts`).
Every route except `/healthz` sits behind the Host and Origin guards (`internal/server`): a request whose
`Host` is neither loopback nor in `PARCEL_ALLOWED_HOSTS` gets 421, and a `POST`, `PATCH` or `DELETE`
whose `Origin` is not this app gets 403.

| Route | What |
|---|---|
| `GET /healthz` | `{"status":"ok","version":"..."}`, exactly two fields, no dependency |
| `GET /api/files` | `{"files":[{id,name,size,addedAt,expiresAt,share}],"now":<unix>}`; expired files are left out, newest first; `share` is `null` or `{id,url,hasPassword,createdAt}` |
| `POST /api/files?keep=1\|7\|30\|keep` | one multipart part named `file`, streamed to disk; 201 with the record. `keep` is optional and defaults to the stored setting |
| `GET /api/files/{id}/download` | the bytes: `application/octet-stream`, `Content-Disposition: attachment` with a plain and an RFC 5987 name, `no-store` |
| `PATCH /api/files/{id}` | `{"keep":"7"}`; counts from the moment picked; 200 with the record |
| `DELETE /api/files/{id}` | 204; a shared link is revoked first, then the record, then the bytes |
| `POST /api/files/{id}/share` | `{}` or `{"password":"..."}`; 201 with `{id,url,hasPassword,createdAt}`; 200 with the existing link if there is one |
| `PATCH /api/files/{id}/share` | `{"password":"..."}` sets it, `""` clears it; 200 with the share |
| `DELETE /api/files/{id}/share` | 204; stopping an already stopped link is also 204 |
| `GET /api/settings` | `{"defaultKeep","maxFileBytes","totalBytes","usedBytes","now","sharing"}`; `sharing` is false when the Worker is not configured |
| `PATCH /api/settings` | `{"defaultKeep":"30"}`; 200 with the settings as they now are |
| `GET /api/update` | the watcher's state: `installed`, `pending`, `available`, `result` |
| `POST /api/update/check`, `POST /api/update/apply` | 202; ask the host watcher for a check or an update |

`now` is the server's clock in Unix seconds, so the countdown on a phone does not depend on the phone's
time. `expiresAt` is `null` for a file kept until deleted.

Errors are `{"error":"code"}` with the status beside it:

| Status | Code | When |
|---|---|---|
| 400 | `bad_name`, `bad_keep`, `bad_request`, `bad_password` | a name `CleanName` refuses, a keep that is not one of the four, an unreadable body, a password over 256 bytes or not UTF-8 |
| 404 | `not_found`, `not_shared` | no such file, expired or deleted, or its bytes are gone; or the file has no share link |
| 502 | `worker_error` | the share Worker did not accept the request or could not be reached |
| 503 | `not_configured` | sharing was asked for but `PARCEL_WORKER_URL` and `PARCEL_WORKER_SECRET` are not both set |
| 408 | `timeout` | the request was cancelled or ran out of time mid-transfer |
| 413 | `too_large` | the file is over 2 GB |
| 507 | `full` | recording it would take the library past 35 GB |
| 500 | `internal` | anything unexpected; logged, not described |

Transfers in both directions slide a 30 s idle deadline on every chunk (D17), so a slow phone upload is
not cut off and a stalled one is.

## Share Worker

A shared file is copied to the `parcel-share` Worker's own R2 bucket through the Worker, never by a
plain bucket link (D6). The server signs every request with `X-PS-Timestamp`, `X-PS-Content-SHA256`
and `X-PS-Signature` (HMAC-SHA256 with `"PS1\nMETHOD\nPATH\nTIMESTAMP\nBODYSHA"`); the Worker
refuses unsigned, stale (over 300 s) or mismatched requests with 401. The secret lives only in the
server's environment and the Worker's secret binding.

| Worker route | Auth | What |
|---|---|---|
| `PUT /api/shares/{id}` | signed | store the link record `{v:1,name,size,created,expires,password?}`, at most 4 KB |
| `PUT /api/shares/{id}/file` | signed | store the bytes, `application/octet-stream`, at most 2 GB, hash checked by R2 |
| `DELETE /api/shares/{id}` | signed | remove every object under the link; idempotent |
| `GET /d/{id}` | public | the download page, the password prompt, or the gone page |
| `POST /d/{id}` | public | the password form; sets an HttpOnly, SameSite=Lax cookie on success |
| `GET /d/{id}/file` | public | the bytes as an attachment with a plain and an RFC 5987 name |

A link is one file and carries the file's expiry. The Worker refuses an expired link (404, the same
gone page as a link that never existed) even when the server is not running, and removes the objects
in the background; a nightly cron sweep cleans up records whose expiry has passed or whose upload
never finished. `PATCH /api/files/{id}` pushes the new expiry, `DELETE /api/files/{id}` and stopping
sharing delete the R2 copy first: if the Worker is unreachable the change fails with 502 and nothing
is altered, so a deleted file never leaves a working link. An expired file's link is revoked by the
sweep, and a revocation that failed is retried on later sweeps from the share row.

Link passwords are off unless switched on (D6). The server stores a salted PBKDF2-SHA256 hash
(600,000 iterations, D26) and sends only the salt, hash and iteration count in the link record; the
Worker checks a submitted password with WebCrypto PBKDF2 in constant time. Plaintext is never
stored, returned or logged. The link pages send no external request and allow no script.
