package lobby

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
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
	lobbyCodeLength     = 8
	lobbyCodeAttempts   = 10
	joinRateLimitCount  = 10
	joinRateLimitWindow = time.Second
)

var lobbyCodePattern = regexp.MustCompile(`^[A-Z0-9]{8}$`)

type Manager struct {
	mu                 sync.RWMutex
	lobbies            map[string]*Lobby
	playerLobby        map[string]*Lobby
	written            map[string]map[string]uint32
	games              *game.Registry
	browse             browseCache
	matchRepo          db.MatchRepository
	appCtx             context.Context
	joinLimiter        *ratelimit.SlidingWindow
	watchers           drain.Gate
	shuttingDown       atomic.Bool
	grace              graceTimers
	engineOpts         []game.EngineOption
	heldSeatsCollected func()
}

func NewManager(ctx context.Context, matchRepo db.MatchRepository, games *game.Registry) *Manager {
	if games == nil {
		panic("lobby.NewManager: nil game registry")
	}
	return &Manager{
		lobbies:     make(map[string]*Lobby),
		playerLobby: make(map[string]*Lobby),
		written:     make(map[string]map[string]uint32),
		games:       games,
		grace:       newGraceTimers(),
		matchRepo:   matchRepo,
		appCtx:      ctx,
		joinLimiter: ratelimit.New(joinRateLimitCount, joinRateLimitWindow),
	}
}

func (m *Manager) generateLobbyCodeLocked() (string, error) {
	for range lobbyCodeAttempts {
		if code := rand.Text()[:lobbyCodeLength]; m.lobbies[code] == nil {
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
	lobby := m.newLobby(code, mod, options, withRatings(leader, m.written[leader.ID]))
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
		// Sized for the game's ceiling, two feeds a seat: a reconnect briefly holds both, and SetMaxPlayers comes later.
		broadcaster: broadcaster.New[Event](2*mod.MaxPlayers + 8),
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
	start, err := l.toggleReady(p, canStart, append(slices.Clone(m.engineOpts), m.seatHook(l))...)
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
	p = withRatings(p, m.written[p.ID])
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

func (m *Manager) seatHook(l *Lobby) game.EngineOption {
	return game.WithOnIdleRemoved(func(playerID string) { m.dropSeat(l, playerID) })
}

// Only while still indexed to l: the hook runs unlocked, and a player who moved on keeps the new seat.
func (m *Manager) dropSeat(l *Lobby, playerID string) {
	m.leave(&game.Player{ID: playerID}, l)
}

type heldLocks struct {
	manager *sync.RWMutex
	lobby   *sync.RWMutex
}

func (m *Manager) holdLocks() heldLocks {
	m.mu.Lock()
	return heldLocks{manager: &m.mu}
}

func (h *heldLocks) lockLobby(l *Lobby) {
	l.mu.Lock()
	h.lobby = &l.mu
}

func (h *heldLocks) unlockLobby() {
	if h.lobby == nil {
		return
	}
	h.lobby.Unlock()
	h.lobby = nil
}

func (h *heldLocks) unlock() {
	h.unlockLobby()
	if h.manager == nil {
		return
	}
	h.manager.Unlock()
	h.manager = nil
}

func (m *Manager) leave(p *game.Player, from *Lobby) {
	held := m.holdLocks()
	defer held.unlock()
	l := m.playerLobby[p.ID]
	if from != nil && l != from {
		return
	}
	m.unseatLocked(p.ID)
	if l == nil {
		return
	}

	held.lockLobby(l)
	l.unsubscribePlayerLocked(p.ID)
	left := l.detachPlayerLocked(p)
	held.unlockLobby()
	var gone closing
	if left.closeLobby {
		gone = m.removeLobbyLocked(l)
	}
	held.unlock()

	left.announce()
	gone.close(m.appCtx)
}

func (m *Manager) Stats() (playing, open int) {
	if m == nil {
		return 0, 0
	}
	m.mu.RLock()
	lobbies := slices.Collect(maps.Values(m.lobbies))
	m.mu.RUnlock()

	for _, l := range lobbies {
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

func (m *Manager) Kick(host, target *game.Player) error {
	if host == nil || target == nil {
		return errors.New("host and target are required")
	}
	if host.Equal(target) {
		return errKickSelf
	}

	held := m.holdLocks()
	defer held.unlock()
	l := m.playerLobby[host.ID]
	if l == nil {
		return errHostNotInLobby
	}
	held.lockLobby(l)
	idx, err := l.kickableGuestLocked(host, target)
	if err != nil {
		return err
	}

	kicked := departure{bc: l.broadcaster, event: EventPlayersUpdated}
	l.removeGuestAtLocked(idx)
	m.unseatLocked(target.ID)
	held.unlock()

	kicked.announce()
	return nil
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
