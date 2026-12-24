package systemtest

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/poker"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func joinErr(_ *lobby.Lobby, err error) error { return err }

const (
	eventTimeout = 10 * time.Second
	drainTimeout = 15 * time.Second
)

type matchKind string

const (
	casualMatch      matchKind = "casual"
	rankedMatch      matchKind = "ranked"
	interruptedMatch matchKind = "interrupted"
)

type recordedMatch struct {
	kind  matchKind
	game  string
	seats []db.Seat
}

func (m recordedMatch) userIDs() []uuid.UUID {
	ids := make([]uuid.UUID, len(m.seats))
	for i, seat := range m.seats {
		ids[i] = seat.UserID
	}
	return ids
}

func userIDs(players []*game.Player) []uuid.UUID {
	ids := make([]uuid.UUID, len(players))
	for i, p := range players {
		ids[i] = p.UserID
	}
	return ids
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
		t.Fatal("the finished match was never written")
	}
}

type matchRecorder struct {
	finalizeSignal

	mu      sync.Mutex
	matches []recordedMatch
}

var _ db.MatchRepository = (*matchRecorder)(nil)

func (r *matchRecorder) RecordCasualMatch(ctx context.Context, ref db.GameRef, seats []db.Seat) error {
	return r.record(ctx, casualMatch, ref, seats)
}

func (r *matchRecorder) FinalizeRankedMatch(
	ctx context.Context, ref db.GameRef, seats []db.Seat,
) (map[uuid.UUID]db.StoredRating, error) {
	return map[uuid.UUID]db.StoredRating{}, r.record(ctx, rankedMatch, ref, seats)
}

func (r *matchRecorder) FinalizeInterruptedMatch(
	ctx context.Context, ref db.GameRef, seats []db.Seat,
) (map[uuid.UUID]db.StoredRating, error) {
	return map[uuid.UUID]db.StoredRating{}, r.record(ctx, interruptedMatch, ref, seats)
}

func (r *matchRecorder) record(ctx context.Context, kind matchKind, ref db.GameRef, seats []db.Seat) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	r.matches = append(r.matches, recordedMatch{kind: kind, game: ref.Name, seats: slices.Clone(seats)})
	r.mu.Unlock()
	r.fire()
	return nil
}

func (r *matchRecorder) recorded() []recordedMatch {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.matches)
}

func (r *matchRecorder) awaitOnlyMatch(t *testing.T, manager *lobby.Manager, kind matchKind, game string) recordedMatch {
	t.Helper()
	r.awaitFinalize(t)
	require.True(t, manager.WaitForFinalizers(drainTimeout), "watchers did not drain")
	matches := r.recorded()
	require.Len(t, matches, 1, "a finished match is written exactly once")
	assert.Equal(t, kind, matches[0].kind)
	assert.Equal(t, game, matches[0].game)
	return matches[0]
}

func newManager(t *testing.T) (*lobby.Manager, *matchRecorder) {
	t.Helper()
	recorder := &matchRecorder{finalizeSignal: newFinalizeSignal()}
	manager := lobby.NewManager(t.Context(), recorder, catalog.NewRegistry())
	t.Cleanup(func() { assert.True(t, manager.WaitForFinalizers(drainTimeout), "watchers did not drain") })
	return manager, recorder
}

func seatedAt(l *lobby.Lobby, p *game.Player) bool {
	_, seated := l.Snapshot().SeatOf(p)
	return seated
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

func otherSeatID(players []*game.Player, id string) string {
	for _, p := range players {
		if p.ID != id {
			return p.ID
		}
	}
	return ""
}

func requireLeft(t *testing.T, engine *game.Engine, id string) {
	t.Helper()
	for _, s := range engine.Standings() {
		if s.Player != nil && s.Player.ID == id {
			require.True(t, s.Left)
			return
		}
	}
	t.Fatalf("leaver %s missing from standings", id)
}

const clockPlayOutSteps = 5000

func playOutByClock(t *testing.T, engine *game.Engine) {
	t.Helper()
	for range clockPlayOutSteps {
		if engine.IsFinished() {
			return
		}
		clockStep(t, engine)
	}
	require.True(t, engine.IsFinished(), "match did not end within %d auto-play steps", clockPlayOutSteps)
}

func clockSteps(t *testing.T, engine *game.Engine, steps int) {
	t.Helper()
	for step := range steps {
		require.False(t, engine.IsFinished(), "ended at auto-play step %d of %d", step, steps)
		clockStep(t, engine)
	}
}

func clockStep(t *testing.T, engine *game.Engine) {
	t.Helper()
	id := engine.CurrentPlayerID()
	require.NotEmpty(t, id, "a table in play has a seat to act")
	act := timeoutAction(engine)
	require.NotNil(t, act, "TimeoutAction returned nil")
	require.NoError(t, engine.SubmitAction(id, act), "%s", act.Name())
}

func timeoutAction(engine *game.Engine) game.Action {
	var act game.Action
	engine.WithState(func(s *game.State) { act = s.Rules.TimeoutAction(s) })
	return act
}

func startFilledLobby(
	t *testing.T, manager *lobby.Manager, slug string, n int, ranked bool,
) (*lobby.Lobby, *game.Engine, []*game.Player) {
	t.Helper()
	require.GreaterOrEqual(t, n, 2)
	players := nPlayers(1, n)
	l := seatPlayers(t, manager, players, lobby.WithCardGame(slug), lobby.WithMaxPlayers(n), lobby.WithRanked(ranked))
	removeAtCleanup(t, manager, l.Code())
	return l, startGame(t, manager, l, players), players
}

func nPlayers(start, n int) []*game.Player {
	out := make([]*game.Player, n)
	for i := range n {
		id := start + i
		out[i] = newPlayer(testutil.UID(id), fmt.Sprintf("p%d", id))
	}
	return out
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

func waitOrFail(t *testing.T, wg *sync.WaitGroup, d time.Duration) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatal("timed out waiting for lobby operations")
	}
}

func everyoneLeaves(manager *lobby.Manager, l *lobby.Lobby) {
	table := l.Snapshot()
	for _, guest := range table.Guests {
		manager.LeaveLobby(guest.Player)
	}
	manager.LeaveLobby(table.Leader.Player)
}

func removeAtCleanup(t *testing.T, manager *lobby.Manager, codes ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, code := range codes {
			if l, err := manager.FindLobbyByCode(code); err == nil {
				everyoneLeaves(manager, l)
			}
		}
	})
}
