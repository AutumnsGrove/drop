# Testing

Test first, three routes (happy, bad, sad). No sleeping, no network beyond `httptest`.

| Layer | Where |
|---|---|
| Server, settings, database, library, share client, update signals | beside the code |
| Share Worker (signing, records, password, link pages, expiry sweep) | `worker/test`, vitest in workerd |
| Update watcher | `deploy/watcher/test.sh`, with fake `docker` and `curl` |
| Nightly backup | `deploy/backup/test.sh`, with fake `docker` and `rclone` (78 checks) |
| Frontend logic | Vitest (`web/src/lib/*.test.ts`) |
| Browser | Playwright with axe, `web/e2e`: each mockup frame as a named state, phone first and the desktop frames at 1280 px |
| Fuzz | `CleanName`, `ParseKeep`, `ContentDisposition`, the update state reader, with seeds |
| Cross-language | `worker/test/vectors.json` (PS1 signing) and `worker/test/password.json` (PBKDF2), read by both Go and Worker tests |

Coverage floors (`make coverage`, run by CI): `internal/library` 75%, `internal/server` 80%. They were set
with the first packages that decide safety: the caps, paths and expiry of files, and the guards, headers
and limits of the server.

## End to end

`make e2e` builds the web app into the embed directory, then runs Playwright against the real binary on a
scratch data directory and scratch signal directory (`scripts/e2e-server.sh`, port 18904), so a
developer's copy and its files are never touched. State is seeded and cleared through the API, the same
doors the screen uses; there are no fixtures that bypass the server.

The frames become states (`web/e2e/`): Files, Empty, Uploading (and Stop), Too big, A file, Shared,
Shared with a password, Delete confirm, Settings, Desktop and Desktop dragging, the three link pages
(what they see, password needed, expired), plus a responsive spec at 390, 767, 768, 899, 900 and
1280 px: every screen is reachable at every width, the breakpoint sits at 900, and nothing sticks out
sideways. The suite runs the real share Worker in workerd (`wrangler dev --local`) beside the real
server, so links are made, password-protected, opened and revoked for real. The upload in flight is
held open by Playwright so the progress row and Stop are observable in both Chromium and WebKit; the
shell worker is blocked in the browser context so that hold works, and its precache and never-cache
rules stay pinned by the conformance tests beside it (`web/src/lib/shell.test.ts`). Axe runs on every
state and must report nothing.
