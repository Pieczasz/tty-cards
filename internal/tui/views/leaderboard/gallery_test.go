package leaderboard

import (
	"errors"
	"fmt"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
)

func galleryRankings(n int) []db.Ranking {
	out := make([]db.Ranking, n)
	for i := range out {
		e := catalog.Games[i%len(catalog.Games)]
		name := fmt.Sprintf("player_%03d", i)
		switch i % 4 {
		case 1:
			name = "WWWWWWWWWWWWWWWW"
		case 2:
			name = db.AnonymisedUsername(testutil.UID(1000 + i))
		}
		out[i] = db.Ranking{
			Elo:  uint32(2950 - 11*i),
			User: db.User{ID: testutil.UID(10 + i), Username: name},
			Game: db.Game{Slug: e.Slug, Name: e.Name},
		}
	}
	out[min(4, n-1)].User.ID = testutil.UID(1)
	return out
}

func TestGallery(t *testing.T) {
	t.Parallel()
	g := tuitest.OpenGallery(t)
	shoot := func(state string, loaded *loadedMsg, keys ...string) {
		g.Shoot(t, "leaderboard", state, func(theme *styles.Theme, width, height int) string {
			m := New(router.GlobalContext{
				Player: lobby.NewPlayer(&db.User{ID: testutil.UID(1), Username: "alice"}),
				Games:  catalog.Modules(catalog.Games),
				Theme:  theme, Width: width, Height: height,
			}, nil)
			for _, k := range keys {
				m, _ = m.Update(tuitest.Key(k))
			}
			if loaded != nil {
				msg := *loaded
				msg.gameSlug = m.(*model).gameFilter()
				m, _ = m.Update(msg)
			}
			return m.View().Content
		})
	}
	shoot("loading", nil)
	shoot("load-failed", &loadedMsg{err: errors.New("db down"), limit: maxRowsPerPage})
	shoot("empty", &loadedMsg{limit: maxRowsPerPage})
	shoot("empty-filtered", &loadedMsg{limit: maxRowsPerPage}, "g", "g")
	shoot("one-player", &loadedMsg{rankings: galleryRankings(1), limit: maxRowsPerPage})
	shoot("full-page", &loadedMsg{rankings: galleryRankings(20), limit: maxRowsPerPage})
	shoot("filtered-uno", &loadedMsg{rankings: galleryRankings(20), limit: maxRowsPerPage}, "g", "g", "g")
}
