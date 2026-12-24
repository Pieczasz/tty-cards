package lobby

import (
	"context"
	"runtime"
	"testing"
	"testing/cryptotest"
	"time"

	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/ratelimit"

	"github.com/Pieczasz/tty-cards/internal/testutil"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestManager_New(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)
	leader := mockPlayer("p1", testutil.UID(1))

	l, err := m.CreateLobby(leader, WithMaxPlayers(3), WithPrivate(false), WithCardGame("testgame"))
	require.NoError(t, err)
	assert.NotNil(t, l)

	assert.Equal(t, leader, l.Snapshot().Leader.Player)
	assert.Equal(t, 3, l.Snapshot().Limit)
	assert.False(t, l.Snapshot().Private)

	assert.Len(t, l.Code(), 8)
	assert.Equal(t, l, m.FindLobbyByPlayer(leader))

	_, err = m.CreateLobby(leader, WithCardGame("testgame"))
	require.ErrorIs(t, err, errAlreadyInLobby)

	_, err = m.CreateLobby(mockPlayer("p2", testutil.UID(2)))
	require.ErrorIs(t, err, errNoCardGame)
}

func TestManager_JoinLobbyByCode(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)
	leader := mockPlayer("p1", testutil.UID(1))
	guest1 := mockPlayer("g1", testutil.UID(2))
	guest2 := mockPlayer("g2", testutil.UID(3))

	l, err := m.CreateLobby(leader, WithMaxPlayers(2), WithCardGame("testgame"))
	require.NoError(t, err)

	err = joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest1))
	require.NoError(t, err)
	assert.True(t, l.HasPlayer(guest1))
	assert.Equal(t, 2, l.Snapshot().Players())

	err = joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest2))
	require.ErrorIs(t, err, errLobbyFull)

	err = joinErr(m.JoinLobbyByCode(t.Context(), "FAKE12XX", guest2))
	require.ErrorIs(t, err, errLobbyNotFound)

	err = joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest1))
	require.ErrorIs(t, err, errAlreadyInLobby)
}

func TestManager_LeaveLobby(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)
	leader := mockPlayer("p1", testutil.UID(1))
	guest1 := mockPlayer("g1", testutil.UID(2))
	guest2 := mockPlayer("g2", testutil.UID(3))

	l, _ := m.CreateLobby(leader, WithMaxPlayers(3), WithCardGame("testgame"))
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest1)))
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest2)))

	m.LeaveLobby(guest1)
	assert.False(t, l.HasPlayer(guest1))
	assert.Equal(t, 2, l.Snapshot().Players())
	assert.Nil(t, m.FindLobbyByPlayer(guest1))

	m.LeaveLobby(leader)
	assert.False(t, l.HasPlayer(leader))
	assert.Equal(t, guest2, l.Snapshot().Leader.Player)
	assert.Nil(t, m.FindLobbyByPlayer(leader))

	m.LeaveLobby(guest2)
	_, err := m.FindLobbyByCode(l.Code())
	require.ErrorIs(t, err, errLobbyNotFound)
}

func TestManager_BrowseLobbies_ListsOnlyPublicTables(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)

	p1 := mockPlayer("p1", testutil.UID(1))
	p2 := mockPlayer("p2", testutil.UID(2))
	p3 := mockPlayer("p3", testutil.UID(3))

	l1, _ := m.CreateLobby(p1, WithPrivate(false), WithCardGame("testgame"))
	l2, _ := m.CreateLobby(p2, WithPrivate(true), WithCardGame("testgame"))
	l3, _ := m.CreateLobby(p3, WithPrivate(false), WithCardGame("testgame"))

	public := m.BrowseLobbies(nil, BrowseFilter{})
	assert.Len(t, public, 2)

	codes := []string{public[0].Code, public[1].Code}
	assert.Contains(t, codes, l1.Code())
	assert.Contains(t, codes, l3.Code())
	assert.NotContains(t, codes, l2.Code())
}

func TestManager_GenerateLobbyCode(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)

	m.mu.Lock()
	code, err := m.generateLobbyCodeLocked()
	m.mu.Unlock()
	require.NoError(t, err)
	assert.True(t, validCode(code), "a generated code must pass the join check: %q", code)
}

