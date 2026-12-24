// Package lobbyview holds the three lobby screens: creating a lobby, finding one, and waiting in it.
package lobbyview

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/observability"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/views"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
)

type lobbyMsg struct {
	lobby.Event
	src   <-chan lobby.Event
	ended bool
}

var errFeedLost = errors.New("live updates unavailable, rejoin the lobby")

type model struct {
	global       router.GlobalContext
	currentLobby *lobby.Lobby
	openedAt     time.Time
	snap         lobby.Snapshot
	lobbyChan    <-chan lobby.Event

	leaving bool

	cursor           int
	showLeaveConfirm bool
	actionErr        error
}

func listenToLobbyBroadcaster(ch <-chan lobby.Event) tea.Cmd {
	if ch == nil {
		return nil
	}
	return func() tea.Msg {
		ev, ok := <-ch
		return lobbyMsg{Event: ev, src: ch, ended: !ok}
	}
}

func New(global router.GlobalContext, activeLobby *lobby.Lobby) tea.Model {
	m := &model{global: global, currentLobby: activeLobby, openedAt: time.Now()}
	if activeLobby == nil {
		return m
	}
	playerID := views.SessionPlayerID(global)
	ch, err := activeLobby.Subscribe(playerID)
	// Taken after subscribing, so a change is either in the snapshot or on the feed.
	m.refresh()
	if err != nil {
		ctx := global.RequestContext()
		slog.ErrorContext(ctx, "lobby view could not subscribe to events", "error", err, "player_id", playerID)
		observability.SubscribeFailure(ctx, "lobby_view")
		m.actionErr = errFeedLost
	}
	m.lobbyChan = ch
	return m
}

func (m *model) refresh() {
	selected := m.selectedGuest()
	m.snap = m.currentLobby.Snapshot()
	if selected == nil {
		return
	}
	m.cursor = cursorMode
	if i := slices.IndexFunc(m.snap.Guests, func(g lobby.SeatView) bool { return g.Player.Equal(selected) }); i >= 0 {
		m.cursor = cursorFirstGuest + i
	}
}

func (m *model) selectedGuest() *game.Player {
	i := m.cursor - cursorFirstGuest
	if i < 0 || i >= len(m.snap.Guests) {
		return nil
	}
	return m.snap.Guests[i].Player
}

func (m *model) Init() tea.Cmd {
	if m.currentLobby == nil {
		return m.goHome()
	}
	if cmd, moved := m.followSeat(); moved {
		return cmd
	}
	return tea.Batch(listenToLobbyBroadcaster(m.lobbyChan), m.syncPlayer())
}

// Asks the live seat index, never the snapshot: a closed table's snapshot still lists a kicked player.
func (m *model) followSeat() (tea.Cmd, bool) {
	if table := m.currentLobby.Seat(views.SessionPlayerID(m.global)); table != nil {
		m.unsubscribe()
		return router.NavigateToGame(m.snap.Slug, table), true
	}
	if m.global.LobbyManager.FindLobbyByPlayer(m.global.Player) != m.currentLobby {
		m.unsubscribe()
		return m.goHomeWith(m.removalNotice()), true
	}
	return nil, false
}

func (m *model) handleFeedEnd() (tea.Model, tea.Cmd) {
	m.lobbyChan = nil
	m.refresh()
	if cmd, moved := m.followSeat(); moved {
		return m, cmd
	}
	m.actionErr = errFeedLost
	return m, nil
}

func (m *model) syncPlayer() tea.Cmd {
	seat, ok := m.snap.SeatOf(m.global.Player)
	if !ok || seat.Player == m.global.Player {
		return nil
	}
	m.global.Player = seat.Player
	return router.UpdatePlayer(seat.Player)
}

func (m *model) unsubscribe() {
	if m.currentLobby != nil && m.lobbyChan != nil {
		m.currentLobby.Unsubscribe(views.SessionPlayerID(m.global), m.lobbyChan)
		m.lobbyChan = nil
	}
}

func (m *model) maxCursor() int {
	return cursorMode + len(m.snap.Guests)
}

