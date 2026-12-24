package finale

import "github.com/Pieczasz/tty-cards/internal/tui/styles"

type textLine struct {
	text string
	pen  func(pens) string
}

func (o outcome) lead() textLine {
	return textLine{text: o.leadLine(), pen: func(p pens) string { return p.bold }}
}

func (o outcome) notes() []textLine {
	var notes []textLine
	if text := o.viewerLine(); text != "" {
		notes = append(notes, textLine{text: text, pen: func(p pens) string { return p.muted }})
	}
	if text := o.leaverLine(); text != "" {
		notes = append(notes, textLine{text: text, pen: func(p pens) string { return p.warning }})
	}
	return notes
}

func subtitle(lines []textLine, maxLines, width int) []textLine {
	if len(lines) > maxLines {
		lines = []textLine{joined(lines, width)}
	}
	fitted := make([]textLine, len(lines))
	for i, l := range lines {
		fitted[i] = textLine{text: styles.Truncate(l.text, width), pen: l.pen}
	}
	return fitted
}

func joined(lines []textLine, width int) textLine {
	all := lines[0]
	for _, l := range lines[1:] {
		if longer := all.text + " · " + l.text; styles.Width(longer) <= width {
			all.text = longer
		}
	}
	return all
}

func (st *stage) drawLines() {
	inner := st.scene.inner
	for i, l := range st.scene.lines {
		if pen, visible := st.pens.fadeIn(l.pen(st.pens), subtitleBeat.progress(st.now)); visible {
			st.canvas.centred(inner.x, inner.w, st.scene.linesY+i, l.text, pen)
		}
	}
}
