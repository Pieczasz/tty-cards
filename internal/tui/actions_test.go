package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"
)

var sessionKeys = []string{
	"n", "f", "p", "t", "q", "esc", "enter", "up", "down", "left", "right", "h", "j", "k", "l",
	"space", "tab", "backspace", "r", "c", "g", "m", "o", "x", "y", "d", "s", "a", "[", "]",
	"0", "1", "5", "9", "A", "D", "E", "L", "T",
}

type opKind int

const (
	opKey opKind = iota
	opResize
	opGuestJoins
	opGuestsReady
	opGuestLeaves
	opTimePasses
	opOpenTable
	opStartGame
)

type sessionOp struct {
	kind          opKind
	key           string
	width, height int
	wait          time.Duration
	guest         int
	game          int
}

func (o sessionOp) String() string {
	switch o.kind {
	case opKey:
		return "press " + o.key
	case opResize:
		return fmt.Sprintf("resize %dx%d", o.width, o.height)
	case opTimePasses:
		return "wait " + o.wait.String()
	case opOpenTable:
		return "open a table of " + catalog.Games[o.game].Slug
	case opStartGame:
		return fmt.Sprintf("start %s with %d guests", catalog.Games[o.game].Slug, 1+o.guest)
	case opGuestJoins:
		return guestNames[o.guest] + " joins"
	case opGuestsReady:
		return "every guest readies"
	case opGuestLeaves:
		return guestNames[o.guest] + " leaves"
	}
	return "unknown op"
}

func sessionOps() *rapid.Generator[sessionOp] {
	return rapid.Custom(func(t *rapid.T) sessionOp {
		kind := opKind(rapid.SampledFrom([]int{0, 0, 0, 0, 0, 0, 0, 0, 1, 2, 2, 3, 3, 4, 5, 5, 6, 7, 7}).Draw(t, "kind"))
		return sessionOp{
			kind:   kind,
			key:    rapid.SampledFrom(sessionKeys).Draw(t, "key"),
			width:  rapid.IntRange(styles.MinWidth-4, 220).Draw(t, "width"),
			height: rapid.IntRange(styles.MinHeight-4, 70).Draw(t, "height"),
			wait:   time.Duration(rapid.IntRange(1, 90).Draw(t, "seconds")) * time.Second,
			guest:  rapid.IntRange(0, len(guestNames)-1).Draw(t, "guest"),
			game:   rapid.IntRange(0, len(catalog.Games)-1).Draw(t, "game"),
		}
	})
}

var guestNames = []string{"WWWWWWWWWWWWWWWW", "bob", "carol_the_great_", "dave", "erin", "frank", "grace", "heidi", "ivan"}

type table struct {
	*session
	manager *lobby.Manager
	hero    *game.Player
	guests  []*game.Player
}

func newTable(t *testing.T) *table {
	t.Helper()
	manager := lobby.NewManager(t.Context(), nil, catalog.NewRegistry(catalog.Games))
	hero := lobby.NewPlayer(&db.User{ID: testutil.UID(1), Username: "alice"})
	repo := &slowRepository{}
	root := New(Deps{
		SessionCtx: t.Context(), Player: hero, Profiles: repo, Leaderboard: repo,
		LobbyManager: manager, Games: catalog.Games,
	})
	tb := &table{session: &session{root: root, results: make(chan tea.Msg, 1024)}, manager: manager, hero: hero}
	for i, name := range guestNames {
		tb.guests = append(tb.guests, lobby.NewPlayer(&db.User{ID: testutil.UID(uint64(i + 2)), Username: name}))
	}
	tb.handle(tea.WindowSizeMsg{Width: 80, Height: 24})
	root.Goto(router.RouteHome, router.Payload{})
	return tb
}

func (tb *table) closeAndDrain() {
	tb.root.Close()
	for _, g := range tb.guests {
		tb.manager.LeaveLobby(g)
	}
	tb.manager.LeaveLobby(tb.hero)
	time.Sleep(time.Hour)
}

