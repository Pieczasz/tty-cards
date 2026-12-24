package lobby

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Pieczasz/tty-cards/internal/broadcaster"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/drain"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/observability"
	"github.com/Pieczasz/tty-cards/internal/ratelimit"
)

const (
	CodeLength          = 8
	lobbyCodeAttempts   = 10
	joinRateLimitCount  = 10
	joinRateLimitWindow = time.Second
)

var lobbyCodePattern = regexp.MustCompile(`^[A-Z0-9]{` + strconv.Itoa(CodeLength) + `}$`)

type Manager struct {
	mu           sync.RWMutex
	lobbies      map[string]*Lobby
	playerLobby  map[string]*Lobby
	freshRatings map[string]map[string]db.StoredRating
	games        *game.Registry
	browse       browseCache
	matches      matchRecorder
	appCtx       context.Context
	joinLimiter  *ratelimit.SlidingWindow
	watchers     drain.Gate
	shuttingDown atomic.Bool
	grace        graceTimers
	engineOpts   []game.EngineOption
}

func NewManager(ctx context.Context, matchRepo db.MatchRepository, games *game.Registry) *Manager {
	if games == nil {
		panic("lobby.NewManager: nil game registry")
	}
	return &Manager{
		lobbies:      make(map[string]*Lobby),
		playerLobby:  make(map[string]*Lobby),
		freshRatings: make(map[string]map[string]db.StoredRating),
		games:        games,
		grace:        newGraceTimers(),
		matches:      matchRecorder{repo: matchRepo},
		appCtx:       ctx,
		joinLimiter:  ratelimit.New(joinRateLimitCount, joinRateLimitWindow),
	}
}

func (m *Manager) generateLobbyCodeLocked() (string, error) {
	for range lobbyCodeAttempts {
		if code := rand.Text()[:CodeLength]; m.lobbies[code] == nil {
			return code, nil
		}
	}
	return "", fmt.Errorf("generate lobby code: every one of %d attempts collided", lobbyCodeAttempts)
}

func validCode(code string) bool {
	return lobbyCodePattern.MatchString(code)
}

func (m *Manager) CreateLobby(leader *game.Player, opts ...Option) (*Lobby, error) {
	options, mod, err := m.tableOptions(opts)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if _, seated := m.playerLobby[leader.ID]; seated {
		return nil, errAlreadyInLobby
	}
	code, err := m.generateLobbyCodeLocked()
	if err != nil {
		return nil, err
	}
	lobby := m.newLobby(code, mod, options, withRatings(leader, m.freshRatings[leader.ID]))
	m.lobbies[code] = lobby
	m.playerLobby[lobby.leader.ID] = lobby
	m.browse.invalidate()
	return lobby, nil
}

func (m *Manager) tableOptions(opts []Option) (*options, game.Module, error) {
	options := defaultOptions()
	for _, opt := range opts {
		opt(options)
	}
	if options.cardGame == "" {
		return nil, game.Module{}, errNoCardGame
	}
	mod, ok := m.games.Module(options.cardGame)
	if !ok {
		return nil, game.Module{}, fmt.Errorf("%w: %q", errUnknownGame, options.cardGame)
	}
	if options.maxPlayers == 0 {
		options.maxPlayers = min(max(defaultMaxPlayers, mod.MinPlayers), mod.MaxPlayers)
	}
	if options.maxPlayers < mod.MinPlayers || options.maxPlayers > mod.MaxPlayers {
		return nil, game.Module{}, refusalf("max players must be between %d and %d for %s",
			mod.MinPlayers, mod.MaxPlayers, mod.Name)
	}
	return options, mod, nil
}

func (m *Manager) newLobby(code string, mod game.Module, options *options, leader *game.Player) *Lobby {
	return &Lobby{
		offerChanged: &m.browse.offerChanged,
		game:         mod,
		leader:       leader,
		options:      options,
		code:         code,
		ready:        make(map[string]bool),
		kicked:       make(map[string]bool),
		// Sized for the game's ceiling: SetMaxPlayers comes later.
		broadcaster: broadcaster.New[Event](game.FeedCapacity(mod.MaxPlayers)),
		playerSubs:  make(map[string][]<-chan Event),
		createdAt:   time.Now(),
	}
}

func (m *Manager) ToggleReady(p *game.Player) error {
	l := m.FindLobbyByPlayer(p)
	if l == nil {
		return errNotInLobby
	}
	m.releaseFinishedGame(l)
	release, canStart := m.watchers.Enter()
	start, err := l.toggleReady(p, canStart, append(slices.Clone(m.engineOpts), m.leaveWhenIdleRemoved(l))...)
	if start.engine == nil {
		release()
		return err
	}
	go func() {
		defer release()
		m.watchGame(l, start)
	}()
	return err
}

func (m *Manager) JoinLobbyByCode(ctx context.Context, code string, p *game.Player) (*Lobby, error) {
	lobby, outcome, err := m.join(code, p)
	observability.LobbyJoin(ctx, outcome)
	if errors.Is(err, errJoinRateLimited) {
		observability.RateLimitReject(ctx, "lobby_join")
	}
	return lobby, err
}

