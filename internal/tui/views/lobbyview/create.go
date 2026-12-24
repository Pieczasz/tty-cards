package lobbyview

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/views"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
)

const (
	createCursorGame = iota
	createCursorPlayers
	createCursorVisibility
	createCursorMode
	createCursorSubmit
)

type createModel struct {
	global      router.GlobalContext
	err         error
	cursor      int
	isPrivate   bool
	isRanked    bool
	seatsAsked  int
	gameOptions []game.Module
	gameIndex   int
}

func NewCreate(global router.GlobalContext) tea.Model {
	return &createModel{
		global:      global,
		isPrivate:   true,
		seatsAsked:  defaultMaxPlayers,
		gameOptions: global.Games,
	}
}

func (m *createModel) Init() tea.Cmd {
	return nil
}

func (m *createModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if cmd, handled := views.HandleCommonMsg(msg, &m.global); handled {
		return m, cmd
	}
	if key, ok := msg.(tea.KeyPressMsg); ok {
		return m.handleKey(key)
	}
	return m, nil
}

func (m *createModel) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if cmd, ok := views.NavigateOn(key); ok {
		return m, cmd
	}
	if key == components.KeyEnter && m.cursor == createCursorSubmit {
		return m.createLobby()
	}
	switch dx, dy, _ := components.ArrowStep(key); {
	case dy != 0:
		m.cursor = components.StepCursor(m.cursor, dy, createCursorSubmit)
	case dx != 0:
		m.adjustSetting(dx)
	}
	return m, nil
}

func (m *createModel) adjustSetting(delta int) {
	switch m.cursor {
	case createCursorGame:
		m.gameIndex = components.CycleIndex(m.gameIndex, delta, len(m.gameOptions))
	case createCursorVisibility:
		m.isPrivate = !m.isPrivate
	case createCursorMode:
		m.isRanked = !m.isRanked
	case createCursorPlayers:
		minP, maxP := m.playerBounds()
		m.seatsAsked = cycleSeats(m.maxPlayers(), delta, minP, maxP)
	case createCursorSubmit:
	}
}

var errNoGames = errors.New("no games are available right now")

func (m *createModel) selectedGame() game.Module {
	if m.gameIndex < 0 || m.gameIndex >= len(m.gameOptions) {
		return game.Module{}
	}
	return m.gameOptions[m.gameIndex]
}

func (m *createModel) createLobby() (tea.Model, tea.Cmd) {
	slug := m.selectedGame().Slug
	if slug == "" {
		m.err = errNoGames
		return m, nil
	}

	l, err := m.global.LobbyManager.CreateLobby(m.global.Player,
		lobby.WithCardGame(slug),
		lobby.WithMaxPlayers(m.maxPlayers()),
		lobby.WithPrivate(m.isPrivate),
		lobby.WithRanked(m.isRanked),
	)
	if err != nil {
		m.err = views.PlayerError(m.global.RequestContext(), err)
		return m, nil
	}
	return m, router.NavigateToLobby(l)
}

const defaultMaxPlayers = 4

const (
	fallbackMinPlayers = 2
	fallbackMaxPlayers = 6
)

func (m *createModel) playerBounds() (minP, maxP int) {
	mod := m.selectedGame()
	if mod.Slug == "" {
		return fallbackMinPlayers, fallbackMaxPlayers
	}
	return mod.MinPlayers, mod.MaxPlayers
}

func cycleSeats(seats, delta, fewest, most int) int {
	return fewest + components.CycleIndex(seats-fewest, delta, most-fewest+1)
}

func (m *createModel) maxPlayers() int {
	minP, maxP := m.playerBounds()
	return max(min(m.seatsAsked, maxP), minP)
}

const (
	rowCursor   = "> "
	noRowCursor = "  "
)

func renderOption(t *styles.Theme, selected bool, label, value string, otherValues ...string) string {
	cursor, room := noRowCursor, roomForWidest(value, otherValues)
	if selected {
		cursor = rowCursor
		label = t.PlayerItemSelected.Render(label)
		value = t.PlayerItemSelected.Render(value)
	}
	return fmt.Sprintf("%s%s: < %s >%s", cursor, label, value, room)
}

func roomForWidest(value string, others []string) string {
	widest := styles.Width(value)
	for _, other := range others {
		widest = max(widest, styles.Width(other))
	}
	return strings.Repeat(" ", widest-styles.Width(value))
}

func visibilityLabel(private bool) string {
	if private {
		return "Private"
	}
	return "Public"
}

func modeLabel(ranked bool) string {
	if ranked {
		return "Ranked"
	}
	return "Casual"
}

func (m *createModel) View() tea.View {
	content := m.renderForm()
	if m.err != nil {
		errLine := views.ErrorLine(m.global.Palette(), m.err, styles.InnerWidth(m.global.Width))
		content = styles.JoinVertical(lg.Center, content, "", errLine)
	}
	return tea.NewView(views.RenderScreen(m.global.Terminal, "Create New Lobby", m.hints(),
		func(int) string { return content }))
}

var (
	createFieldHints  = []styles.Hint{{Key: "↑/↓", Label: "select"}, {Key: "←/→", Label: "change"}}
	createSubmitHints = []styles.Hint{{Key: "↑/↓", Label: "select"}, {Key: components.KeyEnter, Label: "create"}}
)

func (m *createModel) hints() []styles.Hint {
	if m.cursor == createCursorSubmit {
		return createSubmitHints
	}
	return createFieldHints
}

func (m *createModel) renderForm() string {
	t := m.global.Palette()
	on := func(row int) bool { return m.cursor == row }
	return styles.JoinVertical(lg.Left,
		renderOption(t, on(createCursorGame), "Game", m.gameName(), m.gameNames()...),
		renderOption(t, on(createCursorPlayers), "Max Players", strconv.Itoa(m.maxPlayers())),
		renderOption(t, on(createCursorVisibility), "Visibility", visibilityLabel(m.isPrivate), visibilityLabel(!m.isPrivate)),
		renderOption(t, on(createCursorMode), "Mode", modeLabel(m.isRanked)),
		"",
		m.renderSubmit(),
	)
}

func (m *createModel) gameName() string {
	if name := m.selectedGame().Name; name != "" {
		return name
	}
	return "none available"
}

func (m *createModel) gameNames() []string {
	names := make([]string, len(m.gameOptions))
	for i, option := range m.gameOptions {
		names[i] = option.Name
	}
	return names
}

func (m *createModel) renderSubmit() string {
	const button = "[ Create Lobby ]"
	if m.cursor != createCursorSubmit {
		return noRowCursor + button
	}
	return rowCursor + m.global.Palette().SuccessText.Render(button)
}