const (
	cursorMaxPlayers = iota
	cursorVisibility
	cursorMode
	cursorFirstGuest
)

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.currentLobby == nil {
		cmd := m.goHome()
		return m, cmd
	}
	if cmd, handled := views.HandleCommonMsg(msg, &m.global); handled {
		return m, cmd
	}

	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	case lobbyMsg:
		if msg.src != m.lobbyChan {
			return m, nil
		}
		if msg.ended {
			return m.handleFeedEnd()
		}
		return m.handleLobbyEvent(msg.Event)
	}
	return m, nil
}

func (m *model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.showLeaveConfirm {
		return m.handleLeaveConfirm(msg.String())
	}

	self := m.global.Player
	switch msg.String() {
	case components.KeyEsc, "x", "q":
		m.showLeaveConfirm = true
	case "r":
		m.actionErr = views.PlayerError(m.global.RequestContext(), m.global.LobbyManager.ToggleReady(self))
		m.refresh()
	default:
		if m.snap.IsLeader(self) {
			m.handleLeaderKey(self, msg.String())
		}
	}
	return m, nil
}

func (m *model) handleLeaderKey(self *game.Player, key string) {
	if key == components.KeyEnter {
		m.kickSelectedGuest(self)
		return
	}
	switch dx, dy, _ := components.ArrowStep(key); {
	case dy != 0:
		m.cursor = components.StepCursor(m.cursor, dy, m.maxCursor())
	case dx != 0:
		m.adjustSetting(self, dx)
	}
}

func (m *model) kickSelectedGuest(self *game.Player) {
	guest := m.selectedGuest()
	if guest == nil {
		return
	}
	m.actionErr = views.PlayerError(m.global.RequestContext(), m.global.LobbyManager.Kick(self, guest))
	m.refresh()
}

func (m *model) goHome() tea.Cmd {
	return m.goHomeWith("")
}

func (m *model) goHomeWith(notice string) tea.Cmd {
	if m.leaving {
		return nil
	}
	m.leaving = true
	return router.NavigateHomeWithNotice(notice)
}

func (m *model) removalNotice() string {
	open, err := m.global.LobbyManager.FindLobbyByCode(m.currentLobby.Code())
	if err != nil || open != m.currentLobby {
		return ""
	}
	if leader := open.Snapshot().Leader.Player; leader != nil {
		return "You were removed from the lobby by " + leader.DisplayName() + "."
	}
	return "You were removed from the lobby."
}

func (m *model) handleLeaveConfirm(key string) (tea.Model, tea.Cmd) {
	switch {
	case components.IsYes(key):
		m.global.LobbyManager.LeaveLobby(m.global.Player)
		m.unsubscribe()
		cmd := m.goHome()
		return m, cmd
	case key == "n", key == "N", key == components.KeyEsc:
		m.showLeaveConfirm = false
	}
	return m, nil
}

func (m *model) adjustSetting(self *game.Player, delta int) {
	var err error
	switch s := m.snap; m.cursor {
	case cursorMaxPlayers:
		next := cycleSeats(s.Limit, delta, max(s.GameMinPlayers, s.Players()), s.GameMaxPlayers)
		if onlyChoice := next == s.Limit; onlyChoice {
			return
		}
		err = m.currentLobby.SetMaxPlayers(self, next)
	case cursorVisibility:
		err = m.currentLobby.SetPrivate(self, !s.Private)
	case cursorMode:
		err = m.currentLobby.SetRanked(self, !s.Ranked)
	default:
		return
	}
	m.actionErr = views.PlayerError(m.global.RequestContext(), err)
	m.refresh()
}

func (m *model) handleLobbyEvent(msg lobby.Event) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case lobby.EventLobbyClosed:
		return m.leaveForHome("")
	case lobby.EventGameStarted:
		return m.followStartedGame(msg)
	case lobby.EventSettingsUpdated, lobby.EventPlayersUpdated:
		return m.applyRosterChange()
	case lobby.EventUnknown:
	}
	return m, listenToLobbyBroadcaster(m.lobbyChan)
}

