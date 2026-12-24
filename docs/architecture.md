# Architecture

Topology and the invariant list. The policies a later change has to keep are
in [`decisions.md`](decisions.md).

## Topology

```
        ssh client (port 22)           browser (ports 80, 443)
                 |                                |
                 v                                v
   +----------------------------------------------------------+
   |  nginx           internal/config/nginx.conf               |
   |  stream{}  :22 -> backend:6969, :80 and :443 -> http{}    |
   |            limit_conn / $client_net, proxy_protocol on    |
   |  http{}    443: /api/ -> backend:6970, else -> www        |
   +----------------------------------------------------------+
                 |  PROXY header (real client IP)
                 v
   +-----------------------------------------+
   |  backend :6969 (Go)      cmd/server      |
   |   Wish SSH + Bubble Tea                  |
   |   lobby.Manager (in memory)              |
   |   game.Engine per match                  |
   |   stats API :6970       internal/httpapi |
   +-----------------------------------------+
          |                        |
          v                        v
   +---------------+   +---------------------------+
   | Postgres 18   |   | Alloy -> Loki/Tempo/Prom  |
   | users, keys   |   |        -> Grafana         |
   | games, ranks  |   +---------------------------+
   | matches       |
   +---------------+
```

Published ports are 22, 80 and 443, all on nginx (IPv4 and IPv6). Grafana binds
`127.0.0.1:3000`. Postgres, the telemetry pipeline, and the backend's `6969` and
`6970` are not published. Publishing `6969` lets a client forge the PROXY header;
publishing `6970` lets it forge `X-Forwarded-For`.

nginx takes 80 and 443 in `stream{}` too, because `limit_conn` in `http{}` does not
count a connection until its whole request header has arrived. `stream{}` passes them
to the http servers over unix sockets in `/run`, with a PROXY line that names the
client, and those servers listen nowhere else.

`edge` holds nginx and the backend, with IPv6 and fixed subnets
`172.29.69.0/24` and `fd6b:1e37:9a52:6969::/64`. `PROXY_TRUSTED_CIDRS` names
those networks: a PROXY header, and the stats API's `X-Forwarded-For`, are
honored only from them. `db` is internal and holds Postgres, the backend and
`migrate`. `docker-api` is internal and holds only Alloy and the docker socket proxy.
`default` carries everything else.

| Layer | Limit | Where |
|---|---|---|
| nginx (stream), 22 | 30 open connections / client network, 64 / IPv6 /48 | `nginx.conf` |
| nginx (stream), 80 and 443 | 16 open connections / network over both ports, 64 / IPv6 /48, 512 / port in all; counted at accept, before a byte is read, and past that closed | `nginx.conf` |
| nginx (http) | 10s for the TLS handshake and header, 10s idle; 2 r/s + burst 10 / network on `/api/`, past that 429 | `nginx.conf` |
| PROXY header | only from `PROXY_TRUSTED_CIDRS` | `proxyListener` |
| listener | `2 x MAX_CONNECTIONS` | `netutil.LimitListener` |
| connection bytes | 32 KiB/s after a 256 KiB burst | `ssh.throttleReads` |
| key exchanges | ML-KEM-768/X25519, X25519 and P-256 only | `ssh.cheapKeyExchanges` |
| connection with no session running | closed 30s after accept, or 30s after its last session ends | `ssh.closeSessionless` |
| session channel | 2 open and 16 opened per connection, past that the connection is closed; closed 30s after opening without a shell request | `ssh.limitSessionChannels` |
| account slots | `MAX_CONNECTIONS`; a second connect displaces the first | `ssh.SessionTracker` |
| auth | `RATE_LIMIT_CONNECTIONS` / `RATE_LIMIT_WINDOW` per network, 16x that per IPv6 /48 | `ssh.rateLimitAuth` |
| session starts | `RATE_LIMIT_CONNECTIONS` / `RATE_LIMIT_WINDOW` per network, before any database read | `ssh.sessionStarts` |
| login | 5s for the account lookup or registration | `ssh.signIn` |
| registration | per window: 40 /64, 40 /48, 600 global, as `compose.yaml` sets them; refunded if no account is created | `ssh.allowRegistration` |
| session input | 1 KiB/s after a 16 KiB burst; 32 KiB without a pause; bytes >= 0x80 dropped; read at most every 16ms; signals refused | `ssh.inputGuard`, `ssh.pacedReader` |
| silent client | mid-game only: asked for a reply every 15s; closed after 40s without one, so the grace starts before a third missed turn | `ssh.sessionState.hangUpWhenDead` |
| unread input | always read, at most 32 KiB kept for the session | `ssh.drainedChannel` |
| session output | a write the client has not taken for 10s closes the connection | `ssh.stallWriter`, `ssh.throttledConn` |
| terminal messages | 60/s after a burst of 120 (keys, mouse, paste, reports); the excess is dropped | `ssh.sessionState.filter` |
| window changes | at most one per 100ms, latest wins | `ssh.resizeThrottle` |
| views built | one per 50ms while the screen changes, always ending on the last state | `ssh.pacedModel` |
| terminal size | tiers 250x80 down to a 120x40 floor inside a 5M-cell budget | `internal/ssh/termsize.go` |
| stats API | `API_REQUESTS_PER_MINUTE` per network | `httpapi.withRateLimit` |
| disconnect grace | 90s mid-game; waiting seats leave immediately; turns missed in it count unless the player has moved since the last one | `lobby.DisconnectPlayer` |

