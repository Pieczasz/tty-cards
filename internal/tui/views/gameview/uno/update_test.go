package uno

import (
	"strconv"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	logic "github.com/Pieczasz/tty-cards/internal/game/uno"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
	"github.com/Pieczasz/tty-cards/internal/tui/views"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview"

	"uuid"

	tea "charm.land/bubbletea/v2"

	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUpdate_Navigation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		keys       []string
		wantCursor int
	}{
		{name: "right", keys: []string{"l"}, wantCursor: 1},
		{name: "right then left", keys: []string{"l", "h"}, wantCursor: 0},
		{name: "left stops at the first card", keys: []string{"h"}, wantCursor: 0},
		{name: "right stops at the last card", keys: []string{"l", "l", "l"}, wantCursor: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var m tea.Model = &model{Base: gameview.BaseState{Hand: []deck.Card{{Rank: deck.Two, Suit: logic.ColorRed}, {Rank: deck.Three, Suit: logic.ColorBlue}, {Rank: deck.Four, Suit: logic.ColorGreen}}}}
			for _, k := range tt.keys {
				m, _ = m.Update(tuitest.Key(k))
			}
			assert.Equal(t, tt.wantCursor, m.(*model).Selected)
		})
	}
}

func TestUpdate_ColorPicking(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		keys       []string
		wantCursor int
	}{
		{name: "right", keys: []string{"l"}, wantCursor: 1},
		{name: "down", keys: []string{"j"}, wantCursor: 2},
		{name: "right then down", keys: []string{"l", "j"}, wantCursor: 3},
		{name: "down then up", keys: []string{"j", "k"}, wantCursor: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := &model{Picker: colorPicker}
			m.Picker.Show()
			var tm tea.Model = m
			for _, k := range tt.keys {
				tm, _ = tm.Update(tuitest.Key(k))
			}
			assert.Equal(t, tt.wantCursor, tm.(*model).Picker.Cursor)
		})
	}
}

func tableOnTurn(t *testing.T) (*game.Engine, *model) {
	t.Helper()
	players := testutil.NamedPlayers("alice", "bob", "carol")
	engine := game.NewEngine(&logic.Rules{}, players)
	require.NoError(t, engine.Start())
	t.Cleanup(engine.Close)

	id, err := uuid.Parse(engine.CurrentPlayerID())
	require.NoError(t, err)

	global := router.GlobalContext{
		Player:       lobby.NewPlayer(&db.User{ID: id, Username: "hero"}),
		LobbyManager: lobby.NewManager(t.Context(), nil, game.NewRegistry()),
	}
	m, ok := New(global, game.Bind(engine, views.SessionPlayerID(global)), "uno").(*model)
	require.True(t, ok)
	require.True(t, m.Base.MyTurn, "the view has to be bound to the seat on turn")
	return engine, m
}

func TestSyncState_ClosesTheColourPickerWhenTheTurnIsLost(t *testing.T) {
	t.Parallel()
	engine, m := tableOnTurn(t)

	m.Picker.Open = true
	m.Picker.Cursor = 2
	require.NoError(t, engine.SubmitAction(m.HeroID(), logic.ActionDrawCard{}))
	m.syncState()

	require.False(t, m.Base.MyTurn, "drawing passes the turn on")
	assert.False(t, m.Picker.Open, "the picker cannot outlive the turn it belongs to")
}

func TestSyncState_KeepsTheColourPickerWhileTheTurnIsStillYours(t *testing.T) {
	t.Parallel()
	_, m := tableOnTurn(t)

	m.Picker.Open = true
	m.syncState()

	assert.True(t, m.Picker.Open, "a refresh mid-turn must not close the picker")
}

func TestInit_ArmsBothTheFeedAndTheClock(t *testing.T) {
	t.Parallel()
	_, m := tableOnTurn(t)

	assert.NotNil(t, m.Init())
}

