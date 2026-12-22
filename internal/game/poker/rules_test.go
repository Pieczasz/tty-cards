package poker

import (
	"fmt"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/gametest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func createTestState() *game.State {
	rules := &Rules{}
	players := []*game.Player{
		{ID: "p1", Cards: []deck.Card{{Rank: deck.Two, Suit: deck.Spades}, {Rank: deck.King, Suit: deck.Hearts}}},
		{ID: "p2", Cards: []deck.Card{{Rank: deck.Three, Suit: deck.Diamonds}, {Rank: deck.Queen, Suit: deck.Clubs}}},
		{ID: "p3", Cards: []deck.Card{{Rank: deck.Four, Suit: deck.Clubs}, {Rank: deck.Jack, Suit: deck.Spades}}},
	}
	state := game.NewState(rules, players, deck.Standard())
	extra := &State{
		Pool:       0,
		CurrentBet: 0,
		MinRaise:   10,
		SmallBlind: 5,
		BigBlind:   10,
		Phase:      PhasePreFlop,
		Table:      make([]deck.Card, 0),
		Seats:      seatsWithChips(map[string]uint{"p1": 1000, "p2": 1000, "p3": 1000}),
	}
	extra.handStartChips = chipsInPlay(extra)
	state.Extra = extra
	state.CurrentTurn = 0
	state.Phase = game.Playing
	return state
}

func TestRules_Metadata(t *testing.T) {
	t.Parallel()
	assert.Equal(t, 2, MinPlayers)
	assert.Equal(t, 9, MaxPlayers)
}

func TestRules_ValidateAction(t *testing.T) {
	t.Parallel()

	t.Run("fold valid when facing a bet", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		gametest.Extra[*State](t, state).CurrentBet = 100
		assert.NoError(t, (&Rules{}).ValidateAction(state, ActionFold{}))
	})

	t.Run("fold invalid when nothing owed", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		gametest.Extra[*State](t, state).CurrentBet = 0
		err := (&Rules{}).ValidateAction(state, ActionFold{})
		assert.ErrorContains(t, err, "checking is free")
	})

	t.Run("check valid when nothing owed", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		gametest.Extra[*State](t, state).CurrentBet = 0
		assert.NoError(t, (&Rules{}).ValidateAction(state, ActionCheck{}))
	})

	t.Run("check invalid when facing a bet", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		gametest.Extra[*State](t, state).CurrentBet = 100
		err := (&Rules{}).ValidateAction(state, ActionCheck{})
		assert.ErrorContains(t, err, "cannot check")
	})

	t.Run("raise below current bet rejected", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		gametest.Extra[*State](t, state).CurrentBet = 100
		err := (&Rules{}).ValidateAction(state, ActionRaiseTo{Amount: 50})
		assert.ErrorContains(t, err, "above current bet")
	})

	t.Run("call valid when facing a bet", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		gametest.Extra[*State](t, state).CurrentBet = 100
		assert.NoError(t, (&Rules{}).ValidateAction(state, ActionCall{}))
	})

	t.Run("raise invalid if not enough chips", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		extra := gametest.Extra[*State](t, state)
		extra.CurrentBet = 100
		extra.Seats["p1"].Chips = 10
		err := (&Rules{}).ValidateAction(state, ActionRaiseTo{Amount: 200})
		assert.ErrorContains(t, err, "not enough chips")
	})

	t.Run("no betting once the hand is over", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		gametest.Extra[*State](t, state).Phase = PhaseShowdown
		assert.ErrorIs(t, (&Rules{}).ValidateAction(state, ActionFold{}), game.ErrHandOver)
	})

	t.Run("a folded seat has nothing left to decide", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		gametest.Extra[*State](t, state).Seats["p1"].Folded = true
		assert.ErrorContains(t, (&Rules{}).ValidateAction(state, ActionFold{}), "player cannot act")
	})

	t.Run("a move from another game, mid-hand or between hands", func(t *testing.T) {
		t.Parallel()
		for _, phase := range []Phase{PhasePreFlop, PhaseShowdown} {
			state := createTestState()
			gametest.Extra[*State](t, state).Phase = phase
			require.ErrorIs(t, (&Rules{}).ValidateAction(state, gametest.ForeignAction{}), game.ErrUnknownAction, phase)
			require.ErrorIs(t, (&Rules{}).ApplyAction(state, gametest.ForeignAction{}), game.ErrUnknownAction, phase)
		}
	})
}

