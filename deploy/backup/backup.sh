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
#      Its own file ids (`/parcel verify -ids`) are the exact set for the night: each is hard-linked
#      into a staging directory beside the files (a file deleted or swept during the run keeps its
#      bytes through the link), retrying the snapshot once if one vanished before it could be linked.
#      The snapshot never names a file that is not off-box.
#   3. Copy the nightly snapshot to data/backups/parcel-<date>.db and prune the local dated snapshots
#      to $KEEP (before anything remote, so an unreachable bucket cannot let them pile up).
#   4. Files first: `rclone copy` the staged ids to <remote>/files/ (files never change once
#      published, so an id uploads once), then every snapshot id must appear in the remote listing.
#   5. The database snapshot to <remote>/db/parcel-<date>.db, then read it back and compare SHA-256:
#      an upload that reported success is not a backup until the object is the same bytes.
#   6. Remote snapshot retention: keep the newest $KEEP, only after tonight's snapshot verified.
#   7. Mirror the snapshot's file set: remote files not named by tonight's snapshot are removed, so
#      deleted or expired files leave the bucket and the newest snapshot is always restorable. A
#      file uploaded after the snapshot waits for tomorrow's snapshot; `rclone sync` is never used.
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

snap="$LOCAL_DIR/nightly.db"
snap_log="$(mktemp)"
stage=""
readback=""
cleanup() {
	[ -n "$stage" ] && rm -rf "$stage"
	[ -n "$readback" ] && rm -rf "$readback"
	rm -f "$snap_log"
}
trap cleanup EXIT

# 2. A fresh snapshot through the running container, checked by the app's own verify subcommand,
#    then its file ids hard-linked into a staging directory. Delete last night's staging file first:
#    a snapshot command that exits 0 without writing must not leave yesterday's database under
#    today's name.
#
#    If a file vanished between the snapshot and the linking (the app's expiry sweep runs every
#    minute), take a fresh snapshot so the night's set and the bytes always match.
attempt=0
while :; do
	attempt=$((attempt + 1))
	[ -n "$stage" ] && rm -rf "$stage"
	stage=""
	rm -f "$snap"
	if ! timeout 120 docker compose exec -T "$SERVICE" /parcel snapshot -out backups/nightly.db >"$snap_log" 2>&1; then
		cat "$snap_log" >&2
		fail "the snapshot command failed; nothing was uploaded"
	fi
	[ -s "$snap" ] || fail "the snapshot command reported success but backups/nightly.db is empty or missing"
	if ! counts="$(timeout 120 docker compose exec -T "$SERVICE" /parcel verify /data/backups/nightly.db 2>&1)"; then
		printf '%s\n' "$counts" >&2
		fail "the snapshot failed its integrity check; nothing was uploaded"
	fi
	records="$(printf '%s\n' "$counts" | sed -n 's/^ok: \([0-9][0-9]*\) file(s),.*/\1/p')"
	if [ -z "$records" ]; then
		printf '%s\n' "$counts" >&2
		fail "could not read the file count from verify"
	fi
	if ! id_list="$(timeout 120 docker compose exec -T "$SERVICE" /parcel verify -ids /data/backups/nightly.db 2>&1)"; then
		printf '%s\n' "$id_list" >&2
		fail "could not list the snapshot's files"
	fi
	snap_ids="$(printf '%s\n' "$id_list" | grep -v '^$' | LC_ALL=C sort || true)"
	snap_count=0
	if [ -n "$snap_ids" ]; then
		snap_count="$(printf '%s\n' "$snap_ids" | wc -l | tr -d ' ')"
	fi
	if [ "$snap_count" -ne "$records" ]; then
		fail "verify listed $snap_count file id(s) for $records record(s); refusing to back up an inconsistent snapshot"
	fi
	stage="$(mktemp -d "$LOCAL_DIR/.stage.XXXXXX")"
	missing=0
	if [ "$snap_count" -gt 0 ]; then
		while IFS= read -r fid; do
			[ -n "$fid" ] || continue
			ln "$DATA/files/$fid" "$stage/$fid" 2>/dev/null || missing=$((missing + 1))
		done <<<"$snap_ids"
	fi
	if [ "$missing" -eq 0 ]; then
		break
	fi
	if [ "$attempt" -ge 3 ]; then
		fail "the snapshot names $missing file(s) not in $DATA/files; refusing to back up an inconsistent data directory"
	fi
done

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

# 4. Files first, so the snapshot never lands before the bytes it names are off-box. The staging
#    directory holds exactly the snapshot's ids; copy, never sync.
if ! timeout 21600 rclone copy "$stage" "$(remote_path files)"; then
	fail "file upload to $(remote_path files) failed"
fi
if ! remote_files="$(timeout 120 rclone lsf --files-only "$(remote_path files)" | LC_ALL=C sort)"; then
	fail "could not list $(remote_path files) to verify the files"
fi
if [ "$snap_count" -gt 0 ]; then
	missing="$(LC_ALL=C comm -23 <(printf '%s\n' "$snap_ids") <(printf '%s\n' "$remote_files") || true)"
	if [ -n "$missing" ]; then
		fail "file verification failed, not in $(remote_path files): $(printf '%s' "$missing" | tr '\n' ' ')"
	fi
fi

# 5. The database snapshot, then read it back and compare SHA-256.
if ! timeout 300 rclone copyto "$file" "$(remote_path "db/$name")"; then
	fail "snapshot upload to $(remote_path "db/$name") failed"
fi
readback="$(mktemp -d)"
if ! timeout 300 rclone copyto "$(remote_path "db/$name")" "$readback/readback.db"; then
	fail "read-back of $(remote_path "db/$name") failed; the upload was not verified"
fi
remote_sum="$(sha256 "$readback/readback.db")"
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

# 7. Mirror the snapshot's file set: a remote file not named by tonight's snapshot (deleted or
#    expired before it) is removed, so the bucket holds exactly what the newest snapshot can restore.
#    remote_files was listed after this run's uploads.
files_removed=0
if [ -n "$remote_files" ]; then
	gone="$(LC_ALL=C comm -13 <(printf '%s\n' "$snap_ids") <(printf '%s\n' "$remote_files") || true)"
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

echo "backup ok: $name ($(du -h "$file" | cut -f1)), $records file record(s), $snap_count file(s) in the snapshot, $remote_removed old snapshot(s) removed, $files_removed deleted file(s) removed from the backup, $local_removed old local snapshot(s) removed, remote $REMOTE"
