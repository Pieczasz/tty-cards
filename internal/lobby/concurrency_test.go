package lobby

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/ratelimit"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func unlimitedJoins(m *Manager) {
	m.joinLimiter = ratelimit.New(1_000_000, time.Hour)
}

func runWithTimeout(t *testing.T, d time.Duration, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("timed out after %s waiting for concurrent work to finish (possible deadlock)", d)
	}
}

func assertIndexMatchesRosters(t *testing.T, m *Manager) {
	t.Helper()
	m.mu.RLock()
	defer m.mu.RUnlock()
	seated := 0
	for code, l := range m.lobbies {
		l.mu.RLock()
		roster := append([]*game.Player{l.leader}, l.guests...)
		open := l.state != closed
		l.mu.RUnlock()
		assert.True(t, open, "lobby %s is closed but still listed", code)
		for _, p := range roster {
			assert.Same(t, l, m.playerLobby[p.ID], "%s sits at %s, but the index says otherwise", p.ID, code)
		}
		seated += len(roster)
	}
	assert.Len(t, m.playerLobby, seated, "the index holds a player no open table seats")
}

type guestRef struct {
	p      *game.Player
	joined bool
}

func TestConcurrent_JoinUpToCapacity(t *testing.T) {
	t.Parallel()

	const (
		maxPlayers = 6
		joiners    = 64
	)
	freeSlots := maxPlayers - 1

	m := newTestManager(t, nil)
	unlimitedJoins(m)
	leader := mockPlayer("leader", testutil.UID(1))
	l, err := m.CreateLobby(leader, WithMaxPlayers(maxPlayers), WithCardGame("testgame"))
	require.NoError(t, err)

	guests := make([]*guestRef, joiners)
	for i := range guests {
		guests[i] = &guestRef{p: mockPlayer(fmt.Sprintf("g%d", i), testutil.UID(uint64(i+2)))}
	}

	var (
		successes atomic.Int64
		fullErrs  atomic.Int64
		otherErrs atomic.Int64
		start     = make(chan struct{})
		wg        sync.WaitGroup
	)

	for _, g := range guests {
		wg.Go(func() {
			<-start
			err := joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), g.p))
			switch {
			case err == nil:
				g.joined = true
				successes.Add(1)
			case errors.Is(err, errLobbyFull):
				fullErrs.Add(1)
			default:
				otherErrs.Add(1)
			}
		})
	}

	runWithTimeout(t, 10*time.Second, func() {
		close(start)
		wg.Wait()
	})

	assert.Zero(t, otherErrs.Load(), "unexpected non-full errors from rejected joiners")
	assert.Equal(t, int64(freeSlots), successes.Load(), "exactly the free slots should be filled")
	assert.Equal(t, int64(joiners-freeSlots), fullErrs.Load(), "all remaining joiners must be rejected as full")

	assert.Equal(t, maxPlayers, l.Snapshot().Players(), "lobby must end exactly at capacity")

	seen := map[string]bool{leader.ID: true}
	joinedCount := 0
	for _, g := range guests {
		if g.joined {
			joinedCount++
			require.True(t, l.HasPlayer(g.p), "successful joiner must be a member")
			require.False(t, seen[g.p.ID], "player joined more than once (double-join)")
			seen[g.p.ID] = true
			require.Equal(t, l, m.FindLobbyByPlayer(g.p), "playerLobby mapping must point at the lobby")
		} else {
			assert.False(t, l.HasPlayer(g.p), "rejected joiner must not be a member")
			assert.Nil(t, m.FindLobbyByPlayer(g.p), "rejected joiner must not have a playerLobby entry")
		}
	}
	assert.Equal(t, freeSlots, joinedCount)
	assertIndexMatchesRosters(t, m)
}

