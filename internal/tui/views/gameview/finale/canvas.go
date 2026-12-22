package finale

import (
	"strings"
	"unicode/utf8"

	"github.com/Pieczasz/tty-cards/internal/tui/components"

	"github.com/charmbracelet/x/ansi"
)

type cell struct {
	glyph string
	pen   string
}

type canvas struct {
	w, h  int
	cells []cell
}

func newCanvas(w, h int) *canvas {
	c := &canvas{w: max(w, 0), h: max(h, 0)}
	c.cells = make([]cell, c.w*c.h)
	return c
}

func (c *canvas) inside(x, y int) bool {
	return x >= 0 && y >= 0 && x < c.w && y < c.h
}

func (c *canvas) set(x, y int, glyph, pen string) {
	if c.inside(x, y) {
		c.cells[y*c.w+x] = cell{glyph: glyph, pen: pen}
	}
}

func (c *canvas) setIfBlank(x, y int, glyph, pen string) {
	if c.blank(x, y) {
		c.set(x, y, glyph, pen)
	}
}

func (c *canvas) blank(x, y int) bool {
	if !c.inside(x, y) {
		return false
	}
	cl := c.cells[y*c.w+x]
	return cl.pen == "" && (cl.glyph == "" || cl.glyph == " ")
}

func (c *canvas) text(x, y int, s, pen string) {
	for i, r := range []rune(s) {
		c.set(x+i, y, string(r), pen)
	}
}

func (c *canvas) centred(x, w, y int, s, pen string) {
	c.text(x+(w-len([]rune(s)))/2, y, s, pen)
}

func (c *canvas) blit(x, y int, rows [][]cell) {
	for dy, row := range rows {
		for dx, cl := range row {
			c.set(x+dx, y+dy, cl.glyph, cl.pen)
		}
	}
}

func (c *canvas) String() string {
	var sb strings.Builder
	sb.Grow(c.w*c.h*2 + c.h)
	for y := range c.h {
		if y > 0 {
			sb.WriteByte('\n')
		}
		c.writeRow(&sb, y)
	}
	return sb.String()
}

const resetPen = "\x1b[m"

func (c *canvas) writeRow(sb *strings.Builder, y int) {
	current, previous := "", ""
	for _, cl := range c.cells[y*c.w : (y+1)*c.w] {
		if cl.pen != current {
			if current != "" {
				sb.WriteString(resetPen)
			}
			sb.WriteString(cl.pen)
			current = cl.pen
		}
		if cl.glyph == "" || cl.glyph == " " {
			cl.glyph = components.BlankAfter(previous)
		}
		sb.WriteString(cl.glyph)
		previous = cl.glyph
	}
	if current != "" {
		sb.WriteString(resetPen)
	}
}

func parseStyled(s string) [][]cell {
	lines := strings.Split(s, "\n")
	rows := make([][]cell, 0, len(lines))
	for _, line := range lines {
		rows = append(rows, parseStyledLine(line))
	}
	return rows
}

func parseStyledLine(line string) []cell {
	var row []cell
	pen := ""
	for i := 0; i < len(line); {
		if seq, n, ok := sgrAt(line[i:]); ok {
			pen = nextPen(pen, seq)
			i += n
			continue
		}
		r, size := utf8.DecodeRuneInString(line[i:])
		i += size
		row = append(row, cell{glyph: string(r), pen: pen})
	}
	return row
}

func nextPen(pen, seq string) string {
	if seq == "\x1b[m" || seq == "\x1b[0m" {
		return ""
	}
	return pen + seq
}

func sgrAt(s string) (string, int, bool) {
	if len(s) < 3 || s[0] != ansi.ESC || s[1] != '[' {
		return "", 0, false
	}
	end := strings.IndexByte(s, 'm')
	if end < 0 || strings.Trim(s[2:end], "0123456789;:") != "" {
		return "", 0, false
	}
	return s[:end+1], end + 1, true
}
