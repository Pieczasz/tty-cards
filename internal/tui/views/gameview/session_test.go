package gameview

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/crazyeight"
	"github.com/Pieczasz/tty-cards/internal/game/gametest"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
	"github.com/Pieczasz/tty-cards/internal/tui/views"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview/finale"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSession_Listen_DeliversWhatTheEngineBroadcasts(t *testing.T) {
	t.Parallel()

	events := make(chan game.Event, 1)
	events <- game.Event{Type: game.EventTurnAdvanced}
	s := Session{events: events}

	msg := s.Listen()()

	require.IsType(t, EventMsg{}, msg)
	assert.Equal(t, game.EventTurnAdvanced, msg.(EventMsg).Type)
}

func TestHandleFrame_DropsWhatAnotherSessionArmed(t *testing.T) {
	t.Parallel()

	mine, theirs := make(chan game.Event), make(chan game.Event)
	s := &Session{events: mine, Base: BaseState{Phase: game.Playing}}
	synced := false
	sync := func() { synced = true }

	for name, msg := range map[string]tea.Msg{
		"an event":               EventMsg{Event: game.Event{Type: game.EventTurnAdvanced}, Source: theirs},
		"a clock tick":           ClockTickMsg{Source: theirs},
		"an untagged clock tick": ClockTickMsg{},
	} {
		cmd, handled := s.handleFrame(msg, sync)
		assert.True(t, handled, "%s is still consumed", name)
		assert.Nil(t, cmd, "%s from another session must not re-arm anything", name)
	}
	assert.False(t, synced, "nor resync this one")

	cmd, _ := s.handleFrame(ClockTickMsg{Source: mine}, sync)
	assert.NotNil(t, cmd, "this session's own tick still keeps the clock going")
}

func TestSession_Listen_TagsItsOwnFeed(t *testing.T) {
	t.Parallel()

	events := make(chan game.Event, 1)
	events <- game.Event{Type: game.EventTurnAdvanced}
	s := Session{events: events}

	msg, ok := s.Listen()().(EventMsg)
	require.True(t, ok)
	assert.Equal(t, (<-chan game.Event)(events), msg.Source)
}

func TestSession_Listen_EndsQuietlyWithoutAFeed(t *testing.T) {
	t.Parallel()

	var none Session
	assert.Nil(t, none.Listen()(), "no feed is not an event")

	closed := make(chan game.Event)
	close(closed)
	ended := Session{events: closed}
	assert.Nil(t, ended.Listen()(), "a closed feed ends the listener")
}

func TestSession_Listen_UnsubscribeBeforeRunDoesNotBlock(t *testing.T) {
	t.Parallel()

	events := make(chan game.Event, 1)
	events <- game.Event{Type: game.EventTurnAdvanced}
	s := Session{events: events}

	cmd := s.Listen()
	s.events = nil
	assert.NotNil(t, cmd())
}

func TestSession_InitArmsBothTheFeedAndTheClock(t *testing.T) {
	t.Parallel()

	var s Session
	assert.Len(t, s.Init()(), 2)
}

func TestSession_IdleRemoved_OnlyForThisPlayersSeat(t *testing.T) {
	t.Parallel()

	var unbound Session
	assert.False(t, unbound.IdleRemoved(game.Event{Type: game.EventPlayerIdle, PlayerID: "1"}),
		"an unbound session has no seat to lose")
}

func TestSession_Dispatch(t *testing.T) {
	t.Parallel()

	var keys []string
	recordKey := func(key string) tea.Cmd {
		keys = append(keys, key)
		return nil
	}
	synced := false
	sync := func() { synced = true }
	var s Session

	assert.Nil(t, s.Dispatch(tea.WindowSizeMsg{Width: 120, Height: 50}, sync, recordKey))
	assert.Equal(t, 120, s.Global.Width, "the frame handles a resize")

	assert.Nil(t, s.Dispatch(struct{}{}, sync, recordKey))
	assert.Nil(t, s.Dispatch(tuitest.Key("enter"), sync, recordKey))

	assert.Equal(t, []string{"enter"}, keys, "only a key press reaches the view")
	assert.False(t, synced)
}

