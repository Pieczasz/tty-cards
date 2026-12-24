package finale

import (
	"strings"
	"time"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/memo"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
)

const (
	trophyRows     = 9
	trophyCols     = 11
	trophyHeadroom = 1
)

var flipWidths = []int{7, 3, 3, 7}

type artKey struct {
	pack   components.Pack
	card   deck.Card
	faceUp bool
	dark   bool
}

var cardArts memo.Memo[artKey, [][]cell]

func cardArt(t *styles.Theme, f Flavour, faceUp bool) [][]cell {
	key := artKey{pack: f.Pack, card: f.Trophy, faceUp: faceUp, dark: t.Dark}
	return cardArts.Get(key, func() [][]cell {
		rendered := components.FaceDownCard(t)
		if faceUp {
			rendered = components.RenderPackCard(t, f.Pack, f.Trophy)
		}
		_, withoutMargin, _ := strings.Cut(rendered, "\n")
		return parseStyled(withoutMargin)
	})
}

func flipAt(now time.Duration) (faceUp bool, width int) {
	progress := flipBeat.progress(now)
	if progress <= 0 || progress >= 1 {
		return progress >= 1, trophyCols
	}
	return progress >= 0.5, flipWidths[int(progress*float64(len(flipWidths)))]
}

func squashed(rows [][]cell, width int) [][]cell {
	out := make([][]cell, len(rows))
	for i, row := range rows {
		out[i] = squashedRow(row, width)
	}
	return out
}

func squashedRow(row []cell, width int) []cell {
	last := len(row) - 1
	if last < width {
		return row
	}
	face := width - 2
	from := (len(row) - face) / 2
	out := make([]cell, 0, width)
	out = append(out, row[0])
	out = append(out, row[from:from+face]...)
	return append(out, row[last])
}

func (st *stage) drawTrophy(x, y int) {
	faceUp, width := flipAt(st.now)
	art := squashed(cardArt(st.theme, st.outcome.Flavour, faceUp), width)
	st.canvas.blit(x+(trophyCols-width)/2, y, art)
}