//nolint:paralleltest // seeds the process-wide crypto/rand
func TestManager_CreateLobbyRefusesATableWithoutACode(t *testing.T) {
	m := newTestManager(t, nil)
	cryptotest.SetGlobalRandom(t, 1)
	for _, p := range testutil.Players(lobbyCodeAttempts) {
		_, err := m.CreateLobby(p, WithCardGame("testgame"))
		require.NoError(t, err)
	}

	cryptotest.SetGlobalRandom(t, 1)
	_, err := m.CreateLobby(mockPlayer("late", testutil.UID(99)), WithCardGame("testgame"))
	require.ErrorContains(t, err, "generate lobby code")
}

func TestManager_BrowseLobbiesCacheAndSorting(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)

	p1 := mockPlayer("p1", testutil.UID(1))
	p2 := mockPlayer("p2", testutil.UID(2))

	_, _ = m.CreateLobby(p1, WithPrivate(false), WithCardGame("crazyeights"))

	p2.Ratings = map[string]uint32{"crazyeights": 3000}

	public1 := m.BrowseLobbies(p2, BrowseFilter{})
	assert.Len(t, public1, 1)

	public2 := m.BrowseLobbies(p2, BrowseFilter{})
	assert.Equal(t, public1[0].Code, public2[0].Code)
}

func TestManager_RejectMidGameJoin(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)
	leader := mockPlayer("p1", testutil.UID(1))
	guest := mockPlayer("p2", testutil.UID(2))
	late := mockPlayer("p3", testutil.UID(3))

	cardGame := "mockgame"
	l, err := m.CreateLobby(leader, WithMaxPlayers(4), WithCardGame(cardGame))
	require.NoError(t, err)
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))

	require.NoError(t, m.ToggleReady(leader))
	require.NoError(t, m.ToggleReady(guest))
	assert.Equal(t, inGame, l.state)

	err = joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), late))
	require.ErrorIs(t, err, errNotAccepting)
}

func TestManager_Kick(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)
	leader := mockPlayer("p1", testutil.UID(1))
	guest := mockPlayer("p2", testutil.UID(2))
	guest2 := mockPlayer("p4", testutil.UID(4))
	intruder := mockPlayer("p3", testutil.UID(3))

	l, err := m.CreateLobby(leader, WithMaxPlayers(4), WithCardGame("testgame"))
	require.NoError(t, err)
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest2)))

	require.ErrorIs(t, m.Kick(guest, leader), errNotLeader)
	require.ErrorIs(t, m.Kick(intruder, guest), errNotInLobby)
	require.ErrorIs(t, m.Kick(leader, leader), errKickSelf)
	require.ErrorContains(t, m.Kick(nil, guest), "required")
	require.NoError(t, m.Kick(leader, guest))
	assert.False(t, l.HasPlayer(guest))
	assert.Nil(t, m.FindLobbyByPlayer(guest))
	assert.True(t, l.HasPlayer(guest2))
	require.ErrorIs(t, m.Kick(leader, guest), errGuestGone)
}

func TestKick_KeepsTheKickedPlayerOutOfThatLobbyOnly(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)
	host, otherHost, kicked := mockPlayer("p1", testutil.UID(1)), mockPlayer("p2", testutil.UID(2)), mockPlayer("p3", testutil.UID(3))
	l, err := m.CreateLobby(host, WithMaxPlayers(4), WithCardGame("testgame"))
	require.NoError(t, err)
	elsewhere, err := m.CreateLobby(otherHost, WithMaxPlayers(4), WithCardGame("testgame"))
	require.NoError(t, err)
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), kicked)))
	require.NoError(t, m.Kick(host, kicked))

	err = joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), kicked))

	require.ErrorIs(t, err, errKicked)
	require.ErrorIs(t, err, ErrRefused)
	assert.False(t, l.HasPlayer(kicked))
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), elsewhere.Code(), kicked)))
}

