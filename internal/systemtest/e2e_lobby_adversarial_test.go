package systemtest

import (
	"math/rand/v2"
	"sync"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/lobby"

	"github.com/stretchr/testify/require"
)

func TestE2E_TenMissedCodesSpendTheJoinBudget(t *testing.T) {
	t.Parallel()
	manager, _ := newManager(t)
	prober := nPlayers(1, 1)[0]
	join := func(code string) error { return joinErr(manager.JoinLobbyByCode(t.Context(), code, prober)) }

	for range 10 {
		require.ErrorContains(t, join("nope"), "a lobby code is 8 letters and digits")
	}
	for range 10 {
		require.ErrorContains(t, join("ZZZZZZZZ"), "not found", "a malformed code costs nothing")
	}
	require.ErrorContains(t, join("ZZZZZZZZ"), "too many")

	l := openPublicTable(t, manager, nPlayers(2, 1)[0], "poker", 2)
	require.ErrorContains(t, join(l.Code()), "too many")
	require.False(t, seatedAt(l, prober))
}

func TestE2E_JoinRaces(t *testing.T) {
	t.Parallel()

	t.Run("one_seat_under_stampede", func(t *testing.T) {
		t.Parallel()
		manager, _ := newManager(t)
		host := nPlayers(1, 1)[0]
		l := openPublicTable(t, manager, host, "poker", 4)
		guest := nPlayers(2, 1)[0]

		const stampede = 16
		var wg sync.WaitGroup
		okN := make(chan int, stampede)
		start := make(chan struct{})
		for range stampede {
			wg.Go(func() {
				<-start
				if joinErr(manager.JoinLobbyByCode(t.Context(), l.Code(), guest)) == nil {
					okN <- 1
				}
			})
		}
		close(start)
		waitOrFail(t, &wg, 10*time.Second)
		close(okN)
		n := 0
		for range okN {
			n++
		}
		require.Equal(t, 1, n, "one player gets one seat")
		require.Equal(t, 2, l.Snapshot().Players())
		require.Len(t, l.Snapshot().Guests, 1)
		require.Same(t, l, manager.FindLobbyByPlayer(guest))
		assertSettled(t, manager, []string{l.Code()}, []*game.Player{host, guest})
	})

	t.Run("two_tables_one_player", func(t *testing.T) {
		t.Parallel()
		manager, _ := newManager(t)
		hosts := nPlayers(1, 2)
		a := openPublicTable(t, manager, hosts[0], "poker", 4)
		b := openPublicTable(t, manager, hosts[1], "uno", 4)

		for i := range 32 {
			p := nPlayers(10+i, 1)[0]
			var wg sync.WaitGroup
			var mu sync.Mutex
			var got []*lobby.Lobby
			for _, code := range []string{a.Code(), b.Code()} {
				wg.Go(func() {
					joined, err := manager.JoinLobbyByCode(t.Context(), code, p)
					if err != nil {
						return
					}
					mu.Lock()
					got = append(got, joined)
					mu.Unlock()
				})
			}
			waitOrFail(t, &wg, 5*time.Second)
			require.Lenf(t, got, 1, "iter %d: a player sits at one table", i)
			require.Same(t, got[0], manager.FindLobbyByPlayer(p))
			other := a
			if got[0] == a {
				other = b
			}
			require.False(t, seatedAt(other, p))
			manager.LeaveLobby(p)
			require.Nil(t, manager.FindLobbyByPlayer(p))
			require.False(t, seatedAt(a, p))
			require.False(t, seatedAt(b, p))
		}
		assertSettled(t, manager, []string{a.Code(), b.Code()}, hosts)
	})
}

