package gameview

import (
	"image/color"
	"slices"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
)

type Choice struct {
	Label string
	Suit  deck.Suit
	Tone  func(*styles.Theme) color.Color
}

type ChoicePicker struct {
	Title   string
	Choices []Choice
	Open    bool
	Cursor  int
}

func (p *ChoicePicker) Show() {
	p.Open, p.Cursor = true, 0
}

func (p *ChoicePicker) Step(dx, dy int) bool {
	if !p.Open {
		return false
	}
	p.Cursor = components.GridStep(p.Cursor, len(p.Choices), dx, dy)
	return true
}

func (p *ChoicePicker) Pick() (deck.Suit, bool) {
	if p.Cursor < 0 || p.Cursor >= len(p.Choices) {
		return deck.NoSuit, false
	}
	p.Open = false
	return p.Choices[p.Cursor].Suit, true
}

func (p *ChoicePicker) Lookup(suit deck.Suit) (Choice, bool) {
	i := slices.IndexFunc(p.Choices, func(c Choice) bool { return c.Suit == suit })
	if i < 0 {
		return Choice{}, false
	}
	return p.Choices[i], true
}

func (p *ChoicePicker) Render(t *styles.Theme) string {
	if !p.Open {
		return ""
	}
	labels := make([]string, len(p.Choices))
	for i, c := range p.Choices {
		labels[i] = c.Label
	}
	return components.GridPicker{Title: p.Title, Labels: labels, Colors: p.cellTones(t), Cursor: p.Cursor}.Render(t)
}

func (p *ChoicePicker) cellTones(t *styles.Theme) []color.Color {
	var tones []color.Color
	for i, c := range p.Choices {
		if c.Tone == nil {
			continue
		}
		for untoned := len(tones); untoned < i; untoned++ {
			tones = append(tones, t.TextMuted)
		}
		tones = append(tones, c.Tone(t))
	}
	return tones
}
