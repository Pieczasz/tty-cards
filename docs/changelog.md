# Changelog

Notable changes, in terms a player or an operator would care about. Format loosely
follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/). There are no
tagged releases yet; `main` is what runs.

## [Unreleased]

A hardening pass across rating, payouts, sessions, the deployment and the UI.
Most of it is invisible when everything goes right, which is exactly why it went
unnoticed for so long.

### Added

- **Delete your own account.** Profile -> `x` -> type `DELETE`. Your SSH keys and
  your ratings are erased outright; your username becomes `deleted_` plus the hex
  of your account id so the other players at your old tables keep a readable match
  history. Refused while you are seated at a table, and the session ends once it
  is done. Closing the terminal after confirming does not cancel it.
- **A separate limit on new accounts**: 5 per hour per client network by
  default, set with `REGISTRATION_LIMIT` and `REGISTRATION_WINDOW`. Playing on an
  existing account never touches that budget, and neither does a name that fails
  validation. `make loadtest` needs the limit raised on the server under test.
- **esc asks before you forfeit.** Mid-game, esc shows "Leave and forfeit this
  game?" and only `y` leaves; any other key keeps you playing. One stray esc used
  to cost a ranked match. After the game, esc and enter go back to the lobby as
  before.
- **`PROXY_TRUSTED_CIDRS`** (operators). A comma-separated list of the networks
  the proxy sits on: a PROXY header is honored only from them and any other
  connection is refused, and the stats API believes `X-Forwarded-For` only from
  them. Compose sets it to the new `edge` network's subnets. Empty keeps the old
  behaviour in development only; anywhere else it fails the boot while either
  trust is on. One malformed entry fails the boot, and so does an IPv4-mapped
  one (`::ffff:0.0.0.0/96` read as the whole IPv4 internet on the ssh listener
  and as nothing on the stats API): write the IPv4 network.
- **IPv6 players get their own rate-limit bucket** (operators). nginx and the
  backend sit on an IPv6-enabled `edge` network and nginx listens on both
  families; before, every IPv6 player arrived from the Docker gateway and shared
  one limit. The host's Docker needs IPv6 enabled for user networks.
- **Explicit data retention.** Logs 14 days, traces 48 hours, metrics 30 days. It
  used to be "until the disk fills".
- Terms of Service and a Privacy Policy, on the site
  (`web/src/legal/`).
- A security policy with a private disclosure channel (`docs/SECURITY.md`).

### Documentation

- **The website says how to join for the first time.** Pick a name, make an ssh key if you have
  none, and send friends the lobby code. The link preview image names all five games.
- **The website matches the game and holds still.** Uno cards show a color and a number, the live
  panel keeps its height and says what it counts, and code in blog posts scrolls on a phone.
- **Every document except `README.md`, `LICENSE`, `CLAUDE.md` and `AGENTS.md` now
  lives in [`docs/`](README.md)**, with `docs/README.md` as the index.
  `ARCHITECTURE.md` is `docs/architecture.md`, `ONBOARDING.md` is
  `docs/onboarding.md`, `CHANGELOG.md` is `docs/changelog.md`, and
  `internal/observability/DATA.md` is `docs/data-inventory.md`.
  The published privacy policy and terms are `web/src/legal/`.
  `docs/CONTRIBUTING.md` and `docs/SECURITY.md` keep their upper-case names so
  GitHub's own UI still links them.
- **New: [`docs/decisions.md`](decisions.md)**: the policies a later change
  has to keep, from "one mutex per engine" to the rating and proxy rules.
- `docs/architecture.md` is the canonical design document and is readable top to
  bottom by someone who has never seen the code. `docs/onboarding.md` keeps the
  product story, the annotated tree and local development, and links out for
  everything else instead of repeating it.

### Changed: identity

- **Account ids are UUIDv7.** Postgres 18 generates them with `uuidv7()`; the
  Go side uses the stdlib `uuid` package.
- **Usernames are unique regardless of case.** Once `Alice` exists, `alice` is
  taken; your name keeps the case you chose (`idx_users_username_lower`).
- **Registration tells you why a name is invalid** (too long, a character that
  is not allowed) instead of a generic refusal, and checking it no longer spends
  one of your network's new-account slots. A *taken* name still gets the same
  answer as any other refusal.

### Changed: ratings and payouts

- **A match that ends while Postgres restarts is no longer lost.** The write is
  repeated until its 15-second deadline, and never once COMMIT was sent, so it
  cannot be recorded twice.
- **An eliminated poker player keeps the place they went out in**, whether they
  stay to watch or leave. Leaving used to drop them below everyone who stayed.
  Leaving with chips, or all-in with the hand still open, is a forfeit as before.
- **An interrupted match has no winner in the history.** A Hearts match cut short
  by a leave showed "1st place" for whoever was ahead; it is now "unfinished".
  Rows written before this keep their old place.
- **Poker's rules refuse a fold when checking is free**. Before, only its key bar did.
- **Every seat is rated against every other seat.** A multi-seat result used to
  pay only neighbours in the finish order, so finishing higher could cost rating.
  Now an even 4-seat table pays about +16 / +5 / -5 / -16. Two-seat results are
  unchanged.
- **Leaving a ranked match never raises your rating.** Each leaver pays every seat
  that stayed, and leavers exchange nothing among themselves.
- **The three-a-day cap silences only the pair that hit it.** Everyone else at the
  table is rated as normal, and a pair is paid again once its rated matches age
  out of 24 hours.
- **A new account is provisional for its first 72 hours** as well as its first 5
  ranked results.
