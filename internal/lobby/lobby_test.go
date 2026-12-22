package lobby

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/broadcaster"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/elo"
	"github.com/Pieczasz/tty-cards/internal/game"

	"uuid"

	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func gameRegistry(name string, rules game.Rules) *game.Registry {
	return boundedRegistry(name, rules, 1, 9)
}

func boundedRegistry(name string, rules game.Rules, minP, maxP int) *game.Registry {
	return game.NewRegistry(game.Module{
		Name:       name,
		Slug:       strings.ToLower(name),
		MinPlayers: minP,
		MaxPlayers: maxP,
		Factory:    func() game.Rules { return rules },
	})
}

type MockRules struct {
	mock.Mock
}

func (m *MockRules) OnGameStart(state *game.State) error { return m.Called(state).Error(0) }
func (m *MockRules) ValidateAction(state *game.State, action game.Action) error {
	return m.Called(state, action).Error(0)
}
func (m *MockRules) ApplyAction(state *game.State, action game.Action) error {
	m.Called(state, action)
	return nil
}
func (m *MockRules) CheckWinCondition(state *game.State) bool { return m.Called(state).Bool(0) }
func (m *MockRules) TimeoutAction(state *game.State) game.Action {
	action, _ := m.Called(state).Get(0).(game.Action)
	return action
}

func (m *MockRules) Standings(state *game.State) []game.Standing {
	return ranked(m.Called(state).Get(0).([]*game.Player))
}

func ranked(players []*game.Player) []game.Standing {
	out := make([]game.Standing, len(players))
	for i, p := range players {
		out[i] = game.Standing{Player: p, Place: i + 1}
	}
	return out
}

type MockMatchRepo struct {
	mock.Mock
}

func (m *MockMatchRepo) RecordCasualMatch(
	ctx context.Context, ref db.GameRef, orderedUserIDs []uuid.UUID, places []int,
) error {
	return m.Called(ctx, ref, orderedUserIDs, places).Error(0)
}

func (m *MockMatchRepo) FinalizeRankedMatch(
	ctx context.Context, ref db.GameRef, orderedUserIDs []uuid.UUID, places []int, leavers []uuid.UUID,
) (map[uuid.UUID]uint32, error) {
	return finalized(m.Called(ctx, ref, orderedUserIDs, places, leavers))
}

func (m *MockMatchRepo) FinalizeInterruptedMatch(
	ctx context.Context, ref db.GameRef, orderedUserIDs []uuid.UUID, places []int, leavers []uuid.UUID,
) (map[uuid.UUID]uint32, error) {
	return finalized(m.Called(ctx, ref, orderedUserIDs, places, leavers))
}

func finalized(args mock.Arguments) (map[uuid.UUID]uint32, error) {
	if len(args) == 1 {
		return nil, args.Error(0)
	}
	ratings, _ := args.Get(0).(map[uuid.UUID]uint32)
	return ratings, args.Error(1)
}

func gameRef(name string) db.GameRef {
	return db.GameRef{Slug: strings.ToLower(name), Name: name}
}

var testGames = func() *game.Registry {
	names := []string{
		"TestGame", "TestGame2", "Game", "Mock", "Mock2", "MockGame",
		"CrazyEights", "Poker", "Uno", "Hidden",
	}
	mods := make([]game.Module, len(names))
	for i, name := range names {
		mods[i] = game.Module{
			Name: name, Slug: strings.ToLower(name), MinPlayers: 1, MaxPlayers: 10,
			Factory: func() game.Rules { return stubRules{} },
		}
	}
	return game.NewRegistry(mods...)
}()

func newTestManager(tb testing.TB, repo db.MatchRepository) *Manager {
	tb.Helper()
	return newManagerFor(tb, repo, testGames)
}

// Only RemoveLobby ends a started game's watcher; without this teardown goleak trips.
func newManagerFor(tb testing.TB, repo db.MatchRepository, games *game.Registry) *Manager {
	tb.Helper()
	m := NewManager(tb.Context(), repo, games)
	tb.Cleanup(func() {
		m.mu.RLock()
		codes := slices.Collect(maps.Keys(m.lobbies))
		m.mu.RUnlock()
		for _, code := range codes {
			m.RemoveLobby(code)
		}
	})
	return m
}

func mockPlayer(id string, dbID uuid.UUID) *game.Player {
	return &game.Player{ID: id, UserID: dbID}
}