func TestRules_OnGameStart_RefusesAnEmptyTable(t *testing.T) {
	t.Parallel()
	state := game.NewState(&Rules{}, nil, nil)
	require.ErrorContains(t, (&Rules{}).OnGameStart(state), "no players")
	assert.Nil(t, state.Extra)
}

func TestRules_OnGameStart_RefusesMoreThanMaxPlayers(t *testing.T) {
	t.Parallel()
	players := make([]*game.Player, MaxPlayers+1)
	for i := range players {
		players[i] = &game.Player{ID: fmt.Sprintf("p%d", i)}
	}
	state := game.NewState(&Rules{}, players, nil)

	require.ErrorContains(t, (&Rules{}).OnGameStart(state), "seats at most")
	assert.Nil(t, state.Extra)
}

func TestRules_ApplyAction(t *testing.T) {
	t.Parallel()

	t.Run("folding marks folded", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		require.NoError(t, (&Rules{}).ApplyAction(state, ActionFold{}))
		extra := gametest.Extra[*State](t, state)
		assert.True(t, extra.Seats["p1"].Folded)
	})

	t.Run("check updates acted flag", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		require.NoError(t, (&Rules{}).ApplyAction(state, ActionCheck{}))
		extra := gametest.Extra[*State](t, state)
		assert.True(t, extra.Seats["p1"].Acted)
	})

	t.Run("raise updates current bet and pool", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		require.NoError(t, (&Rules{}).ApplyAction(state, ActionRaiseTo{Amount: 50}))
		extra := gametest.Extra[*State](t, state)
		assert.Equal(t, uint(50), extra.CurrentBet)
		assert.Equal(t, uint(50), extra.Pool)
		assert.Equal(t, uint(950), extra.Seats["p1"].Chips)
		assert.Equal(t, uint(50), extra.Seats["p1"].Bet)
	})
}

func TestApplyBetIncrease_IncompleteRaiseRule(t *testing.T) {
	t.Parallel()

	t.Run("sub-minimum all-in does not reopen the round", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		extra := gametest.Extra[*State](t, state)
		extra.CurrentBet = 100
		extra.MinRaise = 100
		for _, id := range []string{"p2", "p3"} {
			extra.Seats[id].Acted = true
			extra.Seats[id].Bet = 100
		}
		extra.Seats["p1"].Bet = 0
		extra.Seats["p1"].Chips = 150
		state.CurrentTurn = 0

		(&Rules{}).ApplyAction(state, ActionAllIn{})

		assert.Equal(t, uint(150), extra.CurrentBet, "bet owed advances to the shove total")
		assert.Equal(t, uint(100), extra.MinRaise, "sub-min all-in must not grow MinRaise")
		assert.True(t, extra.Seats["p2"].Acted, "p2 must stay acted (round not reopened)")
		assert.True(t, extra.Seats["p3"].Acted, "p3 must stay acted (round not reopened)")
		assert.Equal(t, uint(50), extra.ToCall("p2"), "p2 still owes the uncalled extra")
		assert.Equal(t, uint(50), extra.ToCall("p3"), "p3 still owes the uncalled extra")
		assert.True(t, extra.Seats["p1"].AllIn, "shover is all-in")
	})

	t.Run("full raise reopens the round and grows MinRaise", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		extra := gametest.Extra[*State](t, state)
		extra.CurrentBet = 100
		extra.MinRaise = 100
		for _, id := range []string{"p2", "p3"} {
			extra.Seats[id].Acted = true
			extra.Seats[id].Bet = 100
		}
		extra.Seats["p1"].Bet = 0
		extra.Seats["p1"].Chips = 1000
		state.CurrentTurn = 0

		(&Rules{}).ApplyAction(state, ActionRaiseTo{Amount: 250})

		assert.Equal(t, uint(250), extra.CurrentBet)
		assert.Equal(t, uint(150), extra.MinRaise, "full raise grows MinRaise to the raise size")
		assert.False(t, extra.Seats["p2"].Acted, "full raise reopens p2")
		assert.False(t, extra.Seats["p3"].Acted, "full raise reopens p3")
		assert.True(t, extra.Seats["p1"].Acted, "raiser is marked acted")
	})
}

