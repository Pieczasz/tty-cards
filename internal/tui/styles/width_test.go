package styles_test

import (
	"strings"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	lg "charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"pgregory.net/rapid"
)

var widthPieces = []string{
	"a", " ", "~", "\u00a0", "·", "←", "♥", "♠", "─", "╭", "▄", "░", "▟", "\x1b[m", "\x1b[1;38;2;250;250;250m", "\x1b[4:3m",
	"漢", "é", "e\u0301", "\u0301", "♥\ufe0f", "\ufe0e", "\u200d", "\u0600", "👩\u200d👩", "🇵🇱", "\xff", "\xe2\x94", "\u009b",
	"\x1b", "\x1b[", "\x1b[3", "\x1b[2K", "\x1b[?25m", "\x1b[1 m", "\x1b]8;;http://x\x1b\\", "\t", "\r", "\r\n", "\n", "\a", "\x7f",
}

func TestWidth_MatchesLipgloss(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		s := strings.Join(rapid.SliceOfN(rapid.SampledFrom(widthPieces), 0, 12).Draw(t, "pieces"), "")
		if got, want := styles.Width(s), lg.Width(s); got != want {
			t.Fatalf("Width(%q) = %d, lipgloss says %d", s, got, want)
		}
	})
}

func TestWidth_MatchesLipglossForEveryRuneBesideAnother(t *testing.T) {
	t.Parallel()
	for r := rune(0); r <= 0x1ffff; r++ {
		for _, s := range []string{string(r), "♥" + string(r), string(r) + "♥", "─" + string(r) + "a"} {
			if got, want := styles.Width(s), lg.Width(s); got != want {
				t.Fatalf("Width(%q) = %d, lipgloss says %d", s, got, want)
			}
		}
	}
}

func TestWidth_OfATableRowDoesNotAllocate(t *testing.T) { //nolint:paralleltest // AllocsPerRun refuses to run beside other tests
	row := benchFrame(120, 40)
	assert.Zero(t, testing.AllocsPerRun(20, func() { _ = styles.Width(row) }))
}

func BenchmarkWidth(b *testing.B) {
	frame := benchFrame(120, 40)
	b.Run("lipgloss", func(b *testing.B) {
		for b.Loop() {
			_ = lg.Width(frame)
		}
	})
	b.Run("styles", func(b *testing.B) {
		for b.Loop() {
			_ = styles.Width(frame)
		}
	})
}
