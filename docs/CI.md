# CI

`ci.yml` on pushes to `main` and pull requests: `go`, `web`, `worker`, `e2e`, `guard`. `docker-publish.yml` on
`main` builds both architectures, scans with Trivy and only then moves `:latest`. `pi-review.yml`
reviews pull requests and needs its API key secret.

- `go`: formatters, vet, golangci-lint, staticcheck, tests, `make coverage` (the floors in
  `scripts/coverage.sh`), vulnerability scan, and a `CGO_ENABLED=0` arm64 cross-compile.
- `web`: `make web-check` (install, svelte-check, lint, format, Vitest).
- `worker`: installs the Worker's dependencies, type-checks with `tsc --noEmit` and runs its vitest
  suite in workerd (`worker/`).
- `e2e`: installs Chromium and WebKit and the Worker's dependencies, then `make e2e` against the real
  binary on a scratch data directory, with the real Worker running locally beside it.
- `guard`: gitleaks, `scripts/guard.sh`, the update watcher tests and the backup script tests.

Public repo, public logs: synthetic data only. Actions are pinned by commit SHA.

Not there yet, against the house sheet: `drift`, `codeql`, `deps`.
