package gameview

import (
	"strings"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	"github.com/stretchr/testify/assert"
)

func TestResults_YellowIsTheWinnersAndNeverYoursForBeingYou(t *testing.T) {
	t.Parallel()
	theme := testTheme()
	winner, you := Result{Won: true, IsHero: true}, Result{IsHero: true}

	assert.Equal(t, theme.Accented, winner.Style(theme))
	assert.Equal(t, theme.Accented, Result{Won: true}.Style(theme))
	assert.NotEqual(t, theme.Accented, you.Style(theme))
	assert.NotEqual(t, Result{}.Style(theme), you.Style(theme), "your row still stands out")
}

func TestResults_AMatchWithoutAResultHasNoPlacesAndNoWinner(t *testing.T) {
	t.Parallel()
	seats := []game.PlayerSnapshot{seat("alice", 3), seat("bob", 1)}
	for _, reason := range []game.EndReason{game.EndReasonInterrupted, game.EndReasonRulesError} {
		s := Session{standings: rankedByCardsLeft(seats), Base: BaseState{Phase: game.Finished, EndReason: reason, Seats: seats}}
		for i, r := range s.Results() {
			assert.Equal(t, seats[i].Name, r.Name, "seat order")
			assert.False(t, r.Decided() || r.Won)
		}
	}
}

func TestTieTitle_CutsTheNamesOnlyWhenTheyDoNotFit(t *testing.T) {
	t.Parallel()
	pair := []string{strings.Repeat("a", 16), strings.Repeat("b", 16)}
	for _, size := range tuitest.FitSizes {
		term := shedTableAt(size.Width, size.Height).Global.Terminal
		assert.LessOrEqual(t, len(TieTitle(term, pair)), HandOverWidth(term))
		if size.Width >= 80 {
			assert.Contains(t, TieTitle(term, pair), pair[0]+" and "+pair[1])
		}
	}
}
