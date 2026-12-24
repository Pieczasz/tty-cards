package poker

import (
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/gametest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRankPlayers_Order(t *testing.T) {
	t.Parallel()

	t.Run("the bigger stack finishes higher", func(t *testing.T) {
		t.Parallel()
		state, extra := tableWithChips(100, 900)

		ranked := rankPlayers(state, extra)

		require.Len(t, ranked, 2)
		assert.Equal(t, "p1", ranked[0].Player.ID, "900 beats 100")
		assert.Equal(t, "p0", ranked[1].Player.ID)
	})

	t.Run("level stacks share first place whatever they were holding", func(t *testing.T) {
		t.Parallel()
		state, extra := tableWithChips(500, 500)
		extra.ReachedShowdown = true
		state.Players[0].Cards = []deck.Card{
			{Rank: deck.Two, Suit: deck.Clubs}, {Rank: deck.Three, Suit: deck.Diamonds},
		}
		state.Players[1].Cards = []deck.Card{
			{Rank: deck.Ace, Suit: deck.Clubs}, {Rank: deck.Ace, Suit: deck.Diamonds},
		}
		extra.Table = []deck.Card{
			{Rank: deck.Ace, Suit: deck.Hearts},
			{Rank: deck.Seven, Suit: deck.Spades},
			{Rank: deck.Nine, Suit: deck.Clubs},
		}

		ranked := rankPlayers(state, extra)

		assert.Equal(t, []int{1, 1}, []int{ranked[0].Place, ranked[1].Place})
	})
}

func TestStandings_ChopStableByID(t *testing.T) {
	t.Parallel()
	state := createTestState()
	extra := gametest.Extra[*State](t, state)
	extra.Table = []deck.Card{
		{Rank: deck.Ace, Suit: deck.Spades},
		{Rank: deck.King, Suit: deck.Spades},
		{Rank: deck.Queen, Suit: deck.Spades},
		{Rank: deck.Jack, Suit: deck.Spades},
		{Rank: deck.Nine, Suit: deck.Hearts},
	}
	state.Players[0].Cards = []deck.Card{{Rank: deck.Two, Suit: deck.Clubs}, {Rank: deck.Three, Suit: deck.Clubs}}
	state.Players[1].Cards = []deck.Card{{Rank: deck.Four, Suit: deck.Clubs}, {Rank: deck.Five, Suit: deck.Clubs}}
	state.Players[2].Cards = []deck.Card{{Rank: deck.Six, Suit: deck.Clubs}, {Rank: deck.Seven, Suit: deck.Clubs}}
	extra.Seats["p1"].Chips = 1000
	extra.Seats["p2"].Chips = 1000
	extra.Seats["p3"].Chips = 1000

	standings := (&Rules{}).Standings(state)
	assert.Equal(t, []string{"p1", "p2", "p3"}, []string{standings[0].Player.ID, standings[1].Player.ID, standings[2].Player.ID})
}

func TestStandings_DrawsShareAPlace(t *testing.T) {
	t.Parallel()

	t.Run("a board that plays is a three-way draw", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		extra := gametest.Extra[*State](t, state)
		extra.Table = []deck.Card{
			{Rank: deck.Ace, Suit: deck.Spades}, {Rank: deck.King, Suit: deck.Spades},
			{Rank: deck.Queen, Suit: deck.Spades}, {Rank: deck.Jack, Suit: deck.Spades},
			{Rank: deck.Nine, Suit: deck.Hearts},
		}
		state.Players[0].Cards = []deck.Card{{Rank: deck.Two, Suit: deck.Clubs}, {Rank: deck.Three, Suit: deck.Clubs}}
		state.Players[1].Cards = []deck.Card{{Rank: deck.Four, Suit: deck.Clubs}, {Rank: deck.Five, Suit: deck.Clubs}}
		state.Players[2].Cards = []deck.Card{{Rank: deck.Six, Suit: deck.Clubs}, {Rank: deck.Seven, Suit: deck.Clubs}}
		for _, id := range []string{"p1", "p2", "p3"} {
			extra.Seats[id].Chips = 1000
		}

		s1, s2, s3 := placeOf(t, state, "p1"), placeOf(t, state, "p2"), placeOf(t, state, "p3")
		assert.Equal(t, s1, s2)
		assert.Equal(t, s2, s3, "identical stacks and identical hands are one place")
	})

	t.Run("busting on the same hand is a draw, on different hands is not", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		extra := gametest.Extra[*State](t, state)
		extra.Seats = map[string]*Seat{
			"p1": {Chips: 3000},
			"p2": {BustedAtHand: 4},
			"p3": {BustedAtHand: 4},
		}

		assert.Equal(t, placeOf(t, state, "p2"), placeOf(t, state, "p3"),
			"both went out on hand 4 - chips alone would call this a tie, and so should we")
		assert.NotEqual(t, placeOf(t, state, "p1"), placeOf(t, state, "p2"))

		extra.Seats["p3"].BustedAtHand = 7
		assert.NotEqual(t, placeOf(t, state, "p2"), placeOf(t, state, "p3"),
			"p3 lasted three hands longer: equal chips, but not a draw")
	})
}

func TestStandings_EqualStacksShareAPlaceWhateverHappenedInTheLastHand(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		showdown bool
		leave    bool
		fold     bool
	}{
		{name: "two leavers at 1000", showdown: true, leave: true},
		{name: "a hand won face-down", showdown: false},
		{name: "a showdown one of them had the better cards in", showdown: true},
		{name: "one of them folded the last hand", fold: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			state := createTestState()
			extra := gametest.Extra[*State](t, state)
			extra.Table = []deck.Card{
				{Rank: deck.Ace, Suit: deck.Hearts}, {Rank: deck.Nine, Suit: deck.Diamonds},
				{Rank: deck.Seven, Suit: deck.Spades}, {Rank: deck.Five, Suit: deck.Clubs},
				{Rank: deck.Eight, Suit: deck.Hearts},
			}
			extra.ReachedShowdown = tt.showdown
			extra.Seats["p3"].Folded = tt.fold
			extra.Seats["p1"].Chips = 500
			if tt.leave {
				state.LeftPlayers = state.Players[1:]
				state.Players = state.Players[:1]
			}

			assert.Equal(t, placeOf(t, state, "p2"), placeOf(t, state, "p3"))
			assert.NotEqual(t, placeOf(t, state, "p1"), placeOf(t, state, "p2"), "p1 is 500 chips behind")
		})
	}
}

func placeOf(t *testing.T, state *game.State, id string) int {
	t.Helper()
	for _, s := range (&Rules{}).Standings(state) {
		if s.Player.ID == id {
			return s.Place
		}
	}
	t.Fatalf("%s is not ranked", id)
	return 0
}
