package gameviewtest_test

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/gametest"
	"github.com/Pieczasz/tty-cards/internal/game/ginrummy"
	"github.com/Pieczasz/tty-cards/internal/game/hearts"
	"github.com/Pieczasz/tty-cards/internal/game/uno"
	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview/finale"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview/gameviewtest"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	aDoublePress   = 120 * time.Millisecond
	timeToReadABit = 300 * time.Millisecond
	theGuardIsOver = finale.CarryOverGuard
)

func press(m *gameviewtest.Seat, key string) tea.Cmd {
	_, cmd := m.Update(tuitest.Key(key))
	return cmd
}

func aliceHoldsTheLastHeartsCard(t *testing.T) (tb table, m *gameviewtest.Seat, key string) {
	t.Helper()
	tb = startTable(t, gameEntry(t, "hearts"))
	ranks := []deck.Rank{deck.Ace, deck.Two, deck.Three, deck.Four}
	tb.engine.WithState(func(state *game.State) {
		extra := gametest.Extra[*hearts.State](t, state)
		extra.Phase, extra.PendingPasses, extra.TricksPlayed = hearts.PhaseTrickPlay, nil, 12
		extra.DealerIndex = len(state.Players) - 1
		state.CurrentTurn = 1
		for i, p := range state.Players {
			p.Cards = cardsOf(ranks[i], deck.Clubs)
		}
	})
	for i, p := range tb.engine.Snapshot().Players[1:] {
		card := deck.Card{Rank: ranks[i+1], Suit: deck.Clubs}
		require.NoError(t, tb.engine.SubmitAction(p.ID, hearts.ActionPlayCard{Card: card}))
	}
	return tb, tb.open(t), "enter"
}

func aliceDiscardsAtTheGinWall(t *testing.T) (tb table, m *gameviewtest.Seat, key string) {
	t.Helper()
	tb = startTable(t, gameEntry(t, "gin_rummy"))
	tb.engine.WithState(func(state *game.State) {
		extra := gametest.Extra[*ginrummy.State](t, state)
		extra.Phase, extra.FirstActor, state.CurrentTurn = ginrummy.PhaseAwaitingDiscard, 1, 0
		drawn, _ := state.Deck.Draw()
		state.Players[0].Cards = append(state.Players[0].Cards, drawn)
		state.Deck = deck.New(cardsOf(deck.Two, deck.Clubs, deck.Spades))
	})
	return tb, tb.open(t), "enter"
}

func theNextPokerDealerFoldsToARaise(t *testing.T) (tb table, m *gameviewtest.Seat, key string) {
	t.Helper()
	tb, m = facingARaise(t)
	return tb, m, "f"
}

func TestCarryOver_ASecondEnterDoesNotDealPastAScoreboardNobodyRead(t *testing.T) {
	t.Parallel()
	for name, lastMoveOfTheHand := range map[string]func(*testing.T) (table, *gameviewtest.Seat, string){
		"hearts": aliceHoldsTheLastHeartsCard,
		"gin":    aliceDiscardsAtTheGinWall,
		"poker":  theNextPokerDealerFoldsToARaise,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				tb, m, key := lastMoveOfTheHand(t)
				armed, ok := m.Init()().(tea.BatchMsg)
				require.True(t, ok)
				clockTick := armed[len(armed)-1]()

				m.Watch(func() { press(m, key) })
				require.True(t, tb.handOver(t), "the hand ends on the first press")

				time.Sleep(aDoublePress)
				press(m, "enter")
				assert.True(t, tb.handOver(t), "the second press dealt the next hand")

				time.Sleep(timeToReadABit - aDoublePress)
				_, _ = m.Update(clockTick)
				time.Sleep(theGuardIsOver - timeToReadABit)
				press(m, "enter")
				assert.False(t, tb.handOver(t), "a later press deals, and the turn clock does not start the wait again")
			})
		})
	}
}

func (tb table) handOver(t *testing.T) (over bool) {
	t.Helper()
	tb.engine.WithState(func(state *game.State) {
		over = gametest.Extra[interface{ HandComplete() bool }](t, state).HandComplete()
	})
	return over
}

func TestCarryOver_AKeyMeantForACardDoesNotLeaveATableThatJustEnded(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"enter", "esc"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				tb := startTable(t, gameEntry(t, "hearts"))
				m := tb.open(t)
				m.Watch(func() { tb.engine.RemovePlayer(testutil.SeatID(2)) })
				require.Contains(t, m.Screen(), "MATCH ENDED EARLY")

				time.Sleep(aDoublePress)
				require.Nil(t, press(m, key), "the result was on screen for a moment only")

				time.Sleep(theGuardIsOver - aDoublePress)
				leave := press(m, key)
				require.NotNil(t, leave)
				assert.IsType(t, router.ChangeViewMsg{}, leave())
			})
		})
	}
}

func TestCarryOver_ASecondEnterOnTheFinaleDoesNotSkipTheResult(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		tb := startTable(t, gameEntry(t, "poker"))
		m := tb.open(t)
		m.Watch(func() { everyoneElseLeaves(t, tb) })
		m.Continue(t)

		time.Sleep(aDoublePress)
		assert.Nil(t, press(m, "enter"))
		assert.Contains(t, m.Screen(), "back to lobby")
	})
}

func aliceHoldsAWild(t *testing.T) (table, *gameviewtest.Seat) {
	t.Helper()
	tb := startTable(t, gameEntry(t, "uno"))
	tb.engine.WithState(func(state *game.State) {
		state.CurrentTurn = 0
		state.Players[0].Cards = []deck.Card{
			{Rank: deck.Wild, Suit: uno.ColorWild}, {Rank: deck.Five, Suit: uno.ColorBlue},
		}
	})
	return tb, tb.open(t)
}

func (tb table) aliceHolds() int {
	return tb.engine.Snapshot().Players[0].HandSize
}

func TestCarryOver_ASecondEnterOnAWildDoesNotPickTheFirstColor(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		tb, m := aliceHoldsAWild(t)
		press(m, "enter")
		require.Contains(t, m.Screen(), "enter pick")

		time.Sleep(aDoublePress)
		press(m, "enter")
		require.Equal(t, 2, tb.aliceHolds(), "the wild was played as the first color")
		require.Contains(t, m.Screen(), "enter pick")

		time.Sleep(theGuardIsOver - aDoublePress)
		press(m, "enter")
		assert.Equal(t, 1, tb.aliceHolds())
	})
}

func TestCarryOver_AFastPlayerWhoSteersThePickerIsNotHeldBack(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		tb, m := aliceHoldsAWild(t)
		press(m, "enter")
		press(m, "right")
		press(m, "enter")

		assert.Equal(t, 1, tb.aliceHolds())
	})
}
