package main

import (
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

const (
	blankCell    = " "
	wideCellTail = ""
	tabWidth     = 8

	modeInsert          = 4
	privateModeAutoWrap = 7
)

var privateModesSwitchingScreen = []int{47, 1047, 1049}

type screen struct {
	mu             sync.Mutex
	w, h           int
	cells          [][]string
	x, y           int
	wrapBeforeNext bool
	autoWrap       bool
	insert         bool
	scrollTop      int
	scrollBottom   int
	savedX, savedY int
	lastGlyph      string
	splitSequence  []byte
	parser         *ansi.Parser

	version uint64
	changed chan struct{}
}

func newScreen(w, h int) *screen {
	s := &screen{w: w, h: h, autoWrap: true, scrollBottom: h - 1, parser: ansi.NewParser(), changed: make(chan struct{})}
	s.parser.SetParamsSize(32)
	s.cells = make([][]string, h)
	for i := range s.cells {
		s.cells[i] = make([]string, w)
		fill(s.cells[i])
	}
	return s
}

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	unfinished := s.applyWholeSequences(slices.Concat(s.splitSequence, p))
	s.splitSequence = slices.Clone(unfinished)
	s.version++
	close(s.changed)
	s.changed = make(chan struct{})
	return len(p), nil
}

func (s *screen) applyWholeSequences(b []byte) (unfinished []byte) {
	for len(b) > 0 {
		if startsSplitRune(b) {
			break
		}
		seq, width, n, next := ansi.DecodeSequence(b, ansi.NormalState, s.parser)
		isSplitEscape := n == len(b) && next != ansi.NormalState
		if isSplitEscape {
			break
		}
		s.apply(seq, width)
		b = b[n:]
	}
	return b
}

func startsSplitRune(b []byte) bool {
	return b[0] >= 0xC0 && !utf8.FullRune(b)
}

func (s *screen) snapshot() (lines []string, version uint64, changed <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	lines = make([]string, s.h)
	for i, row := range s.cells {
		lines[i] = strings.Join(row, "")
	}
	return lines, s.version, s.changed
}

func (s *screen) apply(seq []byte, width int) {
	switch {
	case width > 0:
		s.print(string(seq), width)
	case len(seq) == 1:
		s.control(seq[0])
	case len(seq) > 1 && seq[0] == ansi.ESC && seq[1] == '[':
		s.csi(ansi.Cmd(s.parser.Command()))
	case len(seq) > 1 && seq[0] == ansi.ESC:
		s.esc(ansi.Cmd(s.parser.Command()).Final())
	}
}

func (s *screen) print(glyph string, width int) {
	if s.wrapBeforeNext && s.autoWrap {
		s.x = 0
		s.lineFeed()
	}
	s.wrapBeforeNext = false
	if s.x+width > s.w {
		return
	}
	s.putGlyph(glyph, width)
	s.lastGlyph = glyph
	s.x += width
	if s.x >= s.w {
		s.x = s.w - 1
		s.wrapBeforeNext = true
	}
}

func (s *screen) putGlyph(glyph string, width int) {
	row := s.cells[s.y]
	if s.insert {
		copy(row[s.x+width:], row[s.x:])
	}
	row[s.x] = glyph
	for i := 1; i < width; i++ {
		row[s.x+i] = wideCellTail
	}
}

func (s *screen) control(c byte) {
	switch c {
	case '\r':
		s.moveTo(0, s.y)
	case '\n', '\v', '\f':
		s.wrapBeforeNext = false
		s.lineFeed()
	case '\b':
		s.moveTo(s.x-1, s.y)
	case '\t':
		s.moveTo(tabStopsAhead(s.x, 1), s.y)
	}
}

func tabStopsAhead(x, stops int) int {
	return (x/tabWidth + stops) * tabWidth
}

func tabStopsBack(x, stops int) int {
	return max((x-1)/tabWidth-stops+1, 0) * tabWidth
}

func (s *screen) esc(final byte) {
	switch final {
	case 'M':
		s.reverseIndex()
	case 'D':
		s.lineFeed()
	case 'E':
		s.moveTo(0, s.y)
		s.lineFeed()
	case '7':
		s.saveCursor()
	case '8':
		s.restoreCursor()
	}
}

func (s *screen) saveCursor()    { s.savedX, s.savedY = s.x, s.y }
func (s *screen) restoreCursor() { s.moveTo(s.savedX, s.savedY) }

func (s *screen) reverseIndex() {
	if s.y == s.scrollTop {
		s.scroll(s.scrollTop, s.scrollBottom, -1)
		return
	}
	s.moveTo(s.x, s.y-1)
}

func (s *screen) lineFeed() {
	if s.y == s.scrollBottom {
		s.scroll(s.scrollTop, s.scrollBottom, 1)
		return
	}
	s.y = min(s.y+1, s.h-1)
}

func (s *screen) param(i, fallback int) int {
	v, _ := s.parser.Param(i, fallback)
	zeroMeansOne := fallback == 1
	if v == 0 && zeroMeansOne {
		return 1
	}
	return v
}

func (s *screen) csi(cmd ansi.Cmd) {
	if cmd.Prefix() == '?' {
		s.privateMode(cmd.Final())
		return
	}
	if s.cursorCSI(cmd.Final()) {
		return
	}
	s.editCSI(cmd.Final())
}