func TestSession_HandleCursorKey(t *testing.T) {
	t.Parallel()
	hand := []deck.Card{
		{Rank: deck.Two, Suit: deck.Clubs},
		{Rank: deck.Three, Suit: deck.Clubs},
		{Rank: deck.Four, Suit: deck.Clubs},
	}
	s := Session{Base: BaseState{Hand: hand}}

	steps := []struct {
		key      string
		handled  bool
		selected int
	}{
		{"right", true, 1},
		{"l", true, 2},
		{"left", true, 1},
		{"h", true, 0},
		{"2", true, 2},
		{"9", true, 2},
		{"space", false, 2},
		{"k", false, 2},
	}
	for _, step := range steps {
		assert.Equal(t, step.handled, s.HandleCursorKey(step.key), "key %q", step.key)
		assert.Equal(t, step.selected, s.Selected, "after key %q", step.key)
	}
}

func TestSession_Cursor(t *testing.T) {
	t.Parallel()
	hand := []deck.Card{
		{Rank: deck.Two, Suit: deck.Clubs},
		{Rank: deck.Three, Suit: deck.Clubs},
		{Rank: deck.Four, Suit: deck.Clubs},
	}

	t.Run("moves and stops at both ends", func(t *testing.T) {
		t.Parallel()
		s := Session{Base: BaseState{Hand: hand}}

		s.moveCursor(-1)
		assert.Equal(t, 0, s.Selected, "left of the first card stays put")

		s.moveCursor(1)
		s.moveCursor(1)
		s.moveCursor(1)
		assert.Equal(t, 2, s.Selected, "right of the last card stays put")
	})

	t.Run("an empty hand keeps the cursor at zero", func(t *testing.T) {
		t.Parallel()
		var s Session
		s.moveCursor(1)
		assert.Equal(t, 0, s.Selected)

		_, ok := s.SelectedCard()
		assert.False(t, ok)
	})

	t.Run("digits select within the hand and are ignored past it", func(t *testing.T) {
		t.Parallel()
		s := Session{Base: BaseState{Hand: hand}}

		s.selectDigit("2")
		assert.Equal(t, 2, s.Selected)

		s.selectDigit("7")
		assert.Equal(t, 2, s.Selected, "a digit past the hand changes nothing")

		s.selectDigit("x")
		assert.Equal(t, 2, s.Selected, "a non-digit changes nothing")
	})

	t.Run("SelectedCard follows the cursor", func(t *testing.T) {
		t.Parallel()
		s := Session{Base: BaseState{Hand: hand}, Selected: 1}
		card, ok := s.SelectedCard()
		require.True(t, ok)
		assert.Equal(t, hand[1], card)
	})
}

func TestSession_SubmitWithoutASeatIsRefused(t *testing.T) {
	t.Parallel()
	var s Session
	require.ErrorIs(t, s.Submit(nil), errNotSeated)
}

func TestSession_IdleExemptOnlyWhilePlaying(t *testing.T) {
	t.Parallel()

	for phase, want := range map[game.Phase]bool{game.Waiting: false, game.Playing: true, game.Finished: false} {
		s := Session{Base: BaseState{Phase: phase}}
		assert.Equal(t, want, s.IdleExempt(), "phase %v", phase)
	}
}

func TestSession_UnsubscribeIsIdempotent(t *testing.T) {
	t.Parallel()
	var s Session
	assert.NotPanics(t, func() {
		s.unsubscribe()
		s.Close()
	})
}

func startedSession(t *testing.T) (*game.Engine, Session) {
	t.Helper()
	players := []*game.Player{
		{ID: testutil.SeatID(1), UserID: testutil.UID(1), Name: "alice"},
		{ID: testutil.SeatID(2), UserID: testutil.UID(2), Name: "bob"},
	}
	engine := game.NewEngine(&crazyeight.Rules{}, players)
	require.NoError(t, engine.Start())
	t.Cleanup(engine.Close)

	global := router.GlobalContext{Player: lobby.NewPlayer(&db.User{ID: testutil.UID(1), Username: "alice"})}
	s := NewSession(global, game.Bind(engine, views.SessionPlayerID(global)), "crazy_eights", finale.Flavour{})
	require.NoError(t, s.ActionErr)
	return engine, s
}

func TestNewSession_BindsAndSubscribes(t *testing.T) {
	t.Parallel()
	engine, s := startedSession(t)

	require.NotNil(t, s.Bound)
	assert.Equal(t, testutil.SeatID(1), s.HeroID())
	assert.NotNil(t, s.events)
	assert.Equal(t, 1, engine.SubscriberCount())
}

func TestNewSession_WithoutAUserStillBuildsAView(t *testing.T) {
	t.Parallel()
	s := NewSession(router.GlobalContext{}, nil, "crazy_eights", finale.Flavour{})
	require.NoError(t, s.ActionErr)
	assert.Nil(t, s.Bound)
	assert.Empty(t, s.HeroID())
	assert.Nil(t, s.events)
	assert.NotPanics(t, func() { s.Sync(nil) }, "an unbound view still renders")
}

