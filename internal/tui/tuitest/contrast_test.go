package tuitest

import (
	"image/color"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLowContrastText_FlagsFaintAndPaleTextOnly(t *testing.T) {
	t.Parallel()
	white, ink := color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}, color.RGBA{R: 0x1a, G: 0x1a, B: 0x1a, A: 0xff}
	frame := "plain \x1b[2mfaint\x1b[22m ok\n\x1b[38;2;196;196;196mpale\x1b[m │ \x1b[1;38;2;95;95;95mdim\x1b[m\n" +
		"\x1b[38;2;255;255;255;48;2;180;30;30mink\x1b[m"

	assert.Equal(t, []string{`row 0 "faint" is faint`, `row 1 "pale" is 1.74:1`},
		LowContrastText(frame, white, ink))
}

func TestLowContrastText_ReadsPaletteColours(t *testing.T) {
	t.Parallel()
	white, black := color.White, color.Black
	assert.Len(t, LowContrastText("\x1b[37m>\x1b[m \x1b[38;5;252mcode\x1b[m \x1b[97mbright\x1b[m", white, black), 3)
	assert.Empty(t, LowContrastText("\x1b[30m>\x1b[m \x1b[38;5;236mcode\x1b[m \x1b[97;40mbright\x1b[m", white, black))
}

func TestClippedBoxRow(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		frame string
		want  int
	}{
		"a whole box":                        {"  ╭──╮  \n  ╰──╯  ", -1},
		"cards tucked under the last one":    {" ╭──╭──╭──╮ ", -1},
		"a second card one row further down": {" ╭──╮  │░░│ ", -1},
		"a box past the right edge":          {"      \n  ╭─────", 1},
		"the last of two cards cut":          {" ╭──╮ ╭──", 0},
		"card backs bleeding off the right":  {"               ╭────", -1},
	} {
		assert.Equal(t, tc.want, ClippedBoxRow(tc.frame), name)
	}
}

func TestVariationSelectorRow(t *testing.T) {
	t.Parallel()
	assert.Equal(t, -1, VariationSelectorRow("♥\n♠"))
	assert.Equal(t, 1, VariationSelectorRow("♥\n♥\ufe0e"))
	assert.Equal(t, 0, VariationSelectorRow("♥\ufe0f"))
}
