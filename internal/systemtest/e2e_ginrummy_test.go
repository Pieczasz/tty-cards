package systemtest

import (
	"testing"

	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	ginrummyview "github.com/Pieczasz/tty-cards/internal/tui/views/gameview/ginrummy"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	ginSlug = "gin_rummy"
	ginName = "Gin Rummy"
)

func assertGinStandings(t *testing.T, engine *game.Engine, players []*game.Player) {
	t.Helper()
	standings := engine.Standings()
	require.Len(t, standings, len(players), "every seat places, including anyone who left")
	got := make(map[string]bool, len(standings))
	for _, s := range standings {
		require.NotNil(t, s.Player)
		require.Positive(t, s.Place)
		got[s.Player.ID] = true
	}
	for _, p := range players {
		assert.Truef(t, got[p.ID], "standings missing %s", p.Name)
	}
}

func TestGinRummyCasualHeadsUpPlaysOut(t *testing.T) {
	t.Parallel()
	manager, repo := newManager(t)
	_, engine, players := startFilledLobby(t, manager, ginSlug, 2, false)

	playOutByClock(t, engine)

	require.Equal(t, game.EndReasonWin, engine.EndReason())
	assertGinStandings(t, engine, players)
	repo.awaitOnlyMatch(t, manager, casualMatch, ginName)
}

func TestGinRummyRankedHeadsUpFinalizesOnce(t *testing.T) {
	t.Parallel()
	manager, repo := newManager(t)
	_, engine, players := startFilledLobby(t, manager, ginSlug, 2, true)

	playOutByClock(t, engine)

	require.Equal(t, game.EndReasonWin, engine.EndReason())
	assertGinStandings(t, engine, players)
	match := repo.awaitOnlyMatch(t, manager, rankedMatch, ginName)
	assert.ElementsMatch(t, userIDs(players), match.userIDs())
}

func TestGinRummyLeaveMidHandForfeit(t *testing.T) {
	t.Parallel()
	manager, repo := newManager(t)
	l, engine, players := startFilledLobby(t, manager, ginSlug, 2, false)

	stayer, leaver := players[0], players[1]
	require.NotPanics(t, func() { manager.LeaveLobby(leaver) })

	require.True(t, engine.IsFinished())
	require.Equal(t, game.EndReasonForfeit, engine.EndReason())
	assert.False(t, seatedAt(l, leaver))

	var standings []game.Standing
	require.NotPanics(t, func() { standings = engine.Standings() })
	require.Len(t, standings, 2)
	assert.Equal(t, stayer.ID, standings[0].Player.ID)
	assert.False(t, standings[0].Left)
	assert.Equal(t, leaver.ID, standings[1].Player.ID)
	assert.True(t, standings[1].Left, "the leaver still places, below the seat that stayed")

	var out string
	require.NotPanics(t, func() {
		screen := ginrummyview.New(router.GlobalContext{
			Theme:  styles.NewTheme(true),
			Width:  80,
			Height: 24,
		}, game.Bind(engine, stayer.ID), ginSlug)
		t.Cleanup(func() {
			if c, ok := screen.(router.Closer); ok {
				c.Close()
			}
		})
		out = screen.View().Content
	})
	assert.Contains(t, out, "MATCH COMPLETE")
	assert.Contains(t, out, stayer.Name)
	assert.Contains(t, out, leaver.Name, "a forfeit shows the scoreboard, leaver included")

	repo.awaitOnlyMatch(t, manager, casualMatch, ginName)
}
