package lobby

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Pieczasz/tty-cards/internal/game"
)

const (
	defaultBrowseLimit = 20
	MaxBrowseLimit     = 200
)

type BrowseMode uint8

const (
	BrowseAny BrowseMode = iota
	BrowseRanked
	BrowseCasual
)

type BrowseEntry struct {
	Code       string
	Slug       string
	GameName   string
	Players    int
	MaxPlayers int
	Ranked     bool
	AvgElo     uint32
	EloDelta   int
}

func (e BrowseEntry) hasRoom() bool { return e.Players < e.MaxPlayers }

type BrowseFilter struct {
	Slug         string
	Mode         BrowseMode
	OnlyWithRoom bool
	Limit        int
}

func (f BrowseFilter) matches(e BrowseEntry) bool {
	if f.Slug != "" && e.Slug != f.Slug {
		return false
	}
	if f.OnlyWithRoom && !e.hasRoom() {
		return false
	}
	switch f.Mode {
	case BrowseRanked:
		return e.Ranked
	case BrowseCasual:
		return !e.Ranked
	case BrowseAny:
	}
	return true
}

func (m *Manager) BrowseLobbies(p *game.Player, f BrowseFilter) []BrowseEntry {
	lobbies := m.browse.onOffer(m.tables)
	ratings := m.currentRatings(p)
	limit := f.limit()
	entries := make([]BrowseEntry, 0, min(len(lobbies), limit))
	for _, l := range lobbies {
		entry, open := l.browseEntry()
		if !open || !f.matches(entry) {
			continue
		}
		delta := int(entry.AvgElo) - int(ratingFor(ratings, entry.Slug))
		entry.EloDelta = max(delta, -delta)
		entries = append(entries, entry)
	}

	slices.SortFunc(entries, func(a, b BrowseEntry) int {
		return cmp.Or(cmp.Compare(a.EloDelta, b.EloDelta), strings.Compare(a.Code, b.Code))
	})
	return entries[:min(len(entries), limit)]
}

func (m *Manager) currentRatings(p *game.Player) map[string]uint32 {
	if p == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return withRatings(p, m.freshRatings[p.ID]).Ratings
}

func (f BrowseFilter) limit() int {
	if f.Limit <= 0 {
		return defaultBrowseLimit
	}
	return min(f.Limit, MaxBrowseLimit)
}

func (l *Lobby) browseEntry() (BrowseEntry, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	if !l.onOfferLocked() {
		return BrowseEntry{}, false
	}
	return BrowseEntry{
		Code:       l.code,
		Slug:       l.game.Slug,
		GameName:   l.game.Name,
		Players:    l.seatCountLocked(),
		MaxPlayers: l.options.maxPlayers,
		Ranked:     l.options.isRanked,
		AvgElo:     l.averageEloLocked(),
	}, true
}

func (l *Lobby) isOnOffer() bool {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.onOfferLocked()
}

func (l *Lobby) onOfferLocked() bool {
	return !l.options.isPrivate && l.state == waiting
}

func (m *Manager) GamesOnOffer() []game.Module {
	seen := map[string]game.Module{}
	for _, l := range m.browse.onOffer(m.tables) {
		seen[l.game.Slug] = l.game
	}
	return slices.SortedFunc(maps.Values(seen), func(a, b game.Module) int {
		return strings.Compare(a.Name, b.Name)
	})
}

const publicLobbyCacheTTL = 2 * time.Second

// mu guards epoch, lobbies and scannedAt. No other lock is taken while it is held.
type browseCache struct {
	offerChanged atomic.Bool
	mu           sync.RWMutex
	epoch        uint64
	lobbies      []*Lobby
	scannedAt    time.Time
}

func (c *browseCache) invalidate() {
	c.offerChanged.Store(true)
}

func (c *browseCache) onOffer(everyTable func() []*Lobby) []*Lobby {
	if lobbies, fresh := c.lastScan(); fresh {
		return lobbies
	}
	// Before everyTable is read: a table that opens or closes after this marks the cache again.
	epoch := c.startScan()
	lobbies := slices.DeleteFunc(everyTable(), func(l *Lobby) bool { return !l.isOnOffer() })
	c.publish(epoch, lobbies)
	return slices.Clone(lobbies)
}

func (c *browseCache) lastScan() (lobbies []*Lobby, fresh bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.offerChanged.Load() || time.Since(c.scannedAt) >= publicLobbyCacheTTL {
		return nil, false
	}
	return slices.Clone(c.lobbies), true
}

func (c *browseCache) startScan() (epoch uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.offerChanged.Store(false)
	c.epoch++
	return c.epoch
}

func (c *browseCache) publish(epoch uint64, lobbies []*Lobby) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.epoch != epoch {
		return
	}
	c.lobbies = lobbies
	c.scannedAt = time.Now()
}