func (s *screen) privateMode(final byte) {
	on := final == 'h'
	if !on && final != 'l' {
		return
	}
	for _, p := range s.parser.Params() {
		mode := p.Param(0)
		switch {
		case mode == privateModeAutoWrap:
			s.autoWrap = on
		case slices.Contains(privateModesSwitchingScreen, mode):
			s.eraseRows(0, s.h)
		}
	}
}

func (s *screen) cursorCSI(final byte) bool {
	n := s.param(0, 1)
	return s.moveCursorBy(final, n) || s.placeCursor(final, n)
}

func (s *screen) moveCursorBy(final byte, n int) bool {
	switch final {
	case 'A':
		s.moveTo(s.x, s.y-n)
	case 'B', 'e':
		s.moveTo(s.x, s.y+n)
	case 'C', 'a':
		s.moveTo(s.x+n, s.y)
	case 'D':
		s.moveTo(s.x-n, s.y)
	case 'E':
		s.moveTo(0, s.y+n)
	case 'F':
		s.moveTo(0, s.y-n)
	case 'I':
		s.moveTo(tabStopsAhead(s.x, n), s.y)
	case 'Z':
		s.moveTo(tabStopsBack(s.x, n), s.y)
	default:
		return false
	}
	return true
}

func (s *screen) placeCursor(final byte, n int) bool {
	switch final {
	case 'G', '`':
		s.moveTo(n-1, s.y)
	case 'd':
		s.moveTo(s.x, n-1)
	case 'H', 'f':
		s.moveTo(s.param(1, 1)-1, n-1)
	case 's':
		s.saveCursor()
	case 'u':
		s.restoreCursor()
	default:
		return false
	}
	return true
}

func (s *screen) editCSI(final byte) {
	n := s.param(0, 1)
	switch final {
	case 'J':
		s.eraseDisplay(s.param(0, 0))
	case 'K':
		s.eraseLine(s.param(0, 0))
	case 'X', '@', 'P', 'b':
		s.charCSI(final, n)
	case 'L', 'M', 'S', 'T':
		s.lineCSI(final, n)
	case 'r':
		s.scrollTop, s.scrollBottom = s.param(0, 1)-1, min(s.param(1, s.h), s.h)-1
		s.moveTo(0, 0)
	case 'h', 'l':
		if s.param(0, 0) == modeInsert {
			s.insert = final == 'h'
		}
	}
}

func (s *screen) charCSI(final byte, n int) {
	row := s.cells[s.y]
	n = min(n, s.w-s.x)
	switch final {
	case 'X':
		fill(row[s.x : s.x+n])
	case '@':
		copy(row[s.x+n:], row[s.x:])
		fill(row[s.x : s.x+n])
	case 'P':
		copy(row[s.x:], row[s.x+n:])
		fill(row[s.w-n:])
	case 'b':
		for range n {
			s.print(s.lastGlyph, max(ansi.StringWidth(s.lastGlyph), 1))
		}
	}
}

func (s *screen) lineCSI(final byte, n int) {
	inRegion := s.y >= s.scrollTop && s.y <= s.scrollBottom
	switch {
	case final == 'L' && inRegion:
		s.scroll(s.y, s.scrollBottom, -n)
	case final == 'M' && inRegion:
		s.scroll(s.y, s.scrollBottom, n)
	case final == 'S':
		s.scroll(s.scrollTop, s.scrollBottom, n)
	case final == 'T':
		s.scroll(s.scrollTop, s.scrollBottom, -n)
	}
}

func (s *screen) moveTo(x, y int) {
	s.wrapBeforeNext = false
	s.x = max(min(x, s.w-1), 0)
	s.y = max(min(y, s.h-1), 0)
}

func (s *screen) eraseDisplay(mode int) {
	switch mode {
	case 0:
		s.eraseLine(0)
		s.eraseRows(s.y+1, s.h)
	case 1:
		s.eraseLine(1)
		s.eraseRows(0, s.y)
	case 2, 3:
		s.eraseRows(0, s.h)
	}
}

func (s *screen) eraseLine(mode int) {
	row := s.cells[s.y]
	switch mode {
	case 0:
		fill(row[s.x:])
	case 1:
		fill(row[:s.x+1])
	case 2:
		fill(row)
	}
}

func (s *screen) eraseRows(from, to int) {
	for y := max(from, 0); y < min(to, s.h); y++ {
		fill(s.cells[y])
	}
}

func (s *screen) scroll(top, bottom, linesUp int) {
	if top < 0 || bottom >= s.h || top > bottom {
		return
	}
	span := bottom - top + 1
	for range min(max(linesUp, -linesUp), span) {
		if linesUp > 0 {
			s.scrollUpOneLine(top, bottom)
		} else {
			s.scrollDownOneLine(top, bottom)
		}
	}
}

func (s *screen) scrollUpOneLine(top, bottom int) {
	recycled := s.cells[top]
	copy(s.cells[top:bottom], s.cells[top+1:bottom+1])
	fill(recycled)
	s.cells[bottom] = recycled
}

func (s *screen) scrollDownOneLine(top, bottom int) {
	recycled := s.cells[bottom]
	copy(s.cells[top+1:bottom+1], s.cells[top:bottom])
	fill(recycled)
	s.cells[top] = recycled
}

func fill(cells []string) {
	for i := range cells {
		cells[i] = blankCell
	}
}
