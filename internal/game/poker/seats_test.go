package poker

import (
	"fmt"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"
)

func TestSeatsFor_RevealsHoleCardsOnlyWhereTheRulesDo(t *testing.T) {
	t.Parallel()

	hole := func(a, b deck.Card) []deck.Card { return []deck.Card{a, b} }
	heroCards := hole(deck.Card{Rank: deck.Ace, Suit: deck.Spades}, deck.Card{Rank: deck.King, Suit: deck.Spades})
	villainCards := hole(deck.Card{Rank: deck.Two, Suit: deck.Clubs}, deck.Card{Rank: deck.Three, Suit: deck.Clubs})
	foldedCards := hole(deck.Card{Rank: deck.Four, Suit: deck.Hearts}, deck.Card{Rank: deck.Five, Suit: deck.Hearts})

	newState := func(phase game.Phase) *game.State {
		return &game.State{
			Phase: phase,
			Players: []*game.Player{
				{ID: "hero", Name: "alice", Cards: heroCards},
				{ID: "villain", Name: "bob", Cards: villainCards},
				{ID: "folder", Name: "carol", Cards: foldedCards},
			},
		}
	}
	newExtra := func() *State {
		return &State{
			Seats: map[string]*Seat{
				"hero":    {Chips: 100},
				"villain": {Chips: 100, AllIn: true},
				"folder":  {Folded: true},
			},
		}
	}

	tests := []struct {
		name        string
		phase       game.Phase
		showdown    bool
		wantVillain bool
		wantFolder  bool
	}{
		{
			name:  "mid-hand nobody but the hero sees a card",
			phase: game.Playing,
		},
		{
			name:        "a showdown turns the live hands up",
			phase:       game.Playing,
			showdown:    true,
			wantVillain: true,
		},
		{
			name:        "a seat that folded into the showdown still shows nothing",
			phase:       game.Playing,
			showdown:    true,
			wantVillain: true,
		},
		{
			name:        "the all-in run-out is a showdown like any other",
			phase:       game.Playing,
			showdown:    true,
			wantVillain: true,
		},
		{
			name:        "a final hand that was shown down reveals whoever was still live",
			phase:       game.Finished,
			showdown:    true,
			wantVillain: true,
		},
		{
			name:  "a final hand won face-down shows no winner cards",
			phase: game.Finished,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			state, extra := newState(tt.phase), newExtra()
			extra.ReachedShowdown = tt.showdown

			state.Extra = extra
			seats := SeatsFor(state, "hero")
			require.Len(t, seats, 3)

			byID := map[string]SeatView{}
			for _, s := range seats {
				byID[s.PlayerID] = s
			}

			assert.Equal(t, heroCards, byID["hero"].Hole, "the hero always sees their own cards")
			assertHole(t, byID["villain"], villainCards, tt.wantVillain, "the live opponent")
			assertHole(t, byID["folder"], foldedCards, tt.wantFolder, "the folded seat")

			for _, s := range seats {
				assert.Equal(t, 2, s.HandSize, "%s was dealt two cards", s.Name)
			}
		})
	}
}

func assertHole(t *testing.T, s SeatView, want []deck.Card, revealed bool, who string) {
	t.Helper()
	if revealed {
		assert.Equal(t, want, s.Hole, "%s is shown down", who)
		return
	}
	assert.Empty(t, s.Hole, "%s must not leak a hole card", who)
}

func TestSeatsFor_CopiesTheHoleCardsItReveals(t *testing.T) {
	t.Parallel()

	cards := []deck.Card{{Rank: deck.Ace, Suit: deck.Spades}, {Rank: deck.King, Suit: deck.Spades}}
	state := &game.State{
		Phase:   game.Finished,
		Players: []*game.Player{{ID: "hero", Name: "alice", Cards: cards}},
		Extra:   &State{},
	}

	seats := SeatsFor(state, "hero")
	require.Len(t, seats, 1)

	cards[0] = deck.Card{Rank: deck.Two, Suit: deck.Clubs}
	assert.Equal(t, deck.Ace, seats[0].Hole[0].Rank, "the seat holds its own copy")
}

