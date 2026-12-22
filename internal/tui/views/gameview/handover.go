package gameview

import (
	"strings"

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
	Body     string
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

func interruptedTitle(leavers []string) string {
	if len(leavers) == 0 {
		return "MATCH ENDED EARLY"
	}
	return "MATCH ENDED EARLY - " + strings.Join(leavers, ", ") + " left the table"
}

const rulesErrorTitle = "MATCH ENDED - table error"

func (h *HandOver) ApplyMatchEnd(reason game.EndReason, matchOver bool, phase game.Phase, winner string, leavers []string) {
	switch {
	case reason == game.EndReasonInterrupted:
		h.Title, h.Hints = interruptedTitle(leavers), LobbyHints
	case reason == game.EndReasonRulesError:
		h.Title, h.Hints = rulesErrorTitle, LobbyHints
	case matchOver || phase == game.Finished:
		h.Title, h.Hints = MatchOverTitle(winner), LobbyHints
	}
}

func RenderHandOver(g router.GlobalContext, h HandOver) string {
	s := layHandOver(g, h)
	if h.Body != "" && !s.contentFits() {
		h.Body = ""
		s = layHandOver(g, h)
	}
	return styles.Clamp(g.Width, g.Height, s.render())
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
	boxWidth, boxHeight := s.boxSize()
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
	_, height := s.boxSize()
	inner := height - s.global.Palette().Box.GetVerticalFrameSize()
	return max(inner-lg.Height(s.header)-lg.Height(s.footer), 0)
}

func (s handOverScreen) boxSize() (width, height int) {
	return lg.Size(s.global.Palette().RenderMainLayout(s.global.Width, s.global.Height, "", "", ""))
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
	table := styles.JoinVertical(lg.Left, rows...)
	if h.Body == "" {
		return table
	}
	return styles.JoinVertical(lg.Center, h.Body, styles.MarginTop(styles.BlockGap, table))
}
