// Package game is the rules engine: one Engine per table, the Rules contract a card
// game implements, and the event feed views read.
package game

import (
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/Pieczasz/tty-cards/internal/broadcaster"
	"github.com/Pieczasz/tty-cards/internal/deck"
)

var (
	errClosed = errors.New("game is closed")
	errNoGame = errors.New("no active game")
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
		nilSeatErr: nilSeatErr,
		state:      NewState(rules, seats, nil),
		clock:      newTurnClock(len(players)),
	}
	e.broadcaster = broadcaster.New[Event](FeedCapacity(len(players)), e.feedLogger)
	for _, opt := range opts {
		opt(e)
	}
	return e
}

func (e *Engine) feedLogger() *slog.Logger {
	return e.state.Logger().With("stream", "game")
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

	if err := e.checkCanStartLocked(); err != nil {
		return err
	}
	e.state.CurrentTurn = randomSeat(len(e.state.Players))
	if err := e.state.Rules.OnGameStart(e.state); err != nil {
		return fmt.Errorf("set up game: %w", err)
	}
	e.state.Phase = Playing
	e.settleTurnLocked()
	return nil
}

func randomSeat(seats int) int {
	seat, _ := rand.Int(rand.Reader, big.NewInt(int64(seats)))
	return int(seat.Int64())
}

func (e *Engine) checkCanStartLocked() error {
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
	for i, placed := range ranked {
		standings[i] = e.standingLocked(placed)
	}
	return standings
}

func (e *Engine) standingLocked(placed Placement) Standing {
	p := placed.Player
	if p == nil {
		return Standing{Place: placed.Place}
	}
	return Standing{
		Place:  placed.Place,
		Player: &Player{ID: p.ID, UserID: p.UserID, Name: p.Name},
		Left:   !placed.PlayedOut && slices.ContainsFunc(e.state.LeftPlayers, func(l *Player) bool { return l.ID == p.ID }),
	}
}

// For tests: production code reads the table through Frame.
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
		return errRulesFailed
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
	ranked := e.state.Rules.Standings(e.state)
	switch {
	case firstPlaceIsShared(ranked):
		return nil
	case len(ranked) > 0:
		return ranked[0].Player
	case fallback == nil && len(e.state.Players) > 0:
		return e.state.Players[0]
	}
	return fallback
}

func firstPlaceIsShared(ranked []Placement) bool {
	return len(ranked) > 1 && ranked[1].Place == ranked[0].Place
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
