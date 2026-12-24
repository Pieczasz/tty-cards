package styles

import (
	"image/color"
	"strings"

	lg "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func renderBox(box lg.Style, width, height int, s string) string {
	box = box.Width(width).Height(height)
	top, right, bottom, left := box.GetPadding()
	inner := width - box.GetHorizontalBorderSize()
	rows := height - box.GetVerticalBorderSize()
	b := splitBlock(s)
	if needsLipgloss(s, b, inner-left-right) {
		return box.Render(s)
	}

	edge := box.GetBorderStyle()
	sides := boxSides{
		left:  borderPiece(firstRune(edge.Left), box.GetBorderLeftForeground()),
		right: borderPiece(firstRune(edge.Right), box.GetBorderRightForeground()),
		inner: inner,
	}
	total := max(top+len(b.lines)+bottom, rows)

	var sb strings.Builder
	sb.Grow(b.bytes + (total+2)*(inner+len(sides.left)+len(sides.right)+1) + 8*inner)
	sb.WriteString(borderPiece(horizontalEdge(edge.TopLeft, edge.Top, edge.TopRight, inner), box.GetBorderTopForeground()))
	sides.writeBlankRows(&sb, top)
	sides.writeContentRows(&sb, b, left)
	sides.writeBlankRows(&sb, total-top-len(b.lines))
	sb.WriteByte('\n')
	sb.WriteString(borderPiece(horizontalEdge(edge.BottomLeft, edge.Bottom, edge.BottomRight, inner), box.GetBorderBottomForeground()))
	return sb.String()
}

type boxSides struct {
	left, right string
	inner       int
}

func (e boxSides) writeBlankRows(sb *strings.Builder, n int) {
	for range n {
		sb.WriteByte('\n')
		sb.WriteString(e.left)
		sb.WriteString(spaces(e.inner))
		sb.WriteString(e.right)
	}
}

func (e boxSides) writeContentRows(sb *strings.Builder, b block, leftPad int) {
	for i, line := range b.lines {
		sb.WriteByte('\n')
		sb.WriteString(e.left)
		sb.WriteString(spaces(leftPad))
		sb.WriteString(line)
		sb.WriteString(spaces(e.inner - leftPad - b.widths[i]))
		sb.WriteString(e.right)
	}
}

// lipgloss wraps a line that is too wide and repeats an open colour on every row. Copied lines get neither.
func needsLipgloss(s string, b block, width int) bool {
	return width <= 0 || b.width > width || !closedLines(s)
}

func closedLines(s string) bool {
	for line := range strings.SplitSeq(s, "\n") {
		if !closedLine(line) {
			return false
		}
	}
	return true
}

func closedLine(line string) bool {
	open := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if c == ansi.ESC {
			params, n, ok := SGRAt(line[i:])
			if !ok {
				return false
			}
			open = params != "" && params != "0"
			i += n - 1
		} else if c < ' ' || c == ansi.DEL {
			return false
		}
	}
	return !open
}

func SGRAt(s string) (params string, n int, ok bool) {
	if !strings.HasPrefix(s, "\x1b[") {
		return "", 0, false
	}
	for i := 2; i < len(s); i++ {
		if s[i] == 'm' {
			return s[2:i], i + 1, true
		}
		if s[i] < '0' || s[i] > ';' {
			return "", 0, false
		}
	}
	return "", 0, false
}

func borderPiece(s string, fg color.Color) string {
	if _, none := fg.(lg.NoColor); none || fg == nil {
		return s
	}
	return ansi.Style{}.ForegroundColor(fg).Styled(s)
}

func firstRune(s string) string {
	if s == "" {
		return " "
	}
	for _, r := range s {
		return string(r)
	}
	return s
}

func horizontalEdge(leftCorner, middle, rightCorner string, inner int) string {
	return firstRune(leftCorner) + strings.Repeat(firstRune(middle), inner) + firstRune(rightCorner)
}
