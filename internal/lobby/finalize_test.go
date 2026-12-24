package lobby

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/game"

	"github.com/Pieczasz/tty-cards/internal/testutil"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func newFinishedGameLobby(t *testing.T, repo db.MatchRepository) (*Manager, *Lobby, *game.Engine) {
	t.Helper()
	m := newTestManager(t, repo)
	leader := mockPlayer("leader", testutil.UID(1))
	guest := mockPlayer("guest", testutil.UID(2))

	l, err := m.CreateLobby(leader, WithMaxPlayers(2), WithCardGame("mockgame"), WithRanked(true))
	require.NoError(t, err)
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))

	require.NoError(t, m.ToggleReady(leader))
	require.NoError(t, m.ToggleReady(guest))

	l.mu.RLock()
	engine := l.activeEngine
	l.mu.RUnlock()
	require.NotNil(t, engine)
	return m, l, engine
}

func TestConcurrent_FinalizeRacesRemoveLobby(t *testing.T) {
	t.Parallel()

	repo := new(MockMatchRepo)
	recorded := make(chan struct{}, 4)
	repo.On("FinalizeRankedMatch", mock.Anything, gameRef("MockGame"), seatsOf(testutil.UID(1), testutil.UID(2))).
		Run(func(mock.Arguments) { recorded <- struct{}{} }).
		Return(nil)

	m, l, engine := newFinishedGameLobby(t, repo)
	endHand(engine, stubWin)
	go m.RemoveLobby(l.Code())

	select {
	case <-recorded:
	case <-time.After(2 * time.Second):
		t.Fatal("the finished match was never recorded")
	}
	require.True(t, m.WaitForFinalizers(2*time.Second), "a finalizer outlived the drain")
	assert.Empty(t, recorded, "the match was recorded more than once")
}

func TestFinalize_IsNotAppliedTwice(t *testing.T) {
	t.Parallel()

	repo := new(MockMatchRepo)
	calls := make(chan struct{}, 4)
	repo.On("FinalizeRankedMatch", mock.Anything, gameRef("MockGame"), seatsOf(testutil.UID(1), testutil.UID(2))).
		Run(func(mock.Arguments) { calls <- struct{}{} }).
		Return(nil)

	m, _, engine := newFinishedGameLobby(t, repo)

	endHand(engine, stubWin)
	endHand(engine, stubWin)

	select {
	case <-calls:
	case <-time.After(2 * time.Second):
		t.Fatal("the finished match was never recorded")
	}
	require.True(t, m.WaitForFinalizers(2*time.Second))
	assert.Empty(t, calls, "the same hand was persisted twice")
}

func TestShutdown_MatchEndingDuringDrainIsRecorded(t *testing.T) {
	t.Parallel()
	for i := range 20 {
		var recorded atomic.Int32
		repo := new(MockMatchRepo)
		repo.On("FinalizeRankedMatch", mock.Anything, mock.Anything, mock.Anything).
			Run(func(mock.Arguments) { recorded.Add(1) }).Return(nil)
		repo.On("RecordCasualMatch", mock.Anything, mock.Anything, mock.Anything).
			Run(func(mock.Arguments) { recorded.Add(1) }).Return(nil)

		m, l, engine := newFinishedGameLobby(t, repo)

		done := make(chan struct{})
		go func() {
			defer close(done)
			endHand(engine, stubWin)
		}()
		drained := m.WaitForFinalizers(2 * time.Second)
		<-done
		require.True(t, drained, "the drain gave up on iteration %d", i)

		require.Equal(t, int32(1), recorded.Load(), "iteration %d drained without the match", i)

		m.RemoveLobby(l.Code())
	}
}

func TestShutdown_AGameEndingAfterBeginShutdownIsRecorded(t *testing.T) {
	t.Parallel()
	for _, endsWhileWaiting := range []bool{false, true} {
		t.Run(fmt.Sprintf("ends_while_waiting=%t", endsWhileWaiting), func(t *testing.T) {
			t.Parallel()
			repo := new(MockMatchRepo)
			repo.On("RecordCasualMatch", mock.Anything, gameRef("MockGame"), mock.Anything).Return(nil).Once()
			m, l, _ := newFinishedGameLobby(t, repo)
			guest := l.Snapshot().Guests[0].Player
			m.BeginShutdown()

			if endsWhileWaiting {
				assert.False(t, m.WaitForFinalizers(50*time.Millisecond),
					"the drain gave up on nothing while a game was still in play")
			}
			m.LeaveLobby(guest)

			require.True(t, m.WaitForFinalizers(2*time.Second))
			repo.AssertExpectations(t)
			repo.AssertNotCalled(t, "FinalizeRankedMatch", mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

func TestToggleReady_NoGameStartsWhileTheServerDrains(t *testing.T) {
	t.Parallel()
	m, l := newTestLobby(t, 2)
	leader, guest := l.Snapshot().Leader.Player, mockPlayer("p2", testutil.UID(2))
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))
	require.NoError(t, m.ToggleReady(leader))

	m.BeginShutdown()

	require.ErrorIs(t, m.ToggleReady(guest), errServerRestarting)
	assert.True(t, isWaiting(l), "a game started during the drain")
	assert.Nil(t, l.ActiveGame())
	require.NoError(t, m.ToggleReady(leader), "an unready is not a start")
	assert.True(t, m.WaitForFinalizers(time.Second), "the refused start kept its watcher counted")
}

func TestStopNewGames_RefusesAStartButKeepsTheMatchInPlayRated(t *testing.T) {
	t.Parallel()
	repo := new(MockMatchRepo)
	recorded := make(chan struct{}, 1)
	repo.On("FinalizeRankedMatch", mock.Anything, gameRef("MockGame"), seatsOf(testutil.UID(1), testutil.UID(2))).
		Run(func(mock.Arguments) { recorded <- struct{}{} }).
		Return(nil)
	m, _, engine := newFinishedGameLobby(t, repo)
	host, guest := mockPlayer("host", testutil.UID(3)), mockPlayer("joiner", testutil.UID(4))
	next, err := m.CreateLobby(host, WithMaxPlayers(2), WithCardGame("mockgame"))
	require.NoError(t, err)
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), next.Code(), guest)))
	require.NoError(t, m.ToggleReady(host))

	m.StopNewGames()

	require.ErrorIs(t, m.ToggleReady(guest), errServerRestarting)
	assert.Nil(t, next.ActiveGame(), "a game started after new games stopped")
	endHand(engine, stubWin)
	select {
	case <-recorded:
	case <-time.After(2 * time.Second):
		t.Fatal("the match in play was not rated after new games stopped")
	}
	require.True(t, m.WaitForFinalizers(2*time.Second))
	repo.AssertNotCalled(t, "RecordCasualMatch", mock.Anything, mock.Anything, mock.Anything)
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *syncBuffer) contains(want string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return bytes.Contains(b.buf.Bytes(), []byte(want))
}

