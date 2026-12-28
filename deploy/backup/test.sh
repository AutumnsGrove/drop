#!/usr/bin/env bash
# Tests for deploy/backup/backup.sh. They run the real script against a fake docker, rclone and
# timeout first on PATH, with real sha256 and comm, so every success and failure path is exercised
# without a box, a bucket or a live container.
#
#   bash deploy/backup/test.sh
set -uo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SCRIPT="$HERE/backup.sh"
PATH_ORIG="$PATH"
STAMP="$(date -u +%F)"

PASS=0
FAIL=0
ok() { PASS=$((PASS + 1)); echo "  ok   $1"; }
bad() { FAIL=$((FAIL + 1)); echo "  FAIL $1 ${2:-}"; }
check() { # <description> <command...>
	local desc="$1"
	shift
	if "$@"; then ok "$desc"; else bad "$desc"; fi
}
contains() { grep -q -- "$2" "$1" 2>/dev/null; }
not_contains() { ! grep -q -- "$2" "$1" 2>/dev/null; }

setup() {
	SB="$(mktemp -d)"
	INST="$SB/install"
	DATA="$INST/data"
	REMOTE_ROOT="$SB/remote"
	mkdir -p "$INST/deploy/backup" "$DATA/files/.incoming" "$DATA/backups" "$REMOTE_ROOT" "$SB/bin"
	printf 'SQLITE-PLACEHOLDER' >"$DATA/parcel.db"
	printf 'SYNTHETIC-FILE-ONE' >"$DATA/files/aaaa"
	printf 'SYNTHETIC-FILE-TWO' >"$DATA/files/bbbb"
	printf 'half written' >"$DATA/files/.incoming/upload-1.part"
	cp "$SCRIPT" "$INST/deploy/backup/backup.sh"
	chmod +x "$INST/deploy/backup/backup.sh"
	: >"$SB/calls.log"
	: >"$SB/out.log"
	export SB INST DATA REMOTE_ROOT
	export PARCEL_DIR="$INST" PARCEL_DATA_DIR="$DATA"
	export PARCEL_BACKUP_REMOTE="r2test:parcel-backups"
	unset PARCEL_BACKUP_KEEP PARCEL_SERVICE
	unset FAKE_SNAPSHOT_FAIL FAKE_SNAPSHOT_EMPTY FAKE_VERIFY_FAIL FAKE_VERIFY_OUTPUT FAKE_VERIFY_IDS
	unset FAKE_RCLONE_FAIL_UPLOAD FAKE_RCLONE_FAIL_FILECOPY FAKE_RCLONE_FAIL_LSF
	unset FAKE_RCLONE_FAIL_DBLSF FAKE_RCLONE_CORRUPT_READBACK FAKE_RCLONE_NO_REMOTE
	unset FAKE_RCLONE_SKIP_FILE FAKE_RCLONE_FAIL_DELETE FAKE_REMOTES FAKE_RCLONE_DELETE_DURING_COPY

	cat >"$SB/bin/timeout" <<'T'
#!/usr/bin/env bash
shift
exec "$@"
T
	cat >"$SB/bin/docker" <<'T'
#!/usr/bin/env bash
echo "docker $*" >>"$SB/calls.log"
case "$*" in
*" /parcel snapshot -out backups/nightly.db"*)
	[ "${FAKE_SNAPSHOT_FAIL:-0}" = 1 ] && { echo "database is locked" >&2; exit 1; }
	[ "${FAKE_SNAPSHOT_EMPTY:-0}" = 1 ] && exit 0
	printf 'SQLITE-SNAPSHOT-BYTES' >"$PARCEL_DATA_DIR/backups/nightly.db"
	exit 0 ;;
*" /parcel verify -ids /data/backups/nightly.db"*)
	[ "${FAKE_VERIFY_FAIL:-0}" = 1 ] && { echo 'FAIL integrity check: corrupt' >&2; exit 1; }
	[ -s "$PARCEL_DATA_DIR/backups/nightly.db" ] || { echo "missing snapshot" >&2; exit 1; }
	if [ "${FAKE_VERIFY_IDS+set}" = set ]; then printf '%s\n' "$FAKE_VERIFY_IDS"; else printf 'aaaa\nbbbb\n'; fi
	exit 0 ;;
