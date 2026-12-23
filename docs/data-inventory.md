# Data inventory

What this deployment collects about a person, where each item lives, and for how
long. Written for whoever drafts the privacy notice: every claim below cites the file
that makes it true, so it can be re-checked rather than believed.

Scope: the SSH game server (`cmd/server`), its stats API (`internal/httpapi`), the
observability stack (`compose.yaml` + `internal/config/`), and the marketing site
(`web/`). Accurate as of the tree this file is committed in.

## 1. Stored indefinitely: the database

One Postgres instance, `db` in `compose.yaml`, on an internal network with no
published port. Schema is `internal/db/migrations/`.

| Table.column | What it is | Why it exists |
|---|---|---|
| `users.username` | chosen names are 2-16 chars (`db.ValidateUsername`; the table's own check allows 1), `[A-Za-z0-9_]`, unique case-insensitively (`idx_users_username_lower`; the display case is kept), **publicly displayed** on the in-game leaderboard and on the website. After erasure it reads `deleted_` plus 32 hex digits of the UUID (`db.AnonymisedUsername`, 40 chars), pinned to that row's id by `username_valid` | identity |
| `users.id` | UUIDv7 primary key (`uuidv7()`); **this is also the `player_id` that appears in logs** (`internal/lobby/player.go`). Time-ordered, not a sequence. | joins |
| `users.last_seen_at` | last connection timestamp | activity |
| `users.created_at` / `updated_at` / `deleted_at` | account lifecycle; `deleted_at` is a GORM **soft** delete | lifecycle |
| `public_keys.fingerprint` | `SHA256:…` of the player's SSH public key, `NOT NULL UNIQUE` | the credential; the only thing authentication matches on |
| `public_keys.last_used_at` | last login timestamp | activity |
| `public_keys.name` | always the literal `"auto-generated key"` | nothing |
| `rankings.{user_id,game_id,elo,matches_played}` | per-game skill and volume | leaderboard, matchmaking |
| `matches.{game_id,ranked,created_at}` | one row per finished game | history |
| `match_participants.{match_id,user_id,placement,elo_delta}` | who played, where they placed | history |

Two things to say plainly in a notice:

- **The fingerprint is a cross-service correlator.** It is a hash, not the key, and
  the raw public key is never stored: `internal/ssh/auth.go` turns it into a digest
  at the door and the repository interface (`internal/db/repository.go`) only accepts
  a string. But the same SSH key is usually the one on GitHub, so the fingerprint is
  stable and linkable across services. It is authentication data, not a pseudonym.
- **`matches` + `match_participants` is a social graph.** Joined on `created_at` it
  answers who played with whom and when.

**Retention: none is configured.** Account rows, keys and ratings have no expiry.
They go when the account is erased. Match history is kept, anonymised: other
players at those tables still have a name to resolve.

**Erasure: `db.Profiles.DeleteAccount(ctx, userID)`**, implemented by
`eraseUser` in `internal/repository/user.go`, one transaction. Reached from the
Profile screen with `x` and a typed `DELETE`; refused while the player is seated at a
table, and the session ends afterwards. Once confirmed it runs detached from the
session (`context.WithoutCancel`, bounded by the request timeout), so closing the
terminal mid-request does not roll it back.

| Row | What happens | Why |
|---|---|---|
| `public_keys` | **hard**-deleted (`Unscoped`) | the fingerprint column is unique, so a soft-deleted row would lock the person out of ever registering again. With the keys gone, nothing can authenticate as the account |
| `rankings` | **hard**-deleted (`Unscoped`) | a soft-deleted ranking still holds the `(user_id, game_id)` primary key |
| `users` | **kept, anonymised**: `username` -> `db.AnonymisedUsername(userID)` (`deleted_` + 32 hex), `last_seen_at` -> NULL | it is the parent of `match_participants` rows belonging to *other* players, whose history has to keep resolving to a name |
| `match_participants` | untouched | same reason; the erased player shows as `deleted_` plus hex |

Two details a notice should state plainly: erasure is **not** reversible and does not
remove the person from other players' match history, only their name from it; and the
leaderboard cache is cleared wholesale on deletion (and after every ranked write), because its 5-minute TTL would
otherwise be five more minutes of an erased name on screen.

A ranking is never re-created for an erased account. The erasure takes the same
per-seat advisory lock a ranked finalize holds, and a finalize that ran alongside it
skips the anonymised seat (`unerasedSeats`, `internal/repository/match_rating.go`): that
seat's participant row is written with a delta of 0 and no ranking. The cache also
carries a generation the erasure bumps, so a leaderboard read that started before it
cannot store the erased name again. The `users` update is `Unscoped`, so an account an
operator soft-deleted is anonymised too.

## 2. Processed transiently, never written to disk

| Item | Where | Lifetime |
|---|---|---|
| Client IP, as a rate-limit key | `internal/ratelimit`: an in-memory map, IPv6 collapsed to its /64 by `NetKey`, and to its /48 by `WideKey` for the wide registration budget and the once-a-minute auth-refusal warning (IPv4 stays the address in both) | one window: 1s for SSH auth, 1 minute for the refusal warning, **1 hour for new-account registration** (`REGISTRATION_WINDOW`, `internal/config/config.go`), 60s for the API. Swept every 64 calls, capped at 10 000 keys |
| Client IP, from the PROXY protocol header | `cmd/server` -> `github.com/pires/go-proxyproto` | the TCP connection |
| Client IP, from `X-Forwarded-For` | `internal/httpapi` `clientIPFunc`, only when `API_TRUST_PROXY=true`, and with `PROXY_TRUSTED_CIDRS` set only from a peer inside it | the request |

Nothing here is persisted or exported. The limiter's map is the whole of it.

## 3. Reaches the observability stack

Everything below is on the compose networks; none of these services publishes a
port (`docker compose config`: only `proxy` 22/80/443 and Grafana on `127.0.0.1:3000`).

### Logs -> Loki. **14 days** (`internal/config/loki/loki.yaml`, `retention_period: 336h`, compactor retention enabled)

Two sources reach Loki:

1. **The application**, via `slog` -> the OTLP bridge (`cmd/server/logging.go` installs a
   MultiHandler: JSON to stderr *and* `otelslog`) -> Alloy -> Loki's OTLP endpoint. The
   stderr copy is dropped in Alloy (`internal/config/alloy/config.alloy`, `stage.drop`)
   so structured records are not stored twice. Only `service_name` and
   `deployment_environment_name` are index labels (`otlp_config` in
   `internal/config/loki/loki.yaml`); every record attribute below, and `trace_id`, is
   structured metadata on the line, kept and searchable for the same 14 days, never
   an index label.
2. **Container stdout/stderr** for everything that has no OTLP copy: panic dumps, a
   failed telemetry export, Postgres, nginx.

Database statements are logged only when slow (over 200ms, at WARN; `ENV=development`
logs every one at INFO) and only if they succeeded, as parameterised SQL with **no bound values**: GORM would otherwise inline
them, and they include fingerprints and usernames (`gormLogger.ParamsFilter`,
`internal/repository/connect.go`). A failed query is logged once, by its caller, not
by GORM as well.

Personal data in those logs today:

- **Client network** under `client_net`, at **INFO on every connect and every
  disconnect**: `internal/ssh/lifecycle.go` (`clientNet` in `internal/ssh/authlimit.go`,
  which is `ratelimit.NetKey` with `"unknown"` as the fallback). This is a complete
  connection log of the user base with durations, but at /64 granularity for IPv6 and full-address granularity for IPv4,
  where a single address is already what a household shares. Also at INFO when a
  connection or a channel is hung up on (no session, no shell request, no output taken,
  or no answer: `channel.go`, `keepalive.go`), and at WARN when a session sends too much
  input (`program.go`).
- **Full `remote_addr` on WARN and ERROR only**: an unkeyable address, a rate-limit
  rejection (an auth flood, refused session starts and refused session channels each log
  the first per /48 a minute at WARN and the rest at DEBUG, which the default
  `LOG_LEVEL=INFO` does not record; the auth line also has the connection's
  `session_id`), a session whose state was already gone, a panic. Abuse investigation
  keeps what it needs; the routine path does not.
- **`client_version`** on the connect and disconnect lines: the SSH client string, a weak
  fingerprinting signal.
- **`player_id` = `users.id`**, at INFO and above: `internal/lobby/disconnect.go`
  (disconnect, grace, resume), `internal/game/turnclock.go` (a seat taken for idling, a
  failed automatic move), `internal/game/engine.go` (a rules error),
  `internal/tui/views/gameview/session.go` and `internal/tui/views/lobbyview/lobby.go` (a
  lost event feed). The per-hand summaries carry the same id under other names:
  `shooter` and the map keys of `hand_points` and `totals` in
  `internal/game/hearts/trick.go`, `knocker` and `winner` in
  `internal/game/ginrummy/settle.go`.
- **`player_ids`, every account at one table**, on two lines. At INFO when a ranked match
  has a pair past the 24-hour cap (`internal/repository/match_rating.go`), to look into rating
  farming. At WARN or ERROR, with the reason the game ended, when a finished match could not be
  recorded (`internal/lobby/finalize.go`), so the operator can tell whose result is
  missing and put it right.
- **Lobby codes** under `lobby`: `internal/lobby/finalize.go`, and every line the engine
  and the rules write about a table, whose logger carries the code
  (`internal/lobby/lobby.go`). It is a live join code for a private room, which is a
  secret more than it is personal data.
- **Not logged anywhere: the SSH fingerprint and the username.** `internal/ssh/auth.go`
  logs neither, including on its failure paths. Postgres would: when two first logins
  race, its unique violation quotes the value they collided on in a `DETAIL` line, so
  `compose.yaml` runs it with `log_error_verbosity=terse`, which drops that line (CI
  asserts it).

nginx's access logs carry no address: `internal/config/nginx.conf` sets a
`log_format privacy` that omits `$remote_addr` and the User-Agent (the compiled-in
default was `combined`, which has both), and the `stream` block states
`access_log off`. Its **error log** does name the client on every line
(`client: 203.0.113.7`). It goes to stderr at `error` and above only (`error_log stderr
error`); the `limit_*` rejections, the one high-volume source of such lines, are
logged at `warn`, below that threshold; and Alloy rewrites the `client:` field on the
proxy's lines to `redacted` before they reach Loki (`stage.replace`,
`internal/config/alloy/config.alloy`). What is left is which upstream failed and how.