func TestLobby_ToggleReady(t *testing.T) {
	t.Parallel()
	mockRules := new(MockRules)
	m := newManagerFor(t, nil, boundedRegistry("MockGame", mockRules, 2, 4))
	leader := mockPlayer("p1", testutil.UID(1))
	guest := mockPlayer("p2", testutil.UID(2))

	cardGame := "mockgame"
	l, err := m.CreateLobby(leader, WithMaxPlayers(4), WithCardGame(cardGame))
	require.NoError(t, err)
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))

	mockRules.On("OnGameStart", mock.Anything).Return(nil)

	err = m.ToggleReady(leader)
	require.NoError(t, err)
	assert.True(t, l.Snapshot().Leader.Ready)
	assert.Equal(t, waiting, l.state)

	err = m.ToggleReady(guest)
	require.NoError(t, err)

	assert.Equal(t, inGame, l.state)
	assert.NotNil(t, l.activeEngine)

	mockRules.AssertExpectations(t)
}

func TestLobby_SettersAndGetters(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)
	leader := mockPlayer("p1", testutil.UID(1))

	cardGame := "crazyeights"
	l, err := m.CreateLobby(leader, WithCardGame(cardGame), WithPrivate(true), WithRanked(true))
	require.NoError(t, err)

	assert.Equal(t, cardGame, l.options.cardGame)
	assert.True(t, l.Snapshot().Private)
	assert.True(t, l.Snapshot().Ranked)

	require.NoError(t, l.SetPrivate(leader, false))
	assert.False(t, l.Snapshot().Private)

	require.NoError(t, l.SetRanked(leader, false))
	assert.False(t, l.Snapshot().Ranked)

	require.NoError(t, l.SetMaxPlayers(leader, 5))
	assert.Equal(t, 5, l.Snapshot().Limit)
}

func TestLobby_DefaultCasual(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)
	leader := mockPlayer("leader", testutil.UID(1))
	l, err := m.CreateLobby(leader, WithCardGame("testgame"))
	require.NoError(t, err)
	assert.False(t, l.Snapshot().Ranked, "new lobbies default to casual to limit Elo farming under open registration")
}

func TestLobby_BasicGetters(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)
	leader := mockPlayer("leader", testutil.UID(1))

	cardGame := "crazyeights"
	l, err := m.CreateLobby(leader, WithCardGame(cardGame), WithPrivate(true), WithMaxPlayers(4))
	require.NoError(t, err)

	assert.Equal(t, cardGame, l.Snapshot().Slug)
	assert.Equal(t, "CrazyEights", l.Snapshot().GameName, "the name is the registry's, for display")
	assert.Len(t, l.Code(), 8)
	assert.NotNil(t, l.broadcaster)
	assert.Empty(t, l.Snapshot().Guests)
	assert.Equal(t, 4, l.Snapshot().Limit)
	assert.True(t, l.Snapshot().Private)

	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), mockPlayer("guest", testutil.UID(2)))))
	assert.Len(t, l.Snapshot().Guests, 1)
	assert.Nil(t, l.ActiveGame(), "a waiting table has no game to land in")
}

func TestLobby_StartGameAndBroadcasterEvents(t *testing.T) {
	t.Parallel()
	mockRepo := new(MockMatchRepo)
	mockRules := new(MockRules)
	m := newManagerFor(t, mockRepo, boundedRegistry("MockGame", mockRules, 2, 4))
	leader := mockPlayer("leader", testutil.UID(1))
	guest := mockPlayer("guest", testutil.UID(2))

	cardGame := "mockgame"
	l, err := m.CreateLobby(leader, WithMaxPlayers(2), WithCardGame(cardGame), WithRanked(true))
	require.NoError(t, err)
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))

	mockRules.On("OnGameStart", mock.Anything).Return(nil)
	mockRules.On("CheckWinCondition", mock.Anything).Return(true)
	acceptAnyAction(mockRules)
	mockRules.On("Standings", mock.Anything).Return([]*game.Player{leader, guest})

	done := make(chan struct{})
	mockRepo.On("FinalizeRankedMatch", mock.Anything, gameRef("MockGame"), []uuid.UUID{testutil.UID(1), testutil.UID(2)}, mock.Anything, mock.Anything).
		Run(func(mock.Arguments) {
			close(done)
		}).
		Return(nil)

	ch, subErr := l.broadcaster.Subscribe()
	require.NoError(t, subErr)

	err = m.ToggleReady(leader)
	require.NoError(t, err)
	err = m.ToggleReady(guest)
	require.NoError(t, err)

	l.mu.RLock()
	engine := l.activeEngine
	l.mu.RUnlock()
	require.NotNil(t, engine)

	endHand(engine, stubAction("move"))

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for ranked finalize")
	}

	l.broadcaster.Unsubscribe(ch)
	mockRepo.AssertExpectations(t)
}

