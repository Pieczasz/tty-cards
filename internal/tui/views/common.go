// Package views holds what every full-screen view shares: global shortcuts and the framed layout.
package views

import (
	"context"
	"errors"
	"log/slog"
	"slices"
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

func SessionPlayerID(g router.GlobalContext) string {
	if g.Player == nil {
		return ""
	}
	return g.Player.ID
}

func ListenOn[T any](ch <-chan T, wrap func(T) tea.Msg) tea.Cmd {
	return func() tea.Msg {
		if ch == nil {
			return nil
		}
		v, ok := <-ch
		if !ok {
			return nil
		}
		return wrap(v)
	}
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

func NavigateOn(key string) (tea.Cmd, bool) {
	if route, ok := GlobalRoute(key); ok {
		return router.Navigate(route), true
	}
	if key == components.KeyEsc || key == "q" {
		return router.Navigate(router.RouteHome), true
	}
	return nil, false
}

func HomeFooter(g router.GlobalContext) string {
	return keyBar(g, homeHints)
}

// Concat, never append: callers pass package-level slices every session shares.
func Footer(g router.GlobalContext, localActions []styles.Hint) string {
	return keyBar(g, slices.Concat(localActions, []styles.Hint{BackHint}))
}

func keyBar(g router.GlobalContext, hints []styles.Hint) string {
	return g.Palette().KeyBar(styles.InnerWidth(g.Width), hints...)
}

func HandleCommonMsg(msg tea.Msg, global *router.GlobalContext) (bool, tea.Cmd) {
	if global.Apply(msg) {
		return true, nil
	}
	if key, ok := msg.(tea.KeyPressMsg); ok && key.String() == components.KeyQuit {
		return true, tea.Quit
	}
	return false, nil
}

func RenderScreen(g router.GlobalContext, title string, localActions []styles.Hint, content func(height int) string) string {
	return renderFramed(g, screenHeader(g, title), Footer(g, localActions), content)
}

func RenderSeatedScreen(g router.GlobalContext, title string, hints []styles.Hint, content func(height int) string) string {
	return renderFramed(g, screenHeader(g, title), keyBar(g, hints), content)
}

func renderFramed(g router.GlobalContext, header, footer string, content func(height int) string) string {
	return RenderCenteredLayout(g, header, content(styles.AvailableContentHeight(g.Width, g.Height, header, footer)), footer)
}

func ScreenContentHeight(g router.GlobalContext, title string, localActions []styles.Hint) int {
	return styles.AvailableContentHeight(g.Width, g.Height, screenHeader(g, title), Footer(g, localActions))
}

func screenHeader(g router.GlobalContext, title string) string {
	return g.Palette().Title.Render(styles.RenderFigureASCII(
		title, styles.InnerWidth(g.Width), styles.TitleHeightBudget(g.Height)))
}

func RenderCenteredLayout(g router.GlobalContext, header, content, footer string) string {
	return styles.Place(
		g.Width, g.Height,
		lg.Center, lg.Center,
		g.Palette().RenderMainLayout(g.Width, g.Height, header, content, footer),
	)
}

func RenderModalScreen(g router.GlobalContext, title string, promptActions []styles.Hint, content func(height int) string) string {
	return RenderSeatedScreen(g, title, promptActions, content)
}
