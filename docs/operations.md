# Operations

Running the compose stack on one host: local runs, configuration, the first
deploy, TLS, backups, the database role, password rotation (database and Grafana) and upgrades. What the
shipped configuration assumes for safety is in [`SECURITY.md`](SECURITY.md),
"Hardening the deployment you run"; read it before the first deploy.

## The full stack locally

```bash
cp .env.example .env
chmod 600 .env
# DB_PASSWORD and GRAFANA_ADMIN_PASSWORD, each $(openssl rand -hex 32), in .env;
# compose refuses to start without them
docker compose up -d --build
ssh -p 22 yourname@localhost
```

- `migrate` applies the migrations before the backend starts.
- The ssh host key lives in the `ssh-keys` volume. Keep it, or every client sees a
  host-key change.
- nginx serves `https://localhost` with a self-signed placeholder. `certbot` fails
  to validate `tty.cards` and retries hourly; `docker compose stop certbot` if the
  noise bothers you.
- Port 22 is the game. If your own sshd holds it, publish another port with an
  override file (`ports: !override`), never by editing `compose.yaml`.
- Grafana is on `127.0.0.1:3000`; open it as `http://localhost:3000` (it answers
  only to `Host: localhost`) and log in as `admin` with `GRAFANA_ADMIN_PASSWORD`.

Published ports: **22** (SSH), **80** (ACME challenge, `/healthz`, redirect to
https) and **443** (`/api/` over TLS; everything else redirects to `www`), all on
nginx, plus Grafana on loopback. The backend's `6969` and `6970` and every sidecar
stay on compose networks. Postgres sits on an internal `db` network shared only
with the backend and `migrate`.

## Resources

Every service has a `mem_limit`, and the long-running ones add up to **8288 MiB
(8.1 GiB)** of a 12 GB / 6-core VPS. CPU ceilings are backend 3.0 and db 1.0 (4.0
cores), with 2.3 more across nginx, certbot and the observability sidecars, which
use about 0.2 in practice. The per-service arithmetic is the header comment of
`compose.yaml`. When the host itself runs out of memory the kernel kills a sidecar
(`oom_score_adj: 500`) before the backend or db (`-500`).

## Configuration

The backend reads these from its environment, and a bare binary also from `.env` in its
working directory, unless `ENV=production`. The environment wins over the file.
Compose sets the backend's environment itself, in `compose.yaml`; `.env` there
supplies only `DB_PASSWORD`, `DB_NAME`, `SERVICE_VERSION` and the compose-level
variables below. Full list with comments: [`.env.example`](../.env.example).

