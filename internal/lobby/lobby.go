// Package lobby seats players at tables, starts their games and records the finished matches.
package lobby

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Pieczasz/tty-cards/internal/broadcaster"
	"github.com/Pieczasz/tty-cards/internal/elo"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/observability"
)

type Lobby struct {
	mu sync.RWMutex
	// Atomic and shared: a lobby sets it under l.mu, where taking m.mu would invert the lock order.
	offerChanged *atomic.Bool
	game         game.Module
	broadcaster  *broadcaster.Broadcaster[Event]
	leader       *game.Player
	guests       []*game.Player
	options      *options
	code         string
	state        state
	ready        map[string]bool
	kicked       map[string]bool
	activeEngine *game.Engine
	playerSubs   map[string][]<-chan Event
	createdAt    time.Time
}

type Event struct {
	Type   EventType
	engine *game.Engine
}

func (e Event) Seat(playerID string) *game.BoundEngine {
	return game.Bind(e.engine, playerID)
}

type EventType uint8

const (
	EventUnknown EventType = iota
	EventPlayersUpdated
	EventSettingsUpdated
	EventLobbyClosed
	EventGameStarted
)

type state uint

const (
	waiting state = iota
	closed
	inGame
)

type Option func(*options)

type options struct {
	cardGame   string
	maxPlayers int
	isPrivate  bool
	isRanked   bool
}

func WithCardGame(slug string) Option {
	return func(o *options) {
		o.cardGame = slug
	}
}

const defaultMaxPlayers = 4

func WithMaxPlayers(limit int) Option {
	return func(o *options) {
		o.maxPlayers = limit
	}
}

func WithPrivate(isPrivate bool) Option {
	return func(o *options) {
		o.isPrivate = isPrivate
	}
}

func WithRanked(isRanked bool) Option {
	return func(o *options) {
		o.isRanked = isRanked
	}
}

func defaultOptions() *options {
	return &options{isPrivate: true}
}

func (l *Lobby) setStateLocked(s state) {
	was := l.onOfferLocked()
	l.state = s
	l.markOfferChangeLocked(was)
}

func (l *Lobby) markOfferChangeLocked(wasOnOffer bool) {
	if l.onOfferLocked() != wasOnOffer {
		l.offerChanged.Store(true)
	}
}

func (l *Lobby) broadcastLocked(event Event) {
	if l.broadcaster != nil {
		l.broadcaster.Broadcast(event)
	}
}

func (l *Lobby) SetPrivate(actor *game.Player, isPrivate bool) error {
	return l.withLeaderSettings(actor, func() error {
		l.options.isPrivate = isPrivate
		return nil
	})
}

func (l *Lobby) SetRanked(actor *game.Player, isRanked bool) error {
	return l.withLeaderSettings(actor, func() error {
		l.options.isRanked = isRanked
		return nil
	})
}

func (l *Lobby) SetMaxPlayers(actor *game.Player, limit int) error {
	return l.withLeaderSettings(actor, func() error {
		current := l.seatCountLocked()
		if limit < current {
			return refusalf("max players cannot be below current roster (%d)", current)
		}
		if limit < l.game.MinPlayers {
			return refusalf("max players must be at least %d for this game", l.game.MinPlayers)
		}
		if limit > l.game.MaxPlayers {
			return refusalf("max players cannot exceed %d for this game", l.game.MaxPlayers)
		}
		l.options.maxPlayers = limit
		return nil
	})
}

func (l *Lobby) withLeaderSettings(actor *game.Player, mutate func() error) error {
	bc, err := l.changeSettings(actor, mutate)
	if err != nil {
		return err
	}
	if bc != nil {
		bc.Broadcast(Event{Type: EventSettingsUpdated})
		bc.Broadcast(Event{Type: EventPlayersUpdated})
	}
	return nil
}

func (l *Lobby) changeSettings(actor *game.Player, mutate func() error) (*broadcaster.Broadcaster[Event], error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.leader.Equal(actor) {
		return nil, fmt.Errorf("%w change settings", errNotLeader)
	}
	if l.state != waiting {
		return nil, errSettingsLocked
	}
	was := l.onOfferLocked()
	if err := mutate(); err != nil {
		return nil, err
	}
	clear(l.ready)
	l.markOfferChangeLocked(was)
	return l.broadcaster, nil
}

type departure struct {
	bc         *broadcaster.Broadcaster[Event]
	event      EventType
	closeLobby bool
}

