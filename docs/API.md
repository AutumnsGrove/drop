# API

Every route answers JSON, except a download, which is the file's own bytes. Every reply carries
`Cache-Control: no-store`, and the shell worker never caches `/api` or `/healthz` (`web/src/lib/shell.ts`).
Every route except `/healthz` sits behind the Host and Origin guards (`internal/server`): a request whose
`Host` is neither loopback nor in `PARCEL_ALLOWED_HOSTS` gets 421, and a `POST`, `PATCH` or `DELETE`
whose `Origin` is not this app gets 403.

| Route | What |
|---|---|
| `GET /healthz` | `{"status":"ok","version":"..."}`, exactly two fields, no dependency |
| `GET /api/files` | `{"files":[{id,name,size,addedAt,expiresAt}],"now":<unix>}`; expired files are left out, newest first |
| `POST /api/files?keep=1\|7\|30\|keep` | one multipart part named `file`, streamed to disk; 201 with the record. `keep` is optional and defaults to the stored setting |
| `GET /api/files/{id}/download` | the bytes: `application/octet-stream`, `Content-Disposition: attachment` with a plain and an RFC 5987 name, `no-store` |
| `PATCH /api/files/{id}` | `{"keep":"7"}`; counts from the moment picked; 200 with the record |
| `DELETE /api/files/{id}` | 204; the record goes first, then the bytes |
| `GET /api/settings` | `{"defaultKeep","maxFileBytes","totalBytes","usedBytes","now"}` |
| `PATCH /api/settings` | `{"defaultKeep":"30"}`; 200 with the settings as they now are |
| `GET /api/update` | the watcher's state: `installed`, `pending`, `available`, `result` |
| `POST /api/update/check`, `POST /api/update/apply` | 202; ask the host watcher for a check or an update |

`now` is the server's clock in Unix seconds, so the countdown on a phone does not depend on the phone's
time. `expiresAt` is `null` for a file kept until deleted.

Errors are `{"error":"code"}` with the status beside it:

| Status | Code | When |
|---|---|---|
| 400 | `bad_name`, `bad_keep`, `bad_request` | a name `CleanName` refuses, a keep that is not one of the four, an unreadable body |
| 404 | `not_found` | no such file, expired or deleted, or its bytes are gone |
| 408 | `timeout` | the request was cancelled or ran out of time mid-transfer |
| 413 | `too_large` | the file is over 2 GB |
| 507 | `full` | recording it would take the library past 35 GB |
| 500 | `internal` | anything unexpected; logged, not described |

Transfers in both directions slide a 30 s idle deadline on every chunk (D17), so a slow phone upload is
not cut off and a stalled one is.
