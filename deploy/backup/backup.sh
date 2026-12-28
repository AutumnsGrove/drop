#!/usr/bin/env bash
# Parcel nightly backup (docs/BACKUP.md, D32): a consistent database snapshot plus a mirror of the
# live files to the parcel-backups R2 bucket through rclone. Writes data/backups/heartbeat only
# after a run succeeds; doctor reads that file.
#
#   bash deploy/backup/backup.sh
#
# What it does, in order:
#
#   1. Guard: data/parcel.db and data/files must exist. A missing data volume is a lost disk, not an
#      empty library, and must never be backed up over the good copy in R2.
#   2. A fresh snapshot through the running container's own `/parcel snapshot -out backups/nightly.db`
#      (VACUUM INTO, then opened and integrity-checked), and `/parcel verify` on it for the counts.
#      The file name is deliberately not the watcher's pre-update.db.
#   3. Copy the nightly snapshot to data/backups/parcel-<date>.db and prune the local dated snapshots
#      to $KEEP (before anything remote, so an unreachable bucket cannot let them pile up).
#   4. Live files first: `rclone copy` data/files to <remote>/files/ (files never change once
#      published, so an id uploads once), then every live id must appear in the remote listing.
#   5. The database snapshot to <remote>/db/parcel-<date>.db, then read it back and compare SHA-256:
#      an upload that reported success is not a backup until the object is the same bytes.
#   6. Remote snapshot retention: keep the newest $KEEP, only after tonight's snapshot verified.
#   7. Mirror the live library: remote files no longer live locally (deleted or expired) are removed,
#      so the backup bucket never resurrects a file the library has dropped.
#   8. Write data/backups/heartbeat (UTC) and print one summary line.
#
# Exits non-zero on any failure. The restore runbook and drill are in docs/BACKUP.md.
set -euo pipefail

DIR="${PARCEL_DIR:-$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)}"
DATA="${PARCEL_DATA_DIR:-$DIR/data}"
KEEP="${PARCEL_BACKUP_KEEP:-30}"
SERVICE="${PARCEL_SERVICE:-parcel}"
LOCAL_DIR="$DATA/backups"

# The remote comes from PARCEL_BACKUP_REMOTE in .env; it names no secret (the credentials live in
# rclone's own config, never in this repo, the container or .env). The default is our own bucket.
REMOTE="${PARCEL_BACKUP_REMOTE:-}"
if [ -z "$REMOTE" ] && [ -f "$DIR/.env" ]; then
	REMOTE="$(sed -n 's/^PARCEL_BACKUP_REMOTE=//p' "$DIR/.env" | tail -n 1)"
fi
REMOTE="${REMOTE:-r2parcel:parcel-backups}"
REMOTE="${REMOTE%/}"

cd "$DIR"

fail() {
	echo "backup: $*" >&2
	exit 1
}

command -v rclone >/dev/null || fail "rclone is not installed on this host; the nightly job needs it (docs/BACKUP.md)"
command -v sha256sum >/dev/null || command -v shasum >/dev/null || fail "neither sha256sum nor shasum is installed on this host"

remote_name="${REMOTE%%:*}"
if ! rclone listremotes 2>/dev/null | grep -qx "${remote_name}:"; then
	fail "rclone remote ${remote_name}: is not configured; see docs/BACKUP.md"
fi

remote_path() { # <name> -> remote/name (no double slash when the remote has no path)
	case "$REMOTE" in
	*:) printf '%s%s' "$REMOTE" "$1" ;;
	*) printf '%s/%s' "$REMOTE" "$1" ;;
	esac
}

sha256() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | awk '{print $1}'
	else
		shasum -a 256 "$1" | awk '{print $1}'
	fi
}

# 1. The data volume must be there before anything else.
[ -s "$DATA/parcel.db" ] || fail "no database at $DATA/parcel.db; refusing to back up a missing data directory"
[ -d "$DATA/files" ] || fail "no files directory at $DATA/files; refusing to back up a missing data directory"
mkdir -p "$LOCAL_DIR"

# 2. A fresh snapshot through the running container. Delete last night's staging file first: a
#    snapshot command that exits 0 without writing must not leave yesterday's database under
#    today's name.
snap="$LOCAL_DIR/nightly.db"
snap_log="$(mktemp)"
trap 'rm -f "$snap_log"' EXIT
rm -f "$snap"
if ! timeout 120 docker compose exec -T "$SERVICE" /parcel snapshot -out backups/nightly.db >"$snap_log" 2>&1; then
	cat "$snap_log" >&2
	fail "the snapshot command failed; nothing was uploaded"
fi
[ -s "$snap" ] || fail "the snapshot command reported success but backups/nightly.db is empty or missing"

# Integrity check and counts through the app's own verify subcommand.
if ! counts="$(timeout 120 docker compose exec -T "$SERVICE" /parcel verify /data/backups/nightly.db 2>&1)"; then
	printf '%s\n' "$counts" >&2
	fail "the snapshot failed its integrity check; nothing was uploaded"
fi
records="$(printf '%s\n' "$counts" | sed -n 's/^ok: \([0-9][0-9]*\) file(s),.*/\1/p')"
if [ -z "$records" ]; then
	printf '%s\n' "$counts" >&2
	fail "could not read the file count from verify"
fi

