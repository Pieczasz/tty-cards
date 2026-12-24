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

func (s *Session) ApplyMatchEnd(h *HandOver, matchOver bool) {
	switch {
	case s.Base.EndReason == game.EndReasonInterrupted:
		h.Title, h.Hints = interruptedTitle(s.Base.LeaverNames()), LobbyHints
	case s.Base.EndReason == game.EndReasonRulesError:
		h.Title, h.Hints = rulesErrorTitle, LobbyHints
	case matchOver || s.Base.Phase == game.Finished:
		h.Title, h.Hints = s.wonOrTiedTitle(), LobbyHints
	}
}

func (s *Session) wonOrTiedTitle() string {
	var winners []string
	for _, r := range s.Results() {
		if r.Won {
			winners = append(winners, r.Name)
		}
	}
	if len(winners) > 1 {
		return tieTitle(s.Global.Terminal, winners)
	}
	return MatchOverTitle(s.Base.WinnerName)
}

type HandOverBody func() string

func RenderHandOver(term router.Terminal, h HandOver, largestFirst ...HandOverBody) string {
	bare := layHandOver(term, h)
	for _, body := range largestFirst {
		if s := bare.under(body()); s.contentFits() {
			return styles.Clamp(term.Width, term.Height, s.render())
		}
	}
	return styles.Clamp(term.Width, term.Height, bare.render())
}

func HandOverFits(term router.Terminal, h HandOver) bool {
	s := layHandOver(term, h)
	headline := styles.Width(styles.JoinVertical(lg.Left, h.headerLines(term.Palette())...))
	return headline <= HandOverWidth(term) && s.contentFits()
}

func HandOverWidth(term router.Terminal) int {
	return styles.InnerWidth(term.Width)
}

type handOverScreen struct {
	term                    router.Terminal
	header, content, footer string
}

func layHandOver(term router.Terminal, h HandOver) handOverScreen {
	t := term.Palette()
	return handOverScreen{
		term:    term,
		header:  handOverHeader(t, h, HandOverWidth(term)),
		content: handOverContent(t, h),
		footer:  t.KeyBar(HandOverWidth(term), h.Hints...),
	}
}

func (s handOverScreen) under(body string) handOverScreen {
	if body != "" {
		s.content = styles.JoinVertical(lg.Center, body, styles.MarginTop(styles.BlockGap, s.content))
	}
	return s
}

func (s handOverScreen) contentFits() bool {
	return styles.Width(s.content) <= HandOverWidth(s.term) && lg.Height(s.content) <= s.room()
}

func (s handOverScreen) render() string {
	if lg.Height(s.content) <= styles.AvailableContentHeight(s.term.Width, s.term.Height, s.header, s.footer) {
		return views.RenderCenteredLayout(s.term, s.header, s.content, s.footer)
	}
	return s.renderWithoutSpacing()
}

func (s handOverScreen) renderWithoutSpacing() string {
	term, width := s.term, HandOverWidth(s.term)
	boxWidth, boxHeight := styles.BoxSize(term.Width, term.Height)
	stack := styles.JoinVertical(lg.Center,
		styles.Place(width, lg.Height(s.header), lg.Center, lg.Top, s.header),
		styles.Place(width, s.room(), lg.Center, lg.Center, s.contentInRoom()),
		styles.Place(width, lg.Height(s.footer), lg.Center, lg.Bottom, s.footer),
	)
	box := term.Palette().Box.Width(boxWidth).Height(boxHeight).Render(stack)
	return styles.Place(term.Width, term.Height, lg.Center, lg.Center, box)
}

func (s handOverScreen) contentInRoom() string {
	if s.contentFits() {
		return s.content
	}
	return lg.NewStyle().MaxWidth(HandOverWidth(s.term)).MaxHeight(max(s.room(), 1)).Render(s.content)
}

func (s handOverScreen) room() int {
	_, height := styles.BoxSize(s.term.Width, s.term.Height)
	inner := height - s.term.Palette().Box.GetVerticalFrameSize()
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
