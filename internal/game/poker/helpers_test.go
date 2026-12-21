package poker

import (
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/gametest"
)

func withExtra(t gametest.TB, e *game.Engine, fn func(*State)) {
	t.Helper()
	e.WithState(func(s *game.State) { fn(gametest.Extra[*State](t, s)) })
}

func seatsWithChips(chips map[string]uint) map[string]*Seat {
	seats := make(map[string]*Seat, len(chips))
	for id, c := range chips {
		seats[id] = &Seat{Chips: c}
	}
	return seats
}

func stacks(extra *State) map[string]uint {
	out := make(map[string]uint, len(extra.Seats))
	for id, seat := range extra.Seats {
		out[id] = seat.Chips
	}
	return out
}

func contributions(extra *State) map[string]uint {
	out := make(map[string]uint, len(extra.Seats))
	for id, seat := range extra.Seats {
		out[id] = seat.Contributed
	}
	return out
}

func readExtra[T any](t gametest.TB, e *game.Engine, fn func(*State) T) T {
	t.Helper()
	var out T
	withExtra(t, e, func(s *State) { out = fn(s) })
	return out
}
