package components

import (
	"fmt"
	"image/color"
	"strings"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	lg "charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFanTuck_FitsTheWidthItIsGiven(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	for _, n := range []int{1, 5, 7, 13, 25, 52} {
		for _, width := range []int{62, 78, 98, 118} {
			t.Run(fmt.Sprintf("cards=%d/width=%d", n, width), func(t *testing.T) {
				t.Parallel()

				hand := make([]deck.Card, 0, n)
				for i := range n {
					hand = append(hand, deck.Card{
						Rank: deck.AllRanks[i%len(deck.AllRanks)],
						Suit: deck.Spades,
					})
				}

				tuck := FanTuck(n, 1, width)
				if tuck == 0 {
					strip := RenderStrip(theme, FrenchPack, hand, nil, 0, width, 0)
					assert.LessOrEqual(t, lg.Width(strip), width, "the strip is the last resort and must fit")
					return
				}

				for _, selected := range []int{-1, 0, n / 2, n - 1} {
					fan := RenderFan(theme, FrenchPack, hand, Selection(selected), tuck)
					assert.LessOrEqualf(t, lg.Width(fan), width,
						"a fan with card %d picked out overran its budget", selected)
				}
			})
		}
	}
}

func TestFanTuck_LeavesRoomForEveryRaisedCard(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	for _, n := range []int{1, 2, 3, 13} {
		for width := 60; width <= 200; width++ {
			tuck := FanTuck(n, 3, width)
			if tuck == 0 {
				continue
			}
			fan := RenderFan(theme, FrenchPack, testHand(n), Selection(0, 1, 2), tuck)
			assert.LessOrEqual(t, lg.Width(fan), width, "%d cards in %d columns", n, width)
		}
	}
}

func TestFanTuck_NeverHidesTheSuit(t *testing.T) {
	t.Parallel()

	assert.GreaterOrEqual(t, minTuckWidth, centreColumn+1,
		"the tightest tuck still has to show the centre pip column")

	theme := styles.NewTheme(true)
	ace := deck.Card{Rank: deck.Ace, Suit: deck.Spades}
	fan := tuitest.StripANSI(RenderFan(theme, FrenchPack, []deck.Card{ace, ace, ace}, nil, minTuckWidth))
	assert.Equal(t, 3, strings.Count(fan, "♠"), "every card in the fan shows its suit")
}

func TestRenderStrip_NamesEveryCardAndWrapsToWidth(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	hand := []deck.Card{
		{Rank: deck.Ten, Suit: deck.Hearts},
		{Rank: deck.Ace, Suit: deck.Spades},
		{Rank: deck.King, Suit: deck.Clubs},
	}
	out := tuitest.StripANSI(RenderStrip(theme, FrenchPack, hand, nil, 1, 10, 0))

	assert.Contains(t, out, "10")
	assert.Contains(t, out, "A")
	assert.Contains(t, out, "K")
	assert.Contains(t, out, ">", "the cursor has to be visible")
	assert.LessOrEqual(t, lg.Width(out), 10)
	assert.Equal(t, 1, strings.Count(out, "\n"), "two cells fit ten columns, so three wrap once")
}

func TestGridStep_StaysInsideTheGrid(t *testing.T) {
	t.Parallel()

	tests := []struct{ from, dx, dy, want int }{
		{from: 0, dx: 1, want: 1},
		{from: 1, dx: 1, want: 1},
		{from: 1, dx: -1, want: 0},
		{from: 0, dx: -1, want: 0},
		{from: 0, dy: 1, want: 2},
		{from: 2, dy: 1, want: 2},
		{from: 3, dy: -1, want: 1},
		{from: 1, dy: -1, want: 1},
	}
	for _, tt := range tests {
		assert.Equalf(t, tt.want, GridStep(tt.from, 4, tt.dx, tt.dy),
			"from %d by (%d,%d)", tt.from, tt.dx, tt.dy)
	}

	assert.Equal(t, 5, GridStep(5, 4, 1, 0), "a cursor already off the grid is left alone")
}