func (m *model) leaveForHome(notice string) (tea.Model, tea.Cmd) {
	m.unsubscribe()
	cmd := m.goHomeWith(notice)
	return m, cmd
}

func (m *model) followStartedGame(msg lobby.Event) (tea.Model, tea.Cmd) {
	table := msg.Seat(views.SessionPlayerID(m.global))
	if table == nil {
		slog.ErrorContext(m.global.RequestContext(), "GAME_STARTED carried no game engine")
		return m, listenToLobbyBroadcaster(m.lobbyChan)
	}
	m.unsubscribe()
	return m, router.NavigateToGame(m.snap.Slug, table)
}

func (m *model) applyRosterChange() (tea.Model, tea.Cmd) {
	playersBefore := m.snap.Players()
	m.refresh()
	if m.snap.Players() != playersBefore {
		m.actionErr = nil
	}
	if _, seated := m.snap.SeatOf(m.global.Player); !seated {
		return m.leaveForHome(m.removalNotice())
	}
	m.cursor = components.StepCursor(m.cursor, 0, m.maxCursor())
	return m, tea.Batch(listenToLobbyBroadcaster(m.lobbyChan), m.syncPlayer())
}

func (m *model) View() tea.View {
	if m.currentLobby == nil {
		return tea.NewView("No active lobby.")
	}
	return tea.NewView(views.RenderSeatedScreen(m.global.Terminal, "Lobby", m.actions(), m.renderContent))
}

var (
	leaveConfirmHints = []styles.Hint{{Key: "y", Label: "leave"}, {Key: "n", Label: "stay"}}
	guestHints        = []styles.Hint{{Key: "r", Label: "ready"}, {Key: components.KeyEsc, Label: "leave"}}
	settingsHints     = []styles.Hint{
		{Key: "↑/↓", Label: "select"}, {Key: "←/→", Label: "change"},
		{Key: "r", Label: "ready"}, {Key: components.KeyEsc, Label: "leave"},
	}
	kickHints = []styles.Hint{
		{Key: "↑/↓", Label: "select"}, {Key: components.KeyEnter, Label: "kick"},
		{Key: "r", Label: "ready"}, {Key: components.KeyEsc, Label: "leave"},
	}
)

func (m *model) actions() []styles.Hint {
	switch {
	case m.showLeaveConfirm:
		return leaveConfirmHints
	case !m.snap.IsLeader(m.global.Player):
		return guestHints
	case m.cursor >= cursorFirstGuest:
		return kickHints
	}
	return settingsHints
}

func (m *model) renderContent(height int) string {
	if m.showLeaveConfirm {
		return m.global.Palette().WarningText.Render("Leave the lobby?")
	}

	innerWidth := styles.InnerWidth(m.global.Width)
	isLeader := m.snap.IsLeader(m.global.Player)
	if m.actionErr == nil {
		return m.renderForm(isLeader, innerWidth, height)
	}
	errLine := views.ErrorLine(m.global.Palette(), m.actionErr, innerWidth)
	form := m.renderForm(isLeader, innerWidth, height-lg.Height(errLine)-1)
	return styles.JoinVertical(lg.Center, form, "", errLine)
}

const settingsRows = 6

const stackedGap = 2

func (m *model) renderForm(isLeader bool, innerWidth, maxHeight int) string {
	settingsStack := m.renderSettings(isLeader)
	rows := m.renderPlayerList(isLeader)
	focus := m.rosterFocus(isLeader)

	if styles.Width(settingsStack)+styles.ColumnGap+styles.Width(styles.JoinVertical(lg.Left, rows...)) > innerWidth {
		gap := min(max(maxHeight-settingsRows-len(rows), 0), stackedGap)
		players := styles.JoinVertical(lg.Left, capRoster(rows, maxHeight-settingsRows-gap, focus)...)
		return styles.JoinVertical(lg.Left, settingsStack, styles.MarginTop(gap, players))
	}
	players := styles.JoinVertical(lg.Left, capRoster(rows, maxHeight, focus)...)
	return styles.JoinHorizontal(lg.Top, settingsStack, strings.Repeat(" ", styles.ColumnGap), players)
}

