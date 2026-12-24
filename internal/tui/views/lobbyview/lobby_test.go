package lobbyview

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/elo"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/crazyeight"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Pieczasz/tty-cards/internal/testutil"
)

const (
	testGameSlug = "crazy_eights"
	testGameName = "Crazy Eights"
)

func testUser(id uint64, name string) *db.User {
	return &db.User{ID: testutil.UID(id), Username: name}
}

func testGames() []game.Module {
	return []game.Module{{
		Name:       testGameName,
		Slug:       testGameSlug,
		MinPlayers: crazyeight.MinPlayers,
		MaxPlayers: crazyeight.MaxPlayers,
		Factory:    func() game.Rules { return &crazyeight.Rules{} },
	}}
}

func newManager(tb testing.TB) *lobby.Manager {
	tb.Helper()
	return lobby.NewManager(tb.Context(), nil, catalog.NewRegistry(catalog.Games))
}

func leaderView(t *testing.T) (*model, *lobby.Lobby) {
	t.Helper()
	manager := newManager(t)
	leaderUser := testUser(1, "alice")
	leader := lobby.NewPlayer(leaderUser)

	l, err := manager.CreateLobby(leader,
		lobby.WithCardGame(testGameSlug),
		lobby.WithMaxPlayers(4),
		lobby.WithPrivate(false),
	)
	require.NoError(t, err)

	global := router.GlobalContext{
		Player:       leader,
		LobbyManager: manager,
		Games:        testGames(),
		Width:        120,
		Height:       40,
	}
	m, ok := New(global, l).(*model)
	require.True(t, ok)
	return m, l
}

func startGame(t *testing.T, m *model, l *lobby.Lobby) lobby.Event {
	t.Helper()
	guest := addGuest(t, m, l, 2, "bob")
	require.NoError(t, m.global.LobbyManager.ToggleReady(l.Snapshot().Leader.Player))
	require.NoError(t, m.global.LobbyManager.ToggleReady(guest))
	t.Cleanup(l.ActiveGame().Close)
	for ev := range m.lobbyChan {
		if ev.Type == lobby.EventGameStarted {
			return ev
		}
	}
	t.Fatal("the lobby feed closed before the game started")
	return lobby.Event{}
}

func press(m *model, key string) (tea.Model, tea.Cmd) {
	return m.Update(tuitest.Key(key))
}

func routeOf(t *testing.T, cmd tea.Cmd) router.Route {
	t.Helper()
	require.NotNil(t, cmd)
	change, ok := cmd().(router.ChangeViewMsg)
	require.True(t, ok, "command did not produce a ChangeViewMsg")
	return change.ViewName
}

func TestHandleKey_GlobalShortcutsAreNotOffered(t *testing.T) {
	t.Parallel()
	m, _ := leaderView(t)

	out := tuitest.StripANSI(m.View().Content)
	assert.Contains(t, out, "esc leave")
	for _, action := range []string{"n new game", "f join game", "p profile", "t leaderboard"} {
		assert.NotContains(t, out, action)
	}

	for _, key := range []string{"n", "f", "p", "t"} {
		_, cmd := press(m, key)
		assert.Nil(t, cmd, "%q must not navigate", key)
		assert.NotNil(t, m.lobbyChan, "%q must keep the lobby subscription", key)
	}
}

func TestHandleKey_LeaveConfirmFlow(t *testing.T) {
	t.Parallel()
	m, _ := leaderView(t)

	_, cmd := press(m, "x")
	assert.True(t, m.showLeaveConfirm)
	assert.Nil(t, cmd, "asking for confirmation does not navigate")

	_, cmd = press(m, "n")
	assert.False(t, m.showLeaveConfirm)
	assert.Nil(t, cmd)
	assert.NotNil(t, m.lobbyChan)

	press(m, "x")
	_, cmd = press(m, "y")
	assert.Equal(t, router.RouteHome, routeOf(t, cmd))
	assert.Nil(t, m.lobbyChan)
}

func TestHandleKey_CursorStaysInBounds(t *testing.T) {
	t.Parallel()
	m, _ := leaderView(t)

	for range 10 {
		press(m, "k")
	}
	assert.Zero(t, m.cursor, "cursor never moves above the first row")

	for range 10 {
		press(m, "j")
	}
	assert.Equal(t, cursorMode, m.cursor, "with no guests the last row is the mode row")
}

func TestAdjustSetting_MaxPlayersCyclesThroughTheGamesSeatCounts(t *testing.T) {
	t.Parallel()
	m, l := leaderView(t)

	rulesMin, rulesMax := m.snap.GameMinPlayers, m.snap.GameMaxPlayers
	require.Equal(t, 2, rulesMin)
	require.Equal(t, 6, rulesMax)

	m.cursor = cursorMaxPlayers
	for _, step := range []struct {
		key  string
		want int
	}{{"l", 5}, {"l", rulesMax}, {"l", rulesMin}, {"h", rulesMax}} {
		press(m, step.key)
		assert.Equal(t, step.want, m.snap.Limit)
		assert.Equal(t, step.want, l.Snapshot().Limit, "the lobby is updated, not just the view")
	}
}

func TestAdjustSetting_TogglesVisibilityAndMode(t *testing.T) {
	t.Parallel()
	m, l := leaderView(t)

	m.cursor = cursorVisibility
	press(m, "l")
	assert.True(t, m.snap.Private)
	assert.True(t, l.Snapshot().Private)

	m.cursor = cursorMode
	press(m, "l")
	assert.True(t, m.snap.Ranked)
	assert.True(t, l.Snapshot().Ranked)
}

func TestRenderSettings_VisibilityMovesNothing(t *testing.T) {
	t.Parallel()
	m, _ := leaderView(t)
	t.Cleanup(m.Close)
	settings, players := columnOf(t, m, "Visibility"), columnOf(t, m, "[Leader]")

	m.cursor = cursorVisibility
	press(m, "l")
	assert.Equal(t, settings, columnOf(t, m, "Visibility"))
	assert.Equal(t, players, columnOf(t, m, "[Leader]"))
}