func TestLobby_CasualGameIsRecordedWithoutElo(t *testing.T) {
	t.Parallel()
	mockRepo := new(MockMatchRepo)
	mockRules := new(MockRules)
	m := newManagerFor(t, mockRepo, boundedRegistry("MockGame", mockRules, 2, 4))
	leader := mockPlayer("leader", testutil.UID(1))
	guest := mockPlayer("guest", testutil.UID(2))

	cardGame := "mockgame"
	l, err := m.CreateLobby(leader, WithMaxPlayers(2), WithCardGame(cardGame), WithRanked(false))
	require.NoError(t, err)
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))

	mockRules.On("OnGameStart", mock.Anything).Return(nil)
	mockRules.On("CheckWinCondition", mock.Anything).Return(true)
	mockRules.On("Standings", mock.Anything).Return([]*game.Player{leader, guest})
	acceptAnyAction(mockRules)

	done := make(chan struct{})
	mockRepo.On("RecordCasualMatch", mock.Anything, gameRef("MockGame"), []uuid.UUID{testutil.UID(1), testutil.UID(2)}, mock.Anything).
		Run(func(mock.Arguments) { close(done) }).
		Return(nil)

	require.NoError(t, m.ToggleReady(leader))
	require.NoError(t, m.ToggleReady(guest))

	engine := l.activeEngine
	require.NotNil(t, engine)
	endHand(engine, stubAction("move"))

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for the casual match to be recorded")
	}

	mockRepo.AssertExpectations(t)
	mockRepo.AssertNotCalled(t, "FinalizeRankedMatch", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func TestLobby_ToggleReady_EdgeCases(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)
	leader := mockPlayer("p5", testutil.UID(5))
	guest := mockPlayer("p6", testutil.UID(6))
	nobody := mockPlayer("p3", testutil.UID(3))

	l, err := m.CreateLobby(leader, WithCardGame("mock2"))
	require.NoError(t, err)
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))
	require.NoError(t, m.ToggleReady(leader))
	require.NoError(t, m.ToggleReady(guest))

	require.ErrorIs(t, m.ToggleReady(leader), errGameInProgress)

	require.ErrorIs(t, m.ToggleReady(nobody), errNotInLobby)

	m.LeaveLobby(nobody)
	_, err = m.FindLobbyByCode(l.Code())
	require.NoError(t, err)
}

func newTestLobby(t *testing.T, maxPlayers int) (*Manager, *Lobby) {
	t.Helper()
	m := newManagerFor(t, nil, boundedRegistry("Mock", stubRules{}, 2, maxPlayers))
	leader := mockPlayer("p1", testutil.UID(1))

	l, err := m.CreateLobby(leader, WithMaxPlayers(maxPlayers), WithCardGame("mock"))
	require.NoError(t, err)
	return m, l
}

func drainEventTypes(ch <-chan Event) []EventType {
	var types []EventType
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return types
			}
			types = append(types, ev.Type)
			continue
		default:
		}
		return types
	}
}

