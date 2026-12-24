package gameview

import (
	"image/color"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func red(t *styles.Theme) color.Color  { return t.SuitRed }
func gold(t *styles.Theme) color.Color { return t.Selection }

func testPicker() ChoicePicker {
	return ChoicePicker{Title: "Pick a suit:", Choices: []Choice{
		{Label: "Spades", Suit: deck.Spades, Tone: gold},
		{Label: "Hearts", Suit: deck.Hearts, Tone: red},
		{Label: "Diamonds", Suit: deck.Diamonds, Tone: red},
		{Label: "Clubs", Suit: deck.Clubs, Tone: gold},
	}}
}

func TestChoicePicker_ClosedTakesNoKeysAndDrawsNothing(t *testing.T) {
	t.Parallel()
	p := testPicker()

	assert.False(t, p.Step(1, 0))
	assert.Zero(t, p.Cursor)
	assert.Empty(t, p.Render(styles.NewTheme(true)))
}

func TestChoicePicker_PickCommitsTheCellUnderTheCursor(t *testing.T) {
	t.Parallel()
	p := testPicker()
	p.Show()

	require.True(t, p.Step(1, 0))
	require.True(t, p.Step(0, 1))
	out := p.Render(styles.NewTheme(true))
	for _, c := range p.Choices {
		assert.Contains(t, out, c.Label)
	}

	suit, ok := p.Pick()
	require.True(t, ok)
	assert.Equal(t, deck.Clubs, suit, "right then down lands on the fourth cell")
	assert.False(t, p.Open, "a pick closes the picker")
}

func TestChoicePicker_RenderKeepsEachToneOnItsOwnCell(t *testing.T) {
	t.Parallel()
	th := styles.NewTheme(true)
	p := testPicker()
	p.Show()

	want := components.GridPicker{
		Title:  "Pick a suit:",
		Labels: []string{"Spades", "Hearts", "Diamonds", "Clubs"},
		Colors: []color.Color{th.Selection, th.SuitRed, th.SuitRed, th.Selection},
	}.Render(th)
	assert.Equal(t, want, p.Render(th))
}

func TestChoicePicker_PickIgnoresACursorOffTheGrid(t *testing.T) {
	t.Parallel()
	p := testPicker()
	p.Show()
	p.Cursor = len(p.Choices)

	_, ok := p.Pick()
	assert.False(t, ok)
	assert.True(t, p.Open, "nothing was committed, so the picker stays open")
}
