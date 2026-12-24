package components

const (
	KeyEsc       = "esc"
	KeyEnter     = "enter"
	KeySpace     = "space"
	KeyBackspace = "backspace"
	KeyQuit      = "ctrl+c"
	KeyUp        = "up"
	KeyDown      = "down"
	KeyLeft      = "left"
	KeyRight     = "right"
	KeyPageUp    = "pgup"
	KeyPageDown  = "pgdown"
)

func ArrowStep(key string) (dx, dy int, ok bool) {
	switch key {
	case KeyLeft, "h":
		return -1, 0, true
	case KeyRight, "l":
		return 1, 0, true
	case KeyUp, "k":
		return 0, -1, true
	case KeyDown, "j":
		return 0, 1, true
	}
	return 0, 0, false
}

func IsYes(key string) bool {
	return key == "y" || key == "Y"
}