### Traces -> Tempo. **48 hours** (`internal/config/tempo/tempo.yaml`, `block_retention: 48h`)

Deliberately the shortest retention here, because Tempo used to hold the strongest
link in the system: the `ssh.session` span carried the client address and the username
together, so a trace joined an IP to an account to a session duration. **It no longer
carries the address, but the two can still be joined:** the connect and disconnect lines
in Loki carry `client_net` and the `trace_id` of that same span, and Grafana links one to
the other. The span no longer carries the username either; what is left is that a line
with a `player_id` and the same `trace_id` ties a network to an account id for the logs'
14 days. `startSession` (`internal/ssh/lifecycle.go`) sets only `client_version` and the
terminal size, and a test holds the span to that.

What remains: `user_id` on repository spans
(`internal/repository/user.go`, including `db.DeleteAccount`). Every span is sampled
(`internal/observability/otelsetup/otelsetup.go`); the resource names the service
(`tty-cards-server`), its version, `deployment.environment.name` and the SDK's own
name and version. It has no host name and no `service.instance.id`.

**The stats API makes no spans of its own and ignores incoming trace context**
(`internal/httpapi/httpapi.go`: `otelhttp` runs with a noop tracer provider and an
empty propagator). Every website visitor polls it, and a span per request put each
visitor's address and User-Agent into Tempo; a visitor's `traceparent` header used to
be honoured, so Tempo stored a trace under an id the visitor chose. What is left on
this path is exactly one span, `db.BestPlayers`, around the leaderboard query a cache
miss runs (`fetchBestPlayers`, `internal/repository/user.go`): at most once per
5-minute cache TTL per game, a root span with no parent, carrying only `limit` and
`rows`, with no address, header or anything else from the request. A cache hit, which is
nearly every poll, makes no span. `internal/httpapi/telemetry_test.go`
(`TestNewServer_ProducesNoSpans`, `TestNewServer_IgnoresAVisitorsTraceContext`) and
`internal/repository/telemetry_integration_test.go`
(`TestUserRepository_BestPlayersSpansOnlyTheQuery`) assert it.

