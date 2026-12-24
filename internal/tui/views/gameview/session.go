// Package gameview is the Session every table view embeds and the table layout they share.
package gameview

import (
	"context"
	"errors"
	"log/slog"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/observability"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/views"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview/finale"

	tea "charm.land/bubbletea/v2"
)

type EventMsg struct {
	game.Event
	Source <-chan game.Event
}

type Session struct {
	Global router.GlobalContext
	Bound  *game.BoundEngine
	events <-chan game.Event
	slug   string

	Base     BaseState
	Selected int

	ActionErr error
	refusedOn string

	moveNotShownYet bool

	standings []game.Standing

	PlayedOut    bool
	confirmLeave bool

	clockGen uint64

	ending    ending
	carryOver carryOver
}

func NewSession(global router.GlobalContext, table *game.BoundEngine, slug string, flavour finale.Flavour) Session {
	s := Session{Global: global, Bound: table, slug: slug, ending: ending{flavour: flavour}}
	if s.Bound == nil {
		return s
	}
	playerID := table.PlayerID()

	ch, err := s.Bound.Subscribe()
	if err != nil {
		ctx := global.RequestContext()
		slog.ErrorContext(ctx, "game view could not subscribe to engine events",
			"error", err, "game", slug, "player_id", playerID)
		observability.SubscribeFailure(ctx, "game_view")
		s.ActionErr = errFeedLost
		return s
	}
	s.events = ch
	return s
}

func (s *Session) Init() tea.Cmd {
	return tea.Batch(s.Listen(), s.clockTick())
}

func (s *Session) Listen() tea.Cmd {
	ch := s.events
	return func() tea.Msg {
		if ch == nil {
			return nil
		}
		ev, ok := <-ch
		if !ok {
			return nil
		}
		return EventMsg{Event: ev, Source: ch}
	}
}

func (s *Session) clockTick() tea.Cmd {
	return clockTickFrom(s.events, s.clockGen, 0, false)
}

func (s *Session) HeroID() string {
	if s.Bound == nil {
		return ""
	}
	return s.Bound.PlayerID()
}

const idleRemovedNotice = "You missed three turns in a row and lost your seat."

func (s *Session) IdleRemoved(ev game.Event) bool {
	return ev.Type == game.EventPlayerIdle && s.Bound != nil && ev.PlayerID == s.HeroID()
}

// fn sees the live, unredacted state: the caller filters whatever it puts on screen.
func (s *Session) Sync(fn func(*game.State)) {
	s.Base = syncBaseState(s.Bound, fn)
	s.moveNotShownYet = false
	s.noteFirstSync()
	if s.Base.Phase == game.Finished {
		s.NoteResult(matchResult)
		s.standings = s.Bound.Standings()
	}
	if s.refusedOn != "" && s.Base.CurrentPlayerID != s.refusedOn {
		s.ActionErr, s.refusedOn = nil, ""
	}
	if s.Selected >= len(s.Base.Hand) {
		s.moveCursor(0)
	}
}

func (s *Session) Dispatch(msg tea.Msg, sync func(), handleKey func(key string) tea.Cmd) tea.Cmd {
	if cmd, consumed := s.routeToFinale(msg); consumed {
		return cmd
	}
	if cmd, handled := s.handleFrame(msg, sync); handled {
		return cmd
	}
	if key, ok := msg.(tea.KeyPressMsg); ok && !s.carriedOver(key.String()) {
		return handleKey(key.String())
	}
	return nil
}

func (s *Session) handleFrame(msg tea.Msg, sync func()) (tea.Cmd, bool) {
	if cmd, handled := views.HandleCommonMsg(msg, &s.Global); handled {
		return cmd, true
	}

	switch msg := msg.(type) {
	case EventMsg:
		if msg.Source != s.events {
			return nil, true
		}
		return tea.Batch(s.handleEvent(msg.Event, sync), s.startFinale()), true
	case ClockTickMsg:
		if msg.Source != s.events || msg.Gen != s.clockGen {
			return nil, true
		}
		return tea.Batch(s.handleClockTick(sync), s.startFinale()), true
	}

	return nil, false
}

func (s *Session) handleEvent(ev game.Event, sync func()) tea.Cmd {
	if s.IdleRemoved(ev) {
		return router.NavigateHomeWithNotice(idleRemovedNotice)
	}

	wasPlaying, wasMyTurn := s.Base.Phase == game.Playing, s.Base.MyTurn
	sync()

	cmds := []tea.Cmd{s.Listen()}
	if s.clockNeedsRearming(wasPlaying, wasMyTurn) {
		s.clockGen++
		cmds = append(cmds, s.nextClockTick())
	}
	return tea.Batch(cmds...)
}

func (s *Session) clockNeedsRearming(wasPlaying, wasMyTurn bool) bool {
	tableJustStarted := !wasPlaying
	turnCameToHero := !wasMyTurn && s.Base.MyTurn
	return s.Base.Phase == game.Playing && (tableJustStarted || turnCameToHero)
}