func (m *Manager) join(code string, p *game.Player) (_ *Lobby, outcome string, _ error) {
	if !validCode(code) {
		return nil, "invalid_code", errInvalidCode
	}
	if !m.joinLimiter.Allow("join:" + p.ID) {
		return nil, "rate_limited", errJoinRateLimited
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if _, seated := m.playerLobby[p.ID]; seated {
		return nil, "already_in_lobby", errAlreadyInLobby
	}
	lobby, exists := m.lobbies[code]
	if !exists {
		return nil, "not_found", errLobbyNotFound
	}
	p = withRatings(p, m.freshRatings[p.ID])
	if err := lobby.addGuest(p); err != nil {
		return nil, "refused", err
	}
	m.playerLobby[p.ID] = lobby
	return lobby, "ok", nil
}

func (m *Manager) FindLobbyByPlayer(p *game.Player) *Lobby {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.playerLobby[p.ID]
}

func (m *Manager) FindLobbyByCode(code string) (*Lobby, error) {
	if !validCode(code) {
		return nil, errInvalidCode
	}
	m.mu.RLock()
	defer m.mu.RUnlock()

	lobby, exists := m.lobbies[code]
	if !exists {
		return nil, errLobbyNotFound
	}
	return lobby, nil
}

func (m *Manager) LeaveLobby(p *game.Player) {
	if p == nil {
		return
	}
	m.leave(p, nil)
}

func (m *Manager) leaveWhenIdleRemoved(l *Lobby) game.EngineOption {
	return game.WithOnIdleRemoved(func(playerID string) { m.giveUpIdleSeat(l, playerID) })
}

// Only while still indexed to l: the hook runs unlocked, and a player who moved on keeps the new seat.
func (m *Manager) giveUpIdleSeat(l *Lobby, playerID string) {
	m.leave(&game.Player{ID: playerID}, l)
}

func (m *Manager) leave(p *game.Player, from *Lobby) {
	left, gone := m.vacate(p, from)
	left.announce()
	gone.close(m.appCtx)
}

func (m *Manager) vacate(p *game.Player, from *Lobby) (departure, closing) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.playerLobby[p.ID]
	if from != nil && l != from {
		return departure{}, closing{}
	}
	m.unseatLocked(p.ID)
	if l == nil {
		return departure{}, closing{}
	}
	left := l.detachPlayer(p)
	if !left.closeLobby {
		return left, closing{}
	}
	return left, m.removeLobbyLocked(l)
}

func (m *Manager) Stats() (playing, open int) {
	for _, l := range m.tables() {
		switch l.currentState() {
		case inGame:
			playing++
		case waiting:
			open++
		case closed:
		}
	}
	return playing, open
}

func (m *Manager) tables() []*Lobby {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Collect(maps.Values(m.lobbies))
}

func (m *Manager) Kick(host, target *game.Player) error {
	if host == nil || target == nil {
		return errors.New("host and target are required")
	}
	if host.Equal(target) {
		return errKickSelf
	}

	kicked, err := m.vacateGuest(host, target)
	if err != nil {
		return err
	}
	kicked.announce()
	return nil
}

func (m *Manager) vacateGuest(host, target *game.Player) (departure, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.playerLobby[host.ID]
	if l == nil {
		return departure{}, errHostNotInLobby
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	idx, err := l.kickableGuestLocked(host, target)
	if err != nil {
		return departure{}, err
	}
	l.removeGuestAtLocked(idx)
	l.kicked[target.ID] = true
	m.unseatLocked(target.ID)
	return departure{bc: l.broadcaster, event: EventPlayersUpdated}, nil
}

func (m *Manager) RemoveLobby(code string) {
	m.mu.Lock()
	var gone closing
	if l, exists := m.lobbies[code]; exists {
		gone = m.removeLobbyLocked(l)
	}
	m.mu.Unlock()
	gone.close(m.appCtx)
}

type closing struct {
	engine *game.Engine
	bc     *broadcaster.Broadcaster[Event]
}

func (c closing) close(ctx context.Context) {
	if c.engine != nil {
		c.engine.Close()
	}
	if c.bc != nil {
		if n := c.bc.Dropped(); n > 0 {
			observability.BroadcastDropped(ctx, "lobby", n)
		}
		c.bc.Close()
	}
}

func (m *Manager) removeLobbyLocked(l *Lobby) closing {
	delete(m.lobbies, l.code)
	m.browse.invalidate()

	l.mu.Lock()
	defer l.mu.Unlock()
	for p := range l.seatsLocked() {
		m.unseatLocked(p.ID)
	}
	gone := closing{engine: l.activeEngine, bc: l.broadcaster}
	l.activeEngine = nil
	l.broadcaster = nil
	return gone
}

// A hold outliving its mapping would later take the player out of their next table.
func (m *Manager) unseatLocked(playerID string) {
	delete(m.playerLobby, playerID)
	m.grace.clear(playerID)
}