func TestConcurrent_LeaderAndGuestsLeaveSimultaneously(t *testing.T) {
	t.Parallel()

	const players = 8

	m := newTestManager(t, nil)
	unlimitedJoins(m)
	all := testutil.Players(players)
	l, err := m.CreateLobby(all[0], WithMaxPlayers(players), WithCardGame("testgame"))
	require.NoError(t, err)
	for _, g := range all[1:] {
		require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), g)))
	}
	require.Equal(t, players, l.Snapshot().Players())

	var (
		start = make(chan struct{})
		wg    sync.WaitGroup
	)
	for _, p := range all {
		wg.Go(func() {
			<-start
			m.LeaveLobby(p)
		})
	}

	runWithTimeout(t, 10*time.Second, func() {
		close(start)
		wg.Wait()
	})

	_, err = m.FindLobbyByCode(l.Code())
	require.ErrorIs(t, err, errLobbyNotFound, "empty lobby must be removed")

	for _, p := range all {
		assert.Nil(t, m.FindLobbyByPlayer(p), "player %q left a ghost playerLobby entry", p.ID)
	}
	assertIndexMatchesRosters(t, m)
}

func TestConcurrent_JoinRacingLastLeave(t *testing.T) {
	t.Parallel()

	const iterations = 500

	runWithTimeout(t, 30*time.Second, func() {
		for i := range iterations {
			m := newTestManager(t, nil)
			unlimitedJoins(m)

			leader := mockPlayer(fmt.Sprintf("leader-%d", i), testutil.UID(uint64(2*i+1)))
			l, err := m.CreateLobby(leader, WithMaxPlayers(4), WithCardGame("testgame"))
			require.NoError(t, err)
			code := l.Code()

			joiner := mockPlayer(fmt.Sprintf("joiner-%d", i), testutil.UID(uint64(2*i+2)))

			var (
				wg      sync.WaitGroup
				gate    = make(chan struct{})
				joinErr error
			)
			wg.Go(func() {
				<-gate
				_, joinErr = m.JoinLobbyByCode(t.Context(), code, joiner)
			})
			wg.Go(func() {
				<-gate
				m.LeaveLobby(leader)
			})
			close(gate)
			wg.Wait()

			assert.Nil(t, m.FindLobbyByPlayer(leader), "iter %d: leader left a ghost entry", i)

			_, findErr := m.FindLobbyByCode(code)
			lobbyGone := findErr != nil

			if joinErr == nil {
				require.False(t, lobbyGone, "iter %d: join succeeded but lobby is gone", i)
				assert.True(t, l.HasPlayer(joiner), "iter %d: seated joiner missing from roster", i)
				assert.Equal(t, l, m.FindLobbyByPlayer(joiner), "iter %d: seated joiner missing mapping", i)
			} else {
				assert.Nil(t, m.FindLobbyByPlayer(joiner), "iter %d: rejected joiner left a ghost entry", i)
				assert.False(t, l.HasPlayer(joiner), "iter %d: rejected joiner still a member", i)
			}
			assertIndexMatchesRosters(t, m)
		}
	})
}

func TestConcurrent_ToggleReadyNeverStartsAnUnderfilledTable(t *testing.T) {
	t.Parallel()

	const (
		members    = 5
		togglers   = 32
		perGoTurns = 40
	)

	m := newManagerFor(t, nil, boundedRegistry("NeverStarts", stubRules{}, members+1, members+1))
	unlimitedJoins(m)
	roster := testutil.Players(members)
	l, err := m.CreateLobby(roster[0], WithMaxPlayers(members+1), WithCardGame("neverstarts"))
	require.NoError(t, err)
	for _, g := range roster[1:] {
		require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), g)))
	}

	var (
		start = make(chan struct{})
		wg    sync.WaitGroup
	)
	for g := range togglers {
		target := roster[g%len(roster)]
		wg.Go(func() {
			<-start
			for range perGoTurns {
				_ = m.ToggleReady(target)
			}
		})
	}

	runWithTimeout(t, 15*time.Second, func() {
		close(start)
		wg.Wait()
	})

	assert.True(t, isWaiting(l), "lobby must remain in Waiting; a start should never have succeeded")
	assert.Equal(t, members, l.Snapshot().Players(), "roster must be unchanged")
	for _, p := range roster {
		_ = isReady(l, p)
		assert.True(t, l.HasPlayer(p), "member %q vanished from roster", p.ID)
	}
	assertIndexMatchesRosters(t, m)
}