func TestRenderSettings_TheGameIsShownButNotOfferedAsASetting(t *testing.T) {
	t.Parallel()
	m, l := leaderView(t)
	t.Cleanup(m.Close)

	for range 10 {
		press(m, "k")
	}
	settings := tuitest.StripANSI(m.renderSettings(true))

	assert.Contains(t, settings, "\n  Game: "+l.Snapshot().GameName+" ", "the game row names the lobby's game")
	assert.NotContains(t, settings, "< "+l.Snapshot().GameName, "the game cannot change once the table exists")
	assert.Contains(t, settings, "> Max Players: <", "the top of the cursor is the first setting that changes")
}

func TestHandleLobbyEvent_ClosedGoesHome(t *testing.T) {
	t.Parallel()
	m, _ := leaderView(t)

	_, cmd := m.Update(lobbyMsg{Type: lobby.EventLobbyClosed, src: m.lobbyChan})
	require.NotNil(t, cmd)
	change, ok := cmd().(router.ChangeViewMsg)
	require.True(t, ok)
	assert.Equal(t, router.RouteHome, change.ViewName)
	assert.Empty(t, change.Payload.Notice, "nobody was removed from a closed table")
	assert.Nil(t, m.lobbyChan)
}

func TestView_RendersLobbyAndConfirmPopup(t *testing.T) {
	t.Parallel()
	m, _ := leaderView(t)

	out := tuitest.StripANSI(m.View().Content)
	assert.Contains(t, out, "alice")
	assert.Contains(t, out, "Max Players")
	assert.Contains(t, out, "esc leave")

	m.showLeaveConfirm = true
	assert.Contains(t, m.View().Content, "Leave the lobby?")
}

func TestView_TheLeaderIsShownHowToChangeSettingsAndKick(t *testing.T) {
	t.Parallel()
	for _, size := range tuitest.FitSizes {
		t.Run(size.Name, func(t *testing.T) {
			t.Parallel()
			m, l := leaderView(t)
			t.Cleanup(m.Close)
			m.global.Width, m.global.Height = size.Width, size.Height
			alone := tuitest.StripANSI(m.View().Content)
			assert.Contains(t, alone, "←/→ change")
			assert.Contains(t, alone, "↑/↓ select")
			assert.NotContains(t, alone, "kick", "there is nobody to kick")

			bob := addGuest(t, m, l, 2, "bob")
			m.cursor = cursorFirstGuest
			withGuest := m.View().Content
			assert.Contains(t, tuitest.StripANSI(withGuest), "enter kick")
			assert.LessOrEqual(t, lg.Height(withGuest), size.Height, "taller than the terminal")

			guestOut := tuitest.StripANSI(viewAs(t, m, l, bob).View().Content)
			assert.NotContains(t, guestOut, "kick", "a guest kicks nobody")
			assert.NotContains(t, guestOut, "←/→", "a guest changes no setting")
		})
	}
}

func TestView_TheLeaveConfirmFooterOffersOnlyItsOwnKeys(t *testing.T) {
	t.Parallel()
	m, _ := leaderView(t)
	t.Cleanup(m.Close)

	_, _ = press(m, "x")
	out := tuitest.StripANSI(m.View().Content)

	assert.NotContains(t, out, "r ready", "the confirmation ignores r")
	assert.NotContains(t, out, "esc leave", "esc does not answer the question")
	assert.Contains(t, out, "y leave · n stay")
}

func TestView_NoActiveLobby(t *testing.T) {
	t.Parallel()
	m, ok := New(router.GlobalContext{}, nil).(*model)
	require.True(t, ok)
	assert.Contains(t, m.View().Content, "No active lobby")
}

func TestUpdate_WithoutALobbyNavigatesHomeOnce(t *testing.T) {
	t.Parallel()

	m := &model{global: router.GlobalContext{}}

	_, cmd := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	require.NotNil(t, cmd, "the first message takes the player home")
	msg, ok := cmd().(router.ChangeViewMsg)
	require.True(t, ok)
	assert.Equal(t, router.RouteHome, msg.ViewName)

	for _, next := range []tea.Msg{
		tea.WindowSizeMsg{Width: 100, Height: 30},
		tuitest.Key("j"),
	} {
		_, cmd = m.Update(next)
		assert.Nil(t, cmd, "the navigation is asked for once, not on every message")
	}
}

func addGuest(t *testing.T, m *model, l *lobby.Lobby, id uint64, name string) *game.Player {
	t.Helper()
	g := lobby.NewPlayer(testUser(id, name))
	_, err := m.global.LobbyManager.JoinLobbyByCode(t.Context(), l.Code(), g)
	require.NoError(t, err)
	rosterChanged(m)
	return g
}

func everyoneLeaves(manager *lobby.Manager, l *lobby.Lobby) {
	table := l.Snapshot()
	for _, guest := range table.Guests {
		manager.LeaveLobby(guest.Player)
	}
	manager.LeaveLobby(table.Leader.Player)
}

func rosterChanged(m *model) {
	m.Update(lobbyMsg{Type: lobby.EventPlayersUpdated, src: m.lobbyChan})
}

func TestClose_IsIdempotent(t *testing.T) {
	t.Parallel()
	m, _ := leaderView(t)
	require.NotNil(t, m.lobbyChan)

	m.Close()
	assert.Nil(t, m.lobbyChan, "the first close releases the subscription")
	assert.NotPanics(t, m.Close, "and the second is a no-op")
}