func TestManager_JoinLobbyByCode_RateLimit(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)
	m.joinLimiter = ratelimit.New(2, time.Minute)

	leader := mockPlayer("leader", testutil.UID(1))
	joiner := mockPlayer("joiner", testutil.UID(2))
	l, err := m.CreateLobby(leader, WithMaxPlayers(4), WithCardGame("testgame"))
	require.NoError(t, err)

	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), joiner)))
	m.LeaveLobby(joiner)

	other := mockPlayer("other", testutil.UID(3))
	_, err = m.CreateLobby(other, WithMaxPlayers(4), WithCardGame("testgame2"))
	require.NoError(t, err)

	require.ErrorIs(t, joinErr(m.JoinLobbyByCode(t.Context(), "ZZZZZZZZ", joiner)), errLobbyNotFound)
	err = joinErr(m.JoinLobbyByCode(t.Context(), "ZZZZZZZZ", joiner))
	require.ErrorIs(t, err, errJoinRateLimited)
}

func TestValidLobbyCode(t *testing.T) {
	t.Parallel()
	assert.True(t, validCode("ABCD1234"))
	assert.False(t, validCode("short"))
	assert.False(t, validCode("abcd1234"))
	assert.False(t, validCode("ABCD-234"))
}

func TestManager_BrowseLobbies_ClosestRatingFirst(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)

	p1 := mockPlayer("p1", testutil.UID(1))
	p1.Ratings = map[string]uint32{"game": 1000}

	p2 := mockPlayer("p2", testutil.UID(2))
	p2.Ratings = map[string]uint32{"game": 2000}

	p3 := mockPlayer("p3", testutil.UID(3))
	p3.Ratings = map[string]uint32{"game": 3000}

	l1, _ := m.CreateLobby(p1, WithPrivate(false), WithCardGame("game"))
	l2, _ := m.CreateLobby(p2, WithPrivate(false), WithCardGame("game"))

	public := m.BrowseLobbies(p3, BrowseFilter{})
	assert.Len(t, public, 2)
	assert.Equal(t, l2.Code(), public[0].Code)
	assert.Equal(t, l1.Code(), public[1].Code)
}

func TestManager_WaitForFinalizers(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)

	assert.True(t, m.WaitForFinalizers(time.Second), "nothing in flight drains immediately")

	m = newTestManager(t, nil)
	release := enterGame(t, m)
	runWithTimeout(t, 5*time.Second, func() {
		assert.False(t, m.WaitForFinalizers(50*time.Millisecond), "a game in play blocks the drain")
	})

	release()
	assert.True(t, m.WaitForFinalizers(time.Second), "drains once its watcher is done")
}

func TestManager_WaitForFinalizers_StopsNewGames(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)
	release := enterGame(t, m)

	drained := make(chan bool, 1)
	go func() {
		drained <- m.WaitForFinalizers(time.Second)
	}()

	require.Eventually(t, m.shuttingDown.Load, time.Second, time.Millisecond,
		"the drain began without marking shutdown")
	late, ok := m.watchers.Enter()
	late()
	assert.False(t, ok, "a game cannot start after the drain begins")

	release()
	assert.True(t, <-drained, "the drain waits for the game already in play")
}

func TestManager_Shutdown_ClosesGateBeforeFlag(t *testing.T) {
	t.Parallel()
	for name, begin := range map[string]func(*Manager){
		"BeginShutdown":     (*Manager).BeginShutdown,
		"WaitForFinalizers": func(m *Manager) { m.WaitForFinalizers(time.Second) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for range 500 {
				m := newTestManager(t, nil)
				done := make(chan struct{})
				go func() {
					defer close(done)
					begin(m)
				}()
				for !m.shuttingDown.Load() {
					runtime.Gosched()
				}
				release, ok := m.watchers.Enter()
				release()
				<-done
				require.False(t, ok, "a game was admitted after shuttingDown was set")
			}
		})
	}
}

func enterGame(t *testing.T, m *Manager) func() {
	t.Helper()
	release, ok := m.watchers.Enter()
	require.True(t, ok, "the gate refused a game before shutdown")
	return release
}