func TestGridStep_SkipsAMissingCell(t *testing.T) {
	t.Parallel()
	assert.Equal(t, 1, GridStep(1, 3, 0, 1), "row two has only one cell")
	assert.Equal(t, 2, GridStep(0, 3, 0, 1))
}

func TestGridPicker_RendersEveryChoiceAndMarksTheCursor(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	p := GridPicker{Title: "Pick a suit:", Labels: []string{"♠ Spades", "♥ Hearts", "♦ Diamonds", "♣ Clubs"}, Cursor: 2}
	out := p.Render(theme)

	for _, label := range p.Labels {
		assert.Contains(t, tuitest.StripANSI(out), label)
	}
	p.Cursor = 0
	assert.NotEqual(t, out, p.Render(theme))

	assert.Empty(t, GridPicker{}.Render(theme), "nothing to pick, nothing to draw")
}

func TestGridPicker_ColorsPaintTheirCells(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	plain := GridPicker{Title: "Pick a colour:", Labels: []string{"Red", "Blue"}}
	painted := plain
	painted.Colors = []color.Color{theme.SuitRed, theme.Selection}

	assert.NotEqual(t, plain.Render(theme), painted.Render(theme))
	assert.Equal(t, tuitest.StripANSI(plain.Render(theme)), tuitest.StripANSI(painted.Render(theme)))
}

func TestTable_RowsAreAllTheSameWidth(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	tbl := Table{
		Cols:  []Column{{Title: "Game", Width: 12}, {Title: "Elo", Width: 4}},
		Lead:  " ",
		PadTo: 4,
	}

	out := tbl.Render(theme, []string{
		tbl.Cells("Crazy Eights", "1600"),
		tbl.Cells("a name far too long to fit", "42"),
	})

	lines := strings.Split(tuitest.StripANSI(out), "\n")
	require.Len(t, lines, 1+1+4, "header, rule, and PadTo data rows")
	for i, line := range lines {
		assert.Equalf(t, tbl.Width(), lg.Width(line), "row %d is a different width", i)
	}
	assert.Contains(t, lines[2], "1600")
	assert.Contains(t, lines[3], "...", "a long value is elided, not allowed to push the column")
}

func TestTable_RowOfStyledCellsLinesUpWithTheHeader(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)
	tbl := Table{Cols: []Column{{Title: "Game", Width: 6}, {Title: "Mode", Width: 6}}}

	row := tbl.Row(styles.PadTruncate("uno", 6), theme.Accented.Render(styles.PadTruncate("ranked", 6)))

	header, _, _ := strings.Cut(tuitest.StripANSI(tbl.Header(theme)), "\n")
	plain := tuitest.StripANSI(row)
	assert.NotEqual(t, plain, row, "the styled cell keeps its style")
	assert.Equal(t, strings.Index(header, "Mode"), strings.Index(plain, "ranked"))
	assert.Equal(t, tbl.Width(), lg.Width(row))
}

func TestStepCursor_StopsAtBothEnds(t *testing.T) {
	t.Parallel()

	assert.Equal(t, 0, StepCursor(0, -1, 3), "left of the first row stays put")
	assert.Equal(t, 3, StepCursor(3, +1, 3), "past the last row stays put")
	assert.Equal(t, 2, StepCursor(1, +1, 3))
	assert.Equal(t, 0, StepCursor(5, 0, -1), "an empty list has nowhere to be")
}

func TestCycleIndex_Wraps(t *testing.T) {
	t.Parallel()

	assert.Equal(t, 0, CycleIndex(2, 1, 3))
	assert.Equal(t, 2, CycleIndex(0, -1, 3))
	assert.Equal(t, 1, CycleIndex(0, 7, 3))
	assert.Equal(t, 0, CycleIndex(3, 1, 0), "no filters, no index")
}

func TestColumn_FitAlignsNumbersRightAndTextLeft(t *testing.T) {
	t.Parallel()
	text, number := Column{Width: 6}, Column{Width: 6, Right: true}

	assert.Equal(t, "Uno   ", text.Fit("Uno"))
	assert.Equal(t, "  1500", number.Fit("1500"))
	assert.Equal(t, "123...", number.Fit("1234567"), "a value too wide is cut the same way either side")
}
