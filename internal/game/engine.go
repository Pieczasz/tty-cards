// Package game is the rules engine: one Engine per table, the Rules contract a card
// game implements, and the event feed views read.
package game

import (
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/Pieczasz/tty-cards/internal/broadcaster"
	"github.com/Pieczasz/tty-cards/internal/deck"
)

var (
	errClosed        = errors.New("game is closed")
	errNoGame        = errors.New("no active game")
	errRulesPanicked = errors.New("the game hit an internal error and has ended")
)

type Engine struct {
	mu            sync.Mutex
	state         *State
	broadcaster   *broadcaster.Broadcaster[Event]
	closed        bool
	clock         turnClock
	endReason     EndReason
	winner        *Player
	onIdleRemoved func(playerID string)
	nilSeatErr    error
}

type turnClock struct {
	defaultLength time.Duration
	generation    uint64
	timer         *time.Timer
	deadline      time.Time
	missed        map[string]int
	held          map[string]bool
	idleSinceHold map[string]bool
	playerID      string
	length        time.Duration
	missCharged   bool
}

type EngineOption func(*Engine)

func WithLogger(l *slog.Logger) EngineOption {
	return func(e *Engine) {
		e.state.logger = l
	}
}

func WithTurnTimeout(d time.Duration) EngineOption {
	return func(e *Engine) {
		e.clock.defaultLength = d
	}
}

func WithOnIdleRemoved(fn func(playerID string)) EngineOption {
	return func(e *Engine) {
		e.onIdleRemoved = fn
	}
}

const (
	feedsPerSeatWithReconnect  = 2
	spareFeedsWithLobbyWatcher = 8
)

func FeedCapacity(seats int) int {
	return feedsPerSeatWithReconnect*seats + spareFeedsWithLobbyWatcher
}

func NewEngine(rules Rules, players []*Player, opts ...EngineOption) *Engine {
	seats, nilSeatErr := seatCopies(players)
	e := &Engine{
		nilSeatErr:  nilSeatErr,
		state:       NewState(rules, seats, nil),
		broadcaster: broadcaster.New[Event](FeedCapacity(len(players))),
		clock: turnClock{
			defaultLength: DefaultTurnTimeout,
			missed:        make(map[string]int, len(players)),
			held:          make(map[string]bool, len(players)),
			idleSinceHold: make(map[string]bool, len(players)),
		},
	}
	for _, opt := range opts {
		opt(e)
	}
	return e
}

func seatCopies(players []*Player) (seats []*Player, nilSeat error) {
	seats = make([]*Player, 0, len(players))
	for i, p := range players {
		if p == nil {
			nilSeat = fmt.Errorf("seat %d is nil", i)
			continue
		}
		seats = append(seats, withoutCardsOrRatings(p))
	}
	return seats, nilSeat
}

func withoutCardsOrRatings(p *Player) *Player {
	seat := *p
	seat.Cards = nil
	seat.Ratings = nil
	return &seat
}

func (e *Engine) Start() (err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	defer e.recoverRulesPanic(&err)

	if err := e.whyItCannotStartLocked(); err != nil {
		return err
	}
	e.state.CurrentTurn = rand.IntN(len(e.state.Players)) //nolint:gosec // G404: not a secret
	if err := e.state.Rules.OnGameStart(e.state); err != nil {
		return fmt.Errorf("set up game: %w", err)
	}
	e.state.Phase = Playing
	e.settleTurnLocked()
	return nil
}

func (e *Engine) whyItCannotStartLocked() error {
	switch {
	case e.closed:
		return errClosed
	case e.nilSeatErr != nil:
		return e.nilSeatErr
	case e.state.Phase != Waiting:
		return errors.New("game already started")
	case len(e.state.Players) == 0:
		return errors.New("cannot start game with no players")
	}
	return nil
}

func (e *Engine) SubmitAction(playerID string, action Action) (err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	defer e.recoverRulesPanic(&err)
	current, err := e.checkTurnLocked(playerID, action)
	if err != nil {
		return err
	}
	e.clock.forgetIdling(playerID)
	return e.applyActionLocked(current, action)
}

// The clock still plays for a held seat, but its misses do not count: the lobby's grace decides when it is lost.
func (e *Engine) HoldSeat(playerID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.clock.hold(playerID)
}

func (e *Engine) EndHold(playerID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.clock.endHold(playerID)
}

func (e *Engine) RemovePlayer(playerID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	defer e.recoverRulesPanic(nil)
	e.removePlayerLocked(playerID)
}

func (e *Engine) Close() {
	e.mu.Lock()
	e.closed = true
	e.stopTurnTimerLocked()
	e.mu.Unlock()
	e.broadcaster.Close()
}

func (e *Engine) Subscribe() (<-chan Event, error) {
	ch, err := e.broadcaster.Subscribe()
	if err != nil {
		return nil, fmt.Errorf("subscribe to game events: %w", err)
	}
	return ch, nil
}

func (e *Engine) Unsubscribe(ch <-chan Event) {
	e.broadcaster.Unsubscribe(ch)
}

