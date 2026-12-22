package tuitest

import (
	"fmt"
	"image/color"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

const MinTextContrast = 4.5

type ink struct {
	fg, bg color.Color
	faint  bool
}

func (k *ink) apply(params []int) {
	for i := 0; i < len(params); i++ {
		switch p := params[i]; p {
		case 0:
			*k = ink{}
		case 2:
			k.faint = true
		case 22:
			k.faint = false
		case 38, 48:
			c, used := extendedColor(params[i+1:])
			k.paint(p == 38, c)
			i += used
		default:
			k.applyBasic(p)
		}
	}
}

func (k *ink) applyBasic(p int) {
	switch {
	case p == 39 || p == 49:
		k.paint(p == 39, nil)
	case p >= 30 && p <= 37:
		k.paint(true, paletteColor(p-30))
	case p >= 40 && p <= 47:
		k.paint(false, paletteColor(p-40))
	case p >= 90 && p <= 97:
		k.paint(true, paletteColor(p-90+8))
	case p >= 100 && p <= 107:
		k.paint(false, paletteColor(p-100+8))
	}
}

func (k *ink) paint(foreground bool, c color.Color) {
	if foreground {
		k.fg = c
		return
	}
	k.bg = c
}

func extendedColor(params []int) (color.Color, int) {
	switch {
	case len(params) >= 4 && params[0] == 2:
		return color.RGBA{R: clampByte(params[1]), G: clampByte(params[2]), B: clampByte(params[3]), A: 0xff}, 4
	case len(params) >= 2 && params[0] == 5:
		return paletteColor(params[1]), 2
	default:
		return nil, 0
	}
}

func paletteColor(n int) color.Color {
	return ansi.IndexedColor(clampByte(n))
}

func clampByte(n int) uint8 {
	return uint8(min(max(n, 0), math.MaxUint8))
}

type textRun struct {
	row   int
	text  strings.Builder
	ink   ink
	ratio float64
}

type contrastScan struct {
	terminal Terminal
	ink      ink
	row      int
	run      *textRun
	problems []string
}

func LowContrastText(frame string, background, foreground color.Color) []string {
	s := contrastScan{terminal: Terminal{Background: background, Foreground: foreground}}
	for i := 0; i < len(frame); {
		i += s.step(frame[i:])
	}
	s.flush()
	return s.problems
}

func (s *contrastScan) step(rest string) int {
	if strings.HasPrefix(rest, "\x1b[") {
		return s.sequence(rest)
	}
	r, size := utf8.DecodeRuneInString(rest)
	switch {
	case r == '\n':
		s.flush()
		s.row++
	case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '>':
		s.letter(r)
	default:
		s.flush()
	}
	return size
}

func (s *contrastScan) sequence(rest string) int {
	end := strings.IndexFunc(rest[2:], func(r rune) bool { return r >= '@' && r <= '~' })
	if end < 0 {
		return len(rest)
	}
	if rest[2+end] == 'm' {
		s.ink.apply(sgrParams(rest[2 : 2+end]))
	}
	return 3 + end
}

func (s *contrastScan) letter(r rune) {
	if s.run != nil && s.run.ink != s.ink {
		s.flush()
	}
	if s.run == nil {
		fg, bg := orDefault(s.ink.fg, s.terminal.Foreground), orDefault(s.ink.bg, s.terminal.Background)
		s.run = &textRun{row: s.row, ink: s.ink, ratio: ContrastRatio(fg, bg)}
	}
	s.run.text.WriteRune(r)
}

func (s *contrastScan) flush() {
	if s.run != nil && (s.run.ink.faint || s.run.ratio < MinTextContrast) {
		s.problems = append(s.problems, s.run.describe())
	}
	s.run = nil
}

func (r *textRun) describe() string {
	why := fmt.Sprintf("%.2f:1", r.ratio)
	if r.ink.faint {
		why = "faint"
	}
	return fmt.Sprintf("row %d %q is %s", r.row, r.text.String(), why)
}

func sgrParams(s string) []int {
	if s == "" {
		return []int{0}
	}
	fields := strings.Split(s, ";")
	params := make([]int, 0, len(fields))
	for _, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil {
			n = -1
		}
		params = append(params, n)
	}
	return params
}

func orDefault(c, fallback color.Color) color.Color {
	if c == nil {
		return fallback
	}
	return c
}

func ContrastRatio(a, b color.Color) float64 {
	la, lb := luminance(a), luminance(b)
	return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
}

func luminance(c color.Color) float64 {
	r, g, b, _ := c.RGBA()
	return 0.2126*channel(r) + 0.7152*channel(g) + 0.0722*channel(b)
}

func channel(v uint32) float64 {
	s := float64(v) / 0xffff
	if s <= 0.03928 {
		return s / 12.92
	}
	return math.Pow((s+0.055)/1.055, 2.4)
}
