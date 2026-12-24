package finale

type borderCell struct {
	x, y  int
	glyph string
}

func (st *stage) drawBorder() {
	progress := borderBeat.progress(st.now)
	if progress == 0 {
		return
	}
	box := st.scene.box
	right := rightHalf(box)
	st.traceBorder(right, progress)
	st.traceBorder(mirrored(right, box), progress)
}

func (st *stage) traceBorder(path []borderCell, progress float64) {
	traced := path[:int(easeInOutCubic(progress)*float64(len(path)))]
	for i, c := range traced {
		pen := st.pens.border
		if i == len(traced)-1 && progress < 1 {
			pen = st.pens.accent
		}
		st.canvas.set(c.x, c.y, c.glyph, pen)
	}
}

func rightHalf(box rect) []borderCell {
	top, right, bottom, middle := box.y, box.x+box.w-1, box.y+box.h-1, box.x+box.w/2
	path := make([]borderCell, 0, box.w+box.h)
	for x := middle; x < right; x++ {
		path = append(path, borderCell{x, top, "─"})
	}
	path = append(path, borderCell{right, top, "╮"})
	for y := top + 1; y < bottom; y++ {
		path = append(path, borderCell{right, y, "│"})
	}
	path = append(path, borderCell{right, bottom, "╯"})
	for x := right - 1; x >= middle; x-- {
		path = append(path, borderCell{x, bottom, "─"})
	}
	return path
}

var mirrorGlyph = map[string]string{"─": "─", "│": "│", "╮": "╭", "╯": "╰"}

func mirrored(path []borderCell, box rect) []borderCell {
	out := make([]borderCell, 0, len(path))
	for _, c := range path {
		if x := 2*box.x + box.w - 1 - c.x; x != c.x {
			out = append(out, borderCell{x, c.y, mirrorGlyph[c.glyph]})
		}
	}
	return out
}
