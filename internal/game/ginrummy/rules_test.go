package ginrummy

import (
	"cmp"
	"slices"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/gametest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"
)

func twoPlayers(hands ...[]deck.Card) []*game.Player {
	out := []*game.Player{{ID: "p1"}, {ID: "p2"}}
	for i, h := range hands {
		out[i].Cards = h
	}
	return out
}

func startedState(t *testing.T) (*game.State, *State) {
	t.Helper()
	rules := &Rules{}
	players := twoPlayers()
	state := game.NewState(rules, players, nil)
	require.NoError(t, rules.OnGameStart(state))
	extra := gametest.Extra[*State](t, state)
	return state, extra
}

func TestRules_OnGameStart_DealsTen(t *testing.T) {
	t.Parallel()
	state, extra := startedState(t)
	assert.Equal(t, 1, extra.HandNumber)
	assert.Equal(t, PhaseAwaitingDraw, extra.Phase)
	assert.Len(t, state.Players[0].Cards, 10)
	assert.Len(t, state.Players[1].Cards, 10)
	assert.Equal(t, 31, state.Deck.Size())
	_, ok := state.Discard.Peek()
	assert.True(t, ok)
}

func TestRules_ValidateAction_PhaseGates(t *testing.T) {
	t.Parallel()
	rules := &Rules{}

	t.Run("discard rejected before draw", func(t *testing.T) {
		t.Parallel()
		state, _ := startedState(t)
		card := state.Players[0].Cards[0]
		err := rules.ValidateAction(state, ActionDiscard{Card: card})
		require.ErrorContains(t, err, "must draw first")
	})

	t.Run("draw stock accepted", func(t *testing.T) {
		t.Parallel()
		state, _ := startedState(t)
		err := rules.ValidateAction(state, ActionDrawStock{})
		require.NoError(t, err)
	})

	t.Run("draw rejected after draw", func(t *testing.T) {
		t.Parallel()
		state, extra := startedState(t)
		rules.ApplyAction(state, ActionDrawStock{})
		err := rules.ValidateAction(state, ActionDrawStock{})
		require.ErrorContains(t, err, "must discard first")
		assert.Equal(t, PhaseAwaitingDiscard, extra.Phase)
	})
}

func TestRules_ValidateAction_KnockBoundary(t *testing.T) {
	t.Parallel()
	rules := &Rules{}

	t.Run("deadwood 10 legal", func(t *testing.T) {
		t.Parallel()
		hand11 := []deck.Card{
			c(deck.Ace, deck.Spades), c(deck.Ace, deck.Hearts), c(deck.Ace, deck.Diamonds),
			c(deck.Four, deck.Clubs), c(deck.Five, deck.Clubs), c(deck.Six, deck.Clubs),
			c(deck.Nine, deck.Hearts), c(deck.Ten, deck.Hearts), c(deck.Jack, deck.Hearts),
			c(deck.King, deck.Spades),
			c(deck.Two, deck.Diamonds),
		}
		state := game.NewState(rules, twoPlayers(hand11, nil), nil)
		state.Extra = &State{Phase: PhaseAwaitingDiscard, CumulativeScores: map[string]int{"p1": 0, "p2": 0}}
		state.CurrentTurn = 0
		err := rules.ValidateAction(state, ActionKnock{Discard: c(deck.Two, deck.Diamonds)})
		require.NoError(t, err)
	})

	t.Run("deadwood 11 illegal", func(t *testing.T) {
		t.Parallel()
		hand := []deck.Card{
			c(deck.Ace, deck.Spades), c(deck.Ace, deck.Hearts), c(deck.Ace, deck.Diamonds),
			c(deck.Four, deck.Clubs), c(deck.Five, deck.Clubs), c(deck.Six, deck.Clubs),
			c(deck.Nine, deck.Hearts), c(deck.Ten, deck.Hearts), c(deck.Jack, deck.Hearts),
			c(deck.King, deck.Spades),
			c(deck.Queen, deck.Diamonds),
		}
		st := game.NewState(rules, twoPlayers(hand, nil), nil)
		st.Extra = &State{Phase: PhaseAwaitingDiscard, CumulativeScores: map[string]int{"p1": 0, "p2": 0}}
		st.CurrentTurn = 0
		err := rules.ValidateAction(st, ActionKnock{Discard: c(deck.Ace, deck.Spades)})
		require.ErrorContains(t, err, "deadwood")
	})
}

func takeUpcard(t *testing.T, rules *Rules) (*game.State, *State, deck.Card) {
	t.Helper()
	state, extra := startedState(t)
	up, ok := state.Discard.Peek()
	require.True(t, ok)
	rules.ApplyAction(state, ActionDrawDiscard{})
	require.NotNil(t, extra.TakenUpcard, "drawing the discard must record the taken upcard")
	require.Equal(t, up, *extra.TakenUpcard)
	return state, extra, up
}

