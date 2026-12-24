package gameview

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/crazyeight"
	"github.com/Pieczasz/tty-cards/internal/game/shed"
	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	lg "charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func finishedShedTable(width, height int, reason game.EndReason, winner string, seats ...game.PlayerSnapshot) string {
	tbl := shedTableAt(width, height)
	tbl.Base = BaseState{Phase: game.Finished, EndReason: reason, WinnerName: winner, Seats: seats}
	tbl.standings = rankedByCardsLeft(seats)
	return tuitest.StripANSI(tbl.RenderTable(noPiles).Content)
}

func rankedByCardsLeft(seats []game.PlayerSnapshot) []game.Standing {
	state := &game.State{}
	for _, seat := range seats {
		state.Players = append(state.Players, &game.Player{ID: seat.ID, Name: seat.Name, Cards: make([]deck.Card, seat.HandSize)})
	}
	placed := shed.Standings(state)
	standings := make([]game.Standing, len(placed))
	for i, p := range placed {
		standings[i] = game.Standing{Player: p.Player, Place: p.Place}
	}
	return standings
}

func seat(name string, cards int) game.PlayerSnapshot {
	return game.PlayerSnapshot{ID: name, Name: name, HandSize: cards}
}

func TestShedTable_ABlockedGameSaysWhyItEndedAndPlacesEverySeat(t *testing.T) {
	t.Parallel()

	out := finishedShedTable(100, 40, game.EndReasonWin, "bob",
		seat("alice", 3), seat("bob", 1), seat("carol", 3), seat("dave", 5))

	assert.Contains(t, out, "MATCH COMPLETE - bob wins")
	assert.Contains(t, out, "No cards left to draw: the fewest cards win.")
	assert.Contains(t, out, " 1. bob    1 card ")
	assert.Contains(t, out, " 2. alice  3 cards")
	assert.Contains(t, out, " 2. carol  3 cards")
	assert.Contains(t, out, " 4. dave   5 cards")
	assert.Contains(t, out, "enter back to lobby")
}

func TestShedTable_ASharedFirstPlaceIsCalledADraw(t *testing.T) {
	t.Parallel()

	out := finishedShedTable(100, 40, game.EndReasonWin, "", seat("alice", 2), seat("bob", 2), seat("carol", 4))

	assert.Contains(t, out, "MATCH COMPLETE")
	assert.NotContains(t, out, "wins")
	assert.Contains(t, out, "No cards left to draw: the fewest cards are tied.")
	assert.Contains(t, out, " 1. alice  2 cards")
	assert.Contains(t, out, " 1. bob    2 cards")
	assert.Contains(t, out, " 3. carol  4 cards")
}

func TestShedTable_AHandPlayedOutNeedsNoReason(t *testing.T) {
	t.Parallel()

	out := finishedShedTable(100, 40, game.EndReasonWin, "alice", seat("alice", 0), seat("bob", 4))

	assert.Contains(t, out, "MATCH COMPLETE - alice wins")
	assert.NotContains(t, out, "No cards left to draw")
	assert.Contains(t, out, " 1. alice  0 cards")
	assert.Contains(t, out, " 2. bob    4 cards")
}

func TestShedTable_ARulesErrorIsNotADrawAndRanksNobody(t *testing.T) {
	t.Parallel()

	out := finishedShedTable(100, 40, game.EndReasonRulesError, "", seat("alice", 2), seat("bob", 2))

	assert.Contains(t, out, "MATCH ENDED - table error")
	assert.NotContains(t, out, "draw")
	assert.NotContains(t, out, "alice")
}