- **Poker: a chopped pot splits evenly** (one odd chip per pot, not one per folded
  player's contribution level); a seat that already covers every opponent is no
  longer asked to act; equal stacks at the end of a match share a place.
- **Gin: a knock scores the same whatever order the knocker's cards are in.**
- **Quitting no longer helps.** A player who leaves mid-match now ranks strictly
  below everyone still at the table, and can never tie with them.
- **Tables nobody finished are not rated.** If every seat leaves, the match is
  recorded as history with no Elo change; standings for an abandoned table are
  just reverse leave order, and rating that paid the last person to quit.
- **The new-account rule is now per opponent, not per table.** A brand-new
  account (fewer than 5 ranked matches, or under 72 hours old) still pays nothing to an established
  player, but the established player can still *lose* to one. Previously an alt
  at the table froze the whole result, which turned an anti-farm rule into a
  shield.
- **The anti-farm cap counts pairs of players, across all five games.** The same
  two accounts stop moving each other's rating after three ranked matches in 24
  hours, whatever game they switch to, and whoever else they seat alongside
  themselves. The old cap counted exact player sets, so rotating a third account
  through the table reset it.
- **Poker pays out correctly in five situations it previously did not:**
  - everyone folds to a bet nobody called: the uncalled part comes back;
  - an orphaned side pot no longer disappears;
  - you can no longer raise more than any opponent can call (the raise is
    refused, rather than staged and handed straight back at showdown);
  - a big blind too short to post in full no longer drags the opening bet, and
    the first legal raise, below a full blind;
  - a tripwire logs loudly if a hand ever finishes with chips unaccounted for.
- **Gin rummy defenders get the arrangement they are owed.** The defender's hand
  is now split for the lowest deadwood *after* laying off, which can be the
  difference between a loss and an undercut.
- **Hearts counts the live hand once** in the standings of a match that ended
  mid-hand, where it used to count it twice or leave it out.
- **Uno gives the last player standing their forfeit win**, including on a
  reversed table where it used to be swallowed.
- **A Hearts match cut short by a leave only costs the leaver.** Hearts cannot
  go on three-handed, so one seat leaving ends it for everyone. It used to count
  as a full rated result, which let a friend quit on cue to lock in the leader's
  win. Now the players still seated keep their rating and their match count, and
  the leaver still takes their loss (never a gain).
- **Poker fold-outs pay like a showdown.** When everyone else folds or leaves,
  only the one slice nobody matched goes back; the rest, folders' chips included,
  goes to the winner. A player who called and then folded used to get part of it
  back.
- **Leaving a poker hand forfeits everything you put in.** Leaving folds, and the
  uncalled part of your bet now goes to the pot's winner instead of back to your
  departed stack: a big blind who walks out before the small blind acts loses
  the whole 50, and a raise left on the table is won by the seat that stayed.
- **Short all-ins that add up to a full raise reopen the betting**, as the
  standard (TDA) rule has it. A player who had already acted can raise again.
- **Poker raises you can actually make.** A deep stack can put a short one
  all-in, and the raise prompt now shows the legal range, `(min X, max Y)`,
  taken from the same rule the table enforces.
- **Poker ties on chips are broken by cards only after a real showdown** between
  players still seated. A pot won face-down, or a leaver's hand, no longer splits
  a draw by cards nobody showed, and a final pot won face-down stays face-down on
  the result screen.
- **A poker player who left stays folded for the rest of the match.** They used
  to come back unfolded each hand and appear at every later showdown as an extra
  seat, showing the cards of the hand they walked out of.
- **A chopped poker pot's odd chip goes to the first winner left of the button**,
  the standard rule, so it moves round the table. It used to go to the lowest
  account id, and ids are time-ordered, so the older account took it every time;
  with stacks otherwise level, that one chip decided first and second place.
- **An erased account can never reappear on the leaderboard**, not even from a
  match that was finishing while it was deleted, and not from a leaderboard read
  that started just before.
- A game's identity in the database is now its slug, not its display name, so a
  game can be renamed without orphaning every rating attached to it. Scalar
  columns that used to scan a SQL NULL into a silent Go zero (Elo 0, game 0)
  are `NOT NULL`.
- **A forfeit's rating change shows at once.** A player who left a ranked match
  saw their old rating in every lobby they joined, and was matched by it, until
  they logged in again. The next table they sit at, and the join list, now use
  the rating the match wrote.

### Changed: sessions and security

- **Login and lobby messages say what to do next.** A taken or invalid name says to put
  another one in front of the @, a wrong code says what a code looks like, and a knock that is
  refused says how much deadwood is allowed.
- **A client that stops taking output is hung up on after 10 seconds.** Its session,
  or the refusal it was being told about, used to wait for it, and what it went on
  sending was kept.
- Refused session channels are logged once a minute per network, not once each.
- **Names that only look like a reserved one are refused too**: `adrnin`, `m0d`,
  `r00t`. Accounts that already exist keep their name.
- **Two ways around the memory limits are closed.** A client that stopped reading
  could open session channels without end, because the server waited to tell it no
  before hanging up; and data sent after a client's end-of-input was kept.
- **Terminal input is bounded per session**: about 60 messages a second (bursts to
  120) and one window resize per 100 ms. Typing and key repeat never come near it.
  Only ASCII input is read; nothing here takes anything else.
- **A stranger could run the server out of memory.** The ssh library keeps whatever
  a client sends until something reads it, about 100 MB a connection, and a few
  dozen connections were enough. Unread data past 32 KiB is now thrown away, signals are
  refused, and a connection is slowed to 32 KiB a second after its first 256 KiB.
- **Expensive key exchanges are no longer offered**: a client could ask for one after
  another and keep the CPU busy. Any OpenSSH since 6.5 connects as before; a client
  that knows only Diffie-Hellman groups, P-384 or P-521 cannot.
- **Traces no longer carry the username**, which tied it to a network by way of the logs.
- **One connection can open at most 16 session channels**, new sessions are
  limited per network before any database read, a channel that never asks for a
  shell is closed after 30 seconds, and a login gives up after 5 seconds with a
  "try again" line instead of queueing behind a busy database.
- **Holding a key no longer queues database reads**: each session runs one read at
  a time and drops superseded ones. A waiting lobby stops being exempt from the
  idle timeout after 30 minutes.
- **A match is no longer lost when every seat leaves at once** on a table of four
  or more.

- **A second connection to the same account now closes the first one.** A
  half-open TCP session used to keep you out of your own seat for the whole
  90-second reconnect window.
- **A taken username gets a fixed answer**, not the database's error text. It
  still says the name is taken: a free name would have registered, and ranked
  names are public on the leaderboard anyway. (An invalid name now says why; see
  identity above.)
- **Reconnecting while your old session is still closing is safe.** The old
  session gives up the seat and the slot in one step, so it can no longer start a
  disconnect timer on the seat your new session is playing; and a reconnect
  refused because the server is full no longer cancels the timer holding your
  seat.
- **A terminal resize can no longer wedge a connection.** Two resizes sent before
  the shell started, after the session ended, or while the session's screen was
  stuck stopped the server reading that connection for good: closing it ended
  nothing, its listener slot (and, for a live session, its account slot) never
  came back, and enough of them shut everyone out until a restart. A resize
  before the shell is now refused (the pty request already carries the size), and
  later ones never wait for the screen; a session that falls behind gets the
  latest size.
- **The displaced session's whole connection is closed**, not just its channel,
  and a connection can no longer open more session channels than the cap (or
  flood the environment) before being counted. The exception is a second session
  on the same connection, as OpenSSH's `ControlMaster` opens: only the first
  session is ended, where hanging up the connection used to drop both. Its screen
  now stops on the server too, not just its channel: one connection opening shell
  after shell used to pile up running screens, and every one of them shrank the
  screen size the server grants to all players.
- **A typo in `ENV` fails the boot** (operators). `ENV=prod` used to start a
  production server in development mode with every production check off. In
  production, `DB_SSLMODE` must also be `require`, `verify-ca` or `verify-full`
  for any database outside the compose network; `prefer` and `allow` can fall
  back to plaintext.
- **The stats API is no longer traced** (operators). Every website visitor polls
  it, and a trace per request put each visitor's address and browser into Tempo.
  Its request metrics remain, with a fixed server label and no client-chosen
  port.
- **nginx's error log no longer ships client addresses** (operators): it logs at
  `error` only, rate-limit refusals stay below that, and Alloy redacts the
  `client:` field. nginx now also re-resolves the backend, so recreating the
  backend container no longer strands the proxy; the HTTP side times out slow
  clients after 10 s, and answers the request limit with 429 rather than 503.
- **Idle web connections can no longer take the game down** (operators). nginx
  counted a connection on 80 or 443 only once its whole request header had arrived,
  so one address could hold thousands of half-open ones and use up the memory and
  descriptors the ssh sessions share. They are now counted when they open: 16 per
  network, 64 per IPv6 /48 and 512 per port, and one past that is closed without an
  answer. An idle web connection is closed after 10 s instead of 75.
- **Grafana answers only to `http://localhost:3000`** (operators), which stops a
  DNS-rebinding page from reaching it through your tunnel.
- **Alloy no longer mounts the Docker socket** (operators); it reads container
  logs through a GET-only socket proxy on a network of its own. Every service
  runs with `no-new-privileges`, every image is pinned by digest, and CI actions
  are pinned by commit with a read-only token.
- **Backups are private and atomic** (operators). `scripts/backup.sh` writes
  each dump readable by its owner only, never leaves a half-written file that
  looks like a good backup, and reads `.env` as data instead of sourcing it.
  Compose refuses to start without `DB_PASSWORD`.
- **A crash in the UI now tells you so** instead of dropping the connection
  silently.
- **We log a lot less about you.** Connect and disconnect records keep only your
  network prefix (an IPv6 /64), not your address; nginx logs no client addresses
  at all; and the session trace no longer carries your address next to your
  username.
- Grafana is reachable only through an SSH tunnel to the host (`127.0.0.1:3000`),
  which CI now asserts; behind that gate it needs no login of its own.
- The deployment publishes only ports 22 and 80. Grafana stays on
  `127.0.0.1:3000` behind an SSH tunnel.
- nginx's connection and request limits key on the IPv6 /64, so one customer with
  a /64 no longer has 2^64 ways around them.
- **SSH sign-in has a budget per IPv6 /48 too** (operators), 16 times
  `RATE_LIMIT_CONNECTIONS`. A free tunnel is one /48 of 65,536 /64s, and each /64
  had a fresh sign-in budget of its own.
- Stats-API metrics no longer take their server label from the client's own
  `Host` header.
- A session turned away because the server is shutting down is now counted, as
  `outcome="rejected_draining"` on `ttycards.ssh.sessions` (operators).
- **A deploy no longer drops every player the instant it starts.** Each session's
  screen quit on the server's own SIGTERM or SIGINT, so the 30-second drain had
  nobody left to drain: games in progress were held for a reconnect, then
  recorded unrated, and players saw a blank screen with no notice. Sessions now
  play on through the drain and are closed with the restart notice at its end.
- **Your terminal is left usable when a deploy or a second session ends yours.**
  At the end of the drain the connection was simply cut: no restart notice, and
  the terminal stayed in the alt screen with a hidden cursor and the kitty
  keyboard mode on, so the shell's input came out garbled. A session displaced
  by a second one on the same connection lost its restore the same way. Each one
  now quits first, which puts the terminal back, and a drained one is then told
  the server is restarting. A session that cannot be reached, its client no
  longer reading, is still closed within two seconds.
- **SIGHUP drains like SIGTERM** (operators). It used to end the process at once:
  no drain, frozen screens, and the games in play missing from history. SIGQUIT
  is still Go's goroutine dump and exits without a drain.
- **A connection that opens no session is closed after 30 seconds** (operators).
  `ssh -N`, or a connection kept after its last session closed, used to hold a
  listener slot for the whole 30-minute idle timeout without being counted or
  logged. Its close is logged at info.
- **No more plain-text lines in the server log** (operators). A session cut off
  for flooding input, or interrupted, also wrote an unstructured
  `ERROR app exit with error` line that bypassed the JSON log and OTLP. The
  flood's own WARN is now the only record of it, and any other error a session's
  screen ends with is logged as JSON at ERROR.
- **`/healthz` no longer reports an outage when the prober hangs up early**
  (operators). A probe that half-closed its side, as `nc` does, got a 503 and
  left an ERROR `health check failed` line on a healthy server, as often as anyone
  asked. The database check now runs to its own 2-second bound regardless.
- The stack is sized to fit 5.5 GiB on a 12 GB / 6-core VPS, with a per-service
  limit that adds up (see the header comment in `compose.yaml`).

### Changed: configuration and metrics (operators)

- **A backup is uploaded only to an rclone `crypt` remote.** With any other `BACKUP_REMOTE`,
  `scripts/backup.sh` keeps the local archive, uploads nothing and fails.
  `BACKUP_ALLOW_PLAINTEXT=1` uploads anyway.
- A crash while answering the stats API, or in an ssh session, is logged at ERROR with its stack.
- **A whole class can play from one address.** Compose allows 40 new accounts an hour per network
  (`REGISTRATION_LIMIT` and `REGISTRATION_LIMIT_WIDE`, before 5 and 20), and nginx allows 30 ssh
  connections per network (before 8). The defaults of a bare binary have not changed.
- **New alert, `DatabaseUnreachable`**, when the backend cannot reach Postgres.
- **A match result lost to a crash raises `MatchResultLost`**, as a failed write does, and
  the log names the table, the players and how the match ended. It used to vanish.
- **A mistake in `.env` is reported by line number.** The error used to quote the line,
  password and all, into the log.
- **A failed telemetry export and a crash in the UI library reach Loki whole**, not as
  loose lines without a level.
- **A game that fails to deal after a player leaves** logs "rules error ended the table",
  not "rules panicked". Check any alert of yours that matches the old text.
- Every out-of-range setting is named at once at boot, not one per restart.
- A telemetry outage is logged once per failure to stderr as an error, at any
  `LOG_LEVEL`, and no longer feeds itself.
- A crash in a background query counts as a session panic and raises its alert; a
  client that hangs up during login is no longer logged as a database error.
- `/api/v1/leaderboard` answers 503 in time when the database hangs.
- **`restore.sh` builds the backend first**, so going back after a failed deploy no
  longer starts the new version on the old schema, and swaps the databases in one
  transaction: interrupted anywhere, there is always one whole live database.
- **Old off-site backups are really deleted on Backblaze B2**, which only hid them.
- **Point the outside monitor at `/api/v1/leaderboard`**: it fails when the database
  is down, `/api/v1/stats` does not.
- **`GoroutineGrowth` no longer fires on a healthy server.** A session runs 17 to 19
  goroutines and the alert allowed 12, so about 30 players set it off.
- **One game's leaderboard reads only that game.** With few ranked players in it,
  the query walked every rating of every game: 350-400 ms against 463,000 ratings,
  now 5 ms.
- **A backup restores as the application's role, never as the superuser.** Code
  inside a dump of a compromised backend could take over the database server.
- **Accounts deleted since a backup are deleted again when it is restored**, read
  from the live database first. On a lost disk that record is gone too.
- **`scripts/deploy.sh` migrates before it touches the running backend**, picks up
  config changes a failed deploy left behind, fails when the new version does not
  become healthy, and keeps `SERVICE_VERSION` in `.env`. A first deploy takes
  `--no-backup`.
- **Postgres errors are terse**: a unique violation no longer logs the username or
  key fingerprint it was about. The database container keeps five capabilities.
- **New alert, `CertificateExpiring`**, when renewals have failed for two weeks.
- **Alloy collects only this stack's containers.** It used to ship the logs of every
  container on the Docker host to Loki.
- **Grafana needs a login.** `GRAFANA_ADMIN_PASSWORD` in `.env` is required and
  anonymous access is off; Grafana 12 deprecates the anonymous Admin it used.
- **Everything is named `tty_cards`.** The default database is `tty_cards` (was
  `terminal_card`) and a bare server's default host key is `.tty-cards/host_key`
  (was `.wishlist/server`).
- **The backend logs in as `tty_cards`, a role that is not a superuser.** A new
  data directory gets it from `internal/config/postgres/init-app-role.sh`; an
  existing one needs the one-off in `docs/operations.md`.
- **The boot log states the environment**, as a warning when it is not
  production, and production refuses the `.env.example` placeholder password
  (which now ships empty).
- **nginx can hold its advertised sessions**: workers get 16384 file descriptors
  (they had 1024, about 500 sessions each). Every image is moved to its current
  stable release; new `OOMKill` and `HostMemoryLow` alerts; Postgres sits on an
  internal network shared only with the backend and `migrate`.
- Operations moved out of `README.md` into `docs/operations.md`, with a first-deploy
  checklist and an upgrade procedure (`scripts/deploy.sh`).

- **The `game_type` metric label is now the game's catalog slug** (`crazy_eights`,
  `poker`, `uno`, `hearts`, `gin_rummy`) on every game metric. The lobby used to
  label a game by its display name (`Crazy Eights`) and the game views by a
  lower-case spelling of their own (`crazy eights`), so every game was split
  across two series. **Update any dashboard, recording rule or alert that
  matches on a `game_type` value.**
