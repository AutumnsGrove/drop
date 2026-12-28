# Plan

## Intake
- Name: Parcel
- One sentence: Put a file on your own server and share it for a while.
- Homelab doc: homelab/docs/parcel.md
- Port: 8904 (reserved 2026-12-28)
- Backend: Go
- Frontend: SvelteKit
- Data: uploaded files and their records in data/; expired files are meant to go
- Backup: none yet, because there is nothing to lose. A bucket of its own before the first real data
  (house sheet 8.5)
- Exposure: loopback + tailscale serve; share links are served by a Cloudflare Worker, never by this box
- Identity lock: Host + Origin. Revisit before real data
- Outbound calls: none yet; later the share Worker
- Secrets: none yet; later the Worker signing secret
- Models/providers: none
- Irreversible actions in the UI: deleting anything confirms first
- Limits: request timeouts 30 s (set); `mem_limit` 128m / `memswap_limit` 192m (a guess, measure on
  the box). Size limits: with the features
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
| 5 Backups | before real data |
| Mockups | done, `mockups/` |
| 6 The product | next |

## Open
- Size limit per file and total disk cap. The mockups show 2 GB and 20 GB, which are guesses: check the
  free space on the box.
- A share link is unlisted, not private. Say so where it is made, and expire the R2 copy too.
