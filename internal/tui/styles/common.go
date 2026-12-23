package styles

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	lg "charm.land/lipgloss/v2"
	"github.com/common-nighthawk/go-figure"
)

const (
	maxBoxWidth  = 120
	maxBoxHeight = 40

	screenMarginX = 4
	screenMarginY = 2
	boxChromeX    = 6
	boxChromeY    = 4

	titleShareOfBox = 5
)

const (
	MinWidth  = 64
	MinHeight = 20
)

func TooSmall(screenWidth, screenHeight int) bool {
	sizeNotYetReported := screenWidth <= 0 || screenHeight <= 0
	return !sizeNotYetReported && (screenWidth < MinWidth || screenHeight < MinHeight)
}

func (t *Theme) RenderTooSmall(screenWidth, screenHeight int) string {
	msg := JoinVertical(lg.Center,
		t.Accented.Render("Terminal too small"),
		"",
		t.Muted.Render(fmt.Sprintf("need %d x %d", MinWidth, MinHeight)),
		t.Muted.Render(fmt.Sprintf("have %d x %d", screenWidth, screenHeight)),
	)
	return lg.Place(max(screenWidth, 1), max(screenHeight, 1), lg.Center, lg.Center, msg)
}

func boxWidth(screenWidth int) int {
	return max(min(screenWidth-screenMarginX, maxBoxWidth), 0)
}

func boxHeight(screenHeight int) int {
	return max(min(screenHeight-screenMarginY, maxBoxHeight), 0)
}

func BoxSize(screenWidth, screenHeight int) (width, height int) {
	return boxWidth(screenWidth), boxHeight(screenHeight)
}

func innerHeight(screenHeight int) int {
	return max(boxHeight(screenHeight)-boxChromeY, 0)
}

func InnerWidth(screenWidth int) int {
	return max(boxWidth(screenWidth)-boxChromeX, 0)
}

const opticalPadding = 2

func layoutHeights(screenWidth, screenHeight int, header, footer string) (
	wrappedHeader, wrappedFooter string, hContent int,
) {
	width := InnerWidth(screenWidth)

	// go-figure's trailing newlines inflate lg.Height, and so does measuring before wrapping.
	wrappedHeader = CentreWrapped(width, strings.TrimRight(header, "\r\n"))
	if header != "" && screenHeight > MinHeight {
		wrappedHeader += strings.Repeat("\n"+spaces(width), BlockGap)
	}
	wrappedFooter = CentreWrapped(width, strings.TrimRight(footer, "\r\n"))

	hContent = max(innerHeight(screenHeight)-lg.Height(wrappedHeader)-lg.Height(wrappedFooter), 0)
	return wrappedHeader, wrappedFooter, hContent
}

func CentreWrapped(width int, s string) string {
	b := splitBlock(s)
	if width <= 0 || b.width > width || !closedLines(s) {
		return lg.NewStyle().Width(width).Align(lg.Center).Render(s)
	}
	var sb strings.Builder
	sb.Grow(b.bytes + len(b.lines)*(width+1))
	for i, line := range b.lines {
		if i > 0 {
			sb.WriteByte('\n')
		}
		short := width - b.widths[i]
		sb.WriteString(spaces(short / 2))
		sb.WriteString(line)
		sb.WriteString(spaces(short - short/2))
	}
	return sb.String()
}

func AvailableContentHeight(screenWidth, screenHeight int, header, footer string) int {
	_, _, hContent := layoutHeights(screenWidth, screenHeight, header, footer)
	return max(hContent-opticalPadding, 0)
}

func PadTruncate(s string, width int) string {
	if width <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= width {
		return s + strings.Repeat(" ", width-len(runes))
	}
	if width <= 3 {
		return string(runes[:width])
	}
	return string(runes[:width-3]) + "..."
}

func Truncate(s string, width int) string {
	if len([]rune(s)) <= width {
		return s
	}
	return PadTruncate(s, width)
}

type figureKey struct {
	text string
	font string
}

type figureBanner struct {
	art           string
	width, height int
}

func TitleHeightBudget(screenHeight int) int {
	return max(innerHeight(screenHeight)/titleShareOfBox, 1)
}

// figureCache has no cap: only fixed source strings may be banner text, never anything a player chose.
var figureCache sync.Map

var figureFonts = []string{"slant", "small"}

func RenderFigureASCII(text string, maxWidth, maxHeight int) string {
	return fitFigure(text, maxWidth, maxHeight, cachedFigure)
}

func RenderFigureUncached(text string, maxWidth, maxHeight int) string {
	return fitFigure(text, maxWidth, maxHeight, renderFigure)
}

func fitFigure(text string, maxWidth, maxHeight int, render func(text, font string) figureBanner) string {
	for _, font := range figureFonts {
		if b := render(text, font); b.width <= maxWidth && b.height <= maxHeight {
			return b.art
		}
	}
	return text
}

func cachedFigure(text, font string) figureBanner {
	key := figureKey{text: text, font: font}
	if cached, ok := figureCache.Load(key); ok {
		b, _ := cached.(figureBanner)
		return b
	}
	b := renderFigure(text, font)
	figureCache.Store(key, b)
	return b
}

func renderFigure(text, font string) figureBanner {
	// Strict mode log.Fatals on a non-ASCII rune, taking every session down with it.
	art := strings.TrimRight(figure.NewFigure(text, font, false).String(), "\r\n")
	return figureBanner{art: art, width: Width(art), height: lg.Height(art)}
}

func (t *Theme) RenderMainLayout(width, height int, header, content, footer string) string {
	header, footer, hContent := layoutHeights(width, height, header, footer)
	inner := InnerWidth(width)

	content = strings.TrimRight(content, "\r\n") + strings.Repeat("\n", opticalPadding)

	headerArea := Place(inner, lg.Height(header), lg.Center, lg.Top, header)
	footerArea := Place(inner, lg.Height(footer), lg.Center, lg.Bottom, footer)
	contentArea := Place(inner, hContent, lg.Center, lg.Center, content)

	stacked := JoinVertical(lg.Center, headerArea, contentArea, footerArea)
	return renderBox(t.Box, boxWidth(width), boxHeight(height), stacked)
}

func Ordinal(n int) string {
	suffix := "th"
	if tens := n % 100; tens < 11 || tens > 13 {
		switch n % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}
	return strconv.Itoa(n) + suffix
}