- **`RATE_LIMIT_WINDOW`** is a Go duration (`1s`, `500ms`; default `1s`) like
  `REGISTRATION_WINDOW`.
- **Boolean variables are parsed strictly.** `PROXY_PROTOCOL` and
  `API_TRUST_PROXY` take `true`/`false`, `1`/`0` or `t`/`f`; anything else fails
  the boot. `PROXY_PROTOCOL=off` used to be read as something, and `yes` meant
  false for some variables and true for others: write `false`. OTel plaintext is
  decided by the endpoint URL scheme (`http://` vs `https://`); database
  plaintext is accepted only with `ENV=development`.
- **`ENV` is read from the process environment only.** It is settled before
  `.env` is read, so an `ENV` line in `.env` was silently ignored: `ENV=staging`
  there booted as development with every fail-closed check off, and `ENV=prod`
  there booted at all. An `ENV` line in `.env` now fails the boot. **Remove it
  from an `.env` copied from an older `.env.example` and export `ENV` instead.**
- **Every invalid variable is reported at once**, where only the first used to be, and a boot
  failure is printed once instead of twice.
- **The stats API refuses to start with a missing dependency** instead of
  serving zeros and an empty leaderboard forever.
- **An IPv6 literal `SERVER_HOST`** (`::`, say) now binds; the address used to
  be built without brackets.
