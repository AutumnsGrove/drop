<div align="center">

<img width="180" height="180" src="web/static/icon-512.png" alt="Parcel's icon: a parcel tied in blue, carried by a coral balloon over a town with lit windows at night">

# Parcel

Put a file on your own server and share it for a while.

</div>

**Status:** the first version: upload, list, download, delete, keep and expiry, on a phone and on a
computer; share links through a small Cloudflare Worker with an optional password; nightly backups to
Parcel's own R2 bucket (`docs/BACKUP.md`). The box deploy is the slice after; see [PLAN.md](PLAN.md).

## Run it

    make build
    ./bin/parcel          # http://127.0.0.1:8904

Uploaded bytes live in `data/files`, their records in `data/parcel.db`. A file may be up to 2 GB and the
library 35 GB ([DECISIONS.md](docs/DECISIONS.md) 9); a new file is kept 7 days unless you pick 1 day,
30 days or keep, and a file whose time is up is swept within a minute of expiring. The routes are in
[docs/API.md](docs/API.md).

## Settings
| Variable | Default | What |
|---|---|---|
| `PARCEL_ADDR` | `127.0.0.1:8904` | loopback only |
| `PARCEL_DATA_DIR` | `data` | database, uploaded files and snapshots |
| `PARCEL_UPDATE_DIR` | `update-signal` | the update handshake |
| `PARCEL_ALLOWED_HOSTS` | none | names accepted besides loopback |
| `PARCEL_FRAME_ORIGINS` | none | who may frame it, such as Atrium |
| `PARCEL_WORKER_URL` | none | the share Worker, https (http only on loopback for development) |
| `PARCEL_WORKER_SECRET` | none | the Worker's signing secret; set both or neither |
| `PARCEL_BACKUP_REMOTE` | `r2parcel:parcel-backups` | the rclone remote and bucket for nightly backups |

## Layout
| Path | What |
|---|---|
| `cmd/`, `internal/` | the Go server: `server`, `library` (files on disk), `store` (SQLite), `share` (Worker client), `update` |
| `worker/` | the Cloudflare share Worker: signed uploads, R2, link pages, a password check and expiry |
| `web/` | the SvelteKit app, with the fonts and icons bundled into the build |
| `web/e2e/` | Playwright with axe: each mockup frame as a named state, against the real Worker |
| `deploy/` | install script, update watcher, nightly backup (`deploy/backup/`), Meridian snippets |

## Check it
    make check
`make check` runs the formatters, vets, tests, coverage floors, lints, vulnerability scan, the web build
and the end-to-end suite. Needs Go, Node, pnpm, golangci-lint and Playwright's browsers
(`cd web && pnpm exec playwright install chromium webkit` once). MIT licence.
