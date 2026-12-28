# Install

First time, on the box:

    git clone https://github.com/AutumnsGrove/drop ~/Drop
    cd ~/Drop
    cp .env.example .env && chmod 600 .env      # set DROP_ALLOWED_HOSTS
    sudo deploy/install.sh
    sudo tailscale serve --bg --https=8904 http://127.0.0.1:8904

The image package on GHCR must be public, because the box and the watcher pull without a login.

Check it: `curl -s http://127.0.0.1:8904/healthz` and `docker compose exec drop /drop doctor`.

Restore: `docker compose stop`, copy a snapshot over `data/drop.db`, delete the `-wal` and `-shm`
files beside it, `docker compose up -d`.

Uninstall: `docker compose down`, `sudo systemctl disable --now drop-update.path drop-tick.timer`,
remove the unit files.