*" /parcel verify /data/backups/nightly.db"*)
	[ "${FAKE_VERIFY_FAIL:-0}" = 1 ] && { echo 'FAIL integrity check: corrupt' >&2; exit 1; }
	[ -s "$PARCEL_DATA_DIR/backups/nightly.db" ] || { echo "missing snapshot" >&2; exit 1; }
	printf '%s\n' "${FAKE_VERIFY_OUTPUT:-ok: 2 file(s), 1 share(s)}"
	exit 0 ;;
esac
echo "docker: unexpected call: $*" >&2
exit 2
T
	cat >"$SB/bin/rclone" <<'T'
#!/usr/bin/env bash
echo "rclone $*" >>"$SB/calls.log"
local_path() { printf '%s/%s' "$REMOTE_ROOT" "${1#*:}"; }
case "$1" in
listremotes)
	[ "${FAKE_RCLONE_NO_REMOTE:-0}" = 1 ] && exit 0
	if [ -n "${FAKE_REMOTES:-}" ]; then printf '%s\n' $FAKE_REMOTES; else printf 'r2test:\n'; fi
	exit 0 ;;
copy)
	# rclone copy --exclude '.incoming/**' SRC DST
	args=("$@")
	src="${args[${#args[@]}-2]}"
	dst="${args[${#args[@]}-1]}"
	case "$src" in *:*) echo "rclone copy must only push a local folder" >&2; exit 2 ;; esac
	[ "${FAKE_RCLONE_FAIL_FILECOPY:-0}" = 1 ] && { echo "network is unreachable" >&2; exit 1; }
	[ -n "${FAKE_RCLONE_DELETE_DURING_COPY:-}" ] && rm -f "$PARCEL_DATA_DIR/files/$FAKE_RCLONE_DELETE_DURING_COPY"
	p="$(local_path "$dst")"
	mkdir -p "$p"
	for f in "$src"/*; do
		[ -f "$f" ] || continue
		b="$(basename "$f")"
		[ "${FAKE_RCLONE_SKIP_FILE:-}" = "$b" ] && continue
		cp "$f" "$p/$b"
	done
	exit 0 ;;
copyto)
	src="$2"; dst="$3"
	case "$src" in
	*:*)
		p="$(local_path "$src")"
		[ "${FAKE_RCLONE_CORRUPT_READBACK:-0}" = 1 ] && { printf 'corrupted' >"$dst"; exit 0; }
		[ -f "$p" ] || { echo "object not found: $src" >&2; exit 3; }
		cp "$p" "$dst" ;;
	*)
		[ "${FAKE_RCLONE_FAIL_UPLOAD:-0}" = 1 ] && { echo "network is unreachable" >&2; exit 1; }
		p="$(local_path "$dst")"
		mkdir -p "$(dirname "$p")"
		cp "$src" "$p" ;;
	esac
	exit 0 ;;
lsf)
	# rclone lsf [-R] [--files-only] REMOTE
	path="${@: -1}"
	case "$path" in
	*/db)
		[ "${FAKE_RCLONE_FAIL_DBLSF:-0}" = 1 ] && { echo "error listing" >&2; exit 1; } ;;
	*)
		[ "${FAKE_RCLONE_FAIL_LSF:-0}" = 1 ] && { echo "error listing" >&2; exit 1; } ;;
	esac
	ls -1p "$(local_path "$path")" 2>/dev/null | grep -v '/$' | sort || true
	exit 0 ;;
deletefile)
	[ "${FAKE_RCLONE_FAIL_DELETE:-0}" = 1 ] && { echo "delete failed" >&2; exit 1; }
	rm -f "$(local_path "$2")" ;;
sync)
	echo "rclone sync must never be called" >&2
	exit 9 ;;
esac
T
	chmod +x "$SB/bin/"*
	export PATH="$SB/bin:$PATH_ORIG"
}

teardown() {
	export PATH="$PATH_ORIG"
	rm -rf "$SB"
}

run_backup() {
	( cd "$INST" && "$INST/deploy/backup/backup.sh" "$@" ) >"$SB/out.log" 2>&1
	RC=$?
}

remote_file() { printf '%s/%s' "$REMOTE_ROOT" "$1"; }
line() { grep -n -- "$1" "$SB/calls.log" | head -1 | cut -d: -f1; }
last_line() { grep -n -- "$1" "$SB/calls.log" | tail -1 | cut -d: -f1; }

# ---------------------------------------------------------------------------
echo "the script itself"
check "bash -n" bash -n "$SCRIPT"
check "set -euo pipefail" grep -q '^set -euo pipefail' "$SCRIPT"

