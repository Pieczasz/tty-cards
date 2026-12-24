package ssh

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/ssh"
	"charm.land/wish/v2"
	bm "charm.land/wish/v2/bubbletea"
	gossh "golang.org/x/crypto/ssh"
)

const (
	sessionFPS          = 20
	resizeInterval      = 100 * time.Millisecond
	displacedCloseAfter = 2 * time.Second
)

func sessionProgram(deps Deps, reg *sessionRegistry, registerBudget registrationBudget) bm.ProgramHandler {
	newModel := sessionModel(deps, reg, registerBudget)
	return func(s ssh.Session) *tea.Program {
		model := newModel(s)
		if model == nil {
			return nil
		}
		st, _ := reg.load(s)
		st.input = newInputGuard(&pacedReader{r: s}, func() { st.reportInputTrip(s) })
		terminal := clientTerminal{s}
		pty, _, _ := terminal.Pty()
		size, tierMoved := st.size.start(&reg.sizes, termSize{pty.Window.Width, pty.Window.Height})
		program := tea.NewProgram(model, append(bm.MakeOptions(terminal),
			tea.WithoutSignalHandler(),
			tea.WithInput(&typing{keys: st.input, term: pty.Term, send: st.send}),
			tea.WithWindowSize(size.w, size.h),
			tea.WithFPS(sessionFPS),
			tea.WithFilter(st.filter),
			tea.WithContext(st.run))...)
		st.program.Store(program)
		if conn, ok := s.Context().Value(ssh.ContextKeyConn).(gossh.Conn); ok {
			go st.hangUpWhenDead(conn, deps.LobbyManager)
		}
		if tierMoved {
			reg.retier()
		}
		return program
	}
}

func (st *sessionState) reportInputTrip(s ssh.Session) {
	slog.WarnContext(st.traceCtx, "closing ssh session: input over budget",
		"client_net", clientNet(s.RemoteAddr()))
	if w := s.Stderr(); w != nil {
		_, _ = io.WriteString(w, inputLimitNotice)
	}
}

func (reg *sessionRegistry) runProgram(newProgram bm.ProgramHandler) wish.Middleware {
	return func(next ssh.Handler) ssh.Handler {
		return func(s ssh.Session) {
			if program := newProgram(s); program != nil {
				reg.run(s, program)
			}
			next(s)
		}
	}
}

func (reg *sessionRegistry) run(s ssh.Session, program *tea.Program) {
	_, resizes, _ := s.Pty()
	ctx, stopSteering := context.WithCancel(s.Context())
	defer stopSteering()
	go reg.steerProgram(ctx, program, resizes)
	if _, err := program.Run(); err != nil {
		reg.reportProgramExit(s, err)
	}
	restoreTerminal(program)
	reg.tellOfRestart(s)
	reg.endDisplaced(s)
}

func restoreTerminal(program *tea.Program) { program.Kill() }

func (reg *sessionRegistry) tellOfRestart(s ssh.Session) {
	select {
	case <-reg.ending:
		wish.Fatalln(s, restartNotice)
	default:
	}
}

func (reg *sessionRegistry) steerProgram(ctx context.Context, program *tea.Program, resizes <-chan ssh.Window) {
	var resize resizeThrottle
	for {
		select {
		case <-ctx.Done():
			program.Send(tea.Quit())
			return
		case <-reg.ending:
			program.Send(tea.Quit())
			return
		case w := <-resizes:
			resize.hold(w)
		case <-resize.due:
			program.Send(resize.release())
		}
	}
}

type resizeThrottle struct {
	latest ssh.Window
	due    <-chan time.Time
	sent   time.Time
}

func (t *resizeThrottle) hold(w ssh.Window) {
	t.latest = w
	if t.due == nil {
		t.due = time.After(resizeInterval - time.Since(t.sent))
	}
}

func (t *resizeThrottle) release() tea.WindowSizeMsg {
	t.due, t.sent = nil, time.Now()
	return tea.WindowSizeMsg{Width: t.latest.Width, Height: t.latest.Height}
}

func (reg *sessionRegistry) reportProgramExit(s ssh.Session, err error) {
	if errors.Is(err, errInputOverBudget) {
		return
	}
	var ctx context.Context = s.Context()
	if st, ok := reg.load(s); ok {
		if st.panicked || st.displacedBy(err) {
			return
		}
		ctx = st.traceCtx
	}
	// A command panics on bubbletea's own goroutine, where reportingModel cannot see it.
	if errors.Is(err, tea.ErrProgramPanic) {
		reg.recordSessionPanic(s, err)
		notifySessionPanic(s)
		return
	}
	if clientGone(s, err) {
		slog.DebugContext(ctx, "session output failed, its client is gone", "error", err)
		return
	}
	slog.ErrorContext(ctx, "session program ended with an error", "error", err)
}

func clientGone(s ssh.Session, err error) bool {
	return errors.Is(err, io.EOF) || s.Context().Err() != nil
}

func refuseSuspend(msg tea.Msg) tea.Msg {
	// A suspend would SIGTSTP the server's own process group and stop every player's session.
	if _, ok := msg.(tea.SuspendMsg); ok {
		return tea.ResumeMsg{}
	}
	return msg
}

func (reg *sessionRegistry) retier() {
	reg.states.Range(func(_, v any) bool {
		st, _ := v.(*sessionState)
		if p := st.program.Load(); p != nil && st.size.stale() && st.size.nudging.CompareAndSwap(false, true) {
			go p.Send(retierMsg{})
		}
		return true
	})
}

const displacedNotice = "Signed in from another terminal. This session has ended."

type displacement struct {
	session  io.Closer
	conn     io.Closer
	endRun   context.CancelFunc
	withConn atomic.Bool
	once     sync.Once
}

func newDisplacement(s ssh.Session, conn io.Closer, endRun context.CancelFunc) *displacement {
	return &displacement{session: s, conn: conn, endRun: endRun}
}

func (d *displacement) Displace(withConnection bool) {
	d.withConn.Store(withConnection)
	d.endRun()
	time.AfterFunc(displacedCloseAfter, d.hangUp)
}

func (d *displacement) hangUp() {
	d.once.Do(func() {
		_ = d.session.Close()
		if d.withConn.Load() && d.conn != nil {
			_ = d.conn.Close()
		}
	})
}

func (reg *sessionRegistry) endDisplaced(s ssh.Session) {
	st, ok := reg.load(s)
	if !ok || st.displacement == nil || st.run.Err() == nil {
		return
	}
	wish.Errorln(s, displacedNotice)
	st.displacement.hangUp()
}

type reportingModel struct {
	tea.Model
	session ssh.Session
	reg     *sessionRegistry
}

func (m reportingModel) Init() tea.Cmd {
	defer m.reg.reportPanic(m.session)
	return m.Model.Init()
}

func (m reportingModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	defer m.reg.reportPanic(m.session)
	inner, cmd := m.Model.Update(msg)
	m.Model = inner
	return m, cmd
}

func (m reportingModel) View() tea.View {
	defer m.reg.reportPanic(m.session)
	return m.Model.View()
}