func TestInit_ArmsTheLobbyListener(t *testing.T) {
	t.Parallel()
	m, l := leaderView(t)
	t.Cleanup(m.Close)

	cmd := m.Init()
	require.NotNil(t, cmd)

	require.NoError(t, l.SetPrivate(l.Snapshot().Leader.Player, true))

	msg, ok := cmd().(lobbyMsg)
	require.True(t, ok, "the listener must deliver lobby events as lobbyMsg")
	assert.Equal(t, lobby.EventSettingsUpdated, msg.Type)
}

func TestUpdate_DropsAnEventFromAnotherViewsFeed(t *testing.T) {
	t.Parallel()
	old, l := leaderView(t)
	t.Cleanup(old.Close)
	current, ok := New(old.global, l).(*model)
	require.True(t, ok)
	t.Cleanup(current.Close)

	_, cmd := current.Update(lobbyMsg{Type: lobby.EventPlayersUpdated, src: old.lobbyChan})

	assert.Nil(t, cmd, "a stale event must not arm a second listener")
}

func TestInit_APlayerNoLongerSeatedGoesHome(t *testing.T) {
	t.Parallel()
	leaderV, l := leaderView(t)
	t.Cleanup(leaderV.Close)
	bobUser := testUser(2, "bob")
	bob := lobby.NewPlayer(bobUser)
	_, err := leaderV.global.LobbyManager.JoinLobbyByCode(t.Context(), l.Code(), bob)
	require.NoError(t, err)
	require.NoError(t, leaderV.global.LobbyManager.Kick(l.Snapshot().Leader.Player, bob))

	g := leaderV.global
	g.Player = bob
	m, ok := New(g, l).(*model)
	require.True(t, ok)
	t.Cleanup(m.Close)

	cmd := m.Init()

	assert.Nil(t, m.lobbyChan, "the feed of a lobby the player is not in is released")
	// Checked before running cmd: on failure it is the listener, which blocks.
	require.True(t, m.leaving, "Init asked to leave")
	assert.Equal(t, router.RouteHome, routeOf(t, cmd))
}

func viewAs(t *testing.T, leaderV *model, l *lobby.Lobby, p *game.Player) *model {
	t.Helper()
	g := leaderV.global
	g.Player = p
	m, ok := New(g, l).(*model)
	require.True(t, ok)
	t.Cleanup(m.Close)
	return m
}

func assertInitGoesHome(t *testing.T, m *model) {
	t.Helper()
	cmd := m.Init()
	assert.Nil(t, m.lobbyChan, "the feed of a lobby the player is not in is released")
	// Checked before running cmd: on failure it is the listener, which blocks.
	require.True(t, m.leaving, "Init asked to leave")
	assert.Equal(t, router.RouteHome, routeOf(t, cmd))
}

func TestInit_AClosedTableGoesHome(t *testing.T) {
	t.Parallel()
	leaderV, l := leaderView(t)
	t.Cleanup(leaderV.Close)
	bobUser := testUser(2, "bob")
	bob := lobby.NewPlayer(bobUser)
	_, err := leaderV.global.LobbyManager.JoinLobbyByCode(t.Context(), l.Code(), bob)
	require.NoError(t, err)
	everyoneLeaves(leaderV.global.LobbyManager, l)

	assertInitGoesHome(t, viewAs(t, leaderV, l, bob))
}

func TestInit_ASoleLeadersClosedTableGoesHome(t *testing.T) {
	t.Parallel()
	leaderV, l := leaderView(t)
	leaderV.Close()
	leader := l.Snapshot().Leader.Player
	leaderV.global.LobbyManager.LeaveLobby(leader)

	assertInitGoesHome(t, viewAs(t, leaderV, l, leader))
}

func TestInit_AKickAfterTheViewWasBuiltGoesHome(t *testing.T) {
	t.Parallel()
	leaderV, l := leaderView(t)
	t.Cleanup(leaderV.Close)
	bobUser := testUser(2, "bob")
	bob := lobby.NewPlayer(bobUser)
	_, err := leaderV.global.LobbyManager.JoinLobbyByCode(t.Context(), l.Code(), bob)
	require.NoError(t, err)
	m := viewAs(t, leaderV, l, bob)
	require.NoError(t, leaderV.global.LobbyManager.Kick(l.Snapshot().Leader.Player, bob))

	assertInitGoesHome(t, m)
}

func TestFeedEnd_AKickedGuestGoesHome(t *testing.T) {
	t.Parallel()
	leaderV, l := leaderView(t)
	t.Cleanup(leaderV.Close)
	bobUser := testUser(2, "bob")
	bob := lobby.NewPlayer(bobUser)
	_, err := leaderV.global.LobbyManager.JoinLobbyByCode(t.Context(), l.Code(), bob)
	require.NoError(t, err)
	m := viewAs(t, leaderV, l, bob)
	require.NotNil(t, m.Init())
	listen := listenToLobbyBroadcaster(m.lobbyChan)

	require.NoError(t, leaderV.global.LobbyManager.Kick(l.Snapshot().Leader.Player, bob))

	_, cmd := m.Update(listen())
	require.NotNil(t, cmd)
	change, ok := cmd().(router.ChangeViewMsg)
	require.True(t, ok)
	assert.Equal(t, router.RouteHome, change.ViewName)
	assert.Equal(t, "You were removed from the lobby by alice.", change.Payload.Notice, "a kick says who")
	assert.Nil(t, m.lobbyChan)
}

func TestFeedEnd_StillSeatedSaysTheRosterStoppedUpdating(t *testing.T) {
	t.Parallel()
	m, _ := leaderView(t)
	t.Cleanup(m.Close)

	_, cmd := m.Update(lobbyMsg{src: m.lobbyChan, ended: true})

	assert.Nil(t, cmd)
	assert.False(t, m.leaving)
	assert.Nil(t, m.lobbyChan)
	require.Equal(t, errFeedLost, m.actionErr, "the cause is for the log, not the player")
	assert.Contains(t, m.View().Content, "rejoin the lobby")
}

