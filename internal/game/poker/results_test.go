package poker

import (
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/gametest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMatchStandings_SharesAPlaceAndListsLeaversLast(t *testing.T) {
	t.Parallel()
	engine := startTable(t, 4)
	t.Cleanup(engine.Close)
	engine.WithState(func(s *game.State) {
		extra := gametest.Extra[*State](t, s)
		extra.Seats["p1"].Chips = 1500
		extra.Seats["p2"].Chips = 1500
		extra.Seats["p3"].Chips = 0
		extra.Seats["p4"].Chips = 1000
		extra.handStartChips = chipsInPlay(extra)
	})
	engine.RemovePlayer("p4")

	var placings []Placing
	engine.WithState(func(s *game.State) { placings = MatchStandings(s, "p1") })

	require.Len(t, placings, 4)
	got := make([][2]any, len(placings))
	for i, p := range placings {
		got[i] = [2]any{p.PlayerID, p.Place}
	}
	assert.Equal(t, [][2]any{{"p1", 1}, {"p2", 1}, {"p3", 3}, {"p4", 4}}, got)
	assert.False(t, placings[2].Left, "a busted seat is still seated")
	assert.True(t, placings[3].Left)
}

func TestLeftThisHand_NamesOnlyWhoLeftDuringTheCurrentHand(t *testing.T) {
	t.Parallel()
	engine := startTable(t, 4)
	t.Cleanup(engine.Close)

	engine.RemovePlayer("p4")
	engine.WithState(func(s *game.State) {
		assert.Equal(t, []string{"p4"}, LeftThisHand(s), "a seat that left mid-hand")
		gametest.Extra[*State](t, s).HandNumber++
		assert.Empty(t, LeftThisHand(s), "a seat that left in an earlier hand")
	})
}

func TestLeftThisHand_CountsALeaveBetweenHandsAgainstTheHandJustPlayed(t *testing.T) {
	t.Parallel()
	engine := startTable(t, 2)
	t.Cleanup(engine.Close)
	require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), ActionFold{}))
	require.True(t, readExtra(t, engine, (*State).HandComplete))

	engine.RemovePlayer("p2")

	engine.WithState(func(s *game.State) { assert.Equal(t, []string{"p2"}, LeftThisHand(s)) })
	assert.True(t, engine.IsFinished(), "heads-up, the leave ends the match")
}

func TestSeatsFor_ButtonAndBlindsStayAsDealtWhenASeatLeaves(t *testing.T) {
	t.Parallel()
	engine := startTable(t, 4)
	t.Cleanup(engine.Close)

	labels := func() map[string]string {
		out := map[string]string{}
		engine.WithState(func(s *game.State) {
			for _, v := range SeatsFor(s, "") {
				out[v.PlayerID] = seatLabel(v)
			}
		})
		return out
	}
	before := labels()
	var dealer string
	for id, label := range before {
		if label == "D" {
			dealer = id
		}
	}
	require.NotEmpty(t, dealer)

	engine.RemovePlayer(dealer)

	after := labels()
	delete(before, dealer)
	assert.Equal(t, before, after, "the remaining seats keep the labels they were dealt")
}

func seatLabel(v SeatView) string {
	switch {
	case v.IsDealer:
		return "D"
	case v.IsSB:
		return "SB"
	case v.IsBB:
		return "BB"
	}
	return ""
}

func multiPotShowdown(t *testing.T) (*game.State, *State) {
	t.Helper()
	state, extra := sidePotState(t, map[string]uint{"short": 400, "mid": 900, "big": 900})
	state.Phase = game.Playing
	extra.Phase = PhaseRiver
	extra.Table = []deck.Card{
		card(deck.Two, deck.Hearts), card(deck.Seven, deck.Hearts), card(deck.Nine, deck.Hearts),
		card(deck.King, deck.Clubs), card(deck.Four, deck.Spades),
	}
	hands := map[string][]deck.Card{
		"short": {card(deck.Ace, deck.Hearts), card(deck.Three, deck.Hearts)},
		"mid":   {card(deck.King, deck.Spades), card(deck.King, deck.Diamonds)},
		"big":   {card(deck.Queen, deck.Spades), card(deck.Jack, deck.Diamonds)},
	}
	for _, p := range state.Players {
		p.Cards = hands[p.ID]
		extra.Seats[p.ID].AllIn = p.ID == "short"
	}
	return state, extra
}

func TestPotResults_NameTheWinnerOfEachPot(t *testing.T) {
	t.Parallel()
	state, extra := multiPotShowdown(t)

	require.NoError(t, runShowdown(state, extra))

	assert.Equal(t, []PotResult{
		{Amount: 1200, Winners: []string{"short"}, Hand: "flush"},
		{Amount: 1000, Winners: []string{"mid"}, Hand: "three of a kind"},
	}, PotResults(state))
	assert.Equal(t, map[string]uint{"short": 1200, "mid": 1000, "big": 0}, stacks(extra),
		"reading the pots changes no payout")
}

func TestPotResults_AnUncontestedHandHasNone(t *testing.T) {
	t.Parallel()
	engine := startTable(t, 2)
	t.Cleanup(engine.Close)
	require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), ActionFold{}))

	engine.WithState(func(s *game.State) { assert.Empty(t, PotResults(s)) })
}

func TestCollectedPots_SplitsClosedRoundsAtTheAllInAndLeavesOpenBetsOut(t *testing.T) {
	t.Parallel()
	state, extra := sidePotState(t, map[string]uint{"short": 400, "mid": 1100, "big": 1000, "gone": 100}, "gone")
	extra.Phase = PhaseTurn
	extra.Seats["short"].AllIn = true
	extra.Seats["mid"].Bet = 100

	assert.Equal(t, []uint{1300, 1200}, CollectedPots(state),
		"main pot: 4 x 100 + 3 x 300; side pot: 2 x 600")

	extra.Phase = PhaseShowdown
	assert.Empty(t, CollectedPots(state), "a finished hand has its pots in PotResults")
}
