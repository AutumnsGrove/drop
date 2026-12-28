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
