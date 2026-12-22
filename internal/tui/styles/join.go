package styles

import (
	"math"
	"strings"

	lg "charm.land/lipgloss/v2"
)

// The joins, pads and box are byte-for-byte lipgloss: its own were two thirds of frame CPU at 1000 sessions.
func JoinVertical(pos lg.Position, strs ...string) string {
	switch len(strs) {
	case 0:
		return ""
	case 1:
		return strs[0]
	}

	blocks := make([]block, len(strs))
	widest, size, lines := 0, 0, 0
	for i, s := range strs {
		blocks[i] = splitBlock(s)
		widest = max(widest, blocks[i].width)
		size += blocks[i].bytes
		lines += len(blocks[i].lines)
	}

	var sb strings.Builder
	sb.Grow(size + lines*(widest+1))
	for i, b := range blocks {
		for j, line := range b.lines {
			if i > 0 || j > 0 {
				sb.WriteByte('\n')
			}
			writeAligned(&sb, line, widest-b.widths[j], pos)
		}
	}
	return sb.String()
}

func writeAligned(sb *strings.Builder, line string, gap int, pos lg.Position) {
	left := int(math.Round(float64(gap) * positionValue(pos)))
	sb.WriteString(spaces(left))
	sb.WriteString(line)
	sb.WriteString(spaces(gap - left))
}

func JoinHorizontal(pos lg.Position, strs ...string) string {
	switch len(strs) {
	case 0:
		return ""
	case 1:
		return strs[0]
	}

	blocks := make([]block, len(strs))
	maxHeight, size, rowWidth := 0, 0, 0
	for i, s := range strs {
		blocks[i] = splitBlock(s)
		maxHeight = max(maxHeight, len(blocks[i].lines))
		size += blocks[i].bytes
		rowWidth += blocks[i].width
	}

	var sb strings.Builder
	sb.Grow(size + maxHeight*(rowWidth+1))
	for row := range maxHeight {
		for i := range blocks {
			line, width := blocks[i].lineAt(row, maxHeight, pos)
			sb.WriteString(line)
			sb.WriteString(spaces(blocks[i].width - width))
		}
		if row < maxHeight-1 {
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}

type block struct {
	lines  []string
	widths []int
	width  int
	bytes  int
}

func splitBlock(s string) block {
	if strings.Contains(s, "\t") {
		s = strings.ReplaceAll(s, "\t", "    ")
	}
	if strings.Contains(s, "\r\n") {
		s = strings.ReplaceAll(s, "\r\n", "\n")
	}
	b := block{lines: strings.Split(s, "\n"), bytes: len(s)}
	b.widths = make([]int, len(b.lines))
	for i, line := range b.lines {
		b.widths[i] = lineWidth(line)
		b.width = max(b.width, b.widths[i])
	}
	return b
}

func (b block) lineAt(row, height int, pos lg.Position) (string, int) {
	extra := height - len(b.lines)
	var above int
	switch pos {
	case lg.Top:
		above = 0
	case lg.Bottom:
		above = extra
	default:
		top := extra - int(math.Round(float64(extra)*positionValue(pos)))
		above = extra - top
	}
	i := row - above
	if i < 0 || i >= len(b.lines) {
		return "", 0
	}
	return b.lines[i], b.widths[i]
}

func positionValue(pos lg.Position) float64 {
	return math.Min(1, math.Max(0, float64(pos)))
}

func MarginTop(n int, s string) string {
	return surround(s, max(n, 0), 0, 0)
}

func MarginBottom(n int, s string) string {
	return surround(s, 0, max(n, 0), 0)
}

func PadSides(n int, s string) string {
	return surround(s, 0, 0, max(n, 0))
}

func surround(s string, above, below, sides int) string {
	b := splitBlock(s)
	width := b.width + 2*sides
	var sb strings.Builder
	sb.Grow(b.bytes + (above+len(b.lines)+below)*(width+1))
	for range above {
		sb.WriteString(spaces(width))
		sb.WriteByte('\n')
	}
	for i, line := range b.lines {
		if i > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(spaces(sides))
		sb.WriteString(line)
		sb.WriteString(spaces(b.width - b.widths[i] + sides))
	}
	for range below {
		sb.WriteByte('\n')
		sb.WriteString(spaces(width))
	}
	return sb.String()
}
