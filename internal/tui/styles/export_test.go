package styles

var (
	BoxWidth      = boxWidth
	BoxHeight     = boxHeight
	PadHorizontal = padHorizontal
	PadVertical   = padVertical
	RenderBox     = renderBox
)

func ResetFigureCacheForTest() {
	figures.Clear()
}

func FigureCacheLenForTest() int {
	return figures.Len()
}
