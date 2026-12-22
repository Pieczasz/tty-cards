package router

import (
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
)

func TestGallery(t *testing.T) {
	t.Parallel()
	g := tuitest.OpenGallery(t)
	for state, notice := range map[string]string{
		"farewell-idle":            idleFarewell(5*time.Minute + 3*time.Second),
		"farewell-account-deleted": "Your account has been deleted. Goodbye.",
	} {
		g.Shoot(t, "notices", state, func(theme *styles.Theme, width, height int) string {
			r := New(GlobalContext{Theme: theme, Width: width, Height: height})
			r.sayFarewell(notice)
			return r.View().Content
		})
	}
	g.Shoot(t, "notices", "too-small", func(theme *styles.Theme, _, _ int) string {
		r := New(GlobalContext{Theme: theme, Width: styles.MinWidth - 24, Height: styles.MinHeight - 8})
		return r.View().Content
	})
}