func TestE2E_SettingsFlipWhileJoining(t *testing.T) {
	t.Parallel()
	manager, _ := newManager(t)
	roster := nPlayers(1, 9)
	leader := roster[0]
	l := openPublicTable(t, manager, leader, "poker", 6)
	code := l.Code()

	var wg sync.WaitGroup
	start := make(chan struct{})
	for _, p := range roster[1:] {
		wg.Go(func() {
			<-start
			_ = joinErr(manager.JoinLobbyByCode(t.Context(), code, p))
			_ = joinErr(manager.JoinLobbyByCode(t.Context(), code, p))
			_ = l.SetPrivate(p, true)
			_ = l.SetRanked(p, true)
			_ = l.SetMaxPlayers(p, 9)
		})
	}
	wg.Go(func() {
		<-start
		for _, limit := range []int{2, 4, 6, 9, 3} {
			_ = l.SetMaxPlayers(leader, limit)
			_ = l.SetPrivate(leader, true)
			_ = l.SetRanked(leader, true)
			_ = l.SetPrivate(leader, false)
			_ = l.SetRanked(leader, false)
		}
	})
	wg.Go(func() {
		<-start
		for range 40 {
			_ = manager.BrowseLobbies(leader, lobby.BrowseFilter{Slug: "poker", Mode: lobby.BrowseCasual})
			_ = manager.BrowseLobbies(leader, lobby.BrowseFilter{Mode: lobby.BrowseRanked, OnlyWithRoom: true})
			_, _ = manager.Stats()
		}
	})
	close(start)
	waitOrFail(t, &wg, 10*time.Second)

	snap := l.Snapshot()
	require.False(t, snap.InGame)
	require.False(t, snap.Private)
	require.False(t, snap.Ranked)
	require.True(t, snap.IsLeader(leader))
	require.LessOrEqual(t, snap.Players(), snap.Limit)
	require.GreaterOrEqual(t, snap.Players(), 1)
	require.Contains(t, browseCodes(manager, nil), code)
	assertSettled(t, manager, []string{code}, roster)

	if snap.Players() > 1 {
		limit := snap.Limit
		require.Error(t, l.SetMaxPlayers(leader, snap.Players()-1))
		require.Equal(t, limit, l.Snapshot().Limit)
	}
}

func TestE2E_LeaderLeavePromotesAndCodeDies(t *testing.T) {
	t.Parallel()
	manager, _ := newManager(t)

	for i := range 20 {
		ps := nPlayers(100+i*3, 3)
		l := openPublicTable(t, manager, ps[0], "poker", 4)
		require.NoError(t, joinErr(manager.JoinLobbyByCode(t.Context(), l.Code(), ps[1])))
		var wg sync.WaitGroup
		var joined error
		wg.Go(func() { manager.LeaveLobby(ps[0]) })
		wg.Go(func() { joined = joinErr(manager.JoinLobbyByCode(t.Context(), l.Code(), ps[2])) })
		waitOrFail(t, &wg, 5*time.Second)
		require.NoError(t, joined, "iter %d", i)

		require.Nil(t, manager.FindLobbyByPlayer(ps[0]))
		require.True(t, l.Snapshot().IsLeader(ps[1]), "iter %d", i)
		require.False(t, l.Snapshot().IsLeader(ps[2]))
		require.Same(t, l, manager.FindLobbyByPlayer(ps[1]))
		require.Same(t, l, manager.FindLobbyByPlayer(ps[2]))
		require.Equal(t, 2, l.Snapshot().Players())
		manager.LeaveLobby(ps[1])
		manager.LeaveLobby(ps[2])
		_, err := manager.FindLobbyByCode(l.Code())
		require.ErrorContains(t, err, "not found")
	}

	ps := nPlayers(1, 3)
	l := openPublicTable(t, manager, ps[0], "poker", 4)
	code := l.Code()
	require.NoError(t, joinErr(manager.JoinLobbyByCode(t.Context(), code, ps[1])))
	require.NoError(t, joinErr(manager.JoinLobbyByCode(t.Context(), code, ps[2])))
	require.NoError(t, l.SetRanked(ps[0], true))

	manager.LeaveLobby(ps[0])
	require.True(t, l.Snapshot().IsLeader(ps[1]))
	require.False(t, l.Snapshot().IsLeader(ps[0]))
	require.False(t, l.Snapshot().IsLeader(ps[2]))
	require.Nil(t, manager.FindLobbyByPlayer(ps[0]))
	require.True(t, l.Snapshot().Ranked, "promotion keeps the table's settings")
	require.NoError(t, l.SetPrivate(ps[1], false))
	require.ErrorIs(t, l.SetPrivate(ps[2], true), lobby.ErrRefused)
	require.ErrorIs(t, l.SetRanked(ps[0], false), lobby.ErrRefused)
	require.Contains(t, browseCodes(manager, nil), code)

	manager.LeaveLobby(ps[1])
	require.True(t, l.Snapshot().IsLeader(ps[2]))
	manager.LeaveLobby(ps[2])
	manager.LeaveLobby(ps[2])

	_, err := manager.FindLobbyByCode(code)
	require.ErrorContains(t, err, "not found")
	require.NotContains(t, browseCodes(manager, nil), code)
	playing, open := manager.Stats()
	require.Zero(t, playing)
	require.Zero(t, open)
	for _, p := range ps {
		require.Nil(t, manager.FindLobbyByPlayer(p))
		require.Error(t, joinErr(manager.JoinLobbyByCode(t.Context(), code, p)))
	}

	fresh := openPublicTable(t, manager, ps[0], "uno", 2)
	require.NotEqual(t, code, fresh.Code())
	_, err = manager.FindLobbyByCode(code)
	require.ErrorContains(t, err, "not found")
	require.Equal(t, 1, fresh.Snapshot().Players())
}