func FuzzJoinLobbyByCode(f *testing.F) {
	f.Add("")
	f.Add("ABCD1234")
	f.Add("abcd1234")
	f.Add("../../etc/passwd")
	f.Add("' OR 1=1 --")
	f.Add("ABCD123\x00")

	f.Fuzz(func(t *testing.T, code string) {
		m := newTestManager(t, nil)
		host := &game.Player{ID: "host", UserID: testutil.UID(1)}
		l, err := m.CreateLobby(host, WithCardGame("poker"), WithMaxPlayers(4))
		require.NoError(t, err)

		joiner := &game.Player{ID: "joiner", UserID: testutil.UID(2)}
		err = joinErr(m.JoinLobbyByCode(t.Context(), code, joiner))

		if code == l.Code() {
			require.NoError(t, err, "the real code must work")
			assert.True(t, l.HasPlayer(joiner))
			return
		}
		require.Error(t, err, "only the issued code may join")
		assert.False(t, l.HasPlayer(joiner), "a rejected code must not add the player")
		assert.Nil(t, m.FindLobbyByPlayer(joiner), "a rejected join leaves no membership")
	})
}

func TestNewManager_ANilRegistryIsAWiringBug(t *testing.T) {
	t.Parallel()
	assert.PanicsWithValue(t, "lobby.NewManager: nil game registry", func() {
		NewManager(t.Context(), nil, nil)
	})
}

func TestFinalize_WriteOutlivesACancelledAppContext(t *testing.T) {
	t.Parallel()
	seats := []*game.Player{mockPlayer("a", testutil.UID(1)), mockPlayer("b", testutil.UID(2))}
	repo := new(MockMatchRepo)
	repo.On("RecordCasualMatch", mock.MatchedBy(func(ctx context.Context) bool {
		_, hasDeadline := ctx.Deadline()
		return ctx.Err() == nil && hasDeadline
	}), gameRef("Mock"), seatsOf(testutil.UID(1), testutil.UID(2))).Return(nil).Once()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	engine := game.NewEngine(&stubRules{}, seats)
	t.Cleanup(engine.Close)

	matchRecorder{repo}.record(ctx, finishedGame{finalizeRequest{
		lobbyCode: "FFFFFFFF", game: gameRef("Mock"), startedAt: time.Now(),
	}, engine, game.EndReasonWin}, false)

	repo.AssertExpectations(t)
}

func TestManager_BrowseLobbiesReuseTheScanUntilSomethingChanges(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)

	_, err := m.CreateLobby(mockPlayer("p1", testutil.UID(1)), WithPrivate(false), WithCardGame("testgame"))
	require.NoError(t, err)
	require.Len(t, m.BrowseLobbies(nil, BrowseFilter{}), 1)

	before := m.browse.epoch

	require.Len(t, m.BrowseLobbies(nil, BrowseFilter{}), 1)
	assert.Equal(t, before, m.browse.epoch, "a second browse with nothing changed reuses the scan")
}

func TestManager_BrowseLobbiesKeepTheScanWhenTheOfferedSetIsUnchanged(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)
	host := mockPlayer("pub", testutil.UID(9))
	pub := openTable(t, m, "pub", testutil.UID(9), "mockgame", 0)
	leader := mockPlayer("p1", testutil.UID(1))
	priv, err := m.CreateLobby(leader, WithCardGame("mockgame"))
	require.NoError(t, err)
	require.Len(t, m.BrowseLobbies(nil, BrowseFilter{}), 1)
	before := m.browse.epoch

	require.NoError(t, m.ToggleReady(leader))
	require.NotNil(t, priv.ActiveGame())
	require.NoError(t, pub.SetRanked(host, true))
	require.NoError(t, pub.SetMaxPlayers(host, 3))

	entries := m.BrowseLobbies(nil, BrowseFilter{})
	require.Len(t, entries, 1)
	assert.True(t, entries[0].Ranked, "settings are read live")
	assert.Equal(t, 3, entries[0].MaxPlayers)
	assert.Equal(t, before, m.browse.epoch, "an unchanged offered set rescanned")
}