func TestRules_ValidateAction_CannotLayBackTakenUpcard(t *testing.T) {
	t.Parallel()
	rules := &Rules{}

	t.Run("discarding it straight back is refused", func(t *testing.T) {
		t.Parallel()
		state, _, up := takeUpcard(t, rules)
		err := rules.ValidateAction(state, ActionDiscard{Card: up})
		require.ErrorContains(t, err, "just took from the discard pile")
	})

	t.Run("knocking with it is refused", func(t *testing.T) {
		t.Parallel()
		state, _, up := takeUpcard(t, rules)
		err := rules.ValidateAction(state, ActionKnock{Discard: up})
		require.ErrorContains(t, err, "just took from the discard pile")
	})

	t.Run("every other card in hand is still legal", func(t *testing.T) {
		t.Parallel()
		state, _, up := takeUpcard(t, rules)
		for _, card := range state.Players[state.CurrentTurn].Cards {
			if card == up {
				continue
			}
			require.NoError(t, rules.ValidateAction(state, ActionDiscard{Card: card}))
		}
	})

	t.Run("a stock draw carries no restriction", func(t *testing.T) {
		t.Parallel()
		state, extra := startedState(t)
		rules.ApplyAction(state, ActionDrawStock{})
		assert.Nil(t, extra.TakenUpcard)
		for _, card := range state.Players[state.CurrentTurn].Cards {
			require.NoError(t, rules.ValidateAction(state, ActionDiscard{Card: card}))
		}
	})

	t.Run("the restriction ends with the turn", func(t *testing.T) {
		t.Parallel()
		state, extra, up := takeUpcard(t, rules)
		var other deck.Card
		for _, card := range state.Players[state.CurrentTurn].Cards {
			if card != up {
				other = card
				break
			}
		}
		rules.ApplyAction(state, ActionDiscard{Card: other})
		assert.Nil(t, extra.TakenUpcard, "the next player may take what was just laid down")
	})
}

func TestRules_Knock_Gin(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	knocker := []deck.Card{
		c(deck.Two, deck.Hearts), c(deck.Three, deck.Hearts), c(deck.Four, deck.Hearts), c(deck.Five, deck.Hearts),
		c(deck.Jack, deck.Spades), c(deck.Jack, deck.Hearts), c(deck.Jack, deck.Diamonds),
		c(deck.Ace, deck.Clubs), c(deck.Ace, deck.Spades), c(deck.Ace, deck.Hearts),
		c(deck.King, deck.Clubs),
	}
	opponent := []deck.Card{
		c(deck.King, deck.Spades), c(deck.Queen, deck.Hearts), c(deck.Nine, deck.Diamonds),
		c(deck.Eight, deck.Clubs), c(deck.Seven, deck.Spades), c(deck.Six, deck.Hearts),
		c(deck.Three, deck.Clubs), c(deck.Two, deck.Diamonds), c(deck.Four, deck.Spades),
		c(deck.Five, deck.Diamonds),
	}
	state := game.NewState(rules, twoPlayers(knocker, opponent), nil)
	extra := &State{
		Phase:            PhaseAwaitingDiscard,
		FirstActor:       0,
		CumulativeScores: map[string]int{"p1": 0, "p2": 0},
	}
	state.Extra = extra
	state.CurrentTurn = 0
	state.Deck = deck.New(nil)
	state.Discard = deck.New(nil)

	require.NoError(t, rules.ValidateAction(state, ActionKnock{Discard: c(deck.King, deck.Clubs)}))
	rules.ApplyAction(state, ActionKnock{Discard: c(deck.King, deck.Clubs)})

	require.NotNil(t, extra.LastHandResult)
	assert.Equal(t, OutcomeGin, extra.LastHandResult.Outcome)
	assert.Equal(t, "p1", extra.LastHandResult.Winner)
	assert.Equal(t, sumDeadwood(opponent)+ginBonus, extra.LastHandResult.ScoreDelta)
	assert.Equal(t, extra.LastHandResult.ScoreDelta, extra.CumulativeScores["p1"])

	layable := c(deck.Six, deck.Hearts)
	require.Contains(t, opponent, layable)
	_, layableOnto := findAttach(layable, extra.LastHandResult.KnockerMelds)
	require.True(t, layableOnto, "the fixture must give the opponent a card that would lay off")

	assert.Empty(t, extra.LastHandResult.LaidOffCards, "gin blocks layoffs")
	assert.Contains(t, extra.LastHandResult.DefenderDeadwood, layable,
		"a layable card still scores as deadwood against gin")
}

