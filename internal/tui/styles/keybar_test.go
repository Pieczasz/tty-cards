package styles_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	lg "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
)

var joinHints = []styles.Hint{
	{Key: "enter", Label: "join game"}, {Key: "c", Label: "enter code"}, {Key: "g", Label: "game filter"},
	{Key: "esc", Label: "back"},
}

func TestKeyBar_SpellsEveryHintTheSameWay(t *testing.T) {
	t.Parallel()
	bar := ansi.Strip(styles.NewTheme(true).KeyBar(200, joinHints...))
	assert.Equal(t, "enter join game · c enter code · g game filter · esc back", bar)
}

func TestKeyBar_NarrowsLabelsBeforeItWraps(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)
	full := lg.Width(theme.KeyBar(0, joinHints...))

	narrowed := ansi.Strip(theme.KeyBar(full-1, joinHints...))
	assert.Equal(t, "enter join · c enter · g game · esc back", narrowed, "one row, first words only")

	for width := 10; width < full; width++ {
		bar := theme.KeyBar(width, joinHints...)
		var keys []string
		for line := range strings.Lines(bar) {
			assert.LessOrEqual(t, lg.Width(strings.TrimRight(line, "\n")), max(width, lg.Width("enter join")), "at %d", width)
			for hint := range strings.SplitSeq(ansi.Strip(strings.TrimRight(line, "\n")), " · ") {
				key, _, _ := strings.Cut(hint, " ")
				keys = append(keys, key)
			}
		}
		assert.Equal(t, []string{"enter", "c", "g", "esc"}, keys, "at %d a hint was lost or split", width)
	}
}

func TestKeyBar_AStatusIsNeverShortened(t *testing.T) {
	t.Parallel()
	hints := []styles.Hint{{Label: "waiting for the next hand"}, {Key: "esc", Label: "leave and forfeit"}}
	assert.Equal(t, "waiting for the next hand · esc leave", ansi.Strip(styles.NewTheme(true).KeyBar(40, hints...)))
}

func TestKeyBar_IsStableAndPerPalette(t *testing.T) {
	t.Parallel()
	dark, light := styles.NewTheme(true), styles.NewTheme(false)
	first := dark.KeyBar(80, joinHints...)
	assert.Equal(t, first, dark.KeyBar(80, joinHints...), "a cache hit renders what the miss did")
	assert.Equal(t, first, styles.NewTheme(true).KeyBar(80, joinHints...))
	assert.NotEqual(t, first, light.KeyBar(80, joinHints...), "the two modes get their own entry")
	assert.Empty(t, dark.KeyBar(80), "no hints, no bar")
	assert.Equal(t, 1, styles.KeyBarRows(80, joinHints...))
}

//nolint:paralleltest // AllocsPerRun refuses to run beside other tests
func TestKeyBar_IsStillCachedAfterThousandsOfLabels(t *testing.T) {
	theme := styles.NewTheme(true)
	draw := func(label string) { _ = theme.KeyBar(80, styles.Hint{Key: "c", Label: label}) }
	draw("call")
	hit := testing.AllocsPerRun(20, func() { draw("call") })

	for chips := range 5000 {
		draw("call " + strconv.Itoa(chips))
	}
	draw("raise")
	assert.LessOrEqual(t, testing.AllocsPerRun(20, func() { draw("raise") }), hit, "a new label is rendered on every frame")
}
