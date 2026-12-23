package lobby

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type heldTable struct {
	m               *Manager
	l               *Lobby
	engine          *game.Engine
	staying, absent *game.Player
}

func tableWithOneAbsentee(t *testing.T) heldTable {
	t.Helper()
	m := newTestManager(t, nil)
	staying, absent := mockPlayer("staying", testutil.UID(1)), mockPlayer("absent", testutil.UID(2))
	l, err := m.CreateLobby(staying, WithMaxPlayers(2), WithCardGame("mockgame"))
	require.NoError(t, err)
	require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), absent)))
	require.NoError(t, m.ToggleReady(staying))
	require.NoError(t, m.ToggleReady(absent))
	return heldTable{m: m, l: l, engine: l.ActiveGame(), staying: staying, absent: absent}
}

func (h heldTable) playOnFor(d time.Duration) {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(time.Second) {
		if h.engine.CurrentPlayerID() == h.staying.ID {
			_ = h.engine.SubmitAction(h.staying.ID, stubAction("pass"))
		}
	}
	synctest.Wait()
}

func TestDisconnectPlayer_HoldsTheSeatForTheWholeGraceHoweverManyTurnsWereMissed(t *testing.T) {
	t.Parallel()
	for name, missingBeforeTheDrop := range map[string]time.Duration{
		"dropped late in their own turn":            game.DefaultTurnTimeout - 5*time.Second,
		"dropped long before the server noticed it": 2*game.DefaultTurnTimeout + 10*time.Second,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				h := tableWithOneAbsentee(t)
				h.playOnFor(missingBeforeTheDrop)

				h.m.DisconnectPlayer(t.Context(), h.absent)
				h.playOnFor(disconnectGrace - 2*time.Second)

				assert.True(t, h.l.HasPlayer(h.absent), "the seat was lost inside the grace window")
				h.playOnFor(5 * time.Second)
				assert.False(t, h.l.HasPlayer(h.absent), "the seat outlived the grace window")
				h.m.RemoveLobby(h.l.Code())
			})
		})
	}
}

func TestResumePlayer_TurnsPlayedDuringTheHoldDoNotCountAfterTheReturn(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := tableWithOneAbsentee(t)
		h.m.DisconnectPlayer(t.Context(), h.absent)
		h.playOnFor(disconnectGrace - 5*time.Second)
		h.m.ResumePlayer(t.Context(), h.absent)

		h.playOnFor(game.DefaultTurnTimeout + 5*time.Second)

		assert.True(t, h.l.HasPlayer(h.absent), "one miss after the return cost the seat")
		h.m.RemoveLobby(h.l.Code())
	})
}

func TestResumePlayer_ComingBackIsNotWorseThanStayingAway(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := tableWithOneAbsentee(t)
		h.playOnFor(2*game.DefaultTurnTimeout + 10*time.Second)
		h.m.DisconnectPlayer(t.Context(), h.absent)
		h.playOnFor(game.DefaultTurnTimeout / 2)
		h.m.ResumePlayer(t.Context(), h.absent)

		h.playOnFor(game.DefaultTurnTimeout + 5*time.Second)

		assert.True(t, h.l.HasPlayer(h.absent), "turns missed before the drop was noticed cost the seat after the return")
		h.m.RemoveLobby(h.l.Code())
	})
}

func (h heldTable) dropAndReturnFor(t *testing.T, d time.Duration, beforeEachDrop func()) {
	t.Helper()
	for end := time.Now().Add(d); time.Now().Before(end) && h.l.HasPlayer(h.absent); {
		beforeEachDrop()
		h.m.DisconnectPlayer(t.Context(), h.absent)
		h.playOnFor(disconnectGrace - 5*time.Second)
		h.m.ResumePlayer(t.Context(), h.absent)
		time.Sleep(time.Second)
	}
}