func TestSession_SyncBase(t *testing.T) {
	t.Parallel()
	_, s := startedSession(t)
	s.Sync(nil)

	assert.Equal(t, game.Playing, s.Base.Phase)
	assert.NotEmpty(t, s.Base.Hand, "the bound seat sees its own hand")
	assert.Len(t, s.Base.Opponents, 1, "and only the other player as an opponent")

	require.Len(t, s.Base.Seats, 2)
	assert.Equal(t, []string{testutil.SeatID(1), testutil.SeatID(2)}, seatIDs(s.Base))
	assert.Equal(t, map[string]string{testutil.SeatID(1): "alice", testutil.SeatID(2): "bob"}, s.Base.SeatNames())
	assert.Positive(t, s.Base.DeckSize)
	assert.Equal(t, game.EndReasonUnknown, s.Base.EndReason, "a live table has not ended")
}

func TestSession_SyncBase_SaysWhyTheTableEnded(t *testing.T) {
	t.Parallel()
	engine, s := startedSession(t)
	engine.RemovePlayer(testutil.SeatID(2))
	s.Sync(nil)

	assert.Equal(t, game.Finished, s.Base.Phase)
	assert.Equal(t, game.EndReasonForfeit, s.Base.EndReason)
}

func TestSession_SyncBase_PullsTheCursorBackIntoAShrinkingHand(t *testing.T) {
	t.Parallel()
	_, s := startedSession(t)
	s.Sync(nil)

	s.Selected = len(s.Base.Hand) + 5
	s.Sync(nil)
	assert.Equal(t, len(s.Base.Hand)-1, s.Selected)
}

func TestSession_SeatNamesFallBackToThePlayerID(t *testing.T) {
	t.Parallel()
	base := BaseState{Seats: []game.PlayerSnapshot{{ID: "7", Name: "7"}}}
	assert.Equal(t, map[string]string{"7": "7"}, base.SeatNames())
}

func TestSession_UnsubscribeReleasesTheEngineSlot(t *testing.T) {
	t.Parallel()
	engine, s := startedSession(t)
	require.Equal(t, 1, engine.SubscriberCount())

	s.unsubscribe()

	assert.Zero(t, engine.SubscriberCount())
	assert.Nil(t, s.events)
}

func TestSession_Leave(t *testing.T) {
	t.Parallel()

	t.Run("a player with no session goes home and unsubscribes", func(t *testing.T) {
		t.Parallel()
		engine, s := startedSession(t)
		s.Global.Player = nil
		s.Sync(nil)

		msg := s.Leave()()

		require.IsType(t, router.ChangeViewMsg{}, msg)
		assert.Equal(t, router.RouteHome, msg.(router.ChangeViewMsg).ViewName)
		assert.Zero(t, engine.SubscriberCount(), "leaving always releases the feed")
	})

	t.Run("a finished game with no session still goes home", func(t *testing.T) {
		t.Parallel()
		_, s := startedSession(t)
		s.Global.Player = nil
		s.Base.Phase = game.Finished

		msg := s.Leave()()
		assert.Equal(t, router.RouteHome, msg.(router.ChangeViewMsg).ViewName)
	})
}

func seatedSession(t *testing.T) (*lobby.Manager, *game.Player, Session) {
	t.Helper()
	_, s := startedSession(t)
	manager := lobby.NewManager(t.Context(), nil, game.NewRegistry(game.Module{
		Name: "Crazy Eights", Slug: "crazy_eights", MinPlayers: crazyeight.MinPlayers, MaxPlayers: crazyeight.MaxPlayers,
		Factory: func() game.Rules { return &crazyeight.Rules{} },
	}))
	alice := s.Global.Player
	_, err := manager.CreateLobby(alice, lobby.WithCardGame("crazy_eights"))
	require.NoError(t, err)
	s.Global.LobbyManager = manager
	s.Global.Theme = styles.NewTheme(true)
	s.Sync(nil)
	require.Equal(t, game.Playing, s.Base.Phase)
	return manager, alice, s
}

