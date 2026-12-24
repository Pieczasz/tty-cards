package router

import "github.com/Pieczasz/tty-cards/internal/tui/styles"

type Terminal struct {
	Width  int
	Height int
	Theme  *styles.Theme
}

func (t Terminal) Palette() *styles.Theme {
	return styles.Or(t.Theme)
}
