// Package tuitest holds the helpers the TUI test suites share.
package tuitest

import (
	"strings"
	"unicode/utf8"

	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

var namedKeys = map[string]rune{
	"esc":       tea.KeyEscape,
	"enter":     tea.KeyEnter,
	"backspace": tea.KeyBackspace,
	"tab":       tea.KeyTab,
	"up":        tea.KeyUp,
	"down":      tea.KeyDown,
	"left":      tea.KeyLeft,
	"right":     tea.KeyRight,
	"pgup":      tea.KeyPgUp,
	"pgdown":    tea.KeyPgDown,
}

func Key(s string) tea.KeyPressMsg {
	if code, ok := namedKeys[s]; ok {
		return tea.KeyPressMsg{Code: code}
	}
	if s == "space" {
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	}
	if letter, ok := strings.CutPrefix(s, "ctrl+"); ok {
		r, _ := utf8.DecodeRuneInString(letter)
		return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl}
	}
	r, _ := utf8.DecodeRuneInString(s)
	return tea.KeyPressMsg{Code: r, Text: s}
}

func StripANSI(s string) string {
	return ansi.Strip(s)
}

type Size struct {
	Name          string
	Width, Height int
}

var FitSizes = []Size{
	{Name: "the declared minimum", Width: styles.MinWidth, Height: styles.MinHeight},
	{Name: "a stock terminal", Width: 80, Height: 24},
	{Name: "a roomy terminal", Width: 100, Height: 30},
	{Name: "a large terminal", Width: 120, Height: 40},
	{Name: "a tall terminal", Width: 120, Height: 50},
}
