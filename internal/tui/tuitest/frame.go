package tuitest

import (
	"strings"

	lg "charm.land/lipgloss/v2"
)

type Frame struct {
	Top, Bottom, Left, Right int
	FirstRow, LastRow        int
	Whole                    bool
}

func OuterFrame(screen string) Frame {
	lines := strings.Split(StripANSI(screen), "\n")
	f := Frame{Top: -1, Bottom: -1, FirstRow: -1, LastRow: -1}
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if f.Top < 0 {
			f.Top, f.Left, f.Right = i, indentOf(line), lg.Width(strings.TrimRight(line, " "))-1
		}
		f.Bottom = i
	}
	if f.Top < 0 {
		return f
	}
	f.Whole = f.edged(lines[f.Top], "╭", "╮") && f.edged(lines[f.Bottom], "╰", "╯")
	for i := f.Top + 1; i < f.Bottom; i++ {
		f.Whole = f.Whole && f.edged(lines[i], "│", "│")
		if strings.Trim(lines[i], " │") == "" {
			continue
		}
		if f.FirstRow < 0 {
			f.FirstRow = i
		}
		f.LastRow = i
	}
	return f
}

func (f Frame) edged(line, left, right string) bool {
	line = strings.TrimRight(line, " ")
	return indentOf(line) == f.Left && lg.Width(line)-1 == f.Right &&
		strings.HasPrefix(strings.TrimLeft(line, " "), left) && strings.HasSuffix(line, right)
}

func indentOf(line string) int {
	return lg.Width(line) - lg.Width(strings.TrimLeft(line, " "))
}

func LooseSuitRow(frame string) int {
	for i, line := range strings.Split(StripANSI(frame), "\n") {
		for _, suit := range []string{"♥", "♦", "♣", "♠"} {
			if strings.Contains(line, suit+" ") {
				return i
			}
		}
	}
	return -1
}
