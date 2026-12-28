# Backups

Slice 5 (D11, D32-D36). Parcel's irreplaceable data is the database and the files in the library:
`data/parcel.db` (records, settings, share links) and `data/files/<id>` (the bytes). Every night they
go to Parcel's own Cloudflare R2 bucket, `parcel-backups`, through rclone.

Share links' copies in the `parcel-share` bucket are **not** part of this backup: they are a copy of
a live file, made to serve a link, and stopping a share or deleting the file removes them (D25-D27).
The original file is in the library and is backed up here.

## What a night does

`deploy/backup/backup.sh` runs as the deploy user (`parcel-backup.service`, `parcel-backup.timer`) at
**04:40 local time with up to 10 minutes of jitter** (`Persistent=true`):

1. **Guards.** `data/parcel.db` and `data/files` must exist. A missing data volume is a lost disk, not
   an empty library, and the script refuses to run over the good copy in R2.
2. **Snapshot and its file set.** Through the running container:
   `docker compose exec -T parcel /parcel snapshot -out backups/nightly.db`. That is `VACUUM INTO`,
   then the snapshot is opened and `PRAGMA integrity_check`ed; a separate file from the watcher's
   `pre-update.db`. `parcel verify` prints the record counts, and `parcel verify -ids` prints the
   exact ids the snapshot names. Each id is hard-linked into a staging directory beside
   `data/backups/` (a file deleted or swept during the run keeps its bytes through the link); if a
   file vanished between the snapshot and linking, the script retakes the snapshot (up to three
   tries, then it refuses rather than backup an inconsistent set).
3. **Local retention.** The snapshot becomes `data/backups/parcel-YYYY-MM-DD.db`; the newest 30 dated
   snapshots are kept on the box, pruned before anything remote so an unreachable bucket cannot let
   them pile up.
4. **Files first.** `rclone copy` of the staged snapshot ids to `<remote>/files/`. Files are never
   changed once published, so an id uploads once; every snapshot id must then appear in the remote
   listing. A file uploaded after the snapshot waits for the next night's snapshot.
5. **Snapshot.** `rclone copyto` to `<remote>/db/parcel-YYYY-MM-DD.db`, then the snapshot is read back
   and its SHA-256 compared: an upload that reported success is not a backup until the bytes match.
6. **Remote retention.** The newest 30 dated snapshots stay in `<remote>/db/`; older ones are deleted
   only after tonight's snapshot verified.
7. **Mirror the snapshot's file set.** Remote files not named by tonight's snapshot are removed from
   `<remote>/files/`, so deleted or expired files leave the bucket and the newest snapshot is always
   restorable. `rclone sync` is never used: uploads are `copy`, removals are an explicit per-object
   delete after the snapshot verified.
8. **Heartbeat.** `data/backups/heartbeat` (UTC) is written only on success. `parcel doctor` warns
   `none yet` on a fresh box and fails when the heartbeat is older than 48 hours or unreadable.

A failure exits non-zero, explains itself in the journal, uploads no snapshot it could not verify and
leaves the heartbeat alone.

## Bucket, token and rclone

Made with the `cf` CLI:

- R2 bucket **`parcel-backups`**.
- An account API token named `parcel-backups`, scoped to `parcel-backups` only, with
  **Workers R2 Storage Bucket Item Write** (read and write objects). Use the token's `id` as the S3
  Access Key ID and the **SHA-256 hex digest of the token value** as the Secret Access Key; R2 expects
  the hash, not the raw value.
- **rclone remote `r2parcel`** in the deploy user's `~/.config/rclone/rclone.conf` (mode `0600`):

```ini
[r2parcel]
type = s3
provider = Cloudflare
access_key_id = <token id>
secret_access_key = <sha256 of the token value>
endpoint = https://<account-id>.r2.cloudflarestorage.com
acl = private
no_check_bucket = true
```

`no_check_bucket = true` because the token cannot list buckets, only this one. The credentials live
only in the rclone config (not in this repo, the image or `.env`). `.env` names the target with no
secret: `PARCEL_BACKUP_REMOTE=r2parcel:parcel-backups` (the same default when the line is absent).

## Run it by hand

```bash
sudo systemctl start parcel-backup.service
journalctl -u parcel-backup.service -n 5
rclone lsf r2parcel:parcel-backups/db/
rclone lsf r2parcel:parcel-backups/files/ | wc -l
docker compose exec parcel /parcel doctor      # backup heartbeat line
```

## Restore

Restore the newest snapshot and the current files. The files mirror is the live library, so an
*older* DB snapshot may name a file that has since been deleted (it is no longer in `files/`); use
the newest snapshot for a complete restore, or an older one when only rolling the database back.

### Rehearse into an empty directory (the drill)

