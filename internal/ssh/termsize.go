package ssh

import (
	"log/slog"
	"sync"
	"sync/atomic"

	tea "charm.land/bubbletea/v2"
)

type termSize struct{ w, h int }

func (s termSize) cells() int { return s.w * s.h }

func (s termSize) known() bool { return s.w > 0 && s.h > 0 }

func (s termSize) clampedTo(limit termSize) termSize {
	return termSize{min(s.w, limit.w), min(s.h, limit.h)}
}

var defaultTermSize = termSize{80, 24}

var sizeTiers = [...]termSize{{120, 40}, {160, 50}, {200, 60}, {250, 80}}

const topTier = int32(len(sizeTiers) - 1)

const (
	// Measured with cmd/loadtest on 3 cores: 4.85M live cells held, 6.0M saturated them.
	cellBudget      = 5_000_000
	extraCellBudget = 1_500_000
)

func nextTier(cur, n, budget int) int {
	for t := len(sizeTiers) - 1; t > 0; t-- {
		limit := budget
		if t > cur {
			limit -= budget / 10
		}
		if n*sizeTiers[t].cells() <= limit {
			return t
		}
	}
	return 0
}

func tierFor(want termSize) int {
	for t, s := range sizeTiers {
		if want.w <= s.w && want.h <= s.h {
			return t
		}
	}
	return len(sizeTiers) - 1
}

type sizeBudget struct {
	cells, extra int
	extraUsed    atomic.Int64
	tier         atomic.Int32

	mu   sync.Mutex
	live int
}

func (b *sizeBudget) join() bool { return b.recount(1) }

func (b *sizeBudget) leave(held int) bool {
	b.extraUsed.Add(-int64(sizeTiers[held].cells() - sizeTiers[0].cells()))
	return b.recount(-1)
}

func (b *sizeBudget) recount(delta int) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.live += delta
	cur := int(b.tier.Load())
	next := nextTier(cur, b.live, b.cells)
	b.tier.Store(int32(next)) //nolint:gosec // a tier index, at most len(sizeTiers)
	if next == cur {
		return false
	}
	slog.Info("terminal size tier changed", "tier_width", sizeTiers[next].w, "tier_height", sizeTiers[next].h)
	return true
}

func (b *sizeBudget) grant(held int, want termSize) (termSize, int) {
	t := min(tierFor(want), int(b.tier.Load()))
	for t > held && !b.takeExtra(sizeTiers[t].cells()-sizeTiers[held].cells()) {
		t--
	}
	return want.clampedTo(sizeTiers[t]), max(held, t)
}

func (b *sizeBudget) takeExtra(n int) bool {
	if b.extraUsed.Add(int64(n)) > int64(b.extra) {
		b.extraUsed.Add(-int64(n))
		return false
	}
	return true
}

type retierMsg struct{}

type sessionSize struct {
	budget  *sizeBudget
	wanted  atomic.Pointer[termSize]
	granted atomic.Pointer[termSize]
	held    int
	echo    *termSize
	nudging atomic.Bool
}

func (sz *sessionSize) start(b *sizeBudget, want termSize) (termSize, bool) {
	sz.budget = b
	moved := b.join()
	if !want.known() {
		want = defaultTermSize
	}
	sz.wanted.Store(&want)
	size := sz.regrant()
	sz.echo = &size
	return size, moved
}

func (sz *sessionSize) regrant() termSize {
	size, held := sz.budget.grant(sz.held, *sz.wanted.Load())
	sz.held = held
	sz.granted.Store(&size)
	return size
}

func (sz *sessionSize) stale() bool {
	want := *sz.wanted.Load()
	tier := min(tierFor(want), int(sz.budget.tier.Load()))
	return want.clampedTo(sizeTiers[tier]) != *sz.granted.Load()
}

func (sz *sessionSize) filter(msg tea.Msg) tea.Msg {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		got := termSize{msg.Width, msg.Height}
		if !got.known() {
			return nil
		}
		if sz.echo != nil && got == *sz.echo {
			sz.echo = nil
		} else {
			sz.wanted.Store(&got)
		}
		size := sz.regrant()
		return tea.WindowSizeMsg{Width: size.w, Height: size.h}
	case retierMsg:
		// Cleared before the regrant, so a tier move that lands during it nudges again.
		sz.nudging.Store(false)
		before := *sz.granted.Load()
		if size := sz.regrant(); size != before {
			return tea.WindowSizeMsg{Width: size.w, Height: size.h}
		}
		return nil
	}
	return msg
}
