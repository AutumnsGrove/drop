#!/usr/bin/env bash
# The end-to-end server: the real binary, a scratch data directory and a scratch signal directory, so a
# developer's copy and its files are never touched. Fresh on every run (web/playwright.config.ts).
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
data="${PARCEL_E2E_DATA:-/tmp/parcel-e2e-data}"
signal="${PARCEL_E2E_SIGNAL:-/tmp/parcel-e2e-signal}"
port="${PARCEL_E2E_PORT:-18904}"

rm -rf "$data" "$signal"
mkdir -p "$signal"
date -u +%Y-%m-%dT%H:%M:%SZ > "$signal/heartbeat"
printf '{"status":"ok","detail":"nothing to do"}\n' > "$signal/result"
printf '{"update_available":false,"latest":"sha256:0"}\n' > "$signal/available.json"

cd "$root"
go build -o /tmp/parcel-e2e ./cmd/parcel
exec env PARCEL_ADDR="127.0.0.1:$port" PARCEL_DATA_DIR="$data" PARCEL_UPDATE_DIR="$signal" /tmp/parcel-e2e serve