func TestManager_BrowseLobbiesSeeChangesImmediately(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)

	first, err := m.CreateLobby(mockPlayer("p1", testutil.UID(1)), WithPrivate(false), WithCardGame("testgame"))
	require.NoError(t, err)
	require.Len(t, m.BrowseLobbies(nil, BrowseFilter{}), 1)

	_, err = m.CreateLobby(mockPlayer("p2", testutil.UID(2)), WithPrivate(false), WithCardGame("testgame"))
	require.NoError(t, err)
	assert.Len(t, m.BrowseLobbies(nil, BrowseFilter{}), 2, "a new table is offered at once")

	m.RemoveLobby(first.Code())
	assert.Len(t, m.BrowseLobbies(nil, BrowseFilter{}), 1, "and a closed one stops being offered")
}

func TestManager_BrowseLobbiesDropTablesThatStartPlaying(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)
	leader := mockPlayer("p1", testutil.UID(1))
	guest := mockPlayer("p2", testutil.UID(2))

	l, err := m.CreateLobby(leader, WithPrivate(false), WithMaxPlayers(2), WithCardGame("mock"))
	require.NoError(t, err)
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))
	require.Len(t, m.BrowseLobbies(nil, BrowseFilter{}), 1)

	require.NoError(t, m.ToggleReady(leader))
	require.NoError(t, m.ToggleReady(guest))
	require.Equal(t, inGame, l.state)

	assert.Empty(t, m.BrowseLobbies(nil, BrowseFilter{}), "a table in play is not on offer")
}

func TestManager_RemoveLobbyClosesSubscribers(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)
	leader := mockPlayer("p1", testutil.UID(1))
	guest := mockPlayer("p2", testutil.UID(2))

	l, err := m.CreateLobby(leader, WithMaxPlayers(4), WithCardGame("testgame"))
	require.NoError(t, err)
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))

	ch, err := l.Subscribe(leader.ID)
	require.NoError(t, err)

	m.RemoveLobby(l.Code())

	select {
	case _, ok := <-ch:
		assert.False(t, ok, "every subscriber must be closed with the lobby")
	case <-time.After(time.Second):
		t.Fatal("RemoveLobby left a subscriber open")
	}

	m.mu.RLock()
	defer m.mu.RUnlock()
	assert.Empty(t, m.lobbies)
	assert.Empty(t, m.playerLobby, "both the leader and the guest are released")
}

func TestManager_BrowseLobbies_IgnoresUnnamedRankings(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)

	weak, err := m.CreateLobby(mockPlayer("weak", testutil.UID(1)), WithPrivate(false), WithCardGame("crazyeights"))
	require.NoError(t, err)
	strongLeader := mockPlayer("strong", testutil.UID(2))
	strongLeader.Ratings = map[string]uint32{"crazyeights": 3000}
	strong, err := m.CreateLobby(strongLeader, WithPrivate(false), WithCardGame("crazyeights"))
	require.NoError(t, err)

	browser := mockPlayer("browser", testutil.UID(3))
	browser.Ratings = map[string]uint32{"crazyeights": 3000}

	public := m.BrowseLobbies(browser, BrowseFilter{})

	require.Len(t, public, 2)
	assert.Equal(t, strong.Code(), public[0].Code, "the closest table by the player's own rating comes first")
	assert.Equal(t, weak.Code(), public[1].Code)
}

func TestManager_Stats(t *testing.T) {
	t.Parallel()

	m, playing, _, _ := startedGame(t)
	waiting, err := m.CreateLobby(mockPlayer("p9", testutil.UID(9)), WithCardGame("mock"))
	require.NoError(t, err)

	inGame, open := m.Stats()
	assert.Equal(t, 1, inGame, "the running hand was not counted")
	assert.Equal(t, 1, open, "the open table was not counted")

	m.RemoveLobby(playing.Code())
	m.RemoveLobby(waiting.Code())
	inGame, open = m.Stats()
	assert.Zero(t, inGame)
	assert.Zero(t, open)
}

func TestLobby_IsLeader(t *testing.T) {
	t.Parallel()
	m, l := newTestLobby(t, 3)
	leader := l.Snapshot().Leader.Player
	guest := mockPlayer("p2", testutil.UID(2))
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))

	assert.True(t, l.Snapshot().IsLeader(leader))
	assert.False(t, l.Snapshot().IsLeader(guest))

	m.LeaveLobby(leader)
	assert.True(t, l.Snapshot().IsLeader(guest))
}

