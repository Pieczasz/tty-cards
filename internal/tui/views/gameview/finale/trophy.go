package finale

import (
	"strings"
	"sync"
	"time"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
)

const (
	flipLead   = 100 * time.Millisecond
	flipLength = 250 * time.Millisecond
)

var flipWidths = []int{7, 3, 3, 7}

type artKey struct {
	pack components.Pack
	card deck.Card
	back bool
	dark bool
}

var artCache sync.Map

func cardArt(t *styles.Theme, f Flavour, back bool) [][]cell {
	key := artKey{pack: f.Pack, card: f.Trophy, back: back, dark: t.Dark}
	if cached, ok := artCache.Load(key); ok {
		rows, _ := cached.([][]cell)
		return rows
	}
	rendered := components.RenderPackCard(t, f.Pack, f.Trophy, false)
	if back {
		rendered = components.FaceDownCard(t)
	}
	rows := dropBlankRows(parseStyled(rendered))
	artCache.Store(key, rows)
	return rows
}

func dropBlankRows(rows [][]cell) [][]cell {
	for len(rows) > 0 && blankRow(rows[0]) {
		rows = rows[1:]
	}
	return rows
}

func blankRow(row []cell) bool {
	for _, c := range row {
		if strings.TrimSpace(c.glyph) != "" {
			return false
		}
	}
	return true
}

func squash(rows [][]cell, width int) [][]cell {
	out := make([][]cell, len(rows))
	for i, row := range rows {
		if len(row) <= width {
			out[i] = row
			continue
		}
		from := (len(row) - width + 2) / 2
		squashed := append([]cell{row[0]}, row[from:from+width-2]...)
		out[i] = append(squashed, row[len(row)-1])
	}
	return out
}

func trophyFrame(tl timeline, t time.Duration) (back bool, width int) {
	flip := beat{tl.impact() - flipLead, flipLength}
	switch p := flip.progress(t); {
	case p <= 0:
		return true, trophyCols
	case p >= 1:
		return false, trophyCols
	default:
		step := min(int(p*float64(len(flipWidths))), len(flipWidths)-1)
		return step < len(flipWidths)/2, flipWidths[step]
	}
}

func drawTrophy(st *stage, x, y int) {
	back, width := trophyFrame(st.tl, st.t)
	rows := squash(cardArt(st.theme, st.tb.Flavour, back), width)
	st.c.blit(x+(trophyCols-width)/2, y, rows)
}
