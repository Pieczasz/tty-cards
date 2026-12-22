// Package profile is the player's own screen: ratings, match history and account deletion.
package profile

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/views"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"

	"uuid"
)

const (
	historyFetchLimit = 50
	filterAllGames    = "All"
	filterAllResults  = "All"
	filterWins        = "Wins"
	filterLosses      = "Losses"

	colGame           = 12
	colElo            = 4
	colPlace          = 10
	colResult         = 14
	twoTableMinHeight = 11

	tableHeaderRows     = 2
	nameAndFilterRows   = 2
	historyOnlyChrome   = nameAndFilterRows + tableHeaderRows
	spacedChrome        = nameAndFilterRows + 2 + tableHeaderRows
	stackedSecondChrome = 1 + tableHeaderRows
	moreRowsLine        = "... and more"

	deleteConfirmWord = "DELETE"
	deleteTypedMax    = len(deleteConfirmWord) + 4
)

type deletePhase int

const (
	deleteIdle deletePhase = iota
	deleteConfirming
	deleteRunning
	deleteDone
)

type model struct {
	global      router.GlobalContext
	userProfile *db.User
	history     []db.MatchParticipant
	err         error
	historyErr  error
	loading     bool

	gameFilters   []game.Module
	gameFilterIdx int
	resultFilters []string
	resultIdx     int

	phase  deletePhase
	typed  string
	notice string
}

func New(global router.GlobalContext) tea.Model {
	gameFilters := append([]game.Module{{Name: filterAllGames}}, global.Games...)
	return &model{
		global:        global,
		gameFilters:   gameFilters,
		resultFilters: []string{filterAllResults, filterWins, filterLosses},
	}
}

type profileLoadedMsg struct {
	user       *db.User
	history    []db.MatchParticipant
	err        error
	historyErr error
}

func loadProfile(ctx context.Context, profiles db.Profiles, userID uuid.UUID) tea.Cmd {
	return func() tea.Msg {
		reqCtx, cancel := context.WithTimeout(ctx, views.RequestTimeout)
		defer cancel()
		user, err := profiles.UserProfile(reqCtx, userID)
		if err != nil {
			return profileLoadedMsg{err: err}
		}
		history, historyErr := profiles.UserMatchHistory(reqCtx, userID, historyFetchLimit)
		return profileLoadedMsg{user: user, history: history, historyErr: historyErr}
	}
}

func (m *model) Init() tea.Cmd {
	return m.load()
}

func (m *model) load() tea.Cmd {
	p := m.global.Player
	if p == nil || m.loading {
		return nil
	}
	m.loading = true
	return m.global.Load(loadProfile(m.global.RequestContext(), m.global.Profiles, p.UserID))
}