func TestLobby_ChangesAreBroadcast(t *testing.T) {
	t.Parallel()

	t.Run("a guest joining", func(t *testing.T) {
		t.Parallel()
		m, l := newTestLobby(t, 4)
		ch, err := l.Subscribe("p1")
		require.NoError(t, err)

		require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), mockPlayer("p2", testutil.UID(2)))))

		assert.Equal(t, []EventType{EventPlayersUpdated}, drainEventTypes(ch))
	})

	t.Run("a guest leaving", func(t *testing.T) {
		t.Parallel()
		m, l := newTestLobby(t, 4)
		guest := mockPlayer("p2", testutil.UID(2))
		require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))

		ch, err := l.Subscribe("p1")
		require.NoError(t, err)
		m.LeaveLobby(guest)

		assert.Equal(t, []EventType{EventPlayersUpdated}, drainEventTypes(ch))
	})

	t.Run("the leader leaving an empty lobby closes it", func(t *testing.T) {
		t.Parallel()
		m, l := newTestLobby(t, 4)
		observer, err := l.broadcaster.Subscribe()
		require.NoError(t, err)
		own, err := l.Subscribe("p1")
		require.NoError(t, err)

		m.LeaveLobby(l.Snapshot().Leader.Player)

		_, err = m.FindLobbyByCode(l.Code())
		require.Error(t, err, "the last player out closes the lobby")
		assert.Equal(t, []EventType{EventLobbyClosed}, drainEventTypes(observer))
		assert.Empty(t, drainEventTypes(own), "the leaver's own stream is already closed")
	})

	t.Run("a settings change", func(t *testing.T) {
		t.Parallel()
		_, l := newTestLobby(t, 4)
		ch, err := l.Subscribe("p1")
		require.NoError(t, err)

		require.NoError(t, l.SetPrivate(l.Snapshot().Leader.Player, false))

		assert.Equal(t, []EventType{EventSettingsUpdated, EventPlayersUpdated}, drainEventTypes(ch),
			"the change un-readies the table, so the rosters hear it too")
	})

	t.Run("a rejected settings change is not announced", func(t *testing.T) {
		t.Parallel()
		_, l := newTestLobby(t, 4)
		ch, err := l.Subscribe("p1")
		require.NoError(t, err)

		require.Error(t, l.SetMaxPlayers(l.Snapshot().Leader.Player, 0))

		assert.Empty(t, drainEventTypes(ch), "nothing changed, so there is nothing to publish")
	})
}

func TestLobby_SetMaxPlayers_Bounds(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		guests   int
		limit    int
		rulesMin int
		rulesMax int
		wantErr  string
	}{
		{name: "equal to the roster is allowed", guests: 2, limit: 3},
		{name: "above the roster is allowed", guests: 2, limit: 4},
		{name: "below the roster is refused", guests: 2, limit: 2, wantErr: "below current roster (3)"},
		{name: "equal to the game minimum is allowed", guests: 0, limit: 2, rulesMin: 2},
		{name: "below the game minimum is refused", guests: 0, limit: 2, rulesMin: 3, wantErr: "at least 3"},
		{name: "equal to the game maximum is allowed", guests: 0, limit: 4, rulesMax: 4},
		{name: "above the game maximum is refused", guests: 0, limit: 5, rulesMax: 4, wantErr: "cannot exceed 4"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			start := cmp.Or(tt.rulesMax, 9)
			m := newManagerFor(t, nil, boundedRegistry("Mock", stubRules{}, cmp.Or(tt.rulesMin, 1), start))
			roster := testutil.Players(tt.guests + 1)
			l, err := m.CreateLobby(roster[0], WithCardGame("mock"), WithMaxPlayers(start))
			require.NoError(t, err)
			for _, g := range roster[1:] {
				require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), g)))
			}

			err = l.SetMaxPlayers(l.Snapshot().Leader.Player, tt.limit)

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				assert.Equal(t, start, l.Snapshot().Limit, "a refused change must not be applied")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.limit, l.Snapshot().Limit)
		})
	}
}

func TestLobby_LeavingUnsubscribesThePlayer(t *testing.T) {
	t.Parallel()
	m, l := newTestLobby(t, 4)
	guest := mockPlayer("p2", testutil.UID(2))
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))

	guestCh, err := l.Subscribe(guest.ID)
	require.NoError(t, err)
	leaderCh, err := l.Subscribe("p1")
	require.NoError(t, err)

	m.LeaveLobby(guest)

	select {
	case _, ok := <-guestCh:
		assert.False(t, ok, "the departed player's channel must be closed")
	case <-time.After(time.Second):
		t.Fatal("the departed player is still subscribed")
	}

	l.mu.RLock()
	_, stillTracked := l.playerSubs[guest.ID]
	l.mu.RUnlock()
	assert.False(t, stillTracked, "and their subscription must not be tracked any more")
	assert.Equal(t, []EventType{EventPlayersUpdated}, drainEventTypes(leaderCh), "everybody else still hears about it")
}

