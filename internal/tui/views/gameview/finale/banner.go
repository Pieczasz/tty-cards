package finale

import (
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	"github.com/common-nighthawk/go-figure"
)

const bigBannerRows = 4

type banner struct {
	lines []string
	slant int
	x, y  int
}

func textBanner(text string, width int) banner {
	return banner{lines: []string{styles.Truncate(text, width)}}
}

func bigBanner(text string, width, height int) (banner, bool) {
	if height < bigBannerRows {
		return banner{}, false
	}
	b := banner{lines: halfBlocks(pixelRows(text)), slant: 2}
	if b.width() <= width {
		return b, true
	}
	b.lines = strings.Split(styles.RenderFigureUncached(text, width, height), "\n")
	for i, line := range b.lines {
		b.lines[i] = strings.TrimRight(line, " ")
	}
	return b, b.height() > 1
}

func (b banner) width() int {
	widest := 0
	for _, line := range b.lines {
		widest = max(widest, utf8.RuneCountInString(line))
	}
	return widest
}

func (b banner) height() int {
	return len(b.lines)
}

func (b banner) diagonals() int {
	return b.width() + b.slant*(b.height()-1)
}

func pixelRows(text string) []string {
	art := figure.NewFigure(text, "banner3", false).String()
	return strings.Split(strings.TrimRight(art, "\r\n"), "\n")
}

func halfBlocks(pixels []string) []string {
	rows := make([]string, 0, (len(pixels)+1)/2)
	for pair := range slices.Chunk(pixels, 2) {
		upper, lower := pair[0], ""
		if len(pair) == 2 {
			lower = pair[1]
		}
		rows = append(rows, halfBlockRow(upper, lower))
	}
	return rows
}

func halfBlockRow(upper, lower string) string {
	var sb strings.Builder
	for x := range max(len(upper), len(lower)) {
		sb.WriteString(halfBlock(lit(upper, x), lit(lower, x)))
	}
	return strings.TrimRight(sb.String(), " ")
}

func lit(pixels string, x int) bool {
	return x < len(pixels) && pixels[x] == '#'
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

func (st *stage) drawBanner() {
	b := st.scene.banner
	noiseWidth := max(b.width()/5, 6)
	sweep := easeOutCubic(bannerBeat.progress(st.now)) * float64(b.diagonals()+noiseWidth+1)
	sheen := st.sheenAt(b.diagonals())

	for row, line := range b.lines {
		for col, glyph := range glyphs(line) {
			diagonal := float64(col + b.slant*row)
			sweptBy := sweep - diagonal
			if glyph == " " || sweptBy <= 0 {
				continue
			}
			pen := st.pens.accent
			switch {
			case sweptBy <= 1:
				pen = st.pens.bold
			case sweptBy <= float64(noiseWidth):
				glyph, pen = st.noise(col, row)
			case math.Abs(diagonal-sheen) < 1.5:
				pen = st.pens.sheen
			}
			st.canvas.set(b.x+col, b.y+row, glyph, pen)
		}
	}
}

func (st *stage) sheenAt(diagonals int) float64 {
	if !sheenBeat.running(st.now) {
		return math.Inf(-1)
	}
	return easeInOutCubic(sheenBeat.progress(st.now))*float64(diagonals+6) - 3
}

func (st *stage) noise(col, row int) (glyph, pen string) {
	const symbols = "#%&*+=?$@"
	h := cellHash(st.outcome.seed, col, row, st.frame/2)
	if h%2 == 0 {
		ink := int((h >> 8) % uint64(len(st.pens.particles))) //nolint:gosec // G115: smaller than the number of inks
		return inItsInk(st.outcome.Glyphs, ink), st.pens.particles[ink]
	}
	i := (h >> 8) % uint64(len(symbols))
	return symbols[i : i+1], st.pens.heading
}

func cellHash(seed uint64, col, row, frame int) uint64 {
	h := uint64(0x9E3779B97F4A7C15)
	for _, p := range [...]uint64{seed, uint64(col), uint64(row), uint64(frame)} { //nolint:gosec // G115: cells and frames are never negative
		h ^= p + 0x9E3779B97F4A7C15 + (h << 6) + (h >> 2)
		h *= 0xBF58476D1CE4E5B9
		h ^= h >> 31
	}
	return h
}
