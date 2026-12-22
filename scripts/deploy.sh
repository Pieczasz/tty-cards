#!/usr/bin/env bash
# Deploys the remote's current commit to this host's compose stack, the first time and
# every time after. docs/operations.md, "Upgrading".
#
#   scripts/deploy.sh [--no-backup]     --no-backup: a first deploy has nothing to back up
set -euo pipefail
cd "$(dirname "$0")/.."

die() {
	echo "deploy: $*" >&2
	exit 1
}

if [ "${1:-}" != --no-backup ]; then
	./scripts/backup.sh || die "the backup failed, so nothing was changed (on a first deploy: --no-backup)"
fi
git pull --ff-only

# Migrations on their own first: `up` removes the old backend before it runs migrate, so
# a migration that failed there would leave no game at all.
docker compose build
docker compose run --rm -T migrate </dev/null ||
	die "the migration failed; the old backend is still running (docs/operations.md, \"A failed migration\")"

# Kept in .env, or the next plain `docker compose up -d` would see another version and
# replace the backend, dropping every player.
SERVICE_VERSION=$(git describe --always --dirty)
export SERVICE_VERSION
sed -i --follow-symlinks '/^SERVICE_VERSION=/d' .env
[ -z "$(tail -c 1 .env)" ] || echo >>.env
echo "SERVICE_VERSION=$SERVICE_VERSION" >>.env
docker compose up -d

# `up` replaces a container for a new image or compose.yaml, never for new contents of a
# file it mounts. File times rather than the pulled commits, so that a deploy that failed
# half way is finished by the next one.
stale=()
while read -r service path; do
	started=$(docker inspect --format '{{.State.StartedAt}}' "$(docker compose ps -aq "$service")")
	[ -z "$(find "$path" -newermt "${started%%[.Z]*}Z" -print -quit)" ] || stale+=("$service")
done <<'EOF'
proxy internal/config/nginx.conf
db internal/config/postgres/pg_hba.conf
certbot internal/config/certbot/renew.sh
alloy internal/config/alloy
loki internal/config/loki
tempo internal/config/tempo
prometheus internal/config/prometheus
alertmanager internal/config/alertmanager
grafana internal/config/grafana/provisioning
EOF

if [ ${#stale[@]} -gt 0 ]; then
	echo "deploy: restarting for changed config: ${stale[*]}"
	docker compose restart "${stale[@]}"
fi

docker compose up -d --wait --wait-timeout 180 backend proxy ||
	die "$SERVICE_VERSION did not come up healthy (docker compose ps; docker compose logs backend)"
echo "deploy: $SERVICE_VERSION is up"
