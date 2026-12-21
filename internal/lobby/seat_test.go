package lobby

import (
	"testing"

	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLobby_SeatSubmitsOnlyAsItsOwnPlayer(t *testing.T) {
	t.Parallel()
	_, l, leader, guest := startedGame(t)
	engine := l.ActiveGame()

	onTurn, offTurn := leader, guest
	if engine.CurrentPlayerID() != leader.ID {
		onTurn, offTurn = guest, leader
	}

	off := l.Seat(offTurn.ID)
	require.NotNil(t, off)
	assert.Equal(t, offTurn.ID, off.PlayerID())
	require.Error(t, off.Submit(stubAction("pass")), "the off-turn seat cannot act for the seat on turn")
	assert.Equal(t, onTurn.ID, engine.CurrentPlayerID(), "a refused move changes nothing")

	require.NoError(t, l.Seat(onTurn.ID).Submit(stubAction("pass")))
	assert.Equal(t, offTurn.ID, engine.CurrentPlayerID())
}

func TestLobby_SeatIsNilWithoutALiveSeat(t *testing.T) {
	t.Parallel()

	t.Run("a waiting table", func(t *testing.T) {
		t.Parallel()
		_, l := newTestLobby(t, 2)
		assert.Nil(t, l.Seat(l.Snapshot().Leader.Player.ID))
	})

	t.Run("a player not at the table", func(t *testing.T) {
		t.Parallel()
		_, l, _, _ := startedGame(t)
		assert.Nil(t, l.Seat("stranger"))
	})

	t.Run("a seat the engine removed", func(t *testing.T) {
		t.Parallel()
		m, l := newTestLobby(t, 3)
		guests := []*game.Player{mockPlayer("p2", testutil.UID(2)), mockPlayer("p3", testutil.UID(3))}
		for _, g := range guests {
			require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), g)))
		}
		require.NoError(t, m.ToggleReady(l.Snapshot().Leader.Player))
		for _, g := range guests {
			require.NoError(t, m.ToggleReady(g))
		}
		l.ActiveGame().RemovePlayer(guests[0].ID)

		assert.Nil(t, l.Seat(guests[0].ID))
		assert.NotNil(t, l.Seat(guests[1].ID), "the seats still at the table are unaffected")
	})

	t.Run("a finished table", func(t *testing.T) {
		t.Parallel()
		_, l, leader, _ := startedGame(t)
		engine := l.ActiveGame()
		endHand(engine, stubWin)
		require.True(t, engine.IsFinished())

		assert.Nil(t, l.Seat(leader.ID))
	})
}

func TestEvent_SeatBindsTheGameThatStarted(t *testing.T) {
	t.Parallel()
	m, l := newTestLobby(t, 2)
	guest := mockPlayer("p2", testutil.UID(2))
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))
	ch, err := l.Subscribe(guest.ID)
	require.NoError(t, err)

	require.NoError(t, m.ToggleReady(l.Snapshot().Leader.Player))
	require.NoError(t, m.ToggleReady(guest))

	var started Event
	for ev := range ch {
		if ev.Type == EventGameStarted {
			started = ev
			break
		}
		assert.Nil(t, ev.Seat(guest.ID), "only the start event carries a table")
	}
	seat := started.Seat(guest.ID)
	require.NotNil(t, seat)
	assert.Equal(t, guest.ID, seat.PlayerID())
	snap, _, _ := seat.Frame(nil)
	assert.Equal(t, l.ActiveGame().Snapshot().Players, snap.Players, "the handle is on the table that started")
}