func TestLobby_SurvivesATornDownBroadcaster(t *testing.T) {
	t.Parallel()
	m, l := newTestLobby(t, 4)

	m.RemoveLobby(l.Code())

	require.NotPanics(t, func() {
		l.mu.Lock()
		l.broadcastLocked(Event{Type: EventPlayersUpdated})
		l.unsubscribePlayerLocked("p1")
		l.mu.Unlock()

		assert.NoError(t, l.SetPrivate(l.Snapshot().Leader.Player, true))
		l.Unsubscribe("p1", make(chan Event))
	})

	_, err := l.Subscribe("p1")
	require.ErrorIs(t, err, errLobbyClosed)
}

func TestLobby_ToggleReadyAfterAFinishedGame(t *testing.T) {
	t.Parallel()
	m, l := newTestLobby(t, 2)
	guest := mockPlayer("p2", testutil.UID(2))
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))

	require.NoError(t, m.ToggleReady(l.Snapshot().Leader.Player))
	require.NoError(t, m.ToggleReady(guest))
	require.Equal(t, inGame, l.state)

	require.ErrorIs(t, m.ToggleReady(l.Snapshot().Leader.Player), errGameInProgress,
		"an unfinished game holds the table")

	l.mu.RLock()
	engine := l.activeEngine
	l.mu.RUnlock()
	engine.WithState(func(state *game.State) { state.Phase = game.Finished })

	require.NoError(t, m.ToggleReady(l.Snapshot().Leader.Player))
	l.mu.RLock()
	defer l.mu.RUnlock()
	assert.Nil(t, l.activeEngine, "the finished engine is released")
	assert.True(t, l.ready["p1"], "and the toggle that noticed applies to the next hand")
}

func TestLobby_StartsWithExactlyMaxPlayers(t *testing.T) {
	t.Parallel()
	m, l := newTestLobby(t, 3)
	guests := []*game.Player{mockPlayer("p2", testutil.UID(2)), mockPlayer("p3", testutil.UID(3))}
	for _, g := range guests {
		require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), g)))
	}

	require.NoError(t, m.ToggleReady(l.Snapshot().Leader.Player))
	for i, g := range guests {
		err := m.ToggleReady(g)
		require.NoErrorf(t, err, "guest %d", i)
	}

	assert.Equal(t, inGame, l.state, "a full table is a startable table")
}

func TestLobby_RecordFinishedMatch(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		ranked  bool
		reason  game.EndReason
		setup   func(*MockMatchRepo)
		wantErr bool
	}{
		{
			name:   "interrupted failure is reported",
			ranked: true,
			reason: game.EndReasonInterrupted,
			setup: func(r *MockMatchRepo) {
				r.On("FinalizeInterruptedMatch", mock.Anything, gameRef("Mock"), []uuid.UUID{testutil.UID(1)},
					mock.Anything, mock.Anything).Return(assert.AnError)
			},
			wantErr: true,
		},
		{
			name:   "ranked success",
			ranked: true,
			setup: func(r *MockMatchRepo) {
				r.On("FinalizeRankedMatch", mock.Anything, gameRef("Mock"), []uuid.UUID{testutil.UID(1)}, mock.Anything, mock.Anything).Return(nil)
			},
		},
		{
			name:   "ranked failure is reported",
			ranked: true,
			setup: func(r *MockMatchRepo) {
				r.On("FinalizeRankedMatch", mock.Anything, gameRef("Mock"), []uuid.UUID{testutil.UID(1)}, mock.Anything, mock.Anything).Return(assert.AnError)
			},
			wantErr: true,
		},
		{
			name: "casual success",
			setup: func(r *MockMatchRepo) {
				r.On("RecordCasualMatch", mock.Anything, gameRef("Mock"), []uuid.UUID{testutil.UID(1)}, mock.Anything).Return(nil)
			},
		},
		{
			name: "casual failure is reported",
			setup: func(r *MockMatchRepo) {
				r.On("RecordCasualMatch", mock.Anything, gameRef("Mock"), []uuid.UUID{testutil.UID(1)}, mock.Anything).Return(assert.AnError)
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			repo := new(MockMatchRepo)
			tt.setup(repo)
			m := newTestManager(t, repo)

			_, err := m.recordFinishedMatch(t.Context(), matchResult{
				ref:         gameRef("Mock"),
				userIDs:     []uuid.UUID{testutil.UID(1)},
				interrupted: tt.reason == game.EndReasonInterrupted,
			}, tt.ranked)

			if tt.wantErr {
				require.ErrorIs(t, err, assert.AnError)
				assert.Equal(t, assert.AnError.Error(), err.Error(), "the repository error is not wrapped again")
			} else {
				require.NoError(t, err)
			}
			repo.AssertExpectations(t)
		})
	}
}

