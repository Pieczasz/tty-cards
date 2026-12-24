package main

import (
	"fmt"
	"io"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/Pieczasz/tty-cards/internal/tui"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type recorder struct {
	mu        sync.Mutex
	moves     int
	unapplied int
	games     int
	errs      []error
}

func (r *recorder) recordMove(time.Duration) { r.mu.Lock(); r.moves++; r.mu.Unlock() }
func (r *recorder) recordUnappliedMove()     { r.mu.Lock(); r.unapplied++; r.mu.Unlock() }
func (r *recorder) recordGame()              { r.mu.Lock(); r.games++; r.mu.Unlock() }
func (r *recorder) fail(err error)           { r.mu.Lock(); r.errs = append(r.errs, err); r.mu.Unlock() }

func (r *recorder) snapshot() *recorder {
	r.mu.Lock()
	defer r.mu.Unlock()
	return &recorder{moves: r.moves, unapplied: r.unapplied, games: r.games, errs: slices.Clone(r.errs)}
}

func TestBots_PlayWholeGamesThroughTheRealTUI(t *testing.T) {
	t.Parallel()
	for _, seats := range []int{2, 4} {
		t.Run(fmt.Sprintf("%d_seats", seats), func(t *testing.T) {
			t.Parallel()
			stats := playTable(t, seats, 2)

			assert.Zero(t, stats.unapplied, "every move the bots sent was applied")
			assert.Greater(t, stats.moves, 2*seats, "the bots played rather than waited on the clock")
		})
	}
}

const maxMovesPerGame = 500

func playTable(t *testing.T, seats, games int) *recorder {
	t.Helper()
	mgr := lobby.NewManager(t.Context(), nil, catalog.NewRegistry(catalog.Games))
	stats := &recorder{}
	tbl := newTable()
	stop := make(chan struct{})
	var bots sync.WaitGroup

	for seat := range seats {
		model := tui.New(tui.Deps{
			SessionCtx: t.Context(), LobbyManager: mgr, Games: catalog.Games,
			Player: lobby.NewPlayer(&db.User{ID: testutil.UID(seat + 1), Username: fmt.Sprintf("bot_%d", seat)}),
		})
		_, scr, keys := startProgram(t, model)
		b := &bot{
			host: seat == 0, seats: seats, table: tbl, scr: scr, keys: keys, stats: stats, stop: stop,
			pace: pace{thinkMin: time.Millisecond, thinkMax: 10 * time.Millisecond, menu: 10 * time.Millisecond},
		}
		bots.Go(b.run)
	}
	t.Cleanup(func() {
		close(stop)
		bots.Wait()
	})

	const stallAfter = lobbyPatience + game.DefaultTurnTimeout
	maxMoves := games * maxMovesPerGame
	budget := 10 * time.Minute
	if d, ok := t.Deadline(); ok {
		budget = time.Until(d) - 10*time.Second
	}
	var snap *recorder
	moves, lastMove := 0, time.Now()
	require.Eventually(t, func() bool {
		snap = stats.snapshot()
		if snap.moves > moves {
			moves, lastMove = snap.moves, time.Now()
		}
		return snap.games >= games || len(snap.errs) > 0 ||
			time.Since(lastMove) > stallAfter || snap.moves > maxMoves
	}, budget, 20*time.Millisecond, "the bots were still playing when the test ran out of time")
	require.Empty(t, snap.errs, "a bot gave up")
	require.LessOrEqual(t, snap.moves, maxMoves, "%d games did not finish in %d moves", games, maxMoves)
	require.GreaterOrEqual(t, snap.games, games, "no move landed for %v after %d moves", stallAfter, snap.moves)
	return snap
}

func TestBot_ReportsALostSeat(t *testing.T) {
	t.Parallel()
	stats := &recorder{}
	b := &bot{seated: true, stats: stats}

	err := b.step([]string{"n new game · f join game · p profile"})

	require.Error(t, err)
	require.NotErrorIs(t, err, errParked)
	assert.Contains(t, err.Error(), "seat is gone")
}

func TestBot_TimesThePickerConfirmFromTheKeypress(t *testing.T) {
	t.Parallel()
	b := &bot{
		scr: newScreen(termWidth, termHeight), keys: io.Discard, stats: &recorder{},
		stop: make(chan struct{}), pace: pace{menu: 100 * time.Millisecond},
	}
	frame := []string{"Pick a suit:", "> YOUR TURN <", gameKeys + " · enter play · esc back"}

	before := time.Now()
	err := b.step(frame)

	require.NoError(t, err)
	require.NotNil(t, b.pending, "the confirm is a move in flight")
	assert.GreaterOrEqual(t, b.pending.at.Sub(before), 50*time.Millisecond, "the clock started before the pause")
}

func TestBot_TheGameOverScreenSettlesTheWinningMove(t *testing.T) {
	t.Parallel()
	stats := &recorder{}
	b := &bot{
		scr: newScreen(termWidth, termHeight), keys: io.Discard, stats: stats, stop: make(chan struct{}),
		pending: &pendingMove{at: time.Now(), hand: 1},
	}

	err := b.step([]string{"MATCH COMPLETE - load_0001 wins", "enter back to lobby"})

	require.NoError(t, err)
	assert.Nil(t, b.pending)
	assert.Equal(t, 1, stats.moves)
}