func TestRules_Knock_Undercut(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	knocker := []deck.Card{
		c(deck.Two, deck.Hearts), c(deck.Three, deck.Hearts), c(deck.Four, deck.Hearts),
		c(deck.Jack, deck.Spades), c(deck.Jack, deck.Hearts), c(deck.Jack, deck.Diamonds),
		c(deck.Ace, deck.Clubs), c(deck.Ace, deck.Spades), c(deck.Ace, deck.Hearts),
		c(deck.Five, deck.Diamonds),
		c(deck.King, deck.Clubs),
	}
	opponent := []deck.Card{
		c(deck.Six, deck.Spades), c(deck.Seven, deck.Spades), c(deck.Eight, deck.Spades), c(deck.Nine, deck.Spades),
		c(deck.King, deck.Hearts), c(deck.King, deck.Diamonds), c(deck.King, deck.Spades),
		c(deck.Queen, deck.Clubs), c(deck.Queen, deck.Hearts), c(deck.Queen, deck.Diamonds),
	}
	state := game.NewState(rules, twoPlayers(knocker, opponent), nil)
	extra := &State{
		Phase:            PhaseAwaitingDiscard,
		FirstActor:       0,
		CumulativeScores: map[string]int{"p1": 0, "p2": 0},
	}
	state.Extra = extra
	state.CurrentTurn = 0
	state.Deck = deck.New(nil)
	state.Discard = deck.New(nil)

	rules.ApplyAction(state, ActionKnock{Discard: c(deck.King, deck.Clubs)})
	require.NotNil(t, extra.LastHandResult)
	assert.Equal(t, OutcomeUndercut, extra.LastHandResult.Outcome)
	assert.Equal(t, "p2", extra.LastHandResult.Winner)
	assert.Equal(t, 5+undercutBonus, extra.LastHandResult.ScoreDelta)
	assert.Equal(t, 5+undercutBonus, extra.CumulativeScores["p2"])
}

func TestRules_Knock_UndercutOnATie(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	knocker := []deck.Card{
		c(deck.Two, deck.Hearts), c(deck.Three, deck.Hearts), c(deck.Four, deck.Hearts),
		c(deck.Jack, deck.Spades), c(deck.Jack, deck.Hearts), c(deck.Jack, deck.Diamonds),
		c(deck.Ace, deck.Clubs), c(deck.Ace, deck.Spades), c(deck.Ace, deck.Hearts),
		c(deck.Five, deck.Diamonds),
		c(deck.King, deck.Clubs),
	}
	opponent := []deck.Card{
		c(deck.Six, deck.Spades), c(deck.Seven, deck.Spades), c(deck.Eight, deck.Spades),
		c(deck.King, deck.Hearts), c(deck.King, deck.Diamonds), c(deck.King, deck.Spades),
		c(deck.Queen, deck.Clubs), c(deck.Queen, deck.Hearts), c(deck.Queen, deck.Diamonds),
		c(deck.Five, deck.Clubs),
	}
	state := game.NewState(rules, twoPlayers(knocker, opponent), nil)
	extra := &State{
		Phase:            PhaseAwaitingDiscard,
		FirstActor:       0,
		CumulativeScores: map[string]int{"p1": 0, "p2": 0},
	}
	state.Extra = extra
	state.CurrentTurn = 0
	state.Deck = deck.New(nil)
	state.Discard = deck.New(nil)

	rules.ApplyAction(state, ActionKnock{Discard: c(deck.King, deck.Clubs)})

	result := extra.LastHandResult
	require.NotNil(t, result)
	require.Equal(t, 5, result.KnockerDeadwoodPoints)
	require.Equal(t, 5, result.DefenderDeadwoodPoints, "the tie is the point of this test")
	assert.Equal(t, OutcomeUndercut, result.Outcome, "equal deadwood undercuts the knocker")
	assert.Equal(t, "p2", result.Winner)
	assert.Equal(t, undercutBonus, result.ScoreDelta, "a tie scores the bonus alone")
	assert.Equal(t, undercutBonus, extra.CumulativeScores["p2"])
	assert.Zero(t, extra.CumulativeScores["p1"])
}

