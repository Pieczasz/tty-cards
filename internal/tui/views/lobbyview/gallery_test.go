package lobbyview

import (
	"errors"
	"fmt"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
)

var galleryNames = []string{
	"WWWWWWWWWWWWWWWW", "bob", "carol_the_great", "dave", "erin", "frank_1999",
	"grace", "heidi", "ivan_ivanovich_", "judy",
}

func galleryPlayer(i int, slug string) *game.Player {
	return &game.Player{
		ID: testutil.SeatID(i + 1), UserID: testutil.UID(i + 1), Name: galleryNames[i],
		Ratings: map[string]uint32{slug: uint32(800 + 173*i)},
	}
}

func galleryGlobal(theme *styles.Theme, width, height int, player *game.Player, m *lobby.Manager) router.GlobalContext {
	return router.GlobalContext{
		Player: player, LobbyManager: m, Games: catalog.Modules(catalog.Games),
		Theme: theme, Width: width, Height: height,
	}
}

func pressAll(m tea.Model, keys ...string) tea.Model {
	for _, k := range keys {
		m, _ = m.Update(tuitest.Key(k))
	}
	return m
}

func TestGallery(t *testing.T) {
	t.Parallel()
	g := tuitest.OpenGallery(t)
	galleryCreate(t, g)
	galleryJoin(t, g)
	galleryLobby(t, g)
}

func galleryCreate(t *testing.T, g tuitest.Gallery) {
	t.Helper()
	for state, keys := range map[string][]string{
		"default":          nil,
		"poker-ten-seats":  {"right", "down", "right", "right", "right", "right", "right", "right"},
		"public-ranked":    {"down", "down", "right", "down", "right"},
		"cursor-on-create": {"down", "down", "down", "down"},
	} {
		g.Shoot(t, "create", state, func(theme *styles.Theme, width, height int) string {
			m := newManager(t)
			view := pressAll(NewCreate(galleryGlobal(theme, width, height, galleryPlayer(0, "uno"), m)), keys...)
			return view.View().Content
		})
	}
	g.Shoot(t, "create", "no-games-error", func(theme *styles.Theme, width, height int) string {
		global := galleryGlobal(theme, width, height, galleryPlayer(0, "uno"), newManager(t))
		global.Games = nil
		view := pressAll(NewCreate(global), "down", "down", "down", "down", "enter")
		return view.View().Content
	})
}

func openTables(t *testing.T, m *lobby.Manager) {
	t.Helper()
	for i, e := range catalog.Games {
		for j := range 3 {
			seat := 2 + i*3 + j
			host := &game.Player{
				ID: fmt.Sprintf("host%d", seat), UserID: testutil.UID(100 + seat), Name: fmt.Sprintf("host%d", seat),
				Ratings: map[string]uint32{e.Slug: uint32(900 + 211*seat)},
			}
			_, err := m.CreateLobby(host, lobby.WithPrivate(false), lobby.WithCardGame(e.Slug),
				lobby.WithMaxPlayers(e.MaxPlayers), lobby.WithRanked(j%2 == 0))
			require.NoError(t, err)
		}
	}
}

func galleryJoin(t *testing.T, g tuitest.Gallery) {
	t.Helper()
	join := func(state string, withTables bool, keys ...string) {
		g.Shoot(t, "join", state, func(theme *styles.Theme, width, height int) string {
			m := newManager(t)
			if withTables {
				openTables(t, m)
			}
			view := pressAll(NewJoin(galleryGlobal(theme, width, height, galleryPlayer(0, "uno"), m)), keys...)
			return view.View().Content
		})
	}
	join("empty", false)
	join("empty-filters-narrowed", false, "g", "m")
	join("tables", true)
	join("tables-scrolled", true, "down", "down", "down", "down", "down", "down", "down", "down", "down", "down", "down")
	join("tables-filtered", true, "g", "g", "m")
	join("code-entry", true, "c", "a", "b", "c")
	join("code-refused", true, "c", "Z", "Z", "Z", "Z", "Z", "Z", "Z", "Z", "enter")
}

func galleryLobby(t *testing.T, g tuitest.Gallery) {
	t.Helper()
	lobbyWith := func(state, slug string, guests int, viewer int, keys ...string) {
		g.Shoot(t, "lobby", state, func(theme *styles.Theme, width, height int) string {
			m := newManager(t)
			mod, _ := catalog.NewRegistry(catalog.Games).Module(slug)
			players := make([]*game.Player, guests+1)
			for i := range players {
				players[i] = galleryPlayer(i, slug)
			}
			l, err := m.CreateLobby(players[0], lobby.WithCardGame(slug), lobby.WithMaxPlayers(mod.MaxPlayers))
			require.NoError(t, err)
			for i, p := range players[1:] {
				_, err := m.JoinLobbyByCode(t.Context(), l.Code(), p)
				require.NoError(t, err)
				if i%2 == 0 {
					require.NoError(t, m.ToggleReady(p))
				}
			}
			view := New(galleryGlobal(theme, width, height, players[viewer], m), l)
			defer view.(*model).Close()
			return pressAll(view, keys...).View().Content
		})
	}
	lobbyWith("leader-alone", "crazy_eights", 0, 0)
	lobbyWith("leader-two-guests", "hearts", 2, 0, "down", "down", "down")
	lobbyWith("leader-full-uno", "uno", 9, 0, "down", "down", "down", "down", "down")
	lobbyWith("guest-view", "poker", 4, 2)
	lobbyWith("leave-confirm", "gin_rummy", 1, 0, "esc")
	g.Shoot(t, "lobby", "action-error", func(theme *styles.Theme, width, height int) string {
		m := newManager(t)
		l, err := m.CreateLobby(galleryPlayer(0, "uno"), lobby.WithCardGame("uno"))
		require.NoError(t, err)
		view := New(galleryGlobal(theme, width, height, galleryPlayer(0, "uno"), m), l)
		defer view.(*model).Close()
		view.(*model).actionErr = errors.New("something went wrong, please try again")
		return view.View().Content
	})
}