- Every SQL statement is logged in development only; staging now logs like
  production (warnings and slow queries).
- A failed interrupted-match finalize now logs as `finalize interrupted match`,
  once, instead of `finalize ranked match: finalize ranked match: ...`.
- **A player's drop and reconnect lines carry their session's trace.**
  `session dropped mid-game, holding the seat` and `player reconnected inside
  the grace window` were logged under the process context, so filtering Loki by
  the session's trace_id never found them. Join-outcome metrics are recorded
  under the session too.
- **`scripts/restore.sh` no longer drops the live database first.** It restores
  into `<DB_NAME>_restore` and swaps that in only once `pg_restore` succeeds; a
  truncated or corrupt archive used to leave an empty database behind.
- **`make migrate-down` asks first and rolls back one migration** (developers).
  It ran `down -all` with no prompt against whatever `DB_DSN` named.
- **The observability sidecars drop every Linux capability** (`cap_drop: [ALL]`
  on alloy, loki, tempo, prometheus, alertmanager and grafana); alloy keeps only
  `DAC_OVERRIDE` for its data directory. CI fails any long-running service
  without it.
- **The image build context is an allowlist** (`go.mod`, `go.sum`, `cmd/`,
  `internal/`), so `.env`, secrets, backups and anything else in the checkout
  can no longer reach the Docker daemon.