func TestKick_IsRejectedWhileInGame(t *testing.T) {
	t.Parallel()

	m, l := newTestLobby(t, 2)
	leader := l.Snapshot().Leader.Player
	guest := mockPlayer("p2", testutil.UID(2))
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))

	require.NoError(t, m.ToggleReady(leader))
	require.NoError(t, m.ToggleReady(guest))
	require.Equal(t, inGame, l.state)

	require.ErrorIs(t, m.Kick(leader, guest), errKickInGame)
	assert.True(t, l.HasPlayer(guest), "the target is still at the table")
	assert.Equal(t, l, m.FindLobbyByPlayer(guest), "and still indexed to it")

	l.mu.RLock()
	engine := l.activeEngine
	l.mu.RUnlock()
	engine.WithState(func(state *game.State) { state.Phase = game.Finished })
	m.releaseFinishedGame(l)

	require.NoError(t, m.Kick(leader, guest), "and can be kicked once the hand is over")
}

func TestToggleReady_FailedStartStillBroadcasts(t *testing.T) {
	t.Parallel()

	m := newManagerFor(t, nil, boundedRegistry("Mock", stubRules{}, 3, 4))
	leader := mockPlayer("p1", testutil.UID(1))
	guest := mockPlayer("p2", testutil.UID(2))
	l, err := m.CreateLobby(leader, WithMaxPlayers(4), WithCardGame("mock"))
	require.NoError(t, err)
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))

	observer, err := l.Subscribe("observer")
	require.NoError(t, err)

	require.NoError(t, m.ToggleReady(leader))
	require.Error(t, m.ToggleReady(guest))

	assert.Equal(t, []EventType{EventPlayersUpdated, EventPlayersUpdated}, drainEventTypes(observer),
		"the second flip was committed without telling anyone")
	assert.True(t, isReady(l, guest), "and it really was committed")
}

func TestWaitForFinalizers_ATimedOutDrainCanBeRetried(t *testing.T) {
	t.Parallel()

	m := newTestManager(t, nil)
	release := enterGame(t, m)

	assert.False(t, m.WaitForFinalizers(10*time.Millisecond), "a game in play blocks the drain")
	assert.False(t, m.WaitForFinalizers(10*time.Millisecond))

	release()
	assert.True(t, m.WaitForFinalizers(2*time.Second))
}

func TestFinalize_RankedMatchEndingDuringShutdownIsRecordedWithoutElo(t *testing.T) {
	t.Parallel()

	repo := new(MockMatchRepo)
	recorded := make(chan struct{}, 1)
	repo.On("RecordCasualMatch", mock.Anything, gameRef("MockGame"), seatsOf(testutil.UID(1), testutil.UID(2))).
		Run(func(mock.Arguments) { recorded <- struct{}{} }).
		Return(nil)

	m, _, engine := newFinishedGameLobby(t, repo)
	m.BeginShutdown()

	engine.RemovePlayer("guest")

	select {
	case <-recorded:
	case <-time.After(2 * time.Second):
		t.Fatal("the match ending during shutdown was never recorded")
	}
	require.True(t, m.WaitForFinalizers(2*time.Second))
	repo.AssertNotCalled(t, "FinalizeRankedMatch",
		mock.Anything, mock.Anything, mock.Anything)
}

func TestFinalize_RulesErrorIsRecordedWithoutElo(t *testing.T) {
	t.Parallel()

	repo := new(MockMatchRepo)
	recorded := make(chan struct{}, 1)
	repo.On("RecordCasualMatch", mock.Anything, gameRef("MockGame"), seatsOf(testutil.UID(1), testutil.UID(2))).
		Run(func(mock.Arguments) { recorded <- struct{}{} }).
		Return(nil)

	_, _, engine := newFinishedGameLobby(t, repo)
	endHand(engine, stubBoom)

	select {
	case <-recorded:
	case <-time.After(2 * time.Second):
		t.Fatal("the rules-error match was never recorded")
	}
	repo.AssertNotCalled(t, "FinalizeRankedMatch",
		mock.Anything, mock.Anything, mock.Anything)
}

func TestDisconnectPlayer_MidGameSeatSurvivesTheGraceWindow(t *testing.T) {
	t.Parallel()

	m, l, _, guest := startedGame(t)

	m.DisconnectPlayer(t.Context(), guest)

	assert.True(t, l.HasPlayer(guest), "the seat is held for the grace window")
	assert.Equal(t, l, m.FindLobbyByPlayer(guest), "and stays indexed")

	m.ResumePlayer(t.Context(), guest)
	require.Equal(t, l, m.FindLobbyByPlayer(guest), "a reconnect lands back at the same lobby")
	m.mu.Lock()
	_, pending := m.grace.pending[guest.ID]
	m.mu.Unlock()
	assert.False(t, pending, "the pending leave is cancelled by the resume")
}

type sessionKey struct{}

type sessionTagHandler struct{ slog.Handler }

func (h sessionTagHandler) Handle(ctx context.Context, r slog.Record) error {
	if v, ok := ctx.Value(sessionKey{}).(string); ok {
		r.AddAttrs(slog.String("session", v))
	}
	return h.Handler.Handle(ctx, r)
}