func seatInvariant(t *testing.T, m *Manager, l *Lobby, p *game.Player, iter int) {
	t.Helper()
	assertIndexMatchesRosters(t, m)
	m.mu.RLock()
	_, pending := m.grace.pending[p.ID]
	indexed := m.playerLobby[p.ID]
	m.mu.RUnlock()

	l.mu.RLock()
	seated := l.state != closed && l.hasPlayerLocked(p)
	l.mu.RUnlock()

	assert.False(t, pending, "iter %d: a grace timer is still armed after both paths settled", iter)
	if seated {
		assert.Equal(t, l, indexed, "iter %d: seat held but the index does not point at the lobby", iter)
		return
	}
	assert.Nil(t, indexed, "iter %d: the seat is gone but the index still claims it", iter)
}

func TestConcurrent_GraceExpiryRacesReconnect(t *testing.T) {
	t.Parallel()

	const iterations = 200
	runWithTimeout(t, 30*time.Second, func() {
		for i := range iterations {
			m, l, _, guest := startedGame(t)
			m.DisconnectPlayer(t.Context(), guest)

			var (
				wg   sync.WaitGroup
				gate = make(chan struct{})
			)
			wg.Go(func() {
				<-gate
				m.expireLeaveGen(guest, 0)
			})
			wg.Go(func() {
				<-gate
				m.ResumePlayer(t.Context(), guest)
			})
			close(gate)
			wg.Wait()

			seatInvariant(t, m, l, guest, i)
		}
	})
}

func TestConcurrent_ReconnectTwice(t *testing.T) {
	t.Parallel()

	const iterations = 200
	runWithTimeout(t, 30*time.Second, func() {
		for i := range iterations {
			m, l, _, guest := startedGame(t)
			m.DisconnectPlayer(t.Context(), guest)

			var (
				wg   sync.WaitGroup
				gate = make(chan struct{})
			)
			for range 2 {
				wg.Go(func() {
					<-gate
					m.ResumePlayer(t.Context(), guest)
				})
			}
			close(gate)
			wg.Wait()

			seatInvariant(t, m, l, guest, i)
			assert.Equal(t, l, m.FindLobbyByPlayer(guest), "iter %d: a reconnecting session lost its own table", i)
		}
	})
}

func TestConcurrent_MatchEndsDuringTheGraceWindow(t *testing.T) {
	t.Parallel()

	const iterations = 200
	runWithTimeout(t, 30*time.Second, func() {
		for i := range iterations {
			m, l, leader, guest := startedGame(t)
			m.DisconnectPlayer(t.Context(), guest)

			var (
				wg   sync.WaitGroup
				gate = make(chan struct{})
			)
			wg.Go(func() {
				<-gate
				m.LeaveLobby(leader)
			})
			wg.Go(func() {
				<-gate
				m.ResumePlayer(t.Context(), guest)
			})
			close(gate)
			wg.Wait()

			require.Eventually(t, func() bool {
				m.mu.RLock()
				defer m.mu.RUnlock()
				_, pending := m.grace.pending[guest.ID]
				return !pending
			}, 2*time.Second, time.Millisecond, "iter %d: a grace timer outlived the match", i)
			seatInvariant(t, m, l, guest, i)
			assert.Nil(t, m.FindLobbyByPlayer(leader), "iter %d: the leader left a ghost entry", i)
		}
	})
}

