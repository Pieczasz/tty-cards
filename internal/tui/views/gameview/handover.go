package gameview

import (
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/views"

	lg "charm.land/lipgloss/v2"
)

type HandOver struct {
	Eyebrow  string
	Title    string
	Subtitle string
	Header   string
	Rows     []string
	Hints    []styles.Hint
}

var LobbyHints = []styles.Hint{{Key: components.KeyEnter, Label: "back to lobby"}}

func MatchOverTitle(winner string) string {
	if winner == "" {
		return "MATCH COMPLETE"
	}
	return "MATCH COMPLETE - " + winner + " wins"
}

func interruptedTitle(leavers string) string {
	if leavers == "" {
		return "MATCH ENDED EARLY"
	}
	return "MATCH ENDED EARLY - " + leavers + " left the table"
}

const rulesErrorTitle = "MATCH ENDED - table error"

func (h *HandOver) ApplyMatchEnd(base BaseState, matchOver bool) {
	switch {
	case base.EndReason == game.EndReasonInterrupted:
		h.Title, h.Hints = interruptedTitle(base.LeaverNames()), LobbyHints
	case base.EndReason == game.EndReasonRulesError:
		h.Title, h.Hints = rulesErrorTitle, LobbyHints
	case matchOver || base.Phase == game.Finished:
		h.Title, h.Hints = MatchOverTitle(base.WinnerName), LobbyHints
	}
}

type HandOverBody func() string

func RenderHandOver(g router.GlobalContext, h HandOver, largestFirst ...HandOverBody) string {
	bare := layHandOver(g, h)
	for _, body := range largestFirst {
		if s := bare.under(body()); s.contentFits() {
			return styles.Clamp(g.Width, g.Height, s.render())
		}
	}
	return styles.Clamp(g.Width, g.Height, bare.render())
}

func HandOverFits(g router.GlobalContext, h HandOver) bool {
	s := layHandOver(g, h)
	headline := styles.Width(styles.JoinVertical(lg.Left, h.headerLines(g.Palette())...))
	return headline <= HandOverWidth(g) && s.contentFits()
}

func HandOverWidth(g router.GlobalContext) int {
	return styles.InnerWidth(g.Width)
}

type handOverScreen struct {
	global                  router.GlobalContext
	header, content, footer string
}

func layHandOver(g router.GlobalContext, h HandOver) handOverScreen {
	t := g.Palette()
	return handOverScreen{
		global:  g,
		header:  handOverHeader(t, h, HandOverWidth(g)),
		content: handOverContent(t, h),
		footer:  t.KeyBar(HandOverWidth(g), h.Hints...),
	}
}

func (s handOverScreen) under(body string) handOverScreen {
	if body != "" {
		s.content = styles.JoinVertical(lg.Center, body, styles.MarginTop(styles.BlockGap, s.content))
	}
	return s
}

func (s handOverScreen) contentFits() bool {
	return styles.Width(s.content) <= HandOverWidth(s.global) && lg.Height(s.content) <= s.room()
}

func (s handOverScreen) render() string {
	g := s.global
	if lg.Height(s.content) <= styles.AvailableContentHeight(g.Width, g.Height, s.header, s.footer) {
		return views.RenderCenteredLayout(g, s.header, s.content, s.footer)
	}
	return s.renderWithoutSpacing()
}

func (s handOverScreen) renderWithoutSpacing() string {
	g, width := s.global, HandOverWidth(s.global)
	boxWidth, boxHeight := styles.BoxSize(g.Width, g.Height)
	stack := styles.JoinVertical(lg.Center,
		styles.Place(width, lg.Height(s.header), lg.Center, lg.Top, s.header),
		styles.Place(width, s.room(), lg.Center, lg.Center, s.contentInRoom()),
		styles.Place(width, lg.Height(s.footer), lg.Center, lg.Bottom, s.footer),
	)
	box := g.Palette().Box.Width(boxWidth).Height(boxHeight).Render(stack)
	return styles.Place(g.Width, g.Height, lg.Center, lg.Center, box)
}

func (s handOverScreen) contentInRoom() string {
	if s.contentFits() {
		return s.content
	}
	return lg.NewStyle().MaxWidth(HandOverWidth(s.global)).MaxHeight(max(s.room(), 1)).Render(s.content)
}

func (s handOverScreen) room() int {
	_, height := styles.BoxSize(s.global.Width, s.global.Height)
	inner := height - s.global.Palette().Box.GetVerticalFrameSize()
	return max(inner-lg.Height(s.header)-lg.Height(s.footer), 0)
}

func (h *HandOver) headerLines(t *styles.Theme) []string {
	var lines []string
	if h.Eyebrow != "" {
		lines = append(lines, t.Dim.Render(h.Eyebrow))
	}
	lines = append(lines, t.Accented.Render(h.Title))
	if h.Subtitle != "" {
		lines = append(lines, t.Muted.Render(h.Subtitle))
	}
	return lines
}

func handOverHeader(t *styles.Theme, h HandOver, width int) string {
	lines := h.headerLines(t)
	for i, line := range lines {
		if styles.Width(line) > width {
			lines[i] = lg.NewStyle().Width(width).Align(lg.Center).Render(line)
		}
	}
	return styles.JoinVertical(lg.Center, lines...)
}

func handOverContent(t *styles.Theme, h HandOver) string {
	rows := h.Rows
	if h.Header != "" {
		rows = append([]string{t.SectionHeading.Render(h.Header)}, rows...)
	}
	return styles.JoinVertical(lg.Left, rows...)
}
