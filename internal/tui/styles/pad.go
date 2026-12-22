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
	lines := strings.Split(s, "\n")

	contentWidth := 0
	for _, line := range lines {
		contentWidth = max(contentWidth, lg.Width(line))
	}
	gap := width - contentWidth
	if gap <= 0 {
		return s
	}

	var b strings.Builder
	b.Grow(len(s) + len(lines)*(gap+1))

	for i, line := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		total := gap + max(0, contentWidth-lg.Width(line))

		left := leftPadding(total, pos)

		b.WriteString(spaces(left))
		b.WriteString(line)
		b.WriteString(spaces(total - left))
	}
	return b.String()
}

// Left and Right are lipgloss's own special cases, opposite to what the centre formula gives them.
func leftPadding(total int, pos lg.Position) int {
	switch pos {
	case lg.Left:
		return 0
	case lg.Right:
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
	contentHeight := strings.Count(s, "\n") + 1
	gap := height - contentHeight
	if gap <= 0 {
		return s
	}

	width := lg.Width(s)
	empty := spaces(width)

	var b strings.Builder
	b.Grow(len(s) + gap*(width+1))

	switch pos {
	case lg.Top:
		b.WriteString(s)
		for range gap {
			b.WriteByte('\n')
			b.WriteString(empty)
		}
	case lg.Bottom:
		for range gap {
			b.WriteString(empty)
			b.WriteByte('\n')
		}
		b.WriteString(s)
	default:
		split := int(math.Round(float64(gap) * float64(pos)))
		top := gap - split
		for range top {
			b.WriteString(empty)
			b.WriteByte('\n')
		}
		b.WriteString(s)
		for range gap - top {
			b.WriteByte('\n')
			b.WriteString(empty)
		}
	}
	return b.String()
}

func Place(width, height int, hPos, vPos lg.Position, s string) string {
	return padVertical(height, vPos, padHorizontal(width, hPos, s))
}

func Clamp(width, height int, s string) string {
	if width > 0 && lg.Width(s) > width {
		s = lg.NewStyle().MaxWidth(width).Render(s)
	}
	if height <= 0 {
		return s
	}
	lines := strings.Split(s, "\n")
	if len(lines) <= height {
		return s
	}
	return strings.Join(lines[len(lines)-height:], "\n")
}