func TestLobby_UnsubscribeClosesTheChannel(t *testing.T) {
	t.Parallel()
	_, l := newTestLobby(t, 4)

	ch, err := l.Subscribe("p1")
	require.NoError(t, err)

	l.Unsubscribe("p1", ch)

	select {
	case _, ok := <-ch:
		assert.False(t, ok, "the channel must be closed")
	case <-time.After(time.Second):
		t.Fatal("Unsubscribe left the channel open")
	}

	l.mu.RLock()
	defer l.mu.RUnlock()
	assert.NotContains(t, l.playerSubs, "p1", "and the player must no longer be tracked")
}

func TestLobby_UnsubscribeKeepsThePlayersOtherFeed(t *testing.T) {
	t.Parallel()
	_, l := newTestLobby(t, 4)
	old, err := l.Subscribe("p1")
	require.NoError(t, err)
	current, err := l.Subscribe("p1")
	require.NoError(t, err)

	l.Unsubscribe("p1", old)

	l.mu.RLock()
	defer l.mu.RUnlock()
	assert.Equal(t, []<-chan Event{current}, l.playerSubs["p1"])
}

//nolint:paralleltest // slog.SetDefault is process-wide, so this cannot share the process
func TestLobby_FailedMatchWriteIsLoggedLoudly(t *testing.T) {
	var logged bytes.Buffer
	original := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelError})))
	t.Cleanup(func() { slog.SetDefault(original) })

	repo := new(MockMatchRepo)
	repo.On("FinalizeRankedMatch", mock.Anything, gameRef("Mock"), []uuid.UUID{testutil.UID(1)}, mock.Anything, mock.Anything).Return(assert.AnError)
	m := newTestManager(t, repo)
	l, err := m.CreateLobby(mockPlayer("p1", testutil.UID(1)), WithCardGame("mock"), WithRanked(true))
	require.NoError(t, err)

	engine := game.NewEngine(&stubRules{}, []*game.Player{mockPlayer("p1", testutil.UID(1))})
	t.Cleanup(engine.Close)

	m.settle(l, finishedGame{finalizeRequest{
		lobbyCode: l.code,
		game:      gameRef("Mock"),
		isRanked:  true,
		startedAt: time.Now(),
	}, engine, game.EndReasonWin})

	assert.Contains(t, logged.String(), "record finished match",
		"a lost match result has to be shouted about")
	repo.AssertExpectations(t)
}

type stubRules struct{}

func (stubRules) OnGameStart(*game.State) error                 { return nil }
func (stubRules) ValidateAction(*game.State, game.Action) error { return nil }
func (stubRules) CheckWinCondition(s *game.State) bool          { return s.Extra == stubWin }
func (stubRules) Standings(s *game.State) []game.Standing {
	left := slices.Clone(s.LeftPlayers)
	slices.Reverse(left)
	return ranked(slices.Concat(s.Players, left))
}

func (stubRules) TimeoutAction(*game.State) game.Action { return stubAction("pass") }

func (stubRules) ApplyAction(s *game.State, a game.Action) error {
	switch a {
	case stubBoom:
		return errors.New("boom")
	case stubWin:
		s.Extra = stubWin
	}
	return nil
}

type stubAction string

func (a stubAction) Name() string { return string(a) }

const (
	stubWin  stubAction = "win"
	stubBoom stubAction = "boom"
)

func endHand(engine *game.Engine, a game.Action) {
	_ = engine.SubmitAction(engine.CurrentPlayerID(), a)
}

func acceptAnyAction(m *MockRules) {
	m.On("ValidateAction", mock.Anything, mock.Anything).Return(nil)
	m.On("ApplyAction", mock.Anything, mock.Anything)
}