```bash
NEWEST=$(rclone lsf r2parcel:parcel-backups/db | grep -E '^parcel-[0-9]{4}-[0-9]{2}-[0-9]{2}\.db$' | sort | tail -n 1)
mkdir -p /tmp/parcel-restore/data/files
rclone copyto "r2parcel:parcel-backups/db/$NEWEST" /tmp/parcel-restore/data/parcel.db
rclone copy r2parcel:parcel-backups/files /tmp/parcel-restore/data/files
chmod 600 /tmp/parcel-restore/data/parcel.db /tmp/parcel-restore/data/files/*
# verify and start the restored copy on another port, beside the live one
docker compose run --rm -v /tmp/parcel-restore/data:/data --entrypoint /parcel parcel verify /data/parcel.db
```

Compare the restored file names and SHA-256 manifest with `data/files/`, and the record count with
`GET http://127.0.0.1:8904/api/files` (or `parcel verify` on the live snapshot).

### Restore over `data/` on the box

```bash
sudo systemctl stop parcel-backup.timer                 # keep a restore from racing a backup
cd ~/Parcel
docker compose stop
NEWEST=$(rclone lsf r2parcel:parcel-backups/db | grep -E '^parcel-[0-9]{4}-[0-9]{2}-[0-9]{2}\.db$' | sort | tail -n 1)
mv data "data.broken-$(date -u +%Y%m%dT%H%M%SZ)"
mkdir -p data/files && chmod 700 data
rclone copyto "r2parcel:parcel-backups/db/$NEWEST" data/parcel.db
rclone copy r2parcel:parcel-backups/files data/files
rm -f data/parcel.db-wal data/parcel.db-shm
sudo chown -R 1000:1000 data
chmod 600 data/parcel.db
docker compose up -d
docker compose exec parcel /parcel verify /data/parcel.db
docker compose exec parcel /parcel doctor                # backup heartbeat warns until the next run
sudo systemctl start parcel-backup.timer
```

The restored `parcel.db` is a whole database: never copy a `-wal` or `-shm` beside it. The heartbeat
is not part of the backup, so `doctor` warns `none yet` until the next nightly run (or run the backup
service once).

## Restore drill record

**Drilled 2026-12-28** against the real `parcel-backups` bucket, first from the Mac before the box
deploy (a scratch data directory driven by the real app binary through a thin `docker compose exec`
shim, and the real `rclone`) and then **on the box** the day it deployed, with synthetic files only.

- Took a fresh backup: `backup ok: parcel-2026-12-28.db (36K), 3 file record(s), 3 file(s) in the
  snapshot, 0 old snapshot(s) removed, 0 deleted file(s) removed from the backup, 0 old local
  snapshot(s) removed, remote r2parcel:parcel-backups`. R2 held `db/parcel-2026-12-28.db` and the
  three `files/` ids; `parcel verify` on the snapshot printed `ok: 3 file(s), 0 share(s)` and
  `verify -ids` listed the same three ids the bucket held.
- Restored from R2 into an empty directory: `verify` printed `ok: 3 file(s), 0 share(s)`, the SHA-256
  manifests of `data/files/` and the restored `files/` were identical (3 files: 620 B, 38 B, 512 KiB),
  and a scratch server on the restored copy answered `/api/files` with the same list as the live one
  and byte-identical downloads for all three.
- Deleted one file from the live copy and ran the backup again: `backup ok: ... 2 file record(s), 2
  file(s) in the snapshot, ..., 1 deleted file(s) removed from the backup`. R2 listing dropped to two
  objects and `verify` on the read-back snapshot printed `ok: 2 file(s), 0 share(s)`.
- `doctor` on the scratch copy printed `ok backup heartbeat (last backup 0s ago)`.
- Re-run after the snapshot-id change (D37): the same counts, and the mirror kept a file deleted
  mid-copy because the snapshot named it (covered by the test suite too).
- The Mac drill's objects were purged from the bucket afterwards, so it started empty for the box
  install.

**Box drill, 2026-12-28 (passed):** on the potato with the deployed `r48.2945ad2` image and real
`parcel-backup.service`, three synthetic files (620 B, 42 B, 512 KiB) uploaded through the API and the
first backup written: `backup ok: parcel-2026-12-28.db (36K), 3 file record(s), 3 file(s) in the
snapshot…`; R2 held `db/parcel-2026-12-28.db` and the three `files/` ids. Restoring from R2 into an
empty directory gave `verify` → `ok: 3 file(s), 0 share(s)`, SHA-256 manifests identical to live, and a
scratch container on the restored copy answered `/api/files` with the live list and byte-identical
downloads for all three; `doctor` printed `ok backup heartbeat (last backup 0s ago)`. Deleting the three
synthetic files and re-running the backup gave `0 file record(s), 0 file(s) in the snapshot, 3 deleted
file(s) removed from the backup`; the bucket now holds the clean `parcel-2026-12-28.db` (0 records) and
an empty `files/` prefix. Scratch directory and seeds were removed.