func TestInit_WithoutALobbyGoesHome(t *testing.T) {
	t.Parallel()
	m, ok := New(router.GlobalContext{}, nil).(*model)
	require.True(t, ok)

	assert.Equal(t, router.RouteHome, routeOf(t, m.Init()))
}

func TestInit_ReconnectIntoAnActiveGameRoutesToTheTable(t *testing.T) {
	t.Parallel()
	m, l := leaderView(t)
	guest := addGuest(t, m, l, 2, "bob")

	require.NoError(t, m.global.LobbyManager.ToggleReady(l.Snapshot().Leader.Player))
	require.NoError(t, m.global.LobbyManager.ToggleReady(guest))
	engine := l.ActiveGame()
	require.NotNil(t, engine)
	t.Cleanup(engine.Close)

	cmd := m.Init()

	assert.Equal(t, router.GameRoute("crazy_eights"), routeOf(t, cmd))
	change, ok := cmd().(router.ChangeViewMsg)
	require.True(t, ok)
	assert.Equal(t, l.Snapshot().Leader.Player.ID, change.Payload.Table.PlayerID(), "the seat resumed is this session's own")
	assert.Nil(t, m.lobbyChan, "the lobby feed is released on the way to the table")
}

func TestHandleLobbyEvent_GameStartedRoutesToTheGameView(t *testing.T) {
	t.Parallel()
	m, l := leaderView(t)
	started := startGame(t, m, l)

	_, cmd := m.Update(lobbyMsg{Event: started, src: m.lobbyChan})

	require.NotNil(t, cmd)
	change, ok := cmd().(router.ChangeViewMsg)
	require.True(t, ok)
	assert.Equal(t, router.GameRoute("crazy_eights"), change.ViewName)
	require.NotNil(t, change.Payload.Table)
	assert.Equal(t, l.Snapshot().Leader.Player.ID, change.Payload.Table.PlayerID(), "the seat is bound to this session's player")
	assert.Nil(t, m.lobbyChan, "the lobby feed is released on the way to the table")
}

func TestHandleLobbyEvent_GameStartedWithoutAnEngineKeepsListening(t *testing.T) {
	t.Parallel()
	m, _ := leaderView(t)
	t.Cleanup(m.Close)

	_, cmd := m.Update(lobbyMsg{Type: lobby.EventGameStarted, src: m.lobbyChan})

	require.NotNil(t, cmd, "listener must stay armed")
	assert.NotNil(t, m.lobbyChan, "and the subscription is retained")
}

func TestHandleLobbyEvent_RefreshesSettingsAndClampsTheCursor(t *testing.T) {
	t.Parallel()

	for name, evType := range map[string]lobby.EventType{
		"settings updated": lobby.EventSettingsUpdated,
		"players updated":  lobby.EventPlayersUpdated,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, l := leaderView(t)
			t.Cleanup(m.Close)

			require.NoError(t, l.SetPrivate(l.Snapshot().Leader.Player, true))
			require.NoError(t, l.SetRanked(l.Snapshot().Leader.Player, true))
			require.NoError(t, l.SetMaxPlayers(l.Snapshot().Leader.Player, 5))
			m.cursor = cursorFirstGuest + 4

			_, cmd := m.Update(lobbyMsg{Type: evType, src: m.lobbyChan})

			require.NotNil(t, cmd, "the listener stays armed")
			assert.True(t, m.snap.Private)
			assert.True(t, m.snap.Ranked)
			assert.Equal(t, 5, m.snap.Limit)
			assert.Equal(t, cursorMode, m.cursor, "with no guests the last row is the mode row")
		})
	}
}

func TestHandleLobbyEvent_PlayerNoLongerInTheRosterGoesHomeOnce(t *testing.T) {
	t.Parallel()
	m, l := leaderView(t)
	guest := addGuest(t, m, l, 2, "bob")

	global := m.global
	global.Player = lobby.NewPlayer(testUser(2, "bob"))
	guestModel, ok := New(global, l).(*model)
	require.True(t, ok)

	require.NoError(t, m.global.LobbyManager.Kick(l.Snapshot().Leader.Player, guest))

	_, cmd := guestModel.Update(lobbyMsg{Type: lobby.EventPlayersUpdated, src: guestModel.lobbyChan})
	require.NotNil(t, cmd)
	change, ok := cmd().(router.ChangeViewMsg)
	require.True(t, ok)
	assert.Equal(t, router.RouteHome, change.ViewName)
	assert.Equal(t, "You were removed from the lobby by alice.", change.Payload.Notice, "a kick says who")
	assert.Nil(t, guestModel.lobbyChan)

	_, cmd = guestModel.Update(lobbyMsg{Type: lobby.EventPlayersUpdated, src: guestModel.lobbyChan})
	assert.Nil(t, cmd, "the navigation is asked for once, not on every event")

	m.Close()
}

func TestHandleKey_GuestCannotDriveTheForm(t *testing.T) {
	t.Parallel()
	m, l := leaderView(t)
	t.Cleanup(m.Close)
	addGuest(t, m, l, 2, "bob")

	global := m.global
	global.Player = lobby.NewPlayer(testUser(2, "bob"))
	guestModel, ok := New(global, l).(*model)
	require.True(t, ok)
	t.Cleanup(guestModel.Close)

	for _, key := range []string{"j", "k", "l", "h"} {
		press(guestModel, key)
	}

	assert.Zero(t, guestModel.cursor, "a guest has no cursor to move")
	assert.False(t, l.Snapshot().Private, "and no settings to change")
	assert.Equal(t, 4, l.Snapshot().Limit)
}