func TestRules_DrawStock_WallBoundary(t *testing.T) {
	t.Parallel()
	rules := &Rules{}

	tests := []struct {
		name    string
		stock   int
		wantErr bool
	}{
		{name: "one above the wall is drawable", stock: wallStockSize + 1},
		{name: "exactly at the wall is not", stock: wallStockSize, wantErr: true},
		{name: "below the wall is not", stock: wallStockSize - 1, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			state, _ := startedState(t)
			state.Deck = deck.New(deck.Standard()[:tt.stock])

			err := rules.ValidateAction(state, ActionDrawStock{})
			if tt.wantErr {
				require.ErrorContains(t, err, "stock is at the wall")
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestRules_TimeoutAction_AtTheWall(t *testing.T) {
	t.Parallel()
	rules := &Rules{}

	t.Run("draws the discard while there is one", func(t *testing.T) {
		t.Parallel()
		state, _ := startedState(t)
		state.Deck = deck.New(deck.Standard()[:wallStockSize])

		action := rules.TimeoutAction(state)
		assert.Equal(t, ActionDrawDiscard{}, action)
		require.NoError(t, rules.ValidateAction(state, action), "the safe move must be legal")
	})

	t.Run("an empty pile at the wall has no legal move", func(t *testing.T) {
		t.Parallel()
		state, _ := startedState(t)
		state.Deck = deck.New(deck.Standard()[:wallStockSize])
		state.Discard = deck.New(nil)

		assert.Nil(t, rules.TimeoutAction(state), "every draw here is one ValidateAction refuses")
	})
}

func TestRules_Wall_AfterDiscard(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	state, extra := startedState(t)
	state.CurrentTurn = 0
	extra.Phase = PhaseAwaitingDiscard
	state.Deck = deck.New([]deck.Card{
		c(deck.Two, deck.Clubs), c(deck.Three, deck.Clubs),
	})
	card := state.Players[0].Cards[0]
	state.Players[0].Cards = append(state.Players[0].Cards, c(deck.Ace, deck.Diamonds))
	require.NoError(t, rules.ApplyAction(state, ActionDiscard{Card: card}))
	assert.True(t, extra.HandComplete())
	require.NotNil(t, extra.LastHandResult)
	assert.Equal(t, OutcomeWall, extra.LastHandResult.Outcome)
	assert.Equal(t, "stock exhausted", extra.LastHandResult.WallCause)
	assert.Equal(t, 0, extra.CumulativeScores["p1"])
	assert.Equal(t, 0, extra.CumulativeScores["p2"])
}

func TestRules_Wall_StockThreeDoesNotTrigger(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	state, extra := startedState(t)
	extra.Phase = PhaseAwaitingDiscard
	state.Deck = deck.New([]deck.Card{
		c(deck.Two, deck.Clubs), c(deck.Three, deck.Clubs), c(deck.Four, deck.Clubs),
	})
	card := state.Players[0].Cards[0]
	state.Players[0].Cards = append(state.Players[0].Cards, c(deck.Ace, deck.Diamonds))
	require.NoError(t, rules.ApplyAction(state, ActionDiscard{Card: card}))
	assert.False(t, extra.HandComplete())
	assert.Equal(t, PhaseAwaitingDraw, extra.Phase)
}

func TestRules_Standings_Descending(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	state, extra := startedState(t)
	extra.CumulativeScores["p1"] = 40
	extra.CumulativeScores["p2"] = 90
	standings := rules.Standings(state)
	require.Len(t, standings, 2)
	assert.Equal(t, "p2", standings[0].Player.ID)
	assert.Equal(t, "p1", standings[1].Player.ID)
}

func TestRules_CheckWinCondition(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	state, extra := startedState(t)
	assert.False(t, rules.CheckWinCondition(state))
	extra.MatchComplete = true
	assert.True(t, rules.CheckWinCondition(state))
}

func TestRules_TimeoutAction_KnocksOnGin(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	state, extra := startedState(t)
	state.Players[state.CurrentTurn].Cards = []deck.Card{
		c(deck.Two, deck.Hearts), c(deck.Three, deck.Hearts), c(deck.Four, deck.Hearts),
		c(deck.Five, deck.Hearts), c(deck.Six, deck.Hearts),
		c(deck.Jack, deck.Spades), c(deck.Jack, deck.Hearts), c(deck.Jack, deck.Diamonds),
		c(deck.Ace, deck.Clubs), c(deck.Ace, deck.Spades), c(deck.Ace, deck.Hearts),
	}
	extra.Phase = PhaseAwaitingDiscard

	action := rules.TimeoutAction(state)

	knock, ok := action.(ActionKnock)
	require.True(t, ok, "a gin hand knocks, got %T", action)
	require.NoError(t, rules.ValidateAction(state, knock))
	require.NoError(t, rules.ApplyAction(state, knock))
	require.NotNil(t, extra.LastHandResult)
	assert.Equal(t, OutcomeGin, extra.LastHandResult.Outcome)
}

func TestRules_TimeoutAction_DrawStock(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	state, _ := startedState(t)
	assert.Equal(t, ActionDrawStock{}, rules.TimeoutAction(state))
}

func TestRules_TimeoutAction_NextHand(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	state, extra := startedState(t)
	extra.Phase = PhaseHandOver
	assert.Equal(t, ActionNextHand{}, rules.TimeoutAction(state))
}

func TestRules_TimeoutAction_MatchOver(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	state, extra := startedState(t)
	extra.Phase = PhaseHandOver
	extra.MatchComplete = true
	assert.Nil(t, rules.TimeoutAction(state))
}

func TestRules_TimeoutAction_NeverLaysBackTakenUpcard(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	state, extra, up := takeUpcard(t, rules)

	action := rules.TimeoutAction(state)
	require.NotNil(t, action)
	discard, ok := action.(ActionDiscard)
	require.True(t, ok, "awaiting a discard, got %T", action)
	assert.NotEqual(t, up, discard.Card)
	assert.NotNil(t, extra.TakenUpcard)
	require.NoError(t, rules.ValidateAction(state, action), "the safe move must be legal")
}

func TestAutoDiscard(t *testing.T) {
	t.Parallel()
	king, twoD := c(deck.King, deck.Clubs), c(deck.Two, deck.Diamonds)
	hand := []deck.Card{
		c(deck.Two, deck.Hearts), c(deck.Three, deck.Hearts), c(deck.Four, deck.Hearts),
		c(deck.Jack, deck.Spades), c(deck.Jack, deck.Hearts), c(deck.Jack, deck.Diamonds),
		c(deck.Ace, deck.Clubs), c(deck.Ace, deck.Spades), c(deck.Ace, deck.Hearts),
		king, twoD,
	}
	gin := []deck.Card{
		c(deck.Two, deck.Hearts), c(deck.Three, deck.Hearts), c(deck.Four, deck.Hearts),
		c(deck.Five, deck.Hearts), c(deck.Six, deck.Hearts),
		c(deck.Jack, deck.Spades), c(deck.Jack, deck.Hearts), c(deck.Jack, deck.Diamonds),
		c(deck.Ace, deck.Clubs), c(deck.Ace, deck.Spades), c(deck.Ace, deck.Hearts),
	}

	tests := []struct {
		name      string
		hand      []deck.Card
		forbidden *deck.Card
		want      deck.Card
	}{
		{name: "sheds the priciest deadwood", hand: hand, want: king},
		{name: "skips the forbidden card", hand: hand, forbidden: &king, want: twoD},
		{name: "cheap deadwood still loses to expensive", hand: hand, forbidden: &twoD, want: king},
		{name: "gin breaks a meld rather than stalling", hand: gin, want: gin[0]},
		{name: "gin skips the forbidden card too", hand: gin, forbidden: &gin[0], want: gin[1]},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, ok := autoDiscard(slices.Clone(tt.hand), tt.forbidden)
			require.True(t, ok)
			assert.Equal(t, tt.want, got)
		})
	}

	t.Run("a single forbidden card leaves nothing to play", func(t *testing.T) {
		t.Parallel()
		_, ok := autoDiscard([]deck.Card{king}, &king)
		assert.False(t, ok)
	})
}

func TestRules_DrawKeepsTurn(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	state, _ := startedState(t)
	state.CurrentTurn = 0
	require.NoError(t, rules.ApplyAction(state, ActionDrawStock{}))
	require.NotNil(t, state.OverrideNextTurn)
	assert.Equal(t, 0, *state.OverrideNextTurn)
	assert.Len(t, state.Players[0].Cards, 11)
}

func TestRules_ApplyAction_DrawFromASpentPileIsAnError(t *testing.T) {
	t.Parallel()
	rules := &Rules{}

	for _, draw := range []game.Action{ActionDrawStock{}, ActionDrawDiscard{}} {
		t.Run(draw.Name(), func(t *testing.T) {
			t.Parallel()
			state, extra := startedState(t)
			state.Deck = deck.New(nil)
			state.Discard = deck.New(nil)

			require.Error(t, rules.ApplyAction(state, draw))
			assert.Equal(t, PhaseAwaitingDraw, extra.Phase, "no card arrived, so the turn cannot move on")
			assert.Len(t, state.Players[state.CurrentTurn].Cards, dealCount)
		})
	}
}

func TestMatch_RepeatedWallsEndTheMatch(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	state, extra := startedState(t)

	for range maxHands + 5 {
		extra.Phase = PhaseAwaitingDiscard
		state.Deck = deck.New(deck.Standard()[:wallStockSize])
		card := state.Players[state.CurrentTurn].Cards[0]
		require.NoError(t, rules.ApplyAction(state, ActionDiscard{Card: card}))
		require.True(t, extra.HandComplete())
		require.Equal(t, OutcomeWall, extra.LastHandResult.Outcome)

		if extra.MatchComplete {
			assert.Equal(t, maxHands, extra.HandNumber, "the match ends at the cap")
			assert.True(t, rules.CheckWinCondition(state))
			assert.Zero(t, extra.CumulativeScores["p1"], "walls score nothing")
			assert.Zero(t, extra.CumulativeScores["p2"])
			require.ErrorContains(t, rules.ValidateAction(state, ActionNextHand{}), "match is over")
			return
		}

		require.NoError(t, rules.ValidateAction(state, ActionNextHand{}))
		require.NoError(t, rules.ApplyAction(state, ActionNextHand{}))
	}
	t.Fatalf("the match never ended after %d walled hands", maxHands+5)
}

func TestRules_Standings_TiedSeatsShareAPlace(t *testing.T) {
	t.Parallel()
	engine := game.NewEngine(&Rules{}, []*game.Player{{ID: "p1"}, {ID: "p2"}})
	require.NoError(t, engine.Start())
	t.Cleanup(engine.Close)

	engine.WithState(func(s *game.State) {
		extra := gametest.Extra[*State](t, s)
		extra.CumulativeScores["p1"] = 40
		extra.CumulativeScores["p2"] = 40
	})

	standings := engine.Standings()
	require.Len(t, standings, 2)
	assert.Equal(t, []int{1, 1}, gametest.Places(standings), "equal totals are one place, not two")
}

func TestRules_Knock_DefenderMeldsForTheBestLayoff(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	knocker := []deck.Card{
		c(deck.Six, deck.Spades), c(deck.Seven, deck.Spades), c(deck.Eight, deck.Spades),
		c(deck.Jack, deck.Spades), c(deck.Jack, deck.Hearts), c(deck.Jack, deck.Diamonds),
		c(deck.Ace, deck.Clubs), c(deck.Ace, deck.Spades), c(deck.Ace, deck.Hearts),
		c(deck.Four, deck.Diamonds),
		c(deck.King, deck.Clubs),
	}
	opponent := []deck.Card{
		c(deck.Three, deck.Spades), c(deck.Four, deck.Spades), c(deck.Five, deck.Spades),
		c(deck.Three, deck.Hearts), c(deck.Three, deck.Diamonds),
		c(deck.Eight, deck.Clubs), c(deck.Nine, deck.Clubs), c(deck.Ten, deck.Clubs),
		c(deck.Jack, deck.Clubs), c(deck.Queen, deck.Clubs),
	}
	state := game.NewState(rules, twoPlayers(knocker, opponent), nil)
	extra := &State{
		Phase:            PhaseAwaitingDiscard,
		FirstActor:       0,
		CumulativeScores: map[string]int{"p1": 0, "p2": 0},
	}
	state.Extra = extra
	state.CurrentTurn = 0
	state.Deck = deck.New(nil)
	state.Discard = deck.New(nil)

	require.NoError(t, rules.ValidateAction(state, ActionKnock{Discard: c(deck.King, deck.Clubs)}))
	rules.ApplyAction(state, ActionKnock{Discard: c(deck.King, deck.Clubs)})

	res := extra.LastHandResult
	require.NotNil(t, res)
	assert.Equal(t, 4, res.KnockerDeadwoodPoints, "4♦ is the knock's only deadwood")
	assert.Zero(t, res.DefenderDeadwoodPoints, "both loose spades lay off")
	assert.ElementsMatch(t,
		[]deck.Card{c(deck.Four, deck.Spades), c(deck.Five, deck.Spades)}, res.LaidOffCards)
	assert.Equal(t, OutcomeUndercut, res.Outcome, "0 <= 4 is an undercut")
	assert.Equal(t, "p2", res.Winner)
	assert.Equal(t, 4+undercutBonus, res.ScoreDelta)
}

func TestRules_TableSize(t *testing.T) {
	t.Parallel()
	assert.Equal(t, 2, MinPlayers, "gin rummy is strictly heads-up")
	assert.Equal(t, 2, MaxPlayers)
	assert.Equal(t, "ginrummy.DrawStock", ActionDrawStock{}.Name())
	assert.Equal(t, "ginrummy.DrawDiscard", ActionDrawDiscard{}.Name())
	assert.Equal(t, "ginrummy.Discard", ActionDiscard{}.Name())
	assert.Equal(t, "ginrummy.Knock", ActionKnock{}.Name())
	assert.Equal(t, "ginrummy.NextHand", ActionNextHand{}.Name())
}

func TestRules_TurnDuration(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		handComplete bool
		want         time.Duration
	}{
		{name: "the hand-over prompt gets a minute", handComplete: true, want: time.Minute},
		{name: "a live hand keeps the engine default"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			state, extra := startedState(t)
			if tt.handComplete {
				extra.Phase = PhaseHandOver
			}
			assert.Equal(t, tt.want, (&Rules{}).TurnDuration(state))
		})
	}
}