//nolint:paralleltest // slog.SetDefault is process-wide, so this cannot share the process
func TestDisconnectPlayer_LogsUnderTheSessionContext(t *testing.T) {
	var logged syncBuffer
	original := slog.Default()
	slog.SetDefault(slog.New(sessionTagHandler{slog.NewJSONHandler(&logged, nil)}))
	t.Cleanup(func() { slog.SetDefault(original) })

	m, _, _, guest := startedGame(t)
	m.DisconnectPlayer(context.WithValue(t.Context(), sessionKey{}, "dropped"), guest)
	m.ResumePlayer(context.WithValue(t.Context(), sessionKey{}, "resumed"), guest)

	out := logged.String()
	assert.Contains(t, out, `"msg":"session dropped mid-game, holding the seat","player_id":"p2","grace":"1m30s","session":"dropped"`)
	assert.Contains(t, out, `"msg":"player reconnected inside the grace window","player_id":"p2","session":"resumed"`)
}

func TestDisconnectPlayer_GraceExpiryForfeitsTheSeat(t *testing.T) {
	t.Parallel()

	m, l, _, guest := startedGame(t)

	m.DisconnectPlayer(t.Context(), guest)
	m.expireHolds(m.heldSeats(l))

	assert.False(t, l.HasPlayer(guest), "the expired seat is given up")
	m.ResumePlayer(t.Context(), guest)
	assert.Nil(t, m.FindLobbyByPlayer(guest), "nothing to resume after expiry")
}

func TestExpireHolds_StaleReleaseKeepsANewerHold(t *testing.T) {
	t.Parallel()

	m, l, _, guest := startedGame(t)
	m.DisconnectPlayer(t.Context(), guest)
	held := m.heldSeats(l)
	m.ResumePlayer(t.Context(), guest)
	m.DisconnectPlayer(t.Context(), guest)

	m.expireHolds(held)

	assert.True(t, pendingGrace(m, guest.ID), "a stale release expired the newer hold")
	assert.True(t, l.HasPlayer(guest), "a stale release forfeited the newer hold's seat")
}

func TestRemoveLobby_GivesUpHeldSeats(t *testing.T) {
	t.Parallel()

	m, l, _, guest := startedGame(t)
	m.DisconnectPlayer(t.Context(), guest)
	require.True(t, pendingGrace(m, guest.ID))

	m.RemoveLobby(l.Code())
	assert.False(t, pendingGrace(m, guest.ID), "the closed table's hold is still armed")
}

func TestResumePlayer_WaitsUntilAClaimedExpiryFinishes(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m, l, _, guest := startedGame(t)

		m.DisconnectPlayer(t.Context(), guest)
		m.mu.Lock()
		h := m.grace.pending[guest.ID]
		delete(m.grace.pending, guest.ID)
		m.grace.expiring[guest.ID] = h
		m.mu.Unlock()
		require.True(t, l.HasPlayer(guest))

		returned := make(chan struct{})
		go func() {
			m.ResumePlayer(t.Context(), guest)
			close(returned)
		}()
		synctest.Wait()
		select {
		case <-returned:
			t.Fatal("resumed while the expiry still owns the seat")
		default:
		}

		m.LeaveLobby(guest)
		h.finish()
		select {
		case <-returned:
		case <-time.After(time.Second):
			t.Fatal("resume did not return once the expiry finished")
		}
		assert.Nil(t, m.FindLobbyByPlayer(guest), "the expiry took the seat before the resume returned")
	})
}

func TestResumePlayer_WaitsForAReleaseThatClaimedAHoldWhoseTimerHadFired(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m, l, _, guest := startedGame(t)
		fired := make(chan struct{})
		m.mu.Lock()
		m.grace.armLocked(guest.ID, time.Nanosecond, func(gen uint64) {
			close(fired)
			m.expireHold(guest, gen)
		})
		<-fired
		h := m.grace.claimExpiredLocked(guest.ID, m.grace.pending[guest.ID].gen)
		m.mu.Unlock()
		require.NotNil(t, h)
		require.True(t, l.HasPlayer(guest))

		returned := make(chan struct{})
		go func() {
			m.ResumePlayer(t.Context(), guest)
			close(returned)
		}()
		synctest.Wait()
		select {
		case <-returned:
			t.Fatal("resumed while the release still owns the seat")
		default:
		}

		m.LeaveLobby(guest)
		h.finish()
		select {
		case <-returned:
		case <-time.After(time.Second):
			t.Fatal("resume did not return once the release finished")
		}
		assert.Nil(t, m.FindLobbyByPlayer(guest), "the release took the seat before the resume returned")
	})
}

func TestResumePlayer_TakeoverWithoutPendingLeave(t *testing.T) {
	t.Parallel()

	m, l, _, guest := startedGame(t)

	m.ResumePlayer(t.Context(), guest)
	assert.Equal(t, l, m.FindLobbyByPlayer(guest), "zombie session still holds the seat")
}

func TestDisconnectPlayer_UnseatedPlayerHoldsNothing(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)
	p := mockPlayer("p1", testutil.UID(1))

	m.DisconnectPlayer(t.Context(), p)

	assert.False(t, pendingGrace(m, p.ID), "a grace was armed for a seat that does not exist")
	m.ResumePlayer(t.Context(), p)
	assert.Nil(t, m.FindLobbyByPlayer(p))
}

func TestResumePlayer_RefusedOnceTheTimerHasFired(t *testing.T) {
	t.Parallel()
	m, l, _, guest := startedGame(t)
	fired := make(chan struct{})
	m.mu.Lock()
	m.grace.armLocked(guest.ID, time.Nanosecond, func(uint64) { close(fired) })
	m.mu.Unlock()
	<-fired

	m.ResumePlayer(t.Context(), guest)
	assert.True(t, pendingGrace(m, guest.ID), "the refused resume took the hold from the expiry")
	assert.True(t, l.HasPlayer(guest))
}

