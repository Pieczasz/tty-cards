#!/usr/bin/env bash
# Runs a copy of backup.sh against a stub docker, and so a stub rclone, and checks which
# remotes it uploads to. CI runs it; it needs neither Docker nor a running stack.
set -euo pipefail
cd "$(dirname "$0")/.."

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

fail() {
	echo "check-backup: $*" >&2
	exit 1
}

# A copy outside the checkout has no compose.yaml beside it, so it cannot reach a real stack.
mkdir -p "$work/bin" "$work/scripts" "$work/keys"
cp scripts/backup.sh "$work/scripts/"
touch "$work/rclone.conf" "$work/keys/server"
tar -cf "$work/keys.tar" -C "$work/keys" ./server

cat >"$work/bin/docker" <<'EOF'
#!/usr/bin/env bash
case "$*" in
'compose exec '*) echo dump ;;
'compose ps '*) echo backend ;;
'cp '*) cat "$STUB/keys.tar" ;;
*' listremotes --exact --type crypt') [ -z "${STUB_BROKEN:-}" ] && echo 'b2crypt:' ;;
*' copyto '*) echo "${@: -1}" >>"$STUB/uploads" ;;
*' lsf '*) ;;
*) echo "unexpected: docker $*" >&2; exit 1 ;;
esac
EOF
chmod +x "$work/bin/docker"

# backup <remote> [VAR=value...]: what was uploaded is in $uploads, how it ended in $status.
backup() {
	rm -rf "$work/backups" "$work/uploads"
	status=0
	env PATH="$work/bin:$PATH" STUB="$work" BACKUP_DIR="$work/backups" RCLONE_CONFIG="$work/rclone.conf" \
		BACKUP_REMOTE="$1" "${@:2}" "$work/scripts/backup.sh" >"$work/log" 2>&1 || status=$?
	uploads=$(cat "$work/uploads" 2>/dev/null || true)
	compgen -G "$work/backups/tty-cards-*.tar" >/dev/null || fail "$1: no local archive: $(cat "$work/log")"
}
uploaded() {
	backup "$@"
	[ "$status" = 0 ] && [[ $uploads == "${1%/}"/tty-cards-*.tar ]] || fail "$*: not uploaded: $(cat "$work/log")"
}
refused() {
	backup "$@"
	[ "$status" != 0 ] && [ -z "$uploads" ] || fail "$*: uploaded"
}

uploaded b2crypt:tty-cards
uploaded b2crypt:tty-cards/
uploaded b2crypt,suffix=none:tty-cards
uploaded :crypt,remote=b2:tty-cards
refused b2:tty-cards
refused b2crypt2:tty-cards
refused /mnt/usb
refused b2crypt:tty-cards STUB_BROKEN=1
uploaded b2:tty-cards BACKUP_ALLOW_PLAINTEXT=1
echo "backup.sh uploads only to a crypt remote"
