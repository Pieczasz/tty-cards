package lobbyview

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/views"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
)

const browseRefresh = 2 * time.Second

const (
	maxVisibleRows    = 10
	listChrome        = 8
	compactListChrome = 6

	codeInputWidth = 20
	screenTitle    = "Join Game"
)

func listLayout(contentHeight int) (rows int, compact bool) {
	chrome := listChrome
	if contentHeight-listChrome < 1 {
		chrome, compact = compactListChrome, true
	}
	return min(max(contentHeight-chrome, 1), maxVisibleRows), compact
}

type refreshMsg struct{ owner *joinModel }

func (m *joinModel) refreshTick() tea.Cmd {
	return tea.Tick(browseRefresh, func(time.Time) tea.Msg { return refreshMsg{owner: m} })
}

type joinModel struct {
	global      router.GlobalContext
	textInput   textinput.Model
	err         error
	cursor      int
	writingCode bool

	entries []lobby.BrowseEntry
	filter  lobby.BrowseFilter
	games   []game.Module

	lastKey  string
	lastView string
}

func NewJoin(global router.GlobalContext) tea.Model {
	ti := textinput.New()
	ti.Placeholder = strconv.Itoa(lobby.CodeLength) + "-character code"
	ti.CharLimit = lobby.CodeLength
	ti.SetWidth(codeInputWidth)
	// Its ctrl+v reads the clipboard of the machine the server runs on.
	ti.KeyMap.Paste.SetEnabled(false)

	m := &joinModel{
		global:    global,
		textInput: ti,
		filter:    lobby.BrowseFilter{OnlyWithRoom: true, Limit: lobby.MaxBrowseLimit},
	}
	m.refresh()
	return m
}

func (m *joinModel) Init() tea.Cmd {
	return m.refreshTick()
}

func (m *joinModel) refresh() {
	selected := m.selectedCode()
	m.entries = m.global.LobbyManager.BrowseLobbies(m.global.Player, m.filter)
	m.games = m.global.LobbyManager.GamesOnOffer()
	if i := slices.IndexFunc(m.entries, func(e lobby.BrowseEntry) bool { return e.Code == selected }); i >= 0 {
		m.cursor = i
	}
	m.cursor = components.StepCursor(m.cursor, 0, len(m.entries)-1)
}

func (m *joinModel) selectedCode() string {
	if m.cursor >= len(m.entries) {
		return ""
	}
	return m.entries[m.cursor].Code
}

func (m *joinModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if tick, ok := msg.(refreshMsg); ok {
		cmd := m.refreshOnOwnTick(tick)
		return m, cmd
	}
	if cmd, handled := views.HandleCommonMsg(msg, &m.global); handled {
		return m, cmd
	}

	key, isKey := msg.(tea.KeyPressMsg)
	paste, isPaste := msg.(tea.PasteMsg)
	switch {
	case isKey && m.writingCode:
		return m.handleCodeEntry(key)
	case isKey:
		return m.handleBrowsing(key.String())
	case isPaste && m.writingCode:
		m.textInput.Reset()
		cmd := m.editCode(tea.PasteMsg{Content: strings.TrimSpace(paste.Content)})
		return m, cmd
	case m.writingCode:
		cmd := m.forwardToCodeInput(msg)
		return m, cmd
	}
	return m, nil
}

func (m *joinModel) refreshOnOwnTick(tick refreshMsg) tea.Cmd {
	if tick.owner != m {
		return nil
	}
	m.refresh()
	return m.refreshTick()
}

func (m *joinModel) forwardToCodeInput(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	m.textInput, cmd = m.textInput.Update(msg)
	return cmd
}

func (m *joinModel) editCode(msg tea.Msg) tea.Cmd {
	cmd := m.forwardToCodeInput(msg)
	m.textInput.SetValue(strings.ToUpper(m.textInput.Value()))
	m.err = nil
	return cmd
}

func (m *joinModel) handleCodeEntry(key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch key.String() {
	case components.KeyEsc:
		m.writingCode = false
		m.textInput.Blur()
		m.textInput.Reset()
		m.err = nil
		return m, nil
	case components.KeyEnter:
		return m.joinByCode(m.textInput.Value())
	default:
		cmd := m.editCode(key)
		return m, cmd
	}
}

func (m *joinModel) handleBrowsing(key string) (tea.Model, tea.Cmd) {
	m.err = nil
	if cmd, ok := views.NavigateOn(key); ok {
		return m, cmd
	}

	switch key {
	case components.KeyUp, "k":
		m.cursor = components.StepCursor(m.cursor, -1, len(m.entries)-1)
	case components.KeyDown, "j":
		m.cursor = components.StepCursor(m.cursor, +1, len(m.entries)-1)
	case "g":
		m.cycleGame()
	case "m":
		m.cycleMode()
	case "o":
		m.filter.OnlyWithRoom = !m.filter.OnlyWithRoom
		m.applyFilter()
	case "c":
		m.writingCode = true
		cmd := m.textInput.Focus()
		return m, cmd
	case components.KeyEnter, components.KeySpace:
		return m.joinSelected()
	}
	return m, nil
}

