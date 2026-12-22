package styles

import (
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	lg "charm.land/lipgloss/v2"
)

type Hint struct {
	Key   string
	Label string
}

const hintSeparator = " · "

func (h Hint) plain() string {
	if h.Key == "" {
		return h.Label
	}
	return h.Key + " " + h.Label
}

func (h Hint) short() Hint {
	if h.Key == "" {
		return h
	}
	first, _, _ := strings.Cut(h.Label, " ")
	return Hint{Key: h.Key, Label: first}
}

func barWidth(hints []Hint) int {
	width := 0
	for i, h := range hints {
		if i > 0 {
			width += lg.Width(hintSeparator)
		}
		width += lg.Width(h.plain())
	}
	return width
}

func shortened(hints []Hint) []Hint {
	out := make([]Hint, len(hints))
	for i, h := range hints {
		out[i] = h.short()
	}
	return out
}

func fittingLines(hints []Hint, width int) [][]Hint {
	if width <= 0 || barWidth(hints) <= width {
		return [][]Hint{hints}
	}
	if short := shortened(hints); barWidth(short) <= width {
		return [][]Hint{short}
	}
	return wrapHints(shortened(hints), width)
}

func wrapHints(hints []Hint, width int) [][]Hint {
	var lines [][]Hint
	line := make([]Hint, 0, len(hints))
	for _, h := range hints {
		if len(line) > 0 && barWidth(append(slices.Clip(line), h)) > width {
			lines, line = append(lines, line), make([]Hint, 0, len(hints))
		}
		line = append(line, h)
	}
	return append(lines, line)
}

func KeyBarRows(width int, hints ...Hint) int {
	return len(fittingLines(hints, width))
}

type keyBarKey struct {
	hints string
	width int
	dark  bool
}

const keyBarCacheCap = 4096

var (
	keyBarCache   sync.Map
	keyBarEntries atomic.Int64
)

func (t *Theme) KeyBar(width int, hints ...Hint) string {
	if len(hints) == 0 {
		return ""
	}
	key := keyBarKey{hints: hintsKey(hints), width: width, dark: t.Dark}
	if cached, ok := keyBarCache.Load(key); ok {
		bar, _ := cached.(string)
		return bar
	}
	lines := fittingLines(hints, width)
	rendered := make([]string, len(lines))
	for i, line := range lines {
		rendered[i] = t.renderHints(line)
	}
	bar := strings.Join(rendered, "\n")
	if keyBarEntries.Load() < keyBarCacheCap {
		keyBarEntries.Add(1)
		keyBarCache.Store(key, bar)
	}
	return bar
}

func hintsKey(hints []Hint) string {
	var b strings.Builder
	for _, h := range hints {
		b.WriteString(h.Key)
		b.WriteByte(0)
		b.WriteString(h.Label)
		b.WriteByte(0)
	}
	return b.String()
}

func (t *Theme) renderHints(hints []Hint) string {
	parts := make([]string, len(hints))
	for i, h := range hints {
		parts[i] = t.renderHint(h)
	}
	return strings.Join(parts, t.Dim.Render(hintSeparator))
}

func (t *Theme) renderHint(h Hint) string {
	if h.Key == "" {
		return t.Dim.Render(h.Label)
	}
	return t.HintKey.Render(h.Key) + " " + t.Dim.Render(h.Label)
}