# ---- a normal night
setup
run_backup
out="$(cat "$SB/out.log")"
check "success: exit 0" test "$RC" -eq 0
check "success: one summary line" test "$(printf '%s\n' "$out" | grep -c 'backup ok')" -eq 1
check "success: the summary names the counts" bash -c 'grep -q "2 file record(s), 2 file(s) in the snapshot" <<<"$1"' _ "$out"
check "success: the snapshot uses -out backups/nightly.db" grep -q 'parcel snapshot -out backups/nightly.db' "$SB/calls.log"
check "success: verify runs after the snapshot" bash -c '[ "$1" -lt "$2" ]' _ "$(line 'parcel snapshot')" "$(line 'parcel verify')"
check "success: files upload before the snapshot upload" bash -c '[ "$1" -lt "$2" ]' _ "$(line 'rclone copy')" "$(line 'rclone copyto')"
check "success: the file copy uploads from the staged snapshot ids" grep -q "rclone copy .*\.stage\." "$SB/calls.log"
check "success: the staged .incoming part was never copied" test ! -e "$(remote_file 'parcel-backups/files/upload-1.part')"
check "success: the snapshot ids were listed before the copy" bash -c '[ "$1" -lt "$2" ]' _ "$(line 'verify -ids')" "$(line 'rclone copy')"
check "success: live files arrived" bash -c "test -f '$(remote_file parcel-backups/files/aaaa)' && test -f '$(remote_file parcel-backups/files/bbbb)'"
check "success: the snapshot landed under today's date" test -f "$(remote_file "parcel-backups/db/parcel-$STAMP.db")"
check "success: the snapshot was read back" grep -q "copyto r2test:parcel-backups/db/parcel-$STAMP.db" "$SB/calls.log"
check "success: a local dated snapshot exists" test -f "$DATA/backups/parcel-$STAMP.db"
check "success: the heartbeat was written" bash -c "grep -qE '^[0-9]{4}-[0-9]{2}-[0-9]{2}T' '$DATA/backups/heartbeat'"
check "success: rclone sync was never called" not_contains "$SB/calls.log" "rclone sync"
teardown

# ---- local and remote retention
setup
export PARCEL_BACKUP_KEEP=3
for d in 01 02 03 04 05; do
	printf 'old' >"$DATA/backups/parcel-2026-01-$d.db"
	mkdir -p "$REMOTE_ROOT/parcel-backups/db"
	printf 'old' >"$REMOTE_ROOT/parcel-backups/db/parcel-2026-01-$d.db"
done
run_backup
check "retention: exit 0" test "$RC" -eq 0
check "retention: local keeps 3 dated snapshots" test "$(ls "$DATA/backups" | grep -cE '^parcel-[0-9-]+\.db$')" -eq 3
check "retention: the oldest local snapshot is gone" test ! -e "$DATA/backups/parcel-2026-01-01.db"
check "retention: today's local snapshot is kept" test -f "$DATA/backups/parcel-$STAMP.db"
check "retention: remote keeps 3 dated snapshots" test "$(ls "$REMOTE_ROOT/parcel-backups/db" | wc -l | tr -d ' ')" -eq 3
check "retention: the oldest remote snapshot is gone" test ! -e "$REMOTE_ROOT/parcel-backups/db/parcel-2026-01-01.db"
check "retention: three old remote snapshots removed" grep -q '3 old snapshot(s) removed' "$SB/out.log"
check "retention: local removals reported" grep -q '3 old local snapshot(s) removed' "$SB/out.log"
teardown

# ---- fewer than KEEP deletes nothing
setup
export PARCEL_BACKUP_KEEP=30
for d in 01 02; do
	printf 'old' >"$DATA/backups/parcel-2026-01-$d.db"
	mkdir -p "$REMOTE_ROOT/parcel-backups/db"
	printf 'old' >"$REMOTE_ROOT/parcel-backups/db/parcel-2026-01-$d.db"
done
run_backup
check "small history: exit 0" test "$RC" -eq 0
check "small history: nothing deleted" not_contains "$SB/calls.log" "deletefile"
check "small history: no removals in summary" grep -q '0 old snapshot(s) removed' "$SB/out.log"
teardown

