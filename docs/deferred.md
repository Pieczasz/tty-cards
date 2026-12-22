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
| Coalesce redraws: every key message renders the whole view (about 1ms), so 32 sessions flooding keys at the 60/s limit used 2.3 of 3 cores. Lowering the limit would drop a fast key repeat; the fix is to render at most once a frame, with a trailing render so the last state is always drawn | Players' redraw latency rising while CPU is high, or sessions seen holding the message limit |