func (m *model) retries(key string) bool {
	route, _ := views.GlobalRoute(key)
	return route == router.RouteProfile && (m.err != nil || m.historyErr != nil)
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if handled, cmd := views.HandleCommonMsg(msg, &m.global); handled {
		return m, cmd
	}
	switch msg := msg.(type) {
	case accountDeletedMsg:
		return m.accountDeleted(msg)
	case profileLoadedMsg:
		m.applyLoaded(msg)
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m *model) applyLoaded(msg profileLoadedMsg) {
	m.loading = false
	m.userProfile = msg.user
	m.history = msg.history
	m.err = msg.err
	m.historyErr = msg.historyErr
	logFailure(m.global.RequestContext(), "loading user profile", msg.err)
	if msg.historyErr != nil {
		slog.ErrorContext(m.global.RequestContext(), "database error while loading match history", "error", msg.historyErr)
	}
}

func (m *model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch m.phase {
	case deleteConfirming:
		return m.confirmKey(msg)
	case deleteRunning, deleteDone:
		return m, nil
	case deleteIdle:
	}
	m.notice = ""
	switch key := msg.String(); {
	case key == "x":
		return m.openConfirm()
	case key == "g":
		m.gameFilterIdx = components.CycleIndex(m.gameFilterIdx, 1, len(m.gameFilters))
	case key == "r":
		m.resultIdx = components.CycleIndex(m.resultIdx, 1, len(m.resultFilters))
	case m.retries(key):
		cmd := m.load()
		return m, cmd
	default:
		cmd, _ := views.NavigateOn(key)
		return m, cmd
	}
	return m, nil
}

func (m *model) View() tea.View {
	switch m.phase {
	case deleteConfirming:
		return tea.NewView(views.RenderModalScreen(m.global, screenTitle, deleteHints, m.renderContent))
	case deleteRunning, deleteDone:
		return tea.NewView(views.RenderModalScreen(m.global, screenTitle, quitOnlyHints, m.renderContent))
	case deleteIdle:
	}
	return tea.NewView(views.RenderScreen(m.global, screenTitle, profileHints, m.renderContent))
}

var (
	quitOnlyHints = []styles.Hint{{Key: "ctrl+c", Label: "quit"}}
	deleteHints   = []styles.Hint{{Key: components.KeyEnter, Label: "delete"}, {Key: components.KeyEsc, Label: "cancel"}}
	profileHints  = []styles.Hint{{Key: "g", Label: "game"}, {Key: "r", Label: "result"}, {Key: "x", Label: "delete account"}}
)

const screenTitle = "User Profile"

func (m *model) renderContent(contentHeight int) string {
	switch m.phase {
	case deleteConfirming:
		return m.renderConfirm()
	case deleteRunning:
		return "Deleting your account..."
	case deleteDone:
		return accountDeletedNotice
	case deleteIdle:
	}
	if m.err != nil {
		return "Unable to load profile. Please try again."
	}
	if m.userProfile == nil {
		return "Loading profile..."
	}
	return m.renderProfile(contentHeight)
}

func (m *model) renderProfile(contentHeight int) string {
	stacked, rankItems, histItems := tableBudget(styles.InnerWidth(m.global.Width), contentHeight)
	userInfo, filters := "Profile for: "+m.userProfile.Username, m.filterLine()

	if roomForHistoryOnly := stacked && contentHeight < twoTableMinHeight; roomForHistoryOnly {
		items := max(contentHeight-historyOnlyChrome, 1)
		return styles.JoinVertical(lg.Left, userInfo, filters,
			styles.JoinVertical(lg.Left, m.historyRows(items)...))
	}
	return styles.JoinVertical(lg.Left, userInfo, "", filters, "", m.renderTables(stacked, rankItems, histItems))
}

func (m *model) filterLine() string {
	if m.notice != "" {
		return m.global.Palette().ErrorText.Render(m.notice)
	}
	return m.global.Palette().Muted.Render(fmt.Sprintf("Game: %s  Result: %s",
		styles.PadTruncate(m.gameFilters[m.gameFilterIdx].Name, colGame),
		styles.PadTruncate(m.resultFilters[m.resultIdx], len(filterLosses)),
	))
}

func (m *model) renderTables(stacked bool, rankItems, histItems int) string {
	rankingsStyle := lg.NewStyle().Align(lg.Left).Width(rankingsTable.Width())
	if !stacked {
		rankingsStyle = rankingsStyle.MarginRight(styles.ColumnGap)
	}
	rankingsCol := rankingsStyle.Render(styles.JoinVertical(lg.Left, m.rankingRows(rankItems)...))
	historyCol := lg.NewStyle().Align(lg.Left).Width(historyTable.Width()).
		Render(styles.JoinVertical(lg.Left, m.historyRows(histItems)...))

	if stacked {
		return styles.JoinVertical(lg.Left, rankingsCol, "", historyCol)
	}
	return styles.JoinHorizontal(lg.Top, rankingsCol, historyCol)
}

func tableBudget(innerWidth, contentHeight int) (stacked bool, rankItems, histItems int) {
	maxItems := max(contentHeight-spacedChrome, 1)

	stacked = rankingsTable.Width()+styles.ColumnGap+historyTable.Width() > innerWidth
	if !stacked {
		return false, maxItems, maxItems
	}
	shared := maxItems - stackedSecondChrome
	rankItems = max(shared/2, 1)
	return true, rankItems, max(shared-rankItems, 1)
}

var (
	rankingsTable = components.Table{Cols: []components.Column{
		{Title: "Game", Width: colGame},
		{Title: "Elo", Width: colElo, Right: true},
	}}
	historyTable = components.Table{Cols: []components.Column{
		{Title: "Game", Width: colGame},
		{Title: "Place", Width: colPlace},
		{Title: "Result", Width: colResult},
	}}
)

func limitRows(n, maxItems int) (show int, more bool) {
	if n <= maxItems {
		return n, false
	}
	return max(maxItems-1, 0), true
}

func (m *model) rankingRows(maxItems int) []string {
	rows := []string{rankingsTable.Header(m.global.Palette())}
	if len(m.userProfile.Rankings) == 0 {
		return append(rows, styles.PadTruncate("No games yet.", rankingsTable.Width()))
	}
	show, more := limitRows(len(m.userProfile.Rankings), maxItems)
	for _, r := range m.userProfile.Rankings[:show] {
		rows = append(rows, rankingsTable.Cells(r.Game.Name, strconv.FormatUint(uint64(r.Elo), 10)))
	}
	if more {
		rows = append(rows, moreRowsLine)
	}
	return rows
}

func (m *model) filteredHistory() []db.MatchParticipant {
	out := make([]db.MatchParticipant, 0, len(m.history))
	for _, h := range m.history {
		if m.showsGame(h.Match.Game.Slug) && m.showsResult(h.Placement) {
			out = append(out, h)
		}
	}
	return out
}

func (m *model) showsGame(slug string) bool {
	wanted := m.gameFilters[m.gameFilterIdx].Slug
	return wanted == "" || wanted == slug
}

func (m *model) showsResult(placement int) bool {
	switch m.resultFilters[m.resultIdx] {
	case filterWins:
		return placement == 1
	case filterLosses:
		return placement > 1
	default:
		return true
	}
}

func (m *model) noMatchesLine() string {
	if m.gameFilterIdx == 0 && m.resultIdx == 0 {
		return "No matches yet."
	}
	return "No matches for this filter."
}

func (m *model) historyRows(maxItems int) []string {
	rows := []string{historyTable.Header(m.global.Palette())}
	if m.historyErr != nil {
		return append(rows, m.global.Palette().ErrorText.Render("Unable to load match history."))
	}
	filtered := m.filteredHistory()
	if len(filtered) == 0 {
		return append(rows, styles.PadTruncate(m.noMatchesLine(), historyTable.Width()))
	}
	show, more := limitRows(len(filtered), maxItems)
	for _, h := range filtered[:show] {
		rows = append(rows, historyTable.Cells(
			h.Match.Game.Name, placementPlain(h.Placement), resultPlain(h)))
	}
	if more {
		rows = append(rows, moreRowsLine)
	}
	return rows
}

func resultPlain(h db.MatchParticipant) string {
	if !h.Match.Ranked {
		return "casual game"
	}
	if h.EloDelta >= 0 {
		return fmt.Sprintf("Elo +%d", h.EloDelta)
	}
	return fmt.Sprintf("Elo %d", h.EloDelta)
}

func placementPlain(placement int) string {
	if placement == db.Unplaced {
		return "unfinished"
	}
	suffix := "th"
	if tens := placement % 100; tens < 11 || tens > 13 {
		switch placement % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}
	return fmt.Sprintf("%d%s place", placement, suffix)
}

type accountDeletedMsg struct{ err error }

// Detached from the session: closing the terminal after enter must not roll a requested erasure back.
func deleteAccount(ctx context.Context, profiles db.Profiles, userID uuid.UUID) tea.Cmd {
	return func() tea.Msg {
		reqCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), views.RequestTimeout)
		defer cancel()
		err := profiles.DeleteAccount(reqCtx, userID)
		logFailure(reqCtx, "deleting account", err)
		return accountDeletedMsg{err: err}
	}
}