func TestE2E_ConcurrentLobbyTraffic(t *testing.T) {
	t.Parallel()
	manager, _ := newManager(t)
	hosts := nPlayers(1, 3)
	floaters := nPlayers(10, 12)
	everyone := make([]*game.Player, 0, len(hosts)+len(floaters))
	everyone = append(everyone, hosts...)
	everyone = append(everyone, floaters...)

	codes := make([]string, len(hosts))
	for i, h := range hosts {
		codes[i] = openPublicTable(t, manager, h, "poker", 4).Code()
	}
	removeAtCleanup(t, manager, codes...)

	var wg sync.WaitGroup
	for seed := range 8 {
		wg.Go(func() {
			rng := rand.New(rand.NewPCG(uint64(seed+1), 0xC0FFEE))
			for range 40 {
				p := everyone[rng.IntN(len(everyone))]
				code := codes[rng.IntN(len(codes))]
				switch rng.IntN(5) {
				case 0:
					_, _ = manager.JoinLobbyByCode(t.Context(), code, p)
				case 1:
					manager.LeaveLobby(p)
				case 2:
					_ = manager.ToggleReady(p)
				case 3:
					manager.DisconnectPlayer(t.Context(), p)
					manager.ResumePlayer(t.Context(), p)
				default:
					_ = manager.BrowseLobbies(p, lobby.BrowseFilter{Slug: "poker", OnlyWithRoom: true})
					_, _ = manager.Stats()
					_ = manager.GamesOnOffer()
				}
			}
		})
	}
	waitOrFail(t, &wg, 20*time.Second)
	assertSettled(t, manager, codes, everyone)
}

