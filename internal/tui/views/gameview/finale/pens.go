package finale

import (
	"image/color"

	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	"github.com/charmbracelet/x/ansi"
)

type fade [3]string

func (f fade) at(progress float64) (pen string, visible bool) {
	if progress <= 0 {
		return "", false
	}
	step := int(progress * float64(len(f)))
	return f[min(step, len(f)-1)], true
}

type columnPens struct {
	edge, fill string
}

type pens struct {
	text, bold, muted, dim string
	you, warning           string
	accent, heading, sheen string
	border, floor          string

	ring      fade
	podium    [podiumSlots]columnPens
	left      columnPens
	particles []string
}

func newPens(t *styles.Theme, f Flavour) pens {
	p := pens{
		text: fg(t.Text), bold: boldFg(t.Text), muted: fg(t.TextMuted), dim: fg(t.TextDim),
		you: boldFg(t.Selection), warning: fg(t.Warning),
		accent: boldFg(t.Accent), heading: boldFg(t.Heading), sheen: boldFg(sheenColour(t)),
		border: fg(t.Border), floor: fg(t.BorderMuted),
	}
	p.ring = fade{p.dim, fg(t.Heading), p.accent}
	p.left = columnPens{edge: p.dim, fill: filled(t.UnoInk, t.TextDim)}
	for i, c := range t.Placements {
		p.podium[i] = columnPens{edge: fg(c), fill: filled(t.UnoInk, c)}
	}
	for _, c := range f.Inks(t) {
		p.particles = append(p.particles, boldFg(c))
	}
	return p
}

func (p pens) fadeIn(final string, progress float64) (pen string, visible bool) {
	return fade{p.dim, p.muted, final}.at(progress)
}

func (p pens) nameOf(s standing, anyoneElse string) string {
	switch {
	case s.Left:
		return p.dim
	case s.viewer:
		return p.you
	}
	return anyoneElse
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

func sheenColour(t *styles.Theme) color.Color {
	if t.Dark {
		return t.Text
	}
	return t.Heading
}
