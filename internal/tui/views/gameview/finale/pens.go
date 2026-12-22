package finale

import (
	"image/color"

	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	"github.com/charmbracelet/x/ansi"
)

const fadeSteps = 3

type fade [fadeSteps]string

func (f fade) at(p float64) (string, bool) {
	if p <= 0 {
		return "", false
	}
	return f[min(int(p*fadeSteps), fadeSteps-1)], true
}

type pens struct {
	text, bold, muted, dim  string
	accent, heading, sheen  string
	border, floor, tip, you string
	success, failure, alarm string

	textFade, ringFade fade

	podium, fill  [3]string
	gone, goneInk string

	sparks []string
}

func fg(c color.Color) string {
	return ansi.Style{}.ForegroundColor(c).String()
}

func boldFg(c color.Color) string {
	return ansi.Style{}.Bold().ForegroundColor(c).String()
}

func filled(ink, paper color.Color) string {
	return ansi.Style{}.Bold().ForegroundColor(ink).BackgroundColor(paper).String()
}

func newPens(t *styles.Theme, f Flavour) pens {
	p := pens{
		text: fg(t.Text), bold: boldFg(t.Text), muted: fg(t.TextMuted), dim: fg(t.TextDim),
		accent: boldFg(t.Accent), heading: boldFg(t.Heading), sheen: boldFg(sheenColour(t)),
		border: fg(t.Border), floor: fg(t.BorderMuted), tip: boldFg(t.Accent), you: boldFg(t.Selection),
		success: boldFg(t.Success), failure: boldFg(t.Error), alarm: fg(t.Warning),
		gone: fg(t.TextDim), goneInk: filled(t.UnoInk, t.TextDim),
	}
	p.textFade = fade{fg(t.TextDim), fg(t.TextMuted), fg(t.Text)}
	p.ringFade = fade{fg(t.TextDim), fg(t.Heading), boldFg(t.Accent)}
	for i, c := range t.Placements {
		p.podium[i], p.fill[i] = fg(c), filled(t.UnoInk, c)
	}
	for _, c := range f.Inks(t) {
		p.sparks = append(p.sparks, boldFg(c))
	}
	return p
}

func sheenColour(t *styles.Theme) color.Color {
	if t.Dark {
		return t.Text
	}
	return t.Heading
}