Network limits key on `ratelimit.NetKey` (IPv6 /64). Auth and registration also
spend `ratelimit.WideKey` (IPv6 /48).

## Invariants

1. Never publish `:6969` or `:6970`.
2. `sessionLifecycle` is outermost. Recover is a direct defer. The bubbletea path is `reportingModel`, and the notice goes to `s.Stderr()`.
3. A displaced session must not `LeaveLobby` or free the replacement's tracker slot. `Connect` displaces the old session outside the account lock: its program is ended, and once that program has restored the terminal and printed why, its channel is closed, and its connection too unless the new session arrived on that same connection (`displacedCloseAfter` bounds the wait). Teardown gives up the seat and the slot together under that lock (`ReleaseWith`). `ResumeSeat` runs only once the slot is owned, and the slot's player and generation are stored before it runs.
4. A mid-game drop calls `DisconnectPlayer`, not `LeaveLobby`. A held seat is given up on hand end and on shutdown, not only by its timer. A grace callback from an older arm does not expire a newer hold.
5. Finalize is the lobby's `matchRecorder`, called only by the Manager's game watcher, and uses the snapshot taken at game start. A panic there, like a failed write, counts as a lost match. Rules error, abandoned and shutdown are history without Elo. Interrupted writes only the leavers' losses. Every ranked finalize names its leavers: a leaver never gains, and two leavers move nothing between each other.
6. Soft-deleted rankings must be revived before the seed, or finalize aborts.
7. Advisory locks are per seat, sorted by folded key, two-int4, and taken by finalize and erasure alike. The 24-hour cap is per pair, across games: a pair past it moves nothing between its two seats, every other pair at the table is rated, and a past match counts toward a pair only if it moved either of the two. Provisional is fewer than 5 ranked results or an account younger than 72 hours.
8. Any view that subscribes implements `router.Closer`. The router and `releaseSession` call it.
9. Anything kept after `Frame` or `Sync` must be copied, not aliased.
10. Lock order is tracker account, manager, lobby, engine. `State` has no lock of its own. `browseCache` and `writtenRatings` in `internal/lobby` each have a leaf lock: nothing else is locked under it.
11. A catalog entry is rules and view. The slug is persisted, so changing one is a data migration.
12. An accept-loop or API failure still runs `drainServer`.
13. Every screen fits 64x20. Measure with `AvailableContentHeight`.
14. Chips are conserved. A failure ends the match as a rules error; the next hand does not zero a pot that never paid out.
15. `TimeoutAction` must return a move the same package's `ValidateAction` accepts.
16. A rules panic ends the table, not the process. The recovers in `Start`, `SubmitAction`, `RemovePlayer` and `expireTurn` are one helper, `recoverRulesPanic`, deferred directly under the lock, and none asks the rules for standings. The idle-removal hook, the game watcher and the disconnect-grace timer recover on their own goroutines.
17. A seat keeps its deadline (10s floor) only while its turn carries on: `State.ContinueTurn` (gin's draw then discard), a refused auto-play, a leave elsewhere. Any other move starts a full clock, even for the same seat, and a miss is charged once per seat-turn, or not at all while the seat is held for a dropped player.
18. Every TUI feed message carries the channel that delivered it. A view drops one stamped with any other.
19. The floor tier (120x40) times `MAX_CONNECTIONS`, plus `extraCellBudget`, has to fit `GOMEMLIMIT`, and `cellBudget` has to fit the cores. Raise one only with the others, after a load test.
20. A session's `db.User` becomes its `game.Player` once, in `ssh.sessionModel`: its identity (`ID`, `UserID`, `Name`) is mapped there and nowhere else. A ranked match reseats the player with a refreshed copy, and `UpdatePlayer` replaces `GlobalContext.Player` with it, while the teardown keeps the login's pointer and its old ratings, so the teardown reads only the identity fields, never `Ratings`. Views read the session's name, account id and ratings off `GlobalContext.Player`, so they cannot disagree with the seat after a ranked reseat. Semgrep's `session-player-mapped-twice` fails any other `lobby.NewPlayer`.
21. Shutdown's "stop admitting, then wait" is one `drain.Gate`, used for the ssh session handlers (`WaitSessions`) and the lobby's game watchers (`WaitForFinalizers`). Its mutex makes `Enter` and closing atomic, its one waiter is reused across timed-out drains, and its release is safe to call twice. The lobby closes the gate before it sets `shuttingDown`, so no game starts once shutdown is visible. `internal/drain` imports only the standard library (depguard `drain-is-a-leaf`), and semgrep's `shutdown-gate-rolled-by-hand` fails a copy written by hand.
