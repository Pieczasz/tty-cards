package profile

import (
	"testing"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
)

func galleryUser(rankings bool) *db.User {
	u := &db.User{ID: testutil.UID(1), Username: "WWWWWWWWWWWWWWWW"}
	if rankings {
		for i, e := range catalog.Games {
			u.Rankings = append(u.Rankings, db.Ranking{Elo: uint32(612 + 497*i), Game: db.Game{Slug: e.Slug, Name: e.Name}})
		}
	}
	return u
}

func galleryHistory(n int) []db.MatchParticipant {
	out := make([]db.MatchParticipant, n)
	for i := range out {
		e := catalog.Games[i%len(catalog.Games)]
		out[i] = db.MatchParticipant{
			Placement: i%10 + 1,
			EloDelta:  []int{24, -17, 0, -132, 9}[i%5],
			Match:     db.Match{Ranked: i%3 != 2, Game: db.Game{Slug: e.Slug, Name: e.Name}},
		}
	}
	return out
}

func TestGallery(t *testing.T) {
	t.Parallel()
	g := tuitest.OpenGallery(t)
	shoot := func(state string, loaded *profileLoadedMsg, keys ...string) {
		g.Shoot(t, "profile", state, func(theme *styles.Theme, width, height int) string {
			m := New(router.GlobalContext{
				Player:       lobby.NewPlayer(galleryUser(false)),
				LobbyManager: lobby.NewManager(t.Context(), nil, catalog.NewRegistry(catalog.Games)),
				Games:        catalog.Modules(catalog.Games),
				Theme:        theme, Width: width, Height: height,
			}, nil)
			if loaded != nil {
				m, _ = m.Update(*loaded)
			}
			for _, k := range keys {
				m, _ = m.Update(tuitest.Key(k))
			}
			return m.View().Content
		})
	}
	full := &profileLoadedMsg{user: galleryUser(true), history: galleryHistory(50)}
	shoot("loading", nil)
	shoot("load-failed", &profileLoadedMsg{err: db.ErrUserNotFound})
	shoot("new-player", &profileLoadedMsg{user: galleryUser(false)})
	shoot("full", full)
	shoot("filtered-poker-wins", full, "g", "g", "r")
	shoot("filter-empty", &profileLoadedMsg{user: galleryUser(true), history: galleryHistory(3)}, "g", "g", "g", "g", "r")
	shoot("history-failed", &profileLoadedMsg{user: galleryUser(true), historyErr: db.ErrUserNotFound})
	shoot("delete-confirm", full, "x")
	shoot("delete-typed-wrong", full, "x", "d", "e", "l", "enter")
	shoot("delete-running", full, "x", "D", "E", "L", "E", "T", "E", "enter")
}