### Metrics -> Prometheus. **30 days** (`compose.yaml`, `--storage.tsdb.retention.time=30d`, plus an 8GB size cap)

**No personal data**, and that is enforced rather than asserted:
`internal/observability/metrics_test.go` collects every instrument and fails if any
attribute key is outside `{outcome, limiter, game_type, ranked, reason, stream}`
(the connection-pool gauges, `ttycards.db.pool.*`, carry none).
otelhttp's `http.server.*` metrics for the stats API get the same treatment in
`internal/httpapi/telemetry_test.go`: only the method, status, route, scheme and
protocol keys and `server.address`, which `otelhttp.WithServerName("stats-api:80")`
pins to `stats-api` rather than the client's `Host` header, with no `server.port`
series from it either. Alloy's host exporter adds machine metrics only.

### Docker's own log files

`compose.yaml` caps every container at 3 × 10 MB of JSON (`x-logging`). That is a size
bound, not a time bound: a session costs the backend about 500 bytes there, so 30 MB is
some 60,000 sessions, and on a quiet server the oldest lines, client networks included,
outlive Loki's 14 days. The privacy policy says so.

## 4. The website

`web/` is a static Astro site on GitHub Pages behind Cloudflare.

- **No cookies, no localStorage, no analytics or tracking script of any kind**: no
  Google Analytics, Plausible, Umami, Fathom, Sentry, PostHog, Matomo, Clarity or
  Hotjar. Dependencies are build-time only.