func TestHandleKey_EnterKicksTheSelectedGuest(t *testing.T) {
	t.Parallel()

	t.Run("the leader removes a guest", func(t *testing.T) {
		t.Parallel()
		m, l := leaderView(t)
		t.Cleanup(m.Close)
		addGuest(t, m, l, 2, "bob")
		require.Len(t, l.Snapshot().Guests, 1)

		m.cursor = cursorFirstGuest
		press(m, "enter")

		assert.Empty(t, l.Snapshot().Guests)
	})

	t.Run("a guest row with nobody on it", func(t *testing.T) {
		t.Parallel()
		m, l := leaderView(t)
		t.Cleanup(m.Close)

		m.cursor = cursorFirstGuest
		assert.NotPanics(t, func() { press(m, "enter") })
		assert.Empty(t, l.Snapshot().Guests)
	})

	t.Run("the lobby is already gone", func(t *testing.T) {
		t.Parallel()
		m, l := leaderView(t)
		addGuest(t, m, l, 2, "bob")
		m.cursor = cursorFirstGuest
		everyoneLeaves(m.global.LobbyManager, l)

		assert.NotPanics(t, func() { press(m, "enter") })
	})
}

func TestHandleKey_ReadyTogglesAndReportsFailure(t *testing.T) {
	t.Parallel()

	t.Run("a seated player toggles ready", func(t *testing.T) {
		t.Parallel()
		m, l := leaderView(t)
		t.Cleanup(m.Close)
		addGuest(t, m, l, 2, "bob")

		m.actionErr = assert.AnError
		press(m, "r")

		require.NoError(t, m.actionErr, "a successful toggle clears the last error")
		assert.True(t, l.Snapshot().Leader.Ready)
	})

	t.Run("a player with no seat is told why", func(t *testing.T) {
		t.Parallel()
		m, l := leaderView(t)
		t.Cleanup(m.Close)

		global := m.global
		global.Player = lobby.NewPlayer(testUser(3, "carol"))
		outsider, ok := New(global, l).(*model)
		require.True(t, ok)
		t.Cleanup(outsider.Close)

		press(outsider, "r")

		require.Error(t, outsider.actionErr)
		assert.Contains(t, outsider.View().Content, outsider.actionErr.Error(),
			"the failure is on screen, not only in the log")
	})
}

func TestAdjustSetting_RevertsWhenTheLobbyRejects(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		cursor int
		check  func(t *testing.T, m *model)
	}{
		{
			name: "max players", cursor: cursorMaxPlayers,
			check: func(t *testing.T, m *model) {
				t.Helper()
				assert.Equal(t, 4, m.snap.Limit)
			},
		},
		{
			name: "visibility", cursor: cursorVisibility,
			check: func(t *testing.T, m *model) {
				t.Helper()
				assert.False(t, m.snap.Private)
			},
		},
		{
			name: "mode", cursor: cursorMode,
			check: func(t *testing.T, m *model) {
				t.Helper()
				assert.False(t, m.snap.Ranked)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m, l := leaderView(t)
			t.Cleanup(m.Close)
			imposter := addGuest(t, m, l, 2, "bob")

			m.cursor = tt.cursor
			m.adjustSetting(imposter, +1)

			tt.check(t, m)
		})
	}
}

func TestAdjustSetting_MaxPlayersNeverGoesBelowTheSeatedRoster(t *testing.T) {
	t.Parallel()
	m, l := leaderView(t)
	t.Cleanup(m.Close)
	addGuest(t, m, l, 2, "bob")
	addGuest(t, m, l, 3, "carol")
	require.Equal(t, 3, l.Snapshot().Players())

	m.cursor = cursorMaxPlayers
	for _, want := range []int{3, m.snap.GameMaxPlayers} {
		press(m, "h")
		assert.Equal(t, want, m.snap.Limit, "the fewest is the roster, not the rules minimum")
		assert.Equal(t, want, l.Snapshot().Limit)
	}
}

func TestAdjustSetting_AFullTableKeepsItsReadyMarks(t *testing.T) {
	t.Parallel()
	m, l := leaderView(t)
	t.Cleanup(m.Close)
	require.NoError(t, l.SetMaxPlayers(m.global.Player, m.snap.GameMaxPlayers))
	for i, name := range []string{"bob", "carol", "dave", "erin", "frank"} {
		addGuest(t, m, l, uint64(i)+2, name)
	}
	require.Equal(t, m.snap.GameMaxPlayers, l.Snapshot().Players())
	press(m, "r")
	require.True(t, l.Snapshot().Leader.Ready)

	m.cursor = cursorMaxPlayers
	press(m, "l")
	press(m, "h")

	assert.Equal(t, m.snap.GameMaxPlayers, l.Snapshot().Limit)
	assert.True(t, l.Snapshot().Leader.Ready, "there is no other seat count, so nothing changed")
}

func TestUpdate_HandlesResizesAndIgnoresTheRest(t *testing.T) {
	t.Parallel()
	m, _ := leaderView(t)
	t.Cleanup(m.Close)

	_, cmd := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	assert.Nil(t, cmd)
	assert.Equal(t, 100, m.global.Width)
	assert.Equal(t, 30, m.global.Height)

	_, cmd = m.Update(refreshMsg{})
	assert.Nil(t, cmd, "a message this view knows nothing about does nothing")
}

func TestNew_AChangeWhileTheViewOpensIsInTheSnapshotOrOnTheFeed(t *testing.T) {
	t.Parallel()
	first, l := leaderView(t)
	first.Close()
	leader := l.Snapshot().Leader.Player
	for i := range 20000 {
		private := i%2 == 0
		together := make(chan struct{})
		var changing sync.WaitGroup
		changing.Go(func() {
			<-together
			assert.NoError(t, l.SetPrivate(leader, private))
		})
		close(together)
		m, ok := New(first.global, l).(*model)
		changing.Wait()

		require.True(t, ok)
		require.True(t, m.snap.Private == private || len(m.lobbyChan) > 0,
			"the change is on neither the first frame nor the feed")
		m.Close()
	}
}