func TestRules_Knock_PlainWinScoresTheDifference(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	knocker := []deck.Card{
		c(deck.Two, deck.Hearts), c(deck.Three, deck.Hearts), c(deck.Four, deck.Hearts),
		c(deck.Jack, deck.Spades), c(deck.Jack, deck.Hearts), c(deck.Jack, deck.Diamonds),
		c(deck.Ace, deck.Clubs), c(deck.Ace, deck.Spades), c(deck.Ace, deck.Hearts),
		c(deck.Five, deck.Diamonds),
		c(deck.King, deck.Clubs),
	}
	opponent := []deck.Card{
		c(deck.Nine, deck.Diamonds), c(deck.Eight, deck.Clubs), c(deck.Seven, deck.Spades),
		c(deck.Six, deck.Diamonds), c(deck.Four, deck.Clubs), c(deck.Three, deck.Spades),
		c(deck.Two, deck.Clubs), c(deck.Ten, deck.Hearts), c(deck.Queen, deck.Diamonds),
		c(deck.King, deck.Spades),
	}
	state := game.NewState(rules, twoPlayers(knocker, opponent), nil)
	extra := &State{
		Phase:            PhaseAwaitingDiscard,
		FirstActor:       0,
		CumulativeScores: map[string]int{"p1": 0, "p2": 0},
	}
	state.Extra = extra
	state.CurrentTurn = 0
	state.Deck = deck.New(nil)
	state.Discard = deck.New(nil)

	knock := ActionKnock{Discard: c(deck.King, deck.Clubs)}
	require.NoError(t, rules.ValidateAction(state, knock))
	require.NoError(t, rules.ApplyAction(state, knock))

	result := extra.LastHandResult
	require.NotNil(t, result)
	assert.NotEqual(t, OutcomeGin, result.Outcome, "five points of deadwood is not gin")
	assert.NotEqual(t, OutcomeUndercut, result.Outcome, "69 beats 5, so the defender did not undercut")
	assert.Empty(t, result.LaidOffCards, "nothing in the defender's hand attaches")
	assert.Equal(t, 5, result.KnockerDeadwoodPoints)
	assert.Equal(t, 69, result.DefenderDeadwoodPoints)
	assert.Equal(t, "p1", result.Winner)
	assert.Equal(t, 64, result.ScoreDelta, "the difference, with no bonus either way")
	assert.Equal(t, 64, extra.CumulativeScores["p1"])
	assert.Zero(t, extra.CumulativeScores["p2"], "the loser of a plain knock scores nothing")
}

