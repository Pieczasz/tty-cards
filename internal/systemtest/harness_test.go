package systemtest

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/poker"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"uuid"

	"github.com/stretchr/testify/require"
)

func joinErr(_ *lobby.Lobby, err error) error { return err }

const eventTimeout = 10 * time.Second

type finalizedMatch struct {
	gameName string
	seats    []db.Seat
}

type finalizeSignal struct {
	signal chan struct{}
}

func newFinalizeSignal() finalizeSignal {
	return finalizeSignal{signal: make(chan struct{}, 8)}
}

func (s finalizeSignal) fire() {
	select {
	case s.signal <- struct{}{}:
	default:
	}
}

func (s finalizeSignal) awaitFinalize(t *testing.T) {
	t.Helper()
	select {
	case <-s.signal:
	case <-time.After(30 * time.Second):
		t.Fatal("ranked finalize never ran")
	}
}

type rankedFinalizeRecorder struct {
	db.MatchRepository
	finalizeSignal

	mu        sync.Mutex
	finalized []finalizedMatch
}

func newRankedFinalizeRecorder() *rankedFinalizeRecorder {
	return &rankedFinalizeRecorder{finalizeSignal: newFinalizeSignal()}
}

func (r *rankedFinalizeRecorder) FinalizeRankedMatch(
	ctx context.Context,
	ref db.GameRef,
	seats []db.Seat,
) (map[uuid.UUID]uint32, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	r.mu.Lock()
	r.finalized = append(r.finalized, finalizedMatch{
		gameName: ref.Name,
		seats:    slices.Clone(seats),
	})
	r.mu.Unlock()

	r.fire()
	return map[uuid.UUID]uint32{}, nil
}

func (f finalizedMatch) userIDs() []uuid.UUID {
	ids := make([]uuid.UUID, len(f.seats))
	for i, seat := range f.seats {
		ids[i] = seat.UserID
	}
	return ids
}

func (r *rankedFinalizeRecorder) calls() []finalizedMatch {
	r.mu.Lock()
	defer r.mu.Unlock()

	calls := make([]finalizedMatch, len(r.finalized))
	for i, call := range r.finalized {
		calls[i] = finalizedMatch{
			gameName: call.gameName,
			seats:    slices.Clone(call.seats),
		}
	}
	return calls
}

func newPlayer(id uuid.UUID, name string) *game.Player {
	return lobby.NewPlayer(&db.User{ID: id, Username: name})
}

func awaitGameStart(t *testing.T, l *lobby.Lobby, events <-chan lobby.Event) *game.Engine {
	t.Helper()
	deadline := time.After(eventTimeout)
	for {
		select {
		case event, ok := <-events:
			if !ok {
				t.Fatal("lobby channel closed before the game started")
			}
			if event.Type != lobby.EventGameStarted {
				continue
			}
			engine := l.ActiveGame()
			require.NotNil(t, engine, "GAME_STARTED must leave the lobby in game")
			return engine
		case <-deadline:
			t.Fatal("timed out waiting for the game to start")
		}
	}
}

func chipsInPlay(t *testing.T, engine *game.Engine) uint {
	t.Helper()
	var total uint
	engine.WithState(func(state *game.State) {
		extra, ok := state.Extra.(*poker.State)
		require.True(t, ok)
		total = extra.Pool
		for _, seat := range extra.Seats {
			total += seat.Chips
		}
	})
	return total
}

func playOutMatch(t *testing.T, engine *game.Engine) {
	t.Helper()
	for range maxActions * poker.HandsPerMatch {
		if engine.IsFinished() {
			return
		}
		if !actOnce(engine) {
			break
		}
	}
	require.True(t, engine.IsFinished(), "the match must reach its end")
}

func actOnce(engine *game.Engine) bool {
	playerID := engine.CurrentPlayerID()
	for _, action := range []game.Action{
		poker.ActionCheck{},
		poker.ActionCall{},
		poker.ActionFold{},
		poker.ActionNextHand{},
	} {
		if err := engine.SubmitAction(playerID, action); err == nil {
			return true
		}
	}
	return false
}

func playerByID(t *testing.T, players []*game.Player, id string) *game.Player {
	t.Helper()
	for _, p := range players {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("no seated player %s", id)
	return nil
}

const clockPlayOutSteps = 5000

func playOutByClock(t *testing.T, engine *game.Engine) {
	t.Helper()
	for step := range clockPlayOutSteps {
		if engine.IsFinished() {
			return
		}
		id := engine.CurrentPlayerID()
		require.NotEmpty(t, id, "step %d: finished tables have no actor, unfinished ones must", step)
		var act game.Action
		engine.WithState(func(s *game.State) {
			act = s.Rules.TimeoutAction(s)
		})
		require.NotNil(t, act, "step %d: TimeoutAction returned nil", step)
		require.NoError(t, engine.SubmitAction(id, act), "step %d: %s", step, act.Name())
	}
	require.True(t, engine.IsFinished(), "match did not end within %d auto-play steps", clockPlayOutSteps)
}

func startFilledLobby(
	t *testing.T, manager *lobby.Manager, slug string, n int, ranked bool,
) (*lobby.Lobby, *game.Engine, []*game.Player) {
	t.Helper()
	require.GreaterOrEqual(t, n, 2)
	players := numberedPlayers(n)
	l := seatPlayers(t, manager, players, lobby.WithCardGame(slug), lobby.WithMaxPlayers(n), lobby.WithRanked(ranked))
	return l, startGame(t, manager, l, players), players
}

func numberedPlayers(n int) []*game.Player {
	players := make([]*game.Player, n)
	for i := range n {
		players[i] = newPlayer(testutil.UID(i+1), fmt.Sprintf("p%d", i+1))
	}
	return players
}

func seatPlayers(t *testing.T, manager *lobby.Manager, players []*game.Player, opts ...lobby.Option) *lobby.Lobby {
	t.Helper()
	l, err := manager.CreateLobby(players[0], opts...)
	require.NoError(t, err)
	joinGuests(t, manager, l, players[1:])
	return l
}

func joinGuests(t *testing.T, manager *lobby.Manager, l *lobby.Lobby, guests []*game.Player) {
	t.Helper()
	for _, guest := range guests {
		require.NoError(t, joinErr(manager.JoinLobbyByCode(t.Context(), l.Code(), guest)), "guest %s should join", guest.ID)
	}
}

func startGame(t *testing.T, manager *lobby.Manager, l *lobby.Lobby, players []*game.Player) *game.Engine {
	t.Helper()
	events := subscribeLobby(t, l, players[0].ID)
	readyAll(t, manager, players)
	return awaitGameStart(t, l, events)
}

func readyAll(t *testing.T, manager *lobby.Manager, players []*game.Player) {
	t.Helper()
	for _, p := range players {
		require.NoError(t, manager.ToggleReady(p), "%s ready", p.ID)
	}
}

func subscribeLobby(t *testing.T, l *lobby.Lobby, playerID string) <-chan lobby.Event {
	t.Helper()
	events, err := l.Subscribe(playerID)
	require.NoError(t, err)
	t.Cleanup(func() { l.Unsubscribe(playerID, events) })
	return events
}