func TestManager_NilPlayerIsANoOp(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)
	assert.NotPanics(t, func() {
		m.LeaveLobby(nil)
		m.DisconnectPlayer(t.Context(), nil)
		m.ResumePlayer(t.Context(), nil)
	})
}

func TestManager_CreateLobby_HoldsTheTableToItsGame(t *testing.T) {
	t.Parallel()
	games := game.NewRegistry(
		game.Module{Name: "Duel", Slug: "duel", MinPlayers: 2, MaxPlayers: 2, Factory: func() game.Rules { return stubRules{} }},
		game.Module{Name: "Table", Slug: "table", MinPlayers: 3, MaxPlayers: 6, Factory: func() game.Rules { return stubRules{} }},
	)
	tests := []struct {
		name      string
		opts      []Option
		wantSeats int
		wantErr   string
		wantIs    error
	}{
		{name: "the default fits a game that deals for fewer", opts: []Option{WithCardGame("duel")}, wantSeats: 2},
		{name: "the default inside the range is kept", opts: []Option{WithCardGame("table")}, wantSeats: 4},
		{name: "the game's minimum is allowed", opts: []Option{WithCardGame("table"), WithMaxPlayers(3)}, wantSeats: 3},
		{name: "the game's maximum is allowed", opts: []Option{WithCardGame("table"), WithMaxPlayers(6)}, wantSeats: 6},
		{
			name: "below the game's minimum", opts: []Option{WithCardGame("table"), WithMaxPlayers(2)},
			wantErr: "between 3 and 6",
		},
		{
			name: "above the game's maximum", opts: []Option{WithCardGame("duel"), WithMaxPlayers(3)},
			wantErr: "between 2 and 2",
		},
		{name: "a game the server does not offer", opts: []Option{WithCardGame("missing")}, wantIs: errUnknownGame},
		{name: "no game at all", wantIs: errNoCardGame},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := newManagerFor(t, nil, games)
			leader := mockPlayer("p1", testutil.UID(1))

			l, err := m.CreateLobby(leader, tt.opts...)

			if tt.wantSeats > 0 {
				require.NoError(t, err)
				assert.Equal(t, tt.wantSeats, l.Snapshot().Limit)
				return
			}
			if tt.wantIs != nil {
				require.ErrorIs(t, err, tt.wantIs)
			} else {
				require.ErrorContains(t, err, tt.wantErr)
			}
			assert.Nil(t, l)
			assert.Nil(t, m.FindLobbyByPlayer(leader), "a refused table still seated its leader")
		})
	}
}

func TestManager_FindLobbyByCode_RefusesAMalformedCode(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)
	_, err := m.FindLobbyByCode("abc")
	require.ErrorIs(t, err, errInvalidCode)
}

func TestManager_RemoveLobby_UnknownCodeIsANoOp(t *testing.T) {
	t.Parallel()
	m, l := newTestLobby(t, 2)

	m.RemoveLobby("ZZZZZZZZ")

	found, err := m.FindLobbyByCode(l.Code())
	require.NoError(t, err)
	assert.Equal(t, l, found)
	assert.Equal(t, l, m.FindLobbyByPlayer(l.Snapshot().Leader.Player))
}

func TestManager_LeaveLobby_DropsAStaleIndexEntry(t *testing.T) {
	t.Parallel()
	m, l := newTestLobby(t, 2)
	stranger := mockPlayer("p9", testutil.UID(9))
	events, err := l.Subscribe(l.Snapshot().Leader.Player.ID)
	require.NoError(t, err)
	m.mu.Lock()
	m.playerLobby[stranger.ID] = l
	m.mu.Unlock()

	m.LeaveLobby(stranger)

	m.mu.RLock()
	_, indexed := m.playerLobby[stranger.ID]
	m.mu.RUnlock()
	assert.False(t, indexed, "the stale entry survived the leave")
	assert.Equal(t, 1, l.Snapshot().Players())
	assert.Empty(t, drainEventTypes(events), "a leave that moved nobody was broadcast")
}