func (m *model) openConfirm() (tea.Model, tea.Cmd) {
	p := m.global.Player
	if p == nil {
		return m, nil
	}
	if m.global.LobbyManager != nil &&
		m.global.LobbyManager.FindLobbyByPlayer(p) != nil {
		m.notice = "Leave your table before deleting your account."
		return m, nil
	}
	m.phase = deleteConfirming
	m.typed = ""
	m.notice = ""
	return m, nil
}

func (m *model) confirmKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch key := msg.String(); key {
	case components.KeyEsc:
		m.phase, m.typed, m.notice = deleteIdle, "", ""
	case components.KeyEnter:
		return m.confirmDeletion()
	case components.KeyBackspace:
		if runes := []rune(m.typed); len(runes) > 0 {
			m.typed = string(runes[:len(runes)-1])
		}
		m.notice = ""
	default:
		if msg.Text != "" && len([]rune(m.typed)) < deleteTypedMax {
			m.typed += msg.Text
			m.notice = ""
		}
	}
	return m, nil
}

func (m *model) confirmDeletion() (tea.Model, tea.Cmd) {
	if m.typed != deleteConfirmWord {
		m.notice = "Type " + deleteConfirmWord + " exactly, then press enter."
		return m, nil
	}
	m.phase = deleteRunning
	return m, deleteAccount(m.global.RequestContext(), m.global.Profiles, m.global.Player.UserID)
}

func logFailure(ctx context.Context, doing string, err error) {
	switch {
	case err == nil:
	case errors.Is(err, db.ErrUserNotFound):
		slog.InfoContext(ctx, "user not found while "+doing, "error", err)
	default:
		slog.ErrorContext(ctx, "database error while "+doing, "error", err)
	}
}

func (m *model) accountDeleted(msg accountDeletedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.phase = deleteConfirming
		m.typed = ""
		m.notice = "Could not delete the account. Please try again."
		return m, nil
	}
	m.phase = deleteDone
	return m, router.Farewell(accountDeletedNotice)
}

const accountDeletedNotice = "Your account has been deleted. Goodbye."

func (m *model) renderConfirm() string {
	anonymised := db.AnonymisedUsername(m.global.Player.UserID)
	prompt := "> " + styles.PadTruncate(m.typed, deleteTypedMax)
	lines := []string{
		m.global.Palette().ErrorText.Render("Delete your account permanently?"),
		"",
		"- SSH keys removed; a new login is a new account",
		"- ratings removed from every leaderboard",
		"- your past matches stay, shown as",
		"  " + anonymised,
		"- this cannot be undone",
		"",
		"Type DELETE, then press enter.",
		prompt,
	}
	if m.notice != "" {
		lines = append(lines, m.global.Palette().ErrorText.Render(m.notice))
	}
	return styles.JoinVertical(lg.Left, lines...)
}