func TestShedTable_TheFinalStandingsOfAFullTableFitTheTerminal(t *testing.T) {
	t.Parallel()
	const fullTable = 10

	for _, size := range tuitest.FitSizes {
		t.Run(size.Name, func(t *testing.T) {
			t.Parallel()
			seats := make([]game.PlayerSnapshot, fullTable)
			for i := range seats {
				seats[i] = seat(fmt.Sprintf("player-number-%02d", i), 2+i/2)
			}

			tbl := shedTableAt(size.Width, size.Height)
			tbl.Base = BaseState{Phase: game.Finished, EndReason: game.EndReasonWin, Seats: seats}
			tbl.standings = rankedByCardsLeft(seats)
			out := tbl.RenderTable(noPiles).Content

			assert.LessOrEqual(t, lg.Width(out), size.Width)
			assert.LessOrEqual(t, lg.Height(out), size.Height)
			plain := tuitest.StripANSI(out)
			assert.Contains(t, plain, "MATCH COMPLETE")
			assert.Contains(t, plain, "No cards left to draw: the fewest cards are tied.")
			assert.Contains(t, plain, "enter back to lobby")
			for i := range seats {
				assert.Contains(t, plain, fmt.Sprintf("%2d. player-nu", 1+2*(i/2)), "seat %d has no place", i)
				assert.Contains(t, plain, fmt.Sprintf("%2d cards", 2+i/2))
			}
		})
	}
}

func TestShedTable_AnEmptyTableStillHasAResultScreen(t *testing.T) {
	t.Parallel()

	out := finishedShedTable(64, 20, game.EndReasonWin, "alice")

	assert.Contains(t, out, "MATCH COMPLETE - alice wins")
	assert.Contains(t, out, "enter back to lobby")
}

func TestShedTable_APlayerWhoLeftIsListedBelowTheSeatedPlayers(t *testing.T) {
	t.Parallel()
	engine := game.NewEngine(&crazyeight.Rules{}, testutil.NamedPlayers("alice", "bob", "carol"))
	require.NoError(t, engine.Start())
	t.Cleanup(engine.Close)
	engine.RemovePlayer(testutil.SeatID(3))
	winner := playOutTheLastCard(t, engine)

	tbl := shedTableAt(100, 40)
	tbl.Bound = game.Bind(engine, winner)
	tbl.Sync(nil)
	out := tuitest.StripANSI(tbl.RenderTable(noPiles).Content)

	first, second := strings.Index(out, " 1. "), strings.Index(out, " 2. ")
	require.Regexp(t, ` 3\. carol +left`, out, "the leaver is missing")
	leaver := strings.Index(out, " 3. ")
	assert.Less(t, first, second)
	assert.Less(t, second, leaver)
	assert.Contains(t, out, "0 cards", "the winner's hand comes from the table")
}

func playOutTheLastCard(t *testing.T, engine *game.Engine) string {
	t.Helper()
	onTurn := engine.CurrentPlayerID()
	wild := deck.Card{Rank: deck.Eight, Suit: deck.Spades}
	engine.WithState(func(s *game.State) {
		for _, p := range s.Players {
			if p.ID == onTurn {
				p.Cards = []deck.Card{wild}
			}
		}
	})
	require.NoError(t, engine.SubmitAction(onTurn, crazyeight.ActionPlayCard{Card: wild, ChosenSuit: deck.Hearts}))
	require.True(t, engine.IsFinished())
	return onTurn
}

func TestShedTable_AHeadsUpForfeitShowsTheStandingsAndWhoLeft(t *testing.T) {
	t.Parallel()
	engine := game.NewEngine(&crazyeight.Rules{}, testutil.NamedPlayers("alice", "bob"))
	require.NoError(t, engine.Start())
	t.Cleanup(engine.Close)
	engine.RemovePlayer(testutil.SeatID(2))
	require.Equal(t, game.EndReasonForfeit, engine.EndReason())

	for _, size := range tuitest.FitSizes {
		tbl := shedTableAt(size.Width, size.Height)
		tbl.Bound = game.Bind(engine, testutil.SeatID(1))
		tbl.Sync(nil)
		out := tbl.RenderTable(noPiles).Content
		plain := tuitest.StripANSI(out)

		assert.Contains(t, plain, "MATCH COMPLETE - alice wins", "%dx%d", size.Width, size.Height)
		assert.Contains(t, plain, "bob left the table.", "%dx%d: the reason is missing", size.Width, size.Height)
		assert.Contains(t, plain, " 1. alice", "%dx%d", size.Width, size.Height)
		assert.Contains(t, plain, " 2. bob", "%dx%d: the leaver has no place", size.Width, size.Height)
		assert.NotContains(t, plain, "No cards left to draw", "%dx%d: a forfeit is not a blocked game", size.Width, size.Height)
		assert.LessOrEqual(t, lg.Width(out), size.Width)
		assert.LessOrEqual(t, lg.Height(out), size.Height)
	}
}
