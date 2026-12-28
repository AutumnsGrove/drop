# Parcel

Put a file on your own server and share it for a while.

**Status:** the skeleton. It serves a page, keeps an empty database, and can update itself. The
features are not built yet: see [PLAN.md](PLAN.md).

## Run it
    make build
    ./bin/parcel          # http://127.0.0.1:8904

## Settings
| Variable | Default | What |
|---|---|---|
| `PARCEL_ADDR` | `127.0.0.1:8904` | loopback only |
| `PARCEL_DATA_DIR` | `data` | database and snapshots |
| `PARCEL_UPDATE_DIR` | `update-signal` | the update handshake |
| `PARCEL_ALLOWED_HOSTS` | none | names accepted besides loopback |
| `PARCEL_FRAME_ORIGINS` | none | who may frame it, such as the desktop |

## Layout
| Path | What |
|---|---|
| `cmd/`, `internal/` | the Go server |
| `web/` | the SvelteKit app |
| `deploy/` | install script, update watcher, Meridian snippets |

## Check it
    make check
Needs Go, Node, pnpm and golangci-lint. MIT licence.