- govulncheck also runs weekly on `main`, and Dependabot now updates the Go
  modules.
- `make vulncheck` runs govulncheck locally at the version CI uses; the
  govulncheck and deadcode versions live only in the `Makefile`.

### Changed: tables and lobbies

- **A dropped connection really holds the seat for 90 seconds.** Turns the server
  plays for you meanwhile no longer count as missed; the third one used to take the
  seat, sometimes half a minute after the drop, or during a restart. A link that dies
  without a word mid-game is noticed within a minute, not when TCP gives up on it. Coming back
  clears the turns missed before; make a move, and the next drop is held the same way.
- **A kicked player cannot rejoin that lobby.** They could come straight back, and
  each return cleared everyone's ready mark.
- When two of your matches are recorded at the same moment, the table shows the
  newer rating.
- **What a match is recorded as is decided when it starts.** Reconfiguring a
  lobby after the hand ended used to rewrite the finished match's game and ranked
  flag.
- A seat taken by the idle timer now leaves the roster properly, so the table can
  reach all-ready again.
- A held seat is released when the hand ends and when the server shuts down, not
  only when its 90-second timer runs out. Previously it could keep you out of
  every other table in the meantime.
- **Changing a setting, or someone leaving or being kicked, un-readies the
  table.** A ready is agreement to the table as it was; the leader could flip a
  setting after everyone readied and start a match nobody agreed to, and dropping
  the one unready player could leave a table all-ready with nothing to start it.
- Kicking a player whose seat was being held for a reconnect stops that hold, so
  it can no longer pull them out of the next table they join.
- The table browser no longer offers a table that has just gone private or
  started.
- A match that ends just as the server begins shutting down is no longer dropped
  while the table reopens.
- **A ranked match finished during a deploy's 30-second drain is rated.** The
  server used to mark itself as shutting down before that window, so a game that
  ended there by play was stored without Elo. Only the tables the drain tears down
  at its end are recorded unrated now. No new game starts inside the window: a
  table that readies up there stays waiting, rather than starting a match the
  drain would cut short.
- **A taken `API_PORT` refuses the boot** (operators). The stats API used to bind
  in the background, so the server logged "starting stats api", opened SSH to
  players and only then failed. It now binds before the SSH listener opens.
- Closing a table no longer unseats a player who had already moved to another
  one.
- **A new turn gets the whole clock, even when it comes straight back to you.**
  A Hearts trick winner leading the next trick, the heads-up poker big blind
  opening the flop, and a heads-up Uno Skip, Reverse or Draw now start a fresh
  30 seconds instead of the 10 left over from the turn before, and an absent
  seat that keeps getting the turn back is charged a miss for each turn, so it
  is removed after three. Only Gin's draw then discard is one turn on one clock.
  This supersedes the earlier note that an Uno skip or a Hearts trick winner
  kept the clock.
- A player who readied and then dropped from a waiting table is un-readied before
  they leave, so the last ready-up in that moment can no longer start the game
  with them in it and forfeit their seat without the 90-second hold.
- The release of held seats at hand end only gives up the holds it found. A
  player who reconnected, started the next game and dropped again in that moment
  keeps their new 90-second hold instead of being forfeited at once.
- **Lobby codes no longer contain 0, 1, 8 or 9.** They are eight characters of
  A-Z and 2-7, so an O or an I in a code is always the letter. Typing a code
  works as before.

### Changed: terminal UI

- **Results read the same in every game.** Yellow is always the winner, your row says "(you)", and
  Hearts and Gin Rummy list a finished match by place and say when first is shared.
- **The clock of the player on turn shows at every terminal size.**
- **The lobby explains itself.** It says that all ready starts the game, marks your row, highlights
  the guest you are about to kick, and shows guests plain values instead of `< >`.
- **One word and one sign for each thing.** "select" moves the cursor and "pick" commits it; a
  lobby becomes a table while a match is on; `·` stands between facts and `|` only between table
  columns; `...` marks what is loading or cut. After a hand, every game says who deals the next.
- **Join fits a 64-column terminal**, and `enter join` shows only when there is a lobby to join.
- **Crazy Eights colors the current suit**, and Gin Rummy shortens names only when it has to.
- **A second enter no longer skips a scoreboard or a result.** For its first 0.4 seconds enter does
  not deal or leave, and esc does not leave a finished table. A double enter on a wild or an eight
  no longer plays it as the first color or suit.
