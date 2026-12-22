package poker

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	lg "charm.land/lipgloss/v2"
)

// Indexed like Theme.Chips: one colour per denomination, largest first.
var chipDenoms = []struct {
	Value uint
	Glyph string
}{
	{Value: 100, Glyph: "●"},
	{Value: 50, Glyph: "◆"},
	{Value: 25, Glyph: "▲"},
	{Value: 10, Glyph: "■"},
}

func renderChipStack(t *styles.Theme, amount uint) string {
	parts := make([]string, 0, len(chipDenoms))
	for i, d := range chipDenoms {
		count := amount / d.Value
		if count == 0 {
			continue
		}
		amount %= d.Value
		parts = append(parts, chipStyle(t, i).Render(fmt.Sprintf("%s%d", d.Glyph, count)))
	}
	return strings.Join(parts, " ")
}

func renderChipRack(t *styles.Theme) string {
	parts := make([]string, 0, len(chipDenoms))
	for i, d := range chipDenoms {
		parts = append(parts, fmt.Sprintf("%s %s",
			chipStyle(t, i).Render(fmt.Sprintf("%s%d", d.Glyph, d.Value)),
			t.Dim.Render(fmt.Sprintf("[%d]", i+1)),
		))
	}
	return strings.Join(parts, "  ")
}

func chipStyle(t *styles.Theme, denomIndex int) lg.Style {
	return lg.NewStyle().Foreground(t.Chips[denomIndex])
}

func chipForKey(key string) (uint, bool) {
	for i, d := range chipDenoms {
		if key == strconv.Itoa(i+1) {
			return d.Value, true
		}
	}
	return 0, false
}

func smallestChip() uint {
	return chipDenoms[len(chipDenoms)-1].Value
}
