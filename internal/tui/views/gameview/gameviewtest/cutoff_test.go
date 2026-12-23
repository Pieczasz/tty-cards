package gameviewtest_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func longName(seat int) string { return fmt.Sprintf("p%d_sixteen_chars", seat) }

const readableName = len("p0_six")

type refuser interface{ Refuse(err error) }

var errRefusal = errors.New("you cannot play that card on this one")

func crowdedTable(t *testing.T, slug string, seats int) (*game.Engine, tea.Model) {
	t.Helper()
	entry := gameEntry(t, slug)
	players := testutil.Players(seats)
	for i, p := range players {
		p.Name = longName(i)
	}
	engine := game.NewEngine(entry.Factory(), players)
	require.NoError(t, engine.Start())
	t.Cleanup(engine.Close)

	global := router.GlobalContext{
		Player: players[0], LobbyManager: lobby.NewManager(t.Context(), nil, game.NewRegistry()),
		Theme: styles.NewTheme(true),
	}
	m := entry.View(global, game.Bind(engine, players[0].ID), slug)
	t.Cleanup(m.(router.Closer).Close)
	return engine, m
}

func atNarrowSizes(m tea.Model, check func(frame, size string)) {
	for width := styles.MinWidth; width <= 120; width += 2 {
		for _, height := range []int{styles.MinHeight, 22, 24, 26, 28, 40} {
			_, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: height})
			check(tuitest.StripANSI(m.View().Content), fmt.Sprintf("%dx%d", width, height))
		}
	}
}

func TestCrowdedTable_EveryOpponentAndTheirCardCountIsOnTheFrame(t *testing.T) {
	t.Parallel()
	for _, slug := range []string{"uno", "crazy_eights"} {
		for seats := 5; seats <= gameEntry(t, slug).MaxPlayers; seats++ {
			for _, turn := range []int{0, 1, seats / 2, seats - 1} {
				t.Run(fmt.Sprintf("%s/%d/turn=%d", slug, seats, turn), func(t *testing.T) {
					t.Parallel()
					engine, m := crowdedTable(t, slug, seats)
					engine.WithState(func(s *game.State) { s.CurrentTurn = turn })
					m.(refuser).Refuse(errRefusal)

					atNarrowSizes(m, func(frame, size string) {
						for opponent := 1; opponent < seats; opponent++ {
							assert.Contains(t, frame, longName(opponent)[:readableName], "%s\n%s", size, frame)
						}
						assert.Equal(t, seats-1, strings.Count(frame, " cards]"), "%s\n%s", size, frame)
					})
				})
			}
		}
	}
}
