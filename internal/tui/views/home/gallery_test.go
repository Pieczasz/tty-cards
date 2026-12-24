package home

import (
	"testing"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
)

func TestGallery(t *testing.T) {
	t.Parallel()
	g := tuitest.OpenGallery(t)
	shoot := func(state, name, notice string) {
		g.Shoot(t, "home", state, func(theme *styles.Theme, width, height int) string {
			global := router.GlobalContext{
				Player: lobby.NewPlayer(&db.User{ID: testutil.UID(1), Username: name}),
				Theme:  theme, Width: width, Height: height,
			}
			m := WithNotice(global, notice)
			return m.View().Content
		})
	}
	shoot("plain", "alice", "")
	shoot("longest-name", "WWWWWWWWWWWWWWWW", "")
	shoot("removed-notice", "abcdefghijklmnop", "You were removed from the lobby by WWWWWWWWWWWWWWWW.")
	shoot("idle-seat-notice", "alice", "You missed three turns in a row and lost your seat.")
}