- **The leaderboard counts right.** It says "more below" until every rank is loaded, and paging down
  no longer skips ranks on some terminal heights.
- **Small things in the lobby and at the table.** The create form keeps your player count while you
  browse games, "need at least 2 players to start" goes away once someone joins, a capital Y is a
  yes in every prompt, and `r` during a poker raise keeps the amount.
- **The text on every Uno card is centred.** `WILD`, `SKIP` and `+2` sat half a character to
  the left; they are now `W I L D`, `S K I P` and `+ 2`.
- **Hearts and diamonds are red and spades and clubs are not, in the confetti too.**
- **The game and max players settings go round**, as visibility and mode do: right from the
  last value is the first, and left from the first is the last. An open table goes round
  from the players seated to the game's maximum.
- **Pressing a key twice in Poker or Gin Rummy no longer plays a second move on cards you
  have not seen.** A doubled `c` could call a raise and then act on the flop, and draw
  then enter could throw away a card before it was on screen.
- **Every seat fits at a crowded table.** Uno and Crazy Eights put the card count under
  a shortened name, and poker keeps the whole board, when the terminal is narrow.
- **Uno's large cards print their colour letter**, `R5` like the compact ones, so the
  colour is never the only sign.
- Choosing three cards to pass in Hearts no longer pushes the hand off the edge, and
  cards you had chosen are let go if the clock passes for you.
- Changing the game or the visibility no longer moves the lobby form sideways, and "Public"
  has no gap before its arrow.
- A pasted lobby code is trimmed, upper-cased and replaces what was typed, and a refused
  join clears on the next key.
- A second enter before the table answers is no longer shown as a refused move.
- Long names no longer cut the middle of a Hearts or Crazy Eights table.
- The arrow keys step a poker raise, and `c` and `f` do nothing until it is confirmed or
  cancelled. A leaderboard or profile that did not load says
  which key retries it.
- The lobby and join cursors stay on the player or table they were on when the list
  changes, so enter no longer kicks or joins whoever moved onto that row.
- Ctrl+V on the join screen no longer reads the clipboard of the machine the server
  runs on. Pasting from your own terminal works as before.
- The join screen's table lines up with the text around it; only the `>` marker
  hangs outside.
- Enlarging the terminal on a late leaderboard page no longer ends the session.
- Watching a match to its end without a key press no longer counts as idling.
- Poker's all-in and raise prompts close when the clock plays the hand for you.
- **Drawing costs a quarter to a half of what it did.** 300 seated players need
  half the CPU, and a session flooding keys a quarter: screens are measured by a
  faster width function and built at most once per 50 ms frame, always ending on
  the latest state. The screens themselves are unchanged.
- **A match ends with a finale.** The title decodes, the podium rises, the winner's
  card turns over and confetti falls; any key skips it. Winning because everyone
  else left gets the same show, with a line saying who left.
- **One look everywhere.** Every screen, results included, uses the lobby's frame,
  the same spacing and the same key bar.
- **Suits sit in the middle of their cards.** Some terminals draw a suit two cells
  wide when a plain space follows it, which pushed every pip off its column.
- **Poker's results are one lead line, the board and one table**, with the name of
  every hand shown down.
- **The suit and colour picker is no longer cut off** by long names at the sides,
  and the join prompt is readable on a light terminal.
- **Result screens explain themselves.** Crazy Eights and Uno list every seat's
  place and cards left, say why a blocked game ended, and list leavers. Poker
  names every winner, the winning hand and each seat's chip change. Gin says who
  knocked and what each player was left with, and when the 50-hand cap ended the
  match. Hearts names a moon shooter and keeps the last trick on screen.
- **Hands are sorted** in Hearts and Gin, and Gin shows your current deadwood.
- **Poker asks before all-in**, however the stack goes in (all-in, a raise to the
  full stack, or a call for it), and does not offer fold when checking is free.
  "r: bet" when nothing has been bet.
- **Poker shows side pots** during play and says who won each pot; the match-over
  screen keeps the deciding hand, ranks the table with each seat's change over the
  match, marks busted seats "out" and names a player who left. The art table now
  fits a 120x40 terminal.
- **Sessions end with a reason.** A session replaced by a new login restores its
  terminal and says why; idling out, being kicked, losing a seat to three missed
  turns and deleting the account all show a one-line notice. Losing the seat sends
  you home instead of closing the connection.
- **A host can wait alone at a table for up to 30 minutes** without being idled out.
- The lobby and create screens show their keys; the game of a created table is no
  longer shown as if it could be changed. Usernames need at least 2 characters; a
  taken name now says so.
- Casual match history keeps shared places, and the leaderboard shows a ranked
  result at once instead of up to 5 minutes later.

- **A terminal that reports no size gets an 80x24 screen**, not a blank one that
  still acted on every key. `ssh -tt` with stdin not a terminal reports 0x0; the
  first real resize takes over, and a later resize with no size is ignored.
- **Every screen now fits an 80x24 terminal**, and a 64x20 one. Menus, the
  leaderboard, the profile and the join browser all size themselves to the space
  they actually have instead of assuming it.
- **The spacebar works in the Hearts pass phase and in the join browser.** It
  never did; the pass phase was playable only by letting the 45-second
  auto-pass fire.
- Pressing Home while seated takes you back to your table instead of leaving your
  hand to be auto-played until the idle timer takes the seat.
- The leaderboard pages properly and ignores a response for a filter you have
  already cycled past; after a filter change it no longer declares a long board
  finished after its first screenful.
- **An idle game-over screen now times out** like any menu. Only a live table is
  spared the 5-minute idle quit.
- A reconnect is no longer routed into a table that has just finished.
- The create form no longer offers fewer seats than the chosen game needs. For a
  game the server does not know, both the create screen and the lobby now fall
  back to the same 2-6 seats (the create screen used to allow 8).
- **Opponents sit clockwise from your left in Crazy Eights, Uno and Gin Rummy**,
  as they already did in Poker and Hearts, so the player who acts after you is
  drawn on your left. They used to be drawn in seat order, which could put the
  next player on your right.