func (e *Engine) Dropped() int64 {
	return e.broadcaster.Dropped()
}

func (e *Engine) SubscriberCount() int {
	return e.broadcaster.Len()
}

func (e *Engine) Snapshot() StateSnapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.snapshotLocked()
}

func (e *Engine) Frame(playerID string, fn func(*State)) (StateSnapshot, []deck.Card, time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()

	snap, hand, remaining := e.snapshotLocked(), e.handCopyLocked(playerID), e.turnRemainingLocked()
	if fn != nil {
		fn(e.state)
	}
	return snap, hand, remaining
}

func (e *Engine) handCopyLocked(playerID string) []deck.Card {
	seat := e.state.SeatIndex(playerID)
	if seat < 0 {
		return nil
	}
	return slices.Clone(e.state.Players[seat].Cards)
}

func (e *Engine) turnRemainingLocked() time.Duration {
	if e.clock.deadline.IsZero() {
		return 0
	}
	return max(time.Until(e.clock.deadline), 0)
}

func (e *Engine) CurrentPlayerID() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.currentPlayerIDLocked()
}

func (e *Engine) currentPlayerIDLocked() string {
	if current := e.currentPlayerLocked(); current != nil {
		return current.ID
	}
	return ""
}

func (e *Engine) EndReason() EndReason {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.endReason
}

func (e *Engine) IsFinished() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.state.Phase == Finished
}

func (e *Engine) Standings() (standings []Standing) {
	e.mu.Lock()
	defer e.mu.Unlock()
	defer func() {
		if r := recover(); r != nil {
			e.state.Logger().Error("rules panicked computing standings", "panic", r, "stack", string(debug.Stack()))
			standings = nil
		}
	}()

	ranked := e.state.Rules.Standings(e.state)
	standings = make([]Standing, len(ranked))
	for i, s := range ranked {
		standings[i] = e.identityOnlyLocked(s)
	}
	return standings
}

func (e *Engine) identityOnlyLocked(s Standing) Standing {
	p := s.Player
	if p == nil {
		return Standing{Place: s.Place}
	}
	return Standing{
		Place:  s.Place,
		Player: &Player{ID: p.ID, UserID: p.UserID, Name: p.Name},
		Left:   !s.PlayedOut && slices.ContainsFunc(e.state.LeftPlayers, func(l *Player) bool { return l.ID == p.ID }),
	}
}

func (e *Engine) WithState(fn func(state *State)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	fn(e.state)
}

func (e *Engine) checkTurnLocked(playerID string, action Action) (*Player, error) {
	if e.closed {
		return nil, errClosed
	}
	if e.state.Phase != Playing {
		return nil, errors.New("game not in playing phase")
	}
	current := e.currentPlayerLocked()
	if current == nil || current.ID != playerID {
		return nil, errors.New("wait for your turn to perform an action")
	}
	if err := e.state.Rules.ValidateAction(e.state, action); err != nil {
		return nil, err //nolint:wrapcheck // the rules' message is the one the player reads
	}
	return current, nil
}

func (e *Engine) applyActionLocked(current *Player, action Action) error {
	err := e.state.Rules.ApplyAction(e.state, action)
	sameTurnContinues := e.state.takeContinuesTurn()
	if err != nil {
		e.endOnRulesErrorLocked(err, current.ID, action.Name())
		return fmt.Errorf("apply action: %w", err)
	}
	if e.state.Rules.CheckWinCondition(e.state) {
		e.finishGameLocked(current, EndReasonWin)
		return nil
	}
	if !sameTurnContinues {
		e.clock.endTurn()
	}
	e.advanceTurnLocked()
	e.broadcaster.Broadcast(Event{Type: EventTurnAdvanced})
	return nil
}

func (e *Engine) endOnRulesErrorLocked(err error, playerID, move string) {
	e.state.Logger().Error("rules error ended the table", "error", err, "player_id", playerID, "action", move)
	e.endGameLocked(nil, EndReasonRulesError)
}

func (e *Engine) finishGameLocked(fallback *Player, reason EndReason) {
	// Finished and the clock stopped before Standings runs, so a rules panic there cannot auto-play.
	e.state.Phase = Finished
	e.stopTurnTimerLocked()
	e.endGameLocked(e.soleWinnerLocked(fallback), reason)
}

func (e *Engine) soleWinnerLocked(fallback *Player) *Player {
	standings := e.state.Rules.Standings(e.state)
	switch {
	case firstPlaceIsShared(standings):
		return nil
	case len(standings) > 0:
		return standings[0].Player
	case fallback == nil && len(e.state.Players) > 0:
		return e.state.Players[0]
	}
	return fallback
}

func firstPlaceIsShared(standings []Standing) bool {
	return len(standings) > 1 && standings[1].Place == standings[0].Place
}

func (e *Engine) endGameLocked(winner *Player, reason EndReason) {
	e.state.Phase = Finished
	e.stopTurnTimerLocked()
	e.winner = winner
	e.endReason = reason

	winnerID := ""
	if winner != nil {
		winnerID = winner.ID
	}
	e.broadcaster.Broadcast(Event{
		Type:     EventGameEnded,
		PlayerID: winnerID,
		Reason:   reason,
	})
}