func TestSession_HandleLeaveKey(t *testing.T) {
	t.Parallel()

	t.Run("one esc while playing only asks", func(t *testing.T) {
		t.Parallel()
		manager, alice, s := seatedSession(t)

		cmd, handled := s.HandleLeaveKey("esc")

		assert.True(t, handled)
		assert.Nil(t, cmd, "asking does not navigate")
		assert.NotNil(t, manager.FindLobbyByPlayer(alice), "and does not forfeit the seat")
		_, showing := s.LeaveConfirmScreen()
		assert.True(t, showing)
	})

	t.Run("esc then y leaves and forfeits", func(t *testing.T) {
		t.Parallel()
		manager, alice, s := seatedSession(t)

		s.HandleLeaveKey("esc")
		cmd, handled := s.HandleLeaveKey("y")

		require.True(t, handled)
		require.NotNil(t, cmd)
		assert.Equal(t, router.RouteHome, cmd().(router.ChangeViewMsg).ViewName)
		assert.Nil(t, manager.FindLobbyByPlayer(alice), "y is the forfeit")
	})

	t.Run("a capital Y is a yes", func(t *testing.T) {
		t.Parallel()
		manager, alice, s := seatedSession(t)

		s.HandleLeaveKey("esc")
		s.HandleLeaveKey("Y")

		assert.Nil(t, manager.FindLobbyByPlayer(alice))
	})

	t.Run("anything else disarms and is swallowed", func(t *testing.T) {
		t.Parallel()
		manager, alice, s := seatedSession(t)

		s.HandleLeaveKey("esc")
		cmd, handled := s.HandleLeaveKey("enter")

		assert.True(t, handled, "the disarming key must not also play a card")
		assert.Nil(t, cmd)
		assert.NotNil(t, manager.FindLobbyByPlayer(alice))
		_, showing := s.LeaveConfirmScreen()
		assert.False(t, showing)

		_, handled = s.HandleLeaveKey("y")
		assert.False(t, handled, "a y with nothing armed is just a key")
		assert.NotNil(t, manager.FindLobbyByPlayer(alice))
	})

	t.Run("other keys pass through while nothing is armed", func(t *testing.T) {
		t.Parallel()
		_, _, s := seatedSession(t)

		for _, key := range []string{"enter", "d", "space", "y"} {
			_, handled := s.HandleLeaveKey(key)
			assert.False(t, handled, "%q belongs to the view", key)
		}
	})

	t.Run("esc while waiting asks and does not leave", func(t *testing.T) {
		t.Parallel()
		manager, alice, s := seatedSession(t)
		s.Base.Phase = game.Waiting

		cmd, handled := s.HandleLeaveKey("esc")

		assert.True(t, handled)
		assert.Nil(t, cmd, "waiting is not a finished game; esc must not leave")
		assert.NotNil(t, manager.FindLobbyByPlayer(alice))
		_, showing := s.LeaveConfirmScreen()
		assert.True(t, showing)
	})

	t.Run("once finished esc and enter leave at once", func(t *testing.T) {
		t.Parallel()
		for _, key := range []string{"esc", "enter"} {
			_, _, s := seatedSession(t)
			s.Base.Phase = game.Finished

			cmd, handled := s.HandleLeaveKey(key)

			require.True(t, handled, key)
			require.NotNil(t, cmd, "%s on a finished table leaves", key)
			assert.Equal(t, router.RouteLobby, cmd().(router.ChangeViewMsg).ViewName)
		}
	})

	t.Run("a game that ends under the prompt disarms it", func(t *testing.T) {
		t.Parallel()
		_, _, s := seatedSession(t)
		s.HandleLeaveKey("esc")
		s.Base.Phase = game.Finished

		_, showing := s.LeaveConfirmScreen()
		assert.False(t, showing, "no forfeit prompt over a finished game")
		cmd, handled := s.HandleLeaveKey("esc")
		require.True(t, handled)
		assert.NotNil(t, cmd)
	})
}

func TestSession_LeaveConfirmScreenFits(t *testing.T) {
	t.Parallel()
	for _, size := range tuitest.FitSizes {
		_, _, s := seatedSession(t)
		s.Global.Width, s.Global.Height = size.Width, size.Height
		s.HandleLeaveKey("esc")

		out, ok := s.LeaveConfirmScreen()

		require.True(t, ok)
		assert.Contains(t, out, "forfeit")
		assert.LessOrEqual(t, lg.Height(out), size.Height, "%dx%d", size.Width, size.Height)
		assert.LessOrEqual(t, lg.Width(out), size.Width, "%dx%d", size.Width, size.Height)
	}
}

func TestSession_SubmitRemembersTheRejection(t *testing.T) {
	t.Parallel()
	var s Session
	err := s.Submit(nil)
	require.ErrorIs(t, s.ActionErr, errNotSeated)
	assert.Equal(t, err, s.ActionErr)
}