func TestSeatsFor_ShowdownIncludesAContestingLeaver(t *testing.T) {
	t.Parallel()

	live := []deck.Card{{Rank: deck.Ace, Suit: deck.Hearts}, {Rank: deck.King, Suit: deck.Hearts}}
	mucked := []deck.Card{{Rank: deck.Two, Suit: deck.Clubs}, {Rank: deck.Three, Suit: deck.Clubs}}
	state := &game.State{
		Phase: game.Playing,
		Players: []*game.Player{
			{ID: "hero", Name: "alice"},
		},
		LeftPlayers: []*game.Player{
			{ID: "allin", Name: "bob", Cards: live},
			{ID: "mucked", Name: "carol", Cards: mucked},
		},
		Extra: &State{
			ReachedShowdown: true,
			Seats: map[string]*Seat{
				"hero":   {Chips: 100},
				"allin":  {AllIn: true},
				"mucked": {Folded: true},
			},
		},
	}

	seats := SeatsFor(state, "hero")
	require.Len(t, seats, 2)
	assert.Equal(t, live, seats[1].Hole)
	assert.Equal(t, "allin", seats[1].PlayerID)
}

func TestSeatsFor_AStateThatIsNotPokersHasNoSeats(t *testing.T) {
	t.Parallel()
	state := &game.State{Players: []*game.Player{{ID: "hero"}}}

	assert.Empty(t, SeatsFor(state, "hero"))
}

func TestSeatsFor_RevealsNoOtherHandBeforeAShowdownAndNoFoldedHandEver(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(MinPlayers, MaxPlayers).Draw(t, "players")
		stock := deck.New(rapid.Permutation(deck.Standard()).Draw(t, "stock"))
		state := &game.State{Phase: game.Playing}
		extra := &State{Seats: map[string]*Seat{}, ReachedShowdown: rapid.Bool().Draw(t, "showdown")}
		for i := range n {
			id := fmt.Sprintf("p%d", i+1)
			hole, _ := stock.DrawN(2)
			state.Players = append(state.Players, &game.Player{ID: id, Cards: hole})
			extra.Seats[id] = &Seat{Folded: rapid.Bool().Draw(t, "folded "+id), AllIn: rapid.Bool().Draw(t, "all-in "+id)}
		}
		state.Extra = extra
		viewer := rapid.SampledFrom(state.Players).Draw(t, "viewer").ID

		for i, s := range SeatsFor(state, viewer) {
			cards := state.Players[i].Cards
			switch {
			case s.PlayerID == viewer:
				require.Equal(t, cards, s.Hole, "the viewer sees their own hand")
			case !extra.ReachedShowdown:
				require.Empty(t, s.Hole, "%s's hand before any showdown", s.PlayerID)
			case s.Folded:
				require.Empty(t, s.Hole, "%s folded and mucked", s.PlayerID)
			default:
				require.Equal(t, cards, s.Hole, "%s is shown down", s.PlayerID)
			}
		}
	})
}

func TestMatchStandings_EqualChipsShareFirstPlace(t *testing.T) {
	t.Parallel()
	places := func(seats ...seat) (places []int) {
		state, _ := seatedRound(0, seats...)
		for _, p := range MatchStandings(state, "a") {
			places = append(places, p.Place)
		}
		return places
	}

	assert.Equal(t, []int{1, 1, 3}, places(seat{id: "a", chips: 1000}, seat{id: "b", chips: 1000}, seat{id: "c", chips: 400}))
	assert.Equal(t, []int{1, 1}, places(seat{id: "a", chips: 1000}, seat{id: "b", chips: 1000, folded: true}),
		"folding the last hand does not break a tie on chips")
	assert.Equal(t, []int{1, 2}, places(seat{id: "a", chips: 1400}, seat{id: "b", chips: 1000}))
}