func (e *Engine) removePlayerLocked(playerID string) {
	seat := e.state.SeatIndex(playerID)
	if e.state.Phase == Finished || seat < 0 {
		return
	}

	leaveHandler := e.leaveHandlerOfLiveTableLocked()
	panicked := e.onPlayerLeavePanickedLocked(leaveHandler, playerID)
	e.vacateSeatLocked(seat)
	if panicked {
		e.endGameLocked(nil, EndReasonRulesError)
		return
	}

	outcome := LeaveSettled
	if leaveHandler != nil {
		var err error
		if outcome, err = leaveHandler.AfterPlayerRemoved(e.state, seat); err != nil {
			e.endOnRulesErrorLocked(err, playerID, "leave")
			return
		}
	}
	e.broadcaster.Broadcast(Event{Type: EventPlayerLeft, PlayerID: playerID})
	e.settleAfterLeaveLocked(outcome)
}

func (e *Engine) leaveHandlerOfLiveTableLocked() PlayerLeaveHandler {
	if h, ok := e.state.Rules.(PlayerLeaveHandler); ok && e.state.Phase == Playing {
		return h
	}
	return nil
}

func (e *Engine) onPlayerLeavePanickedLocked(h PlayerLeaveHandler, playerID string) (panicked bool) {
	if h == nil {
		return false
	}
	defer func() {
		if r := recover(); r != nil {
			e.logRulesPanic(r)
			panicked = true
		}
	}()
	h.OnPlayerLeave(e.state, playerID)
	return false
}

func (e *Engine) vacateSeatLocked(seat int) {
	leaver := e.state.Players[seat]
	e.state.LeftPlayers = append(e.state.LeftPlayers, leaver)
	e.state.Players = slices.Delete(e.state.Players, seat, seat+1)
	delete(e.clock.held, leaver.ID)
	e.clock.forgetIdling(leaver.ID)

	if e.state.CurrentTurn > seat {
		e.state.CurrentTurn--
	}
	// Clamped before AfterPlayerRemoved: the poker hook indexes Players by this cursor unguarded.
	e.clampTurnLocked()
}

func (e *Engine) settleAfterLeaveLocked(outcome LeaveOutcome) {
	if e.state.Phase != Playing {
		return
	}

	switch {
	case len(e.state.Players) == 0:
		e.endGameLocked(nil, EndReasonAbandoned)
	case outcome == LeaveInterruptsMatch:
		e.finishGameLocked(nil, EndReasonInterrupted)
	case e.state.Rules.CheckWinCondition(e.state):
		e.finishGameLocked(nil, EndReasonWin)
	case len(e.state.Players) == 1 && outcome != LeaveKeepsHandOpen:
		e.endGameLocked(e.state.Players[0], EndReasonForfeit)
	default:
		e.settleTurnLocked()
		e.broadcaster.Broadcast(Event{Type: EventTurnAdvanced})
	}
}

func (e *Engine) snapshotLocked() StateSnapshot {
	state := e.state
	var snap StateSnapshot
	snap.Phase = state.Phase
	snap.EndReason = e.endReason
	if state.Deck != nil {
		snap.DeckSize = state.Deck.Size()
	}
	if state.Discard != nil {
		if top, ok := state.Discard.Peek(); ok {
			snap.TopDiscard = top
		}
	}
	if e.winner != nil {
		snap.WinnerName = e.winner.DisplayName()
	}
	if current := e.currentPlayerLocked(); current != nil {
		snap.CurrentPlayerName = current.DisplayName()
		snap.CurrentPlayerID = current.ID
	}
	snap.Players, snap.Leavers = seatSnapshots(state.Players), seatSnapshots(state.LeftPlayers)
	return snap
}

func seatSnapshots(players []*Player) []PlayerSnapshot {
	seats := make([]PlayerSnapshot, 0, len(players))
	for _, p := range players {
		seats = append(seats, PlayerSnapshot{ID: p.ID, Name: p.DisplayName(), HandSize: len(p.Cards)})
	}
	return seats
}

func (e *Engine) currentPlayerLocked() *Player {
	if e.state.CurrentTurn < 0 || e.state.CurrentTurn >= len(e.state.Players) {
		return nil
	}
	return e.state.Players[e.state.CurrentTurn]
}

func (e *Engine) advanceTurnLocked() {
	if e.state.OverrideNextTurn == nil {
		e.state.CurrentTurn++
	}
	e.settleTurnLocked()
}

func (e *Engine) settleTurnLocked() {
	if e.state.OverrideNextTurn != nil {
		e.state.CurrentTurn = *e.state.OverrideNextTurn
		e.state.OverrideNextTurn = nil
	}
	e.clampTurnLocked()
	e.armTurnTimerLocked()
}

func (e *Engine) clampTurnLocked() {
	e.state.CurrentTurn = SeatAt(e.state.CurrentTurn, len(e.state.Players))
}