func TestRules_IsNotAPlayerLeaveHandler(t *testing.T) {
	t.Parallel()
	var rules game.Rules = &Rules{}
	_, ok := rules.(game.PlayerLeaveHandler)
	assert.False(t, ok, "gin is heads-up: a leave ends the match, it does not rewrite a hand")
}

func TestRules_ValidateAction_ForeignMoveIsUnknownBetweenHands(t *testing.T) {
	t.Parallel()
	state, extra := startedState(t)
	extra.Phase = PhaseHandOver
	require.ErrorIs(t, (&Rules{}).ValidateAction(state, gametest.ForeignAction{}), game.ErrUnknownAction)
}

func TestKnock_ScoresThePlainKnockInAnyCardOrder(t *testing.T) {
	t.Parallel()
	discard := c(deck.King, deck.Diamonds)
	knocker := []deck.Card{
		c(deck.Three, deck.Spades), c(deck.Three, deck.Hearts), c(deck.Three, deck.Diamonds), c(deck.Three, deck.Clubs),
		c(deck.Four, deck.Clubs), c(deck.Five, deck.Clubs), c(deck.Six, deck.Clubs),
		c(deck.Ace, deck.Spades), c(deck.Ace, deck.Diamonds), c(deck.Two, deck.Hearts),
		discard,
	}
	defender := []deck.Card{
		c(deck.Nine, deck.Spades), c(deck.Nine, deck.Hearts), c(deck.Nine, deck.Diamonds),
		c(deck.Jack, deck.Spades), c(deck.Queen, deck.Spades), c(deck.King, deck.Spades),
		c(deck.Two, deck.Clubs), c(deck.Ace, deck.Clubs), c(deck.Ace, deck.Hearts), c(deck.Two, deck.Diamonds),
	}
	reversed := slices.Clone(knocker)
	slices.Reverse(reversed)

	for name, held := range map[string][]deck.Card{"as listed": knocker, "reversed": reversed} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			result := settleKnock(
				&game.Player{ID: "p1", Cards: deck.RemoveOne(held, discard)}, &game.Player{ID: "p2", Cards: defender})

			assert.Equal(t, OutcomeKnock, result.Outcome)
			assert.Equal(t, "p1", result.Winner)
			assert.Equal(t, 2, result.ScoreDelta)
			assert.Empty(t, result.LaidOffCards)
		})
	}
}

