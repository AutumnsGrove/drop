# Decisions

Appended, never edited.

1. 2026-12-28: its own repo and app, not a screen inside the desktop. The desktop frames it.
2. 2026-12-28: the household shape from `homelab/docs/project-start.md`, on port 8904.
3. 2026-12-28: host networking, so the loopback rule is literally true inside the container.
4. 2026-12-28: the screens in `mockups/` are the UI, in the house style. An earlier flat, Windows-like set
   was rejected: it matched no other app.
5. 2026-12-28: no big videos are expected, so no resumable uploads.
6. 2026-12-28: a shared link can have a password, optional and off by default. The share Worker has to
   check it, so the file is never reachable by a plain bucket link.
7. 2026-12-28: a file is kept for 7 days unless you pick 1 day, 30 days or keep.
8. 2026-12-28: renamed Drop to Parcel. The old name was a placeholder; the repo, module, env prefix, database file and unit names all follow the new name.
9. 2026-12-28: the size caps are 2 GB per file and 35 GB total. The mockups showed 20 GB total; Autumn raised it to 35 GB the same day. Checked against 185 GB free on the box. The per-file cap is about a phone upload finishing in one request; the total is about the SD card.
10. 2026-12-28: the identity lock stays Host and Origin, revisited before real data. The tailnet is the boundary and it is one person's; the guards stop browser tricks and nothing else needs a header.
11. 2026-12-28: backups (slice 5) are built after the first version and before any real file lands on the box, with a bucket of its own. Files are disposable only until someone uploads one they care about.
12. 2026-12-28: the first version is three pieces (6a records, 6b API, 6c screen); share links are the slice after, and the sharing mockup frames wait for it.
13. 2026-12-28: files live on disk as `data/files/<id>`, the id being 128 random bits in lowercase base32; the name the person gave it lives only in the record. An upload stages in `data/files/.incoming`, is fsynced, hard-linked into place so it can never overwrite, the files directory is fsynced too, and only then recorded. A record is deleted before its bytes, and the start-up sweep clears stray files and leftover staged parts.
14. 2026-12-28: the total cap is checked inside the writer transaction and the per-file cap is also a CHECK on the row, so the database backs up the code.
15. 2026-12-28: a Keep for change counts from the moment it is picked, not from upload time.
16. 2026-12-28: the expiry sweep runs every minute while the server runs, and once at start after the orphan cleanup.
17. 2026-12-28: the server's flat 30 s read and write timeouts would have cut off any real upload or download, so the two transfer routes slide a 30 s idle deadline forward with every chunk: an active transfer up to the cap finishes, and a stalled client is still cut off.
18. 2026-12-28: an upload is one multipart POST to `/api/files` with `keep` in the query string; failures are JSON `{"error":"code"}` and every API reply is `no-store`. A download is always `application/octet-stream` with an `attachment` disposition carrying both a plain and an RFC 5987 filename, never the type the uploader claimed. The routes are written down in `docs/API.md`.
19. 2026-12-28: the desktop layout starts at 900 px and the phone layout sits below it; both are the same screens, the breakpoint is tested at 899 and 900 px, and every screen is reachable at every width.
20. 2026-12-28: the typefaces are vendored as woff2 files with their OFL licences in `web/static/fonts/` (Lexend and Bricolage Grotesque), so the mockups' Google Fonts links never ship. The tokens follow the frames (ground #0b1118, accent #62b6f0) and the manifest and meta theme colour follow the ground.
21. 2026-12-28: icons come from `@lucide/svelte` (ISC), bundled into the build; no icon font and no runtime request.
22. 2026-12-28: search filters the loaded list on the client; with a 35 GB library there is nothing a server-side query would add.
23. 2026-12-28: the sharing parts of the mockups (the share section, the Shared chip, the password switch and the three link pages) are left out until slice 6d.
24. 2026-12-28: the end-to-end suite drives the real binary with scratch data and signal directories (`scripts/e2e-server.sh`); the shell worker is blocked in the browser context so an upload can be held open in both Chromium and WebKit, and its rules stay pinned by the conformance tests beside it.
25. 2026-12-28: a share link is one file, made from that file's screen, served at `<worker>/d/<id>` by a
    Worker of its own (`parcel-share`) with its own R2 bucket (`parcel-share`). The file goes to R2
    through the Worker; there is never a plain bucket link, and unlisted-but-not-private is said where
    the link is made.
26. 2026-12-28: link passwords are PBKDF2-SHA256 (600,000 iterations, 16-byte salt) hashed by the
    server and checked by the Worker with WebCrypto; plaintext is never stored, sent back or logged,
    and the password is off by default (D6). `worker/test/password.json` is read by both test suites.