func (d departure) announce() {
	if d.bc != nil && d.event != EventUnknown {
		d.bc.Broadcast(Event{Type: d.event})
	}
}

// The engine drops the seat in this hold: whoever sees the table empty must find every leave applied.
func (l *Lobby) detachPlayer(p *game.Player) departure {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.unsubscribePlayerLocked(p.ID)
	left := l.removeFromRosterLocked(p)
	if left.event != EventUnknown && l.activeEngine != nil {
		l.activeEngine.RemovePlayer(p.ID)
	}
	return left
}

func (l *Lobby) removeFromRosterLocked(p *game.Player) departure {
	left := departure{bc: l.broadcaster, event: EventPlayersUpdated}
	guest := l.guestIndexLocked(p)
	switch {
	case guest != -1:
		l.removeGuestAtLocked(guest)
	case !l.leader.Equal(p):
		return departure{}
	case len(l.guests) > 0:
		l.leader = l.guests[0]
		l.guests = l.guests[1:]
		clear(l.ready)
	default:
		l.setStateLocked(closed)
		left.event = EventLobbyClosed
		left.closeLobby = true
	}
	return left
}

func (l *Lobby) guestIndexLocked(p *game.Player) int {
	return slices.IndexFunc(l.guests, func(g *game.Player) bool { return g.Equal(p) })
}

func (l *Lobby) removeGuestAtLocked(idx int) {
	g := l.guests[idx]
	l.unsubscribePlayerLocked(g.ID)
	l.guests = slices.Delete(l.guests, idx, idx+1)
	clear(l.ready)
}

func (l *Lobby) Subscribe(playerID string) (<-chan Event, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.broadcaster == nil || l.state == closed {
		return nil, errLobbyClosed
	}
	ch, err := l.broadcaster.Subscribe()
	if err != nil {
		return nil, fmt.Errorf("subscribe to lobby events: %w", err)
	}
	l.playerSubs[playerID] = append(l.playerSubs[playerID], ch)
	return ch, nil
}

func (l *Lobby) Unsubscribe(playerID string, ch <-chan Event) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.broadcaster == nil {
		return
	}
	l.broadcaster.Unsubscribe(ch)
	subs := slices.DeleteFunc(l.playerSubs[playerID], func(sub <-chan Event) bool { return sub == ch })
	if len(subs) == 0 {
		delete(l.playerSubs, playerID)
		return
	}
	l.playerSubs[playerID] = subs
}

func (l *Lobby) unsubscribePlayerLocked(playerID string) {
	if l.broadcaster == nil {
		return
	}
	for _, ch := range l.playerSubs[playerID] {
		l.broadcaster.Unsubscribe(ch)
	}
	delete(l.playerSubs, playerID)
}

func (l *Lobby) toggleReady(p *game.Player, canStart bool, opts ...game.EngineOption) (gameStart, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.state == inGame {
		return gameStart{}, errGameInProgress
	}
	if !l.hasPlayerLocked(p) {
		return gameStart{}, errNotInLobby
	}
	l.ready[p.ID] = !l.ready[p.ID]
	start, err := l.startIfAllReadyLocked(canStart, opts)
	if start.engine == nil {
		l.broadcastLocked(Event{Type: EventPlayersUpdated})
	}
	return start, err
}

func (l *Lobby) startIfAllReadyLocked(canStart bool, opts []game.EngineOption) (gameStart, error) {
	switch {
	case !l.allReadyLocked():
		return gameStart{}, nil
	case !canStart:
		return gameStart{}, errServerRestarting
	}
	return l.startGameLocked(opts)
}

func (l *Lobby) allReadyLocked() bool {
	for p := range l.seatsLocked() {
		if !l.ready[p.ID] {
			return false
		}
	}
	return true
}

func (l *Lobby) seatsLocked() iter.Seq[*game.Player] {
	return func(yield func(*game.Player) bool) {
		if !yield(l.leader) {
			return
		}
		for _, g := range l.guests {
			if !yield(g) {
				return
			}
		}
	}
}

func (l *Lobby) Code() string { return l.code }

func (l *Lobby) ActiveGame() *game.Engine {
	l.mu.RLock()
	defer l.mu.RUnlock()
	if l.state != inGame {
		return nil
	}
	return l.activeEngine
}