func TestDisconnectPlayer_ASecondDropRestartsTheGrace(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m, l, _, guest := startedGame(t)
		m.DisconnectPlayer(t.Context(), guest)
		time.Sleep(disconnectGrace / 2)
		m.DisconnectPlayer(t.Context(), guest)

		time.Sleep(disconnectGrace/2 + time.Second)
		synctest.Wait()
		require.True(t, l.HasPlayer(guest), "the first drop's timer still fired")

		time.Sleep(disconnectGrace / 2)
		synctest.Wait()
		assert.False(t, l.HasPlayer(guest), "the grace ran out and the seat was kept")
		assert.Nil(t, m.FindLobbyByPlayer(guest))
	})
}

func TestDisconnectPlayer_WaitingLobbyLeavesImmediately(t *testing.T) {
	t.Parallel()

	m, l := newTestLobby(t, 2)
	guest := mockPlayer("p2", testutil.UID(2))
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))
	require.Equal(t, waiting, l.state)

	m.DisconnectPlayer(t.Context(), guest)

	assert.False(t, l.HasPlayer(guest), "nothing is lost by leaving a waiting lobby")
	assert.Nil(t, m.FindLobbyByPlayer(guest))
}

func startedGame(t *testing.T) (*Manager, *Lobby, *game.Player, *game.Player) {
	t.Helper()
	m, l := newTestLobby(t, 2)
	leader := l.Snapshot().Leader.Player
	guest := mockPlayer("p2", testutil.UID(2))
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))
	require.NoError(t, m.ToggleReady(leader))
	require.NoError(t, m.ToggleReady(guest))
	require.NotNil(t, l.ActiveGame(), "the game did not start")
	return m, l, leader, guest
}

func pendingGrace(m *Manager, id string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.grace.pending[id]
	return ok
}

func TestLobby_IdleRemovalLeavesTheRoster(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m := newTestManager(t, nil)
		leader, guest := mockPlayer("p1", testutil.UID(1)), mockPlayer("p2", testutil.UID(2))
		l, err := m.CreateLobby(leader, WithMaxPlayers(2), WithCardGame("mock"))
		require.NoError(t, err)
		require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))
		require.NoError(t, m.ToggleReady(leader))
		require.NoError(t, m.ToggleReady(guest))
		idler, other := leader, guest
		if l.ActiveGame().CurrentPlayerID() != leader.ID {
			idler, other = guest, leader
		}

		time.Sleep(2 * game.MaxMissedTurns * game.DefaultTurnTimeout)
		synctest.Wait()

		assert.False(t, l.HasPlayer(idler), "the engine took the seat but the lobby roster kept it")
		assert.Nil(t, m.FindLobbyByPlayer(idler))
		assert.True(t, l.HasPlayer(other), "only the idle seat leaves")
	})
}

func TestLobby_IdleRemovalReachesTheRosterWithNothingReadingTheFeed(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m, l := newTestLobby(t, 2)
		leader, guest := l.Snapshot().Leader.Player, mockPlayer("p2", testutil.UID(2))
		require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))

		engine := game.NewEngine(stubRules{}, []*game.Player{leader, guest}, m.leaveWhenIdleRemoved(l))
		require.NoError(t, engine.Start())
		idler, other := leader, guest
		if engine.CurrentPlayerID() != leader.ID {
			idler, other = guest, leader
		}

		time.Sleep(2 * game.MaxMissedTurns * game.DefaultTurnTimeout)
		synctest.Wait()
		engine.Close()

		assert.False(t, l.HasPlayer(idler), "the idle seat stayed on the roster")
		assert.Nil(t, m.FindLobbyByPlayer(idler))
		assert.True(t, l.HasPlayer(other), "only the idle seat leaves")
	})
}

func TestGiveUpIdleSeat_LeavesAPlayerWhoMovedOnAlone(t *testing.T) {
	t.Parallel()
	m, l, _, guest := startedGame(t)
	m.LeaveLobby(guest)
	next, err := m.CreateLobby(mockPlayer("p3", testutil.UID(3)), WithMaxPlayers(2), WithCardGame("mock"))
	require.NoError(t, err)
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), next.Code(), guest)))

	m.giveUpIdleSeat(l, guest.ID)

	assert.True(t, next.HasPlayer(guest), "the late hook took the seat at the next table")
	assert.Same(t, next, m.FindLobbyByPlayer(guest))
}

func TestDisconnectPlayer_HeldSeatIsGivenUpWhenTheGameEnds(t *testing.T) {
	t.Parallel()
	m, l, leader, guest := startedGame(t)

	m.DisconnectPlayer(t.Context(), guest)
	require.True(t, l.HasPlayer(guest), "a mid-game seat is held, not dropped")
	require.True(t, pendingGrace(m, guest.ID))

	m.LeaveLobby(leader)

	require.Eventually(t, func() bool { return m.FindLobbyByPlayer(guest) == nil },
		2*time.Second, 10*time.Millisecond,
		"the finished table kept holding a seat for a session that is gone")
	assert.False(t, pendingGrace(m, guest.ID), "the grace timer outlived the game")
}

func TestDisconnectPlayer_ReleasedHoldDoesNotFireIntoTheNextTable(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m, _, leader, guest := startedGame(t)
		m.DisconnectPlayer(t.Context(), guest)
		m.LeaveLobby(leader)
		synctest.Wait()
		require.Nil(t, m.FindLobbyByPlayer(guest), "the finished table gave the held seat up")

		time.Sleep(disconnectGrace / 2)
		host := mockPlayer("p3", testutil.UID(3))
		next, err := m.CreateLobby(host, WithMaxPlayers(2), WithCardGame("mock"))
		require.NoError(t, err)
		require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), next.Code(), guest)))
		require.NoError(t, m.ToggleReady(host))
		require.NoError(t, m.ToggleReady(guest))
		m.DisconnectPlayer(t.Context(), guest)

		time.Sleep(disconnectGrace/2 + time.Second)
		synctest.Wait()
		assert.True(t, next.HasPlayer(guest), "the first table's timer took the seat at the next one")
		assert.True(t, pendingGrace(m, guest.ID), "the next table's hold is still running")
	})
}

