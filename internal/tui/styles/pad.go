package styles

import (
	"math"
	"strings"

	lg "charm.land/lipgloss/v2"
)

func PadCenter(width int, s string) string {
	return padHorizontal(width, lg.Center, s)
}

func padHorizontal(width int, pos lg.Position, s string) string {
	b := splitBlock(s)
	if b.width >= width {
		return s
	}

	var sb strings.Builder
	sb.Grow(b.bytes + len(b.lines)*(width-b.width+1))
	for i, line := range b.lines {
		if i > 0 {
			sb.WriteByte('\n')
		}
		short := width - b.widths[i]
		left := paddingBefore(short, pos)
		sb.WriteString(spaces(left))
		sb.WriteString(line)
		sb.WriteString(spaces(short - left))
	}
	return sb.String()
}

// The two ends are lipgloss's own special cases, opposite to what the centre formula gives them.
func paddingBefore(total int, pos lg.Position) int {
	switch pos {
	case lg.Left: // and lg.Top
		return 0
	case lg.Right: // and lg.Bottom
		return total
	default:
		return total - int(math.Round(float64(total)*float64(pos)))
	}
}

const padCacheWidth = 512

var padCache = strings.Repeat(" ", padCacheWidth)

func spaces(n int) string {
	if n <= 0 {
		return ""
	}
	if n <= padCacheWidth {
		return padCache[:n]
	}
	return strings.Repeat(" ", n)
}

func padVertical(height int, pos lg.Position, s string) string {
	gap := height - strings.Count(s, "\n") - 1
	if gap <= 0 {
		return s
	}
	empty := spaces(Width(s))
	above := paddingBefore(gap, pos)

	var b strings.Builder
	b.Grow(len(s) + gap*(len(empty)+1))
	for range above {
		b.WriteString(empty)
		b.WriteByte('\n')
	}
	b.WriteString(s)
	for range gap - above {
		b.WriteByte('\n')
		b.WriteString(empty)
	}
	return b.String()
}

func Place(width, height int, hPos, vPos lg.Position, s string) string {
	return padVertical(height, vPos, padHorizontal(width, hPos, s))
}

const Unlimited = 0

func Clamp(width, height int, s string) string {
	if width > Unlimited && Width(s) > width {
		s = lg.NewStyle().MaxWidth(width).Render(s)
	}
	if height > Unlimited {
		s = bottomRows(height, s)
	}
	return s
}

func bottomRows(n int, s string) string {
	lines := strings.Split(s, "\n")
	if len(lines) <= n {
		return s
	}
	return strings.Join(lines[len(lines)-n:], "\n")
}
