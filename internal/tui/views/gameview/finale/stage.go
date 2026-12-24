package finale

import (
	"time"

	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
)

var (
	skipHints     = []styles.Hint{{Key: "any key", Label: "skip"}}
	continueHints = []styles.Hint{{Key: components.KeyEnter, Label: "continue"}}
)

type stage struct {
	Model
	canvas *canvas
	now    time.Duration
}

func (st *stage) render() string {
	st.drawBanner()
	st.drawLines()
	hasPodium := len(st.scene.podium.columns) > 0
	if hasPodium {
		st.drawPodium()
	}
	st.drawRest()
	st.drawBorder()
	st.drawFooter()
	if hasPodium {
		st.drawRing()
		st.drawSparks()
	}
	st.drawConfetti()
	return st.canvas.String()
}

func (st *stage) drawFooter() {
	hints := skipHints
	switch {
	case st.Done():
		hints = continueHints
	case !st.skippable():
		return
	}
	inner := st.scene.inner
	bar := parseStyled(st.theme.KeyBar(inner.w, hints...))
	st.canvas.blit(inner.x+(inner.w-len(bar[0]))/2, inner.y+inner.h-1, bar)
}