# ---- mirror: a file deleted locally leaves the backup, new files stay
setup
mkdir -p "$REMOTE_ROOT/parcel-backups/files"
printf 'gone from the library' >"$REMOTE_ROOT/parcel-backups/files/gone-id"
printf 'still live' >"$REMOTE_ROOT/parcel-backups/files/aaaa"
run_backup
check "mirror: exit 0" test "$RC" -eq 0
check "mirror: the deleted file was removed from R2" test ! -e "$REMOTE_ROOT/parcel-backups/files/gone-id"
check "mirror: the live file remains" test -f "$REMOTE_ROOT/parcel-backups/files/aaaa"
check "mirror: the new live file arrived" test -f "$REMOTE_ROOT/parcel-backups/files/bbbb"
check "mirror: the removal is reported" grep -q '1 deleted file(s) removed from the backup' "$SB/out.log"
teardown

# ---- an empty library with no records is a legitimate mirror to empty
setup
rm -f "$DATA/files/aaaa" "$DATA/files/bbbb"
export FAKE_VERIFY_OUTPUT='ok: 0 file(s), 0 share(s)'
export FAKE_VERIFY_IDS=""
mkdir -p "$REMOTE_ROOT/parcel-backups/files"
printf 'gone' >"$REMOTE_ROOT/parcel-backups/files/old-id"
run_backup
check "empty library: exit 0" test "$RC" -eq 0
check "empty library: the remote file was removed" test ! -e "$REMOTE_ROOT/parcel-backups/files/old-id"
teardown

# ---- remote comes from .env, default when absent
setup
unset PARCEL_BACKUP_REMOTE
printf 'PARCEL_BACKUP_REMOTE=r2env:mybucket\n' >"$INST/.env"
export FAKE_REMOTES="r2env:"
run_backup
check "env remote: exit 0" test "$RC" -eq 0
check "env remote: objects land under the .env remote" test -f "$(remote_file "mybucket/db/parcel-$STAMP.db")"
teardown

setup
unset PARCEL_BACKUP_REMOTE
export FAKE_REMOTES="r2parcel:"
run_backup
check "default remote: uses r2parcel:parcel-backups" test -f "$(remote_file "parcel-backups/db/parcel-$STAMP.db")"
check "default remote: summary names it" grep -q 'remote r2parcel:parcel-backups' "$SB/out.log"
teardown

# ---- failures are loud, leave no heartbeat, and upload nothing they should not
setup
rm -f "$DATA/parcel.db"
run_backup
check "no database: fails" test "$RC" -ne 0
check "no database: a clear message" grep -q 'refusing to back up a missing data directory' "$SB/out.log"
check "no database: nothing ran" bash -c "! grep -qE 'docker|copy' '$SB/calls.log'"
teardown

setup
rm -rf "$DATA/files"
run_backup
check "no files dir: fails" test "$RC" -ne 0
check "no files dir: nothing ran" bash -c "! grep -qE 'docker|copy' '$SB/calls.log'"
teardown

setup
export FAKE_RCLONE_NO_REMOTE=1
run_backup
check "no remote configured: fails" test "$RC" -ne 0
check "no remote configured: names rclone config" grep -q 'rclone remote r2test: is not configured' "$SB/out.log"
check "no remote configured: nothing ran" bash -c "! grep -qE 'docker|copy' '$SB/calls.log'"
teardown

setup
export FAKE_SNAPSHOT_FAIL=1
run_backup
check "snapshot fails: fails" test "$RC" -ne 0
check "snapshot fails: no upload" not_contains "$SB/calls.log" 'rclone copy'
check "snapshot fails: no heartbeat" test ! -e "$DATA/backups/heartbeat"
teardown

setup
export FAKE_SNAPSHOT_EMPTY=1
run_backup
check "snapshot empty: fails" test "$RC" -ne 0
check "snapshot empty: says so" grep -q 'empty or missing' "$SB/out.log"
check "snapshot empty: no upload" not_contains "$SB/calls.log" 'rclone copy'
teardown

setup
export FAKE_VERIFY_FAIL=1
run_backup
check "verify fails: fails" test "$RC" -ne 0
check "verify fails: says integrity" grep -q 'failed its integrity check' "$SB/out.log"
check "verify fails: no upload" not_contains "$SB/calls.log" 'rclone copy'
teardown

setup
export FAKE_VERIFY_OUTPUT='ok: 2 file(s), 0 share(s)'
rm -f "$DATA/files/aaaa" "$DATA/files/bbbb"
run_backup
check "db names files but files empty: fails" test "$RC" -ne 0
check "db names files but files empty: says inconsistent" grep -q 'refusing to back up an inconsistent data directory' "$SB/out.log"
check "db names files but files empty: retried three snapshots" test "$(grep -c 'verify -ids' "$SB/calls.log")" -eq 3
check "db names files but files empty: nothing uploads" not_contains "$SB/calls.log" 'rclone copy'
teardown