func TestWinningHand(t *testing.T) {
	t.Parallel()

	board := []deck.Card{
		{Rank: deck.Ace, Suit: deck.Hearts}, {Rank: deck.Seven, Suit: deck.Spades}, {Rank: deck.Nine, Suit: deck.Clubs},
		{Rank: deck.King, Suit: deck.Diamonds}, {Rank: deck.Four, Suit: deck.Hearts},
	}
	aces := &game.Player{ID: "aces", Cards: []deck.Card{{Rank: deck.Ace, Suit: deck.Clubs}, {Rank: deck.Ace, Suit: deck.Diamonds}}}
	kings := &game.Player{ID: "kings", Cards: []deck.Card{{Rank: deck.King, Suit: deck.Clubs}, {Rank: deck.King, Suit: deck.Hearts}}}
	sevens := &game.Player{ID: "sevens", Cards: []deck.Card{{Rank: deck.Seven, Suit: deck.Clubs}, {Rank: deck.Two, Suit: deck.Hearts}}}

	tests := []struct {
		name     string
		showdown bool
		winners  []*game.Player
		want     string
	}{
		{name: "a showdown names the hand that won", showdown: true, winners: []*game.Player{aces}, want: "three of a kind"},
		{name: "a pot won face-down names no hand", winners: []*game.Player{aces}, want: ""},
		{name: "two pots won with the same kind of hand", showdown: true, winners: []*game.Player{kings, aces}, want: "three of a kind"},
		{name: "two pots won with different hands name neither", showdown: true, winners: []*game.Player{sevens, aces}, want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			extra := &State{Table: board, ReachedShowdown: tt.showdown, Winners: tt.winners}

			assert.Equal(t, tt.want, extra.WinningHand())
		})
	}
}

func TestWinnerNames_ListsEveryWinnerInPotOrder(t *testing.T) {
	t.Parallel()
	extra := &State{Winners: []*game.Player{{ID: "short", Name: "shorty"}, {ID: "deep", Name: "deepstack"}}}

	assert.Equal(t, []string{"shorty", "deepstack"}, extra.WinnerNames())
}

func TestSeatsFor_CarriesEachStackAsItWasAtTheDeal(t *testing.T) {
	t.Parallel()
	state, extra := tableWithChips(1000, 400)
	require.NoError(t, beginHand(state, extra, 0))

	seats := SeatsFor(state, "p0")

	assert.Equal(t, []uint{1000, 400}, []uint{seats[0].ChipsAtDeal, seats[1].ChipsAtDeal})
	assert.Equal(t, []uint{975, 350}, []uint{seats[0].Chips, seats[1].Chips}, "the blinds are already out")
}

func TestSeatsFor_NamesAHandOnlyWhereItIsShownDown(t *testing.T) {
	t.Parallel()
	pair := func(r deck.Rank) []deck.Card {
		return []deck.Card{{Rank: r, Suit: deck.Clubs}, {Rank: r, Suit: deck.Diamonds}}
	}
	tests := []struct {
		name     string
		showdown bool
		want     map[string]string
	}{
		{
			name: "a showdown", showdown: true,
			want: map[string]string{"winner": "three of a kind", "loser": "pair", "folder": "", "leaver": "three of a kind"},
		},
		{
			name: "a pot won face-down",
			want: map[string]string{"winner": "", "loser": "", "folder": ""},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			state := &game.State{
				Phase: game.Playing,
				Players: []*game.Player{
					{ID: "winner", Cards: pair(deck.Ace)}, {ID: "loser", Cards: pair(deck.Two)}, {ID: "folder", Cards: pair(deck.King)},
				},
				LeftPlayers: []*game.Player{{ID: "leaver", Cards: pair(deck.Nine)}},
				Extra: &State{
					ReachedShowdown: tt.showdown,
					Seats:           map[string]*Seat{"winner": {}, "loser": {}, "folder": {Folded: true}, "leaver": {AllIn: true}},
					Table: []deck.Card{
						{Rank: deck.Ace, Suit: deck.Hearts}, {Rank: deck.Seven, Suit: deck.Spades}, {Rank: deck.Nine, Suit: deck.Hearts},
						{Rank: deck.King, Suit: deck.Spades}, {Rank: deck.Four, Suit: deck.Hearts},
					},
				},
			}
			for _, viewer := range []string{"winner", "loser", "folder", "leaver"} {
				named := map[string]string{}
				for _, s := range SeatsFor(state, viewer) {
					named[s.PlayerID] = s.Hand
				}
				assert.Equal(t, tt.want, named, "as seen by the %s", viewer)
			}
		})
	}
}