func TestKnock_ShufflingTheKnockersHandNeverChangesTheScore(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(rt *rapid.T) {
		lowest := deck.Rank(rapid.IntRange(int(deck.Ace), int(deck.Six)).Draw(rt, "lowest rank"))
		dense := slices.DeleteFunc(deck.Standard(), func(card deck.Card) bool {
			return card.Rank < lowest || card.Rank > lowest+7
		})
		dealt := rapid.Permutation(dense).Draw(rt, "dealt")
		knocker, defender := dealt[:dealCount], dealt[dealCount:2*dealCount]
		shuffled := rapid.Permutation(knocker).Draw(rt, "shuffled")

		want := settleKnock(&game.Player{ID: "p1", Cards: knocker}, &game.Player{ID: "p2", Cards: defender})
		got := settleKnock(&game.Player{ID: "p1", Cards: shuffled}, &game.Player{ID: "p2", Cards: defender})

		require.Equal(rt, want.Outcome, got.Outcome)
		require.Equal(rt, want.Winner, got.Winner)
		require.Equal(rt, want.ScoreDelta, got.ScoreDelta)
		require.Equal(rt, want.KnockerDeadwoodPoints, got.KnockerDeadwoodPoints)
		require.Equal(rt, want.DefenderDeadwoodPoints, got.DefenderDeadwoodPoints)
	})
}

