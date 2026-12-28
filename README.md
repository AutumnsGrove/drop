<div align="center">

<img width="180" height="180" src="web/static/icon-512.png" alt="Parcel's icon: a parcel tied in blue, carried by a coral balloon over a town with lit windows at night">

# Parcel

Put a file on your own server and share it for a while.

</div>

- Upload, download, keep and delete from a phone or a computer.
- Files expire after 7 days unless you choose 1 day, 30 days or keep.
- Share links go through a small Cloudflare Worker, with an optional password.
- Nightly backups to R2. No accounts, and the server listens on loopback only.

## Run it

    make build
    ./bin/parcel          # http://127.0.0.1:8904

| Setting | Default | What |
|---|---|---|
| `PARCEL_ADDR` | `127.0.0.1:8904` | loopback only |
| `PARCEL_DATA_DIR` | `data` | database, uploaded files and snapshots |
| `PARCEL_UPDATE_DIR` | `update-signal` | the update handshake |
| `PARCEL_ALLOWED_HOSTS` | none | names accepted besides loopback |
| `PARCEL_FRAME_ORIGINS` | none | who may frame it, such as Atrium |
| `PARCEL_WORKER_URL` | none | the share Worker, https |
| `PARCEL_WORKER_SECRET` | none | the Worker's signing secret; set both or neither |
| `PARCEL_BACKUP_REMOTE` | `r2parcel:parcel-backups` | the rclone remote and bucket for backups |

## Check it

    make check

Needs Go, Node, pnpm, golangci-lint and Playwright's browsers
(`cd web && pnpm exec playwright install chromium webkit` once).

## More

[API](docs/API.md) · [Backups](docs/BACKUP.md) · [Decisions](docs/DECISIONS.md) · [Plan](PLAN.md)

MIT licence.