27. 2026-12-28: the link record carries the file's expiry, so the Worker refuses an expired link even
    when the box is down. Stopping a share, changing a shared file's keep and deleting a shared file
    ask the Worker first and answer 502 if it cannot be reached, leaving everything as it was; an
    expired file's link is removed by the sweep, and a row whose remote removal failed is retried on
    later sweeps. A nightly Worker cron removes expired records and a day-old half-finished upload.
28. 2026-12-28: the Worker signs and verifies with the same PS1 scheme and `X-PS-*` headers as
    Pixelsort, pinned by `worker/test/vectors.json` read by both Go and Worker tests.
29. 2026-12-28: the sharing mockups show no way to commit a password and a switch with no editor; the
    screen adds a Save pill beside the password field, and the switch opens the editor when turned on
    and clears the password when turned off. Copy link falls back to `execCommand` when the async
    clipboard is missing and says Copied for two seconds.
30. 2026-12-28: the end-to-end suite runs the real Worker in workerd (`wrangler dev --local`, a dev
    secret, scratch state) beside the real server on loopback, which is why the password cookie drops
    `Secure` on plain http only; deployed links are https and keep it. A `worker` CI job runs
    `tsc --noEmit` and the vitest suite, and the e2e job installs the Worker's dependencies.
31. 2026-12-28: the Worker keeps `wrangler.jsonc` for vitest and local workerd, and `cloudflare.config.ts`
    for `cf deploy` (from `cf migrate`). Every Cloudflare step for this slice (the R2 bucket, the
    deploy, the signing secret, the cron trigger) went through the `cf` CLI. The server-side URL and
    secret are kept out of the repo and the image until the box deploy.
32. 2026-12-28: slice 5 backups go to Parcel's own R2 bucket `parcel-backups` through the `r2parcel`
    rclone remote, with a bucket-scoped read/write token created with `cf` (D11, house 8.5). The
    bucket is plain R2 (no client-side crypt, like Harbor and Glimmer); the credentials live only in
    the deploy user's rclone config, never in the repo, image or `.env`.
33. 2026-12-28: a nightly backup is a verified database snapshot (`parcel-YYYY-MM-DD.db`, the newest 30
    kept locally and in R2) plus a mirror of the live library (`files/<id>`; immutable ids upload once).
    Deleted or expired files leave the mirror the same night, after the new snapshot verified, so the
    backup never resurrects a dropped file. `rclone sync` is never used. Guards refuse a missing data
    directory or a database naming files while `data/files` is empty. Share copies in the
    `parcel-share` bucket are not part of the backup.
34. 2026-12-28: the snapshot comes from the app's own `parcel snapshot -out backups/nightly.db`
    (VACUUM INTO, then opened and integrity-checked) and `parcel verify <db>` checks a file and prints
    the record counts. Files upload before the snapshot, the snapshot is read back and compared by
    SHA-256, and only then do remote retention and the mirror prune run. The heartbeat is
    `data/backups/heartbeat`; `doctor` warns when none has run yet and fails when it is older than 48 h.
35. 2026-12-28: `parcel-backup.timer` runs at 04:40 local with up to 10 minutes jitter and
    `Persistent=true`; `deploy/install.sh` installs and enables both backup units. The service gets an
    8-hour budget so the first run can seed up to the 35 GB cap at the box's uplink.
    `PARCEL_BACKUP_REMOTE` defaults to `r2parcel:parcel-backups`.
36. 2026-12-28: the restore drill ran on the Mac against the real `parcel-backups` bucket with the app
    binary on a scratch data directory and real rclone: backup, restore into an empty directory with
    matching counts and SHA-256 manifests, and the mirror prune, recorded in `docs/BACKUP.md`. The box
    drill runs with the box deploy.
37. 2026-12-28: the mirror is taken from the snapshot, not the mutable files directory: the backup reads
    the file ids out of the night's snapshot (`parcel verify -ids`), hard-links them into a staging
    directory so a file deleted or swept mid-run still uploads, verifies those ids are in R2, and
    prunes remote files outside that set. A file added after the snapshot waits for the next night.
    This keeps the newest snapshot always restorable; `deploy/install.sh` checks rclone as the deploy
    user, not root.
38. 2026-12-28: `v1.0.0` is tagged on `4b069ed` (green main; image `r50.4b069ed`,
    `ghcr.io/autumnsgrove/parcel@sha256:3ea0617ca467df276f1ec36f8c28561db85caf6177794c33752651414fb10dab`).
    The image keeps its `r<count>.<sha>` tag and the `v*` tag is the human milestone naming the same
    commit; release notes state what Parcel does and does not do. Slices 1, 2, 4 and 5 were deployed and
    drilled on the potato the same day, with the Meridian tile (the app's own icon, after Outpost), all
    four controls and the post-boot health checks live.
39. 2026-12-28: the real box restore drill left pending in D36 ran the same day the box deployed, on the
    potato against the real `parcel-backups` bucket (three synthetic files, counts and manifests matched,
    mirror prune verified, synthetic files removed afterwards); `docs/BACKUP.md` records both drills.
