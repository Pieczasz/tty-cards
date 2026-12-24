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

	"uuid"

	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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

			_, _ = m.Update(tuitest.Key("down"))
			_, _ = m.Update(tuitest.Key("right"))
			require.Equal(t, 3, m.Picker.Cursor)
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