func TestRules_CheckWinCondition(t *testing.T) {
	t.Parallel()

	t.Run("continues until hand complete", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		assert.False(t, (&Rules{}).CheckWinCondition(state))
	})

	t.Run("complete after uncontested award", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		extra := gametest.Extra[*State](t, state)
		extra.Pool = 150
		extra.handStartChips = chipsInPlay(extra)
		extra.Seats["p2"].Folded = true
		extra.Seats["p3"].Folded = true
		require.NoError(t, resolveAfterChange(state, extra, state.CurrentTurn))
		assert.True(t, extra.HandComplete())
		assert.True(t, (&Rules{}).CheckWinCondition(state))
		assert.Equal(t, uint(1150), extra.Seats["p1"].Chips)
	})
}

func TestRules_Standings(t *testing.T) {
	t.Parallel()

	t.Run("the seats that folded the last hand are not ranked below an equal stack", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		extra := gametest.Extra[*State](t, state)
		extra.Seats["p1"].Folded = true
		extra.Seats["p3"].Folded = true

		assert.Equal(t, []int{1, 1, 1}, placesInOrder((&Rules{}).Standings(state)))
	})

	t.Run("equal stacks are a draw listed in id order, whoever held the best hand", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		extra := gametest.Extra[*State](t, state)
		extra.ReachedShowdown = true
		extra.Table = []deck.Card{
			{Rank: deck.Ten, Suit: deck.Spades},
			{Rank: deck.Jack, Suit: deck.Hearts},
			{Rank: deck.Queen, Suit: deck.Diamonds},
			{Rank: deck.Two, Suit: deck.Clubs},
			{Rank: deck.Three, Suit: deck.Spades},
		}
		state.Players[0].Cards = []deck.Card{
			{Rank: deck.Ace, Suit: deck.Clubs},
			{Rank: deck.Four, Suit: deck.Hearts},
		}
		state.Players[1].Cards = []deck.Card{
			{Rank: deck.King, Suit: deck.Clubs},
			{Rank: deck.King, Suit: deck.Hearts},
		}
		state.Players[2].Cards = []deck.Card{
			{Rank: deck.Ace, Suit: deck.Spades},
			{Rank: deck.King, Suit: deck.Diamonds},
		}

		standings := (&Rules{}).Standings(state)

		assert.Equal(t, "p1", standings[0].Player.ID)
		assert.Equal(t, "p2", standings[1].Player.ID)
		assert.Equal(t, "p3", standings[2].Player.ID)
		assert.Equal(t, []int{1, 1, 1}, placesInOrder(standings))
	})
}

func placesInOrder(standings []game.Standing) []int {
	places := make([]int, len(standings))
	for i, s := range standings {
		places[i] = s.Place
	}
	return places
}

func BenchmarkPlayFullMatch(b *testing.B) {
	for _, seats := range []int{2, 6, 9} {
		b.Run(fmt.Sprintf("seats=%d", seats), func(b *testing.B) {
			players := make([]*game.Player, 0, seats)
			for i := range seats {
				players = append(players, &game.Player{ID: fmt.Sprintf("p%d", i+1)})
			}

			b.ReportAllocs()
			for b.Loop() {
				engine := game.NewEngine(&Rules{}, players)
				if err := engine.Start(); err != nil {
					b.Fatal(err)
				}
				for range 200 * HandsPerMatch {
					if engine.IsFinished() {
						break
					}
					id := engine.CurrentPlayerID()
					if engine.SubmitAction(id, ActionCheck{}) == nil {
						continue
					}
					if engine.SubmitAction(id, ActionCall{}) == nil {
						continue
					}
					if engine.SubmitAction(id, ActionNextHand{}) == nil {
						continue
					}
					if engine.SubmitAction(id, ActionFold{}) != nil {
						break
					}
				}
				engine.Close()
			}
		})
	}
}

