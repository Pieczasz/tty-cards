#!/usr/bin/env bash
# Upgrades the running compose stack to the remote's current commit. `up` replaces a
# container for a new image or compose.yaml, never for new contents of a file it
# mounts, hence the restarts at the end. docs/operations.md, "Upgrading".
set -euo pipefail
cd "$(dirname "$0")/.."

started=$(date -u +%Y-%m-%dT%H:%M:%S)
before=$(git rev-parse HEAD)

./scripts/backup.sh
git pull --ff-only
after=$(git rev-parse HEAD)

SERVICE_VERSION=$(git describe --always --dirty)
export SERVICE_VERSION
# Fails here, before anything below, when a migration does: migrate exits non-zero
# and the backend that waits on it keeps running the old build.
docker compose up -d --build

stale=()
while read -r service path; do
	git diff --quiet "$before" "$after" -- "$path" && continue
	id=$(docker compose ps -q "$service")
	[ -n "$id" ] || continue
	# Started since this script began: `up` has already replaced it.
	[[ $(docker inspect --format '{{.State.StartedAt}}' "$id") < $started ]] || continue
	stale+=("$service")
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
echo "deploy: $SERVICE_VERSION is up"
