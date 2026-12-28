#!/usr/bin/env bash
# Coverage floors for the two packages that decide safety: the library (caps, paths, expiry) and the
# server (guards, headers, limits). Other packages report without a floor until they decide safety too.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

check() {
	local pkg="$1" floor="$2" out pct
	out="$(go test -count=1 -cover "./$pkg")"
	pct="$(printf '%s\n' "$out" | sed -n 's/.*coverage: \([0-9.]*\)%.*/\1/p' | head -1)"
	awk -v p="${pct:-0}" -v f="$floor" -v k="$pkg" 'BEGIN {
		if (p + 0 < f + 0) { printf "coverage: %s is %.1f%%, under the %.1f%% floor\n", k, p, f; exit 1 }
		printf "coverage: %s %.1f%% (floor %.1f%%)\n", k, p, f
	}'
}

check internal/library 75
check internal/server 80
