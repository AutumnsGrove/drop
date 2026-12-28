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