func TestNew_ReportsASubscriptionFailure(t *testing.T) {
	t.Parallel()
	m, l := leaderView(t)
	m.Close()
	everyoneLeaves(m.global.LobbyManager, l)

	broken, ok := New(m.global, l).(*model)
	require.True(t, ok)

	require.Error(t, broken.actionErr)
	assert.Contains(t, broken.actionErr.Error(), "rejoin the lobby")
	assert.Nil(t, broken.lobbyChan)
	assert.Contains(t, broken.View().Content, "rejoin the lobby")
	assert.NotPanics(t, broken.Close, "there is nothing to release, and that is fine")
}

func TestRenderPlayerList(t *testing.T) {
	t.Parallel()
	m, l := leaderView(t)
	t.Cleanup(m.Close)
	bob := addGuest(t, m, l, 2, "bob")
	addGuest(t, m, l, 3, "carol")
	require.NoError(t, m.global.LobbyManager.ToggleReady(bob))
	rosterChanged(m)

	m.cursor = cursorFirstGuest

	leaderRows := m.renderPlayerList(true)
	require.Len(t, leaderRows, 4, "a heading, the leader and one row per guest")
	assert.Contains(t, leaderRows[1], "[Leader]")
	assert.Contains(t, leaderRows[1], "alice")
	assert.Contains(t, leaderRows[1], fmt.Sprintf("Elo %4d", elo.ToUint32(elo.DefaultRating)))
	assert.NotContains(t, leaderRows[1], "ready", "the leader has not readied up")
	assert.Contains(t, leaderRows[2], "> ", "the cursor marks the guest the kick key would take")
	assert.Contains(t, leaderRows[2], "bob")
	assert.Contains(t, leaderRows[2], "ready")
	assert.NotContains(t, leaderRows[3], "> ")
	assert.NotContains(t, leaderRows[3], "ready", "carol has not")

	guestRows := m.renderPlayerList(false)
	for _, row := range guestRows {
		assert.NotContains(t, row, "> ", "only the leader can kick, so only they get a cursor")
	}
}

func TestRenderForm_StacksWhenTheColumnsDoNotFit(t *testing.T) {
	t.Parallel()
	m, l := leaderView(t)
	t.Cleanup(m.Close)
	addGuest(t, m, l, 2, "bob")

	wide := m.renderForm(true, 200, 40)
	narrow := m.renderForm(true, 30, 40)

	assert.Greater(t, lg.Height(narrow), lg.Height(wide), "the narrow layout stacks the columns")
	assert.LessOrEqual(t, lg.Width(narrow), lg.Width(wide), "and never gets wider for it")
}

func TestLobbyView_IdleExemptWhileWaitingAtTheTable(t *testing.T) {
	t.Parallel()
	alone, _ := leaderView(t)
	t.Cleanup(alone.Close)
	assert.True(t, alone.IdleExempt(), "a host waiting alone for a stranger is not idle")

	filling, l := leaderView(t)
	t.Cleanup(filling.Close)
	addGuest(t, filling, l, 2, "guest")
	assert.True(t, filling.IdleExempt(), "watching a filling roster is not idle")

	assert.False(t, (&model{}).IdleExempt(), "no lobby is a menu")
}

func TestLobbyView_AKickedViewIsNotIdleExempt(t *testing.T) {
	t.Parallel()
	leaderV, l := leaderView(t)
	t.Cleanup(leaderV.Close)
	bob := lobby.NewPlayer(testUser(2, "bob"))
	_, err := leaderV.global.LobbyManager.JoinLobbyByCode(t.Context(), l.Code(), bob)
	require.NoError(t, err)
	m := viewAs(t, leaderV, l, bob)
	require.NoError(t, leaderV.global.LobbyManager.Kick(l.Snapshot().Leader.Player, bob))
	m.refresh()

	assert.False(t, m.IdleExempt(), "a lobby the player is not seated in holds nothing for them")
}

func TestLobbyView_AWaitingTableStopsBeingIdleExemptAfterHalfAnHour(t *testing.T) {
	t.Parallel()
	for _, guests := range []int{0, 1} {
		t.Run(fmt.Sprintf("%d guests", guests), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				m, l := leaderView(t)
				t.Cleanup(m.Close)
				for i := range guests {
					addGuest(t, m, l, uint64(i+2), "guest")
				}

				time.Sleep(waitingTableIdleExemption - time.Second)
				assert.True(t, m.IdleExempt())

				time.Sleep(time.Second)
				assert.False(t, m.IdleExempt(), "a parked account would hold its session and the table forever")
			})
		})
	}
}

func TestLobbyView_FitsTheTerminal(t *testing.T) {
	t.Parallel()
	for _, size := range tuitest.FitSizes {
		t.Run(size.Name, func(t *testing.T) {
			t.Parallel()
			m, l := leaderView(t)
			t.Cleanup(m.Close)
			require.NoError(t, l.SetMaxPlayers(l.Snapshot().Leader.Player, 6))
			for i := 2; i <= 6; i++ {
				addGuest(t, m, l, uint64(i), fmt.Sprintf("player-number-%02d", i))
			}
			m.global.Theme = styles.NewTheme(true)
			m.global.Width, m.global.Height = size.Width, size.Height
			m.actionErr = errors.New("live updates unavailable, rejoin the lobby")

			out := m.View().Content

			assert.LessOrEqual(t, lg.Width(out), size.Width, "wider than the terminal")
			assert.LessOrEqual(t, lg.Height(out), size.Height, "taller than the terminal")
			assert.Contains(t, tuitest.StripANSI(out), "Error: live updates unavailable, rejoin the lobby")
		})
	}
}

func rowWith(t *testing.T, out, text string) string {
	t.Helper()
	for line := range strings.Lines(out) {
		if strings.Contains(line, text) {
			return line
		}
	}
	require.Failf(t, "not on screen", "%q is missing from:\n%s", text, out)
	return ""
}