func (m *model) rosterFocus(isLeader bool) int {
	if !isLeader || m.cursor < cursorFirstGuest {
		return -1
	}
	return rosterGuestRow + m.cursor - cursorFirstGuest
}

const rosterGuestRow = 2

func capRoster(rows []string, maxRows, focus int) []string {
	switch {
	case maxRows >= len(rows):
		return rows
	case maxRows <= 0:
		return nil
	}
	keep := maxRows - 1
	more := fmt.Sprintf("  ... and %d more", len(rows)-keep)
	if focus < keep || keep == 0 {
		return append(rows[:keep:keep], more)
	}
	return append(rows[:keep-1:keep-1], rows[focus], more)
}

func (m *model) renderSettings(isLeader bool) string {
	t := m.global.Palette()
	option := func(row int, label, value string, otherValues ...string) string {
		if !isLeader {
			return noRowCursor + label + ": " + value
		}
		return renderOption(t, m.cursor == row, label, value, otherValues...)
	}
	return styles.JoinVertical(lg.Left,
		"  "+t.SectionHeading.Render("Settings"),
		"  Lobby Code: "+t.LobbyCode.Render(m.snap.Code),
		noRowCursor+"Game: "+m.snap.GameName,
		option(cursorMaxPlayers, "Max Players", strconv.Itoa(m.snap.Limit)),
		option(cursorVisibility, "Visibility", visibilityLabel(m.snap.Private), visibilityLabel(!m.snap.Private)),
		option(cursorMode, "Mode", modeLabel(m.snap.Ranked)),
	)
}

func (m *model) renderPlayerList(isLeader bool) []string {
	t := m.global.Palette()
	guests := m.snap.Guests
	width := m.rosterNameWidth()
	rows := make([]string, 0, 2+len(guests))
	rows = append(rows,
		noRowCursor+t.SectionHeading.Render("Players")+t.Dim.Render(" (all ready starts the game)"),
		noRowCursor+t.HostTag.Render("[Leader]")+" "+m.seatCells(m.snap.Leader, width)+m.readyMark(m.snap.Leader))
	for i, g := range guests {
		rows = append(rows, m.renderGuest(g, width, isLeader && m.cursor == i+cursorFirstGuest))
	}
	return rows
}

func (m *model) rosterNameWidth() int {
	width := styles.Width(m.seatName(m.snap.Leader, math.MaxInt))
	for _, g := range m.snap.Guests {
		width = max(width, styles.Width(m.seatName(g, math.MaxInt)))
	}
	return width
}

func (m *model) seatName(seat lobby.SeatView, width int) string {
	return views.SeatName(seat.Player.DisplayName(), seat.Player.ID == views.SessionPlayerID(m.global), width)
}

func (m *model) seatCells(seat lobby.SeatView, nameWidth int) string {
	return styles.PadTruncate(m.seatName(seat, nameWidth), nameWidth) + fmt.Sprintf("  Elo %4d", seat.Elo)
}

func (m *model) renderGuest(g lobby.SeatView, nameWidth int, selected bool) string {
	const tag = "[Guest] "
	t, cells := m.global.Palette(), " "+m.seatCells(g, nameWidth)
	if selected {
		return t.PlayerItemSelected.Render(rowCursor+tag+cells) + m.readyMark(g)
	}
	return noRowCursor + t.GuestTag.Render(tag) + cells + m.readyMark(g)
}

func (m *model) readyMark(seat lobby.SeatView) string {
	const mark = "  ready"
	if !seat.Ready {
		return strings.Repeat(" ", len(mark))
	}
	return m.global.Palette().SuccessText.Render(mark)
}

func (m *model) IdleExempt() bool {
	if m.currentLobby == nil {
		return false
	}
	_, seated := m.snap.SeatOf(m.global.Player)
	return seated && time.Since(m.openedAt) < waitingTableIdleExemption
}

// The router's five idle minutes start when this ends: half an hour in all.
const waitingTableIdleExemption = 25 * time.Minute

var _ router.IdleExempt = (*model)(nil)

func (m *model) Close() {
	m.unsubscribe()
}
