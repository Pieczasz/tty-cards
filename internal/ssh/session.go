package ssh

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Pieczasz/tty-cards/internal/drain"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/observability"
	"github.com/Pieczasz/tty-cards/internal/tui/router"

	tea "charm.land/bubbletea/v2"
	"charm.land/ssh"
	"charm.land/wish/v2"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

type ctxKey int

const (
	ctxKeyConnSessions ctxKey = iota
	ctxKeyAuthRefused
)

const (
	terminalMessagesPerSecond = 60
	terminalMessageBurst      = 120
	decoderPackage            = "github.com/charmbracelet/ultraviolet"
)

type sessionState struct {
	traceCtx context.Context
	started  time.Time
	player   *game.Player
	model    router.Closer
	gen      uint64
	panicked bool
	outcome  string
	input    *inputGuard
	messages tokenBucket
	size     sessionSize
	program  atomic.Pointer[tea.Program]
	run      context.Context
	endRun   context.CancelFunc

	displacement *displacement
}

func (st *sessionState) filter(m tea.Model, msg tea.Msg) tea.Msg {
	msg = st.input.filter(m, msg)
	if sentByTerminal(msg) && !st.messages.take(1, time.Now()) {
		return nil
	}
	return st.size.filter(msg)
}

func (st *sessionState) send(msg tea.Msg) { st.program.Load().Send(msg) }

func sentByTerminal(msg tea.Msg) bool {
	switch msg.(type) {
	case nil:
		return false
	case tea.KeyMsg, tea.MouseMsg, tea.PasteMsg, tea.PasteStartMsg, tea.PasteEndMsg,
		tea.WindowSizeMsg, tea.FocusMsg, tea.BlurMsg, tea.ClipboardMsg, tea.CursorPositionMsg,
		tea.ForegroundColorMsg, tea.BackgroundColorMsg, tea.CursorColorMsg, tea.CapabilityMsg,
		tea.TerminalVersionMsg, tea.KeyboardEnhancementsMsg, tea.ModeReportMsg, tea.ProgramStatusSupportMsg:
		return true
	}
	return reflect.TypeOf(msg).PkgPath() == decoderPackage
}

func (st *sessionState) displacedBy(err error) bool {
	return st.run != nil && st.run.Err() != nil && errors.Is(err, context.Canceled)
}

type sessionRegistry struct {
	states             sync.Map
	sizes              sizeBudget
	live               drain.Gate
	sessionlessTimeout time.Duration
	ending             chan struct{}
	endOnce            sync.Once
}

func newSessionRegistry(cells, extra int) *sessionRegistry {
	reg := &sessionRegistry{
		sizes:              sizeBudget{cells: cells, extra: extra},
		sessionlessTimeout: sessionlessTimeout,
		ending:             make(chan struct{}),
	}
	reg.sizes.tier.Store(topTier)
	return reg
}

func (reg *sessionRegistry) load(s ssh.Session) (*sessionState, bool) {
	st, ok := reg.states.Load(s)
	if !ok {
		return nil, false
	}
	state, ok := st.(*sessionState)
	return state, ok
}

func (reg *sessionRegistry) store(s ssh.Session, st *sessionState) {
	reg.states.Store(s, st)
}

func (reg *sessionRegistry) delete(s ssh.Session) {
	reg.states.Delete(s)
}

func (reg *sessionRegistry) failSessionf(s ssh.Session, outcome string, err error, format string, args ...any) {
	var ctx context.Context = s.Context()
	if st, ok := reg.load(s); ok {
		st.outcome = outcome
		ctx = st.traceCtx
	}
	span := trace.SpanFromContext(ctx)
	span.RecordError(err)
	span.SetStatus(codes.Error, outcome)
	observability.SSHSession(ctx, outcome)
	wish.Fatalf(s, format, args...)
}