- **The lobby shows the rating matchmaking uses.** A stored rating of 0 now shows
  as the starting 1500, which is what the table browser ranks it by, instead of
  as 0.
- Hearts, Gin Rummy and Poker share one between-hands result screen, so the
  three lay out their standings the same way.
- **The result screen keeps its headline on a small terminal.** At 80x24 Gin
  Rummy used to cut off the hand number, the GIN/KNOCK banner and who scored,
  showing only the bottom of the card art. The cards are now drawn small there,
  and dropped before the headline when even that does not fit. Poker's leave
  warning is on its own line so 64 columns no longer cut it short.
- **A table that ends on an error says so.** It used to read "MATCH COMPLETE"
  over " wins" in Poker and Gin Rummy, and "Game Over! Winner: " with no name in
  Hearts, as if somebody had won a match that is recorded unrated. It now reads
  "MATCH ENDED - table error", and Hearts keeps its scoreboard on screen.
- Your own turn clock starts counting the moment the turn reaches you. It used
  to sit on the full time for up to five seconds first.
- Hearts and Gin Rummy no longer offer the play keys to a seat that is waiting
  for its turn. Space and enter in the Hearts pass, and draw, discard and knock
  in Gin, did nothing off-turn; the waiting seats now see only the cursor keys
  and esc.
- **A Gin Rummy wall says why it walled.** A hand the two seats spent a hundred
  turns trading the upcard in read "WALL - stock exhausted" with the stock still
  full; it now reads "WALL - turn limit".
- Gin Rummy's discard key line fits one row at 64 columns. It used to break
  inside "esc: leave".
- Pressing enter twice to deal the next Gin Rummy hand no longer leaves "the hand
  is still being played" under your turn for the whole first turn. The second
  enter is ignored.
- **A Gin Rummy forfeit keeps both players on the scoreboard** and says who left
  the table. The player who left used to vanish from it, so a match they led 8-0
  read as a 0-point win against nobody. A forfeit on the between-hands screen
  also drops the last hand's cards, which stayed on screen with nothing saying
  whose melds they were once the leave line replaced the knock headline.
- **Gin Rummy's hand result keeps its cards on a bigger terminal.** From 80x40
  to about 150 columns the knocker's melds, the opponent's deadwood and the
  layoffs vanished, leaving only the headline and the totals, while a smaller
  terminal showed them. They are drawn small wherever the full cards do not fit.
- A Gin Rummy run on the hand result reads in rank order, A 2 3 4, instead of
  the order the knocker happened to hold it in.
- A failed join no longer pushes the join browser past the edge of an 80x24 or
  64x20 terminal: the error line is wrapped and the table list gives up a row
  for it.
- An empty leaderboard says no one has ranked yet instead of staying on
  "Loading leaderboard." forever.
- A player kicked, or whose table closed, in the moment between joining and the
  table screen opening is sent home instead of being left on a roster they are
  no longer in.
- **A kicked guest is sent home at once.** The kick used to leave them on a
  frozen roster that still listed them, every key answering "player not in
  lobby", until they pressed x then y.
- Account deletion cannot be backed out of, or issued twice, once it is running.
- Switching screens no longer doubles up game events or the turn clock.
- Key hints stay visible at 80x24.
- **Keys do nothing while the "Terminal too small" notice is up**, except ctrl+c.
  They used to reach the hidden screen, so an enter while resizing could play a
  card you could not see.
- **Enter on a poker table never leaves it while the game is still running.** A
  match result that reached the screen before the table closed made enter leave
  without the forfeit confirmation. Esc still asks first, and enter leaves once
  the table has finished.
- Your name on the welcome banner no longer goes through the render cache every
  session shares, so registering names cannot fill it. Each session keeps its own.
- **Poker no longer offers an all-in the table refuses.** After a short all-in
  that does not reopen the betting, the bar shows only fold and call; `a:
  all-in` used to stay up and was refused with "betting is not reopened".
- **A poker stack short of the bet is quoted what it can actually call.** With 15
  chips facing a 50 big blind the bar reads `c: call 15 (all-in)` and the bet
  line "to call 15"; both used to quote the full 50.
- **A shared first place is no longer announced as one player's win.** When the
  standings place two seats first, no game names a single winner any more, and
  Poker's result screen reads "MATCH COMPLETE - tie for first" over the tied
  names, matching the draw recorded in the match history.
- A card covered by the next one in your hand no longer shows half its
  bottom-right rank: a covered ten read "1" there and a Reverse "R". The corner
  under the next card is left blank, as on a real fan; the top-left still names
  the card.
- At 64 columns the in-game key line wraps between keys instead of leaving
  "esc:" at the end of one row and "leave/cancel" on the next.
- Crazy Eights and Uno no longer offer `enter: play/confirm` and `d: draw` to a
  seat waiting for its turn, where both did nothing; like Hearts and Gin Rummy,
  the waiting seats see only the cursor keys and esc.
- The suit and colour picker's key line names its own keys: up/down to reach
  its second row, `enter: pick` and `esc: back`. It used to keep offering
  `d: draw`, which does nothing while the picker is open, and never mentioned
  up/down.
- **The pile and the colour or suit picker are never cut off at the top.** A
  card-art hand at 26 to 28 rows, or a row or two taller where the key line wraps
  onto a second row, cost the stock and discard their top border and rank; those
  sizes now draw the
  hand as the rank-and-suit strip. A strip too long for its rows (a 46-card Uno
  hand at 64x20) scrolls with the cursor instead of pushing the pile and the
  picker's frame off the screen.
- A scrolled hand strip says how many cards it cut off: `↑N` at the end of its
  first row for cards above, `↓N` at the end of its last row for cards below. A
  45-card hand at 64x20 showed 28 cards and nothing to say the rest existed.
- The profile history reads "4th place" for a fourth place, and so on past it.
  It used to read "4 place".
- The leaderboard rows line up under their column titles again. Every row sat
  one column right of the header.