func (tb *table) apply(t *testing.T, op sessionOp) {
	t.Helper()
	switch op.kind {
	case opKey:
		tb.press(op.key)
	case opResize:
		tb.handle(tea.WindowSizeMsg{Width: op.width, Height: op.height})
	case opGuestJoins:
		if l := tb.manager.FindLobbyByPlayer(tb.hero); l != nil {
			_, _ = tb.manager.JoinLobbyByCode(t.Context(), l.Code(), tb.guests[op.guest])
		}
	case opGuestsReady:
		tb.readyEveryGuest()
	case opGuestLeaves:
		tb.manager.LeaveLobby(tb.guests[op.guest])
	case opTimePasses:
		time.Sleep(op.wait)
	case opOpenTable:
		tb.openTable(catalog.Games[op.game].Slug)
	case opStartGame:
		tb.startGame(t, catalog.Games[op.game].Slug, 1+op.guest)
	}
	tb.settle()
}

func (tb *table) step(t *testing.T, op sessionOp) (problem string) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			problem = fmt.Sprintf("panic: %v", r)
		}
	}()
	tb.apply(t, op)
	return tb.frameProblem()
}

func (tb *table) openTable(slug string) {
	if tb.manager.FindLobbyByPlayer(tb.hero) != nil {
		return
	}
	l, err := tb.manager.CreateLobby(tb.hero, lobby.WithCardGame(slug), lobby.WithPrivate(false))
	if err == nil {
		tb.handle(router.ChangeViewMsg{ViewName: router.RouteLobby, Payload: router.Payload{Lobby: l}})
	}
}

func (tb *table) startGame(t *testing.T, slug string, guests int) {
	t.Helper()
	tb.openTable(slug)
	for guest := range guests {
		tb.apply(t, sessionOp{kind: opGuestJoins, guest: guest})
	}
	tb.readyEveryGuest()
}

func (tb *table) readyEveryGuest() {
	l := tb.manager.FindLobbyByPlayer(tb.hero)
	if l == nil {
		return
	}
	snap := l.Snapshot()
	for _, seat := range snap.Guests {
		if !seat.Ready {
			_ = tb.manager.ToggleReady(seat.Player)
		}
	}
	if len(snap.Guests) > 0 && !snap.Leader.Ready {
		tb.press("r")
	}
}

func (tb *table) frameProblem() string {
	g := tb.root.Global
	frame := tb.root.View().Content
	if g.Width < styles.MinWidth || g.Height < styles.MinHeight {
		return ""
	}
	if w, h := lg.Width(frame), lg.Height(frame); w > g.Width || h > g.Height {
		return fmt.Sprintf("a %dx%d frame on a %dx%d terminal:\n%s", w, h, g.Width, g.Height, ansi.Strip(frame))
	}
	if row := tuitest.VariationSelectorRow(frame); row >= 0 {
		return fmt.Sprintf("row %d of a %dx%d frame has a variation selector:\n%s", row, g.Width, g.Height, ansi.Strip(frame))
	}
	if row := tuitest.ClippedBoxRow(frame); row >= 0 {
		return fmt.Sprintf("a box is cut off at row %d of a %dx%d frame:\n%s", row, g.Width, g.Height, ansi.Strip(frame))
	}
	if row := wrappedKeyBar(frame, g.Palette().Dim.Render(" · ")); row >= 0 {
		return fmt.Sprintf("the key bar wrapped at row %d of a %dx%d frame:\n%s", row, g.Width, g.Height, ansi.Strip(frame))
	}
	return ""
}

// By the separator's own styling: a table may write " · " in its text on any row.
func wrappedKeyBar(frame, hintSeparator string) int {
	lines := strings.Split(frame, "\n")
	for i := 1; i < len(lines); i++ {
		if strings.Contains(lines[i-1], hintSeparator) && strings.Contains(lines[i], hintSeparator) {
			return i
		}
	}
	return -1
}

