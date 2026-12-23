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