func TestLobby_FinishedGameReopensTheTableForSettings(t *testing.T) {
	t.Parallel()
	m, l := newTestLobby(t, 2)
	leader := l.Snapshot().Leader.Player
	guest := mockPlayer("p2", testutil.UID(2))
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))

	require.NoError(t, m.ToggleReady(leader))
	require.NoError(t, m.ToggleReady(guest))
	require.Equal(t, inGame, l.state)
	require.ErrorIs(t, l.SetRanked(leader, true), errSettingsLocked,
		"settings are correctly refused while a game is actually running")

	l.mu.RLock()
	engine := l.activeEngine
	l.mu.RUnlock()
	engine.WithState(func(state *game.State) { state.Phase = game.Finished })
	m.releaseFinishedGame(l)

	assert.True(t, isWaiting(l), "the table is open again")
	require.NoError(t, l.SetRanked(leader, true), "and the leader can change settings")
	assert.True(t, l.Snapshot().Ranked)

	l.mu.RLock()
	defer l.mu.RUnlock()
	assert.Nil(t, l.activeEngine, "the finished engine is released")
	assert.Empty(t, l.ready, "and nobody carries a stale ready flag into the next game")
}

func TestLobby_InheritedLeaderCanChangeSettingsAfterTheGameEnds(t *testing.T) {
	t.Parallel()
	m, l := newTestLobby(t, 4)
	original := l.Snapshot().Leader.Player
	inheritor := mockPlayer("p2", testutil.UID(2))
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), inheritor)))

	require.NoError(t, m.ToggleReady(original))
	require.NoError(t, m.ToggleReady(inheritor))
	require.Equal(t, inGame, l.state)

	m.LeaveLobby(original)
	require.Equal(t, inheritor, l.Snapshot().Leader.Player, "the remaining player inherits the lobby")

	m.releaseFinishedGame(l)

	require.NoError(t, l.SetPrivate(inheritor, false), "the new leader owns the settings")
	require.NoError(t, l.SetMaxPlayers(inheritor, 3))
	assert.Equal(t, 3, l.Snapshot().Limit)
}

func TestLobby_ReleaseFinishedGameIsANoOpOtherwise(t *testing.T) {
	t.Parallel()
	m, l := newTestLobby(t, 2)
	guest := mockPlayer("p2", testutil.UID(2))
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))

	require.NotPanics(t, func() { m.releaseFinishedGame(l) })
	assert.True(t, isWaiting(l), "a lobby that never started is left alone")

	require.NoError(t, m.ToggleReady(l.Snapshot().Leader.Player))
	require.NoError(t, m.ToggleReady(guest))
	m.releaseFinishedGame(l)
	assert.Equal(t, inGame, l.state, "a game still being played is not released")

	l.mu.RLock()
	engine := l.activeEngine
	l.mu.RUnlock()
	engine.WithState(func(state *game.State) { state.Phase = game.Finished })

	m.releaseFinishedGame(l)
	require.NotPanics(t, func() { m.releaseFinishedGame(l) })
	assert.True(t, isWaiting(l))
}

func TestLobby_FinalizeUsesTheSettingsTheGameStartedWith(t *testing.T) {
	t.Parallel()
	repo := new(MockMatchRepo)
	done := make(chan struct{})
	repo.On("FinalizeRankedMatch", mock.Anything, gameRef("Mock"), []uuid.UUID{testutil.UID(1)}, mock.Anything, mock.Anything).
		Return(nil).Run(func(mock.Arguments) { close(done) })

	m := newTestManager(t, repo)
	leader := mockPlayer("p1", testutil.UID(1))
	l, err := m.CreateLobby(leader, WithCardGame("mock"), WithRanked(true))
	require.NoError(t, err)

	require.NoError(t, m.ToggleReady(leader))

	l.mu.RLock()
	engine := l.activeEngine
	l.mu.RUnlock()
	require.NotNil(t, engine)
	t.Cleanup(engine.Close)

	l.mu.Lock()
	l.options.isRanked = false
	l.mu.Unlock()

	endHand(engine, stubWin)

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the match was never finalized as the ranked Mock game it was")
	}
	repo.AssertExpectations(t)
	repo.AssertNotCalled(t, "RecordCasualMatch", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func TestRatingFor_ZeroAndMissingReadAsTheStartingRating(t *testing.T) {
	t.Parallel()
	start := elo.ToUint32(elo.DefaultRating)
	assert.Equal(t, start, ratingFor(nil, "poker"))
	assert.Equal(t, start, ratingFor(map[string]uint32{"uno": 1720}, "poker"))
	assert.Equal(t, start, ratingFor(map[string]uint32{"poker": 0}, "poker"))
	assert.Equal(t, uint32(1720), ratingFor(map[string]uint32{"poker": 1720}, "poker"))
}

type refusedStartRules struct{ stubRules }

func (refusedStartRules) OnGameStart(*game.State) error { return errors.New("no deal") }

func TestLobby_FailedStartKeepsTheTableWaiting(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		rules     game.Rules
		min       int
		withGuest bool
		wantErr   string
		refused   bool
	}{
		{name: "too few players", rules: stubRules{}, min: 2, wantErr: "need at least 2 players", refused: true},
		{name: "the rules refuse the deal", rules: refusedStartRules{}, withGuest: true, wantErr: "start game engine"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := newManagerFor(t, nil, boundedRegistry("Mock", tt.rules, cmp.Or(tt.min, 1), 9))
			seats := []*game.Player{mockPlayer("p1", testutil.UID(1))}
			l, err := m.CreateLobby(seats[0], WithCardGame("mock"))
			require.NoError(t, err)
			if tt.withGuest {
				seats = append(seats, mockPlayer("p2", testutil.UID(2)))
				require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), seats[1])))
			}
			for _, p := range seats[:len(seats)-1] {
				require.NoError(t, m.ToggleReady(p))
			}
			err = m.ToggleReady(seats[len(seats)-1])
			require.ErrorContains(t, err, tt.wantErr)
			assert.Equal(t, tt.refused, errors.Is(err, ErrRefused))

			assert.True(t, isWaiting(l), "a failed start left the table out of Waiting")
			assert.Nil(t, l.ActiveGame())
		})
	}
}