func TestSyncBaseState_ReadsTheGameStateInTheSameHold(t *testing.T) {
	t.Parallel()
	_, s := startedSession(t)

	var extraSuit deck.Suit
	var extraSeen bool
	s.Sync(func(state *game.State) {
		var extra *crazyeight.State
		extra, extraSeen = state.Extra.(*crazyeight.State)
		if extraSeen {
			extraSuit = extra.CurrentSuit
		}
	})

	require.True(t, extraSeen, "the per-game state is handed to the caller")
	assert.Equal(t, s.Base.TopDiscard.Suit, extraSuit,
		"the snapshot and the per-game read describe the same deal")
	assert.Equal(t, s.Base.CurrentPlayerID == s.Bound.PlayerID(), s.Base.MyTurn,
		"MyTurn comes off the same snapshot as CurrentPlayerID")
}

func TestSyncBaseState_OpponentsExcludeTheHero(t *testing.T) {
	t.Parallel()

	var unbound BaseState
	assert.Empty(t, unbound.Opponents)

	_, s := startedSession(t)
	s.Sync(nil)
	for _, opp := range s.Base.Opponents {
		assert.NotEqual(t, s.Bound.PlayerID(), opp.ID)
	}
	assert.Len(t, s.Base.Seats, len(s.Base.Opponents)+1)
}

func TestSyncBaseState_OpponentsRunClockwiseFromTheHero(t *testing.T) {
	t.Parallel()

	engine := game.NewEngine(&crazyeight.Rules{}, testutil.Players(4))
	require.NoError(t, engine.Start())
	t.Cleanup(engine.Close)

	global := router.GlobalContext{Player: lobby.NewPlayer(&db.User{ID: testutil.UID(3)})}
	s := NewSession(global, game.Bind(engine, views.SessionPlayerID(global)), "crazy_eights", finale.Flavour{})
	require.NoError(t, s.ActionErr)
	t.Cleanup(s.Close)
	s.Sync(nil)

	ids := make([]string, 0, len(s.Base.Opponents))
	for _, o := range s.Base.Opponents {
		ids = append(ids, o.ID)
	}
	assert.Equal(t, []string{testutil.SeatID(4), testutil.SeatID(1), testutil.SeatID(2)}, ids)
	assert.Equal(t, []string{testutil.SeatID(1), testutil.SeatID(2), testutil.SeatID(3), testutil.SeatID(4)},
		seatIDs(s.Base), "Seats stays in engine order")
}

func TestSession_ARefusalClearsWhenTheTurnMovesOn(t *testing.T) {
	t.Parallel()
	engine, s := startedSession(t)
	s.Sync(nil)
	onTurn := s.Base.CurrentPlayerID

	require.Error(t, s.Submit(gametest.ForeignAction{}), "a move the table does not know is refused")
	s.Sync(nil)
	require.Error(t, s.ActionErr, "the refusal stays while the same seat is on turn")

	require.NoError(t, engine.SubmitAction(onTurn, crazyeight.ActionDrawCard{}))
	s.Sync(nil)
	assert.NoError(t, s.ActionErr, "the refusal outlived the turn it was about")
}

func TestSession_ASecondMoveBeforeTheFirstIsShownIsNotAccepted(t *testing.T) {
	t.Parallel()
	engine, s := startedSession(t)
	engine.WithState(func(state *game.State) { state.CurrentTurn = 0 })
	s.Sync(nil)
	cards := len(s.Base.Hand)

	assert.True(t, s.SubmitOnTurn(crazyeight.ActionDrawCard{}))
	assert.False(t, s.SubmitOnTurn(crazyeight.ActionDrawCard{}), "the table never got this one")
	require.NoError(t, s.ActionErr, "and it is dropped without a complaint")

	s.Sync(nil)
	assert.Len(t, s.Base.Hand, cards+1)
}

func seatIDs(b BaseState) []string {
	ids := make([]string, len(b.Seats))
	for i, seat := range b.Seats {
		ids[i] = seat.ID
	}
	return ids
}

func TestSession_AScoreboardHoldsEnterBackOncePerHand(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var s Session
		passes := func(key string) bool {
			reached := false
			s.Dispatch(tuitest.Key(key), func() {}, func(string) tea.Cmd {
				reached = true
				return nil
			})
			return reached
		}
		require.True(t, passes("enter"))

		s.NoteResult(1)
		assert.False(t, passes("enter"))
		assert.True(t, passes("esc"), "between hands esc only asks")

		time.Sleep(finale.CarryOverGuard)
		s.NoteResult(1)
		assert.True(t, passes("enter"), "the same scoreboard synced again starts nothing")

		s.NoteResult(2)
		assert.False(t, passes("enter"), "blinds that put everyone all in go from one scoreboard to the next")
	})
}
