# Install

First time, on the box:

    git clone https://github.com/AutumnsGrove/parcel ~/Parcel
    cd ~/Parcel
    cp .env.example .env && chmod 600 .env      # set PARCEL_ALLOWED_HOSTS
    sudo deploy/install.sh
    sudo tailscale serve --bg --https=8904 http://127.0.0.1:8904

The image package on GHCR must be public, because the box and the watcher pull without a login.

Sharing is off until `PARCEL_WORKER_URL` and `PARCEL_WORKER_SECRET` are set in `.env` (both, or
neither): the Worker's address and the signing secret of the `parcel-share` Worker in `worker/`.
To stand the Worker up (all through the `cf` CLI): in `worker/` run
`cf r2 buckets create --name parcel-share`, then `cf deploy --secrets-file <file>` where the 600 file
holds `SHARED_SECRET=<openssl rand -hex 32>`; put the deployed URL and that same secret in `.env`.

Nightly backups need the `parcel-backups` R2 bucket, a bucket-scoped token and the `r2parcel` rclone
remote in the deploy user's `~/.config/rclone/rclone.conf` (mode `0600`); `deploy/install.sh` installs
`parcel-backup.service` and `parcel-backup.timer` (04:40 + jitter). `PARCEL_BACKUP_REMOTE` in `.env`
defaults to `r2parcel:parcel-backups`. Details, restore steps and the drill are in
[docs/BACKUP.md](BACKUP.md).

Check it: `curl -s http://127.0.0.1:8904/healthz` and `docker compose exec parcel /parcel doctor`.

Restore: the full runbook is in [docs/BACKUP.md](BACKUP.md). In short: stop `parcel-backup.timer` and
the container, put the newest R2 snapshot at `data/parcel.db` and `rclone copy` the `files/` mirror
into `data/files`, remove any `-wal`/`-shm`, fix ownership, `docker compose up -d`. A pre-update
snapshot can also be copied over `data/parcel.db` the same way.

Uninstall: `docker compose down`, `sudo systemctl disable --now parcel-update.path parcel-tick.timer
parcel-backup.timer`, remove the unit files.
