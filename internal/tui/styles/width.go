package styles

import (
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// Width is lipgloss's answer: its grapheme segmentation was four fifths of frame CPU, and nearly every line here is one-cell runes.
func Width(s string) int {
	widest := 0
	for line := range strings.SplitSeq(s, "\n") {
		widest = max(widest, lineWidth(line))
	}
	return widest
}

func lineWidth(line string) int {
	width := 0
	for i := 0; i < len(line); {
		if c := line[i]; c >= ' ' && c < ansi.DEL {
			i++
			width++
			continue
		}
		size, cells := beyondASCII(line[i:])
		if size == 0 {
			return ansi.StringWidth(line)
		}
		i += size
		width += cells
	}
	return width
}

func beyondASCII(s string) (size, cells int) {
	if s[0] < utf8.RuneSelf {
		_, size, _ = sgrAt(s)
		return size, 0
	}
	r, size := utf8.DecodeRuneInString(s)
	if !oneCellAlone(r) {
		return 0, 0
	}
	return size, 1
}

func oneCellAlone(r rune) bool {
	switch r {
	case '\u00a0', '·', '←', '↑', '→', '↓', '♠', '♥', '♦', '♣', '■', '▲', '◆', '●':
		return true
	}
	return r >= '─' && r <= '▟'
}
