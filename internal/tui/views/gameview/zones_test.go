package gameview

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	lg "charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSplitZones_PlacesEveryOpponentExactlyOnce(t *testing.T) {
	t.Parallel()

	for n := range 12 {
		t.Run(fmt.Sprintf("opponents=%d", n), func(t *testing.T) {
			t.Parallel()

			opponents := make([]string, 0, n)
			for i := range n {
				opponents = append(opponents, fmt.Sprintf("p%d", i))
			}

			z := SplitZones(opponents)
			placed := slices.Concat(z.Left, z.Top, z.Right)

			assert.ElementsMatch(t, opponents, placed)
			assert.LessOrEqual(t, len(z.Top), topCapacity, "the top row has to fit across a terminal")
		})
	}
}

func TestSplitZones_BalancesTheSides(t *testing.T) {
	t.Parallel()

	for n := 2; n <= 12; n++ {
		opponents := make([]int, n)
		z := SplitZones(opponents)
		assert.Lenf(t, z.Left, len(z.Right), "%d opponents: the sides have to match", n)
	}
}

func TestSplitZones_EmptyTable(t *testing.T) {
	t.Parallel()

	z := SplitZones([]string{})
	assert.Empty(t, z.Left)
	assert.Empty(t, z.Top)
	assert.Empty(t, z.Right)
}

func TestRenderOpponentEdges_ShowsEverySeat(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	for _, seats := range []int{1, 2, 3, 6, 9} {
		t.Run(fmt.Sprintf("opponents=%d", seats), func(t *testing.T) {
			t.Parallel()

			base := BaseState{Opponents: make([]game.PlayerSnapshot, 0, seats)}
			for i := range seats {
				base.Opponents = append(base.Opponents, game.PlayerSnapshot{
					ID:       fmt.Sprintf("p%d", i),
					Name:     fmt.Sprintf("player%d", i),
					HandSize: i + 1,
				})
			}

			left, right := opponentSeatsOf(theme, base, false).sides(40)
			top := RenderOpponentTop(theme, base, 200, false)
			rendered := tuitest.StripANSI(strings.Join([]string{top, left, right}, "\n"))

			for _, o := range base.Opponents {
				assert.Containsf(t, rendered, o.Name, "%s is not on the table", o.Name)
				assert.Containsf(t, rendered, "["+CardCount(o.HandSize)+"]",
					"%s's hand count is missing", o.Name)
			}
		})
	}
}

func TestRenderOpponentEdges_MarksTheSeatOnTurn(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	base := BaseState{
		CurrentPlayerID: "p1",
		Opponents: []game.PlayerSnapshot{
			{ID: "p0", Name: "same", HandSize: 3},
			{ID: "p1", Name: "same", HandSize: 3},
		},
	}

	turnLeft, _ := opponentSeatsOf(theme, base, false).sides(40)
	base.CurrentPlayerID = "p0"
	otherLeft, _ := opponentSeatsOf(theme, base, false).sides(40)

	require.NotEqual(t, turnLeft, otherLeft,
		"the highlight has to follow the player ID, not the name they share")
}

func TestRenderOpponentSides_FitTheHeightTheyAreGiven(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	for _, seats := range []int{2, 3, 6} {
		for _, handSize := range []int{1, 7, 25} {
			for _, height := range []int{6, 12, 30} {
				t.Run(fmt.Sprintf("seats=%d/hand=%d/height=%d", seats, handSize, height), func(t *testing.T) {
					t.Parallel()

					base := BaseState{Opponents: make([]game.PlayerSnapshot, 0, seats)}
					for i := range seats {
						base.Opponents = append(base.Opponents, game.PlayerSnapshot{
							ID:       fmt.Sprintf("p%d", i),
							Name:     fmt.Sprintf("player%d", i),
							HandSize: handSize,
						})
					}

					left, right := opponentSeatsOf(theme, base, false).sides(height)
					for name, side := range map[string]string{"left": left, "right": right} {
						if side == "" {
							continue
						}
						assert.LessOrEqualf(t, lg.Height(side), height, "the %s stack is taller than its band", name)
					}
				})
			}
		}
	}
}

func TestRenderOpponentSeat_FallsBackToNamesWhenTheArtCannotFit(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	base := BaseState{Opponents: []game.PlayerSnapshot{
		{ID: "p0", Name: "player0", HandSize: 5},
		{ID: "p1", Name: "player1", HandSize: 5},
	}}

	left, _ := opponentSeatsOf(theme, base, false).sides(4)
	rendered := tuitest.StripANSI(left)
	assert.Contains(t, rendered, "player0")
	assert.Contains(t, rendered, "[5 cards]")
	assert.NotContains(t, rendered, "░", "no half-drawn card backs")
}