func (s *Session) handleClockTick(sync func()) tea.Cmd {
	sync()
	if s.Base.Phase != game.Playing {
		return nil
	}
	return s.nextClockTick()
}

func (s *Session) nextClockTick() tea.Cmd {
	return clockTickFrom(s.events, s.clockGen, s.Base.TurnRemaining, s.Base.MyTurn)
}

var (
	errNotSeated = errors.New("you are not seated at this table")
	errFeedLost  = errors.New("live updates stopped; close this window and log in again")
)

func (s *Session) Refuse(err error) {
	if s.moveNotShownYet {
		return
	}
	s.ActionErr, s.refusedOn = err, s.Base.CurrentPlayerID
}

func (s *Session) ClearRefusal() {
	s.ActionErr, s.refusedOn = nil, ""
}

func (s *Session) Submit(action game.Action) error {
	if s.Bound == nil {
		s.ActionErr = errNotSeated
		return s.ActionErr
	}
	if aSecondPressOfTheSameKey := s.moveNotShownYet; aSecondPressOfTheSameKey {
		return nil
	}
	s.ActionErr, s.refusedOn = s.Bound.Submit(action), ""
	s.moveNotShownYet = s.ActionErr == nil
	if s.ActionErr != nil {
		s.refusedOn = s.Base.CurrentPlayerID
		// Background, not the session context: a rejection the disconnect caused still counts.
		observability.ActionRejected(context.Background(), s.slug)
	}
	return s.ActionErr
}

func (s *Session) SubmitOnTurn(action game.Action) (accepted bool) {
	return s.Base.MyTurn && s.Submit(action) == nil
}

func (s *Session) MoveNotShownYet() bool {
	return s.moveNotShownYet
}

func (s *Session) SelectedCard() (deck.Card, bool) {
	if s.Selected < 0 || s.Selected >= len(s.Base.Hand) {
		return deck.Card{}, false
	}
	return s.Base.Hand[s.Selected], true
}

func (s *Session) HandleCursorKey(key string) bool {
	switch key {
	case components.KeyLeft, "h":
		s.moveCursor(-1)
	case components.KeyRight, "l":
		s.moveCursor(1)
	default:
		return s.selectDigit(key)
	}
	return true
}

func (s *Session) moveCursor(delta int) {
	s.Selected = components.StepCursor(s.Selected, delta, len(s.Base.Hand)-1)
}

func (s *Session) selectDigit(key string) bool {
	if len(key) != 1 || key[0] < '0' || key[0] > '9' {
		return false
	}
	if idx := int(key[0] - '0'); idx < len(s.Base.Hand) {
		s.Selected = idx
	}
	return true
}

func (s *Session) unsubscribe() {
	if s.Bound != nil && s.events != nil {
		s.Bound.Unsubscribe(s.events)
		s.events = nil
	}
}

func (s *Session) Close() {
	s.unsubscribe()
}

func (s *Session) IdleExempt() bool {
	return s.Base.Phase == game.Playing
}

var _ router.IdleExempt = (*Session)(nil)

func (s *Session) HandleLeaveKey(key string) (tea.Cmd, bool) {
	armed := s.confirmingLeave()
	s.confirmLeave = false
	switch {
	case armed && components.IsYes(key):
		return s.Leave(), true
	case armed:
		return nil, true
	case key == components.KeyEsc && s.Base.Phase != game.Finished:
		s.confirmLeave = true
		return nil, true
	case (key == components.KeyEsc || key == components.KeyEnter) && s.Base.Phase == game.Finished:
		return s.Leave(), true
	}
	return nil, false
}

func (s *Session) confirmingLeave() bool {
	return s.confirmLeave && s.Base.Phase != game.Finished
}

func (s *Session) LeaveConfirmScreen() (string, bool) {
	if !s.confirmingLeave() {
		return "", false
	}
	if s.PlayedOut {
		return renderGameNotice(s.Global.Terminal, playingTitle, "Leave the table? You keep your place.", playedOutHints...), true
	}
	question := s.Global.Palette().WarningText.Render("Leave and forfeit this game?")
	return renderGameNotice(s.Global.Terminal, playingTitle, question, forfeitHints...), true
}

var forfeitHints = []styles.Hint{{Key: "y", Label: "leave and forfeit"}, {Label: "any other key keeps playing"}}

var playedOutHints = []styles.Hint{{Key: "y", Label: "leave"}, {Label: "any other key keeps watching"}}

func (s *Session) Leave() tea.Cmd {
	p := s.Global.Player
	finished := s.Base.Phase == game.Finished

	if p != nil && !finished {
		s.Global.LobbyManager.LeaveLobby(p)
	}
	s.unsubscribe()

	if p == nil || !finished {
		return router.Navigate(router.RouteHome)
	}
	return router.NavigateToLobby(s.Global.LobbyManager.FindLobbyByPlayer(p))
}