func TestE2E_ReconnectOverlap(t *testing.T) {
	t.Parallel()
	manager, _ := newManager(t)
	l, _, players := startFilledLobby(t, manager, "poker", 2, false)
	guest := players[1]
	other := nPlayers(50, 1)[0]

	for range 25 {
		manager.DisconnectPlayer(t.Context(), guest)
		var wg sync.WaitGroup
		wg.Go(func() { manager.ResumePlayer(t.Context(), guest) })
		wg.Go(func() { manager.ResumePlayer(t.Context(), guest) })
		waitOrFail(t, &wg, 5*time.Second)
		require.Same(t, l, manager.FindLobbyByPlayer(guest))
		require.True(t, seatedAt(l, guest))
		require.Equal(t, 2, l.Snapshot().Players())
	}

	for range 25 {
		var wg sync.WaitGroup
		wg.Go(func() { manager.DisconnectPlayer(t.Context(), guest) })
		wg.Go(func() { manager.ResumePlayer(t.Context(), guest) })
		waitOrFail(t, &wg, 5*time.Second)
		require.Same(t, l, manager.FindLobbyByPlayer(guest))
		require.Equal(t, 2, l.Snapshot().Players())
		require.False(t, seatedAt(l, other))
	}

	require.Error(t, joinErr(manager.JoinLobbyByCode(t.Context(), l.Code(), guest)))
	_, err := manager.CreateLobby(guest, lobby.WithCardGame("uno"))
	require.ErrorIs(t, err, lobby.ErrRefused)
	require.Same(t, l, manager.FindLobbyByPlayer(guest))
	assertSettled(t, manager, []string{l.Code()}, players)
}

func TestE2E_CatalogGamesTakeClockSteps(t *testing.T) {
	t.Parallel()
	for _, entry := range catalog.Games {
		t.Run(entry.Slug, func(t *testing.T) {
			t.Parallel()
			manager, _ := newManager(t)
			l, engine, players := startFilledLobby(t, manager, entry.Slug, entry.MinPlayers, false)
			clockSteps(t, engine, 8)
			require.False(t, engine.IsFinished(), "a few clock steps must not play out the match")
			require.NotNil(t, l.ActiveGame())
			for _, p := range players {
				require.Same(t, l, manager.FindLobbyByPlayer(p))
			}
			require.Equal(t, entry.MinPlayers, l.Snapshot().Players())
		})
	}
}

func openPublicTable(t *testing.T, m *lobby.Manager, leader *game.Player, slug string, maxPlayers int) *lobby.Lobby {
	t.Helper()
	l, err := m.CreateLobby(leader,
		lobby.WithCardGame(slug),
		lobby.WithMaxPlayers(maxPlayers),
		lobby.WithPrivate(false),
	)
	require.NoError(t, err)
	return l
}

func assertSettled(t *testing.T, m *lobby.Manager, codes []string, players []*game.Player) {
	t.Helper()
	known := make(map[string]*game.Player, len(players))
	for _, p := range players {
		known[p.ID] = p
	}
	seated := make(map[string]string)
	live := 0
	for _, code := range codes {
		l, err := m.FindLobbyByCode(code)
		if err != nil {
			continue
		}
		live++
		snap := l.Snapshot()
		require.NotNil(t, snap.Leader.Player)
		require.LessOrEqual(t, snap.Players(), snap.Limit, "table %s over cap", code)
		seats := make([]*game.Player, 0, snap.Players())
		seats = append(seats, snap.Leader.Player)
		for _, g := range snap.Guests {
			require.False(t, snap.IsLeader(g.Player), "table %s has two leaders", code)
			seats = append(seats, g.Player)
		}
		seen := make(map[string]struct{}, len(seats))
		for _, p := range seats {
			require.NotNil(t, p)
			_, dup := seen[p.ID]
			require.Falsef(t, dup, "duplicate seat %s at %s", p.ID, code)
			seen[p.ID] = struct{}{}
			require.Contains(t, known, p.ID, "ghost seat %s at %s", p.ID, code)
			prev, ok := seated[p.ID]
			require.Falsef(t, ok, "%s sits at %s and %s", p.ID, prev, code)
			seated[p.ID] = code
			require.Same(t, l, m.FindLobbyByPlayer(p))
			require.True(t, seatedAt(l, p))
		}
	}
	playing, open := m.Stats()
	require.Equal(t, live, playing+open, "stats do not match the tables still findable by code")
	for _, p := range players {
		l := m.FindLobbyByPlayer(p)
		if l == nil {
			require.NotContains(t, seated, p.ID)
			continue
		}
		require.Equal(t, l.Code(), seated[p.ID])
		require.True(t, seatedAt(l, p))
	}
}