func TestToggleReady_ReleasesHeldSeatsWhenReopening(t *testing.T) {
	t.Parallel()
	m, l, leader, guest := startedGame(t)

	m.DisconnectPlayer(t.Context(), guest)
	require.True(t, l.HasPlayer(guest), "a mid-game seat is held, not dropped")
	require.True(t, pendingGrace(m, guest.ID))

	engine := l.ActiveGame()
	require.NotNil(t, engine)
	engine.WithState(func(state *game.State) { state.Phase = game.Finished })

	_ = m.ToggleReady(leader)

	assert.False(t, pendingGrace(m, guest.ID), "reopening via ready left the grace armed")
	assert.False(t, l.HasPlayer(guest), "the ghost seat stayed on the roster")
}

func TestFeedEnd_ReleasesHeldSeatsWhenFinished(t *testing.T) {
	t.Parallel()
	m, l, _, guest := startedGame(t)

	m.DisconnectPlayer(t.Context(), guest)
	require.True(t, pendingGrace(m, guest.ID))

	engine := l.ActiveGame()
	require.NotNil(t, engine)
	engine.WithState(func(state *game.State) { state.Phase = game.Finished })
	engine.Close()

	// One condition: the grace goes under m.mu a moment before the seat does.
	require.Eventually(t, func() bool { return !pendingGrace(m, guest.ID) && !l.HasPlayer(guest) },
		2*time.Second, 10*time.Millisecond,
		"closing the finished feed left the grace armed or the ghost seat on the roster")
}

func TestBeginShutdown_GivesUpSeatsHeldForAReconnect(t *testing.T) {
	t.Parallel()
	m, l, _, guest := startedGame(t)

	m.DisconnectPlayer(t.Context(), guest)
	require.True(t, pendingGrace(m, guest.ID))

	m.BeginShutdown()

	assert.False(t, pendingGrace(m, guest.ID), "a grace timer survived shutdown")
	assert.False(t, l.HasPlayer(guest), "the seat was still held when the process went away")
	assert.Nil(t, m.FindLobbyByPlayer(guest))
}

func TestBeginShutdown_AdmitsNoGameOnceRatingHasStopped(t *testing.T) {
	t.Parallel()
	const starters, shutdowns = 8, 3000
	for range shutdowns {
		m := NewManager(t.Context(), nil, testGames)
		var admitted atomic.Bool
		var wg sync.WaitGroup
		for range starters {
			wg.Go(func() {
				for ratingStopped := false; !ratingStopped; {
					ratingStopped = m.shuttingDown.Load()
					release, ok := m.watchers.Enter()
					release()
					if ok && ratingStopped {
						admitted.Store(true)
					}
				}
			})
		}
		m.BeginShutdown()
		wg.Wait()
		require.False(t, admitted.Load(), "a game started that would end unrated")
	}
}

func TestStopNewGames_KeepsAHoldThatExpiresInTheDrainWindow(t *testing.T) {
	t.Parallel()
	m, l, _, guest := startedGame(t)

	m.DisconnectPlayer(t.Context(), guest)
	m.StopNewGames()
	m.expireHolds(m.heldSeats(l))

	assert.True(t, pendingGrace(m, guest.ID), "the hold expired inside the drain window")
	assert.True(t, l.HasPlayer(guest), "the seat was forfeited while the match was still rated")

	m.BeginShutdown()

	assert.False(t, pendingGrace(m, guest.ID))
	assert.False(t, l.HasPlayer(guest), "BeginShutdown did not give the held seat up")
}

//nolint:paralleltest // slog.SetDefault is process-wide, so this cannot share the process
func TestFinalize_SilentDropsAreCountedAndLogged(t *testing.T) {
	tests := []struct {
		name    string
		req     finalizeRequest
		reason  game.EndReason
		rules   game.Rules
		seats   []*game.Player
		noRepo  bool
		wantLog string
	}{
		{
			name:    "no repository to write to",
			req:     finalizeRequest{lobbyCode: "EEEEEEEE", game: gameRef("Mock"), isRanked: true, startedAt: time.Now()},
			reason:  game.EndReasonWin,
			rules:   stubRules{},
			seats:   []*game.Player{mockPlayer("a", testutil.UID(1)), mockPlayer("b", testutil.UID(2))},
			noRepo:  true,
			wantLog: "there is no match repository",
		},
		{
			name:    "no game on the snapshot",
			req:     finalizeRequest{lobbyCode: "AAAAAAAA", isRanked: true, startedAt: time.Now()},
			reason:  game.EndReasonWin,
			rules:   noStandingsRules{},
			wantLog: "the lobby recorded no game",
		},
		{
			name:    "abandoned with nobody left standing",
			req:     finalizeRequest{lobbyCode: "BBBBBBBB", game: gameRef("Mock"), startedAt: time.Now()},
			reason:  game.EndReasonAbandoned,
			rules:   noStandingsRules{},
			wantLog: "finished match had no standings",
		},
		{
			name:    "a win the rules ranked nobody in",
			req:     finalizeRequest{lobbyCode: "CCCCCCCC", game: gameRef("Mock"), isRanked: true, startedAt: time.Now()},
			reason:  game.EndReasonWin,
			rules:   noStandingsRules{},
			wantLog: "reason=win",
		},
		{
			name:    "a seat with no database user",
			req:     finalizeRequest{lobbyCode: "DDDDDDDD", game: gameRef("Mock"), isRanked: true},
			reason:  game.EndReasonWin,
			rules:   stubRules{},
			seats:   []*game.Player{mockPlayer("a", testutil.UID(1)), {ID: "guest-without-account"}},
			wantLog: "standing player has no database user",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logged syncBuffer
			original := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelWarn})))
			t.Cleanup(func() { slog.SetDefault(original) })

			repo := new(MockMatchRepo)
			engine := game.NewEngine(tt.rules, tt.seats)
			t.Cleanup(engine.Close)

			tt.req.playerIDs = []string{"p1", "p2"}
			recorder := matchRecorder{repo}
			if tt.noRepo {
				recorder.repo = nil
			}
			before := counted(t, "ttycards.match.finalize", "outcome", "dropped")
			recorder.record(t.Context(), finishedGame{tt.req, engine, tt.reason}, false)

			assert.Equal(t, before+1, counted(t, "ttycards.match.finalize", "outcome", "dropped"))
			assert.True(t, logged.contains(tt.wantLog), "the drop was silent: %s", logged.String())
			assert.True(t, logged.contains(`player_ids="[p1 p2]"`), "nobody can tell whose match it was: %s", logged.String())
			assert.True(t, logged.contains("reason="+tt.reason.String()), "nor how it ended: %s", logged.String())
			repo.AssertNotCalled(t, "FinalizeRankedMatch", mock.Anything, mock.Anything, mock.Anything)
			repo.AssertNotCalled(t, "RecordCasualMatch", mock.Anything, mock.Anything, mock.Anything)
			repo.AssertNotCalled(t, "FinalizeInterruptedMatch", mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

//nolint:paralleltest // slog.SetDefault is process-wide, so this cannot share the process
func TestFinalize_ALostMatchNamesItsPlayersAndIsCounted(t *testing.T) {
	tests := map[string]struct {
		breakWrite func(*mock.Call)
		wantLog    string
	}{
		"the write fails":  {func(c *mock.Call) { c.Return(assert.AnError) }, "record finished match"},
		"the write panics": {func(c *mock.Call) { c.Panic("driver bug") }, "panic while recording a finished match"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var logged syncBuffer
			original := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&logged, &slog.HandlerOptions{Level: slog.LevelError})))
			t.Cleanup(func() { slog.SetDefault(original) })
			repo := new(MockMatchRepo)
			tt.breakWrite(repo.On("FinalizeRankedMatch", mock.Anything, mock.Anything, mock.Anything))
			m := newTestManager(t, repo)
			before := counted(t, "ttycards.match.finalize", "outcome", "error")

			playFinishedTable(t, m, "mockgame")
			require.True(t, m.WaitForFinalizers(2*time.Second))

			var line map[string]any
			require.NoError(t, json.Unmarshal([]byte(logged.String()), &line), "want one line, got %s", logged.String())
			assert.Equal(t, tt.wantLog, line["msg"])
			assert.Equal(t, "mockgame", line["game"])
			assert.Len(t, line["lobby"], CodeLength)
			assert.Equal(t, "win", line["reason"])
			assert.Equal(t, []any{"leader", "guest"}, line["player_ids"])
			assert.Equal(t, before+1, counted(t, "ttycards.match.finalize", "outcome", "error"))
		})
	}
}

