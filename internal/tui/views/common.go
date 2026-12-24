// Package views holds what the full-screen views share: global shortcuts, the framed layout and wording.
package views

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
)

const RequestTimeout = 5 * time.Second

var errSomethingWentWrong = errors.New("something went wrong, please try again")

func PlayerError(ctx context.Context, err error) error {
	if err == nil || errors.Is(err, lobby.ErrRefused) {
		return err
	}
	slog.ErrorContext(ctx, "lobby request failed", "error", err)
	return errSomethingWentWrong
}

func ErrorLine(t *styles.Theme, err error, width int) string {
	return lg.Wrap(t.ErrorText.Render("Error: "+err.Error()), width, "")
}

func SessionPlayerID(g router.GlobalContext) string {
	if g.Player == nil {
		return ""
	}
	return g.Player.ID
}

var globalActions = []struct {
	key   string
	label string
	route router.Route
}{
	{"n", "new game", router.RouteLobbyCreate},
	{"f", "join game", router.RouteLobbyJoin},
	{"p", "profile", router.RouteProfile},
	{"t", "leaderboard", router.RouteLeaderboard},
}

var homeHints = func() []styles.Hint {
	out := make([]styles.Hint, 0, len(globalActions)+1)
	for _, a := range globalActions {
		out = append(out, styles.Hint{Key: a.key, Label: a.label})
	}
	return append(out, styles.Hint{Key: "q", Label: "quit"})
}()

var BackHint = styles.Hint{Key: components.KeyEsc, Label: "back"}

func GlobalRoute(key string) (router.Route, bool) {
	for _, a := range globalActions {
		if a.key == key {
			return a.route, true
		}
	}
	return "", false
}

func RetryHint(screen router.Route) styles.Hint {
	for _, a := range globalActions {
		if a.route == screen {
			return styles.Hint{Key: a.key, Label: "retry"}
		}
	}
	return styles.Hint{}
}

func NavigateOn(key string) (tea.Cmd, bool) {
	if route, ok := GlobalRoute(key); ok {
		return router.Navigate(route), true
	}
	if key == components.KeyEsc || key == "q" {
		return router.Navigate(router.RouteHome), true
	}
	return nil, false
}

func HomeFooter(term router.Terminal) string {
	return keyBar(term, homeHints)
}

// Concat, never append: callers pass package-level slices every session shares.
func Footer(term router.Terminal, localActions []styles.Hint) string {
	return keyBar(term, slices.Concat(localActions, []styles.Hint{BackHint}))
}

func keyBar(term router.Terminal, hints []styles.Hint) string {
	return term.Palette().KeyBar(styles.InnerWidth(term.Width), hints...)
}

func HandleCommonMsg(msg tea.Msg, global *router.GlobalContext) (tea.Cmd, bool) {
	if global.Apply(msg) {
		return nil, true
	}
	if key, ok := msg.(tea.KeyPressMsg); ok && key.String() == components.KeyQuit {
		return tea.Quit, true
	}
	return nil, false
}

func RenderScreen(term router.Terminal, title string, localActions []styles.Hint, content func(height int) string) string {
	return renderFramed(term, screenHeader(term, title), Footer(term, localActions), content)
}

func RenderSeatedScreen(term router.Terminal, title string, hints []styles.Hint, content func(height int) string) string {
	return renderFramed(term, screenHeader(term, title), keyBar(term, hints), content)
}

func renderFramed(term router.Terminal, header, footer string, content func(height int) string) string {
	return RenderCenteredLayout(term, header, content(styles.AvailableContentHeight(term.Width, term.Height, header, footer)), footer)
}

func ScreenContentHeight(term router.Terminal, title string, localActions []styles.Hint) int {
	return styles.AvailableContentHeight(term.Width, term.Height, screenHeader(term, title), Footer(term, localActions))
}

func screenHeader(term router.Terminal, title string) string {
	return term.Palette().Title.Render(styles.RenderFigureASCII(
		title, styles.InnerWidth(term.Width), styles.TitleHeightBudget(term.Height)))
}

func RenderCenteredLayout(term router.Terminal, header, content, footer string) string {
	return styles.Place(
		term.Width, term.Height,
		lg.Center, lg.Center,
		term.Palette().RenderMainLayout(term.Width, term.Height, header, content, footer),
	)
}

const youTag = " (you)"

func SeatName(name string, isYou bool, width int) string {
	if !isYou {
		return styles.Truncate(name, width)
	}
	return styles.Truncate(name, width-len(youTag)) + youTag
}

func WordList(words []string, conjunction string) string {
	last := len(words) - 1
	if last < 1 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:last], ", ") + " " + conjunction + " " + words[last]
}