func TestView_YourOwnRowSaysSoWithTheLongestNameAtEverySize(t *testing.T) {
	t.Parallel()
	const longest = "sixteen_chars_me"
	leaderV, l := leaderView(t)
	t.Cleanup(leaderV.Close)
	guest := viewAs(t, leaderV, l, addGuest(t, leaderV, l, 2, longest))

	for _, size := range tuitest.FitSizes {
		for m, you := range map[*model]string{leaderV: "[Leader] alice (you) ", guest: "[Guest]  " + longest + " (you)  Elo "} {
			m.global.Width, m.global.Height = size.Width, size.Height
			out := tuitest.StripANSI(m.View().Content)
			assert.Contains(t, out, you, size.Name)
			assert.Equal(t, 1, strings.Count(out, "(you)"), size.Name)
			assert.Contains(t, out, "Players (all ready starts the game)", size.Name)
			assert.LessOrEqual(t, lg.Width(out), size.Width, size.Name)
		}
	}
}

func TestRenderSettings_OnlyTheLeaderSeesValuesToChange(t *testing.T) {
	t.Parallel()
	m, _ := leaderView(t)
	t.Cleanup(m.Close)

	assert.Contains(t, tuitest.StripANSI(m.renderSettings(true)), "Max Players: < 4 >")
	guest := tuitest.StripANSI(m.renderSettings(false))
	for _, plain := range []string{"Max Players: 4", "Visibility: Public", "Mode: Casual"} {
		assert.Contains(t, guest, plain)
	}
	assert.NotContains(t, guest, "<")
}

func TestView_TheSelectedGuestsNameIsHighlighted(t *testing.T) {
	t.Parallel()
	m := minimumLobby(t, "bob", "carol")
	m.cursor = cursorFirstGuest
	highlighted, _, _ := strings.Cut(m.global.Theme.PlayerItemSelected.Render("|"), "|")

	out := m.View().Content

	beforeTheName, _, _ := strings.Cut(rowWith(t, out, "bob"), "bob")
	assert.Greater(t, strings.LastIndex(beforeTheName, highlighted), strings.LastIndex(beforeTheName, "\x1b[m"),
		"the highlight stops before the name: %q", beforeTheName)
	assert.NotContains(t, rowWith(t, out, "carol"), highlighted)
}

func TestView_TheErrorIsCentredUnderTheFormAndWraps(t *testing.T) {
	t.Parallel()
	m := minimumLobby(t, "bob")
	m.actionErr = errors.New("short")
	left, right := framedLine(t, tuitest.StripANSI(m.View().Content), "Error: short")
	assert.InDelta(t, left, right, 1)

	m.actionErr = errors.New(strings.Repeat("words ", 15) + "end")
	out := tuitest.StripANSI(m.View().Content)
	assert.LessOrEqual(t, lg.Width(out), styles.MinWidth)
	assert.Contains(t, out, "end")
}

func TestCapRoster_TrimsToItsBudgetAndSaysHowManyItHid(t *testing.T) {
	t.Parallel()

	rows := []string{"heading", "leader", "guest1", "guest2", "guest3"}

	for _, tc := range []struct {
		name    string
		maxRows int
		focus   int
		want    []string
	}{
		{name: "everything fits", maxRows: 5, focus: -1, want: rows},
		{name: "more room than rows", maxRows: 9, focus: 4, want: rows},
		{name: "one row short", maxRows: 4, focus: -1, want: []string{"heading", "leader", "guest1", "  ... and 2 more"}},
		{name: "a visible focus", maxRows: 4, focus: 2, want: []string{"heading", "leader", "guest1", "  ... and 2 more"}},
		{name: "a hidden focus is drawn", maxRows: 4, focus: 4, want: []string{"heading", "leader", "guest3", "  ... and 2 more"}},
		{name: "a hidden focus in a tight budget", maxRows: 2, focus: 3, want: []string{"guest2", "  ... and 4 more"}},
		{name: "only the heading fits", maxRows: 1, focus: 3, want: []string{"  ... and 5 more"}},
		{name: "no room at all", maxRows: 0, focus: -1},
		{name: "a negative budget", maxRows: -3, focus: -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := capRoster(slices.Clone(rows), tc.maxRows, tc.focus)

			assert.Equal(t, tc.want, got)
			assert.LessOrEqual(t, len(got), max(tc.maxRows, 0), "never more rows than it was given")
		})
	}
}

func TestView_AReadyMarkStaysOnItsPlayersRowAt80x24(t *testing.T) {
	t.Parallel()
	m, l := leaderView(t)
	t.Cleanup(m.Close)
	require.NoError(t, l.SetMaxPlayers(l.Snapshot().Leader.Player, 6))
	for i := 2; i <= 4; i++ {
		g := addGuest(t, m, l, uint64(i), fmt.Sprintf("load_%04d", i))
		require.NoError(t, m.global.LobbyManager.ToggleReady(g))
	}
	rosterChanged(m)
	m.global.Theme = styles.NewTheme(true)
	m.global.Width, m.global.Height = 80, 24

	out := tuitest.StripANSI(m.View().Content)

	for i := 2; i <= 4; i++ {
		name := fmt.Sprintf("load_%04d", i)
		row := slices.IndexFunc(strings.Split(out, "\n"), func(line string) bool { return strings.Contains(line, name) })
		require.GreaterOrEqual(t, row, 0, "%s is on the roster", name)
		assert.Contains(t, strings.Split(out, "\n")[row], "ready", "%s's ready mark wrapped off its row:\n%s", name, out)
	}
}