func TestDisconnectPlayer_ReconnectingWithoutAMoveDoesNotRenewTheHold(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := tableWithOneAbsentee(t)

		h.dropAndReturnFor(t, 10*time.Minute, func() {})

		assert.False(t, h.l.HasPlayer(h.absent), "a seat was kept for good without one move")
		h.m.RemoveLobby(h.l.Code())
	})
}

func TestDisconnectPlayer_AMoveEarnsTheNextHold(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := tableWithOneAbsentee(t)

		h.dropAndReturnFor(t, 10*time.Minute, func() {
			for h.engine.CurrentPlayerID() != h.absent.ID {
				h.playOnFor(time.Second)
			}
			require.NoError(t, h.engine.SubmitAction(h.absent.ID, stubAction("pass")))
		})

		assert.True(t, h.l.HasPlayer(h.absent), "a bad link cost a player who keeps playing their seat")
		h.m.RemoveLobby(h.l.Code())
	})
}

func TestResumePlayer_TurnsMissedAfterTheReturnCountAgain(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := tableWithOneAbsentee(t)
		h.m.DisconnectPlayer(t.Context(), h.absent)
		h.playOnFor(disconnectGrace / 2)
		h.m.ResumePlayer(t.Context(), h.absent)

		h.playOnFor((game.MaxMissedTurns + 1) * (game.DefaultTurnTimeout + 2*time.Second))

		assert.False(t, h.l.HasPlayer(h.absent), "a player who came back could sit idle for good")
		h.m.RemoveLobby(h.l.Code())
	})
}

func TestDisconnectPlayer_AMatchEndingElsewhereLeavesTheHoldAlone(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m, playing, _, dropped := startedGame(t)
		host, opponent := mockPlayer("p3", testutil.UID(3)), mockPlayer("p4", testutil.UID(4))
		finishing, err := m.CreateLobby(host, WithMaxPlayers(2), WithCardGame("mock"))
		require.NoError(t, err)
		require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), finishing.Code(), opponent)))
		require.NoError(t, m.ToggleReady(host))
		require.NoError(t, m.ToggleReady(opponent))
		m.DisconnectPlayer(t.Context(), dropped)

		endHand(finishing.ActiveGame(), stubWin)
		synctest.Wait()

		require.Nil(t, finishing.ActiveGame(), "the other table is over")
		assert.True(t, playing.HasPlayer(dropped), "a match ending elsewhere forfeited a player inside their grace")
		assert.True(t, pendingGrace(m, dropped.ID))
	})
}

func TestDisconnectPlayer_APanicWhenTheGraceRunsOutDoesNotEndTheProcess(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m, table, _, guest := startedGame(t)
		m.DisconnectPlayer(t.Context(), guest)
		seatAt := func(l *Lobby) {
			m.mu.Lock()
			defer m.mu.Unlock()
			m.playerLobby[guest.ID] = l
		}
		seatAt(&Lobby{leader: guest})

		time.Sleep(disconnectGrace)
		synctest.Wait()

		seatAt(table)
	})
}

func TestSubscriptions_EndWithTheSeat(t *testing.T) {
	t.Parallel()

	t.Run("a kicked guest", func(t *testing.T) {
		t.Parallel()
		m, l := newTestLobby(t, 2)
		guest := mockPlayer("p2", testutil.UID(2))
		require.NoError(t, joinErr(m.JoinLobbyByCode(t.Context(), l.Code(), guest)))
		_, err := l.Subscribe(guest.ID)
		require.NoError(t, err)

		require.NoError(t, m.Kick(l.Snapshot().Leader.Player, guest))

		assert.Zero(t, l.broadcaster.Len(), "the kicked guest still holds one of the table's feeds")
	})

	t.Run("a dropped player whose seat is held", func(t *testing.T) {
		t.Parallel()
		m, l, _, guest := startedGame(t)
		_, err := l.Subscribe(guest.ID)
		require.NoError(t, err)

		m.DisconnectPlayer(t.Context(), guest)

		assert.Zero(t, l.broadcaster.Len(), "a session that is gone still holds one of the table's feeds")
	})
}
