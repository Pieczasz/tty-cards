package finale

import (
	"strings"
	"unicode/utf8"

	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	"github.com/common-nighthawk/go-figure"
)

type banner struct {
	lines  []string
	figure bool
	x, y   int
}

func (b banner) width() int {
	w := 0
	for _, l := range b.lines {
		w = max(w, utf8.RuneCountInString(l))
	}
	return w
}

func (b banner) height() int {
	return len(b.lines)
}

const (
	displayFont  = "banner3"
	pixel        = '#'
	displayRows  = 4
	fallbackRows = 3
)

func chooseBanner(tb table, width, budget int) banner {
	if budget >= displayRows {
		if lines, ok := pixelBanner(tb.bannerText(), width); ok {
			return banner{lines: lines, figure: true}
		}
	}
	if budget >= fallbackRows {
		art := styles.RenderFigureUncached(tb.bannerText(), width, min(budget, maxBanner))
		if lines := strings.Split(art, "\n"); len(lines) > 1 {
			return banner{lines: trimRight(lines), figure: true}
		}
	}
	return banner{lines: []string{strings.TrimRight(styles.PadTruncate(tb.leadLine(), width), " ")}}
}

func pixelBanner(text string, width int) ([]string, bool) {
	art := strings.Split(strings.TrimRight(figure.NewFigure(text, displayFont, false).String(), "\r\n"), "\n")
	lines := halfBlocks(art)
	b := banner{lines: lines}
	return lines, b.width() <= width && b.height() == displayRows
}

func halfBlocks(rows []string) []string {
	out := make([]string, 0, (len(rows)+1)/2)
	for i := 0; i < len(rows); i += 2 {
		lower := ""
		if i+1 < len(rows) {
			lower = rows[i+1]
		}
		out = append(out, strings.TrimRight(pairRow(rows[i], lower), " "))
	}
	return out
}

func pairRow(upper, lower string) string {
	var sb strings.Builder
	for x := range max(len(upper), len(lower)) {
		sb.WriteString(halfBlock(lit(upper, x), lit(lower, x)))
	}
	return sb.String()
}

func lit(row string, x int) bool {
	return x < len(row) && row[x] == pixel
}

func halfBlock(upper, lower bool) string {
	switch {
	case upper && lower:
		return "█"
	case upper:
		return "▀"
	case lower:
		return "▄"
	}
	return " "
}

func trimRight(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = strings.TrimRight(l, " ")
	}
	return out
}

func (b banner) slant() int {
	if b.figure {
		return 2
	}
	return 0
}

func (b banner) span() int {
	return b.width() + b.slant()*(b.height()-1)
}

const scrambleASCII = "#%&*+=?$@"

func drawBanner(st *stage) {
	b := st.s.banner
	p := st.tl.banner.progress(st.t)
	band := max(b.width()/5, 6)
	front := easeOutCubic(p) * float64(b.span()+band+1)
	sheen := sheenAt(st, b)
	eachGlyph(b, func(x, y int, g string) {
		d := float64(x + b.slant()*y)
		switch {
		case d < front-float64(band):
			st.c.set(b.x+x, b.y+y, g, resolvedPen(st, d, sheen))
		case d < front-1:
			glyph, pen := scramble(st, x, y)
			st.c.set(b.x+x, b.y+y, glyph, pen)
		case d < front:
			st.c.set(b.x+x, b.y+y, g, st.pn.bold)
		}
	})
}

func eachGlyph(b banner, fn func(x, y int, g string)) {
	for y, line := range b.lines {
		for x, r := range []rune(line) {
			if r != ' ' {
				fn(x, y, string(r))
			}
		}
	}
}

const noSheen = -1e9

func sheenAt(st *stage, b banner) float64 {
	if !st.tl.sheen.running(st.t) {
		return noSheen
	}
	return easeInOut(st.tl.sheen.progress(st.t))*float64(b.span()+6) - 3
}

func resolvedPen(st *stage, d, sheen float64) string {
	if d-sheen < 1.5 && sheen-d < 1.5 {
		return st.pn.sheen
	}
	return st.pn.accent
}

func scramble(st *stage, x, y int) (string, string) {
	h := cellHash(st.tb.seed, x, y, st.frame/2)
	if h%2 == 0 {
		return st.tb.Glyphs[pick(h>>8, len(st.tb.Glyphs))], st.pn.sparks[pick(h>>16, len(st.pn.sparks))]
	}
	return string(scrambleASCII[pick(h>>8, len(scrambleASCII))]), st.pn.heading
}

func cellHash(seed uint64, x, y, frame int) uint64 {
	return mix(seed, uint64(x), uint64(y), uint64(frame)) //nolint:gosec // G115: cells and frames are never negative
}

func pick(h uint64, n int) int {
	return int(h % uint64(n)) //nolint:gosec // G115: the remainder is below n
}

func mix(parts ...uint64) uint64 {
	h := uint64(0x9E3779B97F4A7C15)
	for _, p := range parts {
		h ^= p + 0x9E3779B97F4A7C15 + (h << 6) + (h >> 2)
		h *= 0xBF58476D1CE4E5B9
		h ^= h >> 31
	}
	return h
}