func TestHandleEscape_CancelsThePickerBeforeLeavingTheTable(t *testing.T) {
	t.Parallel()
	_, m := tableOnTurn(t)
	m.Picker.Open = true

	_, cmd := m.Update(tuitest.Key("esc"))
	require.Nil(t, cmd, "the first esc only closes the picker")
	assert.False(t, m.Picker.Open)

	_, cmd = m.Update(tuitest.Key("esc"))
	require.Nil(t, cmd, "the second esc asks before forfeiting")
	assert.Contains(t, m.View().Content, "forfeit")

	_, cmd = m.Update(tuitest.Key("y"))
	assert.NotNil(t, cmd, "y leaves the table")
}

func TestHandleEnter_AWildOpensThePickerAndTheNextEnterCommits(t *testing.T) {
	t.Parallel()

	for _, rank := range []deck.Rank{logic.Wild, logic.WildDrawFour} {
		t.Run(strconv.Itoa(int(rank)), func(t *testing.T) {
			t.Parallel()
			m := &model{Picker: colorPicker}
			m.Base.MyTurn = true
			m.Base.Hand = []deck.Card{{Rank: rank}}

			_, _ = m.Update(tuitest.Key("enter"))
			require.True(t, m.Picker.Open, "a wild asks which colour it becomes")
			require.Equal(t, 0, m.Picker.Cursor, "the picker opens on the first colour")

			m.Picker.Cursor = 3
			_, _ = m.Update(tuitest.Key("enter"))
			assert.False(t, m.Picker.Open, "committing closes the picker whatever the engine says")
			assert.Error(t, m.ActionErr)
		})
	}
}

func TestHandleEnter_AnOrdinaryCardIsPlayedStraightAway(t *testing.T) {
	t.Parallel()
	_, m := tableOnTurn(t)
	m.Base.Hand = []deck.Card{{Rank: logic.Zero, Suit: logic.ColorRed}}
	m.Selected = 0

	_, _ = m.Update(tuitest.Key("enter"))
	assert.False(t, m.Picker.Open, "only a wild opens the picker")
}

func TestHandleDraw_OnlyActsOnYourOwnTurn(t *testing.T) {
	t.Parallel()
	engine, m := tableOnTurn(t)

	before := engine.Snapshot().DeckSize
	_, _ = m.Update(tuitest.Key("d"))
	require.NoError(t, m.ActionErr)
	require.Less(t, engine.Snapshot().DeckSize, before, "drawing takes a card off the stock")

	m.syncState()
	require.False(t, m.Base.MyTurn, "drawing passes the turn on")

	after := engine.Snapshot().DeckSize
	_, _ = m.Update(tuitest.Key("d"))
	assert.Equal(t, after, engine.Snapshot().DeckSize, "d off-turn must not reach the engine")
}

func TestSelectDigit_IsIgnoredWhileThePickerIsOpen(t *testing.T) {
	t.Parallel()
	m := &model{Picker: colorPicker}
	m.Base.Hand = make([]deck.Card, 5)

	_, _ = m.Update(tuitest.Key("3"))
	require.Equal(t, 3, m.Selected)

	m.Picker.Open = true
	_, _ = m.Update(tuitest.Key("1"))
	assert.Equal(t, 3, m.Selected, "the hand cursor is frozen behind the picker")
}

func TestHandleEnter_IgnoresAColorCursorOutOfRange(t *testing.T) {
	t.Parallel()
	_, m := tableOnTurn(t)
	m.Picker.Open = true
	m.Picker.Cursor = len(colorPicker.Choices)

	_, _ = m.Update(tuitest.Key("enter"))
	assert.True(t, m.Picker.Open, "nothing was committed, so the picker stays open")
}

func TestHandleEnter_LeavesAFinishedGame(t *testing.T) {
	t.Parallel()
	m := &model{Picker: colorPicker}
	m.Base.Phase = game.Finished

	_, cmd := m.Update(tuitest.Key("enter"))
	assert.NotNil(t, cmd)
}