func (m *joinModel) applyFilter() {
	m.entries, m.cursor = nil, 0
	m.refresh()
}

func (m *joinModel) cycleGame() {
	next := m.gameIndex(m.filter.Slug) + 1
	m.filter.Slug = ""
	if next < len(m.games) {
		m.filter.Slug = m.games[next].Slug
	}
	m.applyFilter()
}

func (m *joinModel) cycleMode() {
	switch m.filter.Mode {
	case lobby.BrowseAny:
		m.filter.Mode = lobby.BrowseRanked
	case lobby.BrowseRanked:
		m.filter.Mode = lobby.BrowseCasual
	case lobby.BrowseCasual:
		m.filter.Mode = lobby.BrowseAny
	}
	m.applyFilter()
}

func (m *joinModel) joinSelected() (tea.Model, tea.Cmd) {
	return m.joinByCode(m.selectedCode())
}

func (m *joinModel) joinByCode(code string) (tea.Model, tea.Cmd) {
	if code == "" {
		return m, nil
	}
	joined, err := m.global.LobbyManager.JoinLobbyByCode(m.global.RequestContext(), code, m.global.Player)
	if err != nil {
		m.err = views.PlayerError(m.global.RequestContext(), err)
		m.refresh()
		return m, nil
	}
	return m, router.NavigateToLobby(joined)
}

func (m *joinModel) modeLabel() string {
	switch m.filter.Mode {
	case lobby.BrowseRanked:
		return "ranked"
	case lobby.BrowseCasual:
		return "casual"
	case lobby.BrowseAny:
	}
	return anyFilter
}

func (m *joinModel) gameIndex(slug string) int {
	return slices.IndexFunc(m.games, func(g game.Module) bool { return g.Slug == slug })
}

const anyFilter = "any"

func (m *joinModel) gameLabel() string {
	slug := m.filter.Slug
	if i := slices.IndexFunc(m.global.Games, func(g game.Module) bool { return g.Slug == slug }); i >= 0 {
		return m.global.Games[i].Name
	}
	if slug != "" {
		return slug
	}
	return anyFilter
}

func (m *joinModel) filterLine() string {
	tables := "all"
	if m.filter.OnlyWithRoom {
		tables = "with seats"
	}
	return m.global.Palette().KeyBar(0,
		m.filterHint("g", "game: "+m.gameLabel()),
		m.filterHint("m", "mode: "+m.modeLabel()),
		m.filterHint("o", "tables: "+tables))
}

func (m *joinModel) filterHint(key, label string) styles.Hint {
	if m.writingCode {
		return styles.Hint{Label: label}
	}
	return styles.Hint{Key: key, Label: label}
}

// Codes stay off this list: JoinLobbyByCode never checks IsPrivate, so a shown code opens a private table.
const (
	colGame   = 16
	colSeats  = 7
	colMode   = 6
	colRating = 4
)

const markerColumn = " "

// Everything but the row marker starts one column in, so the marker hangs outside the text.
func besideMarker(s string) string {
	return styles.JoinHorizontal(lg.Top, markerColumn, s)
}

var browseTable = components.Table{
	Cols: []components.Column{
		{Title: "Game", Width: colGame},
		{Title: "Seats", Width: colSeats, Right: true},
		{Title: "Mode", Width: colMode},
		{Title: "Elo", Width: colRating, Right: true},
	},
	Lead: markerColumn,
}

func (m *joinModel) renderRow(entry lobby.BrowseEntry, selected bool) string {
	theme := m.global.Palette()

	mode := theme.Muted.Render(styles.PadTruncate("casual", colMode))
	if entry.Ranked {
		mode = theme.Accented.Render(styles.PadTruncate("ranked", colMode))
	}

	marker := markerColumn
	if selected {
		marker = theme.PlayerItemSelected.Render(">")
	}
	return marker + browseTable.Row(
		styles.PadTruncate(entry.GameName, colGame),
		browseTable.Cols[1].Fit(fmt.Sprintf("%d/%d", entry.Players, entry.MaxPlayers)),
		mode,
		browseTable.Cols[3].Fit(strconv.FormatUint(uint64(entry.AvgElo), 10)),
	)
}

