package ssh

import (
	"errors"
	"io"
	"slices"
	"sync/atomic"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

const (
	inputBytesPerSecond = 1 << 10
	inputBurstBytes     = 16 << 10
	maxHeldInput        = 32 << 10
	inputQuietGap       = time.Second
	// Well inside the decoder's 50ms wait for the rest of a sequence that arrived split.
	inputReadEvery = 16 * time.Millisecond
)

var errInputOverBudget = errors.New("session input over budget")

const inputLimitNotice = "\r\nToo much input too fast; the session was closed.\r\n"

type inputGuard struct {
	r      io.Reader
	now    func() time.Time
	onTrip func()

	pasting atomic.Bool
	tripped atomic.Bool

	budget tokenBucket
	held   int
}

func newInputGuard(r io.Reader, onTrip func()) *inputGuard {
	return &inputGuard{
		r: r, now: time.Now, onTrip: onTrip,
		budget: newTokenBucket(inputBytesPerSecond, inputBurstBytes),
	}
}

// The decoder rescans all it holds on every read, so a drip of one-byte packets is gathered into few reads.
type pacedReader struct {
	r    io.Reader
	next time.Time
}

func (p *pacedReader) Read(b []byte) (int, error) {
	time.Sleep(time.Until(p.next))
	n, err := p.r.Read(b)
	p.next = time.Now().Add(inputReadEvery)
	return n, err //nolint:wrapcheck // io.EOF has to reach bubbletea as itself
}

func (g *inputGuard) Read(p []byte) (int, error) {
	for {
		n, err := g.readAdmitted(p)
		kept := len(slices.DeleteFunc(p[:n], isEightBit))
		if kept > 0 || n == 0 || err != nil {
			return kept, err
		}
	}
}

// Every screen here reads ASCII only.
func isEightBit(b byte) bool { return b >= utf8.RuneSelf }

func (g *inputGuard) readAdmitted(p []byte) (int, error) {
	if g.tripped.Load() {
		return 0, errInputOverBudget
	}
	start := g.now()
	n, err := g.r.Read(p)
	if n > 0 && !g.admit(n, g.now().Sub(start)) {
		g.trip()
		return 0, errInputOverBudget
	}
	return n, err //nolint:wrapcheck // io.EOF has to reach bubbletea as itself
}

func (g *inputGuard) trip() {
	g.tripped.Store(true)
	if g.onTrip != nil {
		g.onTrip()
	}
}

func (g *inputGuard) admit(n int, waited time.Duration) bool {
	if waited >= inputQuietGap && !g.pasting.Load() {
		g.held = 0
	}
	g.held += n
	return g.budget.take(float64(n), g.now()) && g.held <= maxHeldInput
}

type tokenBucket struct {
	perSecond, burst float64
	tokens           float64
	refilled         time.Time
}

func newTokenBucket(perSecond, burst float64) tokenBucket {
	return tokenBucket{perSecond: perSecond, burst: burst, tokens: burst}
}

func (b *tokenBucket) refill(now time.Time) {
	if !b.refilled.IsZero() {
		b.tokens = min(b.burst, b.tokens+now.Sub(b.refilled).Seconds()*b.perSecond)
	}
	b.refilled = now
}

func (b *tokenBucket) overdraw(n float64, now time.Time) (untilRepaid time.Duration) {
	b.refill(now)
	b.tokens -= n
	return time.Duration(max(-b.tokens, 0) / b.perSecond * float64(time.Second))
}

func (b *tokenBucket) take(n float64, now time.Time) bool {
	b.refill(now)
	if b.tokens < n {
		return false
	}
	b.tokens -= n
	return true
}

func (g *inputGuard) filter(m tea.Model, msg tea.Msg) tea.Msg {
	switch msg.(type) {
	case tea.PasteStartMsg:
		g.pasting.Store(true)
	case tea.PasteMsg, tea.PasteEndMsg:
		g.pasting.Store(false)
	}
	return filterSessionMsg(m, msg)
}
