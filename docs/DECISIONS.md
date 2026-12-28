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