func TestWrappedKeyBar_SeesAKeyBarAndNotATablesText(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)
	separator := theme.Dim.Render(" · ")
	hints := []styles.Hint{{Key: "a", Label: "one"}, {Key: "b", Label: "two"}, {Key: "c", Label: "six"}, {Key: "d", Label: "ten"}}

	assert.Equal(t, 1, wrappedKeyBar(theme.KeyBar(13, hints...), separator))
	assert.Equal(t, -1, wrappedKeyBar(theme.KeyBar(80, hints...), separator))
	assert.Equal(t, -1, wrappedKeyBar(theme.Dim.Render("hand 3 · alice 10")+"\n"+theme.Dim.Render("pile 20 · war"), separator))
}

func TestSession_NoKeySequenceBreaksTheFrame(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		ops := rapid.SliceOfN(sessionOps(), 1, 80).Draw(rt, "ops")
		var problem string
		synctest.Test(t, func(t *testing.T) {
			tb := newTable(t)
			defer tb.closeAndDrain()
			for i, op := range ops {
				if p := tb.step(t, op); p != "" {
					problem = fmt.Sprintf("after op %d (%s): %s", i, op, p)
					return
				}
			}
		})
		if problem != "" {
			rt.Fatal(problem)
		}
	})
}

func TestSession_CtrlCQuitsWhateverIsOpen(t *testing.T) {
	t.Parallel()
	const twoGuests, threeGuests = 1, 2
	start := func(slug string, guest int) sessionOp {
		game := slices.IndexFunc(catalog.Games, func(e catalog.Entry) bool { return e.Slug == slug })
		return sessionOp{kind: opStartGame, game: game, guest: guest}
	}
	press := func(key string) sessionOp { return sessionOp{kind: opKey, key: key} }
	leaves := func(guest int) sessionOp { return sessionOp{kind: opGuestLeaves, guest: guest} }
	wonByForfeit := func(slug string, finaleFrames int) []sessionOp {
		frame := sessionOp{kind: opTimePasses, wait: time.Second}
		return slices.Concat([]sessionOp{start(slug, twoGuests), leaves(0), leaves(1)}, slices.Repeat([]sessionOp{frame}, finaleFrames))
	}

	for shown, ops := range map[string][]sessionOp{
		"n new game":                   nil,
		"x delete account":             {press("p"), {kind: opTimePasses, wait: time.Second}},
		"enter delete":                 {press("p"), {kind: opTimePasses, wait: time.Second}, press("x")},
		"No players have ranked yet":   {press("t"), {kind: opTimePasses, wait: time.Second}},
		"[ Create Lobby ]":             {press("n")},
		"with seats":                   {press("f")},
		"casual":                       {press("f"), press("m"), press("m")},
		"Entering private lobby code":  {press("f"), press("c")},
		"r ready":                      {{kind: opOpenTable}},
		"Leave the lobby?":             {{kind: opOpenTable}, press("esc")},
		"Leave and forfeit this game?": {start("hearts", threeGuests), press("esc")},
		"any key skip":                 wonByForfeit("poker", 20),
		"enter continue":               wonByForfeit("uno", 100),
		"MATCH ENDED EARLY":            {start("hearts", threeGuests), leaves(0)},
		"Terminal too small":           {{kind: opResize, width: styles.MinWidth - 1, height: styles.MinHeight}},
	} {
		t.Run(shown, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				tb := newTable(t)
				defer tb.closeAndDrain()
				for _, op := range ops {
					tb.apply(t, op)
				}
				require.Contains(t, tuitest.StripANSI(tb.root.View().Content), shown)

				_, cmd := tb.root.Update(tuitest.Key("ctrl+c"))
				require.NotNil(t, cmd)
				assert.IsType(t, tea.QuitMsg{}, cmd())
			})
		})
	}
}
