package styles

var (
	BoxWidth      = boxWidth
	BoxHeight     = boxHeight
	PadHorizontal = padHorizontal
	PadVertical   = padVertical
	RenderBox     = renderBox
	CentreWrapped = centreWrapped
)

func ResetFigureCacheForTest() {
	figureCache.Clear()
}

func FigureCacheLenForTest() int {
	n := 0
	figureCache.Range(func(_, _ any) bool {
		n++
		return true
	})
	return n
}
