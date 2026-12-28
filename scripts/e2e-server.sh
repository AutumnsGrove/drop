#!/usr/bin/env bash
# The end-to-end server: the real binary, a scratch data directory and a scratch signal directory, so a
# developer's copy and its files are never touched. Fresh on every run (web/playwright.config.ts).
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
data="${PARCEL_E2E_DATA:-/tmp/parcel-e2e-data}"
signal="${PARCEL_E2E_SIGNAL:-/tmp/parcel-e2e-signal}"
port="${PARCEL_E2E_PORT:-18904}"
worker_port="${PARCEL_E2E_WORKER_PORT:-18787}"
worker_state="${PARCEL_E2E_WORKER_STATE:-/tmp/parcel-e2e-worker}"

rm -rf "$data" "$signal" "$worker_state"
mkdir -p "$signal"
date -u +%Y-%m-%dT%H:%M:%SZ > "$signal/heartbeat"
printf '{"status":"ok","detail":"nothing to do"}\n' > "$signal/result"
printf '{"update_available":false,"latest":"sha256:0"}\n' > "$signal/available.json"

cd "$root"
go build -o /tmp/parcel-e2e ./cmd/parcel

# The real share Worker, locally in workerd, with a dev secret and scratch R2 state. The suite
# drives it through the server exactly as it would in production.
[ -d "$root/worker/node_modules" ] || { echo "e2e: run 'pnpm --dir worker install' first" >&2; exit 1; }
(
	cd "$root/worker"
	WRANGLER_SEND_METRICS=false CI=true exec pnpm exec wrangler dev --local --ip 127.0.0.1 --port "$worker_port" \
		--persist-to "$worker_state" --var SHARED_SECRET:dev-secret >/tmp/parcel-e2e-worker.log 2>&1
) &
worker_pid=$!
server_pid=""
cleanup() {
	[ -n "$server_pid" ] && kill "$server_pid" 2>/dev/null
	kill "$worker_pid" 2>/dev/null
	wait 2>/dev/null
}
trap cleanup EXIT INT TERM

code=""
for _ in $(seq 1 180); do
	code="$(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:$worker_port/d/abcdefghijklmnopqrstuvwxyz" || true)"
	[ "$code" = "404" ] && break
	sleep 0.5
done
if [ "$code" != "404" ]; then
	cat /tmp/parcel-e2e-worker.log >&2
	echo "e2e: the share Worker did not start" >&2
	exit 1
fi

env PARCEL_ADDR="127.0.0.1:$port" PARCEL_DATA_DIR="$data" PARCEL_UPDATE_DIR="$signal" \
	PARCEL_WORKER_URL="http://127.0.0.1:$worker_port" PARCEL_WORKER_SECRET=dev-secret \
	/tmp/parcel-e2e serve &
server_pid=$!
wait "$server_pid"