- **No third-party fonts or CDN**: `web/src/styles/global.css` uses a local system
  font stack; icons and images are self-hosted.
- **Exactly one external origin at runtime**: `https://tty.cards/api`.
  `web/src/components/LiveStats.astro` fetches `/v1/stats` and
  `/v1/leaderboard?limit=5` (GET, no credentials) lazily on scroll, then every 30s
  while the tab is visible.
- Consequences to state anyway: that fetch sends the visitor's IP to our API on a 30s
  cadence (used only as a rate-limit key, §2), the leaderboard response contains
  **usernames**, and GitHub Pages and Cloudflare see visitor IPs under their own
  policies regardless of anything in this repo.

## 5. What the public API exposes

`internal/httpapi` is read-only, unauthenticated, and returns only what any player
already sees in the TUI: aggregate counts (`/v1/stats`) and the top of the leaderboard:
rank, username, game, Elo (`/v1/leaderboard`, `limit` 1-200, default 5). No
per-user endpoint, no writes, no auth.

## 6. Retention, in one table

| Data | Store | Kept | Set in |
|---|---|---|---|
| Account, keys, ratings | Postgres | until erasure | no expiry job exists; erasure is §1 |
| Match history | Postgres | kept, anonymised on erasure | `match_participants` is not deleted |
| Application and container logs | Loki | **14 days** | `internal/config/loki/loki.yaml` (`retention_period: 336h`, compactor retention on) |
| Traces | Tempo | **48 hours** | `internal/config/tempo/tempo.yaml` (`block_retention: 48h`) |
| Alert state (labels and annotations, no personal data) | Alertmanager `alertmanager-data` volume | **5 days** (its `--data.retention` default) | `compose.yaml` |
| Log read positions, metrics not yet written | Alloy `alloy-data` volume | until delivered; the WAL is truncated within hours | `compose.yaml` (`--storage.path`) |
| Metrics | Prometheus | **30 days**, 8 GB cap | `compose.yaml` (`--storage.tsdb.retention.time=30d`) |
| Container stdout on disk | Docker json-file | 3 × 10 MB, size-bound not time-bound | `compose.yaml` `x-logging` |
| Backups: the whole database and the SSH host key (optional) | the host's `backups/`, and an off-host rclone remote when `BACKUP_REMOTE` is set | **the newest `BACKUP_KEEP` (14) archives**, in both places. That is a count, so the age depends on the schedule; written `0600` (`umask 077`), never in the image build context. An erased account survives in older archives until they age out; a restore erases it again only while the database it replaces can be read (`scripts/restore.sh`, `operations.md`) | `scripts/backup.sh`, `.dockerignore` |
| Rate-limit counters | process memory | one window (1s SSH auth, 1 min refusal warning, 1h registration, 60s API) | `internal/ratelimit` |
| Live session and table state | process memory | until disconnect / match end | - |

## 7. Known gaps, for whoever picks them up

1. **`player_id` (= `users.id`) at INFO across lobby, engine, rules and repository
   logs**, for 14 days. It survives account deletion, because the `users` row does. Correlating it
   back to a person needs database access, so this is a lower-grade identifier than
   what was here before, but it is still one. (lobby / game / repository)
2. **Lobby codes at INFO**: the table logger made in `internal/lobby/lobby.go`, and
   `finalize.go` at WARN and above. A live join code for a private room is a secret more
   than it is personal data. (lobby)