func TestKnock_TheResultCarriesEveryKnockerCardAsMeldOrDeadwood(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(rt *rapid.T) {
		dealt := rapid.Permutation(deck.Standard()).Draw(rt, "dealt")
		knocker, defender := dealt[:dealCount], dealt[dealCount:2*dealCount]

		result := settleKnock(&game.Player{ID: "p1", Cards: knocker}, &game.Player{ID: "p2", Cards: defender})

		shown := slices.Concat(slices.Concat(result.KnockerMelds...), result.KnockerDeadwood)
		require.ElementsMatch(rt, knocker, shown, "a knocker card is neither melded nor deadwood")
		require.Equal(rt, result.KnockerDeadwoodPoints, sumDeadwood(result.KnockerDeadwood))
	})
}

func TestKnock_AnUndercutStillNamesTheKnocker(t *testing.T) {
	t.Parallel()
	knocker := []deck.Card{
		c(deck.Two, deck.Hearts), c(deck.Three, deck.Hearts), c(deck.Four, deck.Hearts),
		c(deck.Jack, deck.Spades), c(deck.Jack, deck.Hearts), c(deck.Jack, deck.Diamonds),
		c(deck.Ace, deck.Clubs), c(deck.Ace, deck.Spades), c(deck.Ace, deck.Hearts),
		c(deck.Five, deck.Diamonds),
	}
	defender := []deck.Card{
		c(deck.Six, deck.Spades), c(deck.Seven, deck.Spades), c(deck.Eight, deck.Spades), c(deck.Nine, deck.Spades),
		c(deck.King, deck.Hearts), c(deck.King, deck.Diamonds), c(deck.King, deck.Spades),
		c(deck.Queen, deck.Clubs), c(deck.Queen, deck.Hearts), c(deck.Queen, deck.Diamonds),
	}

	result := settleKnock(&game.Player{ID: "p1", Cards: knocker}, &game.Player{ID: "p2", Cards: defender})

	require.Equal(t, OutcomeUndercut, result.Outcome)
	assert.Equal(t, "p2", result.Winner)
	assert.Equal(t, "p1", result.Knocker)
	assert.Equal(t, "p2", result.Defender)
}

func sortedBySuitThenRank(hand []deck.Card) bool {
	return slices.IsSortedFunc(hand, func(a, b deck.Card) int {
		return cmp.Or(cmp.Compare(a.Suit, b.Suit), cmp.Compare(a.Rank, b.Rank))
	})
}

func TestHands_AreDealtSortedBySuitThenRank(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	state, _ := startedState(t)

	for hand := range 5 {
		for _, p := range state.Players {
			require.True(t, sortedBySuitThenRank(p.Cards), "hand %d of %s: %v", hand+1, p.ID, p.Cards)
		}
		gametest.Extra[*State](t, state).Phase = PhaseHandOver
		require.NoError(t, rules.ApplyAction(state, ActionNextHand{}))
	}
}

func TestHands_TheDrawnCardWaitsAtTheRightUntilTheDiscardSortsIt(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	state, _ := startedState(t)
	hero := state.Players[state.CurrentTurn]
	lowSpade, highClub := c(deck.Ace, deck.Spades), c(deck.King, deck.Clubs)
	hero.Cards = deck.RemoveEach(hero.Cards, []deck.Card{lowSpade, highClub})
	state.Deck = deck.New(append(state.Deck.Cards(), highClub, lowSpade))

	require.NoError(t, rules.ApplyAction(state, ActionDrawStock{}))
	require.Equal(t, lowSpade, hero.Cards[len(hero.Cards)-1])

	require.NoError(t, rules.ApplyAction(state, ActionDiscard{Card: hero.Cards[1]}))
	assert.Equal(t, lowSpade, hero.Cards[0])
	assert.True(t, sortedBySuitThenRank(hero.Cards), "%v", hero.Cards)
}

func TestState_EndedOnHandLimit(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		state State
		want  bool
	}{
		"a match still being played": {state: State{CumulativeScores: map[string]int{"p1": 40}}, want: false},
		"a match won on the target": {
			state: State{MatchComplete: true, CumulativeScores: map[string]int{"p1": targetScore, "p2": 12}}, want: false,
		},
		"a match stopped by the hand cap": {
			state: State{MatchComplete: true, CumulativeScores: map[string]int{"p1": targetScore - 1, "p2": 0}}, want: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, tc.state.EndedOnHandLimit())
		})
	}
}
