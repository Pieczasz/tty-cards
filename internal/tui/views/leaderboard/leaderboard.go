// Package leaderboard is the paged rankings screen, filterable by game.
package leaderboard

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/views"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
)

const (
	maxRowsPerPage = 20
	minRowsPerPage = 3
	fullChrome     = 6
	compactChrome  = 4

	screenTitle = "Leaderboard"

	minPlayerWidth = 10
	maxPlayerWidth = 16

	colRank = 5
	colGame = 15
	colElo  = 5

	fixedColumnsWidth = colRank + colGame + colElo + 3*len(" | ")
)

const filterAll = "All"

type boardFilter struct {
	label string
	slug  string
}

type model struct {
	global      router.GlobalContext
	board       db.Leaderboard
	rankings    []db.Ranking
	err         error
	filters     []boardFilter
	filterIndex int
	page        int
	loading     bool
	querying    bool
	exhausted   bool
}

func New(global router.GlobalContext, board db.Leaderboard) tea.Model {
	filters := make([]boardFilter, 1, 1+len(global.Games))
	filters[0] = boardFilter{label: filterAll}
	for _, mod := range global.Games {
		filters = append(filters, boardFilter{label: mod.Name, slug: mod.Slug})
	}
	return &model{global: global, board: board, filters: filters, loading: true}
}

type loadedMsg struct {
	rankings []db.Ranking
	err      error
	gameSlug string
	wantPage int
	more     bool
}

func (m *model) gameFilter() string {
	return m.filters[m.filterIndex].slug
}

func (m *model) filterLabel() string {
	return m.filters[m.filterIndex].label
}

func (m *model) rowsPerPage() int {
	rows, _ := m.pageLayout()
	return rows
}

func (m *model) pageLayout() (rows int, compact bool) {
	budget := views.ScreenContentHeight(m.global.Terminal, screenTitle, m.actions())
	chrome := fullChrome
	if budget-fullChrome < minRowsPerPage {
		chrome, compact = compactChrome, true
	}
	return min(max(budget-chrome, 1), maxRowsPerPage), compact
}

func (m *model) pageCount() int {
	if len(m.rankings) == 0 {
		return 1
	}
	rows := m.rowsPerPage()
	return (len(m.rankings) + rows - 1) / rows
}

func (m *model) rowsToFetch(page int) int {
	if m.exhausted {
		return 0
	}
	need := min(max((page+1)*m.rowsPerPage(), maxRowsPerPage), db.MaxLeaderboardRows)
	if need <= len(m.rankings) {
		return 0
	}
	return need
}

// The command runs off the update goroutine, so everything it needs is read off m here.
func (m *model) load(limit, wantPage int) tea.Cmd {
	if m.querying {
		return nil
	}
	m.querying = true
	gameSlug := m.gameFilter()
	reqCtx, board := m.global.RequestContext(), m.board
	return m.global.Load(func() tea.Msg {
		ctx, cancel := context.WithTimeout(reqCtx, views.RequestTimeout)
		defer cancel()
		withOneToSpare := min(limit+1, db.MaxLeaderboardRows)
		rankings, err := board.BestPlayers(ctx, gameSlug, withOneToSpare)
		shown := rankings[:min(limit, len(rankings))]
		return loadedMsg{rankings: shown, err: err, gameSlug: gameSlug, wantPage: wantPage, more: len(rankings) > limit}
	})
}

func (m *model) loadCurrentFilterIfWaiting() tea.Cmd {
	if !m.loading {
		return nil
	}
	return m.load(maxRowsPerPage, 0)
}

func (m *model) Init() tea.Cmd {
	return m.load(maxRowsPerPage, 0)
}

func (m *model) cycleFilter(delta int) (tea.Model, tea.Cmd) {
	m.filterIndex = components.CycleIndex(m.filterIndex, delta, len(m.filters))
	return m.reload()
}

func (m *model) reload() (tea.Model, tea.Cmd) {
	m.rankings = nil
	m.err = nil
	m.page = 0
	m.exhausted = false
	m.loading = true
	cmd := m.load(maxRowsPerPage, 0)
	return m, cmd
}

func (m *model) goPage(delta int) (tea.Model, tea.Cmd) {
	next := m.page + delta
	if next < 0 {
		return m, nil
	}
	if rows := m.rowsToFetch(next); rows > 0 {
		if m.querying {
			return m, nil
		}
		m.loading = true
		cmd := m.load(rows, next)
		return m, cmd
	}
	if next >= m.pageCount() {
		return m, nil
	}
	m.page = next
	return m, nil
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if cmd, handled := views.HandleCommonMsg(msg, &m.global); handled {
		m.page = min(m.page, m.pageCount()-1)
		return m, cmd
	}
	switch msg := msg.(type) {
	case loadedMsg:
		cmd := m.applyLoaded(msg)
		return m, cmd
	case tea.KeyPressMsg:
		return m.handleKey(msg.String())
	}
	return m, nil
}