func TestLobby_ClosedTableCannotStart(t *testing.T) {
	t.Parallel()
	m, l := newTestLobby(t, 2)
	leader := l.Snapshot().Leader.Player
	m.LeaveLobby(leader)

	require.ErrorIs(t, m.ToggleReady(leader), errNotInLobby)
	assert.Nil(t, l.ActiveGame())
}

func TestLobby_OnlyTheLeaderChangesSettings(t *testing.T) {
	t.Parallel()
	m, l := newTestLobby(t, 3)
	guest := mockPlayer("p2", testutil.UID(2))
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))
	events, err := l.Subscribe(l.Snapshot().Leader.Player.ID)
	require.NoError(t, err)

	require.ErrorIs(t, l.SetPrivate(guest, false), errNotLeader)
	require.ErrorIs(t, l.SetRanked(guest, true), errNotLeader)
	require.ErrorIs(t, l.SetMaxPlayers(guest, 2), errNotLeader)
	require.ErrorIs(t, l.SetMaxPlayers(guest, 2), ErrRefused, "wrapped with what was tried, still a refusal")

	assert.True(t, l.Snapshot().Private)
	assert.False(t, l.Snapshot().Ranked)
	assert.Equal(t, 3, l.Snapshot().Limit)
	assert.Empty(t, drainEventTypes(events), "a refused change was broadcast")
}

func TestLobby_SubscribePastCapacityIsRefused(t *testing.T) {
	t.Parallel()
	_, l := newTestLobby(t, 2)
	id := l.Snapshot().Leader.Player.ID
	const capacity = 2*2 + 8
	for range capacity {
		_, err := l.Subscribe(id)
		require.NoError(t, err)
	}

	ch, err := l.Subscribe(id)
	require.ErrorIs(t, err, broadcaster.ErrAtCapacity)
	assert.Nil(t, ch)
	l.mu.RLock()
	defer l.mu.RUnlock()
	assert.Len(t, l.playerSubs[id], capacity)
}

func TestLobby_EverySeatOfALargeGameCanHoldTwoSubscriptions(t *testing.T) {
	t.Parallel()
	const seats = 12
	_, l := newTestLobby(t, seats)
	for i := range seats {
		id := fmt.Sprintf("p%d", i+1)
		if i > 0 {
			require.NoError(t, l.addGuest(mockPlayer(id, testutil.UID(i+1))))
		}
		for range 2 {
			_, err := l.Subscribe(id)
			require.NoError(t, err, "seat %d", i+1)
		}
	}
}

func TestLobby_AddGuestRefusesASeatedPlayer(t *testing.T) {
	t.Parallel()
	m, l := newTestLobby(t, 3)
	guest := mockPlayer("p2", testutil.UID(2))
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))

	require.ErrorIs(t, l.addGuest(l.Snapshot().Leader.Player), errAlreadyInLobby)
	require.ErrorIs(t, l.addGuest(guest), errAlreadyInLobby)
	assert.Len(t, l.Snapshot().Guests, 1)
}