| Variable | Default | Notes |
|---|---|---|
| `ENV` | `development` | `production`, `staging` or `development`; anything else fails the boot. `production` requires `DB_PASSWORD`. Process environment only: an `ENV` line in `.env` fails the boot. Compose sets `production` |
| `SERVER_HOST` / `SERVER_PORT` | `0.0.0.0` / `6969` | never publish `6969`; an IPv6 literal host (`::`) binds |
| `PROXY_PROTOCOL` | `true` | `false` for a bare local `ssh` client |
| `PROXY_TRUSTED_CIDRS` | empty | comma-separated; when set, a PROXY header is honored only from these networks and every other connection is refused. Empty trusts any peer in development only; with `PROXY_PROTOCOL` or `API_TRUST_PROXY` on, any other `ENV` refuses to boot. Compose sets the `edge` subnets |
| `MAX_CONNECTIONS` | `1000` | concurrent sessions, one per account; compose sets 1250; 1750 still lost no session on its 3 cores, and at 2000 the heap ran into `GOMEMLIMIT`. The listener's backstop is twice this. Raise it only with `GOMEMLIMIT` and the backend's `mem_limit` |
| `SSH_KEY_PATH` | `.tty-cards/host_key` | host key; compose uses `/data/ssh/server` in the `ssh-keys` volume |
| `SERVICE_VERSION` | the build's module version | stamped on `service.version` so dashboards can tell deploys apart. Compose passes it through and reports `dev` without it; `scripts/deploy.sh` writes `git describe` into `.env`, so a later `docker compose up -d` keeps it |
| `RATE_LIMIT_CONNECTIONS` / `RATE_LIMIT_WINDOW` | `5` / `1s` | SSH auth attempts per client network (IPv6 /64), and 16 times that per IPv6 /48. The window is a Go duration |
| `REGISTRATION_LIMIT` / `REGISTRATION_WINDOW` | `5` / `1h` | new accounts per client network (IPv6 /64); compose sets the limit to 40 |
| `REGISTRATION_LIMIT_WIDE` | `20` | new accounts per IPv6 /48 per window. An IPv4 address spends this one too, so keep it at or above `REGISTRATION_LIMIT`; compose sets 40 |
| `REGISTRATION_GLOBAL_LIMIT` | `600` | new accounts across every network per window |
| `DB_HOST` / `DB_PORT` / `DB_NAME` | `localhost` / `5432` / `tty_cards` | compose: `db`, `5432`, `${DB_NAME:-tty_cards}` |
| `DB_USER` | `postgres` | a bare binary only. Compose always logs in as `tty_cards`, which is not a superuser ([below](#the-applications-database-role)) |
| `DB_PASSWORD` | empty | required with `ENV=production`; outside `development` the `.env.example` placeholder of old is refused. Generate with `openssl rand -hex 32` |
| `DB_SSLMODE` | `disable` in development, else `require` | outside development only `require`, `verify-ca` or `verify-full` boot, whatever the host |
| `DB_MAX_OPEN_CONNS` | `25` | pool size; must stay under the db's `max_connections` (50) minus `migrate`'s one |
| `API_PORT` | `6970` | stats API; reached only through nginx `/api/` |
| `API_ALLOW_ORIGIN` | `*` | the stats API's CORS origin |
| `API_REQUESTS_PER_MINUTE` | `120` | per client network |
| `API_TRUST_PROXY` | `false` | compose opts in; only safe behind a proxy that sets `X-Forwarded-For` itself |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | `http://localhost:4317` (`https://` in production) | a URL: `http://` exports in plaintext, `https://` over TLS; a bare `host:port` fails the boot. Compose sets `http://alloy:4317` |
| `LOG_LEVEL` | `INFO` | stderr and OTLP both |

Booleans take what Go's `strconv.ParseBool` does (`1`, `t`, `true`, `0`, `f`,
`false`, any case). Ports are 1 to 65535. A bad value fails the boot, and the error
lists every invalid variable at once. An unknown `ENV` and an `.env` that cannot be
read are reported alone, because the rest depends on them; the error names the line of
`.env`, never its contents.

Compose itself reads, from `.env` or the shell:

| Variable | Default | Notes |
|---|---|---|
| `DB_PASSWORD` | none | the password of `tty_cards`; compose refuses to start without it |
| `GRAFANA_ADMIN_PASSWORD` | none | Grafana's `admin` login; read only when `grafana-data` is first created; compose refuses to start without it |
| `DB_NAME` | `tty_cards` | |
| `SERVICE_VERSION` | `dev` | see above |
| `TTY_DOMAIN` | `tty.cards` | the name `proxy-certs` and `certbot` issue for |
| `ACME_EMAIL` | empty | contact on the ACME account; unset registers without one |
| `ALERTMANAGER_SECRETS_DIR` | `/etc/tty-cards/alertmanager` | the Telegram bot token and chat id |

The backup scripts' variables are under [Backups](#backups).

## Observability

Alloy -> Loki / Tempo / Prometheus -> Grafana, none of it published beyond
Grafana's loopback binding. The backend pushes OTLP to Alloy and nothing scrapes
it; Alloy also exports the host's metrics, and Prometheus scrapes the pipeline
itself (Alloy, Loki, Tempo, Alertmanager) so a dead component alerts instead of
going quiet. Alerts go to Alertmanager, which sends them to Telegram once the
secrets are on the host (first deploy, step 9).

Rules: `internal/config/prometheus/alerts.yml` (the game, including
`DatabaseUnreachable` two to three minutes into a Postgres outage, and
`BackendMetricsAbsent` when the backend is down or never got as far as its database) and
`alerts-pipeline.yml` (the pipeline and the host, including `OOMKill` on any kernel
OOM kill, `HostMemoryLow` under 10% available for 10 minutes, and `CertificateExpiring`), each with a
`*_test.yml` that CI runs through `promtool test rules`.

Retention: **logs 14 days** (`internal/config/loki/loki.yaml`), **traces 48
hours** (`internal/config/tempo/tempo.yaml`), **metrics 30 days** or 8 GB
(`compose.yaml`). What they hold, per field: [`data-inventory.md`](data-inventory.md).

Grafana from your machine: `ssh -p <admin port> -L 3000:127.0.0.1:3000 <host>`, then
`http://localhost:3000`, user `admin`, password `GRAFANA_ADMIN_PASSWORD`.

## First deploy

On one Contabo VPS (12 GB / 6 cores), Ubuntu 24.04, logged in as a sudo user with
an SSH key.

1. **The server and Docker.** The privacy policy (`web/src/legal/privacy.md`) says the
   server is in Germany and that Contabo acts under a data processing agreement: pick
   the location and accept the agreement in Contabo's customer panel before the first
   player connects, or change the policy.

   `sudo apt install git make curl`, then Docker Engine 28 or newer with the compose
   plugin, from Docker's apt repository. `sudo usermod -aG docker "$USER"`, and log out
   and in again: the group applies to new logins only. Run `docker login` before the
   first start: compose pulls more than a dozen images, enough to hit Docker Hub's
   anonymous rate limit.
2. **IPv6.** Contabo assigns a /64, but some images leave it unconfigured. Check
   `ip -6 addr show scope global` and `ping -6 -c1 2606:4700:4700::1111` before
   publishing an AAAA record: an AAAA that does not answer makes IPv6 clients time
   out before they fall back. The `edge` network has IPv6 enabled, so an IPv6
   player keeps their own address.
3. **Move the host's sshd off 22, and turn passwords off.** The game proxy owns 22.
   Ubuntu reads `/etc/ssh/sshd_config.d/*.conf` before the rest of `sshd_config` and the
   first value wins, so a cloud image's `50-cloud-init.conf` can keep password login on
   whatever the main file says. Use a file that sorts first:

   ```sh
   printf 'Port 2222\nPasswordAuthentication no\n' | sudo tee /etc/ssh/sshd_config.d/00-local.conf
   sudo sshd -T | grep -E '^(port|passwordauthentication) '   # 2222 and no
   sudo systemctl daemon-reload
   sudo systemctl restart ssh.socket     # before Ubuntu 22.10: sudo systemctl restart ssh
   ss -ltnp | grep -E ':(22|2222) '      # 2222 only
   ```

   `ssh.socket` starts sshd from Ubuntu 22.10 on. Keep this session open until a second
   one works on 2222.
4. **Firewall.** `ufw default deny incoming`, `ufw allow 2222/tcp` (from your
   address if it is fixed), `ufw allow 22,80,443/tcp`, `ufw enable`. Docker-published
   ports bypass ufw entirely: Docker's own iptables rules come first, so ufw cannot
   close a port compose publishes. The stack publishes only 22, 80, 443 and
   loopback 3000 for that reason; never add a `ports:` entry for Postgres, Grafana,
   `6969` or `6970`. Step 10 checks the result from outside.
5. **DNS.** A and AAAA for the apex (`TTY_DOMAIN`) to the VPS, **DNS only** (grey
   cloud at Cloudflare): proxied, `ssh` would follow it to Cloudflare and fail.
6. **Clone and configure.**

   ```sh
   sudo install -d -o "$USER" /srv/tty-cards
   git clone https://github.com/Pieczasz/tty-cards /srv/tty-cards && cd /srv/tty-cards
   cp .env.example .env && chmod 600 .env
   ```

   The host runs whatever `main` holds, so on GitHub, once: protect `main`, require
   approval before workflows from outside contributors run, limit the `github-pages`
   environment to `main`, and turn on private vulnerability reporting, which
   [`SECURITY.md`](SECURITY.md) tells people to use.

   In `.env`: `DB_PASSWORD=` and `GRAFANA_ADMIN_PASSWORD=`, each the output of
   `openssl rand -hex 32` (hex has no `$`, which compose would interpolate), `TTY_DOMAIN` if it is not `tty.cards` (and the
   two `server_name` lines and the `www` redirect in `internal/config/nginx.conf`),
   optionally `ACME_EMAIL`.
7. **Swap.** 2 GB, used only under pressure:

   ```sh
   sudo fallocate -l 2G /swapfile && sudo chmod 600 /swapfile
   sudo mkswap /swapfile && sudo swapon /swapfile
   echo '/swapfile none swap sw 0 0' | sudo tee -a /etc/fstab
   echo 'vm.swappiness=10' | sudo tee /etc/sysctl.d/99-swappiness.conf && sudo sysctl --system
   ```

8. **Unattended upgrades.** `sudo apt install unattended-upgrades`. Its default
   origins are Ubuntu's security pocket, which does not include Docker's
   repository; keep it that way, or hold the packages
   (`sudo apt-mark hold docker-ce docker-ce-cli containerd.io`). Put
   `{"live-restore": true}` in `/etc/docker/daemon.json` and
   `sudo systemctl restart docker` (before the first `up`), so a daemon upgrade you
   run by hand does not stop the game. Kernel updates need a reboot, which drops
   every session: schedule it, do not let it happen automatically.
9. **Alert delivery.** Telegram, as in [`SECURITY.md`](SECURITY.md), "Alert
   delivery":
   1. `/newbot` with [@BotFather](https://t.me/BotFather); keep the token.
   2. Message the bot, then read the chat id from
      `https://api.telegram.org/bot<token>/getUpdates` (`"chat":{"id":...}`).
   3. Write both files (Alertmanager runs as 65534):

      ```sh
      sudo install -d -m 0750 -g 65534 /etc/tty-cards/alertmanager
      printf '%s' '<token>' | sudo install -m 0440 -g 65534 /dev/stdin /etc/tty-cards/alertmanager/telegram_bot_token
      printf '%s' '<chat id>' | sudo install -m 0440 -g 65534 /dev/stdin /etc/tty-cards/alertmanager/telegram_chat_id
      ```

   4. After step 10, send a test alert and wait 30 s for it:

      ```sh
      docker compose exec alertmanager amtool --alertmanager.url=http://127.0.0.1:9093 alert add TestAlert severity=warn
      ```

10. **Start.** `./scripts/deploy.sh --no-backup` (there is nothing to back up yet). It
    ends with "is up" once the backend is healthy. Then `docker compose ps` (every
    service running, healthy where it has a check) and `docker compose logs -f certbot`
    until it prints `installed the certificate`; nginx picks it up within a minute.
    `curl -sI https://<domain>/api/v1/stats` should answer 200.

    From another machine, scan both families: 22, 80, 443 and 2222 may answer, nothing
    else.

    ```sh
    nmap -Pn -p- <ipv4 address>
    nmap -Pn -p- -6 <ipv6 address>
    ```

11. **Smoke test.** Register a new key, create a lobby, play each game, drop mid-hand,
    reconnect, check profile and leaderboard. The restore drill in step 13 needs the
    account this leaves.
12. **External uptime check.** Every alert above comes from this host, so a dead
    host is silent. Point an outside monitor at `https://<domain>/api/v1/leaderboard`
    and TCP port 22. The leaderboard answers 503 within about 5 minutes of the database
    going away, so it also covers a `DatabaseUnreachable` that could not be sent;
    `/api/v1/stats` answers from memory.
13. **Backups.** Set up an rclone `crypt` remote and the systemd timer with its
    failure alert ([Backups](#backups)). The policy says the off-site copy is in the EU:
    choose that region, or change the policy. Then prove the whole path once, reading
    the archive back from the remote, not from this disk:

    ```sh
    make backup restore-drill     # with BACKUP_REMOTE set
    docker compose --profile backup run --rm -T -v ~/.config/rclone:/config/rclone \
      rclone --config /config/rclone/rclone.conf cat <remote>/tty-cards-<stamp>.tar >backups/offsite.tar
    ./scripts/restore-drill.sh backups/offsite.tar && rm backups/offsite.tar
    sudo systemctl start tty-cards-alert@test.service     # arrives in Telegram
    ```

14. **Load test through port 22.** From another machine with Go and a checkout, with the
    per-network limits lifted for the run: all sessions come from one address, so both
    the backend's limits and nginx's `limit_conn` stop it otherwise. On the host, as
    `~/loadtest.yaml`, outside the checkout:

    ```yaml
    services:
      backend:
        environment:
          - RATE_LIMIT_CONNECTIONS=5000
          - REGISTRATION_LIMIT=5000
          - REGISTRATION_LIMIT_WIDE=5000
          - REGISTRATION_GLOBAL_LIMIT=5000
      proxy:
        volumes:
          - ${HOME}/loadtest-nginx.conf:/etc/nginx/nginx.conf:ro
    ```

    ```sh
    sed -E 's/(limit_conn ssh_(addr|net48)) [0-9]+;/\1 5000;/' internal/config/nginx.conf >~/loadtest-nginx.conf
    docker compose -f compose.yaml -f ~/loadtest.yaml up -d
    # on the other machine:
    make loadtest ADDR=<domain>:22 SESSIONS=1000 RAMP=60s HOLD=2m PLAY=0.3 PREFIX=lt1
    # back on the host:
    docker compose logs proxy | grep -i 'no file descriptors\|worker_connections'
    docker compose up -d     # back to the shipped limits
    ```

    Every session should succeed and the proxy log should hold neither line. The
    load-test accounts stay in the database; delete them (`username LIKE 'lt1%'`)
    or restore the pre-test backup.
15. **Reboot test.** `sudo reboot`, then `docker compose ps`: every service back
    without help (the backend may restart once while db comes up), and an `ssh` to
    the game works.

Never run `docker compose down -v` on the host: `-v` deletes the database, the ssh
host key, the certificates and the ACME account.

## TLS on the apex

The apex serves the stats API over https and answers the ACME challenge on http.
nginx cannot start without a certificate and Let's Encrypt cannot issue one before
nginx answers, so:

- `proxy-certs` writes a self-signed placeholder into the `proxy-tls` volume on
  first start, and nginx boots with it;
- `certbot` (`internal/config/certbot/renew.sh`) requests the real certificate over
  the webroot, copies it into `proxy-tls`, and re-checks twice a day (renewing 30
  days before expiry, retrying hourly after a failure);
- `proxy` reloads nginx when the certificate file changes.

Keep the `letsencrypt` volume: it holds the ACME account and the certificates, and
losing it means re-issuing against Let's Encrypt's weekly duplicate limit.
`CertificateExpiring` pages when the certificate has under 14 days left, two weeks into
failing renewals, or was not issued within two hours of the first start. HSTS
starts at `max-age=300`; once the first automatic renewal has gone through (about
60 days in) raise it in `nginx.conf` to `604800`, then `31536000`: a browser that has
seen it refuses plain http to the apex for that many seconds.

## Backups

`scripts/backup.sh` writes `backups/tty-cards-<UTC stamp>.tar`: the database
(`pg_dump` custom format, taken as the superuser over the db container's socket)
and the `ssh-keys` volume, the host key every returning player's `known_hosts`
pins. It keeps the newest `BACKUP_KEEP` archives and, with `BACKUP_REMOTE` set,
copies each one off the host through the pinned `rclone` image and keeps the same
number there. A bucket with versioning on keeps what the script deletes: turn that off or add
a lifecycle rule that expires old versions, or deleted accounts outlive the 14 days the
policy promises. On Backblaze B2 the script deletes for good by itself.

| Variable | Default | |
|---|---|---|
| `BACKUP_DIR` | `backups` | relative to the repo root |
| `BACKUP_KEEP` | `14` | archives kept, here and remotely |
| `BACKUP_REMOTE` | unset | an rclone `remote:path`; unset means no off-host copy |
| `RCLONE_CONFIG` | `~/.config/rclone/rclone.conf` | |
| `BACKUP_ALLOW_PLAINTEXT` | unset | `1` uploads to a remote that is not `crypt` |
| `DRILL_MIN_USERS` | `1` | the drill fails with fewer `users` rows |

An archive on the database's disk is not a backup of it, and an archive is the
whole user base plus the host's private key: make the remote an rclone `crypt`
remote over the storage you use (`rclone config`: first the storage remote, then a
`crypt` remote wrapping a path on it; keep the crypt passwords somewhere other than
this host). The script asks rclone for the type of the remote `BACKUP_REMOTE` names. If that
is not `crypt` it uploads nothing and fails, so the timer's alert fires; the local archive is
kept. An `alias` over a `crypt` remote counts as not encrypted: name the `crypt` remote itself,
or set `BACKUP_ALLOW_PLAINTEXT=1`.

```bash
make backup                                        # ./scripts/backup.sh
make restore-drill                                 # newest archive, throwaway container
make restore BACKUP=backups/tty-cards-<stamp>.tar  # replaces the live database and key
```

`scripts/restore-drill.sh` restores an archive into a throwaway Postgres (the db
service's image, no network) as a role that is not a superuser, the way the real
restore does, and fails unless the dump restores cleanly with every table owned by
that role, `schema_migrations` is clean and no newer than the checkout, `users` has
rows and the archive holds the host key, whose fingerprint it prints. It needs
`ssh-keygen` on the host.

`scripts/restore.sh` is the real thing, on a fresh host or a running one: it stops
the backend, restores the dump into a new database owned by `tty_cards` beside the
live one, swaps it in only once that succeeds, puts the key back and starts the
stack, whose `migrate` then applies any newer migrations. On a new host: clone,
write `.env`, copy the archive over and run `scripts/restore.sh` before the first
`up`.

### What a restore cannot do

**Keep an account deleted, once the live database is gone.** A player who deleted their
account since the archive was made is in the archive. While the database being replaced
can still be read, `restore.sh` reads the deleted accounts from it, deletes them again in
the restored copy before the swap, and prints how many. It has nothing to read, and says
so, on a new host. Those accounts are back, nobody can say which they are, and that is
what the privacy policy tells players.

If the database is there but cannot be read, `restore.sh` stops with the backend down and
nothing replaced. Repair it, or give up on it: `--lose-erasures` restores without the
list. If `db` does not start at all, `docker compose rm -sf db && docker volume rm
tty-cards_db-data` turns the host into a new one; that deletes the old data for good, so
copy the volume first.

To delete an account by hand, for a player who writes in:

```sh
{ echo "BEGIN; CREATE TEMP TABLE erased ON COMMIT DROP AS SELECT id FROM users WHERE username = '<name>';"
  cat scripts/erase-accounts.sql; echo 'COMMIT;'; } |
  docker compose exec -T db psql -v ON_ERROR_STOP=1 -U tty_cards -d tty_cards
```

**Undo a break-in.** The dump is loaded as `tty_cards`, so code hidden in it runs with
that role's rights and no more. Everything else in an archive is as the intruder left it: a
backend they controlled could add their key to any account, change ratings, or leave
triggers and functions that a restore brings back. So:

- restore an archive from before the break-in, not the newest one;
- count the deletions first, because the intruder could write that list too
  (`docker compose exec db psql -U tty_cards -d tty_cards -c "SELECT count(*) FROM users WHERE username LIKE 'deleted%'"`),
  and use `--lose-erasures` if the number is not believable;
- change the ssh host key, which the backend and every archive held, and publish the new
  fingerprint, since every player will be warned:
  `docker compose rm -sf backend && docker volume rm tty-cards_ssh-keys && docker compose up -d`;
- rotate the database password (below), and rebuild the host if more than the backend's
  container was reached.

The scripts use plain `docker compose`, so `COMPOSE_PROJECT_NAME`, `COMPOSE_FILE`
and `COMPOSE_ENV_FILES` point them at another project.

Schedule both from the repo root as the user that runs Docker, with a systemd timer
that raises an alert when either fails. `/etc/systemd/system/tty-cards-backup.service`:

```ini
[Unit]
OnFailure=tty-cards-alert@%n.service

[Service]
Type=oneshot
User=deploy
WorkingDirectory=/srv/tty-cards
Environment=BACKUP_REMOTE=b2crypt:tty-cards
ExecStart=/srv/tty-cards/scripts/backup.sh
ExecStartPost=/srv/tty-cards/scripts/restore-drill.sh
```

`/etc/systemd/system/tty-cards-backup.timer`:

```ini
[Timer]
OnCalendar=*-*-* 03:30:00
Persistent=true

[Install]
WantedBy=timers.target
```

`/etc/systemd/system/tty-cards-alert@.service`, which hands the failure to
Alertmanager and so to Telegram:

```ini
[Service]
Type=oneshot
User=deploy
WorkingDirectory=/srv/tty-cards
ExecStart=/usr/bin/docker compose exec -T alertmanager amtool --alertmanager.url=http://127.0.0.1:9093 alert add BackupFailed severity=page unit=%i
```

`sudo systemctl daemon-reload && sudo systemctl enable --now tty-cards-backup.timer`.
Test the alert path once with `sudo systemctl start tty-cards-alert@test.service`.
Replace `deploy` with your user, `root` where root owns the checkout. Do not drop the line:
without `User=` systemd sets no `HOME`, and that is where the script looks for the rclone config.

## The application's database role

The backend and `migrate` log in as `tty_cards`, which owns the application
database and is not a superuser. `postgres`, the bootstrap superuser, has no
password and is refused over TCP by `pg_hba.conf`; the backup and restore scripts
reach it over the socket inside the db container. A compromised backend therefore
holds the game's data, not the database server.

`internal/config/postgres/init-app-role.sh` creates the role, gives it
`DB_PASSWORD`, hands it the database and every table in `public`, and clears the
superuser's password. The postgres image runs it only when it creates the data
directory. A data directory made before this change still has the backend logging
in as `postgres` (`.env`'s old `DB_USER`); move it over once, after a backup:

```sh
./scripts/backup.sh
git pull
docker compose up -d db
docker compose exec db /docker-entrypoint-initdb.d/init-app-role.sh
docker compose up -d --build
docker compose exec db psql -XAt -U postgres -d tty_cards \
  -c "SELECT usename, (SELECT rolsuper FROM pg_roles WHERE rolname = usename) FROM pg_stat_activity WHERE datname = current_database() AND usename <> 'postgres'"
```

The last line should show `tty_cards|f`. The script is idempotent. It assumes the
existing superuser is named `postgres`, the `.env.example` default. If `.env` had
another `DB_USER`, create `postgres` first
(`docker compose exec db psql -U <that name> -d tty_cards -c 'CREATE ROLE postgres SUPERUSER LOGIN'`),
and once the backend runs as `tty_cards` drop the old role as `postgres`:
`REASSIGN OWNED BY <that name> TO tty_cards; DROP OWNED BY <that name>; DROP ROLE <that name>`.
Remove `DB_USER` from `.env`: compose no longer reads it.

## Rotating the database password

```sh
docker compose exec db psql -U postgres -d tty_cards   # then: \password tty_cards
```

`\password` sends only the hash, so the new password is not in a log or `argv`.
Then put the same password in `.env` as `DB_PASSWORD` and `docker compose up -d`,
which recreates `db`, `migrate` and the backend with it (players see a backend
restart, below). Between the `ALTER` and the `up`, new database connections fail;
existing ones stay up.

## Rotating the Grafana password

`GRAFANA_ADMIN_PASSWORD` is read only when the `grafana-data` volume is first created.
After that:

```sh
read -rs new     # type it; it stays out of the shell history and of ps
printf '%s' "$new" | docker compose exec -T grafana \
  grafana cli admin reset-admin-password --password-from-stdin
```

then put the same value in `.env`, so a rebuilt volume gets it too.

## Upgrading

```sh
./scripts/deploy.sh
```

In order, stopping at the first failure:

1. `./scripts/backup.sh`.
2. `git pull --ff-only`.
3. Builds the image and runs `migrate` on its own, while the old backend still serves.
4. Writes `SERVICE_VERSION` into `.env` and runs `docker compose up -d`, which replaces
   every container whose image or `compose.yaml` entry changed.
5. Restarts each service whose mounted config file is newer than its container. A
   single-file bind mount keeps showing the old file to a running container until it
   restarts (`git pull` replaces the file, and the container still holds the old one),
   and `up` does not notice a changed file:

   | Service | Mounts |
   |---|---|
   | `proxy` | `internal/config/nginx.conf` |
   | `db` | `internal/config/postgres/pg_hba.conf` (and `init-app-role.sh`, read only at init) |
   | `certbot` | `internal/config/certbot/renew.sh` |
   | `alloy` | `internal/config/alloy/config.alloy` |
   | `loki` | `internal/config/loki/loki.yaml` |
   | `tempo` | `internal/config/tempo/tempo.yaml` |
   | `prometheus` | `internal/config/prometheus/{prometheus.yml,alerts.yml,alerts-pipeline.yml}` |
   | `alertmanager` | `internal/config/alertmanager/alertmanager.yml` |
   | `grafana` | `internal/config/grafana/provisioning/{datasources,dashboards}`, `internal/config/grafana/dashboards` (directories: new dashboards appear, changed provisioning needs a restart) |
   | `migrate` | `internal/db/migrations` (a directory, read at each run) |

6. Waits for the backend and the proxy to be healthy, and exits non-zero if they are not.

A deploy that failed half way is finished by the next run. With nothing new to deploy it
takes a backup and restarts nothing.

What players see:

- **`proxy` restarts** (an nginx image bump or `nginx.conf` change) drop every SSH
  session at once. Do them when few are playing.
- **A backend restart** (any code change) refuses new games at once, gives sessions
  up to 30 s to end, then shows every player "The server is restarting. Please
  reconnect in a moment." Matches still unfinished are recorded without a rating
  change. The new backend accepts sessions as soon as it is healthy.
- **A db restart** (`pg_hba.conf`, a Postgres image bump) makes the backend's
  database calls fail for a few seconds; sessions stay up. Matches that end
  meanwhile are written once it is back, if that takes under 15 seconds; after that
  they are lost.
- Sidecar restarts are invisible to players.

**A failed migration.** `deploy.sh` stops there, and the old backend keeps running
against the schema as the failed migration left it. Do not run `docker compose up -d`
until it is fixed: compose removes the old backend before it runs `migrate`, so the game
would go down and stay down. The error is in the deploy's own output. `migrate` sends a
file to Postgres in one piece, so a failure undoes the whole file (unless it holds a
`COMMIT` of its own) and leaves only `schema_migrations` marked dirty at that version.
Either force the previous version, which clears the mark:

```sh
docker compose run --rm migrate -path=/migrations \
  "-database=postgres://tty_cards@db:5432/tty_cards?sslmode=require" force <previous version>
```

then fix the migration and deploy again; or go back to the backup step 1 took:
`git checkout <previous commit>`, `make restore BACKUP=backups/tty-cards-<stamp>.tar`.

**Image pins.** Every image in `compose.yaml` is pinned by tag and digest, and
Dependabot moves them. The Postgres image is pinned twice: `compose.yaml`'s `db`
service and `postgresImage` in `internal/testutil/db.go`, which CI requires to be
equal, so a Postgres bump changes both in one pull request. The same goes for the
Go image in `cmd/server/Dockerfile` and the version in `go.mod`.