func TestFinalize_AbandonedRankedMatchIsRecordedWithoutElo(t *testing.T) {
	t.Parallel()
	seats := []*game.Player{mockPlayer("a", testutil.UID(1)), mockPlayer("b", testutil.UID(2))}
	repo := new(MockMatchRepo)
	repo.On("RecordCasualMatch", mock.Anything, gameRef("Mock"), seatsOf(testutil.UID(1), testutil.UID(2))).
		Return(nil).Once()
	engine := game.NewEngine(&stubRules{}, seats)
	t.Cleanup(engine.Close)

	matchRecorder{repo}.record(t.Context(), finishedGame{finalizeRequest{
		lobbyCode: "EEEEEEEE", game: gameRef("Mock"), isRanked: true, startedAt: time.Now(),
	}, engine, game.EndReasonAbandoned}, false)

	repo.AssertExpectations(t)
	repo.AssertNotCalled(t, "FinalizeRankedMatch", mock.Anything, mock.Anything, mock.Anything)
}

type noStandingsRules struct{ stubRules }

func (noStandingsRules) Standings(*game.State) []game.Placement { return nil }

type sharedPlaceRules struct{ stubRules }

func (sharedPlaceRules) Standings(s *game.State) []game.Placement {
	return []game.Placement{
		{Player: s.Players[0], Place: 1}, {Player: s.Players[1], Place: 1}, {Player: s.Players[2], Place: 3},
	}
}

func TestFinalize_CasualMatchKeepsSharedPlaces(t *testing.T) {
	t.Parallel()
	seats := []*game.Player{
		mockPlayer("a", testutil.UID(1)), mockPlayer("b", testutil.UID(2)), mockPlayer("c", testutil.UID(3)),
	}
	repo := new(MockMatchRepo)
	repo.On("RecordCasualMatch", mock.Anything, gameRef("Mock"),
		[]db.Seat{{UserID: testutil.UID(1), Place: 1}, {UserID: testutil.UID(2), Place: 1}, {UserID: testutil.UID(3), Place: 3}}).
		Return(nil).Once()
	engine := game.NewEngine(&sharedPlaceRules{}, seats)
	t.Cleanup(engine.Close)

	matchRecorder{repo}.record(t.Context(), finishedGame{finalizeRequest{
		lobbyCode: "FFFFFFFF", game: gameRef("Mock"), startedAt: time.Now(),
	}, engine, game.EndReasonWin}, false)

	repo.AssertExpectations(t)
}

func TestFinalize_EndReasonMetricLabelsAreStable(t *testing.T) {
	t.Parallel()
	for reason, want := range map[game.EndReason]string{
		game.EndReasonWin:         "win",
		game.EndReasonRulesError:  "rules_error",
		game.EndReasonForfeit:     "forfeit",
		game.EndReasonAbandoned:   "abandoned",
		game.EndReasonInterrupted: "interrupted",
		game.EndReasonUnknown:     "unknown",
	} {
		assert.Equal(t, want, reason.String())
	}
}

func TestFinalize_DrainWaitsForAWatcherStillReopeningTheTable(t *testing.T) {
	t.Parallel()

	repo := new(MockMatchRepo)
	recorded := make(chan struct{}, 1)
	repo.On("FinalizeRankedMatch", mock.Anything, gameRef("MockGame"), mock.Anything).
		Run(func(mock.Arguments) { recorded <- struct{}{} }).Return(nil)
	repo.On("RecordCasualMatch", mock.Anything, mock.Anything, mock.Anything).
		Run(func(mock.Arguments) { recorded <- struct{}{} }).Return(nil)

	m, l, engine := newFinishedGameLobby(t, repo)
	m.mu.Lock()
	endHand(engine, stubWin)
	require.Eventually(t, func() bool {
		l.mu.RLock()
		defer l.mu.RUnlock()
		return l.state == waiting
	}, 2*time.Second, time.Millisecond)

	assert.False(t, m.WaitForFinalizers(50*time.Millisecond),
		"the drain finished while a finished match had not been written")
	m.mu.Unlock()

	require.True(t, m.WaitForFinalizers(2*time.Second))
	select {
	case <-recorded:
	default:
		t.Fatal("the match that ended during the drain was dropped")
	}
}