# 3. The dated snapshot on the box, then local retention (before anything remote).
stamp="$(date -u +%Y-%m-%d)"
name="parcel-$stamp.db"
file="$LOCAL_DIR/$name"
mv "$snap" "$file"
local_sum="$(sha256 "$file")"
local_removed=0
local_listing="$(ls -1 "$LOCAL_DIR" | grep -E '^parcel-[0-9]{4}-[0-9]{2}-[0-9]{2}\.db$' | LC_ALL=C sort || true)"
local_total=0
if [ -n "$local_listing" ]; then
	local_total="$(printf '%s\n' "$local_listing" | wc -l | tr -d ' ')"
fi
excess=$((local_total - KEEP))
if [ "$excess" -gt 0 ]; then
	while IFS= read -r old; do
		[ -n "$old" ] || continue
		rm -f "$LOCAL_DIR/$old" || fail "could not delete old local snapshot $old"
		local_removed=$((local_removed + 1))
	done <<<"$(sed -n "1,${excess}p" <<<"$local_listing")"
fi

# The live files: top-level regular files in data/files. The staging directory .incoming is not
# part of the library.
live_listing="$(find "$DATA/files" -maxdepth 1 -type f -exec basename {} \; 2>/dev/null | LC_ALL=C sort || true)"
live_count=0
if [ -n "$live_listing" ]; then
	live_count="$(printf '%s\n' "$live_listing" | wc -l | tr -d ' ')"
fi

# A database that names files but a files directory with none is a broken volume, not an empty
# library. Refuse before anything remote is touched, especially the mirror prune in step 7.
if [ "$records" -gt 0 ] && [ "$live_count" -eq 0 ]; then
	fail "the database lists $records file(s) but $DATA/files is empty; refusing to back up a broken data directory"
fi

# 4. Files first, so the snapshot never lands before the bytes it names are off-box. Copy, never
# sync: this script removes remote files only in the explicit mirror step after the snapshot verified.
if ! timeout 21600 rclone copy --exclude '.incoming/**' "$DATA/files" "$(remote_path files)"; then
	fail "file upload to $(remote_path files) failed"
fi
if ! remote_files="$(timeout 120 rclone lsf --files-only "$(remote_path files)" | LC_ALL=C sort)"; then
	fail "could not list $(remote_path files) to verify the files"
fi
if [ "$live_count" -gt 0 ]; then
	missing="$(LC_ALL=C comm -23 <(printf '%s\n' "$live_listing") <(printf '%s\n' "$remote_files") || true)"
	if [ -n "$missing" ]; then
		fail "file verification failed, not in $(remote_path files): $(printf '%s' "$missing" | tr '\n' ' ')"
	fi
fi

# 5. The database snapshot, then read it back and compare SHA-256.
if ! timeout 300 rclone copyto "$file" "$(remote_path "db/$name")"; then
	fail "snapshot upload to $(remote_path "db/$name") failed"
fi
stage="$(mktemp -d)"
trap 'rm -rf "$stage" "$snap_log"' EXIT
if ! timeout 180 rclone copyto "$(remote_path "db/$name")" "$stage/readback.db"; then
	fail "read-back of $(remote_path "db/$name") failed; the upload was not verified"
fi
remote_sum="$(sha256 "$stage/readback.db")"
if [ "$local_sum" != "$remote_sum" ]; then
	fail "read-back of $(remote_path "db/$name") does not match (sha256 $remote_sum, want $local_sum)"
fi

# 6. Remote snapshot retention: keep the newest $KEEP dated snapshots after tonight's verified.
remote_removed=0
if ! raw_db="$(timeout 60 rclone lsf "$(remote_path db)")"; then
	fail "could not list $(remote_path db), so retention did not run"
fi
remote_db="$(printf '%s\n' "$raw_db" | grep -E '^parcel-[0-9]{4}-[0-9]{2}-[0-9]{2}\.db$' | LC_ALL=C sort || true)"
db_total=0
if [ -n "$remote_db" ]; then
	db_total="$(printf '%s\n' "$remote_db" | wc -l | tr -d ' ')"
fi
excess=$((db_total - KEEP))
if [ "$excess" -gt 0 ]; then
	while IFS= read -r old; do
		[ -n "$old" ] || continue
		timeout 60 rclone deletefile "$(remote_path "db/$old")" || fail "could not delete old snapshot $(remote_path "db/$old")"
		remote_removed=$((remote_removed + 1))
	done <<<"$(sed -n "1,${excess}p" <<<"$remote_db")"
fi

# 7. Mirror the live library: a remote file no longer live locally is a delete or expiry the nightly
#    run should carry off-box too. remote_files was listed after this run's uploads, so a new upload
#    is in both lists; a name only on the remote is no longer live.
files_removed=0
if [ -n "$remote_files" ]; then
	gone="$(LC_ALL=C comm -13 <(printf '%s\n' "$live_listing") <(printf '%s\n' "$remote_files") || true)"
	if [ -n "$gone" ]; then
		while IFS= read -r old; do
			[ -n "$old" ] || continue
			timeout 60 rclone deletefile "$(remote_path "files/$old")" || fail "could not remove deleted file $(remote_path "files/$old") from the backup"
			files_removed=$((files_removed + 1))
		done <<<"$gone"
	fi
fi

# 8. The heartbeat: a timestamp on success only, written atomically for doctor.
printf '%s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" >"$LOCAL_DIR/heartbeat.tmp"
mv "$LOCAL_DIR/heartbeat.tmp" "$LOCAL_DIR/heartbeat"

echo "backup ok: $name ($(du -h "$file" | cut -f1)), $records file record(s), $live_count live file(s), $remote_removed old snapshot(s) removed, $files_removed deleted file(s) removed from the backup, $local_removed old local snapshot(s) removed, remote $REMOTE"