func TestConcurrent_DisconnectDuringShutdown(t *testing.T) {
	t.Parallel()

	const iterations = 200
	runWithTimeout(t, 30*time.Second, func() {
		for i := range iterations {
			m, l, _, guest := startedGame(t)

			var (
				wg   sync.WaitGroup
				gate = make(chan struct{})
			)
			wg.Go(func() {
				<-gate
				m.DisconnectPlayer(t.Context(), guest)
			})
			wg.Go(func() {
				<-gate
				m.BeginShutdown()
			})
			close(gate)
			wg.Wait()

			seatInvariant(t, m, l, guest, i)
		}
	})
}

func TestConcurrent_KickRacesLeaveAndJoin(t *testing.T) {
	t.Parallel()

	const iterations = 300
	runWithTimeout(t, 30*time.Second, func() {
		for i := range iterations {
			m := newTestManager(t, nil)
			unlimitedJoins(m)

			host := mockPlayer("host", testutil.UID(1))
			target := mockPlayer("target", testutil.UID(2))
			other := mockPlayer("other", testutil.UID(3))

			table, err := m.CreateLobby(host, WithMaxPlayers(4), WithCardGame("testgame"))
			require.NoError(t, err)
			elsewhere, err := m.CreateLobby(other, WithMaxPlayers(4), WithCardGame("testgame"))
			require.NoError(t, err)
			require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), table.Code(), target)))

			var (
				wg   sync.WaitGroup
				gate = make(chan struct{})
			)
			wg.Go(func() { <-gate; _ = m.Kick(host, target) })
			wg.Go(func() { <-gate; m.LeaveLobby(target) })
			wg.Go(func() { <-gate; _ = joinErr(m.JoinLobbyByCode(t.Context(), elsewhere.Code(), target)) })
			close(gate)
			wg.Wait()

			m.mu.RLock()
			indexed := m.playerLobby[target.ID]
			m.mu.RUnlock()

			atTable, atElsewhere := table.HasPlayer(target), elsewhere.HasPlayer(target)
			require.False(t, atTable && atElsewhere, "iter %d: seated at two tables at once", i)
			switch {
			case atTable:
				assert.Equal(t, table, indexed, "iter %d: seated at the first table, indexed elsewhere", i)
			case atElsewhere:
				assert.Equal(t, elsewhere, indexed, "iter %d: seated at the second table, indexed elsewhere", i)
			default:
				assert.Nil(t, indexed, "iter %d: no seat anywhere, but the index still claims one", i)
			}
			assertIndexMatchesRosters(t, m)
		}
	})
}

func TestConcurrent_BrowseCacheNeverSwallowsAnInvalidation(t *testing.T) {
	t.Parallel()

	const tables = 60
	m := newTestManager(t, nil)

	var wg sync.WaitGroup
	wg.Go(func() {
		for range tables * 10 {
			m.BrowseLobbies(nil, BrowseFilter{Limit: MaxBrowseLimit})
		}
	})
	wg.Go(func() {
		for i := range tables {
			_, err := m.CreateLobby(mockPlayer(fmt.Sprintf("p%d", i), testutil.UID(uint64(i+1))),
				WithPrivate(false), WithCardGame("testgame"))
			assert.NoError(t, err)
		}
	})
	runWithTimeout(t, 30*time.Second, wg.Wait)

	assert.Len(t, m.BrowseLobbies(nil, BrowseFilter{Limit: MaxBrowseLimit}), tables,
		"a table created while a browse was scanning stayed hidden for the cache TTL")
}

func TestConcurrent_WaitingDropCannotBeStartedInto(t *testing.T) {
	t.Parallel()

	const iterations = 3000
	runWithTimeout(t, 60*time.Second, func() {
		for i := range iterations {
			m, l := newTestLobby(t, 2)
			leader := l.Snapshot().Leader.Player
			guest := mockPlayer("p2", testutil.UID(2))
			require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))
			require.NoError(t, m.ToggleReady(guest))

			var (
				wg   sync.WaitGroup
				gate = make(chan struct{})
			)
			wg.Go(func() { <-gate; m.DisconnectPlayer(t.Context(), guest) })
			wg.Go(func() { <-gate; _ = m.ToggleReady(leader) })
			close(gate)
			wg.Wait()

			if l.ActiveGame() != nil {
				assert.True(t, l.HasPlayer(guest) && pendingGrace(m, guest.ID),
					"iter %d: the game started into a dropped seat and forfeited it without grace", i)
			}
			m.RemoveLobby(l.Code())
		}
	})
}

