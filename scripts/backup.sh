#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
umask 077
backup_dir="backups/$(date -u +%Y%m%dT%H%M%SZ)"
mkdir -p "$backup_dir"
# Pause writes so the database and original manuals agree.
docker compose stop app
trap 'docker compose start app >/dev/null' EXIT HUP INT TERM
docker compose exec -T db pg_dump -U manualmate -d manualmate -Fc > "$backup_dir/database.dump"
docker compose run --rm --no-deps -T --entrypoint tar app -C /data -czf - uploads > "$backup_dir/uploads.tar.gz"
cp .env "$backup_dir/config.env"
echo "Backup saved to $backup_dir. It contains secrets; encrypt it before copying off-server."
