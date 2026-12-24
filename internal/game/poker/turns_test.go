package poker

import (
	"testing"

	"github.com/Pieczasz/tty-cards/internal/game/gametest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBettingRoundComplete(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		currentBet uint
		seats      []seat
		want       bool
	}{
		{
			name:       "acted and matched exactly",
			currentBet: 100,
			seats: []seat{
				{id: "a", chips: 900, bet: 100, acted: true},
				{id: "b", chips: 900, bet: 100, acted: true},
			},
			want: true,
		},
		{
			name:       "one chip short still owes",
			currentBet: 100,
			seats: []seat{
				{id: "a", chips: 900, bet: 100, acted: true},
				{id: "b", chips: 901, bet: 99, acted: true},
			},
			want: false,
		},
		{
			name:       "matched but never acted",
			currentBet: 0,
			seats: []seat{
				{id: "a", chips: 900, acted: true},
				{id: "b", chips: 900},
			},
			want: false,
		},
		{
			name:       "folded, all-in and broke seats owe nothing",
			currentBet: 100,
			seats: []seat{
				{id: "a", chips: 900, bet: 100, acted: true},
				{id: "b", chips: 900, folded: true},
				{id: "c", chips: 900, allIn: true},
				{id: "d", chips: 0},
			},
			want: true,
		},
		{
			name:       "the one seat that can act already covers every all-in",
			currentBet: 0,
			seats: []seat{
				{id: "a", chips: 900},
				{id: "b", allIn: true},
				{id: "c", allIn: true},
			},
			want: true,
		},
		{
			name:       "the one seat that can act is short of an all-in",
			currentBet: 100,
			seats: []seat{
				{id: "a", chips: 900, bet: 20, acted: true},
				{id: "b", bet: 100, allIn: true},
			},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			state, extra := seatedRound(tt.currentBet, tt.seats...)
			assert.Equal(t, tt.want, bettingRoundComplete(state, extra))
		})
	}
}

func TestNextToAct(t *testing.T) {
	t.Parallel()

	t.Run("wraps all the way back to the starting seat", func(t *testing.T) {
		t.Parallel()
		state, extra := seatedRound(0,
			seat{id: "a", chips: 900},
			seat{id: "b", chips: 900, folded: true},
		)

		assert.Equal(t, 0, nextToAct(state, extra, 0), "the only live seat is the one we started from")
	})

	t.Run("a seat that acted and matched is not asked again", func(t *testing.T) {
		t.Parallel()
		state, extra := seatedRound(100,
			seat{id: "a", chips: 900, bet: 100, acted: true},
			seat{id: "b", chips: 900, bet: 100, acted: true},
		)

		assert.Equal(t, -1, nextToAct(state, extra, 0), "nobody owes anything, so nobody is on turn")
	})

	t.Run("a seat that acted but was raised on owes again", func(t *testing.T) {
		t.Parallel()
		state, extra := seatedRound(200,
			seat{id: "a", chips: 900, bet: 200, acted: true},
			seat{id: "b", chips: 900, bet: 100, acted: true},
		)

		assert.Equal(t, 1, nextToAct(state, extra, 0))
	})

	t.Run("skips folded, all-in and broke seats", func(t *testing.T) {
		t.Parallel()
		state, extra := seatedRound(0,
			seat{id: "a", chips: 900, acted: true},
			seat{id: "b", chips: 900, folded: true},
			seat{id: "c", chips: 900, allIn: true},
			seat{id: "d", chips: 0},
			seat{id: "e", chips: 900},
		)

		assert.Equal(t, 4, nextToAct(state, extra, 0))
	})
}

func TestFirstToActPostflop(t *testing.T) {
	t.Parallel()

	t.Run("comes back around to the dealer", func(t *testing.T) {
		t.Parallel()
		state, extra := seatedRound(0,
			seat{id: "a", chips: 900},
			seat{id: "b", chips: 900, folded: true},
		)
		extra.DealerIndex = 0
		state.CurrentTurn = 1

		assert.Equal(t, 0, firstToActPostflop(state, extra))
	})

	t.Run("a seat with no chips left cannot open", func(t *testing.T) {
		t.Parallel()
		state, extra := seatedRound(0,
			seat{id: "a", chips: 900},
			seat{id: "b", chips: 0},
			seat{id: "c", chips: 900},
		)
		extra.DealerIndex = 0

		assert.Equal(t, 2, firstToActPostflop(state, extra), "seat 1 is broke, so seat 2 opens")
	})
}

func TestContinueHand_SeatZeroCanBeNext(t *testing.T) {
	t.Parallel()
	state, extra := seatedRound(100,
		seat{id: "a", chips: 900, bet: 50, acted: true},
		seat{id: "b", chips: 900, bet: 100, acted: true},
	)
	extra.Phase = PhaseFlop
	state.CurrentTurn = 1

	require.NoError(t, continueHand(state, extra, state.CurrentTurn))

	require.NotNil(t, state.OverrideNextTurn)
	assert.Equal(t, 0, *state.OverrideNextTurn, "seat 0 still owes chips, so it is on turn")
	assert.Equal(t, PhaseFlop, extra.Phase, "the round is not over, so the street does not advance")
}

func TestNextFundedSeat_SkipsBrokeSeatsForward(t *testing.T) {
	t.Parallel()

	t.Run("steps over the broke seat next door", func(t *testing.T) {
		t.Parallel()
		state, extra := seatedRound(0,
			seat{id: "a", chips: 900},
			seat{id: "b", chips: 0},
			seat{id: "c", chips: 900},
		)

		assert.Equal(t, 2, nextFundedSeat(state, extra, 0), "seat 1 is out, so the blind moves to seat 2")
	})

	t.Run("nobody else funded leaves the marker where it was", func(t *testing.T) {
		t.Parallel()
		state, extra := seatedRound(0,
			seat{id: "a", chips: 900},
			seat{id: "b", chips: 0},
		)

		assert.Equal(t, 0, nextFundedSeat(state, extra, 0))
	})
}

func TestNextToAct_SkipsFolded(t *testing.T) {
	t.Parallel()
	state := createTestState()
	extra := gametest.Extra[*State](t, state)
	extra.Seats["p2"].Folded = true
	extra.Seats["p1"].Acted = true
	extra.CurrentBet = 0
	next := nextToAct(state, extra, 0)
	assert.Equal(t, 2, next)
}
