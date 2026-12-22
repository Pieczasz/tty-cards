# Deferred design work

Held here, not as `TODO` comments (`godox` fails the lint). Delete an entry in the same change that does the work.

| What | Trigger |
|---|---|
| Split domain types from the GORM models. The session identity is already mapped once (architecture invariant 20); the profile and leaderboard rows and `lobby.NewPlayer`'s argument are still GORM types | A second store, or a TUI bug from a missed `Preload` |
| Move presence and the session lifecycle out of `internal/ssh` | A second transport |
| A template-method framework for game views | A sixth game whose view is mostly hearts/gin plumbing |
| Split `internal/game` into an SPI package and the engine | Rules packages start needing engine internals, or a second engine |
| `Engine[S]` generics, or a typed `Extra` adapter | A sixth game |
| A write deadline on session output. A peer that stops granting ssh window holds its session's event loop in a render, unbounded while it keeps sending (each read restarts the idle timeout); resizes and the retier no longer wait on it | Sessions seen parked in a renderer write, or an account slot held by a peer that sends but never reads |
| A shared pub/sub behind `broadcaster.Broadcaster` (Watermill over Redis, say): it fans out inside one process | The server runs on more than one node |
| Move test.yml's compose "Deployment checks" into something runnable locally (a script or `make` target); today they run only in CI | A deployment check that fails in CI and has to be debugged by pushing |
| An idempotency key for match finalization (a key minted at game start, a unique `matches.match_key`, the repository returning the stored ratings on a repeat), so the lobby can retry a finalize whose commit was ambiguous. Today anything that fails before COMMIT is sent is retried until the 15s finalize deadline; a connection lost during COMMIT, or a longer outage, still loses the match | A finished match seen lost to a transient database error |
| Hold a reconnecting player's slot at `MAX_CONNECTIONS`: between the old session's release and the new one's claim another login can take it | Players reporting "server full" on reconnect |
| A separate env knob for the per-network session-start limit; it reuses `RATE_LIMIT_CONNECTIONS` | An operator needing the two limits apart |
| The table host's name in the join browser (`lobby.BrowseEntry` has no host; a 12-column `PadTruncate` column fits every size) | Players asking who they are joining |
| `GOMEMLIMIT` 2560 to 3072MiB: 1250 players on 250x80 terminals used 0.9 cores instead of 1.9, with nothing to gain at a few hundred. Only where `/sys/kernel/mm/transparent_hugepage/enabled` says `madvise`: on `always` resident memory was measured 25% above the limit, 3.75 of the 4GiB | The backend near `GOMEMLIMIT` with its CPU high |
| A disconnected player whose third missed turn falls inside a restart's 30s drain still takes a rated forfeit: the grace hold is kept then, but the engine's idle removal does not know about it | A player losing rating to a deploy |
