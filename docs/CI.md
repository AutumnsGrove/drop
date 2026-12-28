# CI

`ci.yml` on pushes to `main` and pull requests: `go`, `web`, `e2e`, `guard`. `docker-publish.yml` on
`main` builds both architectures, scans with Trivy and only then moves `:latest`. `pi-review.yml`
reviews pull requests and needs its API key secret.

- `go`: formatters, vet, golangci-lint, staticcheck, tests, `make coverage` (the floors in
  `scripts/coverage.sh`), vulnerability scan, and a `CGO_ENABLED=0` arm64 cross-compile.
- `web`: `make web-check` (install, svelte-check, lint, format, Vitest).
- `e2e`: installs Chromium and WebKit, then `make e2e` against the real binary on a scratch data
  directory.
- `guard`: gitleaks, `scripts/guard.sh` and the update watcher tests.

Public repo, public logs: synthetic data only. Actions are pinned by commit SHA.

Not there yet, against the house sheet: `drift`, `codeql`, `deps`.