func (l *Lobby) Seat(playerID string) *game.BoundEngine {
	engine := l.ActiveGame()
	if engine == nil || engine.IsFinished() {
		return nil
	}
	if !slices.ContainsFunc(engine.Snapshot().Players, func(p game.PlayerSnapshot) bool { return p.ID == playerID }) {
		return nil
	}
	return game.Bind(engine, playerID)
}

func (l *Lobby) InGame() bool { return l.currentState() == inGame }

func (l *Lobby) currentState() state {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.state
}

func (l *Lobby) HasPlayer(p *game.Player) bool {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.hasPlayerLocked(p)
}

func ratingFor(ratings map[string]uint32, slug string) uint32 {
	if rating := ratings[slug]; rating != 0 {
		return rating
	}
	return elo.ToUint32(elo.DefaultRating)
}

func (l *Lobby) averageEloLocked() uint32 {
	var total, seats uint32
	for p := range l.seatsLocked() {
		total += ratingFor(p.Ratings, l.game.Slug)
		seats++
	}
	return total / seats
}

func (l *Lobby) addGuest(p *game.Player) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.state != waiting {
		return errNotAccepting
	}

	if l.kicked[p.ID] {
		return errKicked
	}

	if l.seatCountLocked() >= l.options.maxPlayers {
		return errLobbyFull
	}

	if l.hasPlayerLocked(p) {
		return errAlreadyInLobby
	}

	l.guests = append(l.guests, p)
	l.broadcastLocked(Event{Type: EventPlayersUpdated})
	return nil
}

func (l *Lobby) seatCountLocked() int {
	return 1 + len(l.guests)
}

func (l *Lobby) hasPlayerLocked(p *game.Player) bool {
	for seated := range l.seatsLocked() {
		if seated.Equal(p) {
			return true
		}
	}
	return false
}

func (l *Lobby) startGameLocked(opts []game.EngineOption) (gameStart, error) {
	if l.state != waiting {
		return gameStart{}, errors.New("lobby is not in waiting state")
	}
	if l.seatCountLocked() < l.game.MinPlayers {
		return gameStart{}, refusalf("need at least %d players to start", l.game.MinPlayers)
	}
	engine, err := l.newStartedEngineLocked(opts)
	if err != nil {
		return gameStart{}, err
	}
	start, err := l.watchLocked(engine)
	if err != nil {
		engine.Close()
		return gameStart{}, fmt.Errorf("watch game for lobby %s (%s): %w", l.code, l.game.Slug, err)
	}

	l.setStateLocked(inGame)
	l.activeEngine = engine
	clear(l.ready)
	l.recordGameStartLocked()
	l.broadcastLocked(Event{Type: EventGameStarted, engine: engine})
	return start, nil
}

func (l *Lobby) newStartedEngineLocked(opts []game.EngineOption) (*game.Engine, error) {
	logger := slog.With("lobby", l.code, "game", l.game.Slug)
	players := slices.Collect(l.seatsLocked())
	engine := game.NewEngine(l.game.Factory(), players, append(opts, game.WithLogger(logger))...)
	if err := engine.Start(); err != nil {
		return nil, fmt.Errorf("start game engine for lobby %s (%s): %w", l.code, l.game.Slug, err)
	}
	return engine, nil
}

func (l *Lobby) recordGameStartLocked() {
	observability.GameStarted(context.Background(), l.game.Slug, l.options.isRanked)
	observability.LobbyStarted(context.Background(), l.game.Slug, time.Since(l.createdAt))
}

func (l *Lobby) releaseFinishedGameLocked() *game.Engine {
	if l.state != inGame || l.activeEngine == nil || !l.activeEngine.IsFinished() {
		return nil
	}
	finished := l.activeEngine
	l.setStateLocked(waiting)
	l.activeEngine = nil
	clear(l.ready)
	return finished
}

func (l *Lobby) endHold(playerID string) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	if l.activeEngine != nil {
		l.activeEngine.EndHold(playerID)
	}
}

func (l *Lobby) kickableGuestLocked(host, target *game.Player) (int, error) {
	switch {
	// A kick mid-hand would let a leader farm Elo by dropping whoever is winning.
	case l.state == inGame:
		return -1, errKickInGame
	case !l.leader.Equal(host):
		return -1, fmt.Errorf("%w kick players", errNotLeader)
	}
	idx := l.guestIndexLocked(target)
	if idx == -1 {
		return -1, errNotInLobby
	}
	return idx, nil
}