setup
export FAKE_VERIFY_IDS='aaaa'
run_backup
check "verify id count mismatch: fails" test "$RC" -ne 0
check "verify id count mismatch: says inconsistent snapshot" grep -q 'refusing to back up an inconsistent snapshot' "$SB/out.log"
check "verify id count mismatch: nothing uploads" not_contains "$SB/calls.log" 'rclone copy'
teardown

# ---- the snapshot's ids are the mirror, even when a file is deleted mid-run
setup
printf 'new file not in the snapshot' >"$DATA/files/cccc"
export FAKE_RCLONE_DELETE_DURING_COPY=bbbb
run_backup
check "snapshot ids: exit 0" test "$RC" -eq 0
check "snapshot ids: the file deleted mid-copy still reached R2 through its staged link" test -f "$(remote_file 'parcel-backups/files/bbbb')"
check "snapshot ids: it was removed from the live directory" test ! -e "$DATA/files/bbbb"
check "snapshot ids: both snapshot files are off-box" bash -c "test -f '$(remote_file parcel-backups/files/aaaa)' && test -f '$(remote_file parcel-backups/files/bbbb)'"
check "snapshot ids: a post-snapshot upload waits for tomorrow" test ! -e "$(remote_file 'parcel-backups/files/cccc')"
check "snapshot ids: summary counts the snapshot files" grep -q '2 file(s) in the snapshot' "$SB/out.log"
teardown

setup
export FAKE_RCLONE_FAIL_FILECOPY=1
run_backup
check "file upload fails: fails" test "$RC" -ne 0
check "file upload fails: no snapshot upload" not_contains "$SB/calls.log" 'copyto'
check "file upload fails: no heartbeat" test ! -e "$DATA/backups/heartbeat"
teardown

setup
export FAKE_RCLONE_SKIP_FILE=bbbb
run_backup
check "file missing remotely: fails verification" test "$RC" -ne 0
check "file missing remotely: names the file" grep -q 'not in r2test:parcel-backups/files: bbbb' "$SB/out.log"
check "file missing remotely: no snapshot upload" not_contains "$SB/calls.log" 'copyto'
teardown

setup
export FAKE_RCLONE_FAIL_UPLOAD=1
run_backup
check "snapshot upload fails: fails" test "$RC" -ne 0
check "snapshot upload fails: no remote retention" not_contains "$SB/calls.log" 'rclone lsf r2test:parcel-backups/db'
check "snapshot upload fails: no heartbeat" test ! -e "$DATA/backups/heartbeat"
teardown

setup
export FAKE_RCLONE_CORRUPT_READBACK=1
mkdir -p "$REMOTE_ROOT/parcel-backups/db"
printf 'old' >"$REMOTE_ROOT/parcel-backups/db/parcel-2026-01-01.db"
run_backup
check "read-back mismatch: fails" test "$RC" -ne 0
check "read-back mismatch: says it does not match" grep -q 'does not match' "$SB/out.log"
check "read-back mismatch: remote backup untouched" test -f "$REMOTE_ROOT/parcel-backups/db/parcel-2026-01-01.db"
check "read-back mismatch: no heartbeat" test ! -e "$DATA/backups/heartbeat"
teardown

setup
export FAKE_RCLONE_FAIL_DBLSF=1
run_backup
check "remote db listing fails: fails" test "$RC" -ne 0
check "remote db listing fails: says retention did not run" grep -q 'retention did not run' "$SB/out.log"
check "remote db listing fails: no heartbeat" test ! -e "$DATA/backups/heartbeat"
teardown

setup
export FAKE_RCLONE_FAIL_LSF=1
run_backup
check "remote files listing fails: fails" test "$RC" -ne 0
check "remote files listing fails: no heartbeat" test ! -e "$DATA/backups/heartbeat"
teardown

setup
mount_remote="$(remote_file parcel-backups/files/old-id)"
mkdir -p "$(dirname "$mount_remote")"
printf 'old' >"$mount_remote"
export FAKE_RCLONE_FAIL_DELETE=1
run_backup
check "mirror delete fails: fails" test "$RC" -ne 0
check "mirror delete fails: no heartbeat" test ! -e "$DATA/backups/heartbeat"
teardown

echo "$PASS passed, $FAIL failed"
[ "$FAIL" -eq 0 ]