func TestLobbyEvent_ReseatedPlayerUpdatesTheSession(t *testing.T) {
	t.Parallel()
	m, l := leaderView(t)
	t.Cleanup(m.Close)
	seat := l.Snapshot().Leader.Player
	m.global.Player = lobby.NewPlayer(testUser(1, "alice"))
	require.NotSame(t, seat, m.global.Player)

	_, cmd := m.Update(lobbyMsg{Type: lobby.EventPlayersUpdated, src: m.lobbyChan})

	require.NotNil(t, cmd)
	batch, ok := cmd().(tea.BatchMsg)
	require.True(t, ok, "the feed listener and the player update")
	require.Len(t, batch, 2)
	// batch[0] is the feed listener, which blocks until the next event.
	assert.Equal(t, router.PlayerUpdatedMsg{Player: seat}, batch[1]())
	assert.Same(t, seat, m.global.Player, "the view acts as the reseated player at once")

	assert.Nil(t, m.syncPlayer(), "an unchanged seat was announced again")
}

func minimumLobby(t *testing.T, guests ...string) *model {
	t.Helper()
	m, l := leaderView(t)
	t.Cleanup(m.Close)
	require.NoError(t, l.SetMaxPlayers(l.Snapshot().Leader.Player, 6))
	for i, name := range guests {
		addGuest(t, m, l, uint64(i+2), name)
	}
	m.global.Theme = styles.NewTheme(true)
	m.global.Width, m.global.Height = styles.MinWidth, styles.MinHeight
	return m
}

func TestView_TheRosterShowsItsPlayersAtTheMinimumSize(t *testing.T) {
	t.Parallel()
	m := minimumLobby(t, "bob")

	out := tuitest.StripANSI(m.View().Content)

	assert.Contains(t, out, "alice", "the leader is hidden:\n%s", out)
	assert.Contains(t, out, "bob", "the guest is hidden:\n%s", out)
	assert.NotContains(t, out, "more", out)
	assert.LessOrEqual(t, lg.Height(out), styles.MinHeight, "taller than the terminal")
}

func TestView_TheSelectedGuestIsAlwaysDrawn(t *testing.T) {
	t.Parallel()
	guests := []string{"bob", "carol", "dave", "erin", "frank"}
	m := minimumLobby(t, guests...)

	for i, name := range guests {
		m.cursor = cursorFirstGuest + i
		out := tuitest.StripANSI(m.View().Content)
		lines := strings.Split(out, "\n")
		line := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, name) })
		require.GreaterOrEqual(t, line, 0, "the cursor is on %s, whose row is not drawn:\n%s", name, out)
		assert.Contains(t, lines[line], "> ", "%s's row carries the cursor", name)
		assert.LessOrEqual(t, lg.Height(out), styles.MinHeight, "taller than the terminal")
	}
}

func placeOf(t *testing.T, out, needle string) (row, col int) {
	t.Helper()
	for i, line := range strings.Split(out, "\n") {
		if before, _, ok := strings.Cut(line, needle); ok {
			return i, lg.Width(before)
		}
	}
	require.Failf(t, "not on screen", "%q is missing from:\n%s", needle, out)
	return 0, 0
}

func TestView_AReadyToggleDoesNotMoveTheForm(t *testing.T) {
	t.Parallel()
	sizes := append([]tuitest.Size{{Name: "100x30", Width: 100, Height: 30}}, tuitest.FitSizes...)
	for _, size := range sizes {
		t.Run(size.Name, func(t *testing.T) {
			t.Parallel()
			m, l := leaderView(t)
			t.Cleanup(m.Close)
			addGuest(t, m, l, 2, "bob")
			guest := addGuest(t, m, l, 3, "a-much-longer-name")
			m.global.Theme = styles.NewTheme(true)
			m.global.Width, m.global.Height = size.Width, size.Height
			before := tuitest.StripANSI(m.View().Content)

			require.NoError(t, m.global.LobbyManager.ToggleReady(guest))
			rosterChanged(m)
			after := tuitest.StripANSI(m.View().Content)
			require.Contains(t, after, "  ready", "the guest has to be ready for this to mean anything")

			for _, heading := range []string{"Settings", "Players"} {
				wasRow, wasCol := placeOf(t, before, heading)
				row, col := placeOf(t, after, heading)
				assert.Equal(t, wasRow, row, "%s moved rows:\n%s\n%s", heading, before, after)
				assert.Equal(t, wasCol, col, "%s moved sideways:\n%s\n%s", heading, before, after)
			}
		})
	}
}

func TestKick_FollowsThePickedGuestNotTheRow(t *testing.T) {
	t.Parallel()
	m, l := leaderView(t)
	t.Cleanup(m.Close)
	bob := addGuest(t, m, l, 2, "bob")
	addGuest(t, m, l, 3, "carol")
	addGuest(t, m, l, 4, "dave")
	guests := func() []string {
		var names []string
		for _, g := range l.Snapshot().Guests {
			names = append(names, g.Player.DisplayName())
		}
		return names
	}

	m.cursor = cursorFirstGuest + 1
	m.global.LobbyManager.LeaveLobby(bob)
	rosterChanged(m)
	press(m, "enter")
	require.Equal(t, []string{"dave"}, guests(), "carol was picked, whatever row carol is on now")

	press(m, "enter")
	assert.Equal(t, []string{"dave"}, guests(), "a second enter must not reach whoever moved up")
}

func TestLobby_ARefusalGoesOnceTheSeatsChange(t *testing.T) {
	t.Parallel()
	m, _ := leaderView(t)
	t.Cleanup(m.Close)
	deliverEverything := func() {
		for len(m.lobbyChan) > 0 {
			_, _ = m.Update(lobbyMsg{Event: <-m.lobbyChan, src: m.lobbyChan})
		}
	}
	press(m, "r")
	deliverEverything()
	require.Contains(t, m.View().Content, "need at least 2 players", "the refused start's own event leaves it up")

	guest := lobby.NewPlayer(testUser(2, "bob"))
	_, err := m.global.LobbyManager.JoinLobbyByCode(t.Context(), m.snap.Code, guest)
	require.NoError(t, err)
	deliverEverything()

	require.Contains(t, m.View().Content, "bob")
	assert.NotContains(t, m.View().Content, "need at least 2 players")
}
