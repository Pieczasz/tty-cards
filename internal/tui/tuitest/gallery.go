package tuitest

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	lg "charm.land/lipgloss/v2"
)

const GalleryEnv = "TUI_GALLERY_DIR"

var GallerySizes = []Size{
	{Name: "minimum", Width: styles.MinWidth, Height: styles.MinHeight},
	{Name: "stock", Width: 80, Height: 24},
	{Name: "large", Width: 120, Height: 40},
	{Name: "huge", Width: 200, Height: 60},
}

var GalleryThemes = map[string]*styles.Theme{
	"dark":  styles.NewTheme(true),
	"light": styles.NewTheme(false),
}

type Terminal struct {
	Background, Foreground color.Color
}

var GalleryTerminals = map[string]Terminal{
	"dark":  {Background: color.RGBA{R: 0x1e, G: 0x1e, B: 0x1e, A: 0xff}, Foreground: color.RGBA{R: 0xc4, G: 0xc4, B: 0xc4, A: 0xff}},
	"light": {Background: color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}, Foreground: color.RGBA{R: 0x1a, G: 0x1a, B: 0x1a, A: 0xff}},
}

var WorstNames = []string{
	"WWWWWWWWWWWWWWWW", "bob", "carol_the_great_", "dave", "erin", "frank_1999",
	"grace", "heidi_h", "ivan_ivanovich_i", "judy",
}

func GalleryPlayers(n int) []*game.Player {
	players := make([]*game.Player, n)
	for i := range players {
		players[i] = &game.Player{ID: "seat" + strconv.Itoa(i+1), Name: WorstNames[i%len(WorstNames)]}
	}
	return players
}

type Gallery struct {
	dir string
}

func OpenGallery(t *testing.T) Gallery {
	t.Helper()
	dir := os.Getenv(GalleryEnv)
	if dir == "" {
		t.Skip("set " + GalleryEnv + " to a directory to write every screen there")
	}
	return Gallery{dir: dir}
}

type Render func(theme *styles.Theme, width, height int) string

func (g Gallery) Shoot(t *testing.T, group, state string, render Render) {
	t.Helper()
	for themeName, theme := range GalleryThemes {
		for _, size := range GallerySizes {
			frame := render(theme, size.Width, size.Height)
			for _, p := range frameProblems(frame, size, GalleryTerminals[themeName]) {
				t.Errorf("%s/%s %s %dx%d: %s", group, state, themeName, size.Width, size.Height, p)
			}
			g.write(t, group, state, themeName, size, frame)
		}
	}
}

func frameProblems(frame string, size Size, term Terminal) []string {
	var problems []string
	if w, h := lg.Size(frame); w > size.Width || h > size.Height {
		problems = append(problems, fmt.Sprintf("the frame is %dx%d", w, h))
	}
	if row := VariationSelectorRow(frame); row >= 0 {
		problems = append(problems, fmt.Sprintf("row %d has a variation selector", row))
	}
	if row := LooseSuitRow(frame); row >= 0 {
		problems = append(problems, fmt.Sprintf("row %d has a suit before a plain space", row))
	}
	if row := ClippedBoxRow(frame); row >= 0 {
		problems = append(problems, fmt.Sprintf("a box is cut off at row %d", row))
	}
	return append(problems, LowContrastText(frame, term.Background, term.Foreground)...)
}

func (g Gallery) write(t *testing.T, group, state, theme string, size Size, frame string) {
	t.Helper()
	dir := filepath.Join(g.dir, group, state)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("gallery: %v", err)
	}
	name := filepath.Join(dir, theme+"-"+sizeName(size)+".ansi")
	if err := os.WriteFile(name, []byte(frame), 0o600); err != nil {
		t.Fatalf("gallery: %v", err)
	}
}

func sizeName(s Size) string {
	return strconv.Itoa(s.Width) + "x" + strconv.Itoa(s.Height)
}

func ClippedBoxRow(frame string) int {
	for i, line := range strings.Split(StripANSI(frame), "\n") {
		trimmed := strings.TrimSpace(line)
		if startsInTheRightHalf(line) {
			continue
		}
		if cutOff(trimmed, "╭", "╮") || cutOff(trimmed, "╰", "╯") {
			return i
		}
	}
	return -1
}

func cutOff(line, opening, closing string) bool {
	last := strings.LastIndex(line, opening)
	return strings.HasPrefix(line, opening) && !strings.Contains(line[last:], closing)
}

func startsInTheRightHalf(line string) bool {
	return lg.Width(strings.TrimRight(line, " ")) > 2*lg.Width(strings.TrimLeft(line, " "))
}

func VariationSelectorRow(frame string) int {
	for i, line := range strings.Split(frame, "\n") {
		if strings.ContainsAny(line, "\ufe0e\ufe0f") {
			return i
		}
	}
	return -1
}