func (m *model) applyLoaded(msg loadedMsg) tea.Cmd {
	m.querying = false
	if answersAFilterAlreadyCycledPast := msg.gameSlug != m.gameFilter(); answersAFilterAlreadyCycledPast {
		return m.loadCurrentFilterIfWaiting()
	}
	m.loading = false
	m.rankings = msg.rankings
	m.err = msg.err
	if msg.err != nil {
		slog.ErrorContext(m.global.RequestContext(), "database error while fetching leaderboard", "error", msg.err)
		return nil
	}
	m.exhausted = !msg.more
	m.page = min(msg.wantPage, max(m.pageCount()-1, 0))
	return nil
}

func (m *model) handleKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "g", components.KeyRight, "l":
		return m.cycleFilter(1)
	case components.KeyLeft, "h":
		return m.cycleFilter(-1)
	case components.KeyDown, "j", components.KeyPageDown:
		return m.goPage(1)
	case components.KeyUp, "k", components.KeyPageUp:
		return m.goPage(-1)
	}
	if m.err != nil && key == retryHint.Key {
		return m.reload()
	}
	cmd, _ := views.NavigateOn(key)
	return m, cmd
}

var (
	retryHint  = views.RetryHint(router.RouteLeaderboard)
	gameHint   = styles.Hint{Key: "←/→", Label: "game"}
	boardHints = []styles.Hint{gameHint, {Key: "↑/↓", Label: "page"}}
	errorHints = []styles.Hint{retryHint, gameHint}
)

func (m *model) actions() []styles.Hint {
	if m.err != nil {
		return errorHints
	}
	return boardHints
}

func (m *model) View() tea.View {
	return tea.NewView(views.RenderScreen(m.global.Terminal, screenTitle, m.actions(), func(int) string {
		switch {
		case m.err != nil:
			return m.renderError()
		case m.loading && len(m.rankings) == 0:
			return m.renderLoading()
		case len(m.rankings) == 0:
			return m.renderEmpty()
		default:
			return m.renderRankings(styles.InnerWidth(m.global.Width))
		}
	}))
}

func (m *model) renderError() string {
	return "Unable to load leaderboard. Please try again."
}

func (m *model) renderLoading() string {
	return "Loading leaderboard..."
}

func (m *model) renderEmpty() string {
	if m.filterIndex == 0 {
		return "No players have ranked yet."
	}
	return fmt.Sprintf("No rankings for %s yet.", m.filterLabel())
}

func (m *model) table(contentWidth, rows int) components.Table {
	playerWidth := min(max(contentWidth-fixedColumnsWidth, minPlayerWidth), maxPlayerWidth)
	return components.Table{
		Cols: []components.Column{
			{Title: "Rank", Width: colRank, Right: true},
			{Title: "Player", Width: playerWidth},
			{Title: "Game", Width: colGame},
			{Title: "Elo", Width: colElo, Right: true},
		},
		PadTo: rows,
	}
}

func (m *model) renderRankings(contentWidth int) string {
	rows, compact := m.pageLayout()
	tbl := m.table(contentWidth, rows)
	start := m.page * rows
	end := min(start+rows, len(m.rankings))

	cells := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		cells = append(cells, m.renderPlayerRow(tbl, i, m.rankings[i]))
	}

	theme := m.global.Palette()
	heading := theme.Title.Bold(true).Render("Game: " + m.filterLabel())
	table, pager := tbl.Render(theme, cells), theme.Dim.Render(m.pagerLine(start, end))
	if compact {
		return styles.JoinVertical(lg.Center, heading, table, pager)
	}
	return styles.JoinVertical(lg.Center, "", heading, "", table, pager)
}

func (m *model) pagerLine(start, end int) string {
	if m.loading {
		return "loading..."
	}
	if !m.exhausted {
		return fmt.Sprintf("page %d · ranks %d-%d, more below", m.page+1, start+1, end)
	}
	return fmt.Sprintf("page %d/%d · ranks %d-%d of %d", m.page+1, m.pageCount(), start+1, end, len(m.rankings))
}

func (m *model) renderPlayerRow(tbl components.Table, index int, r db.Ranking) string {
	userStr := styles.PadTruncate(r.User.Username, tbl.Cols[1].Width)
	if p := m.global.Player; p != nil && r.User.ID == p.UserID {
		userStr = m.global.Palette().PlayerItemSelected.Bold(true).Render(userStr)
	}
	return tbl.Row(
		tbl.Cols[0].Fit(strconv.Itoa(index+1)),
		userStr,
		styles.PadTruncate(r.Game.Name, colGame),
		tbl.Cols[3].Fit(strconv.FormatUint(uint64(r.Elo), 10)),
	)
}