func (m *joinModel) visibleWindow(rows int) (start, end int) {
	start = 0
	if m.cursor >= rows {
		start = m.cursor - rows + 1
	}
	return start, min(start+rows, len(m.entries))
}

func (m *joinModel) renderList(rows int) string {
	if len(m.entries) == 0 {
		return besideMarker(m.renderNoTables())
	}

	start, end := m.visibleWindow(rows)
	cells := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		cells = append(cells, m.renderRow(m.entries[i], !m.writingCode && m.cursor == i))
	}
	pager := m.global.Palette().Dim.Render(
		fmt.Sprintf("%d-%d of %d  ↑/↓ scroll", start+1, end, len(m.entries)))
	tbl := browseTable
	tbl.PadTo = rows
	return tbl.Render(m.global.Palette(), cells) + "\n" + besideMarker(pager)
}

const noTablesMatch = "No tables match right now."

func (m *joinModel) renderNoTables() string {
	muted := m.global.Palette().Muted
	withFilterHint := lg.Wrap(muted.Render(m.noTablesNotice()), m.textWidth(), "")
	if !m.writingCode {
		return withFilterHint
	}
	w, h := lg.Size(withFilterHint)
	return lg.NewStyle().Width(w).Height(h).Render(muted.Render(noTablesMatch))
}

func (m *joinModel) noTablesNotice() string {
	keys := m.narrowedFilterKeys()
	if len(keys) == 0 {
		return noTablesMatch
	}
	return strings.TrimSuffix(noTablesMatch, ".") + " - press " + orList(keys) + " to widen the filters."
}

func (m *joinModel) narrowedFilterKeys() []string {
	var keys []string
	if m.filter.Slug != "" {
		keys = append(keys, "g")
	}
	if m.filter.Mode != lobby.BrowseAny {
		keys = append(keys, "m")
	}
	if m.filter.OnlyWithRoom {
		keys = append(keys, "o")
	}
	return keys
}

func orList(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " or " + items[len(items)-1]
}

func (m *joinModel) View() tea.View {
	key := m.renderKey()
	if key != m.lastKey || m.lastView == "" {
		m.lastKey, m.lastView = key, m.render()
	}
	return tea.NewView(m.lastView)
}

var (
	codeEntryHints = []styles.Hint{{Key: components.KeyEnter, Label: "join"}, {Key: components.KeyEsc, Label: "cancel"}}
	browseHints    = []styles.Hint{{Key: components.KeyEnter, Label: "join"}, {Key: "c", Label: "enter code"}}
)

func (m *joinModel) render() string {
	if m.writingCode {
		return views.RenderSeatedScreen(m.global.Terminal, screenTitle, codeEntryHints, m.renderContent)
	}
	return views.RenderScreen(m.global.Terminal, screenTitle, browseHints, m.renderContent)
}

func (m *joinModel) renderContent(contentHeight int) string {
	var errLine string
	if m.err != nil {
		errLine = lg.Wrap(m.global.Palette().ErrorText.Render("Error: "+m.err.Error()),
			m.textWidth(), "")
		contentHeight -= lg.Height(errLine)
	}

	rows, compact := listLayout(contentHeight)
	filters := besideMarker(m.filterLine())
	code := besideMarker(m.global.Palette().Muted.Render(m.codePrompt()) + "\n" + m.codeInput())
	parts := []string{filters, "", m.renderList(rows), "", code}
	if compact {
		parts = []string{filters, m.renderList(rows), code}
	}
	if errLine != "" {
		parts = append(parts, besideMarker(errLine))
	}
	return styles.JoinVertical(lg.Left, parts...)
}

func (m *joinModel) textWidth() int {
	return styles.InnerWidth(m.global.Width) - len(markerColumn)
}

func (m *joinModel) codeInput() string {
	theme := m.global.Palette()
	look := textinput.StyleState{Prompt: theme.Muted, Placeholder: theme.Dim, Suggestion: theme.Dim}
	input := m.textInput
	input.SetStyles(textinput.Styles{Focused: look, Blurred: look, Cursor: input.Styles().Cursor})
	return input.View()
}

func (m *joinModel) codePrompt() string {
	if m.writingCode {
		return "Entering private lobby code:"
	}
	return "Have a private lobby code? Press c."
}

func (m *joinModel) renderKey() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%dx%d|%v|%d|%v|%+v|%v|%s",
		m.global.Width, m.global.Height, m.global.Palette().Dark,
		m.cursor, m.writingCode, m.filter, m.err, m.textInput.View())
	for _, e := range m.entries {
		fmt.Fprintf(&b, "|%s:%s:%d/%d:%v:%d:%d", e.Code, e.GameName, e.Players, e.MaxPlayers, e.Ranked, e.AvgElo, e.EloDelta)
	}
	return b.String()
}
