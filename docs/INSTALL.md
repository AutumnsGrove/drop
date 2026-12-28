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

Check it: `curl -s http://127.0.0.1:8904/healthz` and `docker compose exec parcel /parcel doctor`.

Restore: `docker compose stop`, copy a snapshot over `data/parcel.db`, delete the `-wal` and `-shm`
files beside it, `docker compose up -d`.

Uninstall: `docker compose down`, `sudo systemctl disable --now parcel-update.path parcel-tick.timer`,
remove the unit files.
