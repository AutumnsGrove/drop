# Plan

## Intake
- Name: Parcel
- One sentence: Put a file on your own server and share it for a while.
- Homelab doc: homelab/docs/parcel.md
- Port: 8904 (reserved 2026-12-28)
- Backend: Go
- Frontend: SvelteKit
- Data: uploaded files and their records in data/; expired files are meant to go
- Backup: nightly to its own R2 bucket `parcel-backups` (snapshot + live files mirror, 30 snapshots,
  rclone remote `r2parcel`); built 2026-12-28 (slice 5, house sheet 8.5)
- Exposure: loopback + tailscale serve; share links are served by a Cloudflare Worker, never by this box
- Identity lock: Host + Origin, revisited before real data on 2026-12-28 and kept (D10)
- Outbound calls: none yet; later the share Worker
- Secrets: none yet; later the Worker signing secret
- Models/providers: none
- Irreversible actions in the UI: deleting anything confirms first
- Limits: request timeouts 30 s (set, and slid per chunk on the two transfer routes); `mem_limit` 128m /
  `memswap_limit` 192m (a guess, measure on the box). Size limits: 2 GB per file, 35 GB total, checked
  against 185 GB free on the box on 2026-12-28 (D9)
- Mockups: `mockups/`, chosen 2026-12-28
- Meridian: everyday, build stamp, restart/stop/start/update
- Installable app: yes (manifest, icons, shell worker)
- Post-boot check: check_docker_health + check_http http://localhost:8904/healthz
- Cloudflare Worker: yes, with sharing
- Licence: MIT

## What it is
Upload a file and it sits on the server. It can expire after a number of days. It can also be shared
with someone outside the tailnet: the file goes to R2 and they get a link. Pixelsort's share Worker
(requests signed by the server) is the pattern to copy. A shared link can have a password, off unless it is
switched on.

No big videos are expected, so uploads are one request each, with no resume.

First version: upload, list, download, delete, expiry. Sharing is the slice after.

## Slices
| Slice | State |
|---|---|
| 0 Skeleton and rules | done |
| 1 A way in | written, not yet run on the box |
| 2 Update handshake and image publishing | written, not yet run on the box |
| 3 Data layer | empty database, snapshot and doctor |
| 4 Meridian and homelab | snippets and doc written, not installed |
| 5 Backups | done, `docs/BACKUP.md`; box drill with the deploy |
| Mockups | done, `mockups/` |
| 6a Files and their records | done |
| 6b The files API | done |
| 6c The files screen | done |
| 6d Share links | done |

## First version pieces
- 6a Files and their records: migration for the `files` table, a writer and a reader pool, the library on
  disk (staging, the two caps, expiry sweep, orphan cleanup), the filename and keep validators.
- 6b The files API: upload, list, download, keep, delete and settings routes behind the guards, streaming
  both ways with a deadline that slides per chunk.
- 6c The files screen: the nine first-version mockup frames, vendored fonts, Vitest, Playwright with axe.
- 6d Share links: a Cloudflare Worker (`worker/`) with its own R2 bucket, signed uploads and deletes,
  the three link pages, an optional PBKDF2 password, expiry enforced by the Worker, the share section
  and Shared chip on the screen, and the sharing frames as browser states.
- 5 Backups: `deploy/backup/` (script, service, timer, 78-check test), `parcel snapshot -out` and
  `parcel verify`, the doctor heartbeat, the `parcel-backups` bucket and `r2parcel` remote, and a
  restore drill from R2 into an empty directory.

## Open
- A share link is unlisted, not private. Say so where it is made, and expire the R2 copy too.
- Slice 5's bucket and scoped token exist and the drill passed from the Mac; the real box drill happens
  with the box deploy.