type countingMatchRepo struct {
	writes atomic.Int64
}

func (r *countingMatchRepo) RecordCasualMatch(context.Context, db.GameRef, []uuid.UUID, []int) error {
	r.writes.Add(1)
	return nil
}

func (r *countingMatchRepo) FinalizeRankedMatch(
	context.Context, db.GameRef, []uuid.UUID, []int, []uuid.UUID,
) (map[uuid.UUID]uint32, error) {
	r.writes.Add(1)
	return nil, nil
}

func (r *countingMatchRepo) FinalizeInterruptedMatch(
	context.Context, db.GameRef, []uuid.UUID, []int, []uuid.UUID,
) (map[uuid.UUID]uint32, error) {
	r.writes.Add(1)
	return nil, nil
}

func rankedTableInPlay(t *testing.T, repo db.MatchRepository, seats int) (*Manager, []*game.Player) {
	t.Helper()
	m := newTestManager(t, repo)
	unlimitedJoins(m)
	players := make([]*game.Player, seats)
	for s := range players {
		players[s] = mockPlayer(fmt.Sprintf("p%d", s), testutil.UID(uint64(s+1)))
	}
	l, err := m.CreateLobby(players[0], WithCardGame("testgame"), WithMaxPlayers(seats), WithRanked(true))
	require.NoError(t, err)
	for _, p := range players[1:] {
		require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), p)))
	}
	for _, p := range players {
		require.NoError(t, m.ToggleReady(p))
	}
	require.NotNil(t, l.ActiveGame())
	return m, players
}

func atTheSameMoment(players []*game.Player, fn func(*game.Player)) {
	var wg sync.WaitGroup
	gate := make(chan struct{})
	for _, p := range players {
		wg.Go(func() {
			<-gate
			fn(p)
		})
	}
	close(gate)
	wg.Wait()
}

func requireWatchersReturned(t *testing.T, m *Manager) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	require.True(t, m.watchers.Wait(ctx), "the game watcher never returned")
}

var waysEverySeatLeavesAtOnce = map[string]func(*testing.T, *Manager, []*game.Player){
	"every player leaves": func(_ *testing.T, m *Manager, players []*game.Player) {
		atTheSameMoment(players, m.LeaveLobby)
	},
	"every grace timer fires": func(t *testing.T, m *Manager, players []*game.Player) {
		t.Helper()
		for _, p := range players {
			m.DisconnectPlayer(t.Context(), p)
		}
		m.mu.Lock()
		generations := m.heldSeatsLocked(nil)
		m.mu.Unlock()
		require.Len(t, generations, len(players))
		atTheSameMoment(players, func(p *game.Player) { m.expireLeaveGen(p, generations[p.ID]) })
	},
	"the drain ends every session": func(t *testing.T, m *Manager, players []*game.Player) {
		t.Helper()
		m.BeginShutdown()
		atTheSameMoment(players, func(p *game.Player) { m.DisconnectPlayer(t.Context(), p) })
	},
}

func TestConcurrent_EverySeatLeavingAtOnceRecordsTheMatchExactlyOnce(t *testing.T) {
	t.Parallel()

	const (
		iterations = 150
		seats      = 6
	)
	for name, leaveAtOnce := range waysEverySeatLeavesAtOnce {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for i := range iterations {
				repo := &countingMatchRepo{}
				m, players := rankedTableInPlay(t, repo, seats)
				leaveAtOnce(t, m, players)
				requireWatchersReturned(t, m)
				require.Equal(t, int64(1), repo.writes.Load(), "iter %d: writes of one started match", i)
			}
		})
	}
}