- **The lobby lists its players at 64x20.** The blank rows above the roster are
  given up before a seat is hidden; every name used to hide behind "... and N
  more" while two blank rows stayed on screen. When seats still have to be
  hidden, the guest under the leader's cursor is always drawn, so enter never
  kicks a player the leader cannot see.
- **A prompt's footer lists only the prompt's keys.** Under the account-deletion
  confirmation, the join screen's code entry and the lobby's leave confirmation
  the footer used to keep offering the screen's shortcuts, which the prompt typed
  into its field (`> nft`) or ignored.
- The join screen's game filter keeps the game's name ("Crazy Eights") when its
  last open table goes private or starts. It used to show the internal
  `crazy_eights`.
- At 64 columns an empty join list no longer breaks the footer inside
  "o - Seats" or pushes the title off centre.
- A join error no longer shoves the join screen against the frame's left edge;
  the list and the code prompt stay centred with the error under them.
- With no table to list, the join screen's code entry no longer says "press g,
  m or o to widen the filters"; those keys type into the code there.
- Esc out of the join screen's code entry clears the code and its error. The next
  `c` used to carry on from the abandoned code under the old "invalid lobby code".
- The lobby's settings and player list stay put when a player readies up or
  stands down. The whole form used to jump four columns sideways each time.

### Fixed: internals

- A match that ends just after a migration added a column is no longer lost.
- A deleted account's name leaves the leaderboard at once even when the database connection dies
  as the deletion commits.
- When a game breaks, the player reads that it has ended, not the internal error.
- Ratings of players who have left are no longer kept in memory until the next restart.
- Key bars stay cached however many different labels have been shown.
- A match that finds Postgres out of connections is retried like any lost connection.
- A failed connection to Postgres is logged as readable text.
- `deck.Pile.Shuffle()` no longer returns an error nobody could trigger. Deals
  are a uniform permutation from a ChaCha8 generator seeded per call from
  `crypto/rand`.
- The turn-timeout event is now broadcast on the same lock hold that charges the
  miss, so a player whose move lands in the gap is not told they timed out after
  the miss was refunded.
- **A turn that carries on keeps its clock.** Gin's draw then discard, or
  someone else leaving, no longer hands the same player a fresh 30 seconds; at
  least 10 are always left. A turn costs one miss, not one per expiry, so an
  absent Gin player loses the seat after three turns instead of one and a half.
  A new turn that comes straight back to you is a full turn: see "A new turn
  gets the whole clock" under tables and lobbies.
- **Smarter auto-play for an absent player:** poker calls when nobody can make
  the call cost anything instead of folding a covered bet; Hearts passes the
  queen of spades and the high spades and hearts instead of its three lowest
  cards; Gin knocks when it holds gin instead of discarding it.
- A bug in a game's rules on a player's own move now ends that one table as an
  unrated match, as it already did on the turn timer, rather than leaving it
  running on half-applied state.
- `idx_matches_ranked_created` indexes the day's ranked matches, and the
  anti-farm check starts from them, so it no longer reads a veteran's whole
  history on every ranked result.
- A database that cannot be reached at boot is logged as one ERROR line, not two.
- **A login no longer waits for a ranked result to save.** Stamping last-seen
  took the same per-player lock a ranked finalize holds, so a player reconnecting
  while their table's result was being written sat on a frozen screen. The stamp
  is now one conditional update that still skips an erased account.
- Migration `000002` drops two indexes nothing could use (operators: it applies
  on start, no volume rebuild): the raw `users.username` unique, implied by the
  case-insensitive one, and `match_participants(user_id)`, a prefix of
  `(user_id, match_id DESC)`. Registering and saving a result maintain two fewer.
- Migration `000003` (operators: it applies on start and locks every table while it
  runs, milliseconds on a small database) makes Postgres refuse to delete a user or a
  game that has match history, instead of deleting the history too. It also drops
  seven indexes: the five on `deleted_at`, `rankings(game_id)` and `matches(game_id)`.
- The `lobby.SessionAPI` interface is gone; views take the manager directly. It
  had one implementation and one consumer.
- **Registering a game twice, or a half-declared one, panics at boot**
  (developers). `game.NewRegistry` names the game; it used to surface as a
  missing route or a nil factory when somebody started a table.
- Unreachable guards removed across the engine, poker and the game packages, each
  with a comment saying why it could not fire.
- **One stuck session no longer stops the others resizing.** When the server's
  size tier moved, the sweep that tells each session its new size waited on each
  in turn, so a session whose screen was stuck held every later one at a size the
  tier no longer grants. Each session now gets its nudge on its own, at most one at
  a time.
- **A big terminal held back for want of room gets it when room frees up.** A
  session that left without moving the size tier gave back its extra cells, but
  nobody was told, so a session held at a smaller size kept it until it resized.

### Testing

- `make loadtest` no longer hangs when a server stops answering: such a session counts as
  failed, and a second Ctrl-C ends the run at once.
- Coverage is 90% or better in every package that is not pure wiring.
- Property tests (`rapid`) for Elo's invariants, poker's "nobody loses chips
  nobody matched", and the auto-play move in four of the five games; poker has a
  deterministic equivalent.
- Eight fuzz targets, including `FuzzBestMeldSplit` and `FuzzClassifyHand`.
- `goleak` in 26 packages, fit tests per screen, and `-race` tests pinning that
  hand manipulation never aliases the pile.
- The bot end-to-end test in `cmd/loadtest` fails when its table stops moving
  or a bot reports an error, not after a fixed minute: on a busy CI runner two
  random-length games under `-race` outlived the minute while still playing, and
  a bot's own error was hidden behind the timeout message.
- CI also builds the Docker image for amd64 and arm64 and validates
  `compose.yaml` and `nginx.conf`. Lint is pinned to golangci-lint v2.15.0.
- Integration tests run on the same digest-pinned postgres image as
  `compose.yaml`, and CI fails when the two differ: a bump of compose's `db`
  image must also change `postgresImage` in `internal/testutil/db.go`.
- The image's certs stage runs on the build platform, so a multi-arch build no
  longer emulates it. The image itself is unchanged.