func TestFinalize_InterruptedMatchNamesItsLeavers(t *testing.T) {
	t.Parallel()

	seated := []*game.Player{mockPlayer("a", testutil.UID(1)), mockPlayer("b", testutil.UID(2))}
	leaver := mockPlayer("c", testutil.UID(3))
	finish := []db.Seat{
		{UserID: testutil.UID(1), Place: 1}, {UserID: testutil.UID(2), Place: 2}, {UserID: testutil.UID(3), Place: 3, Left: true},
	}

	tests := []struct {
		name     string
		ranked   bool
		shutdown bool
		expect   func(r *MockMatchRepo)
	}{
		{
			name:   "ranked: only the leaver is rated",
			ranked: true,
			expect: func(r *MockMatchRepo) {
				r.On("FinalizeInterruptedMatch", mock.Anything, gameRef("Mock"), finish).Return(nil).Once()
			},
		},
		{
			name: "casual: history only, and nobody is placed",
			expect: func(r *MockMatchRepo) {
				r.On("RecordCasualMatch", mock.Anything, gameRef("Mock"), db.WithoutPlaces(finish)).Return(nil).Once()
			},
		},
		{
			name:     "shutdown: not even the leaver is rated",
			ranked:   true,
			shutdown: true,
			expect: func(r *MockMatchRepo) {
				r.On("RecordCasualMatch", mock.Anything, gameRef("Mock"), db.WithoutPlaces(finish)).Return(nil).Once()
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			repo := new(MockMatchRepo)
			tt.expect(repo)
			engine := game.NewEngine(&stubRules{}, seated)
			t.Cleanup(engine.Close)
			engine.WithState(func(state *game.State) { state.LeftPlayers = []*game.Player{leaver} })

			matchRecorder{repo}.record(t.Context(), finishedGame{finalizeRequest{
				lobbyCode: "CCCCCCCC", game: gameRef("Mock"), isRanked: tt.ranked, startedAt: time.Now(),
			}, engine, game.EndReasonInterrupted}, tt.shutdown)

			repo.AssertExpectations(t)
			repo.AssertNotCalled(t, "FinalizeRankedMatch", mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

func TestFinalize_OrdinaryRankedFinishNamesItsLeavers(t *testing.T) {
	t.Parallel()
	stayers := []*game.Player{mockPlayer("a", testutil.UID(1)), mockPlayer("b", testutil.UID(2))}

	tests := []struct {
		name string
		left []*game.Player
		want []db.Seat
	}{
		{
			name: "a forfeit hands over who walked out",
			left: []*game.Player{mockPlayer("c", testutil.UID(3)), mockPlayer("d", testutil.UID(4))},
			want: []db.Seat{
				{UserID: testutil.UID(1), Place: 1}, {UserID: testutil.UID(2), Place: 2},
				{UserID: testutil.UID(4), Place: 3, Left: true}, {UserID: testutil.UID(3), Place: 4, Left: true},
			},
		},
		{
			name: "a match everyone finished names nobody",
			want: testutil.FinishOrder(testutil.UID(1), testutil.UID(2)),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			repo := new(MockMatchRepo)
			repo.On("FinalizeRankedMatch", mock.Anything, gameRef("Mock"), tt.want).Return(nil).Once()
			engine := game.NewEngine(&stubRules{}, stayers)
			t.Cleanup(engine.Close)
			engine.WithState(func(state *game.State) { state.LeftPlayers = tt.left })

			matchRecorder{repo}.record(t.Context(), finishedGame{finalizeRequest{
				lobbyCode: "CCCCCCCC", game: gameRef("Mock"), isRanked: true, startedAt: time.Now(),
			}, engine, game.EndReasonForfeit}, false)

			repo.AssertExpectations(t)
			repo.AssertNotCalled(t, "FinalizeInterruptedMatch", mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

func signedIn(t *testing.T, m *Manager, n uint64) *game.Player {
	t.Helper()
	p := &game.Player{ID: testutil.UID(n).String(), UserID: testutil.UID(n), Ratings: map[string]uint32{"other": 1700}}
	m.ResumePlayer(t.Context(), p)
	return p
}

func TestFinalize_RefreshesTheSeatedPlayersRatings(t *testing.T) {
	t.Parallel()
	written := map[uuid.UUID]db.StoredRating{testutil.UID(1): {Elo: 1516}, testutil.UID(2): {Elo: 1484}}
	repo := new(MockMatchRepo)
	repo.On("FinalizeRankedMatch", mock.Anything, gameRef("MockGame"), mock.Anything).
		Return(written, nil)
	m := newTestManager(t, repo)
	leader, guest := signedIn(t, m, 1), signedIn(t, m, 2)
	l, err := m.CreateLobby(leader, WithMaxPlayers(2), WithCardGame("mockgame"), WithRanked(true))
	require.NoError(t, err)
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))
	events, err := l.Subscribe(leader.ID)
	require.NoError(t, err)
	require.NoError(t, m.ToggleReady(leader))
	require.NoError(t, m.ToggleReady(guest))
	drainEventTypes(events)

	endHand(l.ActiveGame(), stubWin)
	for _, why := range []string{"the reopened table", "its new ratings"} {
		select {
		case ev := <-events:
			require.Equal(t, EventPlayersUpdated, ev.Type, why)
		case <-time.After(2 * time.Second):
			t.Fatalf("%s was never announced", why)
		}
	}

	snap := l.Snapshot()
	assert.Equal(t, uint32(1516), snap.Leader.Elo)
	assert.Equal(t, uint32(1484), snap.Guests[0].Elo)
	assert.Equal(t, uint32(1700), snap.Leader.Player.Ratings["other"], "another game's rating was lost")
	assert.True(t, snap.Leader.Player.Equal(leader))
	assert.NotSame(t, leader, snap.Leader.Player, "the seat was written in place, not replaced")
	assert.Equal(t, map[string]uint32{"other": 1700}, leader.Ratings, "a reader's map changed under it")
}

func TestRefreshRatings_FollowsEachPlayerToTheirCurrentTable(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)
	stayed, moved, gone := signedIn(t, m, 1), signedIn(t, m, 2), signedIn(t, m, 3)
	here, err := m.CreateLobby(stayed, WithCardGame("mockgame"))
	require.NoError(t, err)
	there, err := m.CreateLobby(moved, WithCardGame("mockgame"))
	require.NoError(t, err)
	quiet, err := there.Subscribe(moved.ID)
	require.NoError(t, err)

	m.refreshRatings("mockgame", map[uuid.UUID]db.StoredRating{stayed.UserID: {Elo: 1520}, moved.UserID: {Elo: 1480}, gone.UserID: {Elo: 1400}})
	m.refreshRatings("mockgame", map[uuid.UUID]db.StoredRating{moved.UserID: {Elo: 1480}})

	assert.Equal(t, uint32(1520), here.Snapshot().Leader.Elo)
	assert.Equal(t, uint32(1480), there.Snapshot().Leader.Elo)
	assert.Equal(t, []EventType{EventPlayersUpdated}, drainEventTypes(quiet), "an unchanged rating was announced again")
	assert.Nil(t, m.FindLobbyByPlayer(gone))
}

func TestRefreshRatings_ALateReplyDoesNotBringBackAnOlderRating(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)
	p := signedIn(t, m, 1)
	l, err := m.CreateLobby(p, WithCardGame("mockgame"))
	require.NoError(t, err)

	m.refreshRatings("mockgame", map[uuid.UUID]db.StoredRating{p.UserID: {Elo: 1530, MatchesPlayed: 12}})
	m.refreshRatings("mockgame", map[uuid.UUID]db.StoredRating{p.UserID: {Elo: 1516, MatchesPlayed: 11}})

	assert.Equal(t, uint32(1530), l.Snapshot().Leader.Elo)
}

func TestRefreshRatings_ASeatlessPlayerSitsDownWithTheWrittenRating(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)
	forfeiter, joiner, host := signedIn(t, m, 3), signedIn(t, m, 4), signedIn(t, m, 5)
	m.refreshRatings("mockgame", map[uuid.UUID]db.StoredRating{forfeiter.UserID: {Elo: 1486}, joiner.UserID: {Elo: 1456}})

	own, err := m.CreateLobby(forfeiter, WithCardGame("mockgame"))
	require.NoError(t, err)
	leader := own.Snapshot().Leader
	assert.Equal(t, uint32(1486), leader.Elo, "the new table seated the login's rating")
	assert.Equal(t, uint32(1700), leader.Player.Ratings["other"], "another game's rating was lost")
	assert.True(t, leader.Player.Equal(forfeiter))
	assert.Equal(t, map[string]uint32{"other": 1700}, forfeiter.Ratings, "the session's map changed under it")

	open, err := m.CreateLobby(host, WithCardGame("mockgame"), WithPrivate(false))
	require.NoError(t, err)
	browse := m.BrowseLobbies(joiner, BrowseFilter{})
	require.NotEmpty(t, browse)
	assert.Equal(t, 1500-1456, browse[0].EloDelta, "matchmaking ranked by the login's rating")

	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), open.Code(), joiner)))
	assert.Equal(t, uint32(1456), open.Snapshot().Guests[0].Elo, "the joined table seated the login's rating")
}