func TestAdjustSeatIndex(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		seat    int
		removed int
		nAfter  int
		want    int
	}{
		{name: "seat before the leaver is unaffected", seat: 0, removed: 2, nAfter: 3, want: 0},
		{name: "seat after the leaver shifts down", seat: 2, removed: 1, nAfter: 3, want: 1},
		{name: "the leaver's own marker steps back", seat: 2, removed: 2, nAfter: 3, want: 1},
		{name: "seat 0 leaving wraps its marker to the last seat", seat: 0, removed: 0, nAfter: 3, want: 2},
		{name: "a marker past the end is clamped inside", seat: 5, removed: 4, nAfter: 2, want: 1},
		{name: "a marker exactly at the new end is clamped inside", seat: 3, removed: 0, nAfter: 2, want: 1},
		{name: "heads-up: the leaver's marker lands on the survivor", seat: 1, removed: 1, nAfter: 1, want: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := adjustSeatIndex(tt.seat, tt.removed, tt.nAfter)
			assert.Equal(t, tt.want, got)
			if tt.nAfter > 0 {
				assert.GreaterOrEqual(t, got, 0, "a seat index is never negative")
				assert.Less(t, got, tt.nAfter, "a seat index always addresses a real seat")
			}
		})
	}
}

func TestRules_TimeoutAction(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		extra *State
		want  game.Action
	}{
		{
			name:  "nothing to call, so checking costs the player nothing",
			extra: &State{Seats: seatsWithChips(map[string]uint{"hero": DefaultStack, "villain": DefaultStack})},
			want:  ActionCheck{},
		},
		{
			name:  "facing a bet folds rather than paying with chips they did not commit",
			extra: &State{CurrentBet: DefaultBigBlind, Seats: seatsWithChips(map[string]uint{"hero": 0, "villain": DefaultStack})},

			want: ActionFold{},
		},
		{
			name:  "between hands an absent dealer still deals, or the table freezes",
			extra: &State{Phase: PhaseShowdown},
			want:  ActionNextHand{},
		},
		{
			name:  "a finished match has nothing left to play",
			extra: &State{Phase: PhaseShowdown, MatchComplete: true},
			want:  nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			state := &game.State{
				Players: []*game.Player{{ID: "hero"}, {ID: "villain"}},
				Extra:   tt.extra,
			}
			assert.Equal(t, tt.want, (&Rules{}).TimeoutAction(state))
		})
	}
}

func TestActionNames(t *testing.T) {
	t.Parallel()

	tests := []struct {
		action game.Action
		want   string
	}{
		{ActionFold{}, "poker.Fold"},
		{ActionCheck{}, "poker.Check"},
		{ActionCall{}, "poker.Call"},
		{ActionRaiseTo{Amount: 100}, "poker.RaiseTo"},
		{ActionAllIn{}, "poker.AllIn"},
		{ActionNextHand{}, "poker.NextHand"},
	}

	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.action.Name())
		})
	}
}

func TestRoundPhase_String(t *testing.T) {
	t.Parallel()

	tests := []struct {
		phase Phase
		want  string
	}{
		{PhasePreFlop, "PREFLOP"},
		{PhaseFlop, "FLOP"},
		{PhaseTurn, "TURN"},
		{PhaseRiver, "RIVER"},
		{PhaseShowdown, "SHOWDOWN"},
		{PhaseUnknown, "UNKNOWN"},
		{Phase(200), "UNKNOWN"},
	}

	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.phase.String())
		})
	}
}
