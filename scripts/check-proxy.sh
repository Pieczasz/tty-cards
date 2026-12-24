#!/usr/bin/env bash
# Runs compose.yaml's proxy service, settings and all, in front of a stub backend and
# checks what nginx.conf promises about hostile clients. CI runs it; it needs Docker and
# jq, takes under a minute and leaves nothing behind.
set -euo pipefail
cd "$(dirname "$0")/.."

work=$(mktemp -d)
stack() { docker compose --project-name tty-proxy-check --file "$work/stack.json" "$@"; }
cleanup() {
	stack down --volumes --timeout 1 >/dev/null 2>&1 || true
	rm -rf "$work"
}
trap cleanup EXIT
# Writing to a connection nginx refused is expected here, not fatal.
trap '' PIPE

fail() {
	echo "check-proxy: $*" >&2
	exit 1
}

# The "ssh" port answers http too, so a stream that is still up can prove it.
cat >"$work/backend.conf" <<'EOF'
events {}
stream { server { listen 6969 proxy_protocol; proxy_pass 127.0.0.1:6970; } }
http { server { listen 6970; return 200 "client=$http_x_forwarded_for\n"; } }
EOF
chmod -R a+rX "$work"

DB_PASSWORD=unused GRAFANA_ADMIN_PASSWORD=unused docker compose config --format json |
	jq --arg conf "$work/backend.conf" '{
		services: {
			"proxy-certs": .services["proxy-certs"],
			backend: {
				image: .services.proxy.image,
				networks: { edge: null },
				volumes: [{ type: "bind", source: $conf, target: "/etc/nginx/nginx.conf", read_only: true }]
			},
			proxy: (.services.proxy | .ports = [22, 80, 443 | { target: ., host_ip: "127.0.0.1" }])
		},
		networks: { default: null, edge: { enable_ipv6: true } },
		volumes: { "proxy-tls": null, "acme-webroot": null }
	}' >"$work/stack.json"

address() { stack port proxy "$1" | tr : /; }

start() {
	stack up --detach --wait --quiet-pull proxy >"$work/up.log" 2>&1 ||
		{ cat "$work/up.log" >&2; stack logs proxy >&2; fail "the proxy did not become healthy: $1"; }
	ssh=$(address 22) http=$(address 80) https=$(address 443)
}

# Opens 40 connections, sends the given bytes on each and prints how many nginx keeps.
held() {
	local fds=() fd kept=0 status
	for _ in {1..40}; do
		exec {fd}<>"/dev/tcp/$1"
		printf '%b' "$2" >&"$fd" || true
		fds+=("$fd")
	done 2>/dev/null
	sleep 1
	for fd in "${fds[@]}"; do
		status=0
		read -r -t 0.01 -u "$fd" 2>/dev/null || status=$?
		# read returns above 128 only when it timed out: open, with nothing to say.
		[ "$status" -le 128 ] || kept=$((kept + 1))
		exec {fd}>&-
	done
	echo "$kept"
}

ssh_answers() {
	local line
	printf 'GET / HTTP/1.1\r\nHost: ssh\r\n\r\n' >&"$game"
	while read -r -t 5 -u "$game" line; do
		[[ $line != client=* ]] || return 0
	done
	return 1
}

start "first start"

exec {game}<>"/dev/tcp/$ssh"
ssh_answers || fail "ssh does not reach the backend"
while read -r port address bytes; do
	kept=$(held "$address" "$bytes")
	[ "$kept" = 16 ] || fail "one address holds $kept connections on $port after sending '$bytes', want 16"
	sleep 0.5
done <<EOF
80 $http
80 $http GET\x20/\x20HTTP/1.1\r\nX-
443 $https
443 $https \x16\x03\x01\x02
EOF
ssh_answers || fail "an ssh stream did not survive the held web connections"

seen=$(curl -fsSk -H 'X-Forwarded-For: 192.0.2.66' -H 'X-Real-IP: 192.0.2.66' "https://${https/\//:}/api/v1/stats")
[[ $seen =~ ^client=[0-9.]+$ && $seen != *192.0.2.66* ]] || fail "the backend is told '$seen', want the client's own address"
forged=$(curl -sS -o /dev/null -w '%{http_code}' --haproxy-protocol "http://${http/\//:}/healthz")
[ "$forged" = 400 ] || fail "a client's own PROXY line got $forged, want 400"

stack exec -T proxy nginx -s reload 2>/dev/null
sleep 1
ssh_answers || fail "an ssh stream did not survive a reload"
curl -fsS "http://${http/\//:}/healthz" >/dev/null || fail "no answer after a reload"

# Killed, nginx leaves its unix sockets behind, and it does not bind over a file.
stack kill proxy 2>/dev/null
start "restart after a kill"

echo "check-proxy: the proxy holds"