func TestRefreshRatings_APlayerMidwayThroughSittingDownIsSeatedWithTheWrittenRating(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)
	p := signedIn(t, m, 3)
	var wg sync.WaitGroup
	m.mu.Lock()
	wg.Go(func() { m.refreshRatings("mockgame", map[uuid.UUID]db.StoredRating{p.UserID: {Elo: 1486}}) })

	assert.Eventually(t, func() bool { return m.ratings.appliedTo(p).Ratings["mockgame"] == 1486 }, 2*time.Second, time.Millisecond,
		"the tables are looked up first: a seat taken after that lookup keeps the login's rating")
	m.mu.Unlock()
	wg.Wait()
}

func TestDisconnectPlayer_ForgetsTheWrittenRatingsOfASeatlessPlayer(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)
	p := signedIn(t, m, 3)
	m.refreshRatings("mockgame", map[uuid.UUID]db.StoredRating{p.UserID: {Elo: 1486}})
	require.NotEmpty(t, m.ratings.byPlayer, "the write was not kept for the seatless player")

	m.DisconnectPlayer(t.Context(), p)

	assert.Empty(t, m.ratings.byPlayer)
}

func TestRefreshRatings_KeepsNothingForAPlayerWhoIsGone(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)
	p := signedIn(t, m, 3)
	m.DisconnectPlayer(t.Context(), p)

	m.refreshRatings("mockgame", map[uuid.UUID]db.StoredRating{p.UserID: {Elo: 1486}})

	assert.Empty(t, m.ratings.byPlayer, "the next login reads the rating from the database; this copy is never freed")
}

func TestRefreshRatings_DoesNotRaceReadersOfTheOldSeat(t *testing.T) {
	t.Parallel()
	m := newTestManager(t, nil)
	p := signedIn(t, m, 1)
	l, err := m.CreateLobby(p, WithCardGame("mockgame"))
	require.NoError(t, err)

	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 200 {
				seat := l.Snapshot().Leader.Player
				_ = seat.Ratings["mockgame"]
				_ = len(seat.Ratings)
			}
		})
	}
	for i := range 200 {
		m.refreshRatings("mockgame", map[uuid.UUID]db.StoredRating{p.UserID: {Elo: uint32(1500 + i)}})
	}
	wg.Wait()
	assert.Equal(t, uint32(1699), l.Snapshot().Leader.Elo)
}
